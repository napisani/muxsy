package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
)

// localAttacher attaches this terminal to sessions of the multiplexer this
// host's daemon watches, or says why that multiplexer cannot.
func localAttacher(multiplexer string) (mux.Attacher, error) {
	newBackend, err := backendFor(multiplexer)
	if err != nil {
		return nil, err
	}
	return mux.AttacherOf(newBackend(command.Local{}))
}

// runAttachClient becomes the multiplexer client of a window another host
// opened onto this one: it tells this host's daemon its pid, which the
// client keeps across exec, then attaches where the daemon says.
func runAttachClient(env environment, args []string) int {
	if len(args) != 2 || args[0] != "--id" {
		usage(env.stderr)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	paths, err := apiclient.DefaultPaths()
	var client *apiclient.Client
	if err == nil {
		client, err = apiclient.Connect(ctx, paths, startDaemon(paths))
	}
	var registered api.ClientRegisterResult
	var hello api.Hello
	if err == nil {
		registered, err = client.RegisterClient(ctx, api.ClientRegisterParams{ID: args[1], PID: os.Getpid()})
		_ = client.Close()
	}
	if err == nil {
		hello, err = apiclient.FetchHello(ctx, paths.Socket())
	}
	if err != nil {
		_, _ = fmt.Fprintf(env.stderr, "muxsy: the daemon on this host is unavailable: %v\n", err)
		return 1
	}
	attacher, err := localAttacher(api.WatchedMultiplexer(hello.Multiplexer))
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	attach, err := attacher.Attach(mux.SessionID(registered.Session))
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	environ := make([]string, 0, len(os.Environ()))
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if !slices.Contains(attach.Unset, name) {
			environ = append(environ, variable)
		}
	}
	err = syscall.Exec(attach.Path, attach.Args, environ)
	_, _ = fmt.Fprintf(env.stderr, "muxsy: run %s: %v\n", attach.Path, err)
	return 1
}

// The reconnect loop's wait grows from firstRetry to lastRetry, and starts
// over once a connection lasted stableAttach. An attach that fails within
// failedStart gives way to the fallback, if there is one.
const (
	firstRetry   = time.Second
	lastRetry    = 30 * time.Second
	stableAttach = 30 * time.Second
	failedStart  = 10 * time.Second
)

// runHostWindow runs a window's attach to peer, again after it ends: a
// dropped connection says so on screen and reconnects with backoff. Keys
// typed while it was down are dropped rather than sent to the new one.
func runHostWindow(env environment, args []string) int {
	if len(args) < 3 || args[1] != "--" {
		usage(env.stderr)
		return 2
	}
	peer, argv := args[0], args[2:]
	var fallback []string
	if index := slices.Index(argv, host.FallbackSeparator); index >= 0 {
		argv, fallback = argv[:index], argv[index+1:]
	}
	retry := firstRetry
	for {
		discardInput(os.Stdin)
		started := time.Now()
		err := command.Interact(argv, os.Stdin, env.stdout, env.stderr)
		lasted := time.Since(started)
		if lasted > stableAttach {
			retry = firstRetry
		}
		if err != nil && lasted < failedStart && len(fallback) > 0 {
			_, _ = fmt.Fprintf(env.stderr, "\r\nmuxsy: %s could not attach (%v); using %s\r\n", argv[0], err, fallback[0])
			argv, fallback = fallback, nil
			continue
		}
		reportDrop(env.stderr, peer, err, retry)
		time.Sleep(retry)
		retry = min(retry*2, lastRetry)
	}
}

func reportDrop(w io.Writer, peer string, err error, retry time.Duration) {
	reason := "it ended"
	if err != nil {
		reason = err.Error()
	}
	_, _ = fmt.Fprintf(w, "\r\nmuxsy: the connection to %s closed (%s); reconnecting in %s\r\n", peer, reason, retry)
}
