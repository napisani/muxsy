package picker_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPickerCompletesSkillsInNewReplyAndForkPrompts(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	s.WriteConfig(`default_agent = "pi"`)
	for _, name := range []string{"audit-code", "audit-tests"} {
		dir := filepath.Join(s.Home, ".agents", "skills", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		body := "---\nname: " + name + "\ndescription: Check a change.\n---\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	pick(term)
	openForm(term)
	term.Press("Shift+Tab")
	term.Type("skill-demo")
	term.Press("Tab")
	term.Type("/aud")
	term.Expect("audit-code")
	term.Expect("audit-tests")
	term.Press("Down", "Tab")
	term.Expect("/skill:audit-tests ▌")
	term.Type("first")
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "skill-demo")
	lastReply(t, s, "skill-demo", "ok: /skill:audit-tests first")

	pick(term)
	term.Type("skill-demo")
	term.Expect("pi finished")
	term.Press("Escape")
	term.Type("r")
	term.Expect("Reply to pi")
	term.Type("/audit-c")
	term.Expect("audit-code")
	term.Press("Tab")
	term.Type("again")
	term.Press("Enter")
	lastReply(t, s, "skill-demo", "ok: /skill:audit-code again")

	term.Type("I")
	term.Expect("muxsy · Inbox")
	term.Type("r")
	term.Expect("Reply to pi")
	term.Type("Check this with /CoD")
	term.Expect("audit-code — Check a change.")
	term.Press("Tab")
	term.Expect("Check this with /skill:audit-code ▌")
	term.Press("Enter")
	lastReply(t, s, "skill-demo", "ok: Check this with /skill:audit-code")
	term.Type("I")
	term.ExpectGone("muxsy · Inbox")

	term.Type("F")
	term.Expect("Fork")
	term.Press("Tab", "Tab")
	term.Type("/audit-t")
	term.Expect("audit-tests — Check a change.")
	term.Press("Escape")
	term.ExpectGone("audit-tests — Check a change.")
	term.Expect("/audit-t▌")
	term.Type("e")
	term.Expect("/audit-te▌")
	term.Expect("audit-tests — Check a change.")
	term.Press("Tab")
	term.Expect("/skill:audit-tests ▌")
	term.Type("/no-match")
	term.Expect("No matching skills")
	term.Press("Tab")
	term.Expect("› Model")
	term.Type("reviewer")
	term.Press("Tab")
	term.Expect("› Effort")
	term.Type("high")
	term.Press("Tab")
	term.Expect("› Name")
	term.Type("skill-fork")
	term.Press("Tab", "Right", "Enter")
	closed(s, term)
	waitShown(s, "skill-fork")
	s.ExpectTuning("pi", "reviewer", "high")
	lastReply(t, s, "skill-fork", "ok: /skill:audit-tests /no-match")
	lastReply(t, s, "skill-demo", "ok: Check this with /skill:audit-code")
}
