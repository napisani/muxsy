// Package repoconfig reads a repo's .muxsy.lua: how muxsy makes, sets up,
// lays out, merges and removes its worktrees. The file is code the repo
// supplies, so it is read only once the user has trusted its exact content,
// and then in a Lua state that can do nothing but compute its table.
package repoconfig

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/layout"
	"github.com/napisani/muxsy/internal/luavm"
)

// FileName is the repo file, at the root of the repo's main checkout.
const FileName = ".muxsy.lua"

// File is the table .muxsy.lua returns, as written.
type File struct {
	Name     string             `lua:"name,optional"`
	Worktree WorktreeSettings   `lua:"worktree,optional"`
	Files    Files              `lua:"files,optional"`
	Setup    Commands           `lua:"setup,optional"`
	Teardown Commands           `lua:"teardown,optional"`
	Merge    MergeSettings      `lua:"merge,optional"`
	Profiles map[string]Profile `lua:"profiles,optional"`
}

type WorktreeSettings struct {
	// Dir is where a worktree goes: {repo} is the main checkout, {repo_name}
	// its directory's name and {name} the worktree's.
	Dir string `lua:"dir,optional"`
	// Base is what a new line starts from: "auto" (the default line),
	// "current" (the main checkout's line) or a revision.
	Base string `lua:"base,optional"`
	// OnRemoveLine is what happens to the line when the worktree goes.
	OnRemoveLine LinePolicy `lua:"on_remove_line,optional,enum=keep|delete_merged|delete"`
}

// LinePolicy is what removing a worktree does to its line.
type LinePolicy string

const (
	Keep         LinePolicy = "keep"
	DeleteMerged LinePolicy = "delete_merged"
	Delete       LinePolicy = "delete"
)

// Files are copied or linked from the main checkout into a new worktree:
// paths the repo ignores, such as .env files, which a checkout lacks.
type Files struct {
	Copy    []string `lua:"copy,optional"`
	Symlink []string `lua:"symlink,optional"`
}

// ErrOutsideRepo is a file path that leaves the repo.
var ErrOutsideRepo = errors.New("is not a path within the repo")

func (f *Files) Validate() error {
	for _, path := range append(append([]string(nil), f.Copy...), f.Symlink...) {
		if path == "" || !layout.Within(path) {
			return fmt.Errorf("%q %w", path, ErrOutsideRepo)
		}
	}
	return nil
}

// Commands run in the worktree, in order, in the user's shell.
type Commands struct {
	Commands []string `lua:"commands,optional"`
}

type MergeSettings struct {
	Strategy Strategy `lua:"strategy,optional,enum=merge|rebase|squash"`
	// Into is "base", the line the worktree started from, or a line.
	Into string `lua:"into,optional"`
	// Commands are checks run in the worktree before merging.
	Commands    []string `lua:"commands,optional"`
	RemoveAfter Switch   `lua:"remove_after,optional"`
}

// Strategy is how a worktree's line goes into its target.
type Strategy string

const (
	MergeCommit Strategy = "merge"
	Rebase      Strategy = "rebase"
	Squash      Strategy = "squash"
)

// Profile varies a worktree: a review checkout may skip setup and files.
type Profile struct {
	Setup    Switch            `lua:"setup,optional"`
	Files    Switch            `lua:"files,optional"`
	Teardown Switch            `lua:"teardown,optional"`
	Category string            `lua:"category,optional"`
	Env      map[string]string `lua:"env,optional"`
}

// Switch is a boolean that may be left out, which takes its default.
type Switch struct {
	set, on bool
}

func (s *Switch) FromBool(on bool) { s.set, s.on = true, on }

// Or is the Switch, or fallback when it was left out.
func (s Switch) Or(fallback bool) bool {
	if s.set {
		return s.on
	}
	return fallback
}

// Shape declares the file's shape, for the generated Lua definitions.
var Shape = hook.NewSetting("muxsy_repo", func(file File) (File, error) { return file, nil })

// Callbacks are the functions the file may set as fields, which its data
// leaves out.
var Callbacks = []hook.Callback{layout.PrepareLayout}

// Config is a trusted file, decoded, with defaults applied.
type Config struct {
	File
	// source is the file, run again to call prepare_layout.
	source string
	path   string
}

// Defaults are what a file leaves out.
const (
	DefaultDir  = "{repo}__worktrees/{name}"
	DefaultBase = "current"
)

// Kind is where a repo's file stands.
type Kind string

const (
	Absent    Kind = "absent"
	Invalid   Kind = "invalid"
	Untrusted Kind = "untrusted"
	Trusted   Kind = "trusted"
)

// State is a repo's file: absent, or where it stands with what it holds.
type State struct {
	Kind Kind
	Path string
	Hash string
	// Content is the file as read, shown to the user before trusting it.
	Content string
	// Problem says why an Invalid file is.
	Problem string
	// Config is set for Trusted.
	Config *Config
}

// TrustLookup is the hash the user trusted for the file at path, if any.
type TrustLookup func(path string) (string, bool)

// Load reads the file of the repo whose main checkout is root: hashed, then
// checked against trust, and only then evaluated and decoded.
func Load(root string, trusted TrustLookup) State {
	path := filepath.Join(root, FileName)
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return State{Kind: Absent, Path: path}
	}
	if err != nil {
		return State{Kind: Invalid, Path: path, Problem: err.Error()}
	}
	state := State{Path: path, Hash: Hash(content), Content: string(content)}
	if hash, ok := trusted(path); !ok || hash != state.Hash {
		state.Kind = Untrusted
		return state
	}
	parsed, err := Parse(path, string(content))
	if err != nil {
		state.Kind, state.Problem = Invalid, err.Error()
		return state
	}
	state.Kind, state.Config = Trusted, parsed
	return state
}

// Hash is the trust key of a file's content.
func Hash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// Parse evaluates and decodes content, which must already be trusted.
func Parse(path, content string) (*Config, error) {
	script, err := luavm.Evaluate(FileName, content)
	if err != nil {
		return nil, err
	}
	defer script.Close()
	data, err := script.Data(Callbacks...)
	if err != nil {
		return nil, err
	}
	file, err := Shape.Decode(data)
	if err != nil {
		return nil, err
	}
	if file.Worktree.Dir == "" {
		file.Worktree.Dir = DefaultDir
	}
	if file.Worktree.Base == "" {
		file.Worktree.Base = DefaultBase
	}
	if file.Worktree.OnRemoveLine == "" {
		file.Worktree.OnRemoveLine = Keep
	}
	if file.Merge.Strategy == "" {
		file.Merge.Strategy = MergeCommit
	}
	if file.Merge.Into == "" {
		file.Merge.Into = "base"
	}
	return &Config{File: file, source: content, path: path}, nil
}

// Defaults is the Config of a repo without a file.
func Defaults() *Config {
	parsed, err := Parse("", "return {}")
	if err != nil {
		// PANICS: an empty table decodes by construction; a failure is a
		// mistake in this package, which every test finds.
		panic(err)
	}
	return parsed
}

// Layout answers the file's prepare_layout for ev; false when the file
// sets none or it returned nil.
func (c *Config) Layout(ev hook.Table) (hook.Value, bool, error) {
	if c.source == "" {
		return nil, false, nil
	}
	script, err := luavm.Evaluate(FileName, c.source)
	if err != nil {
		return nil, false, err
	}
	defer script.Close()
	return script.Call(layout.PrepareLayout, ev)
}

// HasLayout reports whether the file sets prepare_layout.
func (c *Config) HasLayout() bool {
	if c.source == "" {
		return false
	}
	script, err := luavm.Evaluate(FileName, c.source)
	if err != nil {
		return false
	}
	defer script.Close()
	return script.Has(layout.PrepareLayout)
}

// Profile is the named profile; an empty name is the default one.
func (c *Config) Profile(name string) (Profile, error) {
	if name == "" {
		return Profile{}, nil
	}
	profile, ok := c.Profiles[name]
	if !ok {
		return Profile{}, fmt.Errorf("%s has no profile %q", FileName, name)
	}
	return profile, nil
}
