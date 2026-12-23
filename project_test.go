package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDiscoverProjectFindsNearest(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	outer := filepath.Join(root, ".clau.toml")
	if err := os.WriteFile(outer, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := discoverProject(nested); got != outer {
		t.Errorf("discoverProject = %q, want %q", got, outer)
	}
	inner := filepath.Join(root, "a", ".clau.toml")
	if err := os.WriteFile(inner, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := discoverProject(nested); got != inner {
		t.Errorf("nearest must win: got %q, want %q", got, inner)
	}
}

func TestDiscoverProjectNone(t *testing.T) {
	if got := discoverProject(t.TempDir()); got != "" {
		t.Errorf("discoverProject = %q, want empty", got)
	}
}

func TestDiscoverProjectSkipsDirectory(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "sub")
	if err := os.MkdirAll(filepath.Join(nested, ".clau.toml"), 0o755); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(root, ".clau.toml")
	if err := os.WriteFile(real, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := discoverProject(nested); got != real {
		t.Errorf("a directory named .clau.toml must be skipped: got %q, want %q", got, real)
	}
}

func TestTrustPathXDG(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", filepath.Join("/tmp", "state"))
	want := filepath.Join("/tmp", "state", "clau", "trust.toml")
	if got := trustPath(); got != want {
		t.Errorf("trustPath = %q, want %q", got, want)
	}
}

func TestTrustRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "deep", "trust.toml")
	store := map[string]string{"/proj/.clau.toml": "abc123"}
	if err := saveTrust(p, store); err != nil {
		t.Fatal(err)
	}
	got, corrupt := loadTrust(p)
	if corrupt {
		t.Fatal("round-tripped store reported corrupt")
	}
	if got["/proj/.clau.toml"] != "abc123" {
		t.Errorf("store = %v", got)
	}
}

func TestLoadTrustMissingIsEmpty(t *testing.T) {
	store, corrupt := loadTrust(filepath.Join(t.TempDir(), "none.toml"))
	if corrupt || len(store) != 0 {
		t.Errorf("missing store: got %v corrupt=%v, want empty/false", store, corrupt)
	}
}

func TestLoadTrustCorrupt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "trust.toml")
	if err := os.WriteFile(p, []byte("[trusted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, corrupt := loadTrust(p)
	if !corrupt || len(store) != 0 {
		t.Errorf("corrupt store: got %v corrupt=%v, want empty/true", store, corrupt)
	}
}

func TestHashFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "5891b5b522d5df086d0ff0b110fbd9d21bb4fc7163af34d08286a2e846f6be03"
	got, err := hashFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("hashFile = %q, want %q", got, want)
	}
}

// projectFixture writes a global config, a project dir with .clau.toml,
// and points CLAU_CONFIG and XDG_STATE_HOME at per-test locations.
// It returns the project dir and the project file path.
func projectFixture(t *testing.T, globalTOML, projectTOML string) (string, string) {
	t.Helper()
	t.Setenv("CLAU_CONFIG", writeConfig(t, globalTOML))
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	proj := filepath.Join(dir, ".clau.toml")
	if err := os.WriteFile(proj, []byte(projectTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, proj
}

func trustNow(t *testing.T, proj string) {
	t.Helper()
	hash, err := hashFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	store, _ := loadTrust(trustPath())
	store[proj] = hash
	if err := saveTrust(trustPath(), store); err != nil {
		t.Fatal(err)
	}
}

func TestLoadEffectiveConfigTrustedApplies(t *testing.T) {
	dir, proj := projectFixture(t, "[profiles.rev]\nmodel = \"opus\"\n", "[profiles.rev]\nmodel = \"haiku\"\n")
	trustNow(t, proj)
	cfg, st, err := loadEffectiveConfig(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Trusted || !st.Applied || st.Path != proj {
		t.Errorf("status = %+v", st)
	}
	if cfg.Tools["claude"].Profiles["rev"].Model != "haiku" {
		t.Errorf("project layer not applied: %+v", cfg.Tools["claude"].Profiles["rev"])
	}
}

func TestLoadEffectiveConfigUntrustedEnforceErrors(t *testing.T) {
	dir, proj := projectFixture(t, "", "[profiles.rev]\nmodel = \"haiku\"\n")
	_, _, err := loadEffectiveConfig(dir, true)
	if err == nil {
		t.Fatal("expected error for untrusted project config")
	}
	if !strings.Contains(err.Error(), proj) || !strings.Contains(err.Error(), "not trusted") {
		t.Errorf("err = %v", err)
	}
}

func TestLoadEffectiveConfigUntrustedNoEnforce(t *testing.T) {
	dir, proj := projectFixture(t, "[profiles.rev]\nmodel = \"opus\"\n", "[profiles.rev]\nmodel = \"haiku\"\n")
	cfg, st, err := loadEffectiveConfig(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Path != proj || st.Trusted || st.Applied || st.Changed {
		t.Errorf("status = %+v", st)
	}
	if cfg.Tools["claude"].Profiles["rev"].Model != "opus" {
		t.Errorf("untrusted layer leaked into config: %+v", cfg.Tools["claude"].Profiles["rev"])
	}
}

func TestLoadEffectiveConfigChangedHash(t *testing.T) {
	dir, proj := projectFixture(t, "", "[profiles.rev]\nmodel = \"haiku\"\n")
	trustNow(t, proj)
	if err := os.WriteFile(proj, []byte("[profiles.rev]\nmodel = \"opus\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, st, err := loadEffectiveConfig(dir, true)
	if err == nil || !strings.Contains(err.Error(), "changed since it was trusted") {
		t.Errorf("err = %v", err)
	}
	if !st.Changed {
		t.Errorf("status = %+v", st)
	}
}

func TestLoadEffectiveConfigEnvSkips(t *testing.T) {
	dir, _ := projectFixture(t, "", "[profiles.rev]\nmodel = \"haiku\"\n")
	t.Setenv("CLAU_NO_PROJECT", "1")
	cfg, st, err := loadEffectiveConfig(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if st.Path != "" {
		t.Errorf("status = %+v, want no project", st)
	}
	if _, ok := cfg.Tools["claude"].Profiles["rev"]; ok {
		t.Error("project profile applied despite CLAU_NO_PROJECT")
	}
}

func TestLoadEffectiveConfigGlobalIsProjectFile(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, ".clau.toml")
	if err := os.WriteFile(proj, []byte("[profiles.rev]\nmodel = \"haiku\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAU_CONFIG", proj)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cfg, st, err := loadEffectiveConfig(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if st.Path != "" {
		t.Errorf("global file must not double-apply as project layer: %+v", st)
	}
	if cfg.Tools["claude"].Profiles["rev"].Model != "haiku" {
		t.Errorf("global config lost: %+v", cfg.Tools["claude"].Profiles)
	}
}

func TestLoadEffectiveConfigTrustedParseError(t *testing.T) {
	dir, proj := projectFixture(t, "", "[models\n")
	trustNow(t, proj)
	_, _, err := loadEffectiveConfig(dir, true)
	if err == nil || !strings.Contains(err.Error(), proj) {
		t.Errorf("err = %v, want parse error naming the project file", err)
	}
}

func TestProjectDeclarations(t *testing.T) {
	// [models] and [profiles] are aliases of [tools.claude.models] and
	// [tools.claude.profiles]; either spelling declares Claude's.
	for _, body := range []string{
		"[models]\ng = \"glm-5.2\"\n\n[profiles.deploy]\nflags = [\"-p\"]\n",
		"[tools.claude.models]\ng = \"glm-5.2\"\n\n[tools.claude.profiles.deploy]\nflags = [\"-p\"]\n",
	} {
		p := filepath.Join(t.TempDir(), ".clau.toml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		decl, err := projectDeclarations(p)
		if err != nil {
			t.Fatal(err)
		}
		claude := decl.Tools["claude"]
		models, profiles := claude.Models, claude.Profiles
		if !models["g"] || len(models) != 1 {
			t.Errorf("%q: models = %v", body, models)
		}
		if !profiles["deploy"] || len(profiles) != 1 {
			t.Errorf("%q: profiles = %v", body, profiles)
		}
		if decl.Efforts || claude.Efforts {
			t.Errorf("%q: no [efforts] table, but efforts reported as declared", body)
		}
	}
}

func TestProjectDeclarationsEfforts(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".clau.toml")
	if err := os.WriteFile(p, []byte("[efforts]\n6 = \"max\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	decl, err := projectDeclarations(p)
	if err != nil {
		t.Fatal(err)
	}
	if !decl.Efforts {
		t.Error("[efforts] table not reported as declared")
	}
	// An empty table is inert (applyConfigFile keeps the global ladder).
	if err := os.WriteFile(p, []byte("[efforts]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if decl, err = projectDeclarations(p); err != nil || decl.Efforts {
		t.Errorf("empty [efforts]: efforts=%v err=%v, want false nil", decl.Efforts, err)
	}
}

func TestProjectDeclarationsTools(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".clau.toml")
	body := `
[tools.codex.models]
s = "gpt-6.2-sol"
[tools.codex.efforts]
6 = "ultra"
[tools.codex.profiles.rev]
model = "gpt-6.2-sol"

[tools.kiro]
prefix = "k"
model_flag = "--model"
[tools.kiro.efforts]
`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	decl, err := projectDeclarations(p)
	if err != nil {
		t.Fatal(err)
	}
	want := projectDecl{Tools: map[string]toolDecl{
		"codex": {Models: map[string]bool{"s": true}, Profiles: map[string]bool{"rev": true}, Efforts: true},
		"kiro":  {Models: map[string]bool{}, Profiles: map[string]bool{}},
	}}
	if !reflect.DeepEqual(decl, want) {
		t.Errorf("decl = %+v\nwant   %+v", decl, want)
	}
}

func TestApplyProjectLayerTools(t *testing.T) {
	base, err := loadConfig(writeConfig(t, `
[tools.codex.models]
s = "gpt-6.2-sol"
[tools.codex.profiles.rev]
model = "gpt-6.2-sol"
flags = ["-s", "read-only"]

[tools.pi]
prefix = "p"
model_flag = "--model"
`))
	if err != nil {
		t.Fatal(err)
	}
	layered, err := applyConfigData(base, "proj", []byte(`
[tools.codex]
enabled = false
[tools.codex.models]
t = "gpt-6.1-terra"
[tools.codex.profiles.rev]
model = "other"
[tools.codex.efforts]
6 = "ultra"

[tools.agy]
model_flag = "--model-id"

[tools.kiro]
prefix = "k"
model_flag = "--model"
args = ["chat"]
`), true)
	if err != nil {
		t.Fatal(err)
	}
	codex := layered.Tools["codex"]
	if codex.Models["s"].Model != "gpt-6.2-sol" || codex.Models["t"].Model != "gpt-6.1-terra" {
		t.Errorf("codex models must merge per key, got %v", codex.Models)
	}
	if rev := codex.Profiles["rev"]; rev.Model != "other" || len(rev.Flags) != 0 {
		t.Errorf("project rev must replace global rev wholesale, got %+v", rev)
	}
	if got := layered.ladder("codex"); !reflect.DeepEqual(got, map[string]string{"6": "ultra"}) {
		t.Errorf("codex ladder = %v", got)
	}
	if got := layered.ladder("claude"); !reflect.DeepEqual(got, defaultConfig().Efforts) {
		t.Errorf("claude ladder = %v, want the shared five", got)
	}
	if codex.Enabled {
		t.Error("codex still enabled")
	}
	if got := layered.Tools["agy"].ModelFlag; !reflect.DeepEqual(got, []string{"--model-id"}) {
		t.Errorf("agy model_flag = %v", got)
	}
	kiro := layered.Tools["kiro"]
	if kiro.Prefix != "k" || kiro.Command != "kiro" || !kiro.Enabled ||
		!reflect.DeepEqual(kiro.ModelFlag, []string{"--model"}) || !reflect.DeepEqual(kiro.Args, []string{"chat"}) {
		t.Errorf("kiro = %+v", kiro)
	}
	if bc := base.Tools["codex"]; !bc.Enabled || len(bc.Models) != 1 || len(bc.Profiles["rev"].Flags) != 2 {
		t.Errorf("layering mutated the global codex tool: %+v", bc)
	}
	if _, ok := base.Tools["kiro"]; ok {
		t.Error("layering leaked a project tool into the global config")
	}

	for _, body := range []string{"[tools.codex]\nprefix = \"q\"\n", "[tools.pi]\nprefix = \"q\"\n"} {
		_, err := applyConfigData(base, "proj", []byte(body), true)
		if err == nil || !strings.Contains(err.Error(), "can't be set in a project file") {
			t.Errorf("%q: err = %v", body, err)
		}
	}
	if _, err := applyConfigData(base, "global", []byte("[tools.codex]\nprefix = \"q\"\n"), false); err != nil {
		t.Errorf("a global layer may set a prefix: %v", err)
	}

	off, err := applyConfigData(base, "global", []byte("[tools.codex]\nenabled = false\n"), false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = applyConfigData(off, "proj", []byte("[tools.grok]\nprefix = \"x\"\nmodel_flag = \"-m\"\n"), true)
	if err == nil || !strings.Contains(err.Error(), "global config gives it to codex") {
		t.Errorf("project tool on a disabled tool's prefix: err = %v", err)
	}
}
