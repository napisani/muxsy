package sandbox

import (
	"database/sql"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// RestartTmux leaves a fresh session for a client to attach to on the new server.
func (s *Sandbox) RestartTmux() {
	s.t.Helper()
	s.Tmux("kill-server")
	// tmux can acknowledge kill-server before its listener stops accepting clients.
	s.Eventually(5*time.Second, func() (bool, string) {
		out, err := s.Command("tmux", "new-session", "-d", "-s", "fresh", "-x", "120", "-y", "40").CombinedOutput()
		if err != nil && !strings.Contains(string(out), "server exited unexpectedly") {
			s.t.Fatalf("start the new tmux server: %v\n%s", err, out)
		}
		return err == nil, string(out)
	})
}

// LoseSession saves a real layout and restarts the sandbox server before a UI restore.
func (s *Sandbox) LoseSession(name string) {
	s.t.Helper()
	s.NewSession(name)
	s.Client()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(s.State, "muxsy.db")+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			s.t.Error(err)
		}
	}()
	s.Eventually(30*time.Second, func() (bool, string) {
		var saved bool
		err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM layouts, json_each(body,'$.sessions') AS session WHERE slot='current' AND json_extract(session.value,'$.name')=?)`, name).Scan(&saved)
		if err != nil {
			s.t.Fatal(err)
		}
		return saved, "waiting for " + name + " to be saved"
	})
	s.RestartTmux()
}
