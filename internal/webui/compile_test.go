package webui

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompileKeepsPluginsApartAndSharesThePagesModules(t *testing.T) {
	files := map[string]string{
		"index.ts": `import { View } from "./View.tsx"; export default { id: "a.b", render: View };`,
		"View.tsx": `
			import { useState } from "react";
			import { Row } from "@muxsy/sdk";
			import { Effect } from "effect";
			import styles from "./view.module.css";
			export const View = () => <Row className={styles.row}>{useState(Effect.succeed(1))[0]}</Row>;
		`,
		"view.module.css": `.row { color: red; }`,
	}
	c := compiler{sdk: []string{"Row"}}
	class := func(id string) string {
		t.Helper()
		module, err := c.compile(id, files)
		if err != nil {
			t.Fatal(err)
		}
		body := string(module)
		for _, binding := range []string{"sdk", "react", "jsx", "effect"} {
			if !strings.Contains(body, "globalThis.muxsySDK."+binding) {
				t.Fatalf("does not use the page's %s binding:\n%s", binding, body)
			}
		}
		_, rule, _ := strings.Cut(body, `export const css = ".`)
		name, _, found := strings.Cut(rule, "{")
		if !found || !strings.Contains(body, `"`+name+`"`) {
			t.Fatalf("the stylesheet and the component disagree on %q:\n%s", name, body)
		}
		return name
	}
	if first := class("a.b"); first != class("a.b") || first == class("a.c") {
		t.Fatal("a class name must be stable for a plugin and differ between plugins")
	}
}

func TestCompileSubstitutesProductionFlags(t *testing.T) {
	t.Setenv("NODE_ENV", "development")
	for _, fixture := range []struct {
		name, expression, want string
	}{
		{
			name:       "node-env",
			expression: "process.env.NODE_ENV",
			want:       `"production"`,
		},
		{
			name:       "dev",
			expression: "import.meta.env.DEV",
			want:       "!1",
		},
		{
			name:       "prod",
			expression: "import.meta.env.PROD",
			want:       "!0",
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			module, err := (compiler{}).compile("a.b", map[string]string{
				"index.ts": `export default { flagValue: ` + fixture.expression + ` };`,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(module), "{flagValue:"+fixture.want+"}") {
				t.Fatalf("%s should compile to %s:\n%s", fixture.expression, fixture.want, module)
			}
		})
	}
}

func TestCompileRejectsUnrelatedImportMetaInIIFE(t *testing.T) {
	for _, expression := range []string{"import.meta.url", "import.meta.env.MODE"} {
		t.Run(expression, func(t *testing.T) {
			problem := buildProblem(t, `export default `+expression+`;`, nil)
			if problem.file != "index.ts" || problem.line != 1 || problem.column != 16 ||
				!strings.Contains(problem.text, `"import.meta" is not available with the "iife" output format`) || problem.more != 0 {
				t.Fatalf("wrong import.meta diagnostic: %+v", problem)
			}
		})
	}
}

func TestCompileInlinesLocalDynamicImports(t *testing.T) {
	module, err := (compiler{}).compile("a.b", map[string]string{
		"index.ts":  `export default () => import("./helper.ts");`,
		"helper.ts": `export default "local-only";`,
	})
	if err != nil {
		t.Fatal(err)
	}
	body := string(module)
	if strings.Contains(body, "import(") || !strings.Contains(body, `"local-only"`) {
		t.Fatalf("local import was not bundled:\n%s", body)
	}
	if !strings.Contains(body, "export default plugin.default;") {
		t.Fatalf("the bundled module has no default export:\n%s", body)
	}
}

func TestCompileRejectsImportsLeftForTheBrowser(t *testing.T) {
	for _, fixture := range []struct {
		name, source string
	}{
		{name: "computed", source: `export default (name: string) => import(name);`},
		{name: "in-local-module", source: `export { default } from "./helper.ts";`},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			problem := buildProblem(t, fixture.source, map[string]string{
				"helper.ts": `export default async (name: string) => await import(name);`,
			})
			if !strings.Contains(problem.text, "browser to resolve") {
				t.Fatalf("missing self-contained import diagnostic: %+v", problem)
			}
		})
	}
}

func TestCompileAllowsImportTextAndDiscardedImports(t *testing.T) {
	module, err := (compiler{}).compile("a.b", map[string]string{
		"index.ts": `
			if (false) void import(String(42));
			export default { text: "import(name)", import(name: string) { return name; } };
		`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(module), `"import(name)"`) {
		t.Fatal("the import text was not preserved")
	}
}

func TestCompileRejectsAuthoredRequireCalls(t *testing.T) {
	for _, fixture := range []struct {
		name, file, source string
		line, column       int
	}{
		{
			name:   "page-binding",
			file:   "index.ts",
			source: `export default require("react");`,
			line:   1,
			column: 16,
		},
		{
			name:   "local-file",
			file:   "index.ts",
			source: `export default require("./value.ts");`,
			line:   1,
			column: 16,
		},
		{
			name:   "helper",
			file:   "helper.tsx",
			source: "\nexport default <div>{require(\"react\")}</div>;",
			line:   2,
			column: 22,
		},
		{
			name:   "typescript-import",
			file:   "index.ts",
			source: `import React = require("react"); export default React;`,
			line:   1,
			column: 16,
		},
		{
			name:   "dead-branch",
			file:   "index.ts",
			source: `if (false) require("react"); export default 1;`,
			line:   1,
			column: 12,
		},
		{
			name:   "caught",
			file:   "index.ts",
			source: `try { require("react"); } catch {} export default 1;`,
			line:   1,
			column: 7,
		},
		{
			name:   "computed",
			file:   "index.ts",
			source: `export default (name: string) => require(name);`,
			line:   1,
			column: 34,
		},
		{
			name:   "escaped",
			file:   "index.ts",
			source: `export default (r\u0065quire)("react");`,
			line:   1,
			column: 17,
		},
		{
			name:   "optional",
			file:   "index.ts",
			source: `export default () => (require)?.("react");`,
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			others := map[string]string{"value.ts": `export default 42;`}
			index := fixture.source
			if fixture.file != "index.ts" {
				index = `export { default } from "./` + fixture.file + `";`
				others[fixture.file] = fixture.source
			}
			problem := buildProblem(t, index, others)
			if problem.file != fixture.file || problem.line != fixture.line || problem.column != fixture.column {
				t.Fatalf("wrong source location: %+v", problem)
			}
			if !strings.Contains(problem.text, "CommonJS require()") || problem.more != 0 {
				t.Fatalf("wrong require diagnostic: %+v", problem)
			}
		})
	}
}

func TestCompileAllowsLocalIdentifiersNamedRequire(t *testing.T) {
	module, err := (compiler{}).compile("a.b", map[string]string{
		"index.ts": `
			import { require } from "./helper.ts";
			const obj = { require(name: string) { return name; } };
			const local = (require: (x: string) => string) => require("parameter");
			export default [require?.("local"), obj.require?.("method"), local(require), "eval?.(", "require('react')"];
		`,
		"helper.ts": `export const require = (name: string) => name;`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(module), `"require('react')"`) {
		t.Fatal("require text was not preserved")
	}
}

func TestRequireCheckDoesNotDiagnoseExistingOptionalEval(t *testing.T) {
	_, err := (compiler{}).compile("a.b", map[string]string{"index.ts": `export default () => eval?.("42");`})
	if err != nil {
		t.Fatal(err)
	}
}

// buildProblem compiles index.ts beside other files and returns what esbuild refused.
func buildProblem(t *testing.T, index string, others map[string]string) *buildError {
	t.Helper()
	files := map[string]string{"index.ts": index}
	maps.Copy(files, others)
	_, err := compiler{sdk: []string{"useDaemon"}}.compile("a.b", files)
	var problem *buildError
	if !errors.As(err, &problem) {
		t.Fatalf("%s: got %v, want a build error", index, err)
	}
	return problem
}

func TestCompileRejectsAmbiguousStarReexports(t *testing.T) {
	const stars = `export * from "./a.ts"; export * from "./b.ts";`
	for _, fixture := range []struct {
		name, index, diagnostic string
		file                    string
	}{
		{
			name:       "unused-entry-export",
			index:      stars + `export default 1;`,
			diagnostic: `Re-export of "duplicate" in "index.ts" is ambiguous`,
		},
		{
			name:       "unused-nested-export",
			index:      `import "./barrel.ts"; export default 1;`,
			diagnostic: `Re-export of "duplicate" in "barrel.ts" is ambiguous`,
		},
		{
			name:       "consumed-export",
			index:      `import { duplicate } from "./barrel.ts"; export default [duplicate];`,
			diagnostic: `Ambiguous import "duplicate"`,
			file:       "index.ts",
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			problem := buildProblem(t, fixture.index, map[string]string{
				"barrel.ts": stars,
				"a.ts":      `export const duplicate = 1;`,
				"b.ts":      `export const duplicate = 2;`,
			})
			if !strings.Contains(problem.text, fixture.diagnostic) {
				t.Fatalf("wrong ambiguity diagnostic: %v", problem)
			}
			if fixture.file != "" && (problem.file != fixture.file || problem.line != 1 || problem.column != 10) {
				t.Fatalf("wrong source location: %v", problem)
			}
		})
	}
}

func TestCompileAllowsUnambiguousStarReexports(t *testing.T) {
	const stars = `export * from "./a.ts"; export * from "./b.ts";`
	for _, fixture := range []struct {
		name, a, b, explicit, used string
	}{
		{
			name: "distinct-names",
			a:    `export const left = 1;`,
			b:    `export const right = 2;`,
			used: `left, right`,
		},
		{
			name:     "explicit-wins",
			a:        `export const value = 1;`,
			b:        `export const value = 2;`,
			explicit: `export { value } from "./a.ts";`,
			used:     "value",
		},
		{
			name: "same-binding-through-two-paths",
			a:    `export { value } from "./value.ts";`,
			b:    `export * from "./value.ts";`,
			used: "value",
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			_, err := (compiler{}).compile("a.b", map[string]string{
				"index.ts":  `import { ` + fixture.used + ` } from "./barrel.ts"; export default [` + fixture.used + `];`,
				"barrel.ts": stars + fixture.explicit,
				"a.ts":      fixture.a,
				"b.ts":      fixture.b,
				"value.ts":  `export const value = 1;`,
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCompileNamesTheFileAndLineOfAProblem(t *testing.T) {
	problem := buildProblem(t, "const a = 1;\nexport default )", nil)
	if problem.file != "index.ts" || problem.line != 2 || problem.column != 16 || problem.more != 0 {
		t.Fatalf("%+v", problem)
	}
	if two := buildProblem(t, `import a from "a"; import b from "b"; export default [a, b]`, nil); two.more != 1 {
		t.Fatalf("does not count the second problem: %+v", two)
	}
}

func TestCompileRefusesAnSDKNameThisMuxsyLacks(t *testing.T) {
	problem := buildProblem(t, `export { x as default } from "./Other.tsx"`, map[string]string{
		"Other.tsx": `import { useDaemon, useWidgets } from "@muxsy/sdk"; export const x = [useDaemon, useWidgets];`,
	})
	if problem.file != "Other.tsx" || !strings.Contains(problem.text, `"useWidgets"`) || !strings.Contains(problem.text, `"@muxsy/sdk"`) {
		t.Fatalf("%+v", problem)
	}
}

func TestCompileNeedsADefaultExport(t *testing.T) {
	if problem := buildProblem(t, "export const x = 1", nil); !strings.Contains(problem.text, `"default"`) {
		t.Fatalf("%+v", problem)
	}
}

func TestCompileRejectsDirectEval(t *testing.T) {
	const diagnostic = "Using direct eval with a bundler is not recommended and may cause problems"
	for _, fixture := range []struct {
		name, source string
		column       int
	}{
		{
			name:   "live",
			source: `export default e\u0076al("42");`,
			column: 16,
		},
		{
			name:   "conditional",
			source: `export default (enabled: boolean) => { if (enabled) eval("42"); };`,
			column: 53,
		},
		{
			name:   "constant-false-branch",
			source: `if (false) eval("42"); export default 42;`,
			column: 12,
		},
		{
			name:   "after-return",
			source: `export default () => { return 42; eval("42"); };`,
			column: 35,
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			problem := buildProblem(t, fixture.source, nil)
			if problem.file != "index.ts" || problem.line != 1 || problem.column != fixture.column ||
				problem.more != 0 || problem.text != diagnostic {
				t.Fatalf("wrong direct eval diagnostic: %v", problem)
			}
			t.Log(problem)
		})
	}
}

func TestCompileAllowsOrdinaryCallsInConditionalAndUnreachableCode(t *testing.T) {
	_, err := (compiler{}).compile("a.b", map[string]string{
		"index.ts": `
			export default (enabled: boolean) => {
				if (enabled) return Number("42");
				if (false) Number("42");
				return 42;
				Number("42");
			};
		`,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCompileRejectsWarnings(t *testing.T) {
	problem := buildProblem(t, `import "./a.module.css"; export default 1;`, map[string]string{
		"a.module.css": `.a { color red; }`,
	})
	if problem.file != "a.module.css" || !strings.Contains(problem.text, `Expected ":"`) {
		t.Fatalf("missing CSS syntax diagnostic: %+v", problem)
	}
}

func TestCompileRejectsUnsupportedCSSModuleRules(t *testing.T) {
	for _, fixture := range []struct {
		name, source, diagnostic string
		line, column             int
	}{
		{
			name:       "icss-import",
			source:     "/* heading */\n  :import(\"./other.module.css\") { x: y; }",
			diagnostic: ":import()",
			line:       2,
			column:     3,
		},
		{
			name:       "value",
			source:     "\n@value x: red;",
			diagnostic: "@value",
			line:       2,
			column:     1,
		},
		{
			name:       "escaped-icss-import",
			source:     `:/**/\69 mport("./other.module.css") /**/ { x: y; }`,
			diagnostic: ":import()",
			line:       1,
			column:     1,
		},
		{
			name:       "nested-escaped-value",
			source:     "@media screen {\r\n  @v\\61 lue x: red;\r\n}",
			diagnostic: "@value",
			line:       2,
			column:     3,
		},
		{
			name:       "value-in-escaped-nested-selector",
			source:     ".outer { \\2d -child:hover {\n  @value x: red;\n} }",
			diagnostic: "@value",
			line:       2,
			column:     3,
		},
		{
			name:       "value-in-media-selector",
			source:     "@media screen { --child:hover {\n  @value x: red;\n} }",
			diagnostic: "@value",
			line:       2,
			column:     3,
		},
		{
			name:       "value-after-url",
			source:     "@supports (background: url(data:text/plain,/*)) {}\n@value x: red;",
			diagnostic: "@value",
			line:       2,
			column:     1,
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			problem := buildProblem(t, `import "./entry.module.css"; export default 1;`, map[string]string{
				"entry.module.css": `@import "./rules.module.css";`,
				"rules.module.css": fixture.source,
				"other.module.css": `.y { color: red; }`,
			})
			if problem.file != "rules.module.css" || problem.line != fixture.line || problem.column != fixture.column ||
				problem.more != 0 || problem.text != "unsupported CSS module rule "+fixture.diagnostic {
				t.Fatalf("wrong CSS module diagnostic: %v", problem)
			}
			t.Log(problem)
		})
	}
}

func TestCompileSeparatesUnsupportedCSSModuleRulesFromNamespaceWarnings(t *testing.T) {
	const index = `import "./rules.module.css"; export default 1;`
	problem := buildProblem(t, index, map[string]string{
		"rules.module.css": `@value x: red; :import("./other.module.css") { x: y; }`,
	})
	if problem.file != "rules.module.css" || problem.line != 1 || problem.column != 1 ||
		problem.more != 1 || problem.text != "unsupported CSS module rule @value" {
		t.Fatalf("wrong combined CSS diagnostics: %v", problem)
	}
	namespace := buildProblem(t, index, map[string]string{
		"rules.module.css": `@namespace svg "urn:svg"; @value x: red;`,
	})
	if namespace.file != "rules.module.css" || namespace.line != 1 || namespace.column != 1 ||
		namespace.more != 1 || namespace.text != `"@namespace" rules are not supported` {
		t.Fatalf("wrong original namespace diagnostic: %v", namespace)
	}
}

func TestCompileBundlesLocalCSSWithoutBanningRuleText(t *testing.T) {
	module, err := (compiler{}).compile("a.b", map[string]string{
		"index.ts": `import styles from "./view.module.css"; export default styles.class;`,
		"view.module.css": `
			@import "./colors.module.css";
			/* :import("ignored") { x: y; } @value ignored: red; */
			.c\6c ass {
				composes: base from "./base.module.css";
				content: ":import(\"ignored\") @value ignored";
				--plain: import(ignored);
				--data: { @value ignored; :import(ignored) { x: y; } };
			}
			[data-note=":import(ignored) @value"] { color: green; }
		`,
		"colors.module.css": `.color { color: purple; }`,
		"base.module.css":   `.base { display: grid; }`,
	})
	if err != nil {
		t.Fatal(err)
	}
	scope := "p" + digest([]byte("a.b"))[:8] + "_"
	for _, want := range []string{
		`"` + scope + `base_base ` + scope + `view_class"`,
		`.` + scope + `view_class{`,
		`.` + scope + `base_base{display:grid}`,
		`.` + scope + `colors_color{color:purple}`,
		`@value ignored`,
		`:import(ignored)`,
	} {
		if !strings.Contains(string(module), want) {
			t.Errorf("bundled artifact missing %q:\n%s", want, module)
		}
	}
}

func TestCompileReadsNothingOutsideThePlugin(t *testing.T) {
	for _, path := range []string{"lodash", "fs", "@muxsy/sdk/private", "../b/index.ts", "/etc/passwd", "./missing.ts"} {
		if problem := buildProblem(t, `import x from "`+path+`"; export default x`, nil); problem.file != "index.ts" {
			t.Errorf("%s: %+v", path, problem)
		}
	}
	for _, fixture := range []struct{ name, source, reference string }{
		{
			name:      "external-css-import",
			source:    `@import "https://example.test/a.css";`,
			reference: "https://example.test/a.css",
		},
		{
			name:      "external-css-url",
			source:    `.a { background: url(https://example.test/a.png); }`,
			reference: "https://example.test/a.png",
		},
		{
			name:      "missing-css-composition",
			source:    `.a { composes: base from "./missing.module.css"; }`,
			reference: "./missing.module.css",
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			problem := buildProblem(t, `import "./a.module.css"; export default 1`, map[string]string{
				"a.module.css": fixture.source,
			})
			if problem.file != "a.module.css" || !strings.Contains(problem.text, fixture.reference) ||
				!strings.Contains(problem.text, "neither a file of this plugin nor a module the page shares") {
				t.Fatalf("wrong CSS reference diagnostic: %v", problem)
			}
		})
	}
}

func TestBuiltPageSDKControlsImports(t *testing.T) {
	if !exists(embedded, buildRoot+"/index.html") {
		t.Skip("no embedded page; build it before testing its SDK")
	}
	sdk, err := sdkExports()
	if err != nil || len(sdk) == 0 {
		t.Fatalf("expected embedded SDK exports, got %d names: %v", len(sdk), err)
	}
	c := compiler{sdk: sdk}
	if _, err := c.compile("test.sdk", map[string]string{
		"index.ts": `import { useDaemon } from "@muxsy/sdk"; export default useDaemon;`,
	}); err != nil {
		t.Fatalf("rejected a real SDK name: %v", err)
	}
	_, err = c.compile("test.sdk", map[string]string{
		"index.ts": `import { noSuchMuxsySDKMember } from "@muxsy/sdk"; export default noSuchMuxsySDKMember;`,
	})
	problem, ok := errors.AsType[*buildError](err)
	if !ok || problem.file != "index.ts" || !strings.Contains(problem.text, `"noSuchMuxsySDKMember"`) {
		t.Fatalf("expected missing SDK name diagnostic, got %v", err)
	}
}

func TestSourcePackagesBuildFromTheSDKAlone(t *testing.T) {
	sdk, err := sdkExports()
	if err != nil {
		t.Fatal(err)
	}
	for id, dir := range map[string]string{"muxsy.files": "plugins/files", "muxsy.changes": "plugins/changes", "example.review-tools": "examples/review-tools"} {
		src := t.TempDir()
		if err := os.CopyFS(filepath.Join(src, id), os.DirFS(filepath.Join("../../web", dir))); err != nil {
			t.Fatal(err)
		}
		files, _, err := snapshotPlugin(src, id)
		if err != nil {
			t.Fatal(id, err)
		}
		if _, err := (compiler{sdk}).compile(id, files); err != nil {
			t.Error(id, err)
		}
	}
}
