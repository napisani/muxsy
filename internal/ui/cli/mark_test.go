package cli

import (
	"testing"
	"time"
)

func TestAMarkTimeIsADurationFromNowOrAnRFC3339Time(t *testing.T) {
	now := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	for text, want := range map[string]time.Time{
		"":                     {},
		"2h":                   now.Add(2 * time.Hour),
		"90m":                  now.Add(90 * time.Minute),
		"2026-11-30T09:00:00Z": time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC),
	} {
		got, err := parseWhen(text, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("%q: %v, %v; want %v", text, got, err, want)
		}
	}
	for _, text := range []string{"tomorrow", "2 hours", "11/30"} {
		if _, err := parseWhen(text, now); err == nil {
			t.Errorf("%q was accepted", text)
		}
	}
}
