package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"
)

type skillSource func(ctx context.Context) ([]Skill, error)

func (source skillSource) Skills(ctx context.Context, _ SetupEnv, _ string) ([]Skill, error) {
	return source(ctx)
}

func TestSkillRefreshKeepsItsResultsWhenAnOlderScanFinishes(t *testing.T) {
	t.Parallel()
	catalog := NewSkillCatalog(SetupEnv{Home: t.TempDir()}, time.Now)
	const dir = "/project"
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan error, 1)
	older := skillSource(func(ctx context.Context) ([]Skill, error) {
		close(started)
		select {
		case <-release:
			return []Skill{{Name: "old", Insert: "/old"}}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	go func() {
		_, _, err := catalog.List(t.Context(), "pi", older, dir, false)
		finished <- err
	}()
	<-started
	want := []Skill{{Name: "fresh", Insert: "/fresh"}}
	fresh := skillSource(func(context.Context) ([]Skill, error) { return want, nil })
	got, refreshedAt, refreshErr := catalog.List(t.Context(), "pi", fresh, dir, true)
	close(release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if refreshErr != nil || !slices.Equal(got, want) {
		t.Fatalf("refresh: skills=%+v, err=%v", got, refreshErr)
	}
	unused := skillSource(func(context.Context) ([]Skill, error) { return nil, errors.New("cache missed") })
	cached, at, err := catalog.List(t.Context(), "pi", unused, dir, false)
	if err != nil || !at.Equal(refreshedAt) || !slices.Equal(cached, want) {
		t.Fatalf("cache: skills=%+v, at=%s, err=%v", cached, at, err)
	}
}

type recordedSkills struct {
	calls int
	err   error
}

func (r *recordedSkills) Skills(_ context.Context, _ SetupEnv, dir string) ([]Skill, error) {
	r.calls++
	return []Skill{
		{Name: "second", Insert: "/second"},
		{Name: "first", Insert: "/first", Description: dir},
		{Name: "first", Insert: "/first", Description: "shadowed"},
	}, r.err
}

func TestSkillCatalogCachesEachKindAndDirectoryUntilExpiry(t *testing.T) {
	now := time.Unix(5000, 0)
	catalog := NewSkillCatalog(SetupEnv{Home: t.TempDir()}, func() time.Time { return now })
	source := &recordedSkills{}
	for _, test := range []struct {
		kind Kind
		dir  string
		want int
	}{
		{
			kind: "pi",
			dir:  "/a",
			want: 1,
		},
		{
			kind: "pi",
			dir:  "/a",
			want: 1,
		},
		{
			kind: "claude",
			dir:  "/a",
			want: 2,
		},
		{
			kind: "pi",
			dir:  "/b",
			want: 3,
		},
	} {
		got, at, err := catalog.List(t.Context(), test.kind, source, test.dir, false)
		want := []Skill{{Name: "first", Insert: "/first", Description: test.dir}, {Name: "second", Insert: "/second"}}
		if source.calls != test.want || !at.Equal(now) || err != nil || !slices.Equal(got, want) {
			t.Fatalf("%s %s: calls=%d at=%s skills=%+v err=%v", test.kind, test.dir, source.calls, at, got, err)
		}
		got[0].Description = "mutation must not affect the cache"
	}
	now = now.Add(time.Minute)
	source.err = errors.New("unreadable skills")
	if _, _, err := catalog.List(t.Context(), "pi", source, "/a", false); !errors.Is(err, source.err) {
		t.Fatalf("expired list did not report the read failure: %v", err)
	}
	source.err = nil
	if _, at, err := catalog.List(t.Context(), "pi", source, "/a", false); err != nil || !at.Equal(now) || source.calls != 5 {
		t.Fatalf("retry: calls=%d at=%s err=%v", source.calls, at, err)
	}
}

func TestSkillHistoriesStayInTheirScope(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		now := time.Unix(0, 0)
		catalog := NewSkillCatalog(SetupEnv{Home: "/home"}, func() time.Time { return now })
		type entry struct {
			value   Skill
			scanned time.Time
		}
		ledger := map[int]entry{}
		unreadable := errors.New("scan failed")
		read := func(key int, refresh, fail bool, version int) {
			kind := []Kind{"pi", "claude"}[key/2]
			dir := []string{"/a", "/b"}[key%2]
			skill := Skill{Name: fmt.Sprintf("v%d", version), Insert: "/run"}
			scans := 0
			source := skillSource(func(context.Context) ([]Skill, error) {
				scans++
				if fail {
					return nil, unreadable
				}
				return []Skill{skill}, nil
			})
			got, at, err := catalog.List(t.Context(), kind, source, dir, refresh)
			old, exists := ledger[key]
			needsScan := refresh || !exists || !now.Before(old.scanned.Add(time.Minute))
			if (needsScan && scans != 1) || (!needsScan && scans != 0) {
				rt.Fatalf("%s %s: scans=%d want scan=%t", kind, dir, scans, needsScan)
			}
			if needsScan && fail {
				if !errors.Is(err, unreadable) {
					rt.Fatalf("%s %s: expected scan error, got %v", kind, dir, err)
				}
				return
			}
			if needsScan {
				ledger[key] = entry{skill, now}
			}
			want := ledger[key]
			if err != nil || !slices.Equal(got, []Skill{want.value}) || !at.Equal(want.scanned) {
				rt.Fatalf("%s %s: got %v at %v, %v; want %+v", kind, dir, got, at, err, want)
			}
		}
		for key := range 4 {
			read(key, false, false, key)
		}
		for i := range rapid.IntRange(1, 24).Draw(rt, "steps") {
			key := rapid.IntRange(0, 3).Draw(rt, "scope")
			now = now.Add(rapid.SampledFrom([]time.Duration{0, time.Second, time.Minute - time.Second, time.Minute}).Draw(rt, "advance"))
			read(key, rapid.Bool().Draw(rt, "refresh"), rapid.Bool().Draw(rt, "scanFails"), i+4)
		}
		for key := range 4 {
			read(key, false, false, key+100)
		}
	})
}
