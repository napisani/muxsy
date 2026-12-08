package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

func TestPreviewIgnoresRepliesForSupersededRequests(t *testing.T) {
	picker := app{
		client: &apiclient.Client{},
		rows:   []api.Session{{Host: api.LocalHost, ID: "$1", Name: "first"}, {Host: api.LocalHost, ID: "$2", Name: "second"}},
	}
	first, _ := picker.key("p")
	second, _ := first.key("p")
	updated, _ := second.Update(previewed{request: second.previewRequest, text: "new pane text"})
	updated, _ = updated.Update(previewed{request: first.previewRequest, text: "old pane text"})
	if screen := updated.View().Content; !strings.Contains(screen, "new pane text") || strings.Contains(screen, "old pane text") {
		t.Fatalf("an older reply replaced the preview: %q", screen)
	}

	away, _ := second.key("down")
	back, _ := away.key("up")
	updated, _ = back.Update(previewed{request: second.previewRequest, text: "old pane text"})
	if screen := updated.View().Content; strings.Contains(screen, "old pane text") {
		t.Fatalf("a reply for the previous selection reached the preview: %q", screen)
	}
}

func TestSwitchStatusDistinguishesLostRepliesFromDaemonErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"deadline", context.DeadlineExceeded, "Switch outcome unknown"},
		{"disconnect", errors.New("lost the connection"), "Switch outcome unknown"},
		{"rejected", &api.Error{Code: api.CodeSessionGone, Message: "The session is gone"}, "The session is gone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			picker := app{switching: true, status: "Connected"}
			updated, _ := picker.Update(switched{err: tc.err})
			updated, _ = updated.Update(disconnected{err: errors.New("lost the connection")})
			screen := updated.View().Content
			if !strings.Contains(screen, tc.want) || !strings.Contains(screen, "Disconnected; retrying") {
				t.Fatalf("missing switch outcome or connection status in %q", screen)
			}
		})
	}
}
