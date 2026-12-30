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

	"golang.org/x/sys/unix"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/private"
	"github.com/napisani/muxsy/internal/store"
)

type widgetSource struct {
	Title  string `json:"title"`
	HTML   string `json:"-"`
	digest string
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
	library, err := os.OpenRoot(dir)
	if err != nil {
		return widgetSource{}, invalid
	}
	defer library.Close()
	root, err := openWidgetFolder(library, id)
	if err != nil {
		return widgetSource{}, err
	}
	defer root.Close()
	return readWidgetFiles(root)
}

func openWidgetFolder(library *os.Root, id string) (*os.Root, error) {
	invalid := invalidParams(errors.New("unknown or invalid library widget"))
	if !templateID.MatchString(id) {
		return nil, invalid
	}
	info, err := library.Lstat(id)
	if err != nil || !info.IsDir() {
		return nil, invalid
	}
	root, err := library.OpenRoot(id)
	if err != nil {
		return nil, err
	}
	if opened, err := root.Stat("."); err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, errWidgetChanged
	}
	return root, nil
}

func readWidgetFiles(root *os.Root) (widgetSource, error) {
	invalid := invalidParams(errors.New("unknown or invalid library widget"))
	var src widgetSource
	b, err := widgetFile(root, "widget.json", 4096)
	if err != nil || json.Unmarshal(b, &src) != nil || strings.TrimSpace(src.Title) == "" || len(src.Title) > 120 {
		return widgetSource{}, invalid
	}
	html, err := widgetFile(root, "index.html", widgetHTMLLimit)
	if err != nil || len(strings.TrimSpace(string(html))) == 0 {
		return widgetSource{}, invalid
	}
	src.digest = fmt.Sprintf("%x", sha256.Sum256(append(append(b, 0), html...)))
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
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.entries {
		if w.entries[i].WidgetRef == ref {
			saved, err := s.exportWidget(e)
			if err != nil {
				return api.WidgetTemplate{}, err
			}
			next := w.entries[i]
			next.Template = saved.Template
			if err := w.storeLocked(i, next); err != nil {
				return api.WidgetTemplate{}, err
			}
			return saved, nil
		}
	}
	return api.WidgetTemplate{}, errWidgetChanged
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
	digest := sha256.Sum256([]byte(e.Title + "\x00" + e.HTML))
	for n := 1; ; n++ {
		_, err := os.Lstat(filepath.Join(dir, id))
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return api.WidgetTemplate{}, err
		}
		existing, err := loadTemplate(dir, id)
		if err == nil && existing.Title == src.Title && existing.HTML == src.HTML {
			return api.WidgetTemplate{Template: id, Title: e.Title}, nil
		}
		id = fmt.Sprintf("%s-%x", slug, digest[:6])
		if n > 1 {
			id += fmt.Sprintf("-%d", n)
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

func (s *Server) removeLibraryWidget(ctx context.Context, p api.WidgetLibraryEntry) error {
	if ctx.Value(pairingKindKey{}) != api.PairBrowser {
		return &api.Error{Code: api.CodeForbidden, Message: "remove a library widget from a paired browser"}
	}
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	dir, err := s.widgetDir()
	if err != nil {
		return err
	}
	library, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer library.Close()
	root, err := openWidgetFolder(library, p.Template)
	if err != nil {
		return err
	}
	defer root.Close()
	parent, err := library.Open(".")
	if err != nil {
		return err
	}
	defer parent.Close()
	if err := w.deleteSourceLocked(root, p); err != nil {
		return err
	}
	// Only remove the original folder, never a replacement file or a helper.
	info, err := library.Lstat(p.Template)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	opened, err := root.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(info, opened) {
		return nil
	}
	err = unix.Unlinkat(int(parent.Fd()), p.Template, unix.AT_REMOVEDIR)
	if errors.Is(err, unix.ENOTEMPTY) || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Capture both files before checking their digest. Git and editors don't
// take the daemon lock, so never unlink the public names after validation.
func (w *widgetStore) deleteSourceLocked(root *os.Root, p api.WidgetLibraryEntry) (err error) {
	before, err := readWidgetFiles(root)
	if err != nil {
		return err
	}
	if before.digest != p.Digest || before.Title != p.Title {
		return errWidgetChanged
	}
	stage := ".remove-" + rand.Text()
	if err := root.Mkdir(stage, 0700); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Remove(stage)) }()
	committed := false
	for _, name := range []string{"widget.json", "index.html"} {
		path := filepath.Join(stage, name)
		if err := root.Rename(name, path); err != nil {
			return err
		}
		defer func() {
			if !committed {
				// Link refuses to overwrite a concurrent edit. Leave the captured
				// file in staging and surface its path if recovery collides.
				if restoreErr := root.Link(path, name); restoreErr != nil {
					err = errors.Join(err, fmt.Errorf("restore %s: %w", path, restoreErr))
					return
				}
			}
			err = errors.Join(err, root.Remove(path))
		}()
	}
	captured, err := root.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer captured.Close()
	src, err := readWidgetFiles(captured)
	if err != nil {
		return err
	}
	if src.digest != before.digest {
		return errWidgetChanged
	}
	// A future widget with the same folder name must not claim a live copy.
	for i, original := range w.entries {
		if original.Template != p.Template {
			continue
		}
		next := original
		next.Template, next.Blank = "", false
		if err := w.storeLocked(i, next); err != nil {
			return err
		}
		defer func() {
			if !committed {
				err = errors.Join(err, w.storeLocked(i, original))
			}
		}()
	}
	committed = true
	return nil
}

func (s *Server) widgetTemplates(_ context.Context, _ struct{}) (api.WidgetTemplates, error) {
	s.widgets.mu.Lock()
	defer s.widgets.mu.Unlock()
	out := api.WidgetTemplates{Templates: []api.WidgetLibraryEntry{}}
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
				out.Templates = append(out.Templates, api.WidgetLibraryEntry{
					WidgetTemplate: api.WidgetTemplate{Template: entry.Name(), Title: src.Title}, Digest: src.digest,
				})
			}
		}
	}
	return out, nil
}
