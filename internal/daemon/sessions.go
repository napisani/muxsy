package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/facets"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/store"
)

// Setting names a per-session setting `muxsy session set` changes.
type Setting string

const (
	SettingCategory      Setting = api.SettingCategory
	SettingAlert         Setting = api.SettingAlert
	SettingRemoveBlocked Setting = api.SettingRemoveBlocked
)

// Sessions keeps what the daemon knows about its multiplexer's sessions in
// the Store: the short id it minted for each, and each one's settings.
type Sessions struct {
	store    store.Sessions
	instance mux.InstanceID
	// categories is the categories list from init.lua.
	categories func() []string

	// labelling keeps two labels set at once from losing one.
	labelling sync.Mutex

	// reading orders reads with the ids they mint: an older read applied after
	// a newer one would give an id to a session just forgotten.
	reading sync.Mutex
	// known is when this daemon first read each session, by short id.
	known map[string]time.Time
}

func NewSessions(stored store.Sessions, instance mux.InstanceID, categories func() []string) *Sessions {
	return &Sessions{store: stored, instance: instance, categories: categories, known: make(map[string]time.Time)}
}

// Source reads source's multiplexer and attaches each session's short id and
// settings, as the snapshot interprets them.
//
// CONTRACT: a decorator of snapshot.Source, which its callers hold.
func (s *Sessions) Source(source snapshot.TopologySource) snapshot.Source {
	return storedSource{source: source, sessions: s}
}

type storedSource struct {
	source   snapshot.TopologySource
	sessions *Sessions
}

// OwnPrefix starts the names of the sessions the daemon makes for itself,
// which no list shows.
const OwnPrefix = "_muxsy_"

func (r storedSource) Read() (snapshot.Reading, error) {
	r.sessions.reading.Lock()
	defer r.sessions.reading.Unlock()
	topology, err := r.source.Topology()
	if err != nil {
		return snapshot.Reading{}, err
	}
	topology.Sessions = slices.DeleteFunc(topology.Sessions, func(session mux.Session) bool {
		return strings.HasPrefix(session.Name, OwnPrefix)
	})
	ctx, cancel := storeContext()
	defer cancel()
	live := make(map[mux.SessionID]string, len(topology.Sessions))
	for _, session := range topology.Sessions {
		live[session.ID] = session.Created
	}
	ids, err := r.sessions.store.Mint(ctx, r.sessions.instance, live)
	if err != nil {
		return snapshot.Reading{}, err
	}
	for _, short := range ids {
		if _, ok := r.sessions.known[short]; !ok {
			r.sessions.known[short] = time.Now()
		}
	}
	all, err := r.sessions.store.List(ctx)
	if err != nil {
		return snapshot.Reading{}, err
	}
	stored := make(map[string]store.Session, len(all))
	for _, session := range all {
		stored[session.ShortID] = session
	}
	settings := make(map[mux.SessionID]snapshot.Settings, len(topology.Sessions))
	for _, session := range topology.Sessions {
		short := ids[session.ID]
		kept := stored[short]
		settings[session.ID] = snapshot.Settings{
			ShortID: short, Category: kept.Category, Alert: kept.Alert,
			Project: kept.Project, Review: kept.Review, Work: kept.Work, Labels: labelsFrom(kept.Labels),
		}
	}
	return snapshot.Reading{Topology: topology, Settings: settings, Categories: r.sessions.categories()}, nil
}

// ForgetLeft forgets the ids and settings of the sessions that seen says have
// left.
func (s *Sessions) ForgetLeft(ctx context.Context, seen *snapshot.Sighting) error {
	stored, err := s.mine(ctx)
	if err != nil {
		return err
	}
	s.reading.Lock()
	known := maps.Clone(s.known)
	s.reading.Unlock()
	var left []string
	for _, session := range stored {
		if seen.SessionLeft(session.ShortID, known[session.ShortID]) {
			left = append(left, session.ShortID)
		}
	}
	if err := s.store.Forget(ctx, left); err != nil {
		return err
	}
	s.reading.Lock()
	defer s.reading.Unlock()
	for _, short := range left {
		delete(s.known, short)
	}
	return nil
}

// Resolve finds the Session address names in current: `id`, `name`, or
// either after this host's name or `local/`. An id is matched before a name;
// any other prefix is part of a name, since names may contain "/".
func (s *Sessions) Resolve(address string, current snapshot.Snapshot, self host.Name) (snapshot.Session, error) {
	key := address
	if prefix, rest, ok := strings.Cut(address, "/"); ok && (host.Name(prefix) == host.Local || host.Name(prefix) == self) {
		key = rest
	}
	var named []snapshot.Session
	for _, session := range current.All {
		if session.Host != host.Local {
			continue
		}
		if session.ShortID == key {
			return session, nil
		}
		if session.Name == key {
			named = append(named, session)
		}
	}
	switch len(named) {
	case 0:
		return snapshot.Session{}, &api.Error{Code: api.CodeNoSession, Message: fmt.Sprintf("no session %q", address)}
	case 1:
		return named[0], nil
	}
	ids := make([]string, len(named))
	for index, session := range named {
		ids[index] = session.ShortID
	}
	return snapshot.Session{}, &api.Error{Code: api.CodeAmbiguous, Message: fmt.Sprintf("%q names %d sessions (%s); use an id", address, len(named), strings.Join(ids, ", "))}
}

// Set changes one setting of the session with short id; an empty value
// clears it.
func (s *Sessions) Set(ctx context.Context, short string, setting Setting, value string) error {
	var field store.SessionField
	switch setting {
	case SettingCategory:
		field = store.SessionCategory
	case SettingAlert:
		field = store.SessionAlert
	case SettingRemoveBlocked:
		field = store.SessionRemoveBlocked
	default:
		return fmt.Errorf("unknown setting %q; use category, alert or remove-blocked", setting)
	}
	if err := s.store.Set(ctx, short, field, value); err != nil {
		return noSession(short, err)
	}
	return nil
}

// SetLabel sets one of the session's labels from `key=value`, or removes it
// from `key=`.
func (s *Sessions) SetLabel(ctx context.Context, short, label string) error {
	key, value, found := strings.Cut(label, "=")
	if !found || facets.Reserved(key) {
		return &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("a label is key=value, or key= to remove it, and its key is not a built-in facet such as host: got %q", label)}
	}
	s.labelling.Lock()
	defer s.labelling.Unlock()
	session, known, err := s.store.Get(ctx, short)
	if err != nil {
		return err
	}
	if !known {
		return noSession(short, store.ErrNotFound)
	}
	labels := agents.Labels(labelsFrom(session.Labels))
	if value == "" {
		delete(labels, key)
	} else {
		labels = labels.With(agents.Labels{key: value})
		if err := labels.Validate(); err != nil {
			return &api.Error{Code: api.CodeInvalidParams, Message: err.Error()}
		}
	}
	return s.replaceLabels(ctx, short, labels)
}

func (s *Sessions) replaceLabels(ctx context.Context, short string, labels map[string]string) error {
	text := ""
	if len(labels) > 0 {
		encoded, err := json.Marshal(labels)
		if err != nil {
			return err
		}
		text = string(encoded)
	}
	return noSession(short, s.store.Set(ctx, short, store.SessionLabels, text))
}

// labelsFrom reads stored labels; ones that cannot be read are none.
func labelsFrom(text string) map[string]string {
	var labels map[string]string
	if text == "" || json.Unmarshal([]byte(text), &labels) != nil {
		return nil
	}
	return labels
}

// noSession names the session a store call found gone.
func noSession(short string, err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("no session %q", short)
	}
	return err
}

// Cached is a lookup's answer kept for the session with short id; a session
// the store does not know has none.
func (s *Sessions) Cached(ctx context.Context, short string, key metadata.Key) (string, error) {
	session, _, err := s.store.Get(ctx, short)
	switch key {
	case metadata.ProjectKey:
		return session.Project, err
	case metadata.WorkKey:
		return session.Work, err
	}
	return session.Review, err
}

// Cache keeps a lookup's answer for the session with short id.
func (s *Sessions) Cache(ctx context.Context, short string, key metadata.Key, value string) error {
	var field store.SessionField
	switch key {
	case metadata.ProjectKey:
		field = store.SessionProject
	case metadata.ReviewKey:
		field = store.SessionReview
	case metadata.WorkKey:
		field = store.SessionWork
	default:
		return fmt.Errorf("cannot cache %q", key)
	}
	return noSession(short, s.store.Set(ctx, short, field, value))
}

// clearAlert clears the alert of the session with multiplexer id, if the
// store knows it.
func (s *Sessions) clearAlert(ctx context.Context, id mux.SessionID) error {
	short, ok, err := s.shortOf(ctx, id)
	if err != nil || !ok {
		return err
	}
	return s.Set(ctx, short, SettingAlert, "")
}

func (s *Sessions) shortOf(ctx context.Context, id mux.SessionID) (string, bool, error) {
	return s.store.ShortID(ctx, s.instance, id)
}

// RemovalBlocked is the reason stored to refuse the removal of the session
// with multiplexer id, empty when it may go.
func (s *Sessions) RemovalBlocked(ctx context.Context, id mux.SessionID) (string, error) {
	short, ok, err := s.shortOf(ctx, id)
	if err != nil || !ok {
		return "", err
	}
	session, _, err := s.store.Get(ctx, short)
	return session.RemoveBlocked, err
}

// mine are the stored sessions of this daemon's multiplexer, by their
// multiplexer id.
func (s *Sessions) mine(ctx context.Context) (map[mux.SessionID]store.Session, error) {
	all, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	found := make(map[mux.SessionID]store.Session, len(all))
	for _, session := range all {
		if session.Instance == s.instance {
			found[session.MuxID] = session
		}
	}
	return found, nil
}

// storeTimeout bounds a call to the store made where no request gives it a
// context: reading the multiplexer, or a hook of another package's.
const storeTimeout = 10 * time.Second

func storeContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), storeTimeout)
}
