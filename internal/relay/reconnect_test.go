package relay_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

func relayRows(list api.SessionList) []string {
	var rows []string
	for _, row := range list.All {
		rows = append(rows, fmt.Sprintf("session:%s/%s %s %v", row.Host, row.ShortID, row.Name, row.Freshness))
	}
	for _, host := range list.HostStates {
		rows = append(rows, fmt.Sprintf("host:%s %v", host.Name, host.Freshness))
	}
	slices.Sort(rows)
	return rows
}

func TestAReconnectingPeerCannotReplaceItsNeighborsRows(t *testing.T) {
	alpha := startNode(t, "alpha", muxtest.New(muxtest.Session("$1", "same")))
	beta := startNode(t, "beta", muxtest.New(muxtest.Session("$1", "same")))
	gamma := startNode(t, "gamma", muxtest.New(muxtest.Session("$1", "same")))
	alpha.link(t, beta, gamma)
	defer alpha.link(t)
	alpha.waitFor(t, "both peers", func(l api.SessionList) bool { return hasRow(l, "beta:same") && hasRow(l, "gamma:same") })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client, err := apiclient.Dial(ctx, alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	initial, events, err := client.Subscribe(ctx, api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	mirror := apiclient.NewMirror(*initial.List, initial.Seq)
	retained := mirror.List()
	before := relayRows(retained)
	var replay api.Event
	catchUp := func(list api.SessionList) {
		t.Helper()
		want := relayRows(list)
		for !slices.Equal(relayRows(mirror.List()), want) {
			ev, err := events.Next(ctx)
			if err != nil {
				t.Fatalf("mirror=%v want=%v: %v", relayRows(mirror.List()), want, err)
			}
			mirror.Apply(ev)
			if replay.Seq == 0 {
				replay = ev
			}
		}
		if mirror.Apply(replay) || !slices.Equal(relayRows(retained), before) {
			t.Fatal("replay changed current or retained rows")
		}
	}
	alpha.link(t, gamma)
	catchUp(alpha.waitFor(t, "beta removed", func(l api.SessionList) bool { return len(l.HostStates) == 1 && !hasRow(l, "beta:same") }))
	beta.backend.SetSessions(muxtest.Session("$1", "renamed"))
	if err := apiclient.Notify(ctx, beta.paths.Socket()); err != nil {
		t.Fatal(err)
	}
	beta.waitFor(t, "offline rename", func(l api.SessionList) bool { return hasRow(l, "local:renamed") })
	alpha.link(t, beta, gamma)
	catchUp(alpha.waitFor(t, "beta rejoined", func(l api.SessionList) bool { return hasRow(l, "beta:renamed") && hasRow(l, "gamma:same") }))
	alpha.link(t, beta)
	catchUp(alpha.waitFor(t, "gamma removed", func(l api.SessionList) bool { return len(l.HostStates) == 1 && !hasRow(l, "gamma:same") }))
}
