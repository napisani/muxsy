package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/ui/present"
)

// doctorTimeout covers starting the daemon and every peer's report.
const doctorTimeout = 90 * time.Second

// runDoctor checks this host and every paired host: that this host's daemon
// starts and runs this build, then what each host's daemon finds wrong with
// its setup. It changes nothing, and fails when anything does not work.
func bindDoctor(set *flag.FlagSet) handler {
	asJSON := set.Bool("json", false, "print the reports as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 0 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy doctor [--json]")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), doctorTimeout)
		defer cancel()
		result := doctor(ctx, env)
		if *asJSON {
			printJSON(env, result)
		} else {
			printDoctor(env, result)
		}
		if failures, _ := tally(result); failures > 0 {
			return 1
		}
		return 0
	}
}

// doctor is every host's report, this host's first. When this host's daemon
// cannot be asked, its report has no host name, only the failure.
func doctor(ctx context.Context, env Env) api.HostCheck {
	connectCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	client, err := env.Connect(connectCtx)
	cancel()
	if err != nil {
		return api.HostCheck{Hosts: []api.HostReport{{Checks: []api.Check{unreachable(err)}}}}
	}
	defer client.Close()
	result, err := client.HostCheck(ctx, api.HostCheckParams{})
	if err != nil {
		var refused *api.Error
		check := api.Check{Area: api.AreaDaemon, Status: api.HealthFail, Summary: "it could not check this host: " + err.Error()}
		if errors.As(err, &refused) && refused.Code == api.CodeMethodNotFound {
			check.Summary, check.Fix = "it is from an older muxsy than this one", restartDaemon
		}
		return api.HostCheck{Hosts: []api.HostReport{{Checks: []api.Check{check}}}}
	}
	for index := range result.Hosts {
		report := &result.Hosts[index]
		if report.Version != "" {
			report.Checks = append([]api.Check{sameBuild(env.Version, *report, index == 0)}, report.Checks...)
		}
	}
	return result
}

// restartDaemon is the fix for a daemon running an older build. A login
// service restarts only a daemon that failed, so one it runs is restarted
// through it.
const restartDaemon = "restart it: through its login service if one runs it (`launchctl kickstart -k gui/$UID/LABEL`, `systemctl --user restart UNIT`), else `muxsy daemon stop` and the next muxsy command starts this build"

func unreachable(err error) api.Check {
	var mismatch *api.MismatchError
	if errors.As(err, &mismatch) {
		return api.Check{Area: api.AreaDaemon, Status: api.HealthFail, Summary: err.Error(), Fix: restartDaemon}
	}
	check := api.Check{Area: api.AreaDaemon, Status: api.HealthFail, Summary: "cannot start or reach the daemon: " + err.Error()}
	if paths, pathsErr := apiclient.DefaultPaths(); pathsErr == nil {
		check.Fix = "read the daemon's log: " + paths.Log()
	}
	return check
}

// sameBuild compares a host's build with this muxsy's. This host's daemon
// on another build predates an upgrade; a peer's means the hosts were not
// upgraded together.
func sameBuild(version string, report api.HostReport, local bool) api.Check {
	check := api.Check{Area: api.AreaDaemon, Status: api.HealthOK, Summary: "runs this muxsy's build, " + version}
	switch {
	case report.Version == version:
	case local:
		check.Status = api.HealthFail
		check.Summary = fmt.Sprintf("runs build %s, but this muxsy is %s: it started before an upgrade", report.Version, version)
		check.Fix = restartDaemon
	default:
		check.Status = api.HealthWarn
		check.Summary = fmt.Sprintf("runs build %s, this host %s", report.Version, version)
		check.Fix = "upgrade muxsy on both hosts to the same build"
	}
	return check
}

// tally counts the failures and warnings; a status this muxsy does not know
// counts as a failure.
func tally(result api.HostCheck) (failures, warnings int) {
	for _, report := range result.Hosts {
		for _, check := range report.Checks {
			switch check.Status {
			case api.HealthOK:
			case api.HealthWarn:
				warnings++
			default:
				failures++
			}
		}
	}
	return failures, warnings
}

var marks = map[api.Health]string{api.HealthOK: "✓", api.HealthWarn: "!"}

func printDoctor(env Env, result api.HostCheck) {
	for index, report := range result.Hosts {
		if index > 0 {
			_, _ = fmt.Fprintln(env.Stdout)
		}
		header := "this host"
		switch {
		case index == 0 && report.Host != "":
			header = report.Host + " (this host)"
		case index > 0:
			header = report.Host
		}
		if report.Version != "" {
			header += fmt.Sprintf(", build %s, protocol %s", report.Version, report.Protocol)
		}
		_, _ = fmt.Fprintln(env.Stdout, present.Line(header))
		for _, check := range report.Checks {
			printCheck(env, check, index > 0, report.Host)
		}
	}
	failures, warnings := tally(result)
	_, _ = fmt.Fprintf(env.Stdout, "\n%d %s, %d %s\n", failures, plural(failures, "failure"), warnings, plural(warnings, "warning"))
}

// printCheck prints one check; a peer's fix says which host to run it on.
func printCheck(env Env, check api.Check, peer bool, host string) {
	label := string(check.Area)
	if check.Subject != "" {
		label += " " + check.Subject
	}
	mark, ok := marks[check.Status]
	if !ok {
		mark = "✗"
	}
	_, _ = fmt.Fprintf(env.Stdout, "  %s %s: %s\n", mark, present.Line(label), present.Line(check.Summary))
	switch {
	case check.Fix == "":
	case peer:
		_, _ = fmt.Fprintf(env.Stdout, "      fix, on %s: %s\n", present.Line(host), present.Line(check.Fix))
	default:
		_, _ = fmt.Fprintf(env.Stdout, "      fix: %s\n", present.Line(check.Fix))
	}
}

func plural(count int, noun string) string {
	if count == 1 {
		return noun
	}
	return noun + "s"
}
