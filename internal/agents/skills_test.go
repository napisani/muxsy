package agents

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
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
		{kind: "pi", dir: "/a", want: 1},
		{kind: "pi", dir: "/a", want: 1},
		{kind: "claude", dir: "/a", want: 2},
		{kind: "pi", dir: "/b", want: 3},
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
