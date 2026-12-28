package auth

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/store/sqlite"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

var ctx = context.Background()

func newPairings(t *testing.T) (*Pairings, *clock, *sqlite.Pairings) {
	t.Helper()
	stored := sqlitetest.Open(t).Pairings()
	at := &clock{now: time.Date(2026, 11, 18, 22, 0, 0, 0, time.UTC)}
	return New(stored, at.Now), at, stored
}

func TestTheStoreHoldsOnlyATokensHash(t *testing.T) {
	pairings, _, stored := newPairings(t)
	code, _, _ := pairings.NewCode("supermicro", api.PairPeer)
	token, id, err := pairings.Exchange(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	pairing, ok, err := stored.Get(ctx, id)
	if err != nil || !ok || pairing.TokenHash == "" || strings.Contains(pairing.TokenHash, token) {
		t.Fatalf("pairing=%+v ok=%v err=%v", pairing, ok, err)
	}
}

func TestACodePairsOnceAndOnlyBeforeItExpires(t *testing.T) {
	pairings, at, stored := newPairings(t)
	if _, _, err := pairings.NewCode("  ", api.PairPeer); err == nil {
		t.Fatal("a pairing without a label")
	}
	code, _, err := pairings.NewCode("supermicro", api.PairPeer)
	if err != nil {
		t.Fatal(err)
	}
	token, id, err := pairings.Exchange(ctx, code)
	if err != nil || !strings.HasPrefix(token, tokenPrefix) || id != "p1" {
		t.Fatalf("token=%q id=%q err=%v", token, id, err)
	}
	if _, _, err := pairings.Exchange(ctx, code); !errors.Is(err, ErrDenied) {
		t.Fatalf("a spent code: %v", err)
	}
	if got, err := pairings.Verify(ctx, token); err != nil || got.ID != "p1" || got.Kind != api.PairPeer {
		t.Fatalf("verify=%+v err=%v", got, err)
	}
	if _, err := pairings.Verify(ctx, token+"x"); !errors.Is(err, ErrDenied) {
		t.Fatalf("a wrong token: %v", err)
	}
	if pairing, _, _ := stored.Get(ctx, "p1"); strings.Contains(pairing.TokenHash, token) {
		t.Fatal("the token is stored")
	}

	late, _, _ := pairings.NewCode("nicks-mbp", api.PairPeer)
	at.now = at.now.Add(CodeLifetime)
	if _, _, err := pairings.Exchange(ctx, late); !errors.Is(err, ErrDenied) {
		t.Fatalf("an expired code: %v", err)
	}
}

func TestATicketOpensOneConnectionWhileItsPairingStands(t *testing.T) {
	pairings, at, _ := newPairings(t)
	code, _, _ := pairings.NewCode("supermicro", api.PairPeer)
	_, id, err := pairings.Exchange(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	ticket, _ := pairings.NewTicket(id)
	if got, err := pairings.SpendTicket(ctx, ticket); err != nil || got.ID != id || got.Kind != api.PairPeer {
		t.Fatalf("spend=%+v err=%v", got, err)
	}
	if _, err := pairings.SpendTicket(ctx, ticket); !errors.Is(err, ErrDenied) {
		t.Fatalf("a spent ticket: %v", err)
	}
	expired, _ := pairings.NewTicket(id)
	at.now = at.now.Add(TicketLifetime)
	if _, err := pairings.SpendTicket(ctx, expired); !errors.Is(err, ErrDenied) {
		t.Fatalf("an expired ticket: %v", err)
	}
	revoked, _ := pairings.NewTicket(id)
	if _, err := pairings.Revoke(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := pairings.SpendTicket(ctx, revoked); !errors.Is(err, ErrDenied) {
		t.Fatalf("a revoked pairing's ticket: %v", err)
	}
}

func TestListAndRevokeByLabel(t *testing.T) {
	pairings, at, _ := newPairings(t)
	for _, label := range []string{"supermicro", "laptop", "laptop"} {
		code, _, _ := pairings.NewCode(label, api.PairPeer)
		if _, _, err := pairings.Exchange(ctx, code); err != nil {
			t.Fatal(err)
		}
		at.now = at.now.Add(time.Minute)
	}
	listed, err := pairings.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 3 || listed[0].Label != "supermicro" || listed[0].ID != "p1" {
		t.Fatalf("listed=%+v", listed)
	}
	var ambiguous *AmbiguousLabelError
	if _, err := pairings.Revoke(ctx, "laptop"); !errors.As(err, &ambiguous) || !slices.Equal(ambiguous.IDs, []string{"p2", "p3"}) {
		t.Fatalf("an ambiguous label: %v", err)
	}
	if id, err := pairings.Revoke(ctx, "supermicro"); err != nil || id != "p1" {
		t.Fatalf("revoke=%q err=%v", id, err)
	}
	if _, err := pairings.Revoke(ctx, "supermicro"); err == nil {
		t.Fatal("revoked twice")
	}
}

func TestOnlyLocalPrivateAndTailnetPeersAreTrusted(t *testing.T) {
	for address, want := range map[string]bool{
		"127.0.0.1": true, "::1": true, "10.1.2.3": true, "172.20.0.1": true, "192.168.1.9": true,
		"100.101.102.103": true, "fd7a:115c:a1e0::1": true, "::ffff:192.168.1.9": true,
		"8.8.8.8": false, "172.32.0.1": false, "100.128.0.1": false, "2001:4860::8888": false,
	} {
		if got := Trusted(netip.MustParseAddr(address)); got != want {
			t.Errorf("%s trusted=%v want %v", address, got, want)
		}
	}
}
