package daemon

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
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

func TestWidgetPagesKeepLargeDocumentsOutOfStateUpdates(t *testing.T) {
	t.Parallel()
	var s Server
	var e widgetEntry
	open := api.WidgetOpenParams{Title: "Chart", HTML: strings.Repeat("<", 1<<20), Data: json.RawMessage(`"` + strings.Repeat("x", (256<<10)-2) + `"`)}
	if err := s.reviseWidget(&e, open, false, ""); err != nil {
		t.Fatal(err)
	}
	e.ID = "one"
	e.State = json.RawMessage(`{"ok":true}`)
	e.Version = 3
	list := api.WidgetList{Generation: "g", Widgets: []api.Widget{e.Widget, e.Widget, e.Widget}}
	if _, err := widgetPage(list, false, "", 0); err == nil {
		t.Fatal("unbounded whole-list response")
	}
	index, err := widgetPage(list, true, "", 0)
	if err != nil || len(index.Index) != 3 || index.Widgets != nil || index.Index[0].Version != 3 {
		t.Fatalf("index %+v %v", index, err)
	}
	state, err := widgetPage(list, false, "one", e.Revision)
	if err != nil || len(state.Widgets) != 1 || state.Widgets[0].HTML != "" || state.Widgets[0].Data != nil || string(state.Widgets[0].State) != string(e.State) {
		t.Fatal("expected state only", err)
	}
	full, err := widgetPage(list, false, "one", 0)
	if err != nil || len(full.Widgets) != 1 || full.Widgets[0].HTML != open.HTML || len(full.Widgets[0].Data) != len(open.Data) {
		t.Fatal("missing document", err)
	}
	if _, err := widgetPage(list, false, "removed", 0); err == nil {
		t.Fatal("missing widget read as empty")
	}
	open.HTML += "!"
	if err := s.reviseWidget(&e, open, false, ""); err == nil {
		t.Fatal("oversize HTML accepted")
	}
	open.HTML = "ok"
	open.Data = append(open.Data, ' ')
	if err := s.reviseWidget(&e, open, false, ""); err == nil {
		t.Fatal("oversize data accepted")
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
	state := api.WidgetStateParams{WidgetRef: ref, Host: "supermicro", Patch: json.RawMessage(`{"v":"secret"}`)}
	if _, err := call(here, api.MethodWidgetState, state); err != nil {
		t.Fatal(err)
	}
	if w := read()[0]; w.Version != 1 || string(w.State) != string(state.Patch) {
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
	if len(restored.entries) != 1 || restored.entries[0].Session != s.widgets.entries[0].Session || string(restored.entries[0].State) != string(state.Patch) || restored.entries[0].Version != 1 {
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
	if title, err := s.widgetTitle(t.Context(), copied.ID, "%1"); err != nil || title != "Vote" {
		t.Fatalf("title %q %v", title, err)
	}
	if _, err := s.widgetTitle(t.Context(), copied.ID, "%2"); err == nil {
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

func TestChangesToDifferentKeysOfAWidgetsStateBothLand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", filepath.Join(dir, "state"))
	_, s, _, _ := linked(api.Current)
	s.deps.Agents = agents.NewTracker(nil, map[string]agents.Agent{"a1": {PID: 42, Pane: "%1"}, "a2": {PID: 43, Pane: "%2"}}, 2, time.Now)
	s.deps.Snapshots = fakeSnapshots{All: []snapshot.Session{
		{Instance: "one", ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%1"}}}}},
		{Instance: "one", ID: "$2", ShortID: "s2", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%2"}}}}},
	}}
	if err := s.widgets.restore(filepath.Join(dir, "temp"), "server1"); err != nil {
		t.Fatal(err)
	}
	author := context.WithValue(t.Context(), peerKey{}, []int{42})
	ref, err := s.openWidget(author, api.WidgetOpenParams{Title: "List", HTML: "<p>List</p>"})
	if err != nil {
		t.Fatal(err)
	}
	// Two browsers that both read version 0 each tick a different item.
	for _, patch := range []string{`{"done":{"a":true}}`, `{"done":{"b":true}}`} {
		if _, err := s.setWidgetState(t.Context(), api.WidgetStateParams{WidgetRef: ref, Patch: json.RawMessage(patch)}); err != nil {
			t.Fatalf("%s: %v", patch, err)
		}
	}
	changed, err := s.mergeWidgetState(author, api.WidgetMergeParams{ID: ref.ID, Patch: json.RawMessage(`{"done":{"a":null},"note":"checked"}`)})
	if err != nil || string(changed.State) != `{"done":{"b":true},"note":"checked"}` || changed.Version != 3 {
		t.Fatalf("the agent's change: %+v %v", changed, err)
	}
	if kept, err := s.findWidget(ref); err != nil || string(kept.State) != string(changed.State) || kept.Revision != ref.Revision {
		t.Fatalf("a state change must not revise the widget: %+v %v", kept.Widget, err)
	}
	other := context.WithValue(t.Context(), peerKey{}, []int{43})
	if _, err := s.mergeWidgetState(other, api.WidgetMergeParams{ID: ref.ID, Patch: json.RawMessage(`{"x":1}`)}); err == nil {
		t.Fatal("an agent changed a widget of another Session")
	}
	large := json.RawMessage(`{"big":"` + strings.Repeat("x", 512<<10) + `"}`)
	if got, err := s.setWidgetState(t.Context(), api.WidgetStateParams{WidgetRef: ref, Patch: large}); err != nil || len(got.State) < len(large) {
		t.Fatalf("half a MiB: %d bytes, %v", len(got.State), err)
	}
	for name, bad := range map[string]api.WidgetStateParams{
		"no patch":      {WidgetRef: ref},
		"not an object": {WidgetRef: ref, Patch: json.RawMessage(`[1]`)},
		"too large":     {WidgetRef: ref, Patch: json.RawMessage(`{"big":"` + strings.Repeat("x", 1<<20) + `"}`)},
	} {
		if _, err := s.setWidgetState(t.Context(), bad); err == nil {
			t.Errorf("accepted a change with %s", name)
		}
	}
}

func TestASavedWidgetOpensUnderATitleOfTheAgentsOwn(t *testing.T) {
	t.Parallel()
	_, s, _, _ := linked(api.Current)
	s.deps.WidgetSource = t.TempDir()
	if err := s.widgets.restore(t.TempDir(), "boot"); err != nil {
		t.Fatal(err)
	}
	row := snapshot.Session{ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%1"}}}}}
	s.deps.Snapshots = fakeSnapshots{All: []snapshot.Session{row}}
	owner := widgetEntry{Session: widgetTarget(row), Widget: api.Widget{Pane: "%1"}}
	first, err := s.addWidget(api.WidgetOpenParams{Title: "Poll", HTML: "<p>poll</p>"}, owner, "")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.saveWidget(context.WithValue(t.Context(), pairingKindKey{}, api.PairBrowser), first)
	if err != nil {
		t.Fatal(err)
	}
	titled, err := s.addWidget(api.WidgetOpenParams{Template: saved.Template, Title: "Release poll"}, owner, "")
	if err != nil {
		t.Fatal(err)
	}
	if opened, err := s.findWidget(titled); err != nil || opened.Title != "Release poll" || opened.HTML != "<p>poll</p>" || opened.Template != saved.Template {
		t.Fatalf("opened %+v: %v", opened.Widget, err)
	}
	if _, err := s.addWidget(api.WidgetOpenParams{Template: saved.Template, HTML: "<p>mine</p>"}, owner, ""); err == nil {
		t.Fatal("accepted a saved widget together with HTML")
	}
}

func TestEveryVersionOfAWidgetsHTMLIsKeptForItsAgent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", filepath.Join(dir, "state"))
	_, s, _, _ := linked(api.Current)
	s.deps.Agents = agents.NewTracker(nil, map[string]agents.Agent{"a1": {PID: 42, Pane: "%1"}}, 1, time.Now)
	s.deps.Snapshots = fakeSnapshots{All: []snapshot.Session{{Instance: "one", ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%1"}}}}}}}
	if err := s.widgets.restore(filepath.Join(dir, "temp"), "server1"); err != nil {
		t.Fatal(err)
	}
	author := context.WithValue(t.Context(), peerKey{}, []int{42})
	ref, err := s.openWidget(author, api.WidgetOpenParams{Title: "Plan", HTML: "<p>first</p>"})
	if err != nil {
		t.Fatal(err)
	}
	revise := func(p api.WidgetOpenParams) {
		t.Helper()
		p.ID = ref.ID
		if _, err := s.openWidget(author, p); err != nil {
			t.Fatal(err)
		}
	}
	revise(api.WidgetOpenParams{HTML: "<p>second</p>"})
	revise(api.WidgetOpenParams{Data: json.RawMessage(`{"n":1}`)})
	revise(api.WidgetOpenParams{Edits: []api.WidgetEdit{{Old: "second", New: "third"}}})
	read := func(revision uint64) api.Widget {
		t.Helper()
		list, err := s.readWidgets(author, api.WidgetReadParams{ID: ref.ID, Revision: revision})
		if err != nil || len(list.Widgets) != 1 {
			t.Fatalf("revision %d: %+v %v", revision, list, err)
		}
		return list.Widgets[0]
	}
	// New data alone keeps the HTML, so it keeps no version.
	if now := read(0); now.Revision != 4 || now.HTML != "<p>third</p>" || !slices.Equal(now.Versions, []uint64{1, 3}) || now.Opened.IsZero() {
		t.Fatalf("the newest: %+v", now)
	}
	if first := read(1); first.HTML != "<p>first</p>" || first.Revision != 4 {
		t.Fatalf("the first version: %+v", first)
	}
	if second := read(3); second.HTML != "<p>second</p>" {
		t.Fatalf("the version before the edit: %+v", second)
	}
	if _, err := s.readWidgets(author, api.WidgetReadParams{ID: ref.ID, Revision: 2}); err == nil {
		t.Fatal("answered a revision whose HTML was never its own")
	}
	var restored widgetStore
	if err := restored.restore(filepath.Join(dir, "temp"), "server1"); err != nil || len(restored.entries) != 1 || len(restored.entries[0].Kept) != 2 {
		t.Fatalf("versions lost on a daemon restart: %+v %v", restored.entries, err)
	}
	for range keptVersions + 5 {
		revise(api.WidgetOpenParams{HTML: "<p>" + rand.Text() + "</p>"})
	}
	if many := read(0); len(many.Versions) != keptVersions {
		t.Fatalf("kept %d versions, want the newest %d", len(many.Versions), keptVersions)
	}
}

func TestAnAgentRunsCodeInAFrameThatHasItsWidgetOpen(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", filepath.Join(dir, "state"))
	_, s, _, _ := linked(api.Current)
	s.deps.Agents = agents.NewTracker(nil, map[string]agents.Agent{"a1": {PID: 42, Pane: "%1"}, "a2": {PID: 43, Pane: "%2"}}, 2, time.Now)
	s.deps.Snapshots = fakeSnapshots{All: []snapshot.Session{
		{Instance: "one", ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%1"}}}}},
		{Instance: "one", ID: "$2", ShortID: "s2", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%2"}}}}},
	}}
	if err := s.widgets.restore(filepath.Join(dir, "temp"), "server1"); err != nil {
		t.Fatal(err)
	}
	author := context.WithValue(t.Context(), peerKey{}, []int{42})
	ref, err := s.openWidget(author, api.WidgetOpenParams{Title: "List", HTML: "<p>List</p>"})
	if err != nil {
		t.Fatal(err)
	}
	if listed, err := s.widgetFrames(author, api.WidgetFramesParams{ID: ref.ID}); err != nil || len(listed.Frames) != 0 {
		t.Fatalf("frames before any browser opened it: %+v %v", listed, err)
	}
	if ran, err := s.runInWidget(author, api.WidgetRunParams{ID: ref.ID, Frame: "frame0001", Code: "return 1"}); err != nil || ran.OK || ran.Error == "" {
		t.Fatalf("code for a frame that is not open: %+v %v", ran, err)
	}
	// A browser holds an attend for its frame, runs what it is handed and answers.
	attend := api.WidgetAttendParams{WidgetRef: ref, Frame: "frame0001", Width: 320, Height: 480, Visible: true}
	browser := make(chan error, 1)
	go func() {
		work, err := s.attendWidget(t.Context(), attend)
		if err == nil && work.Code != "return document.title" {
			err = fmt.Errorf("the frame was handed %+v", work)
		}
		if err == nil {
			err = s.answerWidget(t.Context(), api.WidgetAnswerParams{Call: work.Call, WidgetRan: api.WidgetRan{OK: true, Value: json.RawMessage(`"List"`)}})
		}
		browser <- err
	}()
	var open api.WidgetFrames
	for range 200 {
		if open, err = s.widgetFrames(author, api.WidgetFramesParams{ID: ref.ID}); err != nil || len(open.Frames) == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err != nil || len(open.Frames) != 1 || open.Frames[0].Frame != "frame0001" || open.Frames[0].Width != 320 || !open.Frames[0].Visible || open.Frames[0].Revision != ref.Revision {
		t.Fatalf("the open frame: %+v %v", open, err)
	}
	other := context.WithValue(t.Context(), peerKey{}, []int{43})
	if _, err := s.runInWidget(other, api.WidgetRunParams{ID: ref.ID, Frame: "frame0001", Code: "return 1"}); err == nil {
		t.Fatal("an agent ran code in a widget of another Session")
	}
	ran, err := s.runInWidget(author, api.WidgetRunParams{ID: ref.ID, Frame: "frame0001", Code: "return document.title"})
	if err != nil || !ran.OK || string(ran.Value) != `"List"` {
		t.Fatalf("ran: %+v %v", ran, err)
	}
	if err := <-browser; err != nil {
		t.Fatal(err)
	}
	// The browser is between two attends: the frame is still listed, and code
	// nothing picks up in time is an answer, not an error.
	late, err := s.runInWidget(author, api.WidgetRunParams{ID: ref.ID, Frame: "frame0001", Code: "return 2", WaitMS: 30})
	if err != nil || late.OK || !strings.Contains(late.Error, "took no code") {
		t.Fatalf("code nobody picked up: %+v %v", late, err)
	}
	if s.answerWidget(t.Context(), api.WidgetAnswerParams{Call: "unknown"}) == nil {
		t.Fatal("accepted an answer nothing waits for")
	}
	// A browser that closes a frame ends the wait held for it at once.
	second := attend
	second.Frame = "frame0002"
	held := make(chan error, 1)
	go func() {
		_, err := s.attendWidget(t.Context(), second)
		held <- err
	}()
	for range 200 {
		open, _ = s.widgetFrames(author, api.WidgetFramesParams{ID: ref.ID})
		if slices.ContainsFunc(open.Frames, func(frame api.WidgetFrame) bool { return frame.Frame == second.Frame }) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	closed := second
	closed.Closed = true
	if _, err := s.attendWidget(t.Context(), closed); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-held:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the wait for a closed frame was still held")
	}
	gone, err := s.widgetFrames(author, api.WidgetFramesParams{ID: ref.ID})
	if err != nil || slices.ContainsFunc(gone.Frames, func(frame api.WidgetFrame) bool { return frame.Frame == second.Frame }) {
		t.Fatalf("a closed frame is still listed: %+v %v", gone, err)
	}
	// An attend sent before the close may arrive after it: it must not wait.
	if late, err := s.attendWidget(t.Context(), second); err != nil || late.Code != "" {
		t.Fatalf("an attend for a closed frame: %+v %v", late, err)
	}
}

func TestAPinnedWidgetOutlivesItsSessionAndStaysItsMakersToChange(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", filepath.Join(dir, "state"))
	_, s, _, _ := linked(api.Current)
	s.deps.Pinned = sqlitetest.Open(t).PinnedWidgets()
	s.deps.Agents = agents.NewTracker(nil, map[string]agents.Agent{"a1": {PID: 42, Pane: "%1", Identity: "g1"}, "a2": {PID: 43, Pane: "%2", Identity: "g2"}}, 2, time.Now)
	s.deps.Snapshots = fakeSnapshots{All: []snapshot.Session{
		{Instance: "one", ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%1"}}}}},
		{Instance: "one", ID: "$2", ShortID: "s2", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%2"}}}}},
	}}
	if err := s.widgets.restore(filepath.Join(dir, "temp"), "server1"); err != nil {
		t.Fatal(err)
	}
	author := context.WithValue(t.Context(), peerKey{}, []int{42})
	browser := context.WithValue(t.Context(), pairingKindKey{}, api.PairBrowser)
	ref, err := s.openWidget(author, api.WidgetOpenParams{Title: "Deploys", HTML: "<p>deploys</p>", Data: json.RawMessage(`{"env":"prod"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.setWidgetState(t.Context(), api.WidgetStateParams{WidgetRef: ref, Patch: json.RawMessage(`{"seen":true}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pinWidget(author, ref); err == nil {
		t.Fatal("an agent pinned a widget; only a person does")
	}
	pin, err := s.pinWidget(browser, ref)
	if err != nil {
		t.Fatal(err)
	}
	// The Session closes: its widget goes, the pinned copy stays.
	s.widgets.prune(nil, time.Now().Add(time.Hour))
	home, err := s.pinnedWidgets(t.Context(), api.WidgetPinnedParams{})
	if err != nil || len(home.Widgets) != 1 {
		t.Fatalf("Home: %+v %v", home, err)
	}
	kept := home.Widgets[0]
	if kept.WidgetRef != pin || kept.Title != "Deploys" || kept.HTML != "<p>deploys</p>" || string(kept.Data) != `{"env":"prod"}` || string(kept.State) != `{"seen":true}` || kept.Identity != "g1" {
		t.Fatalf("the pinned copy: %+v", kept)
	}
	if same, err := s.pinnedWidgets(t.Context(), api.WidgetPinnedParams{Since: home.Generation}); err != nil || same.Widgets != nil {
		t.Fatalf("an unchanged Home was sent again: %+v %v", same, err)
	}
	if _, err := s.setWidgetState(t.Context(), api.WidgetStateParams{WidgetRef: pin, Patch: json.RawMessage(`{"filter":"failed"}`)}); err != nil {
		t.Fatalf("a person's change on Home: %v", err)
	}
	changed, err := s.mergeWidgetState(author, api.WidgetMergeParams{ID: pin.ID, Patch: json.RawMessage(`{"last":"ok"}`)})
	if err != nil || string(changed.State) != `{"filter":"failed","last":"ok","seen":true}` {
		t.Fatalf("its maker's change: %+v %v", changed, err)
	}
	other := context.WithValue(t.Context(), peerKey{}, []int{43})
	if _, err := s.mergeWidgetState(other, api.WidgetMergeParams{ID: pin.ID, Patch: json.RawMessage(`{"x":1}`)}); err == nil {
		t.Fatal("another agent changed a widget it did not make")
	}
	if title, err := s.widgetTitle(t.Context(), pin.ID, "%1"); err != nil || title != "Deploys" {
		t.Fatalf("a message from a pinned widget names it: %q %v", title, err)
	}
	report := api.WidgetReportParams{WidgetRef: pin, Error: "render failed"}
	for range 2 {
		if err := s.reportWidget(browser, report); err != nil {
			t.Fatal(err)
		}
	}
	read, err := s.readWidgets(author, api.WidgetReadParams{ID: pin.ID})
	if err != nil || len(read.Widgets) != 1 || strings.Join(read.Widgets[0].Errors, ",") != "render failed" {
		t.Fatalf("missing or duplicate pin error: %+v %v", read, err)
	}
	change := api.WidgetOpenParams{WidgetRef: pin, HTML: "<p>new</p>"}
	if _, err := s.openWidget(other, change); err == nil {
		t.Fatal("another agent revised the pinned copy")
	}
	revised, err := s.openWidget(author, change)
	if err != nil || revised.Revision != 2 {
		t.Fatalf("revise pinned: %+v %v", revised, err)
	}
	if _, err := s.openWidget(author, change); err == nil {
		t.Fatal("accepted an outdated revision")
	}
	if err := s.reportWidget(browser, report); err == nil {
		t.Fatal("accepted a stale pin report")
	}
	before, err := s.readWidgets(author, api.WidgetReadParams{ID: pin.ID, Revision: 1})
	if err != nil || len(before.Widgets) != 1 || before.Widgets[0].HTML != kept.HTML || len(before.Widgets[0].Errors) != 0 {
		t.Fatalf("earlier document: %+v %v", before, err)
	}
	updated, err := s.pinnedWidgets(t.Context(), api.WidgetPinnedParams{Since: home.Generation})
	if err != nil || len(updated.Widgets) != 1 || updated.Widgets[0].HTML != change.HTML || string(updated.Widgets[0].State) != string(changed.State) {
		t.Fatalf("revised Home: %+v %v", updated, err)
	}
	if err := s.unpinWidget(browser, pin); err == nil {
		t.Fatal("unpinned an unseen revision")
	}
	pin = revised
	if err := s.unpinWidget(browser, pin); err != nil {
		t.Fatal(err)
	}
	if s.unpinWidget(browser, pin) == nil {
		t.Fatal("unpinned a widget that was gone")
	}
}
