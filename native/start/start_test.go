package start

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
)

type fakeDaemon struct{ err error }

func (d fakeDaemon) Page(context.Context) (Host, error) {
	return Host{URL: "http://127.0.0.1:7323/", Name: "mac"}, d.err
}

func (d fakeDaemon) Code(context.Context) (string, error) { return "CODE", d.err }

func get(t *testing.T, local Local, path string) string {
	t.Helper()
	handler, err := Handler("macos", "secret", local)
	if err != nil {
		t.Fatal(err)
	}
	reply := httptest.NewRecorder()
	handler.ServeHTTP(reply, httptest.NewRequest(http.MethodGet, path, nil))
	// Android's host shows no reply but a 200.
	if reply.Code != http.StatusOK {
		t.Fatalf("%s: status %d", path, reply.Code)
	}
	return strings.TrimSpace(reply.Body.String())
}

func TestThePageIsServedUnderBothItsNames(t *testing.T) {
	for _, path := range []string{"/", "/index.html"} {
		if body := get(t, nil, path); !strings.Contains(body, `src="/start.js"`) {
			t.Errorf("%s: %.80q", path, body)
		}
	}
}

func TestThePageLearnsItsAppAndThisComputersDaemon(t *testing.T) {
	for path, want := range map[string]string{
		"/native.json":     `{"platform":"macos","token":"secret","local":true}`,
		"/local.json":      `{"url":"http://127.0.0.1:7323/","name":"mac"}`,
		"/local/code.json": `{"code":"CODE"}`,
	} {
		if got := get(t, fakeDaemon{}, path); got != want {
			t.Errorf("%s: %s", path, got)
		}
	}
	if got := get(t, fakeDaemon{errors.New("web access is off")}, "/local.json"); got != `{"problem":"web access is off"}` {
		t.Errorf("a problem: %s", got)
	}
	if got := get(t, nil, "/native.json"); got != `{"platform":"macos","token":"secret","local":false}` {
		t.Errorf("a phone: %s", got)
	}
}

// stuckDaemon takes a call and never answers.
type stuckDaemon struct{}

func (stuckDaemon) Page(ctx context.Context) (Host, error) {
	<-ctx.Done()
	return Host{}, ctx.Err()
}

func (d stuckDaemon) Code(ctx context.Context) (string, error) {
	_, err := d.Page(ctx)
	return "", err
}

func TestADaemonThatNeverAnswersIsGivenUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, path := range []string{"/local.json", "/local/code.json"} {
			if got := get(t, stuckDaemon{}, path); !strings.Contains(got, `"problem"`) {
				t.Errorf("%s: %s", path, got)
			}
		}
	})
}

func TestAHostIsAskedForItsNameBeforeItIsOpened(t *testing.T) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"host":"supermicro"}`))
	}))
	address := url.PathEscape(strings.TrimPrefix(daemon.URL, "http://"))
	if got := get(t, nil, "/probe/"+address); got != `{"name":"supermicro"}` {
		t.Errorf("a host that answers: %s", got)
	}
	daemon.Close()
	var reply problem
	if err := json.Unmarshal([]byte(get(t, nil, "/probe/"+address)), &reply); err != nil || reply.Problem == "" {
		t.Errorf("a host that does not: %+v, %v", reply, err)
	}
}
