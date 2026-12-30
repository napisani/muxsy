package luaplugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/plugins"
	"github.com/napisani/muxsy/internal/plugins/luaplugin"
	"github.com/napisani/muxsy/internal/plugins/plugintest"
)

// memory is a Store in memory, and muxsy records the calls made of it.
type memory struct {
	mu     sync.Mutex
	values map[string]json.RawMessage
}

func (m *memory) Get(_ context.Context, session, key string) (json.RawMessage, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	value, ok := m.values[session+"/"+key]
	return value, ok, nil
}

func (m *memory) Set(_ context.Context, session, key string, value json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if value == nil {
		delete(m.values, session+"/"+key)
	} else {
		m.values[session+"/"+key] = value
	}
	return nil
}

func (m *memory) Keys(_ context.Context, session, prefix string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var keys []string
	for name := range m.values {
		if key, ok := strings.CutPrefix(name, session+"/"); ok && strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

type muxsy struct{ calls chan string }

func (m muxsy) Call(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	id, caller, _ := plugins.CallerOf(ctx)
	if method == "trust" {
		return nil, errors.New("only a person may")
	}
	m.calls <- strings.Join([]string{id, caller.Kind, method, string(params)}, " ")
	return json.RawMessage(`{"id":"m1","empty":[]}`), nil
}

func (muxsy) Sessions(context.Context, host.Name) ([]hook.Value, error) {
	return []hook.Value{hook.Table{"id": "s4", "name": "web"}}, nil
}

func (muxsy) Agents(context.Context, host.Name) ([]hook.Value, error) { return nil, nil }

func (muxsy) LastReply(context.Context, string) (string, error) { return "done", nil }

type world struct {
	*plugins.Manager
	config  map[string]plugins.Config
	calls   chan string
	signals chan string
	changes int
}

func start(t *testing.T) *world {
	t.Helper()
	w := &world{config: map[string]plugins.Config{}, calls: make(chan string, 20), signals: make(chan string, 20)}
	stores := map[string]*memory{}
	w.Manager = plugins.NewManager(t.Context(), plugins.Ports{
		Runtime: luaplugin.Runtime{}, Logger: slog.New(slog.DiscardHandler),
		Config: func() map[string]plugins.Config { return w.config },
		Host: func(id string) plugins.Host {
			if stores[id] == nil {
				stores[id] = &memory{values: map[string]json.RawMessage{}}
			}
			return plugins.Host{
				Store: stores[id], Muxsy: muxsy{w.calls}, Commands: command.Local{},
				HTTP: plugins.HTTPClient{Client: http.DefaultClient}, Publish: func(signal string) { w.signals <- signal },
			}
		},
		Changed: func() { w.changes++ },
	})
	t.Cleanup(w.Close)
	return w
}

func (w *world) run(id, generation, source string) {
	w.Select([]plugins.Selection{{ID: id, Generation: generation, Source: source}})
}

func (w *world) ask(t *testing.T, name, in string) string {
	t.Helper()
	answer, err := w.Call(t.Context(), "acme.deploys", plugins.Operation, name, json.RawMessage(in), plugins.Caller{Kind: "browser"})
	if err != nil {
		t.Fatalf("%s: %v (%+v)", name, err, w.Status()["acme.deploys"])
	}
	return string(answer)
}

func soon(t *testing.T, from chan string) string {
	t.Helper()
	select {
	case text := <-from:
		return text
	case <-time.After(5 * time.Second):
		t.Fatal("nothing came within 5s")
		return ""
	}
}

func TestRuntimeContract(t *testing.T) {
	t.Parallel()
	plugintest.Contract(t, luaplugin.Runtime{}, plugins.Host{ID: "example.echo", Settings: json.RawMessage(`{}`), Muxsy: muxsy{}}, `
		local plugin = ...
		plugin.operation("echo", {}, function(input, caller)
		  return { value = input.value, agent = caller.agent }
		end)
		plugin.dispose(function() plugin.publish("closed") end)
	`)
}

func TestABackendAnswersKeepsActsAndSignals(t *testing.T) {
	t.Setenv("DEPLOYS_TOKEN", "s3cret-token")
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer s3cret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"deploys":[{"id":7}],"none":[]}`))
	}))
	defer service.Close()
	w := start(t)
	w.config["acme.deploys"] = plugins.Config{
		Settings: hook.JSONObject(`{"url":"` + service.URL + `"}`), Secrets: map[string]string{"token": "$DEPLOYS_TOKEN"},
	}
	w.run("acme.deploys", "g1", `
		local plugin = ...
		local settings = plugin.configure({
			type = "object", required = { "url" },
			properties = { url = { type = "string" }, limit = { type = "integer", default = 5 } },
		})
		plugin.operation("fetch", { output = { type = "object", required = { "deploys", "none", "limit" } } }, function()
			local answer = assert(plugin.http.get(settings.url, { headers = { Authorization = "Bearer " .. plugin.secrets.get("token") } }))
			assert(answer.status == 200, "status " .. answer.status)
			answer.json.limit = settings.limit
			return answer.json
		end)
		plugin.operation("count", {
			input = { type = "object", required = { "by" }, properties = { by = { type = "integer" } } },
		}, function(input, caller)
			local total = (plugin.store.get("total") or 0) + input.by
			plugin.store.set("total", total)
			plugin.store.session("s4").set("mine", { total = total })
			return { total = total, asked = caller.kind, host = plugin.store.keys(), session = plugin.store.session("s4").get("mine") }
		end)
		plugin.operation("act", {}, function()
			local sent = plugin.muxsy.call("agent.send", { agent = "a1", text = "go" })
			plugin.publish("changed")
			local ran = plugin.run_command("local", { "echo", "hi" })
			return { sent = sent, ran = ran.stdout, sessions = plugin.muxsy.sessions(), reply = plugin.muxsy.last_reply("a1") }
		end)
		plugin.operation("return_secret", {}, function() return {token=plugin.secrets.get("token")} end)
		plugin.operation("leak", {}, function() error("token is " .. plugin.secrets.get("token")) end)
		plugin.operation("refused", {}, function() return plugin.muxsy.call("trust") end)
	`)
	if got := w.ask(t, "fetch", ``); got != `{"deploys":[{"id":7}],"limit":5,"none":[]}` {
		t.Fatalf("a request with a secret, a setting's default and an empty array: %s", got)
	}
	w.ask(t, "count", `{"by":2}`)
	if got := w.ask(t, "count", `{"by":3}`); got != `{"asked":"browser","host":["total"],"session":{"total":5},"total":5}` {
		t.Fatalf("stored values: %s", got)
	}
	if got := w.ask(t, "act", ``); got != `{"ran":"hi\n","reply":"done","sent":{"empty":[],"id":"m1"},"sessions":[{"id":"s4","name":"web"}]}` {
		t.Fatalf("acting: %s", got)
	}
	if call := soon(t, w.calls); call != `acme.deploys browser agent.send {"agent":"a1","text":"go"}` {
		t.Fatalf("the call muxsy saw: %s", call)
	}
	if signal := soon(t, w.signals); signal != "changed" {
		t.Fatalf("signal %q", signal)
	}
	var wrong *plugins.InputError
	if _, err := w.Call(t.Context(), "acme.deploys", plugins.Operation, "count", json.RawMessage(`{"by":"two"}`), plugins.Caller{}); !errors.As(err, &wrong) {
		t.Fatalf("input that does not match its schema: %v", err)
	}
	_, err := w.Call(t.Context(), "acme.deploys", plugins.Operation, "leak", nil, plugins.Caller{})
	if err == nil {
		t.Fatal("a failing handler returned success")
	}
	if _, err := w.Call(t.Context(), "acme.deploys", plugins.Operation, "refused", nil, plugins.Caller{}); err == nil {
		t.Fatalf("a refused call: %v", err)
	}
	log := w.Status()["acme.deploys"].Log
	if len(log) != 2 || strings.Contains(log[0].Text, "s3cret") || !strings.Contains(log[0].Text, "[secret]") {
		t.Fatalf("the plugin's log: %+v", log)
	}
	if _, err := w.Call(t.Context(), "acme.deploys", plugins.Operation, "return_secret", nil, plugins.Caller{Kind: "browser"}); err == nil {
		t.Fatal("a resolved secret reached the browser")
	}
}

func TestPluginJSONPreservesNullSlotsThroughStorage(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.run("acme.deploys", "g1", `
  local p=...
  p.operation("roundtrip",{},function(input)
    p.store.set("values",input)
    local values=p.store.get("values")
    assert(#values==4 and values[4]==p.json.null)
    return p.json.decode(p.json.encode(values))
  end)`)
	const values = `[null,{"field":null},[1,null],null]`
	if got := w.ask(t, "roundtrip", values); got != values {
		t.Fatalf("roundtrip: %s", got)
	}
}

type timedLoad struct{ attempts int }

func (r *timedLoad) Load(ctx context.Context, source string, host plugins.Host) (plugins.Backend, error) {
	r.attempts++
	if r.attempts == 1 || source == "always slow" {
		return nil, context.DeadlineExceeded
	}
	return luaplugin.Runtime{}.Load(ctx, source, host)
}

func TestLoadTimeoutGetsOneDelayedRetryPerSelection(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		runtime := &timedLoad{}
		manager := plugins.NewManager(t.Context(), plugins.Ports{
			Runtime: runtime, Logger: slog.New(slog.DiscardHandler),
			Config: func() map[string]plugins.Config { return nil },
			Host:   func(string) plugins.Host { return plugins.Host{Muxsy: muxsy{}} },
		})
		defer manager.Close()
		selectBuild := func(generation, source string) {
			manager.Select([]plugins.Selection{{ID: "acme.deploys", Generation: generation, Source: source}})
		}
		selectBuild("g1", "local p=...")
		manager.Reload()
		if runtime.attempts != 1 {
			t.Fatal("retried immediately")
		}
		time.Sleep(3 * time.Second)
		manager.Reload()
		if runtime.attempts != 2 || manager.Status()["acme.deploys"].Generation != "g1" {
			t.Fatal("did not recover")
		}
		selectBuild("g2", "always slow")
		for range 3 {
			time.Sleep(time.Minute)
			manager.Reload()
		}
		if runtime.attempts != 4 || manager.Status()["acme.deploys"].Generation != "g1" {
			t.Fatal("unbounded retries or lost previous build")
		}
	})
}

func TestFailedReplacementCannotKeepRevokedConfiguration(t *testing.T) {
	t.Parallel()
	w := start(t)
	const id = "acme.deploys"
	w.config[id] = plugins.Config{Secrets: map[string]string{"token": "$TOKEN"}}
	w.run(id, "g1", `
 local p=...
 p.tool("status",{description="Status."}, function() return true end)
 p.schedule("refresh",{every="5m"}, function() p.publish("ran") end)
 `)
	w.run(id, "g2", `local p=...;p.needs("configure team")`)
	if status := w.Status()[id]; status.Generation != "g1" || status.Needs == "" {
		t.Fatalf("expected fallback: %+v", status)
	}
	w.config[id] = plugins.Config{ToolsDisabled: true}
	w.Reload()
	if status := w.Status()[id]; status.Generation != "" || status.Needs == "" {
		t.Fatalf("revoked build still serving: %+v", status)
	}
	if tools, _ := w.Tools(); len(tools) != 0 || len(w.Schedules()) != 0 {
		t.Fatal("revoked registrations still visible")
	}
	if _, err := w.Call(t.Context(), id, plugins.Tool, "status", nil, plugins.Caller{}); err == nil {
		t.Fatal("revoked tool answered")
	}
}

func TestAGenerationThatDoesNotLoadLeavesTheLastServing(t *testing.T) {
	t.Parallel()
	w := start(t)
	const good = `
		local plugin = ...
		plugin.operation("which", {}, function() return "first" end)
		plugin.tool("status", { description = "Status." }, function(_, caller) return caller.agent end)
		plugin.instructions("Ask for a status before deploying.")
		plugin.schedule("refresh", { every = "5m" }, function(occ) plugin.publish(occ.trigger) end)
		plugin.on("agent.settled", function(ev) plugin.publish(ev.event .. " " .. ev.agent) end)
		plugin.dispose(function() plugin.publish("disposed") end)
	`
	w.run("acme.deploys", "g1", good)
	for name, bad := range map[string]string{
		"syntax":             `local plugin = ... plugin.operation(`,
		"work while loading": `local plugin = ... plugin.http.get("http://127.0.0.1:1")`,
		"unknown event":      `local plugin = ... plugin.on("session.creating", function() return false end)`,
		"undescribed tool":   `local plugin = ... plugin.tool("x", {}, function() end)`,
		"endless":            `while true do end`,
	} {
		if err := w.Check(t.Context(), "acme.deploys", bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	w.run("acme.deploys", "g2", `error("boom")`)
	status := w.Status()["acme.deploys"]
	if w.ask(t, "which", ``) != `"first"` || status.Generation != "g1" || !strings.Contains(status.Problem, "boom") {
		t.Fatalf("after a bad build: %+v", status)
	}
	tools, told := w.Tools()
	if len(tools) != 1 || plugins.ToolName(tools[0].Plugin, tools[0].Name) != "acme__deploys__status" || !strings.Contains(told, "before deploying") {
		t.Fatalf("tools %+v, instructions %q", tools, told)
	}
	if answer, err := w.Call(t.Context(), "acme.deploys", plugins.Tool, "status", nil, plugins.Caller{Kind: "agent", Agent: "a3"}); err != nil || string(answer) != `"a3"` {
		t.Fatalf("a tool told who asked: %s %v", answer, err)
	}
	if err := w.RunSchedule(t.Context(), "acme.deploys", "refresh", json.RawMessage(`{"trigger":"schedule"}`)); err != nil || soon(t, w.signals) != "schedule" {
		t.Fatalf("a schedule: %v", err)
	}
	// A turn its own message started is not told to it.
	w.Fire("agent.settled", json.RawMessage(`{"event":"agent.settled","agent":"a1"}`), "acme.deploys")
	w.Fire("agent.settled", json.RawMessage(`{"event":"agent.settled","agent":"a2"}`), "")
	if signal := soon(t, w.signals); signal != "agent.settled a2" {
		t.Fatalf("event %q", signal)
	}
	w.config["acme.deploys"] = plugins.Config{ToolsDisabled: true}
	w.run("acme.deploys", "g1", good)
	if soon(t, w.signals) != "disposed" {
		t.Fatal("the generation that was replaced did not dispose")
	}
	if tools, told := w.Tools(); len(tools) != 0 || told != "" {
		t.Fatalf("init.lua turned its tools off: %+v %q", tools, told)
	}
	w.Select(nil)
	if soon(t, w.signals) != "disposed" {
		t.Fatal("a plugin that was removed did not dispose")
	}
	if _, err := w.Call(t.Context(), "acme.deploys", plugins.Operation, "which", nil, plugins.Caller{}); !errors.Is(err, plugins.ErrNoPlugin) {
		t.Fatalf("a removed plugin answered: %v", err)
	}
}

func TestABackendSaysWhatAPersonHasToSetAndStartsOnceTheyDo(t *testing.T) {
	t.Parallel()
	w := start(t)
	const source = `
		local plugin = ...
		local settings = plugin.configure({ type = "object", required = { "team" }, properties = { team = { type = "string" } } })
		plugin.operation("team", {}, function() return settings.team end)
	`
	if err := w.Check(t.Context(), "acme.deploys", source); err != nil {
		t.Fatalf("a build that only needs configuration is a good build: %v", err)
	}
	w.run("acme.deploys", "g1", source)
	if status := w.Status()["acme.deploys"]; status.Generation != "" || !strings.Contains(status.Needs, "team") || status.Problem != "" || !strings.Contains(string(status.SettingsSchema), `"team"`) {
		t.Fatalf("before it is configured: %+v", status)
	}
	w.config["acme.deploys"] = plugins.Config{Settings: hook.JSONObject(`{"team":"infra"}`)}
	w.Reload()
	if got := w.ask(t, "team", ``); got != `"infra"` || w.Status()["acme.deploys"].Needs != "" {
		t.Fatalf("after: %s %+v", got, w.Status()["acme.deploys"])
	}
}

func TestCallsOfOnePluginRunTogetherAndASlowOneIsCutOff(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.run("acme.deploys", "g1", `
		local plugin = ...
		plugin.operation("wait", {}, function() return plugin.run_command("local", { "sleep", "0.5" }).code end)
		plugin.operation("spin", { timeout = 0.2 }, function() while true do end end)
		plugin.operation("fine", {}, function() return true end)
	`)
	began := time.Now()
	var calls sync.WaitGroup
	for range 4 {
		calls.Go(func() {
			if _, err := w.Call(t.Context(), "acme.deploys", plugins.Operation, "wait", nil, plugins.Caller{}); err != nil {
				t.Error(err)
			}
		})
	}
	calls.Wait()
	if took := time.Since(began); took > 1800*time.Millisecond {
		t.Errorf("four calls of 0.5s took %s", took)
	}
	if _, err := w.Call(t.Context(), "acme.deploys", plugins.Operation, "spin", nil, plugins.Caller{}); err == nil {
		t.Fatal("a call that never ends answered")
	}
	if got := w.ask(t, "fine", ``); got != "true" {
		t.Fatalf("after a call was cut off: %s", got)
	}
}
