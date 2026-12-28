// Package auth decides who may use a daemon over the network: hosts paired
// with a token (N29: one full-control grant), and only from peers on this
// machine, a private network or a tailnet.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/store"
)

// AmbiguousLabelError is a label several pairings share, so it names none.
type AmbiguousLabelError struct {
	Label string
	IDs   []string
}

func (e *AmbiguousLabelError) Error() string {
	return fmt.Sprintf("%q labels %d pairings (%s); revoke by id", e.Label, len(e.IDs), strings.Join(e.IDs, ", "))
}

const (
	// CodeLifetime is how long a pairing code can be exchanged for a token.
	CodeLifetime = 5 * time.Minute
	// TicketLifetime is how long a WebSocket ticket can open a connection.
	TicketLifetime = 30 * time.Second
	tokenPrefix    = "mxs_"
)

// ErrDenied is a credential that is unknown, spent, expired or revoked.
var ErrDenied = errors.New("not paired with this daemon")

// Pairings mints and checks the credentials of paired hosts. Tokens live in
// the store as hashes; codes and tickets, which are short-lived, in memory.
type Pairings struct {
	store store.Pairings
	now   func() time.Time

	mu      sync.Mutex
	codes   map[string]pending
	tickets map[string]pending
}

// pending is an unspent code or ticket, keyed by its hash.
type pending struct {
	expires time.Time
	// label names the pairing a code makes; pairing is the one a ticket
	// opens a connection for.
	label   string
	kind    api.PairingKind
	pairing string
}

func New(stored store.Pairings, now func() time.Time) *Pairings {
	return &Pairings{store: stored, now: now, codes: make(map[string]pending), tickets: make(map[string]pending)}
}

func secret() (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(random), nil
}

func hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// NewCode mints a single-use code for a browser or peer.
func (p *Pairings) NewCode(label string, kind api.PairingKind) (string, time.Time, error) {
	if kind != api.PairBrowser && kind != api.PairPeer {
		return "", time.Time{}, errors.New("a pairing kind must be browser or peer")
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return "", time.Time{}, errors.New("a pairing needs a label, such as the other host's name")
	}
	code, err := secret()
	if err != nil {
		return "", time.Time{}, err
	}
	expires := p.now().Add(CodeLifetime)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep()
	p.codes[hash(code)] = pending{expires: expires, label: label, kind: kind}
	return code, expires, nil
}

// ExchangePeer confines the loopback SSH endpoints to peer credentials.
func (p *Pairings) ExchangePeer(ctx context.Context, code string) (string, string, error) {
	return p.exchange(ctx, code, api.PairPeer)
}

// Exchange spends code and records a pairing; the token it returns is shown
// this once and never stored.
func (p *Pairings) Exchange(ctx context.Context, code string) (token, id string, err error) {
	return p.exchange(ctx, code, "")
}

func (p *Pairings) exchange(ctx context.Context, code string, required api.PairingKind) (token, id string, err error) {
	p.mu.Lock()
	entry, ok := p.codes[hash(code)]
	if required != "" && entry.kind != required {
		p.mu.Unlock()
		return "", "", ErrDenied
	}
	delete(p.codes, hash(code))
	p.mu.Unlock()
	if !ok || !p.now().Before(entry.expires) {
		return "", "", ErrDenied
	}
	random, err := secret()
	if err != nil {
		return "", "", err
	}
	token = tokenPrefix + random
	id, err = p.store.Add(ctx, store.Pairing{Label: entry.label, Kind: entry.kind, TokenHash: hash(token), Created: p.now().UTC()})
	if err != nil {
		return "", "", err
	}
	return token, id, nil
}

// Verify returns the pairing without exposing the stored token hash.
func (p *Pairings) Verify(ctx context.Context, token string) (Pairing, error) {
	digest := hash(token)
	pairings, err := p.store.List(ctx)
	if err != nil {
		return Pairing{}, err
	}
	for _, pairing := range pairings {
		if subtle.ConstantTimeCompare([]byte(pairing.TokenHash), []byte(digest)) == 1 {
			return publicPairing(pairing), nil
		}
	}
	return Pairing{}, ErrDenied
}

// NewTicket mints a single-use ticket that opens one WebSocket for pairing,
// so the long-lived token stays out of the URL.
func (p *Pairings) NewTicket(pairing string) (string, error) {
	ticket, err := secret()
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep()
	p.tickets[hash(ticket)] = pending{expires: p.now().Add(TicketLifetime), pairing: pairing}
	return ticket, nil
}

// SpendTicket returns the pairing once, and only while it stands.
func (p *Pairings) SpendTicket(ctx context.Context, ticket string) (Pairing, error) {
	p.mu.Lock()
	entry, ok := p.tickets[hash(ticket)]
	delete(p.tickets, hash(ticket))
	p.mu.Unlock()
	if !ok || !p.now().Before(entry.expires) {
		return Pairing{}, ErrDenied
	}
	pairing, ok, err := p.store.Get(ctx, entry.pairing)
	if err != nil {
		return Pairing{}, err
	}
	if !ok {
		return Pairing{}, ErrDenied
	}
	return publicPairing(pairing), nil
}

// sweep drops expired codes and tickets; the caller holds mu.
func (p *Pairings) sweep() {
	now := p.now()
	for _, entries := range []map[string]pending{p.codes, p.tickets} {
		for key, entry := range entries {
			if !now.Before(entry.expires) {
				delete(entries, key)
			}
		}
	}
}

// Paired reports whether the pairing with id stands.
func (p *Pairings) Paired(ctx context.Context, id string) (bool, error) {
	_, ok, err := p.store.Get(ctx, id)
	return ok, err
}

// Pairing is what `muxsy host pairings` shows: never the token or its hash.
type Pairing struct {
	ID      string
	Label   string
	Kind    api.PairingKind
	Created time.Time
}

func publicPairing(p store.Pairing) Pairing {
	return Pairing{ID: p.ID, Label: p.Label, Kind: p.Kind, Created: p.Created}
}

func (p *Pairings) List(ctx context.Context) ([]Pairing, error) {
	stored, err := p.store.List(ctx)
	if err != nil {
		return nil, err
	}
	listed := make([]Pairing, 0, len(stored))
	for _, pairing := range stored {
		listed = append(listed, publicPairing(pairing))
	}
	slices.SortFunc(listed, func(a, b Pairing) int { return a.Created.Compare(b.Created) })
	return listed, nil
}

// Revoke removes the pairing with id, or the only one with that label, and
// returns its id.
func (p *Pairings) Revoke(ctx context.Context, which string) (string, error) {
	pairings, err := p.store.List(ctx)
	if err != nil {
		return "", err
	}
	revoked := ""
	var labelled []string
	for _, pairing := range pairings {
		switch {
		case pairing.ID == which:
			revoked = which
		case pairing.Label == which:
			labelled = append(labelled, pairing.ID)
		}
	}
	if revoked == "" {
		switch len(labelled) {
		case 0:
			return "", fmt.Errorf("no pairing %q", which)
		case 1:
			revoked = labelled[0]
		default:
			slices.Sort(labelled)
			return "", &AmbiguousLabelError{Label: which, IDs: labelled}
		}
	}
	if err := p.store.Remove(ctx, revoked); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("no pairing %q", which)
		}
		return "", err
	}
	return revoked, nil
}

// trusted are the networks a widely bound listener accepts peers from.
var trusted = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	// Carrier-grade NAT, which Tailscale uses for its IPv4 addresses.
	netip.MustParsePrefix("100.64.0.0/10"),
	// Unique local IPv6, which holds Tailscale's IPv6 addresses.
	netip.MustParsePrefix("fc00::/7"),
}

// Trusted reports whether a peer at address may connect at all; it must
// still present a paired token.
func Trusted(address netip.Addr) bool {
	address = address.Unmap()
	for _, prefix := range trusted {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}
