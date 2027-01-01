package daemon

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/private"
)

func widgetCacheDir(socket string) string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("muxsy-widgets-%d-%x", os.Getuid(), sha256.Sum256([]byte(socket))))
}

// A multiplexer boot, unlike a daemon PID, survives a daemon restart but
// cannot survive a system restart. Session and pane numbers can be reused.
func (w *widgetStore) restore(dir, boot string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.dir == dir && w.boot == boot {
		return nil
	}
	w.entries = nil
	w.dir, w.boot = dir, ""
	w.generation = rand.Text()
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		w.dir, w.boot = dir, boot
		return nil
	}
	if err := private.Dir(dir); err != nil {
		return err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var restored []widgetEntry
	for _, file := range files {
		name := file.Name()
		id, ok := strings.CutSuffix(name, ".json")
		if !ok || !api.IsWidgetID(id) {
			continue
		}
		path := filepath.Join(dir, name)
		if err := private.File(path); err != nil {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var entry widgetEntry
		if boot == "" || json.Unmarshal(body, &entry) != nil || entry.Boot != boot || entry.ID != id || entry.Revision == 0 || entry.Pane == "" || entry.Session.ID == "" || len(restored) >= 128 {
			if err := os.Remove(path); err != nil {
				return err
			}
			continue
		}
		restored = append(restored, entry)
	}
	w.entries, w.dir, w.boot = restored, dir, boot
	return nil
}

func (w *widgetStore) persist(entry widgetEntry) error {
	if w.dir == "" || w.boot == "" {
		return errors.New("widget cache not ready; retry after the multiplexer connects")
	}
	if err := private.Dir(w.dir); err != nil {
		return err
	}
	body, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(w.dir, ".writing-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(w.dir, entry.ID+".json"))
}
