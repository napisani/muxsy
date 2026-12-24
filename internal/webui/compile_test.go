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
		"index.ts":        `import { View } from "./View.tsx"; export default { id: "a.b", render: View };`,
		"View.tsx":        `import { useState } from "react"; import { Row } from "@muxsy/sdk"; import styles from "./view.module.css"; export const css = 1; export const View = () => <Row className={styles.row}>{useState(css)[0]}</Row>;`,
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
		if !strings.Contains(body, "globalThis.muxsySDK.react") || !strings.Contains(body, "globalThis.muxsySDK.sdk") {
			t.Fatalf("does not use the page's modules:\n%s", body)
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

func TestCompileReadsNothingOutsideThePlugin(t *testing.T) {
	for _, path := range []string{"lodash", "fs", "../b/index.ts", "/etc/passwd", "./missing.ts"} {
		if problem := buildProblem(t, `import x from "`+path+`"; export default x`, nil); problem.file != "index.ts" {
			t.Errorf("%s: %+v", path, problem)
		}
	}
	for _, css := range []string{`@import "https://example.test/a.css";`, `.a { background: url(https://example.test/a.png); }`} {
		if problem := buildProblem(t, `import "./a.module.css"; export default 1`, map[string]string{"a.module.css": css}); problem.file != "a.module.css" {
			t.Errorf("%s: %+v", css, problem)
		}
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
