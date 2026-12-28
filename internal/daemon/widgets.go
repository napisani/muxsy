package daemon

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/snapshot"
)

type widgetStore struct {
	mu         sync.Mutex
	generation string
	entries    []widgetEntry
	dir, boot  string
}

type widgetSession struct{ Instance, ID, Short string }
type widgetEntry struct {
	api.Widget
	Session widgetSession
	Boot    string
	// Blank is a copy a person opened from the menu that no agent has filled.
	Blank   bool
	created time.Time
}

var widgetID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func widgetDetail(ref api.WidgetRef) string {
	if !widgetID.MatchString(ref.ID) {
		return ""
	}
	return fmt.Sprintf("%s revision %d", ref.ID, ref.Revision)
}

func widgetTarget(row snapshot.Session) widgetSession {
	return widgetSession{string(row.Instance), row.ID, row.ShortID}
}

func (w *widgetStore) removeFile(id string) error {
	if w.dir == "" {
		return nil
	}
	err := os.Remove(filepath.Join(w.dir, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Server) removeWidget(ctx context.Context, p api.WidgetRemoveParams) error {
	if ctx.Value(pairingKindKey{}) != api.PairBrowser {
		return &api.Error{Code: api.CodeForbidden, Message: "remove a widget from a paired browser"}
	}
	row, err := s.own(p.Session, "")
	if err != nil {
		return err
	}
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, e := range w.entries {
		if e.Session == widgetTarget(row) && e.WidgetRef == p.WidgetRef && e.Version == p.Expected {
			if err := w.removeFile(e.ID); err != nil {
				return err
			}
			w.entries = slices.Delete(w.entries, i, i+1)
			w.generation = rand.Text()
			return nil
		}
	}
	return errWidgetChanged
}

func (w *widgetStore) prune(live []api.Session, read time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	before := len(w.entries)
	w.entries = slices.DeleteFunc(w.entries, func(entry widgetEntry) bool {
		// A fresh instance may have arrived while the snapshot was being taken.
		if !entry.created.Before(read) || slices.ContainsFunc(live, func(row api.Session) bool {
			return entry.Session == (widgetSession{row.Instance, row.ID, row.ShortID})
		}) {
			return false
		}
		return w.removeFile(entry.ID) == nil
	})
	if len(w.entries) != before {
		w.generation = rand.Text()
	}
}

func (s *Server) widgetOwner(ctx context.Context, run string) (agents.Agent, widgetSession, error) {
	caller := s.callerOf(ctx, nil)
	a, found := caller.agent, caller.isAgent
	if !found && caller.localPerson() && !caller.mcp && s.deps.Agents != nil {
		a, found = s.deps.Agents.Get(run)
	}
	if !found || a.State == agents.Exited || run != "" && run != a.ID {
		return agents.Agent{}, widgetSession{}, &api.Error{Code: api.CodeForbidden, Message: "widgets need the calling agent or a local person naming a live run"}
	}
	session, err := s.paneSession(string(a.Pane))
	return a, session, err
}

func (s *Server) paneSession(id string) (widgetSession, error) {
	current, err := s.deps.Snapshots.Load()
	if err != nil {
		return widgetSession{}, err
	}
	for _, row := range current.All {
		for _, win := range row.Windows {
			for _, pane := range win.Panes {
				if !pane.Dead && pane.ID == id {
					return widgetTarget(row), nil
				}
			}
		}
	}
	return widgetSession{}, invalidParams(errors.New("the run has no live pane"))
}

// widgetTitle names a widget of the session pane is in.
func (s *Server) widgetTitle(id, pane string) (string, error) {
	session, err := s.paneSession(pane)
	if err != nil {
		return "", err
	}
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, e := range w.entries {
		if e.ID == id && e.Session == session {
			return e.Title, nil
		}
	}
	return "", errWidgetChanged
}

func (s *Server) openWidget(ctx context.Context, p api.WidgetOpenParams) (api.WidgetRef, error) {
	a, session, err := s.widgetOwner(ctx, p.Run)
	if err != nil {
		return api.WidgetRef{}, err
	}
	return s.addWidget(p, widgetEntry{Session: session, Widget: api.Widget{Run: a.ID, Pane: string(a.Pane)}}, "")
}

func (s *Server) readWidgets(ctx context.Context, p api.WidgetReadParams) (api.WidgetList, error) {
	_, session, err := s.widgetOwner(ctx, p.Run)
	if err != nil {
		return api.WidgetList{}, err
	}
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	out := api.WidgetList{Generation: w.generation}
	for _, e := range w.entries {
		if e.Session != session || p.ID != "" && e.ID != p.ID {
			continue
		}
		if p.ID == "" {
			e.HTML, e.Data, e.State = "", nil, nil
		}
		out.Widgets = append(out.Widgets, e.Widget)
	}
	if p.ID != "" && len(out.Widgets) == 0 {
		return api.WidgetList{}, errWidgetChanged
	}
	return out, nil
}

// reportWidget keeps an error for the agent to read with the widget. It is
// not saved: a page that still has the widget open hits it again.
func (s *Server) reportWidget(_ context.Context, p api.WidgetReportParams) error {
	text := snapshot.Printable(p.Error)
	if text == "" || len(text) > 1000 {
		return invalidParams(errors.New("an error is up to 1000 bytes"))
	}
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.entries {
		if e := &w.entries[i]; e.WidgetRef == p.WidgetRef && len(e.Errors) < 20 && !slices.Contains(e.Errors, text) {
			e.Errors = append(slices.Clone(e.Errors), text)
		}
	}
	return nil
}

func (s *Server) useWidget(ctx context.Context, p api.WidgetUseParams) (api.WidgetRef, error) {
	if ctx.Value(pairingKindKey{}) != api.PairBrowser {
		return api.WidgetRef{}, &api.Error{Code: api.CodeForbidden, Message: "open a saved widget from a paired browser"}
	}
	row, err := s.own(p.Session, "")
	if err != nil {
		return api.WidgetRef{}, err
	}
	if p.Run != "" {
		if s.deps.Agents == nil {
			return api.WidgetRef{}, errWidgetChanged
		}
		a, ok := s.deps.Agents.Get(p.Run)
		if !ok || a.State == agents.Exited || string(a.Pane) != p.Pane {
			return api.WidgetRef{}, errWidgetChanged
		}
	}
	for _, win := range row.Windows {
		for _, pane := range win.Panes {
			if string(pane.ID) == p.Pane && !pane.Dead {
				if p.Data == nil {
					p.Data = json.RawMessage("{}")
				}
				session := widgetTarget(row)
				return s.addWidget(api.WidgetOpenParams{Template: p.Template, Data: p.Data}, widgetEntry{
					Session: session, Blank: true, Widget: api.Widget{Run: p.Run, Pane: p.Pane},
				}, p.Digest)
			}
		}
	}
	return api.WidgetRef{}, errWidgetChanged
}

// opened is the newest widget of session opened from template.
func (w *widgetStore) opened(session widgetSession, template string) (api.WidgetRef, bool) {
	var newest widgetEntry
	for _, e := range w.entries {
		if e.Session == session && e.Template == template && !e.Updated.Before(newest.Updated) {
			newest = e
		}
	}
	return newest.WidgetRef, newest.ID != ""
}

// addWidget opens p as a new widget by owner, or revises the one p names. An
// agent that opens a template fills the blank copy a person opened of it.
func (s *Server) addWidget(p api.WidgetOpenParams, owner widgetEntry, digest string) (api.WidgetRef, error) {
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	if owner.Blank {
		if p.Template == "" {
			return api.WidgetRef{}, invalidParams(errors.New("choose a library widget"))
		}
		if open, ok := w.opened(owner.Session, p.Template); ok {
			return open, nil
		}
	}
	if p.Template != "" {
		if p.HTML != "" || p.Title != "" {
			return api.WidgetRef{}, invalidParams(errors.New("choose template or inline HTML"))
		}
		source, err := s.readTemplate(p.Template)
		if owner.Blank && (err != nil || source.digest != digest) {
			return api.WidgetRef{}, invalidParams(errors.New("library widget changed or unavailable; choose again"))
		}
		if err != nil {
			return api.WidgetRef{}, err
		}
		p.Title, p.HTML, owner.Template = source.Title, source.HTML, p.Template
	}
	revised := slices.IndexFunc(w.entries, func(e widgetEntry) bool {
		if e.Session != owner.Session {
			return false
		}
		if p.ID == "" {
			return e.Blank && !owner.Blank && p.Template != "" && e.Template == p.Template
		}
		return e.ID == p.ID && (p.Revision == 0 || e.Revision == p.Revision)
	})
	if revised < 0 && (p.ID != "" || p.Revision != 0 || len(p.Edits) > 0) {
		return api.WidgetRef{}, errWidgetChanged
	}
	next := owner
	next.Data, next.State = json.RawMessage("null"), json.RawMessage("{}")
	if revised >= 0 {
		next = w.entries[revised]
		next.Run, next.Pane, next.Blank = owner.Run, owner.Pane, false
	}
	if p.Data != nil {
		next.Data = p.Data
	}
	was := [2]string{next.Title, next.HTML}
	next.Title, next.HTML = cmp.Or(p.Title, next.Title), cmp.Or(p.HTML, next.HTML)
	for _, edit := range p.Edits {
		if edit.Old == "" || strings.Count(next.HTML, edit.Old) != 1 {
			return api.WidgetRef{}, invalidParams(fmt.Errorf("edit %q: old must occur exactly once in the widget's HTML; widget_read shows it", edit.Old))
		}
		next.HTML = strings.Replace(next.HTML, edit.Old, edit.New, 1)
	}
	if strings.TrimSpace(next.HTML) == "" || len(next.HTML) > 64<<10 || strings.TrimSpace(next.Title) == "" || len(next.Title) > 120 || len(next.Data) > 32<<10 {
		return api.WidgetRef{}, invalidParams(errors.New("supply title (120 bytes), HTML (64 KiB) and optional data (32 KiB)"))
	}
	if owner.Template != "" || was != [2]string{next.Title, next.HTML} {
		next.Template = owner.Template
	}
	next.Revision++
	next.Updated, next.Errors = time.Now(), nil
	if revised < 0 {
		held := 0
		for _, e := range w.entries {
			if e.Session == next.Session {
				held++
			}
		}
		if held >= 8 || len(w.entries) >= 128 {
			return api.WidgetRef{}, invalidParams(errors.New("widget limit reached; revise an existing widget (widget_read lists them), or ask a person to remove one in the web client"))
		}
		next.ID, next.Boot, next.created = rand.Text(), w.boot, next.Updated
	}
	if err := w.storeLocked(revised, next); err != nil {
		return api.WidgetRef{}, err
	}
	return next.WidgetRef, nil
}

// A negative index appends. Readers must never see an unpersisted generation.
func (w *widgetStore) storeLocked(index int, next widgetEntry) error {
	if err := w.persist(next); err != nil {
		return err
	}
	if index < 0 {
		w.entries = append(w.entries, next)
	} else {
		w.entries[index] = next
	}
	w.generation = rand.Text()
	return nil
}

var errWidgetChanged = invalidParams(errors.New("widget changed or expired; refresh first"))

func (s *Server) listWidgets(_ context.Context, p api.WidgetListParams) (api.WidgetList, error) {
	row, err := s.own(p.Session, "")
	if err != nil {
		return api.WidgetList{}, err
	}
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	out := api.WidgetList{Generation: w.generation}
	if p.Since == "" || p.Since != w.generation {
		for _, e := range w.entries {
			if e.Session == widgetTarget(row) {
				out.Widgets = append(out.Widgets, e.Widget)
			}
		}
	}
	return out, nil
}

func (s *Server) findWidget(ref api.WidgetRef) (widgetEntry, error) {
	w := &s.widgets
	w.mu.Lock()
	index := slices.IndexFunc(w.entries, func(e widgetEntry) bool { return e.WidgetRef == ref })
	if index < 0 {
		w.mu.Unlock()
		return widgetEntry{}, errWidgetChanged
	}
	e := w.entries[index]
	w.mu.Unlock()
	row, err := s.own(e.Session.Short, "")
	if err != nil || widgetTarget(row) != e.Session {
		return widgetEntry{}, errWidgetChanged
	}
	return e, nil
}

func (s *Server) setWidgetState(_ context.Context, p api.WidgetStateParams) error {
	if len(p.State) == 0 || len(p.State) > 16<<10 || p.State[0] != '{' {
		return invalidParams(errors.New("state must be a JSON object up to 16 KiB"))
	}
	if _, err := s.findWidget(p.WidgetRef); err != nil {
		return err
	}
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.entries {
		e := &w.entries[i]
		if e.WidgetRef == p.WidgetRef && e.Version == p.Expected {
			next := *e
			next.State = p.State
			next.Version++
			return w.storeLocked(i, next)
		}
	}
	return errWidgetChanged
}
