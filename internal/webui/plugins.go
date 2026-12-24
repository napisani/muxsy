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
	"github.com/napisani/muxsy/internal/private"
	"github.com/napisani/muxsy/internal/store"
)

const (
	maxPluginFiles = 128
	maxPluginBytes = 2 << 20
)

var pluginName = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
var pluginFile = regexp.MustCompile(`^[A-Za-z0-9_-][\w.-]*\.(tsx?|module\.css)$`)
var assetName = regexp.MustCompile(`^[a-f0-9]{64}$`)

type manifest struct {
	ID    string `json:"id"`
	SDK   int    `json:"sdk"`
	Entry string `json:"entry"`
}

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
		if strings.HasPrefix(name, ".") || strings.Contains(name, ".test.") || name == "README.md" {
			continue
		}
		if !entry.Type().IsRegular() || name != "plugin.json" && !pluginFile.MatchString(name) {
			return nil, "", fmt.Errorf("%s: only .ts, .tsx and .module.css files are allowed", name)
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
	if !json.Valid([]byte(files["plugin.json"])) || headers.Decode(&m) != nil || m.ID != id || m.SDK != 1 || m.Entry != pluginEntry || files[m.Entry] == "" {
		return nil, "", errors.New("expected plugin.json with matching id, SDK 1 and index.ts")
	}
	delete(files, "plugin.json")
	content, err := json.Marshal(files)
	return files, digest(content), err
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
}

func newLibrary(src, dir string, sdk []string) *Library {
	return &Library{src: src, dir: dir, entries: make(map[string]api.WebPlugin), logger: slog.Default(), compile: compiler{sdk}.compile}
}

func WatchPlugins(ctx context.Context, src string, mux *http.ServeMux, logger *slog.Logger) (*Library, error) {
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
	go func() {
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
	}()
	return p, nil
}

func (p *Library) asset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("asset")
	if !assetName.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	code, err := os.ReadFile(filepath.Join(p.dir, id+".js"))
	if err != nil || digest(code) != id {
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
	code, err := p.compile(id, files)
	if err != nil {
		p.problem(old, source, "build", err)
		return
	}
	_, current, err := snapshotPlugin(p.src, id)
	if err != nil || current != source || ctx.Err() != nil {
		return
	}
	active := digest(code)
	if err := p.write(active+".js", code); err != nil {
		p.storageProblem(old, err)
		return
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
	return p.commit(next)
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
	if assetName.MatchString(saved.Active) {
		if code, err := os.ReadFile(filepath.Join(p.dir, saved.Active+".js")); err == nil && digest(code) == saved.Active {
			return saved
		}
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
			code, err := os.ReadFile(filepath.Join(p.dir, next.Previous+".js"))
			if err != nil || digest(code) != next.Previous {
				return out, errors.New("previous build unavailable")
			}
			next.Active, next.Previous = next.Previous, next.Active
		default:
			return out, errors.New("unknown plugin action")
		}
		if err := p.commit(next); err != nil {
			return out, err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.entries)) {
		out.Plugins = append(out.Plugins, p.entries[id])
	}
	return out, nil
}
