package codex

import (
	"context"
	"path/filepath"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/skillfiles"
)

func (Program) Skills(ctx context.Context, env agents.SetupEnv, dir string) ([]agents.Skill, error) {
	var roots []string
	for _, project := range skillfiles.Locations(dir) {
		roots = append(roots, filepath.Join(project, ".agents", "skills"))
	}
	home := filepath.Join(env.Dir("CODEX_HOME", ".codex"), "skills")
	roots = append(roots, filepath.Join(env.Home, ".agents", "skills"), home, filepath.Join(home, ".system"))
	files, err := skillfiles.Read(ctx, skillfiles.Roots{Dirs: roots, Layout: skillfiles.Layout{Recursive: true}})
	if err != nil {
		return nil, err
	}
	var skills []agents.Skill
	for _, file := range files {
		if agents.ValidSkillName(file.Name) && file.Description != "" {
			skills = append(skills, agents.Skill{Name: file.Name, Description: file.Description, Insert: "$" + file.Name})
		}
	}
	return skills, nil
}
