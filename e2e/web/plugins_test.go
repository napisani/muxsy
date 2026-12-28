package web_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func installPlugin(t *testing.T, src, path, id string) {
	t.Helper()
	if err := os.MkdirAll(src, 0700); err != nil {
		t.Fatal(err)
	}
	temp, err := os.MkdirTemp(src, ".install-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(temp, os.DirFS(filepath.Join(sandbox.ModuleRoot(), "web", path))); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temp, filepath.Join(src, id)); err != nil {
		t.Fatal(err)
	}
}

func expectPageSDK(t *testing.T, page *browser.Page) {
	t.Helper()
	matches, err := page.Playwright().Evaluate(`async () => {
		const response = await fetch("/sdk-exports.json");
		if (!response.ok) throw new Error("Missing SDK manifest");
		const names = Object.keys(globalThis.muxsySDK.sdk).sort();
		return names.length > 0 && JSON.stringify(names) === JSON.stringify(await response.json());
	}`)
	if err != nil || matches != true {
		t.Fatalf("embedded manifest does not match the page's runtime SDK: %v (%v)", matches, err)
	}
}

func TestWebWatchesTrustedPluginsAndKeepsLastWorkingView(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	s, root := repoWorld(t, fmt.Sprintf("web = { default_web_ui = true, plugin_source = %q }\n", src))
	agent, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "developer", Dir: root, Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "developer", "ok: hello")
	route := "#/inbox/" + agent.Agent
	page := browser.Open(t, s, browser.Desktop, route)
	page.Fill("Message claude", "Unsent")
	dir := filepath.Join(src, "example.demo")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugin.json", `{"id":"example.demo","entry":"index.ts","sdk":1}`)
	write("View.tsx", `import { useState } from "react"; export function View(){const [text] = useState("Mounted");return <p>{text}</p>}`)
	version := func(title string) {
		write("index.ts", fmt.Sprintf(`import { View } from "./View.tsx"; export default {id:"example.demo",sdk:1,view:{title:%q,render:View}}`, title))
	}
	if err := page.Playwright().Route("**/_plugins/*", func(route playwright.Route) {
		if err := route.Abort(); err != nil {
			t.Errorf("interrupt first import: %v", err)
		}
	}, 1); err != nil {
		t.Fatal(err)
	}
	version("Tools one")
	page.Click(playwright.AriaRoleButton, "More")
	page.Click(playwright.AriaRoleLink, "Tools one")
	page.Expect("Mounted")
	expectPageSDK(t, page)
	version("Tools two")
	page.Expect("Tools two")
	action := func(verb string) {
		t.Helper()
		result := s.Muxsy("plugins", verb, "example.demo")
		if result.Code != 0 {
			t.Fatalf("%s: %s", verb, result.Stderr)
		}
	}
	action("rollback")
	page.Expect("Tools one")
	write("index.ts", "export default )")
	page.Goto("#/settings")
	page.Expect(`build: index.ts:1:16: Unexpected ")"`)
	page.Goto(route)
	page.Click(playwright.AriaRoleButton, "More")
	page.Expect("Tools one")
	page.Press("Escape")
	write("index.ts", `throw new Error("setup failed");export default {id:"example.demo",sdk:1}`)
	page.Goto("#/settings")
	page.Expect("Load failed.")
	page.Goto(route)
	page.Click(playwright.AriaRoleButton, "More")
	page.Expect("Tools one")
	page.Press("Escape")
	action("disable")
	page.ExpectGone("Tools one")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(page.Role(playwright.AriaRoleTextbox, "Message claude")).ToHaveValue("Unsent"); err != nil {
		t.Fatal(err)
	}
	version("Tools three")
	action("enable")
	page.Click(playwright.AriaRoleButton, "More")
	page.Expect("Tools three")
	if _, err := page.Playwright().Evaluate(`()=>{ location.search = "?safe=1"; }`); err != nil {
		t.Fatal(err)
	}
	page.Expect("hello")
	page.ExpectGone("Tools three")
}
