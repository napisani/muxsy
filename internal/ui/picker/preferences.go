package picker

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/sortorder"
)

func readPreferences(ctx context.Context, client *apiclient.Client, logger *slog.Logger) map[string]string {
	if logger == nil {
		logger = slog.Default()
	}
	remembered, err := client.UIGet(ctx, UI)
	if err != nil {
		logger.Warn("picker.settings", "err", err.Error())
		return nil
	}
	if remembered == nil {
		remembered = make(map[string]string)
	}
	data, err := client.UIConfig(ctx, UI)
	var configured map[string]json.RawMessage
	if err == nil {
		err = json.Unmarshal(data, &configured)
	}
	if err != nil {
		logger.Warn("picker.config", "err", err.Error())
		return remembered
	}
	applyPreferences(remembered, configured, logger)
	return remembered
}

func configuredPreference[T any](configured map[string]json.RawMessage, key string, logger *slog.Logger) *T {
	data, ok := configured[key]
	if !ok {
		return nil
	}
	var value *T
	if err := json.Unmarshal(data, &value); err != nil {
		logger.Warn("picker.config", "key", key, "err", err.Error())
		return nil
	}
	return value
}

func applyPreferences(settings map[string]string, configured map[string]json.RawMessage, logger *slog.Logger) {
	if sort := configuredPreference[string](configured, core.SettingSort, logger); sort != nil {
		if sortorder.Parse(*sort) == sortorder.Order(*sort) {
			settings[core.SettingSort] = *sort
		} else {
			logger.Warn("picker.config", "key", core.SettingSort, "err", "want recency, branch or pr-number")
		}
	}
	if category := configuredPreference[string](configured, core.SettingCategory, logger); category != nil {
		settings[core.SettingCategory] = *category
	}
	if preview := configuredPreference[bool](configured, core.SettingPreview, logger); preview != nil {
		settings[core.SettingPreview] = "off"
		if *preview {
			settings[core.SettingPreview] = "on"
		}
	}
	if previewText := configuredPreference[string](configured, core.SettingPreviewText, logger); previewText != nil {
		switch *previewText {
		case "agent", "terminal":
			settings[core.SettingPreviewText] = *previewText
		default:
			logger.Warn("picker.config", "key", core.SettingPreviewText, "err", "want agent or terminal")
		}
	}
}
