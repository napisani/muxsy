package orchestrate_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestSkillCatalogFindsSkillsWithoutStartingAgents(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	root := filepath.Join(s.Home, "project")
	dir := filepath.Join(root, "src")
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeSkill(t, root, ".agents/skills/shared", "name: shared\ndescription: >\n  A folded\n  description.")
	writeSkill(t, root, ".claude/skills/claude-directory", "name: claude-only\ndescription: Claude project skill.")
	writeSkill(t, root, ".claude/skills/hidden", "description: Hidden.\nuser-invocable: false")
	writeSkill(t, s.Home, ".claude/skills/personal", "description: Personal Claude skill.")
	writeSkill(t, s.Home, ".codex/skills/personal", "name: personal\ndescription: Personal Codex skill.")
	writeSkill(t, s.Home, ".codex/skills/.system/bundled", "name: bundled\ndescription: System Codex skill.")
	writeSkill(t, s.Home, ".pi/agent/skills/personal", "description: Personal Pi skill.")

	for _, test := range []struct {
		kind string
		want []api.AgentSkill
	}{
		{kind: "pi", want: []api.AgentSkill{
			{Name: "personal", Description: "Personal Pi skill.", Insert: "/skill:personal"},
			{Name: "shared", Description: "A folded description.", Insert: "/skill:shared"},
		}},
		{kind: "codex", want: []api.AgentSkill{
			{Name: "bundled", Description: "System Codex skill.", Insert: "$bundled"},
			{Name: "personal", Description: "Personal Codex skill.", Insert: "$personal"},
			{Name: "shared", Description: "A folded description.", Insert: "$shared"},
		}},
		{kind: "claude", want: []api.AgentSkill{
			{Name: "claude-only", Description: "Claude project skill.", Insert: "/claude-only"},
			{Name: "personal", Description: "Personal Claude skill.", Insert: "/personal"},
		}},
	} {
		found, err := s.Client().AgentSkills(t.Context(), api.AgentSkillsParams{Kind: test.kind, Dir: dir})
		if err != nil || !slices.Equal(found.Skills, test.want) {
			t.Fatalf("%s skills=%+v err=%v, want %+v", test.kind, found.Skills, err, test.want)
		}
	}
	list, err := s.Client().ListSessions(t.Context())
	if err != nil || len(list.Agents) != 0 || len(list.All) != 0 {
		t.Fatalf("catalog started a session or agent: %+v, %v", list, err)
	}
}

func TestSkillsUseTheAgentsPaneDirectoryAndRefreshOnRequest(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	project := filepath.Join(s.Home, "project")
	writeSkill(t, project, ".agents/skills/first", "name: first\ndescription: First skill.")
	client := s.Client()
	spawned, err := client.Spawn(t.Context(), api.SpawnParams{Kind: "pi", Dir: project, Name: "skill-project"})
	if err != nil {
		t.Fatal(err)
	}
	params := api.AgentSkillsParams{Agent: spawned.Agent}
	var first api.AgentSkills
	s.Eventually(api.LifecycleTimeout, func() (bool, string) {
		var err error
		first, err = client.AgentSkills(context.Background(), params)
		if err != nil {
			return false, err.Error()
		}
		return len(first.Skills) == 1 && first.Skills[0].Name == "first", "the pane's skill was not listed"
	})
	writeSkill(t, project, ".agents/skills/second", "name: second\ndescription: Second skill.")
	cached, err := client.AgentSkills(t.Context(), params)
	if err != nil || !cached.ListedAt.Equal(first.ListedAt) || !slices.Equal(cached.Skills, first.Skills) {
		t.Fatalf("cache=%+v err=%v, first=%+v", cached, err, first)
	}
	params.Refresh = true
	fresh, err := client.AgentSkills(t.Context(), params)
	if err != nil || len(fresh.Skills) != 2 || fresh.Skills[1].Insert != "/skill:second" {
		t.Fatalf("refresh=%+v err=%v", fresh, err)
	}
}

func TestSkillScanLimitsApplyAcrossPiRoots(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	project := filepath.Join(s.Home, "project")
	for _, root := range []string{filepath.Join(project, ".pi", "skills"), filepath.Join(project, ".agents", "skills")} {
		for i := range 1024 {
			if err := os.MkdirAll(filepath.Join(root, fmt.Sprintf("entry-%04d", i)), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, err := s.Client().AgentSkills(t.Context(), api.AgentSkillsParams{Kind: "pi", Dir: project})
	var refused *api.Error
	if !errors.As(err, &refused) || refused.Code != api.CodeInternal {
		t.Fatalf("expected an RPC error after exceeding the scan budget, got %v", err)
	}
}

func TestUnreadableSkillReportsAnErrorAndCanBeRetried(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	project := filepath.Join(s.Home, "project")
	const skill = ".agents/skills/example"
	writeSkill(t, project, skill, "name: example\ndescription: Example skill.")
	path := filepath.Join(project, skill, "SKILL.md")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(path); !errors.Is(err, fs.ErrPermission) {
		if err != nil {
			t.Fatal(err)
		}
		t.Skip("this process can read files with no permissions")
	}
	params := api.AgentSkillsParams{Kind: "pi", Dir: project}
	client := s.Client()
	_, err := client.AgentSkills(t.Context(), params)
	var refused *api.Error
	if !errors.As(err, &refused) || refused.Code != api.CodeInternal {
		t.Fatalf("expected an RPC error for the unreadable skill, got %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := client.AgentSkills(t.Context(), params)
	want := []api.AgentSkill{{Name: "example", Description: "Example skill.", Insert: "/skill:example"}}
	if err != nil || !slices.Equal(got.Skills, want) {
		t.Fatalf("after restoring permissions: skills=%+v, err=%v", got.Skills, err)
	}
}

func writeSkill(t *testing.T, base, suffix, header string) {
	t.Helper()
	path := filepath.Join(base, suffix)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte("---\n"+header+"\n---\nNot catalog metadata.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
