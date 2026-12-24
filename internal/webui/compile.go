package webui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

const (
	pluginEntry = "index.ts"
	sdkModule   = "@muxsy/sdk"
)

// pageModules are what a plugin shares with the page, which
// web/extensions/runtime.ts puts on globalThis.muxsySDK.
var pageModules = map[string]string{
	sdkModule:           "sdk",
	"react":             "react",
	"react/jsx-runtime": "jsx",
	"effect":            "effect",
}

// esbuild's names for where a module comes from.
const (
	fromPlugin = "plugin"
	fromPage   = "page"
	fromSDK    = "sdk"
)

// sdkExports reads the names the embedded page's SDK exports, which its build
// lists. A binary built without the page has none.
func sdkExports() ([]string, error) {
	body, err := fs.ReadFile(embedded, buildRoot+"/sdk-exports.json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	return names, json.Unmarshal(body, &names)
}

// compiler turns a plugin's source into one module for the page.
type compiler struct {
	// sdk is every name a plugin can import from the SDK; empty leaves them unchecked.
	sdk []string
}

// compile returns a module whose exports are the plugin and its stylesheet.
// Files import only each other and pageModules; nothing is read from disk.
func (c compiler) compile(id string, files map[string]string) ([]byte, error) {
	// Plugins share a page, so a class name must be unique beyond its own build.
	// esbuild names a class after its file.
	scope := "p" + digest([]byte(id))[:8] + "_"
	result := api.Build(api.BuildOptions{
		Stdin:            &api.StdinOptions{Contents: `export { default } from "./` + pluginEntry + `"`, Loader: api.LoaderJS},
		Bundle:           true,
		Outdir:           "/",
		AbsWorkingDir:    "/",
		Format:           api.FormatIIFE,
		GlobalName:       "plugin",
		Platform:         api.PlatformBrowser,
		Target:           api.ES2022,
		JSX:              api.JSXAutomatic,
		TsconfigRaw:      "{}",
		MinifySyntax:     true,
		MinifyWhitespace: true,
		LogLevel:         api.LogLevelSilent,
		Plugins:          []api.Plugin{{Name: "muxsy", Setup: c.modules(files, scope)}},
	})
	if problems := append(result.Errors, result.Warnings...); len(problems) > 0 {
		return nil, newBuildError(problems, scope)
	}
	var js, css []byte
	for _, output := range result.OutputFiles {
		if path.Ext(output.Path) == ".css" {
			css = output.Contents
		} else {
			js = output.Contents
		}
	}
	styles, err := json.Marshal(string(css))
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "%sexport default plugin.default;\nexport const css = %s;\n", js, styles), nil
}

// modules answers every import from files or the page.
func (c compiler) modules(files map[string]string, scope string) func(api.PluginBuild) {
	return func(build api.PluginBuild) {
		build.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			if args.Path == sdkModule && args.Namespace != fromSDK && len(c.sdk) > 0 {
				return api.OnResolveResult{Path: args.Path, Namespace: fromSDK}, nil
			}
			if _, ok := pageModules[args.Path]; ok {
				return api.OnResolveResult{Path: args.Path, Namespace: fromPage}, nil
			}
			name, local := strings.CutPrefix(args.Path, "./")
			if _, ok := files[name]; !local || !ok {
				return api.OnResolveResult{}, fmt.Errorf("%q is neither a file of this plugin nor a module the page shares", args.Path)
			}
			return api.OnResolveResult{Path: scope + name, Namespace: fromPlugin}, nil
		})
		load := func(namespace string, contents func(name string) (string, api.Loader)) {
			build.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: namespace}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
				body, loader := contents(args.Path)
				return api.OnLoadResult{Contents: &body, Loader: loader}, nil
			})
		}
		load(fromPage, func(name string) (string, api.Loader) {
			return "module.exports = globalThis.muxsySDK." + pageModules[name], api.LoaderJS
		})
		// Exporting by name makes esbuild refuse a name this muxsy lacks.
		load(fromSDK, func(name string) (string, api.Loader) {
			return "export { " + strings.Join(c.sdk, ", ") + ` } from "` + name + `"`, api.LoaderJS
		})
		load(fromPlugin, func(name string) (string, api.Loader) {
			name = strings.TrimPrefix(name, scope)
			switch path.Ext(name) {
			case ".css":
				return files[name], api.LoaderLocalCSS
			case ".tsx":
				return files[name], api.LoaderTSX
			default:
				return files[name], api.LoaderTS
			}
		})
	}
}

// buildError is the first problem esbuild found in a plugin.
type buildError struct {
	// file is empty when the problem is not in one place.
	file         string
	line, column int
	text         string
	// more counts the problems after this one.
	more int
}

func newBuildError(problems []api.Message, scope string) *buildError {
	first := problems[0]
	// The author knows files by their own names, not by esbuild's.
	names := strings.NewReplacer(fromSDK+":"+sdkModule, sdkModule, fromPlugin+":"+scope, "")
	problem := &buildError{text: names.Replace(first.Text), more: len(problems) - 1}
	if at := first.Location; at != nil && strings.HasPrefix(at.File, fromPlugin) {
		problem.file, problem.line, problem.column = names.Replace(at.File), at.Line, at.Column+1
	}
	return problem
}

func (e *buildError) Error() string {
	text := e.text
	if e.file != "" {
		text = fmt.Sprintf("%s:%d:%d: %s", e.file, e.line, e.column, text)
	}
	if e.more > 0 {
		text += fmt.Sprintf(" (and %d more)", e.more)
	}
	return text
}
