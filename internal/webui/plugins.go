package webui

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/plugins"
	"github.com/napisani/muxsy/internal/private"
	"github.com/napisani/muxsy/internal/store"
)

const (
	maxPluginFiles = 128
	maxPluginBytes = 2 << 20
)

var pluginName = plugins.ID
var pluginFile = regexp.MustCompile(`^[A-Za-z0-9_-][\w.-]*\.(tsx?|module\.css)$`)
var assetName = regexp.MustCompile(`^[a-f0-9]{64}$`)

type manifest struct {
	ID    string `json:"id"`
	SDK   int    `json:"sdk"`
	Entry string `json:"entry,omitempty"`
	// Backend is the half the daemon runs, always backend.lua.
	Backend string `json:"backend,omitempty"`
}

const pluginBackend = "backend.lua"

// backendOnly is the web half of a plugin that has only a backend.
const backendOnly = "export default { id: %q, sdk: 1 };"

func digest(body []byte) string { return fmt.Sprintf("%x", sha256.Sum256(body)) }

// snapshotPlugin reads a plugin's source files, without its manifest, and a
// digest that changes with them.
func snapshotPlugin(src, id string) (map[string]string, string, error) {
	root, err := os.OpenRoot(src)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	info, err := root.Lstat(id)
	if err != nil || !info.IsDir() || !pluginName.MatchString(id) {
		return nil, "", errors.New("invalid plugin directory")
	}
	dir, err := root.OpenRoot(id)
	if err != nil {
		return nil, "", err
	}
	defer dir.Close()
	entries, err := os.ReadDir(filepath.Join(src, id))
	if err != nil {
		return nil, "", err
	}
	files := make(map[string]string)
	remaining := maxPluginBytes
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.Contains(name, ".test.") || name == "README.md" || name == "docs" && entry.IsDir() {
			continue
		}
		if !entry.Type().IsRegular() || name != "plugin.json" && name != pluginBackend && !pluginFile.MatchString(name) {
			return nil, "", fmt.Errorf("%s: only .ts, .tsx, .module.css and %s files are allowed", name, pluginBackend)
		}
		if len(files) >= maxPluginFiles {
			return nil, "", fmt.Errorf("more than %d files", maxPluginFiles)
		}
		file, err := dir.Open(name)
		if err != nil {
			return nil, "", err
		}
		body, err := io.ReadAll(io.LimitReader(file, int64(remaining)+1))
		file.Close()
		remaining -= len(body)
		if err != nil || !utf8.Valid(body) {
			return nil, "", fmt.Errorf("%s: not readable as UTF-8 text", name)
		}
		if remaining < 0 {
			return nil, "", fmt.Errorf("more than %d MiB of source", maxPluginBytes>>20)
		}
		files[name] = string(body)
	}
	headers := json.NewDecoder(strings.NewReader(files["plugin.json"]))
	headers.DisallowUnknownFields()
	var m manifest
	if !json.Valid([]byte(files["plugin.json"])) || headers.Decode(&m) != nil || m.ID != id || m.SDK != 1 ||
		m.Entry == "" && m.Backend == "" || m.Entry != "" && (m.Entry != pluginEntry || files[m.Entry] == "") {
		return nil, "", errors.New("expected plugin.json with matching id, SDK 1 and index.ts")
	}
	if (m.Backend != "" || files[pluginBackend] != "") && (m.Backend != pluginBackend || files[pluginBackend] == "") {
		return nil, "", errors.New(`a backend is "backend": "backend.lua" in plugin.json and that file`)
	}
	if m.Entry == "" {
		files[pluginEntry] = fmt.Sprintf(backendOnly, id)
	}
	delete(files, "plugin.json")
	content, err := json.Marshal(files)
	return files, digest(content), err
}

// SDKGuide is generated with the page. A Go-only build may embed no page.
func SDKGuide() string {
	body, err := embedded.ReadFile(buildRoot + "/sdk.md")
	if err != nil {
		return ""
	}
	return string(body)
}

func SDKDeclarations() (string, error) {
	body, err := embedded.ReadFile(buildRoot + "/sdk.d.ts")
	if err != nil {
		return "", errors.New("this build has no SDK declarations; build the web page first")
	}
	return string(body), nil
}

var guideName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}\.md$`)

// PluginGuides reads the README and a flat collection of short guides. Neither
// directory nor file symlinks are plugin documentation.
func PluginGuides(src, id string) map[string]string {
	if !pluginName.MatchString(id) {
		return nil
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		return nil
	}
	defer root.Close()
	if info, err := root.Lstat(id); err != nil || !info.IsDir() {
		return nil
	}
	dir, err := root.OpenRoot(id)
	if err != nil {
		return nil
	}
	defer dir.Close()
	out := make(map[string]string)
	if readme := guideFile(dir, "README.md"); readme != "" {
		out[id] = readme
	}
	if info, err := dir.Lstat("docs"); err != nil || !info.IsDir() {
		return out
	}
	docs, err := dir.OpenRoot("docs")
	if err != nil {
		return out
	}
	defer docs.Close()
	listing, err := docs.Open(".")
	if err != nil {
		return out
	}
	defer listing.Close()
	names, err := listing.Readdirnames(65)
	if err != nil && !errors.Is(err, io.EOF) || len(names) > 64 {
		return out
	}
	slices.Sort(names)
	const maxGuides = 16
	remaining := 256 << 10
	count := 0
	for _, name := range names {
		if !guideName.MatchString(name) {
			continue
		}
		if count >= maxGuides {
			break
		}
		body := guideFile(docs, name)
		if body != "" && len(body) <= remaining {
			out[id+"/"+strings.TrimSuffix(name, ".md")] = body
			remaining -= len(body)
			count++
		}
	}
	return out
}

func guideFile(dir *os.Root, name string) string {
	if info, err := dir.Lstat(name); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	file, err := dir.Open(name)
	if err != nil {
		return ""
	}
	defer file.Close()
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) > limit || !utf8.Valid(data) {
		return ""
	}
	return string(data)
}

// Library serializes selection changes, not compilation. Compiling reads the
// captured files, never the mutable source directory.
type Library struct {
	src, dir string
	compile  func(id string, files map[string]string) ([]byte, error)
	mu       sync.Mutex
	entries  map[string]api.WebPlugin
	logger   *slog.Logger

	sourceUnavailable bool

	backends Backends
	// sources are the backends of the builds selected, by build.
	sources map[string]string
}

// Backends runs the backend half of the builds the Library selects.
type Backends interface {
	// Check refuses a backend that does not load, before its build is selected.
	Check(ctx context.Context, id, source string) error
	// Select runs exactly these builds' backends.
	Select(selections []plugins.Selection)
}

func newLibrary(src, dir string, sdk []string) *Library {
	return &Library{src: src, dir: dir, entries: make(map[string]api.WebPlugin), logger: slog.Default(), compile: compiler{sdk}.compile}
}

// OpenPlugins serves the builds of the plugins in src. Watch then builds them.
func OpenPlugins(src string, mux *http.ServeMux, logger *slog.Logger) (*Library, error) {
	state, err := store.DefaultDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(state, "web-plugins", digest([]byte(src)))
	if err := private.Dir(dir); err != nil {
		return nil, err
	}
	sdk, err := sdkExports()
	if err != nil {
		return nil, err
	}
	p := newLibrary(src, dir, sdk)
	p.logger = logger
	mux.HandleFunc("GET /_plugins/{asset}", p.asset)
	return p, nil
}

// Watch builds the plugins and follows their edits until ctx ends, and has
// backends run the backend of each build it selects.
func (p *Library) Watch(ctx context.Context, backends Backends) {
	p.mu.Lock()
	p.backends = backends
	p.mu.Unlock()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		p.scan(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// generation names a build, its web half and its backend together, so that
// neither is ever served with another's.
func generation(code []byte, backend string) string {
	if backend == "" {
		return digest(code)
	}
	return digest(slices.Concat(code, []byte{0}, []byte(backend)))
}

// build reads a saved build, and checks that it is the one named.
func (p *Library) build(name string) (code []byte, backend string, ok bool) {
	if !assetName.MatchString(name) {
		return nil, "", false
	}
	code, err := os.ReadFile(filepath.Join(p.dir, name+".js"))
	if err != nil {
		return nil, "", false
	}
	if source, err := os.ReadFile(filepath.Join(p.dir, name+".lua")); err == nil {
		backend = string(source)
	}
	return code, backend, generation(code, backend) == name
}

// selectBackends has the backends of the enabled builds run. The caller
// holds mu.
func (p *Library) selectBackends() {
	if p.backends == nil {
		return
	}
	var selections []plugins.Selection
	kept := make(map[string]string)
	for _, id := range slices.Sorted(maps.Keys(p.entries)) {
		entry := p.entries[id]
		if entry.Disabled || entry.Active == "" {
			continue
		}
		source, known := p.sources[entry.Active]
		if !known {
			_, source, _ = p.build(entry.Active)
		}
		kept[entry.Active] = source
		if source != "" {
			selections = append(selections, plugins.Selection{ID: id, Generation: entry.Active, Source: source})
		}
	}
	p.sources = kept
	p.backends.Select(selections)
}

func (p *Library) asset(w http.ResponseWriter, r *http.Request) {
	code, _, ok := p.build(r.PathValue("asset"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	secure(w.Header())
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = w.Write(code)
}

func (p *Library) scan(ctx context.Context) {
	dirs, err := os.ReadDir(p.src)
	if err != nil {
		if !p.sourceUnavailable {
			p.logger.Warn("plugin.source_unavailable", "err", err)
			p.sourceUnavailable = true
		}
		return
	}
	if p.sourceUnavailable {
		p.logger.Info("plugin.source_recovered", "dir", p.src)
		p.sourceUnavailable = false
	}
	present := map[string]bool{}
	for _, dir := range dirs {
		if ctx.Err() != nil {
			return
		}
		id := dir.Name()
		if !pluginName.MatchString(id) || len(id) > 120 || !dir.IsDir() {
			continue
		}
		present[id] = true
		p.update(ctx, id)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id := range p.entries {
		if !present[id] {
			delete(p.entries, id)
		}
	}
	p.selectBackends()
}

func (p *Library) update(ctx context.Context, id string) {
	files, source, err := snapshotPlugin(p.src, id)
	p.mu.Lock()
	old, ok := p.entries[id]
	if !ok {
		old = p.restore(id)
		p.entries[id] = old
	}
	p.mu.Unlock()
	if old.Disabled {
		return
	}
	if err != nil {
		p.problem(old, source, "validate", err)
		return
	}
	if old.Source == source {
		return
	}
	backend := files[pluginBackend]
	delete(files, pluginBackend)
	if backend != "" && p.backends != nil {
		if err := p.backends.Check(ctx, id, backend); err != nil {
			p.problem(old, source, "backend", err)
			return
		}
	}
	code, err := p.compile(id, files)
	if err != nil {
		p.problem(old, source, "build", err)
		return
	}
	_, current, err := snapshotPlugin(p.src, id)
	if err != nil || current != source || ctx.Err() != nil {
		return
	}
	active := generation(code, backend)
	if err := p.write(active+".js", code); err != nil {
		p.storageProblem(old, err)
		return
	}
	if backend != "" {
		if err := p.write(active+".lua", []byte(backend)); err != nil {
			p.storageProblem(old, err)
			return
		}
	}
	next := old
	if active != old.Active {
		next.Previous, next.Active = old.Active, active
	}
	next.Source, next.Problem = source, ""
	if err := p.selectBuild(old, next); err != nil {
		p.storageProblem(old, err)
	}
}

// selectBuild replaces old with next unless old has changed since it was read.
func (p *Library) selectBuild(old, next api.WebPlugin) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries[old.ID] != old {
		return nil
	}
	if err := p.commit(next); err != nil {
		return err
	}
	p.selectBackends()
	return nil
}

// storageProblem names no source, so that the next scan tries again.
func (p *Library) storageProblem(old api.WebPlugin, err error) {
	p.problem(old, "", "storage", fmt.Errorf("cannot save the build: %w", err))
}

// problem shows why a plugin's current source is not in use.
func (p *Library) problem(old api.WebPlugin, source, phase string, err error) {
	why := phase + ": " + err.Error()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries[old.ID] != old || old.Problem == why && old.Source == source {
		return
	}
	attrs := []any{"id", old.ID, "source", source, "phase", phase}
	// A build error can quote source, which stays out of the log.
	if quoting := (*buildError)(nil); !errors.As(err, &quoting) {
		attrs = append(attrs, "err", err)
	}
	p.logger.Warn("plugin.rejected", attrs...)
	old.Source, old.Problem = source, why
	p.entries[old.ID] = old
}

func (p *Library) restore(id string) api.WebPlugin {
	var saved api.WebPlugin
	data, err := os.ReadFile(filepath.Join(p.dir, id+".json"))
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.ID != id {
		return api.WebPlugin{ID: id}
	}
	if _, _, ok := p.build(saved.Active); ok {
		return saved
	}
	return api.WebPlugin{ID: id, Disabled: saved.Disabled}
}

func (p *Library) write(name string, body []byte) error {
	f, err := os.CreateTemp(p.dir, ".stage-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(body)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(p.dir, name))
}

func (p *Library) commit(next api.WebPlugin) error {
	body, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := p.write(next.ID+".json", body); err != nil {
		return err
	}
	p.entries[next.ID] = next
	p.logger.Info("plugin.selected", "id", next.ID, "active", next.Active, "disabled", next.Disabled, "source", next.Source)
	return nil
}

func (p *Library) Manage(params api.PluginParams) (api.PluginStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := api.PluginStatus{Plugins: []api.WebPlugin{}}
	if params.Action != "" {
		next, ok := p.entries[params.ID]
		if !ok || params.Expected != next.Active {
			return out, errors.New("unknown or changed plugin; check status")
		}
		switch params.Action {
		case "disable":
			next.Disabled = true
		case "enable":
			next.Disabled = false
		case "rollback":
			if !assetName.MatchString(next.Previous) {
				return out, errors.New("no previous build")
			}
			if _, _, ok := p.build(next.Previous); !ok {
				return out, errors.New("previous build unavailable")
			}
			next.Active, next.Previous = next.Previous, next.Active
		default:
			return out, errors.New("unknown plugin action")
		}
		if err := p.commit(next); err != nil {
			return out, err
		}
		p.selectBackends()
	}
	for _, id := range slices.Sorted(maps.Keys(p.entries)) {
		out.Plugins = append(out.Plugins, p.entries[id])
	}
	return out, nil
}
