package pi

import (
	"context"
	"path/filepath"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/skillfiles"
)

var (
	piSkillLayout     = skillfiles.Layout{Recursive: true, RootMarkdown: true}
	sharedSkillLayout = skillfiles.Layout{Recursive: true, NestedMarkdown: true}
)

func (Program) Skills(ctx context.Context, env agents.SetupEnv, dir string) ([]agents.Skill, error) {
	sharedRoots := make([]string, 0)
	for _, location := range skillfiles.Locations(dir) {
		sharedRoots = append(sharedRoots, filepath.Join(location, ".agents", "skills"))
	}
	files, err := skillfiles.Read(ctx,
		skillfiles.Roots{Dirs: []string{filepath.Join(dir, ".pi", "skills")}, Layout: piSkillLayout},
		skillfiles.Roots{Dirs: sharedRoots, Layout: sharedSkillLayout},
		skillfiles.Roots{Dirs: []string{filepath.Join(env.Dir("PI_CODING_AGENT_DIR", ".pi", "agent"), "skills")}, Layout: piSkillLayout},
		skillfiles.Roots{Dirs: []string{filepath.Join(env.Home, ".agents", "skills")}, Layout: sharedSkillLayout},
	)
	if err != nil {
		return nil, err
	}
	var skills []agents.Skill
	for _, file := range files {
		name := file.Name
		if name == "" {
			name = filepath.Base(filepath.Dir(file.Path))
		}
		if agents.ValidSkillName(name) && file.Description != "" {
			skills = append(skills, agents.Skill{Name: name, Description: file.Description, Insert: "/skill:" + name})
		}
	}
	return skills, nil
}
