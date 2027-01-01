package mcp_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// Only a descendant of the worker can exercise MCP's local caller attribution.
func TestWorkerReport(t *testing.T) {
	if os.Getenv("MUXSY_TEST_REPORT") != "1" {
		t.Skip("invoked from the sandbox agent")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client := sdk.NewClient(&sdk.Implementation{Name: "worker", Version: "test"}, nil)
	session, err := client.Connect(ctx, &sdk.CommandTransport{Command: exec.CommandContext(ctx, "muxsy", "agent", "mcp")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, state := range []string{"blocked", "done"} {
		var report api.AutomationReport
		got := call(t, session, "automation_report", api.AutomationReportParams{State: state, Summary: "private worker note", Ref: "741"}, &report)
		if got.IsError || report.State != state || report.Send == "" {
			t.Fatal(text(got))
		}
	}
}

func TestAutomationEvidenceWithNoSkills(t *testing.T) {
	for _, source := range []string{"runtime", "config"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			s := sandbox.New(t)
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(exe, filepath.Join(s.Home, "worker")); err != nil {
				t.Fatal(err)
			}
			const prompt = `digest [shell echo 741 >> "$HOME/receipts" && MUXSY_E2E_BUILT="$HOME" MUXSY_TEST_REPORT=1 "$HOME/worker" -test.run=^TestWorkerReport$ > "$HOME/result" 2>&1]`
			const expect = "one receipt"
			if source == "config" {
				s.WriteConfig(`automations = { digest = {
 host=muxsy_host, schedule={every="1h"}, target={session="reports",dir="~",kind="pi"},
 expect="one receipt", prompt='` + prompt + `'
 } }`)
			}
			s.NewSession("main")
			client := connect(t, s)
			var job api.Automation
			if source == "runtime" {
				add := api.AutomationAddParams{Automation: api.AutomationSpec{Name: "digest", Schedule: &api.ScheduleSpec{Every: "1h"}, Prompt: prompt, Target: &api.AutomationTarget{Session: "reports", Dir: "~", Kind: "pi"}}}
				if got := call(t, client, "automation_add", add, &job); got.IsError {
					t.Fatal(text(got))
				}
			} else {
				var list api.AutomationList
				if got := call(t, client, "automation_list", nil, &list); got.IsError || len(list.Automations) != 1 {
					t.Fatal(text(got))
				}
				job = list.Automations[0]
			}
			expectation := expect
			edit := api.AutomationUpdateParams{Automation: job.Address, ExpectedRevision: job.Revision, Changes: api.AutomationChanges{Expect: &expectation}}
			if source == "config" {
				edit.ExpectedRevision = "not-runtime"
				if got := call(t, client, "automation_update", edit, nil); !got.IsError {
					t.Fatal("edited config through MCP")
				}
			} else if got := call(t, client, "automation_update", edit, &job); got.IsError {
				t.Fatal(text(got))
			}
			if got := call(t, client, "automation_run", api.AutomationParams{Automation: job.Address}, nil); got.IsError {
				t.Fatal(text(got))
			}
			s.Eventually(15*time.Second, func() (bool, string) {
				var history api.AutomationRuns
				got := call(t, client, "automation_runs", api.AutomationRunsParams{Automation: job.Address, View: "work"}, &history)
				if got.IsError {
					t.Fatal(text(got))
				}
				if len(history.Runs) != 1 || len(history.Runs[0].Calls) != 1 {
					return false, text(got)
				}
				r := history.Runs[0]
				c := r.Calls[0]
				return r.Expect == expect && c.Work != nil && c.Work.Phase == "ended" && c.Report != nil && c.Report.State == "done" && c.Report.Send == c.Send && c.Report.Ref == "741", text(got)
			})
			if data, err := os.ReadFile(filepath.Join(s.Home, "result")); err != nil || !strings.Contains(string(data), "PASS") {
				t.Fatalf("MCP worker: %q, %v", data, err)
			}
			var log struct {
				Entries []api.AuditEntry `json:"entries"`
			}
			if got := call(t, client, "agent_log", api.AuditFilter{Action: api.MethodAutomationReport}, &log); got.IsError || len(log.Entries) != 2 {
				t.Fatalf("report log: %s", text(got))
			}
			first, last := log.Entries[0], log.Entries[1]
			if first.Agent == "" || first.Target == "" || first.Target != last.Target || first.Agent != last.Agent || first.Detail == last.Detail {
				t.Fatalf("report transition: %+v", log)
			}
			for _, entry := range log.Entries {
				if entry.Detail != "blocked" && entry.Detail != "done" {
					t.Fatalf("unexpected audit detail: %q", entry.Detail)
				}
			}
			if data, err := os.ReadFile(filepath.Join(s.Home, "receipts")); err != nil || string(data) != "741\n" {
				t.Fatalf("independent receipt: %q, %v", data, err)
			}
		})
	}
}

func TestRuntimeAutomationWithoutSkills(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.NewSession("main")
	client := connect(t, s)
	var job api.Automation
	add := api.AutomationAddParams{Automation: api.AutomationSpec{Name: "digest", Schedule: &api.ScheduleSpec{Every: "1h"}, Prompt: "prepare", Target: &api.AutomationTarget{Session: "main"}}}
	if got := call(t, client, "automation_add", add, &job); got.IsError || job.Revision == "" || !strings.Contains(strings.Join(job.SetupNotes, " "), "automation_update") {
		t.Fatalf("add: %s", text(got))
	}
	if got := call(t, client, "automation_pause", api.AutomationParams{Automation: job.Address}, nil); got.IsError {
		t.Fatal(text(got))
	}
	if got := call(t, client, "automation_run", api.AutomationParams{Automation: job.Address}, nil); got.IsError {
		t.Fatal(text(got))
	}
	expect := "message sent"
	prompt := "send digest"
	edit := api.AutomationUpdateParams{Automation: job.Address, ExpectedRevision: job.Revision, Changes: api.AutomationChanges{Expect: &expect, Prompt: &prompt}}
	var changed api.Automation
	if got := call(t, client, "automation_update", edit, &changed); got.IsError || changed.Pause != "user" || changed.Expect != expect || changed.Prompt != prompt || changed.Revision == job.Revision || changed.LastRun == nil || changed.LastRun.Revision != job.Revision {
		t.Fatalf("update: %s", text(got))
	}
	if got := call(t, client, "automation_update", edit, nil); !got.IsError {
		t.Fatal("stale revision accepted")
	}
	var history api.AutomationRuns
	if got := call(t, client, "automation_runs", api.AutomationRunsParams{Automation: job.Address, View: "work"}, &history); got.IsError || len(history.Runs) != 0 {
		t.Fatalf("work: %s", text(got))
	}
	if got := call(t, client, "automation_report", api.AutomationReportParams{State: "done", Summary: "not a worker"}, nil); !got.IsError {
		t.Fatal("a non-worker reported success")
	}
}
