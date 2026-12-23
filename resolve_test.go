package main

import (
	"reflect"
	"strings"
	"testing"
)

func testConfig() Config {
	cfg := defaultConfig()
	cfg.Tools["claude"].Models["k"] = ModelSpec{Model: "kimi"} // opted out of effort digits
	cfg.Tools["claude"].Profiles["rev"] = Profile{
		Model: "opus", Effort: "high",
		Flags: []string{"--append-system-prompt", "Review code."},
	}
	cfg.Tools["claude"].Profiles["work"] = Profile{
		Env:     map[string]string{"ANTHROPIC_BASE_URL": "https://x"},
		Command: "claude-alt",
	}
	cfg.Tools["claude"].Profiles["o5"] = Profile{Model: "shadow"} // profile shadows grammar
	return cfg
}

func TestResolveToken(t *testing.T) {
	cfg := testConfig()
	cases := []struct {
		token     string
		wantFlags []string
		wantFound bool
		wantErr   string
	}{
		{"o", []string{"--model", "opus"}, true, ""},
		{"s3", []string{"--model", "sonnet", "--effort", "high"}, true, ""},
		{"f5", []string{"--model", "fable", "--effort", "max"}, true, ""},
		{"h", []string{"--model", "haiku"}, true, ""},
		{"h3", []string{"--model", "haiku", "--effort", "high"}, true, ""},
		{"k", []string{"--model", "kimi"}, true, ""},
		{"k3", nil, true, `efforts = false is set for "k" in [models]`},
		{"o5", []string{"--model", "shadow"}, true, ""}, // profile wins
		{"rev", []string{"--model", "opus", "--effort", "high", "--append-system-prompt", "Review code."}, true, ""},
		{"x", nil, false, ""},
		{"x5", nil, false, ""},
		{"o9", nil, false, ""}, // 9 not in ladder, "o9" not a model key
		{"", nil, false, ""},
		{"-c", nil, false, ""},
		{"fix this bug", nil, false, ""},
	}
	for _, c := range cases {
		t.Run(c.token, func(t *testing.T) {
			res, found, err := resolveToken(cfg, "claude", c.token)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if found != c.wantFound {
				t.Fatalf("found = %v, want %v", found, c.wantFound)
			}
			if found && !reflect.DeepEqual(argvOf(cfg, res), c.wantFlags) {
				t.Errorf("flags = %v, want %v", argvOf(cfg, res), c.wantFlags)
			}
		})
	}
}

func TestResolveTokenProfileCarriesEnvAndClaude(t *testing.T) {
	res, found, err := resolveToken(testConfig(), "claude", "work")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if res.Env["ANTHROPIC_BASE_URL"] != "https://x" || res.Command != "claude-alt" {
		t.Errorf("res = %+v", res)
	}
	if args := argvOf(testConfig(), res); len(args) != 0 {
		t.Errorf("flags = %v, want none", args)
	}
}

func TestResolveTokenCustomLadder(t *testing.T) {
	cfg := defaultConfig()
	cfg.Efforts = map[string]string{"7": "turbo"}
	res, found, err := resolveToken(cfg, "claude", "o7")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	want := []string{"--model", "opus", "--effort", "turbo"}
	if !reflect.DeepEqual(argvOf(cfg, res), want) {
		t.Errorf("flags = %v, want %v", argvOf(cfg, res), want)
	}
}

func TestOverlayEnv(t *testing.T) {
	base := []string{"HOME=/home/u", "ANTHROPIC_BASE_URL=old", "PATH=/bin"}
	got := overlayEnv(base, map[string]string{
		"ANTHROPIC_BASE_URL": "https://x",
		"NEW_VAR":            "1",
	})
	want := map[string]bool{
		"HOME=/home/u": true, "ANTHROPIC_BASE_URL=https://x": true,
		"PATH=/bin": true, "NEW_VAR=1": true,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for _, kv := range got {
		if !want[kv] {
			t.Errorf("unexpected entry %q in %v", kv, got)
		}
	}
}

func TestOverlayEnvNilOverlayReturnsBase(t *testing.T) {
	base := []string{"A=1"}
	if got := overlayEnv(base, nil); !reflect.DeepEqual(got, base) {
		t.Errorf("got %v", got)
	}
}

func TestBuildLaunch(t *testing.T) {
	cfg := testConfig()
	res, _, _ := resolveToken(cfg, "claude", "s3")
	l := buildLaunch(cfg, res, []string{"hello", "-c"})
	if l.Target != "claude" {
		t.Errorf("target = %q", l.Target)
	}
	want := []string{"--model", "sonnet", "--effort", "high", "hello", "-c"}
	if !reflect.DeepEqual(l.Args, want) {
		t.Errorf("args = %v, want %v", l.Args, want)
	}
}

func TestBuildLaunchTargetPrecedence(t *testing.T) {
	cfg := testConfig()
	setToolCommand(cfg, "claude", "ccr")
	if l := buildLaunch(cfg, TokenResolution{Tool: "claude"}, nil); l.Target != "ccr" {
		t.Errorf("global target = %q, want ccr", l.Target)
	}
	res, _, _ := resolveToken(cfg, "claude", "work")
	if l := buildLaunch(cfg, res, nil); l.Target != "claude-alt" {
		t.Errorf("profile target = %q, want claude-alt", l.Target)
	}
}

func TestBuildLaunchAppliesProfileEnv(t *testing.T) {
	t.Setenv("ANTHROPIC_BASE_URL", "old")
	res, _, _ := resolveToken(testConfig(), "claude", "work")
	l := buildLaunch(testConfig(), res, nil)
	found := false
	for _, kv := range l.Env {
		if kv == "ANTHROPIC_BASE_URL=https://x" {
			found = true
		}
		if kv == "ANTHROPIC_BASE_URL=old" {
			t.Error("stale env entry survived overlay")
		}
	}
	if !found {
		t.Errorf("overlay missing from %d env entries", len(l.Env))
	}
}

func TestUserFlagWins(t *testing.T) {
	cfg := testConfig()
	cfg.Tools["claude"].Profiles["pinned"] = Profile{Model: "opus", Flags: []string{"--model", "x"}}
	delete(cfg.Tools["claude"].Profiles, "o5") // testConfig shadows o5; these cases want the grammar's
	cases := []struct {
		token       string
		extra, want []string
	}{
		{"o5", []string{"--model", "sonnet"}, []string{"--effort", "max", "--model", "sonnet"}},
		{"o5", []string{"--model=sonnet", "hi"}, []string{"--effort", "max", "--model=sonnet", "hi"}},
		{"o5", []string{"--effort", "low"}, []string{"--model", "opus", "--effort", "low"}},
		{"o5", []string{"--effort=low", "--model", "x"}, []string{"--effort=low", "--model", "x"}},
		{"o5", []string{"explain --model"}, []string{"--model", "opus", "--effort", "max", "explain --model"}},
		{"o5", []string{"--", "--model", "x"}, []string{"--model", "opus", "--effort", "max", "--", "--model", "x"}},
		{"rev", []string{"--effort", "low"}, []string{"--model", "opus", "--append-system-prompt", "Review code.", "--effort", "low"}},
		{"pinned", nil, []string{"--model", "opus", "--model", "x"}}, // profile flags aren't scanned
	}
	for _, c := range cases {
		res, found, err := resolveToken(cfg, "claude", c.token)
		if err != nil || !found {
			t.Fatalf("%s: found=%v err=%v", c.token, found, err)
		}
		if _, args := launchArgv(cfg, res, c.extra); !reflect.DeepEqual(args, c.want) {
			t.Errorf("%s %q = %q, want %q", c.token, c.extra, args, c.want)
		}
	}
}

func TestResolveDigitOnly(t *testing.T) {
	cfg := defaultConfig()
	res, found, err := resolveToken(cfg, "claude", "4")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if res.Model != "" || res.Effort != "xhigh" {
		t.Errorf("res = %+v", res)
	}
	if got := argvOf(cfg, res); !reflect.DeepEqual(got, []string{"--effort", "xhigh"}) {
		t.Errorf("argv = %q", got)
	}
	if _, found, err := resolveToken(cfg, "claude", "9"); found || err != nil {
		t.Errorf("9: found=%v err=%v", found, err)
	}

	cl := cfg.Tools["claude"]
	cl.DefaultModel = "opus"
	cfg.Tools["claude"] = cl
	res, _, _ = resolveToken(cfg, "claude", "4")
	if got := argvOf(cfg, res); !reflect.DeepEqual(got, []string{"--model", "opus", "--effort", "xhigh"}) {
		t.Errorf("with default_model: argv = %q", got)
	}
}

func TestResolveOtherTools(t *testing.T) {
	cfg, err := loadConfig(writeConfig(t, `
[tools.codex]
default_model = "gpt-6.2-sol"
[tools.codex.models]
s = "gpt-6.2-sol"
o = { model = "gpt-5.5", efforts = false }
[tools.codex.profiles.rev]
model = "gpt-6.2-sol"
effort = "high"
flags = ["-s", "read-only"]
command = "codex-nightly"

[tools.agy.models]
n = "gemini-4-neon"

[tools.pi]
prefix = "p"
model_flag = "--model"
args = ["chat"]
[tools.pi.models]
o = "anthropic/claude-opus-5-5"
`))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		tool, token string
		extra       []string
		target      string // "" with no wantErr: not found
		args        []string
		wantErr     string
	}{
		{"codex", "s4", nil, "codex", []string{"-m", "gpt-6.2-sol", "-c", "model_reasoning_effort=xhigh"}, ""},
		{"codex", "4", nil, "codex", []string{"-m", "gpt-6.2-sol", "-c", "model_reasoning_effort=xhigh"}, ""},
		{"codex", "s4", []string{"-m", "other"}, "codex", []string{"-c", "model_reasoning_effort=xhigh", "-m", "other"}, ""},
		{"codex", "o3", nil, "", nil, `efforts = false is set for "o" in [tools.codex.models]`},
		{"codex", "rev", nil, "codex-nightly", []string{"-m", "gpt-6.2-sol", "-c", "model_reasoning_effort=high", "-s", "read-only"}, ""},
		{"agy", "n2", nil, "agy", []string{"--model", "gemini-4-neon", "--effort", "medium"}, ""},
		{"agy", "2", nil, "agy", []string{"--effort", "medium"}, ""},
		{"pi", "o", []string{"hi"}, "pi", []string{"chat", "--model", "anthropic/claude-opus-5-5", "hi"}, ""},
		{"pi", "o3", nil, "", nil, `tool "pi" takes no effort digits: it has no effort_flag`},
		{"pi", "3", nil, "", nil, ""},
	}
	for _, c := range cases {
		res, found, err := resolveToken(cfg, c.tool, c.token)
		switch {
		case c.wantErr != "":
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s %s: err = %v, want %q", c.tool, c.token, err, c.wantErr)
			}
		case c.target == "":
			if found || err != nil {
				t.Errorf("%s %s: found=%v err=%v, want not found", c.tool, c.token, found, err)
			}
		case err != nil || !found:
			t.Errorf("%s %s: found=%v err=%v", c.tool, c.token, found, err)
		default:
			if target, args := launchArgv(cfg, res, c.extra); target != c.target || !reflect.DeepEqual(args, c.args) {
				t.Errorf("%s %s %q = %s %q, want %s %q", c.tool, c.token, c.extra, target, args, c.target, c.args)
			}
		}
	}
}

// A user tool's -m matches as -m X and -m=X only. Joined, -mX looks like
// a single-dash long flag, and clau would drop its model over it.
func TestUserToolShortFlagIsNotMatchedJoined(t *testing.T) {
	cfg, err := loadConfig(writeConfig(t, `
[tools.pi]
prefix = "p"
model_flag = ["--model", "-m"]
effort_flag = ["--thinking", "-t"]
[tools.pi.models]
o = "opus-x"
`))
	if err != nil {
		t.Fatal(err)
	}
	res, _, err := resolveToken(cfg, "pi", "o3")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ extra, want []string }{
		{[]string{"-max-turns", "3"}, []string{"--model", "opus-x", "--thinking", "high", "-max-turns", "3"}},
		{[]string{"-trace"}, []string{"--model", "opus-x", "--thinking", "high", "-trace"}},
		{[]string{"-m", "x"}, []string{"--thinking", "high", "-m", "x"}},
		{[]string{"-m=x", "-t=low"}, []string{"-m=x", "-t=low"}},
	} {
		if _, args := launchArgv(cfg, res, c.extra); !reflect.DeepEqual(args, c.want) {
			t.Errorf("po3 %q = %q, want %q", c.extra, args, c.want)
		}
	}
}
