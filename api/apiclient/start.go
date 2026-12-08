package apiclient

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/napisani/muxsy/api"
)

// Starter starts a daemon and yields its exit, should it exit.
type Starter func() (<-chan error, error)

// startTimeout bounds how long a client waits for a daemon it starts.
const startTimeout = 5 * time.Second

// Connect dials the local daemon, starting one with start when none is
// listening; starters take turns, so two never start two daemons. A daemon
// older than this muxsy may lack what it needs, so it is refused.
func Connect(ctx context.Context, paths Paths, start Starter) (*Client, error) {
	client, err := connect(ctx, paths, start)
	if err == nil && client.Daemon.Before(api.Current) {
		_ = client.Close()
		return nil, &api.MismatchError{Client: api.Current, Daemon: client.Daemon}
	}
	return client, err
}

func connect(ctx context.Context, paths Paths, start Starter) (*Client, error) {
	// Only a directory this user owns makes the socket in it this user's daemon.
	if err := paths.Prepare(); err != nil {
		return nil, err
	}
	client, err := Dial(ctx, paths.Socket())
	if !errors.Is(err, ErrNoDaemon) {
		return client, err
	}
	deadline := time.Now().Add(startTimeout)
	lock, err := lockBefore(paths.StartLock(), deadline)
	if err != nil {
		return nil, fmt.Errorf("wait for another client starting the daemon: %w", err)
	}
	defer lock.Close()
	// The client that held the lock may have started one.
	if client, err := Dial(ctx, paths.Socket()); !errors.Is(err, ErrNoDaemon) {
		return client, err
	}
	exited, err := start()
	if err != nil {
		return nil, err
	}
	for {
		client, err := Dial(ctx, paths.Socket())
		if !errors.Is(err, ErrNoDaemon) {
			return client, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("the daemon did not listen on %s within %s", paths.Socket(), startTimeout)
		}
		select {
		case exitErr := <-exited:
			if exitErr != nil {
				return nil, fmt.Errorf("the daemon exited: %w", exitErr)
			}
			// It exits cleanly only when another daemon holds the lock, which
			// is about to listen.
			exited = nil
		case <-time.After(5 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
