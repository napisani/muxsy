package daemon

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/pace"
	"github.com/napisani/muxsy/internal/restore"
)

// layoutSettle is how long a layout stands still before it is saved.
var layoutSettle = pace.Of(3 * time.Second)

// keepLayout saves the layout the multiplexer has now, unless this daemon
// saves none or the multiplexer has no boot id to tell its runs apart.
func (s *Server) keepLayout() { s.saveLayout("", false) }

func (s *Server) layoutBoot(ctx context.Context) string {
	if s.layouts == nil {
		return ""
	}
	boot, err := s.readLayoutBoot(ctx)
	if err != nil {
		s.deps.Logger.Warn("daemon.layout", "err", err.Error())
	}
	return boot
}

func (s *Server) readLayoutBoot(ctx context.Context) (string, error) {
	booted, err := mux.BootIDOf(s.deps.Backend)
	if err != nil {
		return "", err
	}
	return booted.BootID(ctx)
}

func (s *Server) saveLayout(removalBoot string, closedLast bool) {
	if s.layouts == nil {
		return
	}
	// A polled capture must not supersede a removal's checkpoint in flight.
	s.layoutCapture.Lock()
	defer s.layoutCapture.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	takenAt := time.Now()
	boot, err := s.readLayoutBoot(ctx)
	if err != nil {
		s.deps.Logger.Warn("daemon.layout", "err", err.Error())
		return
	}
	restarted := removalBoot != "" && boot != "" && boot != removalBoot
	if restarted || (boot == "" && !closedLast) {
		return
	}
	read, err := s.deps.Backend.Snapshot(ctx)
	if err != nil {
		s.deps.Logger.Warn("daemon.layout", "err", err.Error())
		return
	}
	after, err := s.readLayoutBoot(ctx)
	if err != nil {
		s.deps.Logger.Warn("daemon.layout", "err", err.Error())
		return
	}
	if after != boot || (boot == "" && len(read.Sessions) != 0) {
		return
	}
	if boot == "" {
		// A multiplexer's server can exit as soon as its last session closes.
		boot = removalBoot
	}
	read.Sessions = slices.DeleteFunc(read.Sessions, func(session mux.Session) bool {
		return strings.HasPrefix(session.Name, OwnPrefix)
	})
	stored, err := s.deps.Sessions.mine(ctx)
	if err != nil {
		s.deps.Logger.Warn("daemon.layout", "err", err.Error())
		return
	}
	settings := func(id mux.SessionID) restore.Settings {
		kept := stored[id]
		return restore.Settings{Category: kept.Category, RemoveBlocked: kept.RemoveBlocked, Labels: labelsFrom(kept.Labels)}
	}
	agentIn := func(pane mux.PaneID) *restore.SavedAgent {
		if s.deps.Agents == nil {
			return nil
		}
		agent, ok := s.deps.Agents.OnPane(pane)
		if !ok || agent.State == agents.Exited {
			return nil
		}
		return &restore.SavedAgent{Kind: agent.Kind, Conversation: agent.Session, Transcript: agent.Transcript}
	}
	saved := restore.Capture(read, boot, takenAt, settings, agentIn)
	if removalBoot != "" && (len(saved.Sessions) != 0 || closedLast) {
		err = s.layouts.Checkpoint(ctx, saved)
	} else {
		err = s.layouts.Keep(ctx, saved)
	}
	if err != nil {
		s.deps.Logger.Warn("daemon.layout", "err", err.Error())
	}
}

// restoreDeps is what a restore of this host's sessions works with.
func (s *Server) restoreDeps() restore.Deps {
	deps := restore.Deps{
		Backend: s.deps.Backend, Snapshots: s.deps.Layouts, Agents: s.deps.AgentPrograms,
		Resolve: s.restoreConversation, Programs: s.deps.RestorePrograms, Settle: s.settleSession, Logger: s.deps.Logger,
	}
	// A nil *spawn.Spawner in the interface would not compare equal to nil.
	if s.deps.Spawner != nil && s.canLaunch() {
		deps.Launcher = s.deps.Spawner
	}
	return deps
}

func (s *Server) restoreConversation(ctx context.Context, saved restore.SavedAgent) (agents.Conversation, error) {
	conversation := agents.Conversation{ID: saved.Conversation, Transcript: saved.Transcript}
	if conversation.ID == "" {
		return conversation, agents.ErrNoConversation
	}
	if s.deps.Agents != nil {
		for _, run := range s.deps.Agents.Agents() {
			if run.Kind == saved.Kind && run.Session == conversation.ID && run.State != agents.Exited && (run.PID == 0 || alive(run.PID)) {
				return conversation, errors.New("another run is already using this conversation")
			}
		}
	}
	entry, found, err := s.continuity.ofConversation(ctx, saved.Kind, conversation.ID)
	if err != nil {
		return conversation, err
	}
	if found && entry.Conversation.Transcript != "" {
		if conversation.Transcript != "" && entry.Conversation.Transcript != conversation.Transcript {
			return conversation, errors.New("the pinned and saved transcripts disagree")
		}
		conversation = entry.Conversation
	}
	return conversation, nil
}

// settleSession gives the session made for a saved one its settings.
func (s *Server) settleSession(ctx context.Context, id mux.SessionID, saved restore.SavedSession) error {
	// Loading mints the session's short id, which its settings are kept under.
	if _, err := s.deps.Snapshots.Load(); err != nil {
		return err
	}
	short, ok, err := s.deps.Sessions.shortOf(ctx, id)
	if err != nil || !ok {
		return err
	}
	for setting, value := range map[Setting]string{SettingCategory: saved.Category, SettingRemoveBlocked: saved.RemoveBlocked} {
		if value == "" {
			continue
		}
		if err := s.deps.Sessions.Set(ctx, short, setting, value); err != nil {
			return err
		}
	}
	if len(saved.Labels) > 0 {
		return s.deps.Sessions.replaceLabels(ctx, short, saved.Labels)
	}
	return nil
}

func (s *Server) noRestoreSnapshots() error {
	if err := mux.Restorable(s.deps.Backend); err != nil {
		return &api.Error{Code: api.CodeUnsupported, Message: err.Error()}
	}
	return &api.Error{Code: api.CodeDisabled, Message: "restore snapshots are disabled on this host"}
}

// Check before forwarding: only the first daemon can identify a local command.
func (s *Server) checkRestoreCaller(ctx context.Context, from *api.Sender) error {
	if c := s.callerOf(ctx, senderOf(from)); c.mcp || c.automated() {
		return &api.Error{Code: api.CodeAgentCaller, Message: "only a person may restore or discard a saved layout"}
	}
	return nil
}

func (s *Server) restoreRun(ctx context.Context, params api.RestoreRunParams) (api.RestoreReport, error) {
	if s.deps.Layouts == nil {
		return api.RestoreReport{}, s.noRestoreSnapshots()
	}
	// Two restores at once would each make a session the other skips.
	s.restoring.Lock()
	defer s.restoring.Unlock()
	// A restart the next refresh has not seen yet has not pinned its layout.
	s.keepLayout()
	report, err := s.restoreDeps().Run(ctx, restore.Options{DryRun: params.DryRun, LayoutOnly: params.LayoutOnly})
	if err != nil {
		return api.RestoreReport{}, err
	}
	return wireRestoreReport(report), nil
}

func (s *Server) restoreDiscard(ctx context.Context, _ api.RestoreDiscardParams) error {
	if s.deps.Layouts == nil {
		return s.noRestoreSnapshots()
	}
	// As before a restore: a layout pinned after this would come back.
	s.keepLayout()
	return s.deps.Layouts.Discard(ctx)
}
