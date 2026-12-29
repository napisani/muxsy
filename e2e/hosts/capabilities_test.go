package hosts_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestListenerAdmitsOnlyTheConfiguredNetworkRoles(t *testing.T) {
	s := sandbox.New(t)
	s.WriteConfig(`capabilities = { web = true, federation = { accept = true, dial = false } }`)
	s.NewSession("alpha")
	client := s.Client()
	full := networkHello(t, s)
	browser := pairRole(t, client, full, api.PairBrowser, "peer")
	peer := pairRole(t, client, full, api.PairPeer, "browser")
	ctx := context.Background()
	browserRPC, err := apiclient.DialNetwork(ctx, apiclient.Remote{Address: full.Listen}, browser)
	if err != nil {
		t.Fatal(err)
	}
	defer browserRPC.Close()
	checkPairCodeRefused(t, browserRPC, api.PairPeer, api.CodeForbidden)
	peerTicket, err := apiclient.Ticket(ctx, apiclient.Remote{Address: full.Listen}, peer)
	if err != nil {
		t.Fatal(err)
	}
	// A peer streams this host's panes for its own browsers, not a third host's.
	if conn, response, err := apiclient.DialTerminal(ctx, apiclient.Remote{Address: full.Listen}, peerTicket, "another", "%0"); err == nil || response != http.StatusForbidden {
		if err == nil {
			_ = conn.CloseNow()
		}
		t.Fatalf("peer terminal on a third host: %v (%v)", response, err)
	}

	for _, profile := range []struct {
		name, config, accepted, rejected string
		disabled                         api.PairingKind
		web, accept                      bool
	}{
		{"web-only", `web = true, federation = { dial = false }`, browser, peer, api.PairPeer, true, false},
		{"peer-only", `federation = { accept = true, dial = false }`, peer, browser, api.PairBrowser, false, true},
		{"local-only", `federation = { dial = false }`, "", "", api.PairBrowser, false, false},
	} {
		t.Run(profile.name, func(t *testing.T) {
			s.StopDaemon()
			s.WriteConfig("capabilities = { " + profile.config + " }\nweb = { default_web_ui = true }")
			local := s.Client()
			hello := networkHello(t, s)
			if hello.Capabilities.Web != profile.web || hello.Capabilities.FederationAccept != profile.accept || hello.Capabilities.FederationDial ||
				(hello.Port != 0) != (profile.web || profile.accept) {
				t.Fatalf("wrong effective profile: %+v, %+v", hello, hello.Capabilities)
			}
			if _, err := local.ListSessions(ctx); err != nil {
				t.Fatal(err)
			}
			checkPairCodeRefused(t, local, profile.disabled, api.CodeDisabled)
			if hello.Port == 0 {
				return
			}
			remote := apiclient.Remote{Address: hello.Listen}
			if _, err := apiclient.Ticket(ctx, remote, profile.accepted); err != nil {
				t.Fatalf("typed token did not survive restart: %v", err)
			}
			if _, err := apiclient.Ticket(ctx, remote, profile.rejected); !errors.Is(err, apiclient.ErrNotPaired) {
				t.Fatalf("disabled kind minted a ticket: %v", err)
			}
			page, err := http.Get("http://" + hello.Listen + "/")
			if err != nil {
				t.Fatal(err)
			}
			_ = page.Body.Close()
			if (page.StatusCode == http.StatusOK) != profile.web {
				t.Fatalf("web page returned HTTP %d", page.StatusCode)
			}
		})
	}
}

func TestDoctorReportsPendingNetworkPolicyWithoutOpeningAListener(t *testing.T) {
	s := sandbox.New(t)
	s.WriteConfig(`capabilities = { federation = { dial = false } }`)
	s.NewSession("alpha")
	client := s.Client()
	s.WriteConfig(`capabilities = { web = true, federation = { dial = false } }`)
	s.Eventually(12*time.Second, func() (bool, string) {
		var report api.HostCheck
		if err := client.Call(t.Context(), api.MethodHostCheck, api.HostCheckParams{Local: true}, &report); err != nil {
			return false, err.Error()
		}
		if len(report.Hosts) != 1 {
			return false, "doctor did not return this host's report"
		}
		var web, listen bool
		for _, check := range report.Hosts[0].Checks {
			if check.Status == api.HealthWarn && check.Fix != "" {
				web = web || check.Subject == "capabilities.web" && check.Summary == "disabled"
				listen = listen || check.Subject == "listen" && check.Summary == "not listening"
			}
		}
		return web && listen, "doctor did not report pending web and listen policy"
	})
	if hello := networkHello(t, s); hello.Port != 0 || hello.Capabilities.Web {
		t.Fatalf("reloading policy opened a listener: %+v", hello)
	}
}

func networkHello(t *testing.T, s *sandbox.Sandbox) api.Hello {
	t.Helper()
	hello, err := apiclient.FetchHello(context.Background(), s.Paths().Socket())
	if err != nil || hello.Capabilities == nil {
		t.Fatalf("missing capability report: %+v, %v", hello, err)
	}
	return hello
}

func pairRole(t *testing.T, client *apiclient.Client, hello api.Hello, kind api.PairingKind, label string) string {
	t.Helper()
	ctx := context.Background()
	var code api.PairCode
	if err := client.Call(ctx, api.MethodPairCreate, api.PairCreateParams{Kind: kind, Label: label}, &code); err != nil {
		t.Fatal(err)
	}
	paired, err := apiclient.Pair(ctx, apiclient.Remote{Address: hello.Listen}, code.Code)
	if err != nil {
		t.Fatal(err)
	}
	return paired.Token
}

func checkPairCodeRefused(t *testing.T, client *apiclient.Client, kind api.PairingKind, reason int) {
	t.Helper()
	var code api.PairCode
	err := client.Call(context.Background(), api.MethodPairCreate, api.PairCreateParams{Kind: kind, Label: "test"}, &code)
	var rpc *api.Error
	if !errors.As(err, &rpc) || rpc.Code != reason {
		t.Fatalf("pair code for %s: %v, want RPC error %d", kind, err, reason)
	}
}
