package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/napisani/muxsy/api"
)

func TestFeedbackInboxReservesTheLastSlotOnce(t *testing.T) {
	dir := t.TempDir()
	for i := range maxFeedbackNotes - 1 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%032x.md", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var inbox feedbackInbox
	results := make(chan error, 2)
	for _, id := range []string{strings.Repeat("a", 32), strings.Repeat("b", 32)} {
		go func() {
			results <- inbox.save(t.Context(), func() bool { return true }, dir, id, []byte("report"))
		}()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if refusal, ok := errors.AsType[*api.Error](second); first != nil || !ok || !strings.Contains(refusal.Message, "full") {
		t.Fatalf("expected one save and one full inbox, got %v and %v", first, second)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != maxFeedbackNotes {
		t.Fatalf("expected %d notes, got %d: %v", maxFeedbackNotes, len(entries), err)
	}
	if err := os.Rename(filepath.Join(dir, entries[0].Name()), filepath.Join(t.TempDir(), "archived.md")); err != nil {
		t.Fatal(err)
	}
	if err := inbox.save(t.Context(), func() bool { return true }, dir, strings.Repeat("c", 32), []byte("another report")); err != nil {
		t.Fatal(err)
	}
}

func TestFeedbackRateLimitAllowsRetriesAndExpires(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var inbox feedbackInbox
		save := func(i int) error {
			return inbox.save(t.Context(), func() bool { return true }, dir, fmt.Sprintf("%032x", i), []byte("report"))
		}
		for i := range feedbackPerMinute {
			if err := save(i); err != nil {
				t.Fatal(err)
			}
		}
		if err := save(0); err != nil {
			t.Fatalf("identical retry: %v", err)
		}
		if refusal, ok := errors.AsType[*api.Error](save(feedbackPerMinute)); !ok || !strings.Contains(refusal.Message, "minute") {
			t.Fatalf("expected a rate limit, got %v", refusal)
		}
		time.Sleep(time.Minute)
		if err := save(feedbackPerMinute); err != nil {
			t.Fatal(err)
		}
	})
}

func TestFeedbackRechecksPermissionBeforePublication(t *testing.T) {
	for _, cancelRequest := range []bool{false, true} {
		dir := t.TempDir()
		ctx, cancel := context.WithCancel(t.Context())
		var inbox feedbackInbox
		checks := 0
		enabled := func() bool {
			checks++
			if checks == 1 {
				return true
			}
			if cancelRequest {
				cancel()
			}
			return cancelRequest
		}
		err := inbox.save(ctx, enabled, dir, strings.Repeat("a", 32), []byte("report"))
		cancel()
		if cancelRequest {
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected cancellation, got %v", err)
			}
		} else {
			assertFeedbackError(t, err, api.CodeDisabled)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 || len(inbox.recent) != 0 {
			t.Fatalf("refused note left files or consumed capacity: %v, %v, %v", entries, err, inbox.recent)
		}
	}
}

func TestDevFeedbackRequiresBrowserAndLiveOptIn(t *testing.T) {
	state := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", state)
	config := settingValues{}
	s := New(Deps{Self: "lab", Version: "build-1", UIConfig: config, Logger: slog.New(slog.DiscardHandler)})
	browser := context.WithValue(t.Context(), pairingKindKey{}, api.PairBrowser)
	peer := context.WithValue(t.Context(), pairingKindKey{}, api.PairPeer)
	p := api.UIFeedbackParams{
		ID: strings.Repeat("a", 32), Message: "A report\n# Not a heading",
		Context: api.FeedbackContext{CapturedAt: time.Now(), View: "inbox", Layout: "tablet", Width: 800, Height: 600},
	}
	refused := func(ctx context.Context, code int) {
		t.Helper()
		var rpcErr *api.Error
		if err := s.uiFeedback(ctx, p); !errors.As(err, &rpcErr) || rpcErr.Code != code {
			t.Fatalf("wanted refusal %d, got %v", code, err)
		}
	}
	refused(browser, api.CodeDisabled)
	config["dev_feedback"] = true
	refused(peer, api.CodeDisabled)
	refused(t.Context(), api.CodeDisabled)
	valid := p.ID
	p.ID = "../escape"
	refused(browser, api.CodeInvalidParams)
	p.ID = valid
	p.Context.Layout = "guess"
	refused(browser, api.CodeInvalidParams)
	p.Context.Layout = "tablet"
	dir := filepath.Join(state, "feedback")
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused submissions must not create an inbox: %v", err)
	}
	if err := s.uiFeedback(browser, p); err != nil {
		t.Fatal(err)
	}
	s.deps.Version = "other-build"
	if err := s.uiFeedback(browser, p); err != nil {
		t.Fatalf("retry after upgrade: %v", err)
	}
	p.Message = "another report"
	refused(browser, api.CodeInvalidParams)
	config["dev_feedback"] = false
	refused(browser, api.CodeDisabled)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one note, got %v, %v", entries, err)
	}
	path := filepath.Join(dir, p.ID+".md")
	for _, name := range []string{dir, path} {
		if info, err := os.Stat(name); err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("%s not private: %v %v", name, info, err)
		}
	}
	note, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(note), "A report\n    # Not a heading") || !strings.Contains(string(note), "build-1") {
		t.Fatalf("original report not preserved: %s, %v", note, err)
	}
}
