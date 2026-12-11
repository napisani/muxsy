package automations_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/automations"
)

func zone(t *testing.T) *time.Location {
	t.Helper()
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone database:", err)
	}
	return newYork
}

func TestEveryIsDueFromItsSetUpAndSkipsWhatTheHostMissed(t *testing.T) {
	added := time.Date(2026, 11, 24, 10, 5, 0, 0, zone(t))
	every := automations.Schedule{Every: time.Hour}
	first, _ := every.First(added)
	if want := added.Add(time.Hour); !first.Equal(want) {
		t.Fatalf("first=%v", first)
	}
	if next, _ := every.After(first, first); !next.Equal(added.Add(2 * time.Hour)) {
		t.Fatalf("next=%v", next)
	}
	// Down from 11:05 to 14:30: the next is 15:05, not 12:05.
	if next, _ := every.After(first, added.Add(4*time.Hour+25*time.Minute)); !next.Equal(added.Add(5 * time.Hour)) {
		t.Fatalf("after downtime=%v", next)
	}
}

func TestDailyOnWeekdaysCrossesAWeekendAndADSTChange(t *testing.T) {
	newYork := zone(t)
	weekdays := automations.Schedule{
		Daily:    &automations.Clock{Hour: 9},
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
	}
	// DST ends on Sunday 2026-11-01 in New York.
	friday := time.Date(2026, 10, 30, 10, 0, 0, 0, newYork)
	next, _ := weekdays.First(friday)
	if want := time.Date(2026, 11, 2, 9, 0, 0, 0, newYork); !next.Equal(want) || next.Hour() != 9 {
		t.Fatalf("next=%v want %v", next, want)
	}
	if again, _ := weekdays.After(next, next); !again.Equal(time.Date(2026, 11, 3, 9, 0, 0, 0, newYork)) {
		t.Fatalf("again=%v", again)
	}
	every := automations.Schedule{Daily: &automations.Clock{Hour: 9}}
	if early, _ := every.First(time.Date(2026, 11, 24, 8, 59, 0, 0, newYork)); early.Day() != 24 {
		t.Fatalf("an earlier time today: %v", early)
	}
}

func TestDailySkipsAMissingClockAndRunsOnceAtARepeatedClock(t *testing.T) {
	ny := zone(t)
	sunday := automations.Schedule{Daily: &automations.Clock{Hour: 2, Minute: 30}, Weekdays: []time.Weekday{time.Sunday}}
	before := time.Date(2026, 3, 1, 2, 30, 0, 0, ny)
	if next, ok := sunday.After(before, before); !ok || !next.Equal(time.Date(2026, 3, 15, 2, 30, 0, 0, ny)) {
		t.Fatalf("missing Sunday: next=%v", next)
	}
	sunday.Daily.Hour = 1
	once, _ := sunday.First(time.Date(2026, 11, 1, 0, 0, 0, 0, ny))
	if once.Format("2006-01-02 15:04") != "2026-11-01 01:30" {
		t.Fatalf("repeated Sunday: first=%v", once)
	}
	if next, _ := sunday.After(once, once); !next.Equal(time.Date(2026, 11, 8, 1, 30, 0, 0, ny)) {
		t.Fatalf("ran twice on the same Sunday: %v then %v", once, next)
	}
}

func TestAnIntervalKeepsItsPhaseOnBothSidesOfAClockChange(t *testing.T) {
	ny := zone(t)
	s := automations.Schedule{Every: 2 * time.Hour}
	for _, day := range []time.Time{time.Date(2026, 3, 8, 0, 30, 0, 0, ny), time.Date(2026, 11, 1, 0, 30, 0, 0, ny)} {
		now := day.Add(5*time.Hour + time.Minute)
		next, ok := s.After(day, now)
		want := day.UTC().Add(6 * time.Hour)
		if !ok || !next.Equal(want) {
			t.Fatalf("from %v after %v: %v, want %v", day, now, next, want)
		}
	}
}

func TestAtIsDueOnceEvenWhenAlreadyPast(t *testing.T) {
	now := time.Date(2026, 11, 24, 10, 0, 0, 0, zone(t))
	once := automations.Schedule{At: now.Add(-time.Minute)}
	if due, ok := once.First(now); !ok || !due.Equal(now.Add(-time.Minute)) {
		t.Fatalf("due=%v ok=%v", due, ok)
	}
	if _, ok := once.After(now, now); ok {
		t.Fatal("a one-off time came round again")
	}
}

func TestScheduleValidation(t *testing.T) {
	cases := map[string]automations.Schedule{
		"none":               {},
		"two forms":          {Every: time.Hour, At: time.Now()},
		"under a minute":     {Every: 30 * time.Second},
		"weekdays alone":     {Every: time.Hour, Weekdays: []time.Weekday{time.Monday}},
		"no such clock time": {Daily: &automations.Clock{Hour: 24}},
	}
	for name, schedule := range cases {
		if schedule.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := (automations.Schedule{Every: time.Minute}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestASchedulesSpecReadsBackAsTheSameSchedule(t *testing.T) {
	newYork := zone(t)
	for _, spec := range []automations.ScheduleSpec{
		{Every: "1h30m0s"}, {Daily: "09:05", Weekdays: []string{"mon", "sun"}}, {At: "2026-12-01 15:00"},
	} {
		read, err := spec.Schedule(newYork)
		if err != nil {
			t.Fatal(err)
		}
		if again := read.Spec(); !reflect.DeepEqual(again, spec) {
			t.Errorf("%+v read back as %+v", spec, again)
		}
	}
}

// A schedule's next time after an occurrence is always later than now, on
// its own grid: a whole number of intervals after the occurrence, or the
// daily clock on an allowed weekday within a week.
func FuzzTheNextTimeIsLaterThanNowAndOnTheSchedule(f *testing.F) {
	f.Add(uint16(60), uint8(9), uint8(30), uint8(0), int16(-600), int16(5))
	// The next interval lands exactly on now.
	f.Add(uint16(60), uint8(0), uint8(0), uint8(0), int16(-60), int16(0))
	f.Add(uint16(0), uint8(23), uint8(59), uint8(0b1000001), int16(0), int16(30000))
	f.Fuzz(func(t *testing.T, everyMinutes uint16, hour, minute, weekdays uint8, dueOffset, nowOffset int16) {
		start := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
		due := start.Add(time.Duration(dueOffset) * time.Minute)
		now := start.Add(time.Duration(nowOffset) * time.Minute)
		var schedule automations.Schedule
		if everyMinutes > 0 {
			schedule.Every = time.Duration(everyMinutes) * time.Minute
		} else {
			schedule.Daily = &automations.Clock{Hour: int(hour) % 24, Minute: int(minute) % 60}
			for day := range 7 {
				if weekdays&(1<<day) != 0 {
					schedule.Weekdays = append(schedule.Weekdays, time.Weekday(day))
				}
			}
		}
		next, ok := schedule.After(due, now)
		if !ok || !next.After(now) {
			t.Fatalf("%s after %v at %v: %v (ok=%v), not after now", schedule, due, now, next, ok)
		}
		if schedule.Every > 0 {
			if gap := next.Sub(due); gap <= 0 || gap%schedule.Every != 0 {
				t.Fatalf("%s: %v is not a whole number of intervals after %v", schedule, next, due)
			}
			return
		}
		latest := now
		if due.After(now) {
			latest = due
		}
		allowed := len(schedule.Weekdays) == 0
		for _, day := range schedule.Weekdays {
			allowed = allowed || day == next.Weekday()
		}
		if next.Hour() != schedule.Daily.Hour || next.Minute() != schedule.Daily.Minute || !allowed || next.After(latest.Add(8*24*time.Hour)) {
			t.Fatalf("%s after %v at %v: %v is off the schedule", schedule, due, now, next)
		}
	})
}
