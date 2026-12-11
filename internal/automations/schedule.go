package automations

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Schedule is when an automation is due: every interval, daily at a time
// on some weekdays, or once. Times are in the owning host's zone.
type Schedule struct {
	Every time.Duration `json:"every,omitempty"`
	Daily *Clock        `json:"daily,omitempty"`
	// Weekdays narrow Daily; none is every day.
	Weekdays []time.Weekday `json:"weekdays,omitempty"`
	At       time.Time      `json:"at,omitzero"`
}

// Clock is a time of day.
type Clock struct {
	Hour   int `json:"hour"`
	Minute int `json:"minute"`
}

// MinEvery is the shortest interval a schedule may repeat at.
const MinEvery = time.Minute

// First is when a schedule set up at now is first due, and false for none.
// A one-off time already past is still due, so the run decides what a
// missed occurrence does.
func (s Schedule) First(now time.Time) (time.Time, bool) {
	switch {
	case s.Every > 0:
		return now.Add(s.Every), true
	case s.Daily != nil:
		return s.daily(now), true
	case !s.At.IsZero():
		return s.At, true
	}
	return time.Time{}, false
}

// After is when the schedule is next due once the occurrence due at due
// has been taken at now: never at or before now, so occurrences missed
// while the host was down are not made up one by one.
func (s Schedule) After(due, now time.Time) (time.Time, bool) {
	switch {
	case s.Every > 0:
		next := due.Add(s.Every)
		if !next.After(now) {
			next = next.Add(s.Every * (now.Sub(next)/s.Every + 1))
		}
		return next, true
	case s.Daily != nil:
		return s.daily(maxTime(due, now)), true
	}
	return time.Time{}, false
}

// daily is the first time after now on the clock and one of the weekdays.
func (s Schedule) daily(now time.Time) time.Time {
	year, month, day := now.Date()
	// A skipped weekly clock may not exist again until the following week.
	for offset := range 15 {
		candidate := time.Date(year, month, day+offset, s.Daily.Hour, s.Daily.Minute, 0, 0, now.Location())
		if candidate.Hour() != s.Daily.Hour || candidate.Minute() != s.Daily.Minute {
			continue
		}
		if candidate.After(now) && (len(s.Weekdays) == 0 || slices.Contains(s.Weekdays, candidate.Weekday())) {
			return candidate
		}
	}
	// PANICS: a validated weekday must recur within two weeks, even across a skipped day.
	panic("automations: a daily schedule matched no day in two weeks")
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// String is the schedule in one line, which also tells whether a reload
// changed it.
func (s Schedule) String() string {
	spec := s.Spec()
	switch {
	case spec.Every != "":
		return "every " + spec.Every
	case spec.Daily != "" && len(spec.Weekdays) > 0:
		return "daily " + spec.Daily + " " + strings.Join(spec.Weekdays, ",")
	case spec.Daily != "":
		return "daily " + spec.Daily
	case spec.At != "":
		return "at " + spec.At
	}
	return ""
}

// Spec is the schedule as init.lua writes it.
func (s Schedule) Spec() ScheduleSpec {
	switch {
	case s.Every > 0:
		return ScheduleSpec{Every: s.Every.String()}
	case s.Daily != nil:
		spec := ScheduleSpec{Daily: fmt.Sprintf("%02d:%02d", s.Daily.Hour, s.Daily.Minute)}
		for _, day := range s.Weekdays {
			spec.Weekdays = append(spec.Weekdays, weekdayNames[day])
		}
		return spec
	case !s.At.IsZero():
		return ScheduleSpec{At: s.At.Format(atLayout)}
	}
	return ScheduleSpec{}
}

// Validate checks the schedule has exactly one form and that form's limits.
func (s Schedule) Validate() error {
	forms := 0
	for _, set := range []bool{s.Every != 0, s.Daily != nil, !s.At.IsZero()} {
		if set {
			forms++
		}
	}
	switch {
	case forms != 1:
		return errors.New("a schedule needs exactly one of every, daily or at")
	case s.Every != 0 && s.Every < MinEvery:
		return fmt.Errorf("every must be at least %s", MinEvery)
	case len(s.Weekdays) > 0 && s.Daily == nil:
		return errors.New("weekdays go with daily")
	case s.Daily != nil && (s.Daily.Hour < 0 || s.Daily.Hour > 23 || s.Daily.Minute < 0 || s.Daily.Minute > 59):
		return errors.New("daily must be a time from 00:00 to 23:59")
	}
	return nil
}

// atLayout is how a one-off time is written, in the owning host's zone.
const atLayout = "2006-01-02 15:04"

var weekdayNames = map[time.Weekday]string{
	time.Sunday: "sun", time.Monday: "mon", time.Tuesday: "tue", time.Wednesday: "wed",
	time.Thursday: "thu", time.Friday: "fri", time.Saturday: "sat",
}

// ParseEvery reads an interval such as "90s", "15m" or "2h".
func ParseEvery(text string) (time.Duration, error) {
	every, err := time.ParseDuration(text)
	if err != nil {
		return 0, fmt.Errorf("every: %q is not a duration such as 15m or 2h", text)
	}
	return every, nil
}

// ParseClock reads a time of day such as "09:00".
func ParseClock(text string) (Clock, error) {
	parsed, err := time.Parse("15:04", text)
	if err != nil {
		return Clock{}, fmt.Errorf("daily: %q is not a time such as 09:00", text)
	}
	return Clock{Hour: parsed.Hour(), Minute: parsed.Minute()}, nil
}

// ParseWeekday reads a weekday such as "mon".
func ParseWeekday(text string) (time.Weekday, error) {
	for day, name := range weekdayNames {
		if name == strings.ToLower(text) {
			return day, nil
		}
	}
	return 0, fmt.Errorf("weekdays: %q is not one of mon, tue, wed, thu, fri, sat, sun", text)
}

// ParseAt reads a one-off time such as "2026-12-01 15:00" in zone.
func ParseAt(text string, zone *time.Location) (time.Time, error) {
	at, err := time.ParseInLocation(atLayout, text, zone)
	if err != nil {
		return time.Time{}, fmt.Errorf("at: %q is not a time such as 2026-12-01 15:00", text)
	}
	return at, nil
}
