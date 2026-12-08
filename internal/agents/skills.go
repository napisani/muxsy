package agents

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Skill is a discoverable prompt command and the text to insert for it.
type Skill struct {
	Name, Description, Insert string
}

// SkillLister finds skills in dir using the host's agent configuration.
// It does not start an agent or run skills, hooks or extensions.
type SkillLister interface {
	Skills(ctx context.Context, env SetupEnv, dir string) ([]Skill, error)
}

var skillName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`)

// ValidSkillName excludes characters that cannot be inserted as one token.
func ValidSkillName(name string) bool { return skillName.MatchString(name) }

const (
	skillTTL         = time.Minute
	maxCachedScopes  = 64
	maxCatalogSkills = 512
)

// SkillCatalog keeps short-lived skill lists per agent and directory on one host.
type SkillCatalog struct {
	now    func() time.Time
	env    SetupEnv
	mu     sync.Mutex
	set    map[skillScope]skillListing
	active map[skillScope]uint64
	serial uint64
}

type skillScope struct {
	kind Kind
	dir  string
}

type skillListing struct {
	skills []Skill
	at     time.Time
}

// NewSkillCatalog uses the host's home and config-directory overrides.
func NewSkillCatalog(env SetupEnv, now func() time.Time) *SkillCatalog {
	return &SkillCatalog{
		env: env, now: now,
		set: make(map[skillScope]skillListing), active: make(map[skillScope]uint64),
	}
}

// List returns the first command for each insertion, in name order. A forced
// refresh bypasses the cache; failures are not cached.
func (c *SkillCatalog) List(ctx context.Context, kind Kind, lister SkillLister, dir string, refresh bool) ([]Skill, time.Time, error) {
	if c.env.Home == "" {
		return nil, time.Time{}, errors.New("the host's home directory is unknown")
	}
	scope := skillScope{kind: kind, dir: dir}
	c.mu.Lock()
	cached, found := c.set[scope]
	if !refresh && found && c.now().Sub(cached.at) < skillTTL {
		c.mu.Unlock()
		return slices.Clone(cached.skills), cached.at, nil
	}
	c.serial++
	serial := c.serial
	c.active[scope] = serial
	c.mu.Unlock()

	skills, err := lister.Skills(ctx, c.env, dir)
	var listed []Skill
	var at time.Time
	if err == nil {
		listed, at = orderedSkills(skills), c.now()
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	// An earlier scan can finish after a refresh; only the latest may publish.
	latest := c.active[scope] == serial
	if latest {
		delete(c.active, scope)
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	if !latest {
		return listed, at, nil
	}
	if len(c.set) >= maxCachedScopes {
		maps.DeleteFunc(c.set, func(_ skillScope, value skillListing) bool { return at.Sub(value.at) >= skillTTL })
		if len(c.set) >= maxCachedScopes {
			clear(c.set)
		}
	}
	c.set[scope] = skillListing{skills: listed, at: at}
	return slices.Clone(listed), at, nil
}

func orderedSkills(skills []Skill) []Skill {
	listed := make([]Skill, 0, min(len(skills), maxCatalogSkills))
	seen := make(map[string]bool)
	for _, skill := range skills {
		if seen[skill.Insert] {
			continue
		}
		seen[skill.Insert] = true
		listed = append(listed, skill)
		if len(listed) == maxCatalogSkills {
			break
		}
	}
	slices.SortFunc(listed, func(a, b Skill) int { return strings.Compare(a.Name, b.Name) })
	return listed
}
