package cli

import (
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
)

// PrintRequestedHelp answers help before startup opens files or contacts a daemon.
func PrintRequestedHelp(w io.Writer, args []string) bool {
	if !slices.Contains(args, "--help") && !slices.Contains(args, "-h") {
		return false
	}
	name := ""
	for len(args) > 0 {
		next := strings.TrimSpace(name + " " + args[0])
		if _, ok := helpPages[next]; !ok || args[0] == "" || strings.ContainsAny(args[0], " \t\n") {
			break
		}
		name, args = next, args[1:]
	}
	set := helpFlags(name)
	// Do not interpret a message, a flag value, or a forwarded argv as our option.
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if arg == "--help" || arg == "-h" {
			writeHelp(w, name, set)
			return true
		}
		if arg == "--" {
			return false
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			if interspersed(name) {
				continue
			}
			return false
		}
		key, _, inline := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		f := set.Lookup(key)
		if f == nil {
			return false
		}
		if value, _ := flag.UnquoteUsage(f); value != "" && !inline && len(args) > 0 {
			args = args[1:]
		}
	}
	return false
}

func interspersed(name string) bool {
	return name == "restore" || strings.HasPrefix(name, "repo ") || (strings.HasPrefix(name, "worktree ") && name != "worktree setup") || strings.HasPrefix(name, "host ")
}

func helpFlags(name string) *flag.FlagSet {
	set := flag.NewFlagSet(name, flag.ContinueOnError)
	for _, c := range Commands {
		if c.Name() == name {
			c.bind(set)
			break
		}
	}
	// These handlers parse a fixed argv rather than using flag.FlagSet.
	switch name {
	case "":
		set.Bool("version", false, "print the version, commit and build date")
	case "agent list", "host pair", "host revoke", "host pairings", "daemon ensure":
		set.Bool("json", false, "print the result as JSON")
	case "session list":
		set.Bool("all", false, "include sessions hidden by listing hooks")
	case "internal attach-client":
		set.String("id", "", "required attach-client registration `ID` supplied by Muxsy")
	case "worktree setup":
		SetupFilesFlag(set)
	case "mesh status":
		MeshStatusFlag(set)
	case "mesh exchange-ssh":
		MeshExchangeFlags(set)
	}
	return set
}

// SetupFilesFlag registers the option shared by setup's local runner and its help.
func SetupFilesFlag(set *flag.FlagSet) *bool {
	return set.Bool("files", false, "copy the repo's files into the worktree again before setup")
}

// MeshStatusFlag registers the option shared by the local runner and help.
func MeshStatusFlag(set *flag.FlagSet) *bool {
	return set.Bool("json", false, "print the SSH result for each destination as JSON")
}

type MeshExchangeOptions struct {
	All         bool
	PublicKey   string
	PeerKey     string
	Destination string
	TrustFrom   string
	Fingerprint string
}

func MeshExchangeFlags(set *flag.FlagSet) *MeshExchangeOptions {
	opts := &MeshExchangeOptions{}
	set.BoolVar(&opts.All, "all", false, "consider every configured peer; confirm each key and direction separately")
	set.StringVar(&opts.PublicKey, "public-key", "", "path to this machine's public key `PATH` (default ~/.ssh/id_ed25519.pub)")
	set.StringVar(&opts.PeerKey, "peer-key", "id_ed25519.pub", "peer's public-key `FILENAME` under ~/.ssh")
	set.StringVar(&opts.Destination, "destination", "", "use this exact configured SSH `DESTINATION` for one peer")
	set.StringVar(&opts.TrustFrom, "trust-from", "", "match the key for this `NAME` already in ~/.ssh/known_hosts (requires --destination)")
	set.StringVar(&opts.Fingerprint, "host-key", "", "match this independently verified SHA-256 `FINGERPRINT` (requires --destination; excludes --trust-from)")
	return opts
}

// RootHelp lists every command path, including integration helpers.
func RootHelp(w io.Writer) { writeHelp(w, "", helpFlags("")) }

func writeHelp(w io.Writer, name string, set *flag.FlagSet) {
	p := helpPages[name]
	fmt.Fprintln(w, strings.TrimSpace("usage: muxsy "+strings.TrimSpace(name+" "+p.syntax)))
	fmt.Fprintf(w, "\n%s\n", p.description)
	prefix := ""
	if name != "" {
		prefix = name + " "
	}
	var children []string
	for _, path := range slices.Sorted(maps.Keys(helpPages)) {
		child, ok := strings.CutPrefix(path, prefix)
		if ok && child != "" && (name == "" || !strings.Contains(child, " ")) {
			children = append(children, child)
		}
	}
	if len(children) > 0 {
		fmt.Fprintln(w, "\nCommands:")
		t := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		for _, child := range children {
			summary, _, _ := strings.Cut(helpPages[prefix+child].description, ". ")
			fmt.Fprintf(t, "  %s\t%s\n", child, strings.TrimSuffix(summary, ".")+".")
		}
		_ = t.Flush()
	}
	fmt.Fprintln(w, "\nArguments:")
	if p.arguments == "" {
		fmt.Fprintln(w, "  None.")
	} else {
		for line := range strings.SplitSeq(p.arguments, "\n") {
			fmt.Fprintf(w, "  %s\n", line)
		}
	}
	fmt.Fprintln(w, "\nOptions:")
	t := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(t, "  -h, --help\tShow this help and exit.")
	set.VisitAll(func(f *flag.Flag) {
		value, desc := flag.UnquoteUsage(f)
		label := "--" + f.Name
		if value != "" {
			label += " " + strings.ToUpper(value)
		}
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "0" && f.DefValue != "0s" {
			desc += " (default: " + f.DefValue + ")"
		}
		fmt.Fprintf(t, "  %s\t%s\n", label, desc)
	})
	_ = t.Flush()
	fmt.Fprintf(w, "\nExamples:\n  %s\n", p.example)
}
