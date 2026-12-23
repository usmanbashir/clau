package main

import (
	"os"
	"path/filepath"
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
	layered, err := applyConfigFile(base, project)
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
	if _, err := applyConfigFile(base, project); err != nil {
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
	got, err := applyConfigFile(base, filepath.Join(t.TempDir(), "absent.toml"))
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
	layered, err := applyConfigFile(base, project)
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
	layered, err := applyConfigFile(base, project)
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
	layered, err := applyConfigFile(base, project)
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
	cfg, err = applyConfigData(cfg, "proj", []byte("[profiles.gem]\nmodel = \"other\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Tools["claude"].Profiles["gem"].Extends; got != "" {
		t.Errorf("wholesale replace must reset Extends, got %q", got)
	}
	// A project profile extending a global base records it.
	cfg, err = applyConfigData(cfg, "proj2", []byte("[profiles.p2]\nextends = \"ollama\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Tools["claude"].Profiles["p2"].Extends; got != "ollama" {
		t.Errorf("project profile extending global base: Extends = %q", got)
	}
}
