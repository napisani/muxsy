package daemon

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/snapshot"
)

func TestRemoveWidgetAndLibrarySourceIndependently(t *testing.T) {
	t.Parallel()
	_, s, _, _ := linked(api.Current)
	s.deps.WidgetSource = t.TempDir()
	cache := t.TempDir()
	if err := s.widgets.restore(cache, "boot"); err != nil {
		t.Fatal(err)
	}
	row := snapshot.Session{ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%1"}}}}}
	s.deps.Snapshots = fakeSnapshots{All: []snapshot.Session{row, {ID: "$2", ShortID: "s2"}}}
	browser := context.WithValue(t.Context(), pairingKindKey{}, api.PairBrowser)
	ref, err := s.addWidget(api.WidgetOpenParams{Title: "Poll", HTML: "original"}, widgetEntry{
		Session: widgetTarget(row), Widget: api.Widget{Pane: "%1"},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.saveWidget(browser, ref)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.widgetTemplates(browser, struct{}{})
	if err != nil || len(list.Templates) != 1 {
		t.Fatalf("library: %+v %v", list, err)
	}
	entry := list.Templates[0]
	remove := api.WidgetRemoveParams{WidgetRef: ref, Session: "s1"}
	if s.removeWidget(t.Context(), remove) == nil {
		t.Fatal("unpaired removal")
	}
	wrong := remove
	wrong.Session = "s2"
	if s.removeWidget(browser, wrong) == nil {
		t.Fatal("removed from another session")
	}
	wrong = remove
	wrong.Expected++
	if s.removeWidget(browser, wrong) == nil {
		t.Fatal("removed unseen state")
	}
	wrong = remove
	wrong.Revision++
	if s.removeWidget(browser, wrong) == nil {
		t.Fatal("removed another revision")
	}
	if err := s.removeWidget(browser, remove); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cache, ref.ID+".json")); !os.IsNotExist(err) {
		t.Fatalf("session file after removal: %v", err)
	}
	use := api.WidgetUseParams{Session: "s1", Pane: "%1", Template: saved.Template}
	if _, err := s.useWidget(browser, use); err == nil {
		t.Fatal("created a fresh copy without the listed digest")
	}
	use.Digest = entry.Digest
	copyRef, err := s.useWidget(browser, use)
	if err != nil || copyRef.ID == ref.ID {
		t.Fatalf("reopen after removal: %+v %v", copyRef, err)
	}
	if s.removeLibraryWidget(t.Context(), entry) == nil {
		t.Fatal("unpaired library deletion")
	}
	folder := filepath.Join(s.deps.WidgetSource, entry.Template)
	if err := os.Symlink(folder, filepath.Join(s.deps.WidgetSource, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alias", "../poll"} {
		invalid := entry
		invalid.Template = id
		if s.removeLibraryWidget(browser, invalid) == nil {
			t.Fatalf("deleted through %s", id)
		}
	}
	html := filepath.Join(folder, "index.html")
	if err := os.WriteFile(html, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if s.removeLibraryWidget(browser, entry) == nil {
		t.Fatal("deleted a modified widget")
	}
	if err := os.WriteFile(html, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(folder, "open.py")
	if err := os.WriteFile(helper, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	// The first cache write succeeds, but the second cannot replace a directory.
	second, err := s.addWidget(api.WidgetOpenParams{Title: "Poll", HTML: "original"}, widgetEntry{
		Session: widgetTarget(row), Widget: api.Widget{Pane: "%1"},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.saveWidget(browser, second); err != nil {
		t.Fatal(err)
	}
	block := filepath.Join(cache, second.ID+".json")
	if err := os.Rename(block, block+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(block, 0700); err != nil {
		t.Fatal(err)
	}
	if s.removeLibraryWidget(browser, entry) == nil {
		t.Fatal("library removal succeeded with an unwritable cache entry")
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(block+".bak", block); err != nil {
		t.Fatal(err)
	}
	var afterFailure widgetStore
	if err := afterFailure.restore(cache, "boot"); err != nil {
		t.Fatal(err)
	}
	type link struct {
		libraryID string
		blank     bool
	}
	want := map[string]link{copyRef.ID: {entry.Template, true}, second.ID: {entry.Template, false}}
	for _, entries := range [][]widgetEntry{afterFailure.entries, s.widgets.entries} {
		got := make(map[string]link)
		for _, e := range entries {
			got[e.ID] = link{e.Template, e.Blank}
		}
		if !maps.Equal(got, want) {
			t.Fatalf("links after failed removal: got %+v, want %+v", got, want)
		}
	}
	if src, err := s.readTemplate(entry.Template); err != nil || src.digest != entry.Digest {
		t.Fatalf("failed removal changed library files: %v", err)
	}
	if err := s.removeWidget(browser, api.WidgetRemoveParams{WidgetRef: second, Session: "s1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.removeLibraryWidget(browser, entry); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(folder)
	if err != nil || len(files) != 1 || files[0].Name() != "open.py" {
		t.Fatalf("remaining files: %v %v", files, err)
	}
	var restored widgetStore
	if err := restored.restore(cache, "boot"); err != nil {
		t.Fatal(err)
	}
	if len(restored.entries) != 1 || restored.entries[0].WidgetRef != copyRef ||
		restored.entries[0].Template != "" || restored.entries[0].Blank || restored.entries[0].HTML != "original" {
		t.Fatalf("library removal damaged the session: %+v", restored.entries)
	}
}

func TestReaddWidgetWithOccupiedLibraryFolders(t *testing.T) {
	t.Parallel()
	_, s, _, _ := linked(api.Current)
	s.deps.WidgetSource = t.TempDir()
	e := widgetEntry{Widget: api.Widget{Title: "Chart", HTML: "one"}}
	if _, err := s.exportWidget(e); err != nil {
		t.Fatal(err)
	}
	e.HTML = "two"
	saved, err := s.exportWidget(e)
	if err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(s.deps.WidgetSource, saved.Template, "helper")
	if err := os.WriteFile(helper, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	src, err := s.readTemplate(saved.Template)
	if err != nil {
		t.Fatal(err)
	}
	browser := context.WithValue(t.Context(), pairingKindKey{}, api.PairBrowser)
	if err := s.removeLibraryWidget(browser, api.WidgetLibraryEntry{WidgetTemplate: saved, Digest: src.digest}); err != nil {
		t.Fatal(err)
	}
	again, err := s.exportWidget(e)
	if err != nil || again.Template == saved.Template {
		t.Fatalf("re-add: %+v %v", again, err)
	}
	if got, err := s.exportWidget(e); err != nil || got != again {
		t.Fatalf("duplicate after retry: %+v %v", got, err)
	}
	if body, err := os.ReadFile(helper); err != nil || string(body) != "keep" {
		t.Fatalf("helper: %s %v", body, err)
	}
}

func TestWidgetsBelongToTheCallingRunAndLiveSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", filepath.Join(dir, "state"))
	here, s, _, _ := linked(api.Current)
	s.deps.WidgetSource = filepath.Join(dir, "saved")

	s.deps.Agents = agents.NewTracker(nil, map[string]agents.Agent{"a1": {PID: 42, Pane: "%1"}}, 1, time.Now)
	s.deps.Snapshots = fakeSnapshots{All: []snapshot.Session{{Instance: "one", ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%1"}}}}}, {ID: "$2", ShortID: "s2", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%2"}}}}}}}
	ctx := context.WithValue(t.Context(), peerKey{}, []int{42})
	open := api.WidgetOpenParams{HTML: "<p>Vote</p>", Title: "Vote", Data: json.RawMessage(`{"question":"private"}`)}
	if _, err := s.openWidget(ctx, open); err == nil {
		t.Fatal("accepted a widget before the first successful boot lookup")
	}
	if err := s.widgets.restore(filepath.Join(dir, "temp"), "server1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.openWidget(t.Context(), open); err == nil {
		t.Fatal("accepted unknown caller")
	}
	open.Run = "a2"
	if _, err := s.openWidget(ctx, open); err == nil {
		t.Fatal("spoofed another run")
	}
	open.Run = ""
	ref, err := s.openWidget(ctx, open)
	if err != nil {
		t.Fatal(err)
	}
	query := api.WidgetListParams{Host: "supermicro", Session: "s1"}
	read := func() []api.Widget {
		result, err := call(here, api.MethodWidgetList, query)
		list, ok := result.(api.WidgetList)
		if err != nil || !ok {
			t.Fatalf("list: %+v %v", result, err)
		}
		return list.Widgets
	}
	if w := read(); len(w) != 1 || w[0].Run != "a1" || w[0].Pane != "%1" {
		t.Fatalf("bad binding %+v", w)
	}
	state := api.WidgetStateParams{WidgetRef: ref, Host: "supermicro", State: json.RawMessage(`{"v":"secret"}`)}
	if _, err := call(here, api.MethodWidgetState, state); err != nil {
		t.Fatal(err)
	}
	if _, err := call(here, api.MethodWidgetState, state); err == nil {
		t.Fatal("stale overwrite")
	}
	if w := read()[0]; w.Version != 1 || string(w.State) != string(state.State) {
		t.Fatalf("shared snapshot: %+v", w)
	}
	if choices, err := s.widgetTemplates(t.Context(), struct{}{}); err != nil || len(choices.Templates) != 0 {
		t.Fatalf("unsaved library: %+v %v", choices, err)
	}
	if _, err := os.Stat(s.deps.WidgetSource); !os.IsNotExist(err) {
		t.Fatal("unsaved widget wrote into the library")
	}
	var restored widgetStore

	if err := restored.restore(filepath.Join(dir, "temp"), "server1"); err != nil {
		t.Fatal(err)
	}
	if len(restored.entries) != 1 || restored.entries[0].Session != s.widgets.entries[0].Session || string(restored.entries[0].State) != string(state.State) || restored.entries[0].Version != 1 {
		t.Fatalf("lost on daemon restart: %+v", restored.entries)
	}
	query.Session = "s2"
	if len(read()) != 0 {
		t.Fatal("leaked to another session")
	}
	browser := context.WithValue(t.Context(), pairingKindKey{}, api.PairBrowser)
	if _, err := s.saveWidget(ctx, ref); err == nil {
		t.Fatal("agent saved template")
	}
	saved, err := s.saveWidget(browser, ref)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Template != "vote" {
		t.Fatalf("template ID: %q", saved.Template)
	}
	folder := filepath.Join(s.deps.WidgetSource, saved.Template)
	html, err := os.ReadFile(filepath.Join(folder, "index.html"))
	if err != nil || string(html) != open.HTML {
		t.Fatalf("html: %s %v", html, err)
	}
	body, err := os.ReadFile(filepath.Join(folder, "widget.json"))
	if err != nil || strings.Contains(string(body), "private") || strings.Contains(string(body), "secret") || strings.Contains(string(body), "run") {
		t.Fatalf("export: %s %v", body, err)
	}
	source, err := s.readTemplate(saved.Template)
	if err != nil {
		t.Fatal(err)
	}
	use := api.WidgetUseParams{Session: "s2", Pane: "%2", Template: saved.Template, Digest: source.digest, Data: json.RawMessage(`{"fresh":true}`)}
	if _, err := s.useWidget(ctx, use); err == nil {
		t.Fatal("agent opened widget in another session")
	}
	use.Run = "a1"
	if _, err := s.useWidget(browser, use); err == nil {
		t.Fatal("wrong session for run")
	}
	mine := use
	mine.Session, mine.Pane, mine.Data = "s1", "%1", nil
	copied, err := s.useWidget(browser, mine)
	if err != nil || copied.ID != ref.ID {
		t.Fatalf("choosing a saved widget should return to the open one: %+v %v", copied, err)
	}
	filled, err := s.openWidget(ctx, api.WidgetOpenParams{WidgetRef: copied, Data: json.RawMessage(`{"filled":true}`)})
	if err != nil || filled.ID != copied.ID || filled.Revision != copied.Revision+1 {
		t.Fatalf("the agent could not update it by id: %+v %v", filled, err)
	}
	query.Session = "s1"
	if w := read(); len(w) != 1 || w[0].HTML != open.HTML || w[0].Title != "Vote" || string(w[0].Data) != `{"filled":true}` {
		t.Fatalf("new data changed more than its data: %+v", w)
	}
	edited := api.WidgetOpenParams{WidgetRef: api.WidgetRef{ID: copied.ID}, Edits: []api.WidgetEdit{{Old: "Vote", New: "Poll"}}}
	if _, err := s.openWidget(ctx, edited); err != nil {
		t.Fatal(err)
	}
	if _, err := s.openWidget(ctx, edited); err == nil {
		t.Fatal("accepted an edit of text that is not there")
	}
	report := api.WidgetReportParams{WidgetRef: api.WidgetRef{ID: copied.ID, Revision: filled.Revision + 1}, Host: "supermicro", Error: "boom"}
	for range 2 {
		if _, err := call(here, api.MethodWidgetReport, report); err != nil {
			t.Fatal(err)
		}
	}
	listed, err := s.readWidgets(ctx, api.WidgetReadParams{})
	if err != nil || len(listed.Widgets) != 1 || listed.Widgets[0].HTML != "" || len(listed.Widgets[0].Errors) != 1 {
		t.Fatalf("listing: %+v %v", listed, err)
	}
	whole, err := s.readWidgets(ctx, api.WidgetReadParams{ID: copied.ID})
	if err != nil || len(whole.Widgets) != 1 || whole.Widgets[0].HTML != "<p>Poll</p>" || string(whole.Widgets[0].Data) != `{"filled":true}` {
		t.Fatalf("reading one: %+v %v", whole, err)
	}
	if whole.Widgets[0].Template != "" {
		t.Fatal("a widget whose source changed still passes for the saved one")
	}
	if title, err := s.widgetTitle(copied.ID, "%1"); err != nil || title != "Vote" {
		t.Fatalf("title %q %v", title, err)
	}
	if _, err := s.widgetTitle(copied.ID, "%2"); err == nil {
		t.Fatal("named a widget of another session")
	}
	query.Session = "s2"
	use.Run = ""
	if _, err := s.useWidget(browser, use); err != nil {
		t.Fatal(err)
	}
	if items := read(); len(items) != 1 || items[0].Run != "" || items[0].ID == ref.ID || string(items[0].State) != "{}" || string(items[0].Data) != string(use.Data) {
		t.Fatalf("wrong fresh widget %+v", items)
	}
	// An agent that opens the template fills the blank copy, once.
	blank := read()[0].ID
	s.deps.Agents = agents.NewTracker(nil, map[string]agents.Agent{"a1": {PID: 42, Pane: "%1"}, "a2": {PID: 43, Pane: "%2"}}, 2, time.Now)
	second := context.WithValue(t.Context(), peerKey{}, []int{43})
	for want := range 2 {
		opened, err := s.openWidget(second, api.WidgetOpenParams{Template: saved.Template, Data: json.RawMessage(`{"n":1}`)})
		if err != nil || (opened.ID == blank) != (want == 0) || len(read()) != want+1 {
			t.Fatalf("open %d: %+v %v, %d widgets", want, opened, err, len(read()))
		}
	}
	open.WidgetRef = api.WidgetRef{ID: ref.ID}
	open.HTML = "<b>revised</b>"
	revised, err := s.openWidget(ctx, open)
	if err != nil {
		t.Fatal(err)
	}
	another, err := s.saveWidget(browser, revised)
	if err != nil || another.Template == saved.Template {
		t.Fatalf("overwrote the original: %+v %v", another, err)
	}
	again, err := s.saveWidget(browser, revised)
	if err != nil || again != another {
		t.Fatalf("duplicate save: %+v %v", again, err)
	}
	if _, err := s.readTemplate("../vote"); err == nil {
		t.Fatal("accepted a path")
	}
	if err := os.Symlink(folder, filepath.Join(s.deps.WidgetSource, "alias")); err != nil {
		t.Fatal(err)
	}
	templates, err := s.widgetTemplates(browser, struct{}{})
	if err != nil || len(templates.Templates) != 2 {
		t.Fatalf("library: %+v %v", templates, err)
	}
	open.WidgetRef = ref
	if _, err := s.openWidget(ctx, open); err == nil {
		t.Fatal("accepted stale edit")
	}
	state.Expected = 1
	if _, err := call(here, api.MethodWidgetState, state); err == nil {
		t.Fatal("accepted revoked channel")
	}
	s.widgets.prune([]api.Session{{ShortID: "s1", ID: "$1", Instance: "two"}}, time.Now())

	var reopened widgetStore
	if err := reopened.restore(filepath.Join(dir, "temp"), "server1"); err != nil {
		t.Fatal(err)
	}
	if len(reopened.entries) != 0 {
		t.Fatal("closed widgets came back")
	}
	query.Session = "s1"
	if len(read()) != 0 {
		t.Fatal("instance survived session reuse")
	}
	if _, err := s.openWidget(ctx, api.WidgetOpenParams{Template: saved.Template}); err != nil {
		t.Fatal(err)
	}
	if w := read()[0]; w.HTML != "<p>Vote</p>" || string(w.State) != "{}" || string(w.Data) != "null" || w.ID == ref.ID {
		t.Fatalf("template leaked instance %+v", w)
	}

	if err := restored.restore(filepath.Join(dir, "temp"), "server2"); err != nil {
		t.Fatal(err)
	}
	if len(restored.entries) != 0 {
		t.Fatal("cache survived multiplexer restart")
	}

	if err := restored.restore(filepath.Join(dir, "temp"), "server1"); err != nil {
		t.Fatal(err)
	}
	if len(restored.entries) != 0 {
		t.Fatal("stale files left after reboot")
	}
}
