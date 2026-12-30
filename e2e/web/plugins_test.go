package web_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestWebAStartedPluginShowsItsViewAndReportsWhatItHits(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	s, root := repoWorld(t, fmt.Sprintf("web = { default_web_ui = true, plugin_source = %q }\n", src))
	client := s.Client()
	agent, err := client.Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "developer", Dir: root, Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "developer", "ok: hello")
	made, err := client.NewPlugin(t.Context(), api.PluginNewParams{ID: "acme.deploys", Title: "Deploys"})
	if err != nil || made.Dir != filepath.Join(src, "acme.deploys") {
		t.Fatalf("plugin_new: %+v %v", made, err)
	}
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+agent.Agent)
	page.Click(playwright.AriaRoleButton, "More")
	page.Click(playwright.AriaRoleLink, "Deploys")
	page.Expect("developer has 1 agent.")
	if err := os.WriteFile(filepath.Join(made.Dir, "View.tsx"), []byte(`export function View(): never { throw new Error("deploys broke") }`), 0o600); err != nil {
		t.Fatal(err)
	}
	page.Expect("View unavailable.")
	s.Eventually(10*time.Second, func() (bool, string) {
		status, err := client.Plugins(t.Context())
		if err != nil {
			return false, err.Error()
		}
		for _, hit := range status.Errors["acme.deploys"] {
			if strings.Contains(hit, "deploys broke") {
				return true, ""
			}
		}
		return false, fmt.Sprintf("the build's errors: %+v", status)
	})
}

// everywhere is a plugin with one contribution at each place in the page.
const everywhere = `
import type { AnswerProps, CardProps, ComposerProps, PageProps, Plugin, RowProps } from "@muxsy/sdk";

import {usePluginBackend} from "@muxsy/sdk";
import {Effect,Schema} from "effect";
import {useState} from "react";
function Tile() {
  const {call,signal,settings}=usePluginBackend("acme.everywhere");
  const [answer,setAnswer]=useState("");
  return <div><button onClick={()=>Effect.runFork(call("hello",{name:settings.team},Schema.String).pipe(Effect.tap(result=>Effect.sync(()=>setAnswer(result)))))}>Ask backend</button>
  <span>{answer} {signal?.name}</span></div>
}
const Card = ({ input, text }: CardProps) => <span>card for {text}, given {JSON.stringify(input)}</span>;
const Answer = ({ turn }: AnswerProps) => <p>answered in {turn.step_count} step</p>;
const Row = ({ session, agent }: RowProps) => <em>{agent ? "agent mark" : "session mark"} {session?.name}</em>;
const Page = ({ back }: PageProps) => <p>All deploys <a href={back}>Back</a></p>;
const Control = ({ insert }: ComposerProps) => <button type="button" onClick={() => insert(" and deploy")}>Add deploy</button>;

export default {
  id: "acme.everywhere",
  sdk: 1,
  preview: { hello: "Simulated hello" },
  replace: { "muxsy.home/header": ({Original,...props})=><><Original {...props}/><p>Release desk</p></> },
  complete: ({query})=> query==="sta"?[{name:"Staging",insert:"staging"}]:[],
  cards: { Bash: Card },
  answer: Answer,
  row: Row,
  page: { title: "Deploys", render: Page, nav:true },
  rowAction: ({session})=><button type="button">Inspect {session?.name}</button>,
  tile:Tile,
  suggestions: ({text})=>text==="Ship it" ? <span>Try staging</span>:null,
  composerMenu: ({replaceSelection,selection,attach})=><>
   <button type="button" onClick={()=>replaceSelection(selection.text.toUpperCase())}>Capitalize</button>
   <button type="button" onClick={()=>attach("Build","42")}>Attach build</button></>,
  composer: Control,
  commands: [{ id: "acme.everywhere.mark", title: "Mark the page", key: "mod+shift+y", run: () => { document.title = "marked"; } }],
} satisfies Plugin;
`

func TestWebAPluginAddsToEachPlaceInThePage(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	dir := filepath.Join(src, "acme.everywhere")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"plugin.json": `{"id":"acme.everywhere","entry":"index.ts","sdk":1,"backend":"backend.lua"}`,
		"backend.lua": `local p = ...; p.configure({type="object",description="Deployment team",properties={team={type="string",default="east"}}}); p.operation("hello",{},function(input,caller) p.publish("refreshed"); return "Hello "..input.name.." from "..caller.kind end)`,
		"index.ts":    `export { default } from "./everywhere.tsx";`, "everywhere.tsx": everywhere,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := world(t, fmt.Sprintf("web = { default_web_ui = true, plugin_source = %q }\nplugins = { [\"acme.everywhere\"] = { settings = { team = \"ops\" } } }\n", src))
	id := spawn(t, s, "author", "[shell echo looked] is it fixed?")
	lastReply(t, s, "author", "ok: is it fixed? (shell: looked)")

	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+id)
	page.Expect("agent mark author")
	messages := page.Role(playwright.AriaRoleRegion, "Messages")
	page.ExpectIn(messages, "answered in 1 step", "what the plugin draws under an answer")
	if err := messages.Locator("summary").Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(messages.Locator("details"), `card for echo looked, given {"command":"echo looked"}`, "the plugin's card for a call")

	page.Fill("Message claude", "Ship it")
	page.Expect("Try staging")
	page.Click(playwright.AriaRoleButton, "Add deploy")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(page.Role(playwright.AriaRoleTextbox, "Message claude")).ToHaveValue("Ship it and deploy"); err != nil {
		t.Fatal(err)
	}

	page.Fill("Message claude", "Use @sta")
	page.Expect("Staging")
	page.Press("Tab")
	field := page.Role(playwright.AriaRoleTextbox, "Message claude")
	expectText := func(want string) {
		t.Helper()
		if err := playwright.NewPlaywrightAssertions(5000).Locator(field).ToHaveValue(want); err != nil {
			t.Fatal(err)
		}
	}
	expectText("Use staging ")
	page.Press("Control+a")
	if err := page.Text("Insert").Click(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Capitalize")
	expectText("USE STAGING ")
	page.Click(playwright.AriaRoleButton, "Attach build")
	expectText("USE STAGING \n\nBuild:\n42")
	page.Goto("#/sessions")
	page.Expect("session mark author")
	page.Expect("Inspect author")
	page.Click(playwright.AriaRoleLink, "Deploys")
	page.Expect("All deploys")
	page.Goto("#/home")
	page.Click(playwright.AriaRoleButton, "Ask backend")
	page.Expect("Hello ops from browser refreshed")
	page.Expect("Release desk")
	client := s.Client()
	expectLayout := func(preview bool, width int) {
		t.Helper()
		s.Eventually(10*time.Second, func() (bool, string) {
			status, err := client.Plugins(t.Context())
			if err != nil {
				return false, err.Error()
			}
			for _, layout := range status.Layouts["acme.everywhere"] {
				if layout.Preview != preview || layout.Width != width {
					continue
				}
				for _, m := range layout.Mounts {
					if m.Surface == "tile" && m.Visible && m.Width > 0 && m.Buttons == 1 && !m.Overflow {
						return true, ""
					}
				}
			}
			return false, fmt.Sprintf("layouts: %+v", status.Layouts)
		})
	}
	expectLayout(false, browser.Desktop.Width)
	if err := page.Role(playwright.AriaRoleNavigation, "Plugin pages").GetByRole(*playwright.AriaRoleLink).Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectRoute("#/page/acme.everywhere")
	page.Expect("All deploys")
	page.Click(playwright.AriaRoleLink, "Back")
	page.ExpectRoute("#/home")

	// A command runs by its own key, or is found by typing part of its name.
	page.Press("Control+Shift+Y")
	s.Eventually(5*time.Second, func() (bool, string) {
		title := page.Eval(`() => document.title`, nil)
		return title == "marked", fmt.Sprintf("the command's own key: title %v", title)
	})
	page.Press("Control+K")
	page.Fill("Find a command", "deploys")
	page.Press("Enter")
	page.ExpectRoute("#/page/acme.everywhere")

	phone := browser.Open(t, s, browser.Phone, "#/settings")
	phone.Expect("Configure acme.everywhere")
	if err := phone.Text("Configure acme.everywhere").Click(); err != nil {
		t.Fatal(err)
	}
	phone.Expect("Deployment team")
	phone.Expect(`["team"] = "ops"`)
	phone.Expect(`Default: "east"`)
	phone.Expect("The backend accepted these settings.")
	link, err := phone.Link("Preview with sample data").GetAttribute("href")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := phone.Playwright().Goto(strings.Split(phone.Playwright().URL(), "#")[0] + strings.TrimPrefix(link, "/")); err != nil {
		t.Fatal(err)
	}
	phone.Expect("Sample data only")
	phone.Click(playwright.AriaRoleButton, "Ask backend")
	phone.Expect("Simulated hello")
	expectLayout(true, browser.Phone.Width)
}
