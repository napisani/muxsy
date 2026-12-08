package automations_test

import (
	"strings"
	"testing"

	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestInvalidStartupConfigDoesNotEnablePersistedAutomations(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.NewSession("keep")
	muxsy(t, s, "automation", "add", "--name", "saved", "--every", "1h", "--session", "keep", "hello")
	s.StopDaemon()

	const disabled = `capabilities = { automations = false }`
	s.WriteConfig(disabled)
	s.Client()
	s.StopDaemon()
	s.WriteConfig(disabled + "\n" + `ui_config = { picker = { theme = function() end } }`)
	if result := s.Muxsy("daemon", "ensure", "--json"); result.Code == 0 {
		t.Fatal("daemon started despite invalid configuration")
	}
	if log := s.DaemonLog(); !strings.Contains(log, "cannot start with invalid configuration") || !strings.Contains(log, "ui_config.picker.theme") {
		t.Fatalf("daemon did not explain the startup refusal:\n%s", log)
	}

	s.WriteConfig(disabled)
	if result := s.Muxsy("automation", "run", "saved"); result.Code == 0 || !strings.Contains(result.Stderr, "automations are disabled") {
		t.Fatalf("corrected config did not keep jobs disabled: %+v", result)
	}
}

func TestDisablingAutomationsPreservesStoredDefinitionsAndHistory(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.NewSession("keep")
	muxsy(t, s, "automation", "add", "--name", "saved", "--every", "1h", "--session", "keep", "hello")
	muxsy(t, s, "automation", "run", "saved")
	history := done(t, s, "saved", 1)

	s.StopDaemon()
	s.WriteConfig(`capabilities = { automations = false }`)
	result := s.Muxsy("automation", "run", "saved")
	if result.Code == 0 || !strings.Contains(result.Stderr, "automations are disabled") {
		t.Fatalf("disabled manual run: %+v", result)
	}
	if sessions := muxsy(t, s, "session", "list"); !strings.Contains(sessions, "keep") {
		t.Fatalf("disabling automations affected sessions: %s", sessions)
	}

	s.StopDaemon()
	s.WriteConfig(`capabilities = { automations = true }`)
	if jobs := muxsy(t, s, "automation", "list"); !strings.Contains(jobs, "/saved") {
		t.Fatalf("lost definition: %s", jobs)
	}
	if got := runs(t, s, "saved"); len(got) != 1 || got[0].ID != history.ID {
		t.Fatalf("lost or changed history: %+v", got)
	}
}
