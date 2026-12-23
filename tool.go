package main

import (
	"maps"
	"slices"
)

// toolKind selects how a tool's model and effort are passed to it.
type toolKind int

const (
	kindClaude toolKind = iota
	kindCodex
	kindFlag // flag-style: the agy preset and user tools
)

// Tool is one coding agent clau can launch, with its own shortcuts.
type Tool struct {
	Name         string // the [tools.<name>] key
	Kind         toolKind
	Prefix       string // one lowercase letter
	Command      string // binary to exec
	Enabled      bool
	OffInProject bool   // disabled by the project file, not the global config
	DefaultModel string // used by digit-only tokens
	Models       map[string]ModelSpec
	Efforts      map[string]string // empty: the shared ladder applies
	Profiles     map[string]Profile
	ModelFlag    []string // flag-style only
	EffortFlag   []string // flag-style only; empty: takes no effort
	Args         []string // flag-style only: leading args
}

// cloneTool returns a copy of t that shares no map or slice with it.
func cloneTool(t Tool) Tool {
	t.Models = cloneMap(t.Models)
	t.Efforts = cloneMap(t.Efforts)
	profiles := cloneMap(t.Profiles)
	for name, p := range profiles {
		p.Flags = slices.Clone(p.Flags)
		p.Env = maps.Clone(p.Env)
		profiles[name] = p
	}
	t.Profiles = profiles
	t.ModelFlag = slices.Clone(t.ModelFlag)
	t.EffortFlag = slices.Clone(t.EffortFlag)
	t.Args = slices.Clone(t.Args)
	return t
}

// toolNames lists the configured tools, "claude" first, then sorted.
func (c Config) toolNames() []string {
	names := sortedKeys(c.Tools)
	if i := slices.Index(names, "claude"); i > 0 {
		names = append([]string{"claude"}, slices.Delete(names, i, i+1)...)
	}
	return names
}

// ladder is the digit-to-effort table in force for tool: its own if it
// has one, else the shared ladder.
func (c Config) ladder(tool string) map[string]string {
	if own := c.Tools[tool].Efforts; len(own) > 0 {
		return own
	}
	return c.Efforts
}

// takesEffort is false only for a flag-style tool with no effort flag.
func (t Tool) takesEffort() bool {
	return t.Kind != kindFlag || len(t.EffortFlag) > 0
}
