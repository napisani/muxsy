package claude

import (
	"context"
	"path/filepath"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/skillfiles"
)

func (Program) Skills(ctx context.Context, env agents.SetupEnv, dir string) ([]agents.Skill, error) {
	var roots []string
	for _, project := range skillfiles.Locations(dir) {
		roots = append(roots, filepath.Join(project, ".claude", "skills"))
	}
	roots = append(roots, filepath.Join(env.Dir("CLAUDE_CONFIG_DIR", ".claude"), "skills"))
	files, err := skillfiles.Read(ctx, skillfiles.Roots{Dirs: roots})
	if err != nil {
		return nil, err
	}
	var skills []agents.Skill
	for _, file := range files {
		name := file.Name
		if name == "" {
			name = filepath.Base(filepath.Dir(file.Path))
		}
		if agents.ValidSkillName(name) && !file.Hidden {
			skills = append(skills, agents.Skill{Name: name, Description: file.Description, Insert: "/" + name})
		}
	}
	return skills, nil
}
