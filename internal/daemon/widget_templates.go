package daemon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/private"
	"github.com/napisani/muxsy/internal/store"
)

type widgetSource struct {
	Title string `json:"title"`
	HTML  string `json:"-"`
}

var templateID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,95}$`)
var separators = regexp.MustCompile(`[^a-z0-9]+`)

func (s *Server) widgetDir() (string, error) {
	if source := s.deps.WidgetSource; source != "" {
		info, err := os.Lstat(source)
		if errors.Is(err, os.ErrNotExist) {
			return source, nil
		}
		if err != nil || !info.IsDir() {
			return "", errors.New("web.widget_source must be a directory, not a symlink")
		}
		return source, nil
	}
	dir, err := store.DefaultDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "widgets")
	return dir, private.Dir(dir)
}

func widgetFile(root *os.Root, name string, max int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > max {
		return nil, errors.New("invalid widget file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(b)) > max || !utf8.Valid(b) {
		return nil, errors.New("invalid widget file")
	}
	return b, nil
}

func (s *Server) readTemplate(id string) (widgetSource, error) {
	if !templateID.MatchString(id) {
		return widgetSource{}, invalidParams(errors.New("invalid template ID"))
	}
	dir, err := s.widgetDir()
	if err != nil {
		return widgetSource{}, err
	}
	return loadTemplate(dir, id)
}

func loadTemplate(dir, id string) (widgetSource, error) {
	invalid := invalidParams(errors.New("unknown or invalid widget template"))
	path := filepath.Join(dir, id)
	if info, err := os.Lstat(path); err != nil || !info.IsDir() {
		return widgetSource{}, invalid
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return widgetSource{}, err
	}
	defer root.Close()
	var src widgetSource
	b, err := widgetFile(root, "widget.json", 4096)
	if err != nil || json.Unmarshal(b, &src) != nil || strings.TrimSpace(src.Title) == "" || len(src.Title) > 120 {
		return widgetSource{}, invalid
	}
	html, err := widgetFile(root, "index.html", 64<<10)
	if err != nil || len(strings.TrimSpace(string(html))) == 0 {
		return widgetSource{}, invalid
	}
	src.HTML = string(html)
	return src, nil
}

func (s *Server) saveWidget(ctx context.Context, ref api.WidgetRef) (api.WidgetTemplate, error) {
	if ctx.Value(pairingKindKey{}) != api.PairBrowser {
		return api.WidgetTemplate{}, &api.Error{Code: api.CodeForbidden, Message: "save from a paired browser"}
	}
	e, err := s.findWidget(ref)
	if err != nil {
		return api.WidgetTemplate{}, err
	}
	saved, err := s.exportWidget(e)
	if err != nil {
		return api.WidgetTemplate{}, err
	}
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.entries {
		if w.entries[i].WidgetRef == ref {
			next := w.entries[i]
			next.Template = saved.Template
			if err := w.persist(next); err != nil {
				return api.WidgetTemplate{}, err
			}
			w.entries[i] = next
			w.generation = rand.Text()
		}
	}
	return saved, nil
}

func (s *Server) exportWidget(e widgetEntry) (api.WidgetTemplate, error) {
	dir, err := s.widgetDir()
	if err != nil {
		return api.WidgetTemplate{}, err
	}
	src := widgetSource{Title: e.Title, HTML: e.HTML}
	slug := separators.ReplaceAllString(strings.ToLower(e.Title), "-")
	slug = strings.Trim(slug[:min(len(slug), 60)], "-")
	if slug == "" {
		slug = "widget"
	}
	id := slug
	if _, err := os.Lstat(filepath.Join(dir, id)); !errors.Is(err, os.ErrNotExist) {
		if existing, err := loadTemplate(dir, id); err == nil && existing == src {
			return api.WidgetTemplate{Template: id, Title: e.Title}, nil
		}
		digest := sha256.Sum256([]byte(e.Title + "\x00" + e.HTML))
		id += fmt.Sprintf("-%x", digest[:6])
		if existing, err := loadTemplate(dir, id); err == nil && existing == src {
			return api.WidgetTemplate{Template: id, Title: e.Title}, nil
		}
	}
	manifest, err := json.MarshalIndent(src, "", "  ")
	if err != nil {
		return api.WidgetTemplate{}, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return api.WidgetTemplate{}, err
	}
	temp, err := os.MkdirTemp(dir, ".save-")
	if err != nil {
		return api.WidgetTemplate{}, err
	}
	defer os.RemoveAll(temp)
	if err := os.WriteFile(filepath.Join(temp, "index.html"), []byte(e.HTML), 0600); err != nil {
		return api.WidgetTemplate{}, err
	}
	if err := os.WriteFile(filepath.Join(temp, "widget.json"), append(manifest, '\n'), 0600); err != nil {
		return api.WidgetTemplate{}, err
	}
	if err := os.Rename(temp, filepath.Join(dir, id)); err != nil {
		return api.WidgetTemplate{}, err
	}
	return api.WidgetTemplate{Template: id, Title: e.Title}, nil
}

func (s *Server) widgetTemplates(_ context.Context, _ struct{}) (api.WidgetTemplates, error) {
	out := api.WidgetTemplates{Templates: []api.WidgetTemplate{}}
	dir, err := s.widgetDir()
	if err != nil {
		return out, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	for _, entry := range entries {
		if entry.IsDir() && templateID.MatchString(entry.Name()) {
			if src, err := loadTemplate(dir, entry.Name()); err == nil {
				out.Templates = append(out.Templates, api.WidgetTemplate{Template: entry.Name(), Title: src.Title})
			}
		}
	}
	return out, nil
}
