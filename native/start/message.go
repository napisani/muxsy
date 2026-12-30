package start

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

// The kinds of Message, as web/app/native.ts names them.
const (
	// Badge shows Count, how many agents wait on the person.
	Badge = "badge"
	// Open shows URL outside the app.
	Open = "open"
	// Home returns to the start page, for Reason.
	Home = "home"
)

// Why the start page is shown, as start.js reads them. It also knows "failed",
// a page that did not load, from Android's activity.
const (
	// Choose is a person who wants another host.
	Choose = "choose"
	// Unpaired is a page that found no pairing: the app was closed before it
	// had one, say.
	Unpaired = "unpaired"
	// Revoked is a pairing the daemon no longer accepts.
	Revoked = "revoked"
)

// Message is what the daemon's page asks of the app.
type Message struct {
	Type   string `json:"type"`
	Count  int    `json:"count"`
	URL    string `json:"url"`
	Reason string `json:"reason"`
	Token  string `json:"token"`
}

// prefix keeps the web view's host from reading a message as its own.
const prefix = "muxsy:"

var errMessage = errors.New("not a message from the page")

// NewToken is a token for one launch, which only the daemon's page is given.
func NewToken() string { return rand.Text() }

// Parse reads a message that carries token. Any frame in the web view can post
// one, a widget's sandboxed document included, and not every platform says
// which did.
func Parse(text, token string) (Message, error) {
	var message Message
	body, ok := strings.CutPrefix(text, prefix)
	if !ok || json.Unmarshal([]byte(body), &message) != nil || subtle.ConstantTimeCompare([]byte(message.Token), []byte(token)) != 1 {
		return Message{}, errMessage
	}
	if message.Type == Home && message.Reason != Unpaired && message.Reason != Revoked {
		message.Reason = Choose
	}
	if message.Type == Open {
		if target, err := url.Parse(message.URL); err != nil || (target.Scheme != "https" && target.Scheme != "http") {
			return Message{}, errMessage
		}
	}
	return message, nil
}
