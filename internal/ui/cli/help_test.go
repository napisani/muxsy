package cli

import (
	"bytes"
	"flag"
	"strings"
	"testing"
)

func TestEveryHelpPageCanBeReadInBothForms(t *testing.T) {
	for path, page := range helpPages {
		var full, short bytes.Buffer
		for option, out := range map[string]*bytes.Buffer{"--help": &full, "-h": &short} {
			if !PrintRequestedHelp(out, append(strings.Fields(path), option)) {
				t.Fatalf("%q %s: no help", path, option)
			}
		}
		if full.String() != short.String() {
			t.Errorf("%q: help forms differ", path)
		}
		for _, section := range []string{"usage: muxsy", page.description, "\nArguments:\n", "\nOptions:\n", "\nExamples:\n  muxsy "} {
			if !strings.Contains(full.String(), section) {
				t.Errorf("%q: missing %q", path, section)
			}
		}
		if page.description == "" || !strings.HasPrefix(page.example, "muxsy ") {
			t.Errorf("%q: needs a description and example", path)
		}
		helpFlags(path).VisitAll(func(f *flag.Flag) {
			if !strings.Contains(full.String(), "--"+f.Name) {
				t.Errorf("%q: option %s missing", path, f.Name)
			}
		})
	}
}

func TestHelpDoesNotConsumeArgumentsForTheCommand(t *testing.T) {
	for _, tc := range []struct {
		args string
		help bool
	}{
		{"agent spawn --name review --help", true}, {"repo status . -h", true}, {"agent list --json --help", true},
		{"agent send a1 --help", false}, {"agent spawn --name --help pi", false}, {"agent send -- a1 -h", false}, {"internal host-window build -- ssh --help", false}, {"unknown -h", false},
	} {
		var out bytes.Buffer
		if got := PrintRequestedHelp(&out, strings.Fields(tc.args)); got != tc.help {
			t.Errorf("%s: help=%t", tc.args, got)
		}
	}
}
