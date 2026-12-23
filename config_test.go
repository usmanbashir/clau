package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaultConfig(t *testing.T) {
	cfg := defaultConfig()
	if cfg.Tools["claude"].Command != "claude" {
		t.Errorf("Claude = %q, want claude", cfg.Tools["claude"].Command)
	}
	if got := cfg.Tools["claude"].Models["o"]; got.Model != "opus" || !got.Efforts {
		t.Errorf("o = %+v, want opus/efforts", got)
	}
	if got := cfg.Tools["claude"].Models["h"]; got.Model != "haiku" || !got.Efforts {
		t.Errorf("h = %+v, want haiku/efforts", got)
	}
	if cfg.Efforts["5"] != "max" || cfg.Efforts["1"] != "low" {
		t.Errorf("ladder = %v", cfg.Efforts)
	}
	if len(cfg.Tools["claude"].Profiles) != 0 {
		t.Errorf("default profiles = %v, want none", cfg.Tools["claude"].Profiles)
	}
}

func TestLoadConfigMissingFileGivesDefaults(t *testing.T) {
	cfg, err := loadConfig(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tools["claude"].Models["s"].Model != "sonnet" {
		t.Errorf("defaults not applied: %+v", cfg.Tools["claude"].Models)
	}
}

func TestLoadConfigMergesModels(t *testing.T) {
	p := writeConfig(t, "[models]\ng = \"glm-5.2\"\no = \"claude-opus-4-8\"\n")
	cfg, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tools["claude"].Models["g"].Model != "glm-5.2" || !cfg.Tools["claude"].Models["g"].Efforts {
		t.Errorf("g = %+v", cfg.Tools["claude"].Models["g"])
	}
	if cfg.Tools["claude"].Models["o"].Model != "claude-opus-4-8" {
		t.Errorf("o not replaced: %+v", cfg.Tools["claude"].Models["o"])
	}
	if cfg.Tools["claude"].Models["s"].Model != "sonnet" {
		t.Errorf("s lost in merge: %+v", cfg.Tools["claude"].Models)
	}
}

func TestLoadConfigModelTableForm(t *testing.T) {
	p := writeConfig(t, "[models]\nk = { model = \"kimi\", efforts = false }\n")
	cfg, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Tools["claude"].Models["k"]; got.Model != "kimi" || got.Efforts {
		t.Errorf("k = %+v", got)
	}
}

func TestLoadConfigProfilesAndGlobals(t *testing.T) {
	p := writeConfig(t, `
claude = "ccr"
[profiles.rev]
model = "opus"
effort = "high"
flags = ["--append-system-prompt", "Review code."]
env = { ANTHROPIC_BASE_URL = "https://x" }
claude = "claude-alt"
`)
	cfg, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tools["claude"].Command != "ccr" {
		t.Errorf("Claude = %q", cfg.Tools["claude"].Command)
	}
	pr := cfg.Tools["claude"].Profiles["rev"]
	if pr.Model != "opus" || pr.Effort != "high" || pr.Command != "claude-alt" {
		t.Errorf("rev = %+v", pr)
	}
	if len(pr.Flags) != 2 || pr.Flags[0] != "--append-system-prompt" {
		t.Errorf("flags = %v", pr.Flags)
	}
	if pr.Env["ANTHROPIC_BASE_URL"] != "https://x" {
		t.Errorf("env = %v", pr.Env)
	}
}

func TestLoadConfigEffortsOverrideReplacesWholesale(t *testing.T) {
	p := writeConfig(t, "[efforts]\n1 = \"minimal\"\n2 = \"peak\"\n")
	cfg, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Efforts["1"] != "minimal" || cfg.Efforts["2"] != "peak" {
		t.Errorf("efforts = %v", cfg.Efforts)
	}
	if _, ok := cfg.Efforts["5"]; ok {
		t.Error("built-in ladder leaked through wholesale replace")
	}
}

func TestLoadConfigExtendsFlattens(t *testing.T) {
	p := writeConfig(t, `
[bases.ollama]
effort = "low"
flags = ["--bare", "--strict-mcp-config"]
env = { ANTHROPIC_BASE_URL = "http://ollama.lan:11434", ANTHROPIC_AUTH_TOKEN = "ollama" }

[profiles.q27]
extends = "ollama"
model = "qwen3.6:27b"
effort = "high"
flags = ["-p"]
env = { ANTHROPIC_AUTH_TOKEN = "other", ANTHROPIC_DEFAULT_HAIKU_MODEL = "qwen3.6:27b" }
`)
	cfg, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	q := cfg.Tools["claude"].Profiles["q27"]
	if q.Model != "qwen3.6:27b" {
		t.Errorf("model = %q", q.Model)
	}
	if q.Effort != "high" {
		t.Errorf("child effort must win, got %q", q.Effort)
	}
	want := "--bare --strict-mcp-config -p"
	if got := strings.Join(q.Flags, " "); got != want {
		t.Errorf("flags = %q, want %q (base first, child appended)", got, want)
	}
	if q.Env["ANTHROPIC_BASE_URL"] != "http://ollama.lan:11434" {
		t.Errorf("base env key lost: %v", q.Env)
	}
	if q.Env["ANTHROPIC_AUTH_TOKEN"] != "other" {
		t.Errorf("child env key must win per key: %v", q.Env)
	}
	if q.Env["ANTHROPIC_DEFAULT_HAIKU_MODEL"] != "qwen3.6:27b" {
		t.Errorf("child-only env key lost: %v", q.Env)
	}
}

func TestLoadConfigExtendsScalarFillIn(t *testing.T) {
	p := writeConfig(t, `
[profiles.child]
extends = "b"

[bases.b]
model = "gemma4:12b"
effort = "low"
claude = "claude-alt"
`)
	cfg, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	c := cfg.Tools["claude"].Profiles["child"]
	if c.Model != "gemma4:12b" || c.Effort != "low" || c.Command != "claude-alt" {
		t.Errorf("child = %+v, want base scalars filled in", c)
	}
}

func TestLoadConfigExtendsDoesNotMutateBase(t *testing.T) {
	p := writeConfig(t, `
[bases.b]
flags = ["--bare"]
env = { A = "1" }

[profiles.x]
extends = "b"
flags = ["-p"]
env = { A = "2", B = "3" }
`)
	cfg, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	b := cfg.Bases["b"]
	if len(b.Env) != 1 || b.Env["A"] != "1" || len(b.Flags) != 1 {
		t.Errorf("flatten mutated the stored base: %+v", b)
	}
}

func TestLoadConfigRejectsBadInput(t *testing.T) {
	cases := []struct{ name, body, wantErr string }{
		{"parse error", "[models\n", "config.toml"},
		{"bad model key", "[models]\nO5 = \"x\"\n", "model key"},
		{"empty table model", "[models]\nz = { efforts = false }\n", "model"},
		{"bad effort key", "[efforts]\n10 = \"ten\"\n", "effort key"},
		{"empty effort value", "[efforts]\n1 = \"\"\n", "effort"},
		{"bad profile name", "[profiles.Bad_Name]\nmodel = \"opus\"\n", "profile name"},
		{"bad base name", "[bases.Bad_Name]\nmodel = \"x\"\n", "base name"},
		{"extends inside base", "[bases.b]\nextends = \"other\"\n", "extends"},
		{"unknown top key", "clude = \"typo\"\n", "clude"},
		{"unknown model field", "[models]\nz = { model = \"x\", effrots = false }\n", "effrots"},
		{"unknown profile field", "[profiles.p]\nmodle = \"x\"\n", "modle"},
		{"empty extends", "[profiles.p]\nextends = \"\"\n", "empty extends"},
		{"unknown base", "[profiles.p]\nextends = \"nope\"\n", "unknown base"},
		{"extends a profile", "[profiles.rev]\nmodel = \"opus\"\n\n[profiles.p]\nextends = \"rev\"\n", "references [bases]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadConfig(writeConfig(t, c.body))
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("err = %v, want mention of %q", err, c.wantErr)
			}
		})
	}
}

func TestConfigPath(t *testing.T) {
	t.Setenv("CLAU_CONFIG", "/tmp/override.toml")
	if got := configPath(); got != "/tmp/override.toml" {
		t.Errorf("override: %q", got)
	}
	t.Setenv("CLAU_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	want := filepath.Join("/xdg", "clau", "config.toml")
	if got := configPath(); got != want {
		t.Errorf("xdg: %q, want %q", got, want)
	}
}

func TestApplyConfigFileLayersProject(t *testing.T) {
	global := writeConfig(t, `
[models]
g = "glm-5.2"

[profiles.rev]
model = "opus"
effort = "high"
flags = ["--append-system-prompt", "Review code."]

[profiles.work]
env = { ANTHROPIC_BASE_URL = "https://gw.example" }
`)
	base, err := loadConfig(global)
	if err != nil {
		t.Fatal(err)
	}
	project := writeConfig(t, `
claude = "claude-wrapper"

[models]
g = "glm-6.0"

[efforts]
1 = "minimal"

[profiles.rev]
model = "haiku"

[profiles.deploy]
flags = ["-p"]
`)
	layered, err := applyConfigFile(base, project, true)
	if err != nil {
		t.Fatal(err)
	}
	if layered.Tools["claude"].Command != "claude-wrapper" {
		t.Errorf("claude = %q, want claude-wrapper", layered.Tools["claude"].Command)
	}
	if layered.Tools["claude"].Models["g"].Model != "glm-6.0" {
		t.Errorf("g = %+v, want glm-6.0", layered.Tools["claude"].Models["g"])
	}
	if layered.Tools["claude"].Models["o"].Model != "opus" {
		t.Errorf("o lost in layering: %+v", layered.Tools["claude"].Models["o"])
	}
	rev := layered.Tools["claude"].Profiles["rev"]
	if rev.Model != "haiku" || rev.Effort != "" || len(rev.Flags) != 0 {
		t.Errorf("project rev must replace global rev wholesale, got %+v", rev)
	}
	if layered.Tools["claude"].Profiles["work"].Env["ANTHROPIC_BASE_URL"] != "https://gw.example" {
		t.Errorf("global-only profile lost: %+v", layered.Tools["claude"].Profiles["work"])
	}
	if _, ok := layered.Tools["claude"].Profiles["deploy"]; !ok {
		t.Error("project-only profile missing")
	}
	if layered.Efforts["1"] != "minimal" || layered.Efforts["5"] != "" {
		t.Errorf("non-empty project [efforts] must replace the whole ladder, got %v", layered.Efforts)
	}
}

func TestApplyConfigFileDoesNotMutateBase(t *testing.T) {
	base, err := loadConfig(writeConfig(t, "[profiles.rev]\nmodel = \"opus\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	project := writeConfig(t, "[models]\nz = \"zeta\"\n\n[profiles.rev]\nmodel = \"haiku\"\n")
	if _, err := applyConfigFile(base, project, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := base.Tools["claude"].Models["z"]; ok {
		t.Error("layering leaked a model key into the base config")
	}
	if base.Tools["claude"].Profiles["rev"].Model != "opus" {
		t.Errorf("layering mutated base profile: %+v", base.Tools["claude"].Profiles["rev"])
	}
}

func TestApplyConfigFileMissingFileIsNoop(t *testing.T) {
	base := defaultConfig()
	got, err := applyConfigFile(base, filepath.Join(t.TempDir(), "absent.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tools["claude"].Models["o"].Model != "opus" || len(got.Tools["claude"].Profiles) != 0 {
		t.Errorf("missing file must be a no-op, got %+v", got)
	}
}

func TestLoadConfigParsesBases(t *testing.T) {
	p := writeConfig(t, `
[bases.ollama]
flags = ["--bare", "--strict-mcp-config"]
env = { ANTHROPIC_BASE_URL = "http://ollama.lan:11434" }
`)
	cfg, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	b := cfg.Bases["ollama"]
	if len(b.Flags) != 2 || b.Flags[0] != "--bare" {
		t.Errorf("flags = %v", b.Flags)
	}
	if b.Env["ANTHROPIC_BASE_URL"] != "http://ollama.lan:11434" {
		t.Errorf("env = %v", b.Env)
	}
	if len(cfg.Tools["claude"].Profiles) != 0 {
		t.Errorf("bases must not create profiles: %v", cfg.Tools["claude"].Profiles)
	}
}

func TestApplyConfigFileReplacesBasesWholesale(t *testing.T) {
	base, err := loadConfig(writeConfig(t, `
[bases.ollama]
model = "gemma4:12b"
env = { ANTHROPIC_BASE_URL = "http://ollama.lan:11434" }
`))
	if err != nil {
		t.Fatal(err)
	}
	project := writeConfig(t, `
[bases.ollama]
env = { ANTHROPIC_BASE_URL = "http://team-gpu-box:11434" }
`)
	layered, err := applyConfigFile(base, project, true)
	if err != nil {
		t.Fatal(err)
	}
	b := layered.Bases["ollama"]
	if b.Env["ANTHROPIC_BASE_URL"] != "http://team-gpu-box:11434" {
		t.Errorf("env = %v", b.Env)
	}
	if b.Model != "" {
		t.Errorf("wholesale replace must drop model, got %q", b.Model)
	}
	if base.Bases["ollama"].Model != "gemma4:12b" {
		t.Errorf("layering mutated the base config: %+v", base.Bases["ollama"])
	}
}

func TestApplyConfigFileProfileExtendsGlobalBase(t *testing.T) {
	base, err := loadConfig(writeConfig(t, `
[bases.ollama]
env = { ANTHROPIC_BASE_URL = "http://ollama.lan:11434" }
`))
	if err != nil {
		t.Fatal(err)
	}
	project := writeConfig(t, `
[profiles.q27]
extends = "ollama"
model = "qwen3.6:27b"
`)
	layered, err := applyConfigFile(base, project, true)
	if err != nil {
		t.Fatal(err)
	}
	q := layered.Tools["claude"].Profiles["q27"]
	if q.Env["ANTHROPIC_BASE_URL"] != "http://ollama.lan:11434" {
		t.Errorf("project profile must flatten against the global base, got %+v", q)
	}
}

func TestApplyConfigFileBaseOverrideScopedToDeclaringFile(t *testing.T) {
	base, err := loadConfig(writeConfig(t, `
[bases.ollama]
env = { ANTHROPIC_BASE_URL = "http://ollama.lan:11434" }

[profiles.q27]
extends = "ollama"
model = "qwen3.6:27b"
`))
	if err != nil {
		t.Fatal(err)
	}
	project := writeConfig(t, `
[bases.ollama]
env = { ANTHROPIC_BASE_URL = "http://team-gpu-box:11434" }

[profiles.team]
extends = "ollama"
model = "qwen3.6:27b"
`)
	layered, err := applyConfigFile(base, project, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := layered.Tools["claude"].Profiles["q27"].Env["ANTHROPIC_BASE_URL"]; got != "http://ollama.lan:11434" {
		t.Errorf("global child rerouted by a project base override (early binding broken): %q", got)
	}
	if got := layered.Tools["claude"].Profiles["team"].Env["ANTHROPIC_BASE_URL"]; got != "http://team-gpu-box:11434" {
		t.Errorf("project child must see the project's base: %q", got)
	}
}

func TestLoadConfigRecordsExtendsProvenance(t *testing.T) {
	p := writeConfig(t, `
[bases.ollama]
flags = ["--bare"]

[profiles.gem]
extends = "ollama"
model = "gemma4:12b"

[profiles.solo]
model = "opus"
`)
	cfg, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Tools["claude"].Profiles["gem"].Extends; got != "ollama" {
		t.Errorf("gem.Extends = %q, want \"ollama\"", got)
	}
	if got := cfg.Tools["claude"].Profiles["solo"].Extends; got != "" {
		t.Errorf("solo.Extends = %q, want empty", got)
	}
	if got := cfg.Bases["ollama"].Extends; got != "" {
		t.Errorf("bases must never carry provenance, got %q", got)
	}
}

func TestLayeringResetsExtendsProvenance(t *testing.T) {
	global := writeConfig(t, `
[bases.ollama]
flags = ["--bare"]

[profiles.gem]
extends = "ollama"
model = "gemma4:12b"
`)
	cfg, err := loadConfig(global)
	if err != nil {
		t.Fatal(err)
	}
	// Project file replaces gem wholesale without extends: provenance clears.
	cfg, err = applyConfigData(cfg, "proj", []byte("[profiles.gem]\nmodel = \"other\"\n"), true)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Tools["claude"].Profiles["gem"].Extends; got != "" {
		t.Errorf("wholesale replace must reset Extends, got %q", got)
	}
	// A project profile extending a global base records it.
	cfg, err = applyConfigData(cfg, "proj2", []byte("[profiles.p2]\nextends = \"ollama\"\n"), true)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Tools["claude"].Profiles["p2"].Extends; got != "ollama" {
		t.Errorf("project profile extending global base: Extends = %q", got)
	}
}

func TestDefaultConfigBuiltinTools(t *testing.T) {
	cfg := defaultConfig()
	codex := cfg.Tools["codex"]
	if codex.Name != "codex" || codex.Kind != kindCodex ||
		codex.Prefix != "x" || codex.Command != "codex" || !codex.Enabled ||
		codex.ModelFlag != nil || codex.EffortFlag != nil || codex.Args != nil {
		t.Errorf("codex tool = %+v", codex)
	}
	agy := cfg.Tools["agy"]
	if agy.Name != "agy" || agy.Kind != kindFlag ||
		agy.Prefix != "a" || agy.Command != "agy" || !agy.Enabled ||
		!reflect.DeepEqual(agy.ModelFlag, []string{"--model"}) ||
		!reflect.DeepEqual(agy.EffortFlag, []string{"--effort"}) || agy.Args != nil {
		t.Errorf("agy tool = %+v", agy)
	}
	for _, tool := range []Tool{codex, agy} {
		if tool.Models == nil || len(tool.Models) != 0 || tool.Profiles == nil || len(tool.Profiles) != 0 {
			t.Errorf("%s: want empty letters and profiles, got %v %v", tool.Name, tool.Models, tool.Profiles)
		}
	}
}

func TestLoadConfigTools(t *testing.T) {
	cfg, err := loadConfig(writeConfig(t, `
[tools.codex]
default_model = "gpt-6.2-sol"
[tools.codex.models]
s = "gpt-6.2-sol"
o = { model = "gpt-5.5", efforts = false }
[tools.codex.efforts]
6 = "ultra"
[tools.codex.profiles.rev]
model = "gpt-6.2-sol"
effort = "high"
flags = ["-s", "read-only"]
command = "codex-nightly"

[tools.pi]
prefix = "p"
model_flag = ["--model", "-m"]
effort_flag = "--thinking"
args = ["chat"]
[tools.pi.models]
o = "anthropic/claude-opus-5-5"
`))
	if err != nil {
		t.Fatal(err)
	}
	codex := cfg.Tools["codex"]
	if codex.DefaultModel != "gpt-6.2-sol" {
		t.Errorf("codex default_model = %q", codex.DefaultModel)
	}
	wantModels := map[string]ModelSpec{
		"s": {Model: "gpt-6.2-sol", Efforts: true},
		"o": {Model: "gpt-5.5", Efforts: false},
	}
	if !reflect.DeepEqual(codex.Models, wantModels) {
		t.Errorf("codex models = %v, want %v", codex.Models, wantModels)
	}
	if !reflect.DeepEqual(codex.Efforts, map[string]string{"6": "ultra"}) {
		t.Errorf("codex efforts = %v", codex.Efforts)
	}
	wantRev := Profile{
		Model: "gpt-6.2-sol", Effort: "high",
		Flags: []string{"-s", "read-only"}, Command: "codex-nightly",
	}
	if got := codex.Profiles["rev"]; !reflect.DeepEqual(got, wantRev) {
		t.Errorf("codex rev = %+v, want %+v", got, wantRev)
	}

	pi, ok := cfg.Tools["pi"]
	if !ok || pi.Name != "pi" || pi.Kind != kindFlag ||
		pi.Prefix != "p" || pi.Command != "pi" || !pi.Enabled {
		t.Errorf("pi tool = %+v", pi)
	}
	if !reflect.DeepEqual(pi.ModelFlag, []string{"--model", "-m"}) ||
		!reflect.DeepEqual(pi.EffortFlag, []string{"--thinking"}) ||
		!reflect.DeepEqual(pi.Args, []string{"chat"}) {
		t.Errorf("pi flags = %v %v, args = %v", pi.ModelFlag, pi.EffortFlag, pi.Args)
	}
	if got := pi.Models["o"]; got != (ModelSpec{Model: "anthropic/claude-opus-5-5", Efforts: true}) {
		t.Errorf("pi o = %+v", got)
	}
	if !reflect.DeepEqual(cfg.Efforts, defaultConfig().Efforts) {
		t.Errorf("shared ladder = %v, want the default five", cfg.Efforts)
	}
}

func TestLoadConfigRejectsBadTools(t *testing.T) {
	cases := []struct{ name, body, wantErr string }{
		{"claude twice", "claude = \"a\"\n[tools.claude]\ncommand = \"b\"\n", "keep one"},
		{"empty claude twice", "claude = \"\"\n[tools.claude]\ncommand = \"b\"\n", "keep one"},
		{"models twice", "[models]\ng = \"x\"\n[tools.claude.models]\nh = \"y\"\n", "keep one"},
		{"profiles twice", "[profiles.a]\nmodel = \"x\"\n[tools.claude.profiles.b]\nmodel = \"y\"\n", "keep one"},
		{"claude and command", "[profiles.a]\nclaude = \"x\"\ncommand = \"y\"\n", "keep one"},
		{"base claude and command", "[bases.b]\nclaude = \"x\"\ncommand = \"y\"\n", "keep one"},
		{"claude in tool profile", "[tools.codex.profiles.a]\nclaude = \"x\"\n", "unknown key(s): [tools.codex.profiles.a.claude]"},
		{"codex flags", "[tools.codex]\nmodel_flag = \"-m\"\n", "codex is built in"},
		{"claude args", "[tools.claude]\nargs = []\n", "claude is built in"},
		{"no prefix", "[tools.pi]\nmodel_flag = \"--model\"\n", "need a prefix"},
		{"no model_flag", "[tools.pi]\nprefix = \"p\"\n", "need a model_flag"},
		{"long prefix", "[tools.codex]\nprefix = \"xx\"\n", "one lowercase letter"},
		{"upper prefix", "[tools.codex]\nprefix = \"X\"\n", "one lowercase letter"},
		{"prefix clash", "[tools.pi]\nprefix = \"x\"\nmodel_flag = \"--model\"\n", "used by both"},
		{"tool name", "[tools.Bad_Name]\nprefix = \"b\"\nmodel_flag = \"--m\"\n", "tool name"},
		{"flag type", "[tools.pi]\nprefix = \"p\"\nmodel_flag = 5\n", "string or an array"},
		{"flag entry type", "[tools.pi]\nprefix = \"p\"\nmodel_flag = [\"--model\", 5]\n", "string or an array"},
		{"flag empty", "[tools.pi]\nprefix = \"p\"\nmodel_flag = []\n", "model_flag is empty"},
		{"flag empty string", "[tools.pi]\nprefix = \"p\"\nmodel_flag = \"\"\n", "model_flag is empty"},
		{"flag empty entry", "[tools.pi]\nprefix = \"p\"\nmodel_flag = [\"--model\", \"\"]\n", "model_flag has an empty entry"},
		{"flag no dash", "[tools.pi]\nprefix = \"p\"\nmodel_flag = \"model\"\n", `start with "-"`},
		{"effort flag no dash", "[tools.agy]\neffort_flag = [\"--effort\", \"e\"]\n", `start with "-"`},
		{"empty default_model", "[tools.codex]\ndefault_model = \"\"\n", "empty default_model"},
		{"empty command", "[tools.codex]\ncommand = \"\"\n", "empty command"},
		{"unknown key", "[tools.codex]\ncomand = \"x\"\n", "comand"},
		{"model key", "[tools.codex.models]\nS = \"x\"\n", "model key"},
		{"effort key", "[tools.codex.efforts]\n10 = \"x\"\n", "effort key"},
		{"tool profile name", "[tools.codex.profiles.Bad_Name]\nmodel = \"x\"\n", "profile name"},
		{"tool profile extends a profile", "[tools.codex.profiles.rev]\nmodel = \"x\"\n[tools.codex.profiles.p]\nextends = \"rev\"\n", "references [bases]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadConfig(writeConfig(t, c.body))
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("err = %v, want mention of %q", err, c.wantErr)
			}
		})
	}
}

// A tool without an effort_flag would drop an effort at launch without a
// word, so a profile's effort (its own or its base's) or an efforts
// table on one is a load error, in any layer.
func TestLoadConfigRejectsEffortWithoutEffortFlag(t *testing.T) {
	const nef = "[tools.nef]\nprefix = \"n\"\nmodel_flag = \"--model\"\n"
	const profileErr = `tool "nef" takes no effort (no effort_flag); profile "r" sets effort "high"`
	for _, c := range []struct{ name, body, wantErr string }{
		{"own effort", nef + "[tools.nef.profiles.r]\neffort = \"high\"\n", profileErr},
		{"inherited effort", "[bases.b]\neffort = \"high\"\n" + nef + "[tools.nef.profiles.r]\nextends = \"b\"\n", profileErr},
		{"efforts table", nef + "[tools.nef.efforts]\n1 = \"low\"\n",
			`tool "nef" takes no effort (no effort_flag); remove [tools.nef.efforts]`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadConfig(writeConfig(t, c.body))
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("err = %v, want mention of %q", err, c.wantErr)
			}
		})
	}

	base, err := loadConfig(writeConfig(t, nef))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := applyConfigData(base, "proj", []byte("[tools.nef.profiles.r]\neffort = \"high\"\n"), true); err == nil || !strings.Contains(err.Error(), profileErr) {
		t.Errorf("project layer: err = %v, want mention of %q", err, profileErr)
	}

	for _, body := range []string{
		"[profiles.r]\neffort = \"high\"\n",
		"[tools.codex.efforts]\n6 = \"ultra\"\n[tools.codex.profiles.r]\neffort = \"high\"\n",
		"[tools.agy.efforts]\n6 = \"max\"\n[tools.agy.profiles.r]\neffort = \"high\"\n",
		nef + "effort_flag = \"--effort\"\n[tools.nef.efforts]\n1 = \"low\"\n[tools.nef.profiles.r]\neffort = \"high\"\n",
		nef + "[tools.nef.efforts]\n[tools.nef.profiles.r]\nmodel = \"m1\"\n",
	} {
		if _, err := loadConfig(writeConfig(t, body)); err != nil {
			t.Errorf("%q: %v", body, err)
		}
	}
}

func TestLoadConfigClaudeToolSpelling(t *testing.T) {
	tools, err := loadConfig(writeConfig(t, `
[tools.claude]
command = "ccr"
[tools.claude.models]
g = "glm"
[tools.claude.profiles.q]
command = "x"
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, profileKey := range []string{"claude", "command"} {
		top, err := loadConfig(writeConfig(t, `
claude = "ccr"
[models]
g = "glm"
[profiles.q]
`+profileKey+` = "x"
`))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(tools.Tools["claude"], top.Tools["claude"]) {
			t.Errorf("profile %s: [tools.claude] gives\n%+v\ntop-level gives\n%+v", profileKey, tools.Tools["claude"], top.Tools["claude"])
		}
	}
	if got := tools.Tools["claude"]; got.Command != "ccr" || got.Models["g"].Model != "glm" || got.Profiles["q"].Command != "x" {
		t.Errorf("claude tool = %+v", got)
	}
}

func TestLoadConfigEmptyClaudeStaysANoop(t *testing.T) {
	cfg, err := loadConfig(writeConfig(t, "claude = \"\"\n[profiles.q]\nclaude = \"\"\nmodel = \"opus\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Tools["claude"]; got.Command != "claude" || got.Profiles["q"].Command != "" {
		t.Errorf("claude tool = %+v", got)
	}
}

func TestDisabledToolFreesItsPrefix(t *testing.T) {
	cfg, err := loadConfig(writeConfig(t, `
[tools.codex]
enabled = false
[tools.grok]
prefix = "x"
model_flag = "-m"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tools["codex"].Enabled || cfg.Tools["grok"].Prefix != "x" || !cfg.Tools["grok"].Enabled {
		t.Errorf("codex = %+v, grok = %+v", cfg.Tools["codex"], cfg.Tools["grok"])
	}
}
