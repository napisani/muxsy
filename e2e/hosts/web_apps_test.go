package hosts_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestConfiguredWebUIsShareTheDaemonAndPairIndependentlyOfTheBundledBuild(t *testing.T) {
	s := sandbox.New(t)
	for _, name := range []string{"ops", "review"} {
		dir := filepath.Join(s.Home, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><title>"+name+"</title>"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const policy = `capabilities = { web = true, federation = { dial = false } }`
	s.WriteConfig(policy)
	s.NewSession("alpha")
	s.Client()
	hello := networkHello(t, s)
	assertWebPage(t, hello.Listen, "/", http.StatusNotFound, "")
	if len(hello.WebApps) != 0 {
		t.Fatalf("web access unexpectedly enabled a build: %+v", hello.WebApps)
	}

	s.StopDaemon()
	s.WriteConfig(policy + "\n" + `
web = { apps = { ops = "~/ops", review = "~/review" } }
ui_config = { review = { theme = "light", page_size = 25 } }
`)
	s.Client()
	hello = networkHello(t, s)
	assertWebPage(t, hello.Listen, "/", http.StatusNotFound, "")
	assertWebPage(t, hello.Listen, "/ui/ops/", http.StatusOK, "<title>ops</title>")
	assertWebPage(t, hello.Listen, "/ui/review/issues/1", http.StatusOK, "<title>review</title>")
	assertWebPage(t, hello.Listen, "/v1/not-an-endpoint", http.StatusNotFound, "")
	if got := s.Muxsy("web"); got.Code == 0 || !strings.Contains(got.Stderr, "ops, review") {
		t.Fatalf("unqualified web link: %+v", got)
	}
	link := webAppLink(t, s, "review")
	if link.Path != "/ui/review/" {
		t.Fatalf("unexpected entry path %s", link.Path)
	}
	code, ok := strings.CutPrefix(link.Fragment, "pair=")
	if !ok || code == "" {
		t.Fatal("missing pairing code")
	}
	remote := apiclient.Remote{Address: link.Host}
	paired, err := apiclient.Pair(t.Context(), remote, code)
	if err != nil {
		t.Fatal(err)
	}
	client, err := apiclient.DialNetwork(t.Context(), remote, paired.Token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListSessions(t.Context()); err != nil {
		t.Fatal(err)
	}
	if config, err := client.UIConfig(t.Context(), "review"); err != nil || string(config) != `{"page_size":25,"theme":"light"}` {
		t.Fatalf("config=%s err=%v", config, err)
	}
	_ = client.Close()

	s.StopDaemon()
	s.WriteConfig(policy + "\n" + `web = { default_web_ui = true, apps = { ops = "~/ops" } }`)
	s.Client()
	if got := webAppLink(t, s); got.Path != "/" {
		t.Fatalf("plain muxsy web no longer selects the bundled path: %s", got.Path)
	}
	if got := webAppLink(t, s, "ops"); got.Path != "/ui/ops/" {
		t.Fatalf("custom app was displaced by bundled app: %s", got.Path)
	}
}

func webAppLink(t *testing.T, s *sandbox.Sandbox, args ...string) *url.URL {
	t.Helper()
	res := s.Muxsy(append([]string{"web", "--json"}, args...)...)
	var output struct{ Links []struct{ URL string } }
	if err := json.Unmarshal([]byte(res.Stdout), &output); err != nil || res.Code != 0 || len(output.Links) != 1 {
		t.Fatalf("web link: exit=%d, err=%v, %s", res.Code, err, res.Stderr)
	}
	link, err := url.Parse(output.Links[0].URL)
	if err != nil {
		t.Fatal("unparseable pairing link")
	}
	return link
}

func assertWebPage(t *testing.T, address, path string, status int, contains string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+address+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status || !strings.Contains(string(body), contains) {
		t.Fatalf("GET %s: status=%d, body=%q, err=%v", path, res.StatusCode, body, err)
	}
}
