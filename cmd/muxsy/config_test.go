package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/muxsy-types.lua")

// types is what `muxsy config types` prints.
func types(t *testing.T) string {
	t.Helper()
	env, stderr := testEnv(&fakeTmux{})
	var stdout bytes.Buffer
	env.stdout = &stdout
	if code := runWith([]string{"config", "types"}, env); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, stderr)
	}
	return stdout.String()
}

func TestTheTypeFileMatchesItsGoldenCopy(t *testing.T) {
	got := types(t)
	golden := filepath.Join("testdata", "muxsy-types.lua")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("the type file changed; review it and run go test ./cmd/muxsy -run Golden -update\n%s", got)
	}
}

func TestTheTypeFileDeclaresEveryEventAndSetting(t *testing.T) {
	out := types(t)
	for _, event := range configEvents() {
		if !strings.Contains(out, fmt.Sprintf("---@overload fun(event: %q,", event.Name)) {
			t.Errorf("no on() overload for %s", event.Name)
		}
	}
	for _, setting := range configSettings() {
		if !strings.Contains(out, "\n"+setting.SettingName()+" = nil\n") {
			t.Errorf("no global for %s", setting.SettingName())
		}
	}
}

// TestLuaLanguageServerChecksInitLuaAgainstTheTypeFile runs the real
// lua-language-server, when it is installed, over the configuration examples.
func TestLuaLanguageServerChecksInitLuaAgainstTheTypeFile(t *testing.T) {
	server, err := exec.LookPath("lua-language-server")
	if err != nil {
		t.Skip("lua-language-server is not installed")
	}
	check := func(t *testing.T, config []byte) string {
		t.Helper()
		dir := t.TempDir()
		files := map[string][]byte{
			"muxsy-types.lua": []byte(types(t)),
			".luarc.json":     []byte(`{"runtime.version": "Lua 5.1"}`),
			"init.lua":        config,
		}
		for name, data := range files {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		output, _ := exec.Command(server, "--check="+dir, "--checklevel=Warning", "--logpath="+t.TempDir()).CombinedOutput()
		return string(output)
	}
	docs, err := os.ReadFile("../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	examples := regexp.MustCompile("(?s)```lua\n(.*?)```").FindAllSubmatch(docs, -1)
	if len(examples) < 2 {
		t.Fatalf("configuration reference has %d Lua examples", len(examples))
	}
	for index, example := range examples {
		if out := check(t, example[1]); !strings.Contains(out, "no problems found") {
			t.Errorf("Configuration Lua example %d:\n%s\n%s", index+1, example[1], out)
		}
	}
	misspelled := []byte("on(\"session.remove\", function(ev) end)\non(\"session.removing\", function(ev) return ev.session.nme ~= \"\" end)\n")
	out := check(t, misspelled)
	if !strings.Contains(out, "init.lua:1:4") || !strings.Contains(out, "Undefined field `nme`") {
		t.Errorf("a misspelled event and ev field were not reported:\n%s", out)
	}
}
