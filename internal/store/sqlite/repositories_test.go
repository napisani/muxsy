package sqlite_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/audit"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/restore"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

var ctx = context.Background()

func TestAShortIdIsMintedOnceAndNeverReusedAfterItsSessionIsForgotten(t *testing.T) {
	sessions := sqlitetest.Open(t).Sessions()
	mint := func(live map[mux.SessionID]string) map[mux.SessionID]string {
		t.Helper()
		ids, err := sessions.Mint(ctx, "tmux/default", live)
		if err != nil || len(ids) != len(live) {
			t.Fatalf("ids=%v err=%v", ids, err)
		}
		return ids
	}
	first := mint(map[mux.SessionID]string{"$1": "100", "$2": "200"})
	if first["$1"] == "" || first["$1"] == first["$2"] {
		t.Fatalf("first=%v", first)
	}
	if err := sessions.Set(ctx, first["$2"], store.SessionCategory, "Review"); err != nil {
		t.Fatal(err)
	}
	// A read that lacks $2 forgets nothing of it.
	mint(map[mux.SessionID]string{"$1": "100"})
	if again := mint(map[mux.SessionID]string{"$1": "100", "$2": "200"}); again["$1"] != first["$1"] || again["$2"] != first["$2"] {
		t.Fatalf("ids changed: %v then %v", first, again)
	}
	if kept, ok, err := sessions.Get(ctx, first["$2"]); err != nil || !ok || kept.Category != "Review" {
		t.Fatalf("kept=%+v ok=%v err=%v", kept, ok, err)
	}
	// $1 is another session now: it was made at another time.
	next := mint(map[mux.SessionID]string{"$1": "300", "$3": "300"})
	for _, old := range []string{first["$1"], first["$2"]} {
		if next["$1"] == old || next["$3"] == old {
			t.Fatalf("a short id was reused: %v after %v", next, first)
		}
	}
	if _, ok, err := sessions.Get(ctx, first["$1"]); err != nil || ok {
		t.Fatalf("the session whose id $1 had is still stored: %v", err)
	}
	// The highest number's row goes, and the number does not come back.
	if err := sessions.Forget(ctx, []string{first["$2"], next["$1"], next["$3"]}); err != nil {
		t.Fatal(err)
	}
	if listed, err := sessions.List(ctx); err != nil || len(listed) != 0 {
		t.Fatalf("listed=%+v err=%v", listed, err)
	}
	if after := mint(map[mux.SessionID]string{"$9": "400"}); after["$9"] == next["$1"] || after["$9"] == next["$3"] {
		t.Fatalf("a short id came back: %v", after)
	}
}

func TestSessionsOfAnotherInstanceAreLeftAloneByAMint(t *testing.T) {
	sessions := sqlitetest.Open(t).Sessions()
	other, _ := sessions.Mint(ctx, "other/instance", map[mux.SessionID]string{"$1": "1"})
	if _, err := sessions.Mint(ctx, "tmux/default", map[mux.SessionID]string{"$1": "2"}); err != nil {
		t.Fatal(err)
	}
	if id, ok, err := sessions.ShortID(ctx, "other/instance", "$1"); err != nil || !ok || id != other["$1"] {
		t.Fatalf("id=%q ok=%v err=%v", id, ok, err)
	}
}

func TestASessionsSettingsAreSetReadAndRefusedForAGoneSession(t *testing.T) {
	sessions := sqlitetest.Open(t).Sessions()
	ids, _ := sessions.Mint(ctx, "tmux/default", map[mux.SessionID]string{"$1": "1"})
	short := ids["$1"]
	for field, value := range map[store.SessionField]string{
		store.SessionCategory: "PR", store.SessionAlert: "failed", store.SessionRemoveBlocked: "keep", store.SessionProject: "p", store.SessionReview: `{"n":1}`, store.SessionWork: `{"ahead":1}`,
	} {
		if err := sessions.Set(ctx, short, field, value); err != nil {
			t.Fatalf("%s: %v", field, err)
		}
	}
	got, ok, err := sessions.Get(ctx, short)
	want := store.Session{ShortID: short, Instance: "tmux/default", MuxID: "$1", Created: "1", Category: "PR", Alert: "failed", RemoveBlocked: "keep", Project: "p", Review: `{"n":1}`, Work: `{"ahead":1}`}
	if err != nil || !ok || got != want {
		t.Fatalf("got=%+v ok=%v err=%v", got, ok, err)
	}
	if err := sessions.Set(ctx, "s999", store.SessionCategory, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err=%v", err)
	}
	if err := sessions.Set(ctx, short, "bogus", "x"); err == nil {
		t.Fatal("an unknown setting was accepted")
	}
	if _, ok, _ := sessions.Get(ctx, "nonsense"); ok {
		t.Fatal("text that is no short id found a session")
	}
}

func TestPairingsKeepOnlyHashesAndRevokeByIdWithIdsNeverReused(t *testing.T) {
	pairings := sqlitetest.Open(t).Pairings()
	now := time.Now().Truncate(time.Millisecond)
	first, err := pairings.Add(ctx, store.Pairing{Label: "laptop", TokenHash: "hash-1", Created: now, Kind: api.PairPeer})
	if err != nil {
		t.Fatal(err)
	}
	second, _ := pairings.Add(ctx, store.Pairing{Label: "desktop", TokenHash: "hash-2", Created: now.Add(time.Second), Kind: api.PairPeer})
	if _, err := pairings.Add(ctx, store.Pairing{Label: "bad", TokenHash: "", Created: now, Kind: api.PairPeer}); err == nil {
		t.Fatal("a pairing without a token was accepted")
	}
	if _, err := pairings.Add(ctx, store.Pairing{Label: "dup", TokenHash: "hash-1", Created: now, Kind: api.PairPeer}); err == nil {
		t.Fatal("two pairings share a token hash")
	}
	listed, err := pairings.List(ctx)
	if err != nil || len(listed) != 2 || listed[0].ID != first || listed[0].TokenHash != "hash-1" || !listed[0].Created.Equal(now) {
		t.Fatalf("listed=%+v err=%v", listed, err)
	}
	if err := pairings.Remove(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := pairings.Remove(ctx, first); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second removal: %v", err)
	}
	if _, ok, _ := pairings.Get(ctx, first); ok {
		t.Fatal("a revoked pairing remains")
	}
	third, _ := pairings.Add(ctx, store.Pairing{Label: "again", TokenHash: "hash-3", Created: now, Kind: api.PairPeer})
	if third == first || third == second {
		t.Fatalf("an id was reused: %s", third)
	}
}

func TestPeersUIAndTrustAreStoredAndReplaced(t *testing.T) {
	db := sqlitetest.Open(t)
	if err := db.Peers().Put(ctx, "work", store.Peer{Token: "t1", Target: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Peers().Put(ctx, "work", store.Peer{Token: "t2", Target: "b"}); err != nil {
		t.Fatal(err)
	}
	if peer, ok, err := db.Peers().Get(ctx, "work"); err != nil || !ok || peer != (store.Peer{Token: "t2", Target: "b"}) {
		t.Fatalf("peer=%+v ok=%v err=%v", peer, ok, err)
	}
	if err := db.Peers().Put(ctx, "empty", store.Peer{}); err == nil {
		t.Fatal("a peer without a token was accepted")
	}
	if err := db.RepoTrust().Put(ctx, "/repo/.muxsy.lua", store.Trust{Hash: "h", Content: "c"}); err != nil {
		t.Fatal(err)
	}
	if trust, ok, _ := db.RepoTrust().Get(ctx, "/repo/.muxsy.lua"); !ok || trust.Hash != "h" || trust.Content != "c" {
		t.Fatalf("trust=%+v ok=%v", trust, ok)
	}
	ui := db.UISettings()
	if err := ui.Set(ctx, "picker", "sort", "recency", 2); err != nil {
		t.Fatal(err)
	}
	if err := ui.Set(ctx, "picker", "tab", "PR", 2); err != nil {
		t.Fatal(err)
	}
	if err := ui.Set(ctx, "picker", "third", "x", 2); !errors.Is(err, store.ErrLimit) {
		t.Fatalf("the limit was not kept: %v", err)
	}
	if err := ui.Set(ctx, "picker", "sort", "branch", 2); err != nil {
		t.Fatalf("a known key is not a new setting: %v", err)
	}
	if err := ui.Set(ctx, "picker", "tab", "", 2); err != nil {
		t.Fatal(err)
	}
	got, _ := ui.Get(ctx, "picker")
	if len(got) != 1 || got["sort"] != "branch" {
		t.Fatalf("settings=%v", got)
	}
	if other, _ := ui.Get(ctx, "nobody"); other == nil || len(other) != 0 {
		t.Fatalf("a client with none: %v", other)
	}
}

func TestWorktreesRoundTripWithTheirSessionsAndUpdateInPlace(t *testing.T) {
	worktrees := sqlitetest.Open(t).Worktrees()
	worktree := store.Worktree{
		Repo: "app", RepoRoot: "/r", Name: "feat", Line: "feat/x", Base: "main", Origin: store.Made, CreatedLine: true,
		Profile: "p", State: store.Creating, Instance: "tmux/default", Sessions: []mux.SessionID{"$1", "$2"},
	}
	if err := worktrees.Put(ctx, "/r/feat", worktree); err != nil {
		t.Fatal(err)
	}
	got, ok, err := worktrees.Get(ctx, "/r/feat")
	if err != nil || !ok || !slices.Equal(got.Sessions, worktree.Sessions) || got.State != store.Creating || !got.CreatedLine {
		t.Fatalf("got=%+v ok=%v err=%v", got, ok, err)
	}
	changed, err := worktrees.Update(ctx, "/r/feat", func(w *store.Worktree) {
		w.State, w.Sessions = store.Ready, []mux.SessionID{"$2", "$3"}
	})
	if err != nil || changed.State != store.Ready || !slices.Equal(changed.Sessions, []mux.SessionID{"$2", "$3"}) {
		t.Fatalf("changed=%+v err=%v", changed, err)
	}
	if _, err := worktrees.Update(ctx, "/nowhere", func(*store.Worktree) {}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err=%v", err)
	}
	all, _ := worktrees.All(ctx)
	if len(all) != 1 || !slices.Equal(all["/r/feat"].Sessions, []mux.SessionID{"$2", "$3"}) {
		t.Fatalf("all=%+v", all)
	}
	if err := worktrees.Delete(ctx, "/r/feat"); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := sqlitetest.Open(t).Worktrees().Delete(ctx, "/none"); err != nil {
		t.Fatal(err)
	}
	_ = rows
	if all, _ := worktrees.All(ctx); len(all) != 0 {
		t.Fatalf("all=%+v", all)
	}
}

func TestAWorktreeWithAnUnknownStateIsRefused(t *testing.T) {
	worktrees := sqlitetest.Open(t).Worktrees()
	if err := worktrees.Put(ctx, "/r/x", store.Worktree{Origin: store.Made, State: "weird"}); err == nil {
		t.Fatal("a state the schema does not name was kept")
	}
}

func TestViewersAreStoredUpdatedAndLeftAloneWhenGone(t *testing.T) {
	viewers := sqlitetest.Open(t).Viewers()
	at := time.Now().Truncate(time.Millisecond)
	if err := viewers.Put(ctx, "mac.1", store.Viewer{PID: 42, Session: "$1", Registered: at}); err != nil {
		t.Fatal(err)
	}
	if err := viewers.Update(ctx, "mac.1", func(v *store.Viewer) { v.Session, v.Missing = "$2", at.Add(time.Minute) }); err != nil {
		t.Fatal(err)
	}
	if err := viewers.Update(ctx, "gone", func(v *store.Viewer) { v.PID = 1 }); err != nil {
		t.Fatalf("an update of a gone viewer: %v", err)
	}
	got, ok, _ := viewers.Get(ctx, "mac.1")
	if !ok || got.PID != 42 || got.Session != "$2" || !got.Registered.Equal(at) || !got.Missing.Equal(at.Add(time.Minute)) {
		t.Fatalf("got=%+v", got)
	}
	all, _ := viewers.All(ctx)
	if len(all) != 1 {
		t.Fatalf("all=%v", all)
	}
	if err := viewers.Delete(ctx, "mac.1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := viewers.Get(ctx, "mac.1"); ok {
		t.Fatal("a deleted viewer remains")
	}
}

func TestWaitsGetAnIdKeepTheirAnswerAndPruneWhatNothingWillAskAbout(t *testing.T) {
	waits := sqlitetest.Open(t).Waits()
	now := time.Now().Truncate(time.Millisecond)
	kept := 10 * time.Minute
	old, err := waits.Add(ctx, store.Wait{Send: "m1", Deadline: now.Add(-time.Hour)}, now.Add(-time.Hour), kept)
	if err != nil {
		t.Fatal(err)
	}
	live, err := waits.Add(ctx, store.Wait{Agent: "a1", Turn: "t1", Deadline: now.Add(time.Hour)}, now, kept)
	if err != nil || live == old {
		t.Fatalf("live=%q old=%q err=%v", live, old, err)
	}
	if _, ok, _ := waits.Get(ctx, old); ok {
		t.Fatal("a wait long past its deadline was kept")
	}
	answer := store.Answer{Result: "reached", Agent: "a1", Code: 7, At: now}
	matchesAnswer := func(got store.Answer) bool {
		if !got.At.Equal(answer.At) {
			return false
		}
		got.At = answer.At
		return got == answer
	}
	if standing, err := waits.Decide(ctx, live, answer); err != nil || !matchesAnswer(standing) {
		t.Fatalf("standing=%+v err=%v", standing, err)
	}
	got, ok, err := waits.Get(ctx, live)
	if err != nil || !ok || got.ID != live || got.Agent != "a1" || got.Answer == nil || got.Answer.Result != "reached" || got.Answer.Code != 7 || !got.Answer.At.Equal(now) {
		t.Fatalf("got=%+v ok=%v err=%v", got, ok, err)
	}
	// The first answer stands: a later decision gets it back, not its own.
	if standing, err := waits.Decide(ctx, live, store.Answer{Result: "exited", At: now.Add(time.Second)}); err != nil || !matchesAnswer(standing) {
		t.Fatalf("a second decision: standing=%+v err=%v", standing, err)
	}
	// An answer older than kept is dropped by the next add, though the wait's
	// own deadline is still ahead.
	stale, err := waits.Add(ctx, store.Wait{Agent: "a2", Turn: "t2", Deadline: now.Add(time.Hour)}, now, kept)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := waits.Decide(ctx, stale, store.Answer{Result: "reached", At: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := waits.Add(ctx, store.Wait{Send: "m2", Deadline: now.Add(time.Hour)}, now, kept); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := waits.Get(ctx, stale); ok {
		t.Fatal("a wait answered long ago was kept")
	}
	if standing, err := waits.Decide(ctx, old, answer); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deciding a pruned wait: standing=%+v err=%v", standing, err)
	}
}

func TestAFreshWaitAnswerSurvivesAnOldDeadline(t *testing.T) {
	waits := sqlitetest.Open(t).Waits()
	now := time.Now().Truncate(time.Millisecond)
	kept := 10 * time.Minute
	past := now.Add(-time.Hour)
	id, err := waits.Add(ctx, store.Wait{Send: "m1", Deadline: past}, past, kept)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := waits.Decide(ctx, id, store.Answer{Result: "timed_out", At: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := waits.Add(ctx, store.Wait{Send: "m2", Deadline: now}, now, kept); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := waits.Get(ctx, id); err != nil || !ok || got.Answer == nil || got.Answer.Result != "timed_out" {
		t.Fatalf("fresh answer pruned: got=%+v ok=%v err=%v", got, ok, err)
	}
}

func TestAgentsSaveAsADiffAndKeepTheirCounter(t *testing.T) {
	agentsRepo := sqlitetest.Open(t).Agents()
	one := agents.Agent{ID: "a1", Kind: "claude", Pane: "%1", State: agents.Working, Session: "s1"}
	two := agents.Agent{ID: "a2", Kind: "codex", Pane: "%2", State: agents.Settled}
	if err := agentsRepo.Save(ctx, agents.Snapshot{Agents: map[string]agents.Agent{"a1": one, "a2": two}, Next: 5}); err != nil {
		t.Fatal(err)
	}
	one.State = agents.Settled
	if err := agentsRepo.Save(ctx, agents.Snapshot{Agents: map[string]agents.Agent{"a1": one}, Next: 6}); err != nil {
		t.Fatal(err)
	}
	loaded, err := agentsRepo.Load(ctx)
	if err != nil || loaded.Next != 6 || len(loaded.Agents) != 1 || loaded.Agents["a1"].State != agents.Settled || loaded.Agents["a1"].Session != "s1" {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}
	empty, err := sqlitetest.Open(t).Agents().Load(ctx)
	if err != nil || len(empty.Agents) != 0 || empty.Next != 0 {
		t.Fatalf("a new database: %+v %v", empty, err)
	}
}

func TestADeliveryLedgerSavesWithTheAgentsInOneTransaction(t *testing.T) {
	db := sqlitetest.Open(t)
	ledger := delivery.Ledger{Sends: map[string]delivery.Send{"m1": {ID: "m1", Agent: "a1", State: delivery.Queued, Text: "hi", Updated: time.Now()}}, Next: 1}
	snapshot := agents.Snapshot{Agents: map[string]agents.Agent{"a1": {ID: "a1", Kind: "claude", Pane: "%1", State: agents.Settled, Starts: 3}}, Next: 1}
	if err := db.Deliveries().Save(ctx, ledger, &snapshot); err != nil {
		t.Fatal(err)
	}
	ledger.Sends["m1"] = delivery.Send{ID: "m1", Agent: "a1", State: delivery.Submitted, Text: "hi"}
	delete(ledger.Sends, "none")
	if err := db.Deliveries().Save(ctx, ledger, nil); err != nil {
		t.Fatal(err)
	}
	loaded, err := db.Deliveries().Load(ctx)
	if err != nil || loaded.Next != 1 || loaded.Sends["m1"].State != delivery.Submitted {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}
	if saved, _ := db.Agents().Load(ctx); saved.Agents["a1"].Starts != 3 {
		t.Fatalf("the agents saved beside the ledger: %+v", saved)
	}
	delete(ledger.Sends, "m1")
	if err := db.Deliveries().Save(ctx, ledger, nil); err != nil {
		t.Fatal(err)
	}
	if loaded, _ := db.Deliveries().Load(ctx); len(loaded.Sends) != 0 {
		t.Fatalf("a dropped send remains: %+v", loaded)
	}
}

func TestAFailedAgentSaveRollsBackTheDeliveryAndBothCounters(t *testing.T) {
	db := sqlitetest.Open(t)
	ledger := delivery.Ledger{Next: 1, Sends: map[string]delivery.Send{"m1": {ID: "m1", State: delivery.Queued}}}
	base := agents.Snapshot{Next: 1, Agents: map[string]agents.Agent{"a1": {ID: "a1", Starts: 1}}}
	if err := db.Deliveries().Save(ctx, ledger, &base); err != nil {
		t.Fatal(err)
	}
	ledger.Sends = map[string]delivery.Send{"m2": {ID: "m2", State: delivery.Submitted}}
	ledger.Next = 2
	base.Agents = map[string]agents.Agent{"a2": {ID: "a2", Starts: 2}}
	// SQLite cannot store this unsigned counter; the other writes have already run.
	base.Next = ^uint64(0)
	if err := db.Deliveries().Save(ctx, ledger, &base); err == nil {
		t.Fatal("save accepted an unrepresentable agent counter")
	}
	got, err := db.Deliveries().Load(ctx)
	if err != nil || got.Next != 1 || len(got.Sends) != 1 || got.Sends["m1"].State != delivery.Queued {
		t.Fatalf("delivery after rollback: %+v, %v", got, err)
	}
	seen, err := db.Agents().Load(ctx)
	if err != nil || seen.Next != 1 || len(seen.Agents) != 1 || seen.Agents["a1"].Starts != 1 {
		t.Fatalf("agents after rollback: %+v, %v", seen, err)
	}
}

func TestAutomationSuspensionKeepsItsFirstTimestampUntilCleared(t *testing.T) {
	jobs := sqlitetest.Open(t).Automations()
	first := time.Date(2026, 11, 24, 10, 0, 0, 123, time.UTC)
	if err := jobs.RecordDisabled(ctx, first); err != nil {
		t.Fatal(err)
	}
	later := first.Add(time.Hour)
	if err := jobs.RecordDisabled(ctx, later); err != nil {
		t.Fatal(err)
	}
	saved, err := jobs.Load(ctx)
	if err != nil || !saved.DisabledAt.Equal(first) {
		t.Fatalf("disabled at %v, err=%v, want %v", saved.DisabledAt, err, first)
	}
	saved.DisabledAt = time.Time{}
	if err := jobs.Save(ctx, saved); err != nil {
		t.Fatal(err)
	}
	saved, err = jobs.Load(ctx)
	if err != nil || !saved.DisabledAt.IsZero() {
		t.Fatalf("disabled at %v after clearing, err=%v", saved.DisabledAt, err)
	}
	if err := jobs.RecordDisabled(ctx, later); err != nil {
		t.Fatal(err)
	}
	saved, err = jobs.Load(ctx)
	if err != nil || !saved.DisabledAt.Equal(later) {
		t.Fatalf("disabled at %v, err=%v, want %v", saved.DisabledAt, err, later)
	}
}

func TestAutomationsSaveTheirRuntimeStatesAndRunCounter(t *testing.T) {
	repo := sqlitetest.Open(t).Automations()
	saved := automations.Saved{
		Runtime: map[string]automations.Automation{"nightly": {Name: "nightly", Prompt: "check"}},
		States:  map[string]automations.State{"local/nightly": {Failures: 2, Runs: []automations.Run{{ID: "r1", Outcome: automations.Done}}}},
		NextRun: 7,
	}
	if err := repo.Save(ctx, saved); err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.Load(ctx)
	if err != nil || loaded.NextRun != 7 || loaded.Runtime["nightly"].Prompt != "check" || loaded.States["local/nightly"].Failures != 2 || loaded.States["local/nightly"].Runs[0].ID != "r1" {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}
	if err := repo.Save(ctx, automations.Saved{NextRun: 8}); err != nil {
		t.Fatal(err)
	}
	if loaded, _ := repo.Load(ctx); len(loaded.Runtime) != 0 || len(loaded.States) != 0 || loaded.NextRun != 8 {
		t.Fatalf("removed automations remain: %+v", loaded)
	}
}

func TestTheAuditLogFiltersAndKeepsOnlyTheNewestEntries(t *testing.T) {
	log := sqlitetest.Open(t).AuditLog()
	start := time.Now().Truncate(time.Millisecond)
	for index, action := range []string{"send", "session.remove", "send"} {
		if err := log.Append(ctx, audit.Entry{Time: start.Add(time.Duration(index) * time.Minute), Agent: "a1", Kind: "claude", Pane: "%1", Action: action, Target: "a2"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := log.Append(ctx, audit.Entry{Time: start.Add(time.Hour), Agent: "a2", Action: "send", Detail: string(make([]byte, 600))}); err != nil {
		t.Fatal(err)
	}
	all, err := log.Query(ctx, audit.Filter{})
	if err != nil || len(all) != 4 || all[0].Action != "send" || all[3].Agent != "a2" || len(all[3].Detail) != audit.MaxDetail+len("…") {
		t.Fatalf("all=%+v err=%v", all, err)
	}
	for filter, want := range map[audit.Filter]int{
		{Agent: "a1"}:                               3,
		{Action: "session"}:                         1,
		{Action: "send", Limit: 2}:                  2,
		{Since: start.Add(90 * time.Second)}:        2,
		{Agent: "a1", Action: "send", Since: start}: 2,
		{Action: "sess%"}:                           0,
	} {
		if got, _ := log.Query(ctx, filter); len(got) != want {
			t.Errorf("%+v: %d entries, want %d", filter, len(got), want)
		}
	}
	newest, _ := log.Query(ctx, audit.Filter{Limit: 1})
	if len(newest) != 1 || newest[0].Agent != "a2" {
		t.Fatalf("newest=%+v", newest)
	}
}

func TestLayoutsPinAMovedCurrentAndKeepItThroughLaterSaves(t *testing.T) {
	layouts := sqlitetest.Open(t).Layouts()
	if _, ok, err := layouts.Current(ctx); ok || err != nil {
		t.Fatalf("empty: ok=%v err=%v", ok, err)
	}
	if err := layouts.Pin(ctx); err != nil {
		t.Fatalf("pin with nothing current: %v", err)
	}
	old := restore.Saved{BootID: "old", TakenAt: time.Now(), Sessions: []restore.SavedSession{{Name: "web"}}}
	if err := layouts.Save(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := layouts.Pin(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := layouts.Current(ctx); ok {
		t.Fatal("the pinned layout is still current")
	}
	if err := layouts.Save(ctx, restore.Saved{BootID: "new", TakenAt: time.Now(), Sessions: []restore.SavedSession{{Name: "api"}}}); err != nil {
		t.Fatal(err)
	}
	previous, ok, err := layouts.Previous(ctx)
	if err != nil || !ok || previous.BootID != "old" || previous.Version != restore.Version || previous.Sessions[0].Name != "web" {
		t.Fatalf("previous=%+v ok=%v err=%v", previous, ok, err)
	}
	if err := layouts.Discard(ctx); err != nil {
		t.Fatal(err)
	}
	if err := layouts.Discard(ctx); err != nil {
		t.Fatalf("a second discard: %v", err)
	}
	if _, ok, _ := layouts.Previous(ctx); ok {
		t.Fatal("the pin remains")
	}
	if current, ok, _ := layouts.Current(ctx); !ok || current.BootID != "new" {
		t.Fatalf("current=%+v ok=%v", current, ok)
	}
}

func storePeer() store.Peer { return store.Peer{Token: "t", Target: "x"} }

func TestEveryWorktreeStateAndOriginTheCodeNamesIsAcceptedBySchema(t *testing.T) {
	worktrees := sqlitetest.Open(t).Worktrees()
	states := []store.WorktreeState{store.Creating, store.SettingUp, store.Ready, store.SetupFailed, store.Merging, store.Removing, store.Kept}
	origins := []store.WorktreeOrigin{store.Made, store.Adopted, store.Supplied}
	for index, state := range states {
		path := "/w/" + string(state)
		err := worktrees.Put(ctx, path, store.Worktree{Origin: origins[index%len(origins)], State: state})
		if err != nil {
			t.Errorf("state %q: %v", state, err)
		}
	}
	for _, origin := range origins {
		if err := worktrees.Put(ctx, "/o/"+string(origin), store.Worktree{Origin: origin, State: store.Ready}); err != nil {
			t.Errorf("origin %q: %v", origin, err)
		}
	}
}

// Over any run of a tmux server's sessions, where tmux reuses an id for a
// session made later, a short id names one session only, and a session
// keeps its short id while it lives.
func FuzzAShortIDIsNeverReused(f *testing.F) {
	f.Add([]byte{0b0001, 0b0011, 0xff, 0b0101, 0xff, 0b0001})
	f.Add([]byte{1, 2, 3, 0xff, 0xff, 3, 2, 0xff, 1})
	f.Fuzz(func(t *testing.T, data []byte) {
		sessions := sqlitetest.Open(t).Sessions()
		type session struct{ id, created string }
		owner := map[string]session{}
		last := map[session]string{}
		step := map[mux.SessionID]string{}
		mint := func() {
			ids, err := sessions.Mint(ctx, "tmux/default", step)
			if err != nil {
				t.Fatal(err)
			}
			now := map[session]string{}
			for id, created := range step {
				live := session{string(id), created}
				short := ids[id]
				if was, ok := owner[short]; ok && was != live {
					t.Fatalf("short id %s named %v, now %v", short, was, live)
				}
				if before, ok := last[live]; ok && before != short {
					t.Fatalf("%v went from %s to %s while it lived", live, before, short)
				}
				owner[short], now[live] = live, short
			}
			last = now
		}
		for _, b := range data {
			if b == 0xff {
				mint()
				step = map[mux.SessionID]string{}
				continue
			}
			step[mux.SessionID(fmt.Sprintf("$%d", b&3))] = fmt.Sprintf("%d", b>>2&3)
		}
		mint()
	})
}
