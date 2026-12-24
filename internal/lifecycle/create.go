package lifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/snapshot"
)

// Created is a Session that Create made. Warnings report hooks that failed
// without cancelling.
type Created struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Warnings []string `json:"warnings,omitempty"`
}

// CreateRequest is a Session to make on this host.
type CreateRequest struct {
	Name string
	// Dir is where it starts; empty is the multiplexer's default.
	Dir string
	// Unique makes Name the first one free (Names.Claim), which the hooks see.
	Unique bool
}

// Create makes the Session request asks for, unless ctx ends first, as while
// it waits for its name. The session.creating hooks run first and can cancel;
// the session.created hooks run once the Session exists.
func (manager *Manager) Create(ctx context.Context, request CreateRequest) (Created, error) {
	const on = host.Local
	sessions, err := mux.SessionsOf(manager.client)
	if err != nil {
		return Created{}, err
	}
	name, dir := request.Name, request.Dir
	release := func() {}
	if request.Unique {
		if name, release, err = manager.names.Claim(ctx, name); err != nil {
			return Created{}, err
		}
		defer release()
	}
	var warnings []string
	if manager.hooks != nil {
		result := SessionCreating.Fire(manager.hooks, Subject{Host: on, Name: name})[0]
		warnings = result.Warnings
		if result.Veto != "" {
			return Created{Warnings: warnings}, &hook.VetoError{Reason: result.Veto}
		}
	}
	made, shown, err := sessions.CreateSession(ctx, mux.SessionSpec{Name: name, Dir: dir})
	// The name is taken once the Session exists; the created hooks need not hold it.
	release()
	id := string(made)
	var exit *command.ExitError
	if errors.As(err, &exit) && exit.Stderr != "" {
		// The footer has room for the multiplexer's reason, not the command
		// that failed.
		return Created{Warnings: warnings}, fmt.Errorf("cannot create %q on %s: %s", name, on, exit.Stderr)
	}
	if err != nil {
		return Created{Warnings: warnings}, err
	}
	created := Created{ID: id, Name: snapshot.Printable(shown)}
	if manager.hooks != nil {
		subject := Subject{Host: on, ID: id, Name: created.Name}
		var pathsErr error
		subject.PanePaths, pathsErr = sessions.PanePaths(ctx, made)
		if pathsErr != nil {
			warnings = append(warnings, snapshot.Printable(fmt.Sprintf("read the new session's pane paths: %v", pathsErr)))
		}
		result := SessionCreated.Fire(manager.hooks, subject)[0]
		warnings = append(warnings, result.Warnings...)
	}
	created.Warnings = warnings
	return created, nil
}
