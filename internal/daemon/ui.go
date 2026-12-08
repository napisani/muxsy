package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/store"
)

// A client's settings are its own: the daemon keeps them without reading
// them, so it bounds only their names and size.
const (
	maxUIKeys       = 64
	maxUIValueBytes = 64 << 10
)

var uiName = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)

// UIConfigSetting keeps JSON blocks indexed by the same names as UI state.
var UIConfigSetting = hook.NewSetting("ui_config", func(config map[string]hook.JSONObject) (map[string]hook.JSONObject, error) {
	for _, name := range slices.Sorted(maps.Keys(config)) {
		if !uiName.MatchString(name) {
			return nil, fmt.Errorf("ui %q is not a name such as picker", name)
		}
		if len(config[name]) > maxUIValueBytes {
			return nil, fmt.Errorf("%s is over %d bytes", name, maxUIValueBytes)
		}
	}
	return config, nil
})

func (s *Server) uiConfig(_ context.Context, params api.UIGetParams) (json.RawMessage, error) {
	if !uiName.MatchString(params.UI) {
		return nil, &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("ui %q is not a name such as picker", params.UI)}
	}
	config, _ := UIConfigSetting.Get(s.deps.UIConfig)
	if block, ok := config[params.UI]; ok {
		return json.RawMessage(block), nil
	}
	return json.RawMessage("{}"), nil
}

func (s *Server) uiGet(ctx context.Context, params api.UIGetParams) (map[string]string, error) {
	if !uiName.MatchString(params.UI) {
		return nil, &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("ui %q is not a name such as picker", params.UI)}
	}
	return s.deps.UIStore.Get(ctx, params.UI)
}

func (s *Server) uiSet(ctx context.Context, params api.UISetParams) error {
	switch {
	case !uiName.MatchString(params.UI):
		return &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("ui %q is not a name such as picker", params.UI)}
	case !uiName.MatchString(params.Key):
		return &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("key %q is not a name such as sort", params.Key)}
	case len(params.Value) > maxUIValueBytes:
		return &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("%s.%s is over %d bytes", params.UI, params.Key, maxUIValueBytes)}
	}
	err := s.deps.UIStore.Set(ctx, params.UI, params.Key, params.Value, maxUIKeys)
	if errors.Is(err, store.ErrLimit) {
		return &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("%s keeps %d settings already", params.UI, maxUIKeys)}
	}
	return err
}
