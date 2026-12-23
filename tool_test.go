package main

import (
	"reflect"
	"strings"
	"testing"
)

// setToolCommand replaces one tool's binary; map entries aren't addressable.
func setToolCommand(cfg Config, tool, command string) {
	t := cfg.Tools[tool]
	t.Command = command
	cfg.Tools[tool] = t
}

// argvOf is the argument list a resolution launches with, no extra args.
func argvOf(cfg Config, res TokenResolution) []string {
	_, args := launchArgv(cfg, res, nil)
	return args
}

func TestDefaultConfigClaudeTool(t *testing.T) {
	cl, ok := defaultConfig().Tools["claude"]
	if !ok || cl.Name != "claude" || cl.Kind != kindClaude || !cl.Builtin ||
		cl.Prefix != "c" || cl.Command != "claude" || !cl.Enabled {
		t.Fatalf("claude tool = %+v", cl)
	}
	if got := strings.Join(sortedKeys(cl.Models), " "); got != "f h o s" {
		t.Errorf("claude letters = %q", got)
	}
}

func TestToolNamesClaudeFirst(t *testing.T) {
	cfg := Config{Tools: map[string]Tool{"pi": {}, "codex": {}, "claude": {}, "agy": {}}}
	if got := cfg.toolNames(); !reflect.DeepEqual(got, []string{"claude", "agy", "codex", "pi"}) {
		t.Errorf("toolNames = %v", got)
	}
}

func TestLaunchArgvClaude(t *testing.T) {
	cfg := testConfig()
	res, _, _ := resolveToken(cfg, "claude", "s3")
	if target, args := launchArgv(cfg, res, []string{"hi"}); target != "claude" ||
		!reflect.DeepEqual(args, []string{"--model", "sonnet", "--effort", "high", "hi"}) {
		t.Errorf("s3 = %q %v", target, args)
	}
	res, _, _ = resolveToken(cfg, "claude", "work")
	if target, args := launchArgv(cfg, res, nil); target != "claude-alt" || len(args) != 0 {
		t.Errorf("work = %q %v", target, args)
	}
}

func TestCloneToolIsDeep(t *testing.T) {
	orig := func() Tool {
		return Tool{
			Models:  map[string]ModelSpec{"o": {Model: "opus"}},
			Efforts: map[string]string{"1": "low"},
			Profiles: map[string]Profile{"p": {
				Flags: []string{"-p"}, Env: map[string]string{"A": "1"},
			}},
			ModelFlag:  []string{"--model"},
			EffortFlag: []string{"--effort"},
			Args:       []string{"run"},
		}
	}
	base := orig()
	c := cloneTool(base)
	c.Models["z"] = ModelSpec{Model: "zed"}
	c.Efforts["2"] = "medium"
	c.Profiles["p"].Flags[0] = "-q"
	c.Profiles["p"].Env["A"] = "2"
	c.Profiles["q"] = Profile{}
	c.ModelFlag[0] = "-m"
	c.EffortFlag[0] = "-e"
	c.Args[0] = "exec"
	if !reflect.DeepEqual(base, orig()) {
		t.Errorf("mutating the clone changed the original: %+v", base)
	}
}

func TestLadderFallsBackToShared(t *testing.T) {
	cfg := Config{
		Efforts: map[string]string{"1": "low"},
		Tools: map[string]Tool{
			"nil":   {},
			"empty": {Efforts: map[string]string{}},
			"own":   {Efforts: map[string]string{"6": "ultra"}},
		},
	}
	for _, name := range []string{"nil", "empty"} {
		if got := cfg.ladder(name); !reflect.DeepEqual(got, cfg.Efforts) {
			t.Errorf("ladder(%q) = %v, want the shared ladder", name, got)
		}
	}
	if got := cfg.ladder("own"); !reflect.DeepEqual(got, map[string]string{"6": "ultra"}) {
		t.Errorf("ladder(own) = %v", got)
	}
}

func TestApplyConfigDataDoesNotMutateTools(t *testing.T) {
	base := defaultConfig()
	if _, err := applyConfigData(base, "proj", []byte("[models]\nz = \"zed\"\n[profiles.p]\nmodel = \"x\"\n"), true); err != nil {
		t.Fatal(err)
	}
	if _, ok := base.Tools["claude"].Models["z"]; ok {
		t.Error("layering leaked a model letter into the base claude tool")
	}
	if _, ok := base.Tools["claude"].Profiles["p"]; ok {
		t.Error("layering leaked a profile into the base claude tool")
	}
}
