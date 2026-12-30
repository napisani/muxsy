package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
)

// Config is what init.lua sets for one plugin.
type Config struct {
	// Settings are the plugin's own, which it checks against its schema.
	Settings hook.JSONObject `lua:"settings,optional"`
	// Secrets name where each value comes from: "$NAME" of the daemon's
	// environment, or "!command", whose output it is.
	Secrets       map[string]string `lua:"secrets,optional"`
	ToolsDisabled Disabled          `lua:"tools,optional"`
}

// Disabled reads a switch that defaults to on when absent.
type Disabled bool

func (d *Disabled) FromBool(on bool) { *d = Disabled(!on) }

// ID is a plugin's name: lowercase words joined by dots.
var ID = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)

// Setting is init.lua's plugins table, by plugin ID.
var Setting = hook.NewSetting("plugins", func(config map[string]Config) (map[string]Config, error) {
	for id, plugin := range config {
		if !ID.MatchString(id) {
			return nil, fmt.Errorf("plugins: %q is not a plugin id such as acme.deploys", id)
		}
		for name, reference := range plugin.Secrets {
			if len(reference) < 2 || reference[0] != '$' && reference[0] != '!' {
				return nil, fmt.Errorf(`plugins[%q].secrets.%s: write "$NAME" or "!command", never the value`, id, name)
			}
		}
	}
	return config, nil
})

// secretLife is how long a resolved secret is kept, so that one rotated
// outside muxsy is picked up without a reload.
const secretLife = 5 * time.Minute

// references resolves a plugin's secrets, and hides their values in text.
type references struct {
	from     map[string]string
	commands command.Runner
	mu       sync.Mutex
	known    map[string]resolved
}

type resolved struct {
	value string
	at    time.Time
}

func (r *references) Get(ctx context.Context, name string) (string, bool, error) {
	reference, ok := r.from[name]
	if !ok {
		return "", false, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if kept, ok := r.known[name]; ok && time.Since(kept.at) < secretLife {
		return kept.value, true, nil
	}
	value, err := r.resolve(ctx, reference)
	if err != nil {
		return "", true, fmt.Errorf("secret %s: %w", name, err)
	}
	if r.known == nil {
		r.known = make(map[string]resolved)
	}
	r.known[name] = resolved{value: value, at: time.Now()}
	return value, true, nil
}

func (r *references) resolve(ctx context.Context, reference string) (string, error) {
	if name, ok := strings.CutPrefix(reference, "$"); ok {
		value := os.Getenv(name)
		if value == "" {
			return "", fmt.Errorf("%s is not set in the daemon's environment", name)
		}
		return value, nil
	}
	if r.commands == nil {
		return "", errors.New("this daemon runs no commands")
	}
	output, err := r.commands.Run(ctx, "sh", "-c", reference[1:])
	if err != nil {
		// The command's own output may hold part of the secret.
		return "", errors.New("its command failed")
	}
	value := strings.TrimRight(string(output), "\r\n")
	if value == "" {
		return "", errors.New("its command printed nothing")
	}
	return value, nil
}

// redact is text without the values resolved so far.
func (r *references) redact(text string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, secret := range r.known {
		if secret.value != "" {
			text = strings.ReplaceAll(text, secret.value, "[secret]")
		}
	}
	return text
}

func (r *references) inJSON(answer json.RawMessage) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, secret := range r.known {
		encoded, err := json.Marshal(secret.value)
		if err == nil && strings.Contains(string(answer), string(encoded[1:len(encoded)-1])) {
			return true
		}
	}
	return false
}

// settingsJSON is what a plugin reads as its settings: an object, always.
func settingsJSON(config Config) json.RawMessage {
	if len(config.Settings) == 0 {
		return json.RawMessage("{}")
	}
	return json.RawMessage(config.Settings)
}
