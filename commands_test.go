package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestTokensOf(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Models["k"] = ModelSpec{Model: "kimi"} // efforts=false: no k1..k5
	cfg.Tools["claude"].Profiles["rev"] = Profile{Model: "opus"}
	got := strings.Join(tokensOf(cfg, "claude"), " ")
	want := "1 2 3 4 5 f f1 f2 f3 f4 f5 h h1 h2 h3 h4 h5 k o o1 o2 o3 o4 o5 rev s s1 s2 s3 s4 s5"
	if got != want {
		t.Errorf("tokens = %q\nwant     %q", got, want)
	}
}

func TestTokensOfDedupesShadowingProfile(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["o5"] = Profile{Model: "shadow"}
	count := 0
	for _, tok := range tokensOf(cfg, "claude") {
		if tok == "o5" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("o5 appears %d times, want 1", count)
	}
}

func TestDoctorShadowWarningsSorted(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["s3"] = Profile{Model: "x"}
	cfg.Tools["claude"].Profiles["o5"] = Profile{Model: "y"}
	var shadows []string
	for _, f := range doctorFindings(cfg, nil, t.TempDir(), "/nonexistent/clau", runtime.GOOS) {
		if f.Level == "warn" && strings.Contains(f.Msg, "shadows grammar token") {
			shadows = append(shadows, f.Msg)
		}
	}
	if len(shadows) != 2 || !strings.Contains(shadows[0], `"o5"`) || !strings.Contains(shadows[1], `"s3"`) {
		t.Errorf("shadow warnings not sorted: %v", shadows)
	}
}

func TestDoctorFindings(t *testing.T) {
	cfg := defaultConfig()
	setToolCommand(cfg, "claude", "definitely-not-a-real-binary-xyz")
	cfg.Tools["claude"].Profiles["o5"] = Profile{Model: "shadow"}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	// An owned link makes the missing claude a FAIL rather than a WARN.
	if err := writeLink(runtime.GOOS, dir, "co5", "/nonexistent/clau"); err != nil {
		t.Fatal(err)
	}
	fs := doctorFindings(cfg, nil, dir, "/nonexistent/clau", runtime.GOOS)
	var fails, warns int
	var text strings.Builder
	for _, f := range fs {
		text.WriteString(f.Level + " " + f.Msg + "\n")
		switch f.Level {
		case "fail":
			fails++
		case "warn":
			warns++
		}
	}
	out := text.String()
	if fails == 0 || !strings.Contains(out, "definitely-not-a-real-binary-xyz") {
		t.Errorf("missing claude-not-found fail:\n%s", out)
	}
	if warns == 0 || !strings.Contains(out, "o5") {
		t.Errorf("missing profile-shadows-grammar warn:\n%s", out)
	}
}

// TestDoctorLinkDirThroughSymlink guards against a false "not on PATH"
// warning when PATH reaches the link dir by another name, like Fedora
// Atomic's /home → /var/home.
func TestDoctorLinkDirThroughSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test")
	}
	dir := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", alias)
	var got []string
	for _, f := range doctorFindings(defaultConfig(), nil, dir, "/nonexistent/clau", "linux") {
		if strings.HasPrefix(f.Msg, "link dir ") {
			got = append(got, f.Level+" "+f.Msg)
		}
	}
	if want := "ok link dir " + dir + " is on PATH"; len(got) != 1 || got[0] != want {
		t.Errorf("link dir findings = %q, want [%q]", got, want)
	}
}

// TestDoctorStaleLinksAcrossTools: each owned link is checked against
// the tool its prefix names.
func TestDoctorStaleLinksAcrossTools(t *testing.T) {
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, name := range []string{"c", "x", "xs4", "xq", "zq", "x4"} {
		if err := writeLink(runtime.GOOS, dir, name, clauPath); err != nil {
			t.Fatal(err)
		}
	}
	stale := func(cfg Config) map[string]string {
		got := map[string]string{}
		for _, f := range doctorFindings(cfg, nil, dir, clauPath, runtime.GOOS) {
			if rest, ok := strings.CutPrefix(f.Msg, "stale link "); ok {
				name, _, _ := strings.Cut(rest, " ")
				got[strings.TrimSuffix(name, ".cmd")] = f.Level + " " + f.Msg
			}
		}
		return got
	}

	cfg := defaultConfig()
	cfg.Tools["codex"].Models["s"] = ModelSpec{Model: "gpt-6.2-sol", Efforts: true}
	got := stale(cfg)
	for _, name := range []string{"c", "x", "xs4", "x4"} {
		if msg, ok := got[name]; ok {
			t.Errorf("%s reported stale: %s", name, msg)
		}
	}
	for name, want := range map[string]string{
		"xq": `(token "q" no longer resolves); run ` + "`clau link`",
		"zq": `(no tool uses the prefix "z"); run ` + "`clau link`",
	} {
		if msg := got[name]; !strings.HasPrefix(msg, "warn ") || !strings.Contains(msg, want) {
			t.Errorf("%s: finding = %q, want a warn containing %q", name, msg, want)
		}
	}

	codex := cfg.Tools["codex"]
	codex.Enabled = false
	cfg.Tools["codex"] = codex
	got = stale(cfg)
	for _, name := range []string{"x", "xs4", "x4", "xq"} {
		if msg := got[name]; !strings.HasPrefix(msg, "warn ") || !strings.Contains(msg, "(codex is disabled)") {
			t.Errorf("codex disabled: %s finding = %q, want a warn containing %q", name, msg, "(codex is disabled)")
		}
	}
	if msg, ok := got["c"]; ok {
		t.Errorf("c reported stale: %s", msg)
	}
}

func TestDoctorMissingToolWithoutLinksWarns(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	got := findingText(doctorFindings(defaultConfig(), nil, dir, "/nonexistent/clau", runtime.GOOS))
	if strings.Contains(got, "fail ") {
		t.Errorf("unexpected fail:\n%s", got)
	}
	for _, name := range []string{"claude", "codex", "agy"} {
		want := fmt.Sprintf("warn %s: exec target %q not found on PATH; set [tools.%s] enabled = false if you don't use it\n", name, name, name)
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestDoctorMissingToolWithLinksFails(t *testing.T) {
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	cfg := defaultConfig()
	cfg.Tools["codex"].Models["s"] = ModelSpec{Model: "gpt-6.2-sol", Efforts: true}
	// A profile with its own binary doesn't launch codex.
	cfg.Tools["codex"].Profiles["alt"] = Profile{Command: "codex-alt"}
	for _, name := range []string{"xs4", "xalt"} {
		if err := writeLink(runtime.GOOS, dir, name, clauPath); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		got := findingText(doctorFindings(cfg, nil, dir, clauPath, runtime.GOOS))
		if !strings.Contains(got, want+"\n") {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	check(`fail codex: exec target "codex" not found on PATH, and 1 linked command launches it`)
	if err := writeLink(runtime.GOOS, dir, "x", clauPath); err != nil {
		t.Fatal(err)
	}
	check(`fail codex: exec target "codex" not found on PATH, and 2 linked commands launch it`)
}

func TestDoctorDisabledTool(t *testing.T) {
	cfg := defaultConfig()
	codex := cfg.Tools["codex"]
	codex.Enabled = false
	cfg.Tools["codex"] = codex
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	got := findingText(doctorFindings(cfg, nil, dir, "/nonexistent/clau", runtime.GOOS))
	if !strings.Contains(got, "ok codex: disabled\n") {
		t.Errorf("missing disabled line:\n%s", got)
	}
}

// Shadow warnings name the tool, except for claude; a tool that takes no
// efforts has no digit tokens to shadow.
func TestDoctorShadowWarningsPerTool(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["o5"] = Profile{Model: "shadow"}
	cfg.Tools["codex"].Models["s"] = ModelSpec{Model: "gpt-6.2-sol", Efforts: true}
	cfg.Tools["codex"].Profiles["s4"] = Profile{Model: "shadow"}
	cfg.Tools["kiro"] = Tool{Name: "kiro", Kind: kindFlag, Prefix: "k", Command: "kiro", Enabled: true,
		ModelFlag: []string{"--model"}, Models: map[string]ModelSpec{"o": {Model: "m", Efforts: true}},
		Profiles: map[string]Profile{"o5": {}}}
	var got []string
	for _, f := range doctorFindings(cfg, nil, t.TempDir(), "/nonexistent/clau", runtime.GOOS) {
		if strings.Contains(f.Msg, "shadows grammar token") {
			got = append(got, f.Msg)
		}
	}
	want := []string{`profile "o5" shadows grammar token "o5"`, `codex profile "s4" shadows grammar token "s4"`}
	if !slices.Equal(got, want) {
		t.Errorf("shadow warnings = %q, want %q", got, want)
	}
}

func TestDoctorCollisionsOnlyForInstalledTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exec bit test")
	}
	cfg := defaultConfig()
	cfg.Tools["codex"].Models["s"] = ModelSpec{Model: "gpt-6.2-sol", Efforts: true}
	path := t.TempDir()
	t.Setenv("PATH", path)
	for _, name := range []string{"claude", "co5", "xs4"} {
		if err := os.WriteFile(filepath.Join(path, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := findingText(doctorFindings(cfg, nil, t.TempDir(), "/nonexistent/clau", runtime.GOOS))
	if !strings.Contains(got, "command co5 would collide") {
		t.Errorf("missing claude collision:\n%s", got)
	}
	if strings.Contains(got, "command xs4 would collide") {
		t.Errorf("collision reported for uninstalled codex:\n%s", got)
	}
}

// A profile with its own binary that isn't on PATH gets no command from
// `clau link`, so doctor says why. A disabled tool's profiles can't
// launch, so they get none.
func TestDoctorProfileCommandMissing(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["fork"] = Profile{Command: "claude-fork-not-here"}
	cfg.Tools["claude"].Profiles["here"] = Profile{Command: self}
	cfg.Tools["claude"].Profiles["plain"] = Profile{Model: "opus"}
	cfg.Tools["codex"].Profiles["gone"] = Profile{Command: "codex-gone"}
	codex := cfg.Tools["codex"]
	codex.Enabled = false
	cfg.Tools["codex"] = codex
	var got []string
	for _, f := range doctorFindings(cfg, nil, dir, "/nonexistent/clau", runtime.GOOS) {
		if strings.Contains(f.Msg, " profile ") {
			got = append(got, f.Level+" "+f.Msg)
		}
	}
	want := []string{`warn claude profile "fork": command "claude-fork-not-here" not found on PATH`}
	if !slices.Equal(got, want) {
		t.Errorf("profile findings = %q, want %q", got, want)
	}
}

func TestDoctorConfigError(t *testing.T) {
	fs := doctorFindings(Config{}, errors.New("boom at line 3"), t.TempDir(), "/x/clau", "linux")
	if len(fs) != 1 || fs[0].Level != "fail" || !strings.Contains(fs[0].Msg, "boom") {
		t.Errorf("findings = %+v", fs)
	}
}

func TestStarterConfigIsValidAndInert(t *testing.T) {
	texts := map[string]string{
		"static": starterText(nil, ""),
		"seeded": starterText(codexStarterLetters([]byte(codexCatalogFixture)), "codex debug models"),
	}
	want := defaultConfig()
	for name, text := range texts {
		cfg, err := loadConfig(writeConfig(t, text))
		if err != nil {
			t.Fatalf("%s starter config invalid: %v", name, err)
		}
		if len(cfg.Bases) != 0 {
			t.Errorf("%s starter config defines active bases: %v (examples must be commented out)", name, cfg.Bases)
		}
		if len(cfg.Tools) != len(want.Tools) {
			t.Errorf("%s starter config adds tools: %v", name, cfg.toolNames())
		}
		if !reflect.DeepEqual(cfg.Efforts, want.Efforts) {
			t.Errorf("%s starter config changed the effort ladder: %v", name, cfg.Efforts)
		}
		for tool, def := range want.Tools {
			if got := cfg.Tools[tool].Models; !reflect.DeepEqual(got, def.Models) {
				t.Errorf("%s starter config changed %s models: %+v", name, tool, got)
			}
			if got := cfg.Tools[tool].Profiles; !reflect.DeepEqual(got, def.Profiles) {
				t.Errorf("%s starter config changed %s profiles: %+v", name, tool, got)
			}
			got := cfg.Tools[tool]
			if got.Command != def.Command || got.Prefix != def.Prefix || got.Enabled != def.Enabled || got.DefaultModel != "" {
				t.Errorf("%s starter config changed %s settings: %+v", name, tool, got)
			}
		}
	}
}

func TestCodexStarterLetters(t *testing.T) {
	got := codexStarterLetters([]byte(codexCatalogFixture))
	want := []string{`#a = "gpt-6.3-astra"`, `#s = "gpt-6.2-sol"`, `#t = "gpt-6.1-terra"`, `#l = "gpt-6-luna"`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("letters = %q, want %q", got, want)
	}
	if got := codexStarterLetters([]byte("not json")); got != nil {
		t.Errorf("bad JSON = %q, want nil", got)
	}
}

func TestCodexStarterLettersSkipsTakenLetter(t *testing.T) {
	catalog := strings.Replace(codexCatalogFixture, `{"models":[`,
		`{"models":[{"slug":"gpt-6-sky","visibility":"list","priority":20},`, 1)
	var s []string
	for _, line := range codexStarterLetters([]byte(catalog)) {
		if strings.HasPrefix(line, "#s ") {
			s = append(s, line)
		}
	}
	if want := []string{`#s = "gpt-6.2-sol"`}; !reflect.DeepEqual(s, want) {
		t.Errorf("s lines = %q, want %q", s, want)
	}
}

func TestSeedCodexLetters(t *testing.T) {
	live := `{"models":[{"slug":"gpt-6-luna","visibility":"list","priority":1}]}`
	hidden := `{"models":[{"slug":"gpt-6-luna","visibility":"hide","priority":1}]}`
	bundled := `{"models":[{"slug":"gpt-6.2-sol","visibility":"list","priority":1}]}`
	cases := []struct {
		name       string
		outputs    map[string]string
		want       []string
		wantSource string
	}{
		{"live first", map[string]string{"codex debug models": live, "codex debug models --bundled": bundled},
			[]string{`#l = "gpt-6-luna"`}, "codex debug models"},
		{"live fails", map[string]string{"codex debug models --bundled": bundled},
			[]string{`#s = "gpt-6.2-sol"`}, "codex debug models --bundled"},
		{"live unparseable", map[string]string{"codex debug models": "nope", "codex debug models --bundled": bundled},
			[]string{`#s = "gpt-6.2-sol"`}, "codex debug models --bundled"},
		{"live lists nothing", map[string]string{"codex debug models": hidden, "codex debug models --bundled": bundled},
			[]string{`#s = "gpt-6.2-sol"`}, "codex debug models --bundled"},
		{"both fail", nil, nil, ""},
	}
	for _, c := range cases {
		var calls []string
		got, source := seedCodexLetters("codex", fakeRunner(c.outputs, &calls))
		if !reflect.DeepEqual(got, c.want) || source != c.wantSource {
			t.Errorf("%s: got %q from %q, want %q from %q", c.name, got, source, c.want, c.wantSource)
		}
	}
}

func TestStarterTextSeeds(t *testing.T) {
	seeded := starterText([]string{`#s = "gpt-6.2-sol"`}, "codex debug models --bundled")
	block := "\n[tools.codex.models]\n# From codex debug models --bundled:\n#s = \"gpt-6.2-sol\"\n"
	if !strings.Contains(seeded, block) {
		t.Errorf("seeded starter lacks %q:\n%s", block, seeded)
	}
	static := starterText(nil, "")
	for _, want := range []string{"\n[tools.codex.models]", "\n[tools.agy.models]", "#[tools.pi]"} {
		if !strings.Contains(static, want) {
			t.Errorf("static starter lacks %s", want)
		}
	}
	if strings.Contains(static, "# From codex") {
		t.Errorf("static starter claims to be seeded")
	}
}

func TestTokenSource(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["rev"] = Profile{Model: "opus"}
	cfg.Tools["claude"].Profiles["v2"] = Profile{Model: "opus"}   // global profile ending in a digit
	cfg.Tools["claude"].Profiles["g3"] = Profile{Model: "sonnet"} // global profile shaped like a project letter's grammar
	vc := viewContext{cfg: cfg, proj: projectDecl{Tools: map[string]toolDecl{
		"claude": {Models: map[string]bool{"g": true}, Profiles: map[string]bool{"rev": true}},
	}}}
	cases := map[string]string{
		"rev": "project", // declared profile, even if it shadows a global one
		"g":   "project", // project model letter
		"g5":  "project", // grammar token of a project model
		"g3":  "global",  // a profile beats the grammar, and this one is not the project's
		"v2":  "global",
		"o5":  "global",
		"s":   "global",
	}
	for token, want := range cases {
		if got := vc.tokenSource("claude", token); got != want {
			t.Errorf("tokenSource(%q) = %q, want %q", token, got, want)
		}
	}
	if got := (viewContext{cfg: cfg}).tokenSource("claude", "rev"); got != "global" {
		t.Errorf("nil maps must mean global, got %q", got)
	}

	// A project [efforts] replaces the whole ladder, so every digit token
	// is project-sourced then, even a digit the global ladder also had;
	// bare letters and global profiles keep their own provenance.
	vc.proj.Efforts = true
	ladder := map[string]string{
		"o6":  "project",
		"o5":  "project", // remapped, not inherited
		"g5":  "project",
		"g3":  "global",
		"v2":  "global",
		"o":   "global",
		"s":   "global",
		"g":   "project",
		"rev": "project",
	}
	for token, want := range ladder {
		if got := vc.tokenSource("claude", token); got != want {
			t.Errorf("tokenSource(%q, efforts) = %q, want %q", token, got, want)
		}
	}
}

func TestTokenSourceAcrossTools(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["codex"].Models["s"] = ModelSpec{Model: "gpt-6.2-sol", Efforts: true}
	vc := viewContext{cfg: cfg, proj: projectDecl{Tools: map[string]toolDecl{
		"codex": {Models: map[string]bool{"s": true}},
	}}}
	for _, c := range []struct{ tool, token, want string }{
		{"codex", "s", "project"},
		{"codex", "s4", "project"},
		{"codex", "4", "global"},
		{"claude", "s", "global"},
		{"claude", "s4", "global"},
	} {
		if got := vc.tokenSource(c.tool, c.token); got != c.want {
			t.Errorf("tokenSource(%q, %q) = %q, want %q", c.tool, c.token, got, c.want)
		}
	}

	// The top-level project [efforts] is every tool's ladder, unless a
	// tool has a ladder of its own.
	vc.proj.Efforts = true
	if got := vc.tokenSource("codex", "4"); got != "project" {
		t.Errorf("x4 under a project [efforts] = %q, want project", got)
	}
	codex := cfg.Tools["codex"]
	codex.Efforts = map[string]string{"1": "low", "4": "xhigh"}
	vc.cfg.Tools = cloneMap(cfg.Tools)
	vc.cfg.Tools["codex"] = codex
	if got := vc.tokenSource("codex", "4"); got != "global" {
		t.Errorf("x4 with codex's own global ladder = %q, want global", got)
	}
	if got := vc.tokenSource("claude", "4"); got != "project" {
		t.Errorf("c4 under a project [efforts] = %q, want project", got)
	}
	vc.proj.Tools["codex"] = toolDecl{Efforts: true}
	if got := vc.tokenSource("codex", "4"); got != "project" {
		t.Errorf("x4 with a project [tools.codex.efforts] = %q, want project", got)
	}

	// Every token of a tool only the project defines is the project's.
	vc.projTools = map[string]bool{"kiro": true}
	if got := vc.tokenSource("kiro", "o"); got != "project" {
		t.Errorf("project-only tool token = %q, want project", got)
	}
}

func TestProjectFindings(t *testing.T) {
	present := filepath.Join(t.TempDir(), ".clau.toml")
	if err := os.WriteFile(present, []byte("[profiles.d]\nflags=[\"-p\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "gone", ".clau.toml")
	cases := []struct {
		name string
		st   ProjectStatus
		want string
	}{
		{"none", ProjectStatus{}, "no project config"},
		{"applied", ProjectStatus{Path: present, Trusted: true, Applied: true}, "trusted and applied"},
		{"untrusted", ProjectStatus{Path: present}, "not trusted"},
		{"changed", ProjectStatus{Path: present, Changed: true}, "changed since"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fs := projectFindings(c.st, map[string]string{missing: "x"}, true)
			var text strings.Builder
			for _, f := range fs {
				text.WriteString(f.Level + " " + f.Msg + "\n")
			}
			out := text.String()
			if !strings.Contains(out, c.want) {
				t.Errorf("missing %q in:\n%s", c.want, out)
			}
			if !strings.Contains(out, "unreadable") {
				t.Errorf("missing corrupt-store warn in:\n%s", out)
			}
			if !strings.Contains(out, missing) {
				t.Errorf("missing stale-entry warn in:\n%s", out)
			}
			for _, f := range fs {
				if f.Level == "fail" {
					t.Errorf("project findings must never fail: %s", f.Msg)
				}
			}
		})
	}
}

func TestProjectFindingsListsDeclarations(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".clau.toml")
	if err := os.WriteFile(p, []byte("[models]\ng = \"glm-5.2\"\n\n[profiles.deploy]\nflags=[\"-p\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, f := range projectFindings(ProjectStatus{Path: p, Trusted: true, Applied: true}, nil, false) {
		text.WriteString(f.Msg + "\n")
	}
	out := text.String()
	if !strings.Contains(out, "deploy") || !strings.Contains(out, "g") {
		t.Errorf("declarations not reported:\n%s", out)
	}
}

// Both spellings of Claude's tables read the same; other tools' tables
// follow them.
func TestProjectFindingsDeclarationSpellings(t *testing.T) {
	const claudeWant = "ok project layer defines models: g, k; profiles: deploy"
	for _, c := range []struct{ body, want string }{
		{"[models]\ng = \"glm-5.2\"\nk = \"kimi\"\n\n[profiles.deploy]\nflags=[\"-p\"]\n", claudeWant},
		{"[tools.claude.models]\ng = \"glm-5.2\"\nk = \"kimi\"\n\n[tools.claude.profiles.deploy]\nflags=[\"-p\"]\n" +
			"[tools.codex.models]\ns = \"gpt-6.2-sol\"\n", claudeWant + "; codex models: s"},
	} {
		p := filepath.Join(t.TempDir(), ".clau.toml")
		if err := os.WriteFile(p, []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range projectFindings(ProjectStatus{Path: p, Trusted: true, Applied: true}, nil, false) {
			if strings.HasPrefix(f.Msg, "project layer defines") {
				got = append(got, f.Level+" "+f.Msg)
			}
		}
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%q: findings = %q, want [%q]", c.body, got, c.want)
		}
	}
}

func TestProjectFindingsPerToolDeclarations(t *testing.T) {
	t.Setenv("CLAU_CONFIG", filepath.Join(t.TempDir(), "none.toml"))
	p := filepath.Join(t.TempDir(), ".clau.toml")
	body := "[models]\ng = \"glm-5.2\"\n[tools.codex.models]\ns = \"gpt-6.2-sol\"\n[tools.codex.profiles.rev]\n" +
		"[tools.kiro]\nprefix = \"k\"\nmodel_flag = \"--model\"\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got := findingText(projectFindings(ProjectStatus{Path: p, Trusted: true, Applied: true}, nil, false))
	want := "ok project layer defines models: g; codex models: s; codex profiles: rev; tools: kiro\n"
	if !strings.Contains(got, want) {
		t.Errorf("missing %q in:\n%s", want, got)
	}
}

func TestEffortsLegend(t *testing.T) {
	cases := []struct {
		name    string
		efforts map[string]string
		want    string
	}{
		{"default ladder", defaultConfig().Efforts,
			"letter alone = model, +digit 1-5 = effort low..max"},
		{"custom contiguous", map[string]string{"1": "minimal", "2": "peak"},
			"letter alone = model, +digit 1-2 = effort minimal..peak"},
		{"non-contiguous", map[string]string{"1": "low", "3": "high", "7": "max"},
			"letter alone = model, +digit 1,3,7 = effort low..max"},
		{"single digit", map[string]string{"3": "high"},
			"letter alone = model, +digit 3 = effort high"},
		{"empty", map[string]string{}, "letter alone = model"},
	}
	for _, c := range cases {
		if got := effortsLegend(c.efforts); got != c.want {
			t.Errorf("%s: legend = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDigitSpan(t *testing.T) {
	if got := digitSpan([]string{"1", "2", "3"}); got != "1-3" {
		t.Errorf("contiguous span = %q", got)
	}
	if got := digitSpan([]string{"1", "3"}); got != "1,3" {
		t.Errorf("gapped span = %q", got)
	}
	if got := digitSpan([]string{"4"}); got != "4" {
		t.Errorf("single span = %q", got)
	}
}

func TestRowBadges(t *testing.T) {
	pal := palette{} // plain: rules readable as bytes
	cases := []struct {
		name                      string
		project, linkable, linked bool
		want                      string
	}{
		{"linked global", false, true, true, ""},
		{"unlinked global", false, true, false, "not linked — run clau link"},
		{"orphaned link", false, false, true, ""}, // linked, but no longer in the global set
		{"project linked", true, true, true, "project"},
		{"project unlinked global", true, true, false, "project · not linked — run clau link"},
		{"project orphaned link", true, false, true, "project"},
		{"project only unlinked", true, false, false, "project · c gma"},
		{"unlinkable unlinked", false, false, false, "c gma"},
	}
	for _, c := range cases {
		if got := rowBadges("c gma", c.project, c.linkable, c.linked, pal); got != c.want {
			t.Errorf("%s: badges = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestProfileCell(t *testing.T) {
	pal := palette{}
	if got := profileCell(Profile{Model: "opus"}, pal); got != "opus" {
		t.Errorf("model cell = %q", got)
	}
	if got := profileCell(Profile{Model: "opus", Effort: "high"}, pal); got != "opus (high)" {
		t.Errorf("effort-pinned cell = %q", got)
	}
	if got := profileCell(Profile{Env: map[string]string{"A": "1"}}, pal); got != "(env/flags)" {
		t.Errorf("model-less cell = %q", got)
	}
}

func TestFamilyStates(t *testing.T) {
	cfg := defaultConfig()
	dir := t.TempDir()
	clauPath := "/nonexistent/clau"
	vc := viewContext{cfg: cfg, dir: dir, clauPath: clauPath, goos: "linux",
		globalCmds: map[string]bool{}}
	for _, tok := range tokensOf(cfg, "claude") {
		vc.globalCmds["c"+tok] = true
	}

	// Nothing linked yet: linkable but not linked.
	linkable, linked := familyStates("claude", "o", vc)
	if !linkable || linked {
		t.Errorf("unlinked family: linkable=%v linked=%v, want true false", linkable, linked)
	}

	// Link the whole o family: co, co1..co5.
	for _, tok := range []string{"o", "o1", "o2", "o3", "o4", "o5"} {
		if err := os.Symlink(clauPath, filepath.Join(dir, "c"+tok)); err != nil {
			t.Fatal(err)
		}
	}
	linkable, linked = familyStates("claude", "o", vc)
	if !linkable || !linked {
		t.Errorf("linked family: linkable=%v linked=%v, want true true", linkable, linked)
	}

	// A letter without effort digits is a family of one.
	cfg.Tools["claude"].Models["k"] = ModelSpec{Model: "kimi"}
	vc.globalCmds["ck"] = true
	linkable, linked = familyStates("claude", "k", vc)
	if !linkable || linked {
		t.Errorf("unlinked k: linkable=%v linked=%v, want true false", linkable, linked)
	}
	if err := os.Symlink(clauPath, filepath.Join(dir, "ck")); err != nil {
		t.Fatal(err)
	}
	linkable, linked = familyStates("claude", "k", vc)
	if !linkable || !linked {
		t.Errorf("linked k: linkable=%v linked=%v, want true true", linkable, linked)
	}

	// Links that are no longer in the global set (a project-declared
	// letter, or orphans) are not linkable, but still count as linked:
	// the badge then shows nothing extra.
	vc2 := vc
	vc2.globalCmds = map[string]bool{}
	linkable, linked = familyStates("claude", "o", vc2)
	if linkable || !linked {
		t.Errorf("orphaned family: linkable=%v linked=%v, want false true", linkable, linked)
	}

	// A project [efforts] ladder replaces the effective digits, but the
	// family clau link manages is still co, co1..co5: all present means
	// nothing to warn about, and a missing one is still a warning.
	vc3 := vc
	vc3.cfg.Efforts = map[string]string{"6": "max"}
	linkable, linked = familyStates("claude", "o", vc3)
	if !linkable || !linked {
		t.Errorf("project ladder, global family linked: linkable=%v linked=%v, want true true", linkable, linked)
	}
	if err := os.Remove(filepath.Join(dir, "co5")); err != nil {
		t.Fatal(err)
	}
	linkable, linked = familyStates("claude", "o", vc3)
	if !linkable || linked {
		t.Errorf("project ladder, co5 missing: linkable=%v linked=%v, want true false", linkable, linked)
	}
}

// A profile named like a grammar token owns its command (it wins
// resolution), so a missing one warns on the profile row only, whether
// the name shadows a ladder digit (o5) or sits outside the ladder (o7).
func TestFamilyStatesSkipsProfiles(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["o5"] = Profile{Model: "opus"}
	cfg.Tools["claude"].Profiles["o7"] = Profile{Model: "opus"}
	vc := plainListVC(t, cfg)
	for _, tok := range []string{"o", "o1", "o2", "o3", "o4"} {
		if err := os.Symlink(vc.clauPath, filepath.Join(vc.dir, "c"+tok)); err != nil {
			t.Fatal(err)
		}
	}
	linkable, linked := familyStates("claude", "o", vc)
	if !linkable || !linked {
		t.Errorf("o family with co5/co7 owned by profiles: linkable=%v linked=%v, want true true", linkable, linked)
	}
	lines := listView(vc)
	if l := lineWith(t, lines, "  o    opus"); strings.Contains(l, "not linked") {
		t.Errorf("model row warns about a profile's command: %q", l)
	}
	for _, name := range []string{"o5", "o7"} {
		if l := lineWith(t, lines, "  "+name+"  opus"); !strings.Contains(l, "not linked — run clau link") {
			t.Errorf("%s profile row must warn: %q", name, l)
		}
	}
}

// plainListVC builds a no-color viewContext over cfg with nothing linked.
func plainListVC(t *testing.T, cfg Config) viewContext {
	t.Helper()
	vc := viewContext{cfg: cfg, dir: t.TempDir(), clauPath: "/nonexistent/clau",
		goos: "linux", globalCmds: map[string]bool{}, globalPath: "/g/config.toml",
		installed: map[string]bool{"claude": true}}
	for _, tok := range tokensOf(cfg, "claude") {
		vc.globalCmds["c"+tok] = true
	}
	return vc
}

func lineWith(t *testing.T, lines []string, sub string) string {
	t.Helper()
	for _, l := range lines {
		if strings.Contains(l, sub) {
			return l
		}
	}
	t.Fatalf("no line contains %q in:\n%s", sub, strings.Join(lines, "\n"))
	return ""
}

func lineIndex(lines []string, sub string) int {
	for i, l := range lines {
		if strings.Contains(l, sub) {
			return i
		}
	}
	return -1
}

func TestRenderSectionAlignment(t *testing.T) {
	rows := []listRowV{
		{token: "g12", cell: "gemma4:12b"},
		{token: "qw35f", cell: "q", badges: "B"},
	}
	lines := renderSection("H", rows, palette{})
	want := []string{
		"H",
		"  g12    gemma4:12b",
		"  qw35f  q            B",
	}
	for i, w := range want {
		if lines[i] != w {
			t.Errorf("line %d = %q, want %q", i, lines[i], w)
		}
	}
}

func TestListViewSectionsAndOrder(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Models["k"] = ModelSpec{Model: "kimi"} // opted out of effort digits
	cfg.Bases["ollama"] = Profile{Flags: []string{"--bare"}}
	cfg.Tools["claude"].Profiles["gem"] = Profile{Model: "gemma4:12b", Extends: "ollama"}
	cfg.Tools["claude"].Profiles["work"] = Profile{Env: map[string]string{"A": "1"}}
	lines := listView(plainListVC(t, cfg))

	models := lineIndex(lines, "MODELS")
	ollama := lineIndex(lines, "OLLAMA  base")
	profiles := lineIndex(lines, "PROFILES")
	footer := lineIndex(lines, "details: clau show <prefix><token>")
	if models == -1 || !(models < ollama && ollama < profiles && profiles < footer) {
		t.Fatalf("section order wrong (MODELS=%d OLLAMA=%d PROFILES=%d footer=%d):\n%s",
			models, ollama, profiles, footer, strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[models], "letter alone = model, +digit 1-5 = effort low..max") {
		t.Errorf("MODELS header missing legend: %q", lines[models])
	}
	if l := lineWith(t, lines, "kimi"); !strings.Contains(l, "no effort digits") {
		t.Errorf("k row missing efforts note: %q", l)
	}
	if l := lineWith(t, lines, "haiku"); strings.Contains(l, "no effort digits") {
		t.Errorf("h row has an efforts note: %q", l)
	}
	if l := lineWith(t, lines, "gem"); !strings.Contains(l, "gemma4:12b") {
		t.Errorf("gem row = %q", l)
	}
	if l := lineWith(t, lines, "work"); !strings.Contains(l, "(env/flags)") {
		t.Errorf("work row = %q", l)
	}
	if gem := lineIndex(lines, "gem"); !(ollama < gem && gem < profiles) {
		t.Errorf("gem must sit inside the OLLAMA section")
	}
}

func TestListViewProjectHeaderAndBadges(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["gma"] = Profile{Model: "gemma4:12b"}
	vc := plainListVC(t, cfg)
	delete(vc.globalCmds, "cgma") // project-only profile
	vc.st = ProjectStatus{Path: "/repo/.clau.toml", Trusted: true, Applied: true}
	vc.proj = projectDecl{Tools: map[string]toolDecl{"claude": {Profiles: map[string]bool{"gma": true}}}}
	lines := listView(vc)

	if lines[0] != "project: /repo/.clau.toml (trusted)" {
		t.Errorf("header = %q", lines[0])
	}
	if l := lineWith(t, lines, "gma"); !strings.Contains(l, "project · c gma") {
		t.Errorf("gma badges = %q, want project · c gma", l)
	}
	if l := lineWith(t, lines, "opus"); !strings.Contains(l, "not linked — run clau link") {
		t.Errorf("unlinked model row must warn: %q", l)
	}
}

func TestListViewUntrustedHeader(t *testing.T) {
	cfg := defaultConfig()
	vc := plainListVC(t, cfg)
	vc.st = ProjectStatus{Path: "/repo/.clau.toml"}
	lines := listView(vc)
	if !strings.Contains(lines[0], "NOT trusted, NOT applied — run `clau trust`") {
		t.Errorf("untrusted header = %q", lines[0])
	}
}

func TestFooterLine(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["gma"] = Profile{Model: "g"}
	vc := plainListVC(t, cfg)
	delete(vc.globalCmds, "cgma")

	// 29 global grammar tokens, none linked.
	if got := footerLine(vc); got != "0 of 29 commands linked in "+contractHome(vc.dir)+" — run clau link · 1 project-only · details: clau show <prefix><token>" {
		t.Errorf("unlinked footer = %q", got)
	}

	for cmd := range vc.globalCmds {
		if err := os.Symlink(vc.clauPath, filepath.Join(vc.dir, cmd)); err != nil {
			t.Fatal(err)
		}
	}
	if got := footerLine(vc); got != "all 29 commands linked in "+contractHome(vc.dir)+" · 1 project-only · details: clau show <prefix><token>" {
		t.Errorf("linked footer = %q", got)
	}

	// A project [efforts] ladder (digit 6 only) swaps the effective
	// digits, but the denominator stays the 29 commands clau link
	// manages; 6 f6 h6 o6 s6 join gma as project-only.
	vc.cfg.Efforts = map[string]string{"6": "max"}
	if got := footerLine(vc); got != "all 29 commands linked in "+contractHome(vc.dir)+" · 6 project-only · details: clau show <prefix><token>" {
		t.Errorf("project ladder footer = %q", got)
	}
	if err := os.Remove(filepath.Join(vc.dir, "co5")); err != nil {
		t.Fatal(err)
	}
	if got := footerLine(vc); got != "28 of 29 commands linked in "+contractHome(vc.dir)+" — run clau link · 6 project-only · details: clau show <prefix><token>" {
		t.Errorf("project ladder footer with co5 missing = %q", got)
	}
}

// The commands `clau link` makes are the entries whose own binary is on
// PATH, a profile's checked apart from its tool's, as syncLinks does.
func TestTokenCommandsChecksEachCommand(t *testing.T) {
	cfg := onlyClaude(defaultConfig())
	cfg.Tools["claude"].Profiles["fork"] = Profile{Command: "claude-fork-not-here"}
	cfg.Tools["claude"].Profiles["alt"] = Profile{Command: "claude-alt"}
	got := tokenCommands(cfg, onPathOnly("claude", "claude-alt"))
	if got["cfork"] || !got["calt"] || !got["co5"] || got["c"] {
		t.Errorf("claude installed: cfork=%v calt=%v co5=%v c=%v, want false true true false",
			got["cfork"], got["calt"], got["co5"], got["c"])
	}
	got = tokenCommands(cfg, onPathOnly("claude-fork-not-here"))
	if !got["cfork"] || got["calt"] || got["co5"] {
		t.Errorf("only fork's binary installed: cfork=%v calt=%v co5=%v, want true false false",
			got["cfork"], got["calt"], got["co5"])
	}
}

func TestListViewColorSmoke(t *testing.T) {
	vc := plainListVC(t, defaultConfig())
	vc.pal = newPalette(true)
	out := strings.Join(listView(vc), "\n")
	if !strings.Contains(out, "\033[1;36mo") {
		t.Errorf("tokens must be cyan when color is on:\n%q", out)
	}
	plain := strings.Join(listView(plainListVC(t, defaultConfig())), "\n")
	if strings.Contains(plain, "\033[") {
		t.Errorf("plain palette must emit no escapes:\n%q", plain)
	}
}

// toolsListVC is plainListVC over a config with Codex's letter s and
// default_model, and a disabled user tool pi. Claude, Codex and pi are
// installed, agy isn't; the global set holds Claude's and Codex's commands.
func toolsListVC(t *testing.T) viewContext {
	t.Helper()
	cfg := defaultConfig()
	codex := cfg.Tools["codex"]
	codex.DefaultModel = "gpt-6.2-sol"
	codex.Models["s"] = ModelSpec{Model: "gpt-6.2-sol", Efforts: true}
	cfg.Tools["codex"] = codex
	cfg.Tools["pi"] = Tool{
		Name: "pi", Kind: kindFlag, Prefix: "p", Command: "pi", Enabled: false,
		Models:    map[string]ModelSpec{"o": {Model: "anthropic/claude-opus-5-5", Efforts: true}},
		Profiles:  map[string]Profile{},
		ModelFlag: []string{"--model"},
	}
	vc := plainListVC(t, cfg)
	vc.installed = map[string]bool{"claude": true, "codex": true, "pi": true}
	for _, tok := range tokensOf(cfg, "codex") {
		vc.globalCmds["x"+tok] = true
	}
	return vc
}

func TestListViewGroupsByTool(t *testing.T) {
	lines := listView(toolsListVC(t))
	if lines[0] != "claude · prefix c" || !strings.HasPrefix(lines[1], "MODELS") {
		t.Fatalf("claude must lead with its heading and MODELS:\n%s", strings.Join(lines, "\n"))
	}
	headings := []string{
		"claude · prefix c",
		"agy · prefix a · not installed (agy not on PATH)",
		"codex · prefix x",
		"pi · prefix p · disabled",
	}
	at := make([]int, len(headings))
	for i, h := range headings {
		at[i] = -1
		for j, l := range lines {
			if l == h {
				at[i] = j
				break
			}
		}
		if at[i] == -1 {
			t.Fatalf("no line is exactly %q in:\n%s", h, strings.Join(lines, "\n"))
		}
		if i > 0 && (at[i] < at[i-1] || lines[at[i]-1] != "") {
			t.Errorf("%q must follow %q after a blank line:\n%s", h, headings[i-1], strings.Join(lines, "\n"))
		}
	}
	if at[2] != at[1]+2 {
		t.Errorf("agy must be one line:\n%s", strings.Join(lines, "\n"))
	}
	codex := lines[at[2]:at[3]]
	if lineIndex(codex, "MODELS    letter alone = model, +digit 1-5 = effort low..max") == -1 {
		t.Errorf("codex group missing its MODELS legend:\n%s", strings.Join(codex, "\n"))
	}
	if lineIndex(codex, "  1-5  gpt-6.2-sol (default_model)") == -1 {
		t.Errorf("codex group missing the digit row:\n%s", strings.Join(codex, "\n"))
	}
	if l := lineWith(t, codex, "  s    gpt-6.2-sol"); !strings.Contains(l, "not linked — run clau link") {
		t.Errorf("codex s row = %q, want the link warning", l)
	}
	if rest := lines[at[3]+1:]; len(rest) != 2 || rest[0] != "" || !strings.Contains(rest[1], "details: clau show <prefix><token>") {
		t.Errorf("pi must be one line, then the footer:\n%s", strings.Join(rest, "\n"))
	}
	if l := lines[len(lines)-1]; !strings.HasPrefix(l, "0 of 40 commands linked in ") {
		t.Errorf("footer = %q, want 29 claude + 11 codex commands", l)
	}
}

// The digit-only row is where an unlinked c4 shows up.
func TestListViewDigitRow(t *testing.T) {
	vc := plainListVC(t, defaultConfig())
	for cmd := range vc.globalCmds {
		if cmd == "c4" {
			continue
		}
		if err := os.Symlink(vc.clauPath, filepath.Join(vc.dir, cmd)); err != nil {
			t.Fatal(err)
		}
	}
	lines := listView(vc)
	if l := lineWith(t, lines, "  1-5  (claude's default)"); !strings.Contains(l, "not linked — run clau link") {
		t.Errorf("digit row with c4 missing = %q, want the link warning", l)
	}
	if l := lineWith(t, lines, "  o    opus"); strings.Contains(l, "not linked") {
		t.Errorf("o row warns about c4: %q", l)
	}
	if err := os.Symlink(vc.clauPath, filepath.Join(vc.dir, "c4")); err != nil {
		t.Fatal(err)
	}
	if l := lineWith(t, listView(vc), "  1-5  (claude's default)"); l != "  1-5  (claude's default)" {
		t.Errorf("linked digit row = %q, want no badge", l)
	}

	// A tool without effort has no digit row and a model-only legend.
	cfg := defaultConfig()
	cfg.Tools["agy"] = Tool{Name: "agy", Kind: kindFlag, Prefix: "a", Command: "agy", Enabled: true,
		Models:    map[string]ModelSpec{"n": {Model: "gemini-4-neon", Efforts: true}},
		Profiles:  map[string]Profile{},
		ModelFlag: []string{"--model"}}
	vc = plainListVC(t, cfg)
	vc.installed["agy"] = true
	lines = listView(vc)
	agy := lines[lineIndex(lines, "agy · prefix a"):]
	if agy[1] != "MODELS    letter alone = model" || !strings.HasPrefix(agy[2], "  n  gemini-4-neon") {
		t.Errorf("no-effort tool group:\n%s", strings.Join(agy, "\n"))
	}
}

func TestListViewUninstalledTool(t *testing.T) {
	vc := plainListVC(t, defaultConfig())
	vc.installed = map[string]bool{}
	lines := listView(vc)
	if lines[0] != "claude · prefix c · not installed (claude not on PATH)" {
		t.Errorf("first line = %q", lines[0])
	}
	if i := lineIndex(lines, "opus"); i != -1 {
		t.Errorf("uninstalled claude must have no rows, got %q", lines[i])
	}
}

func TestListViewProjectOnlyTool(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["kiro"] = Tool{Name: "kiro", Kind: kindFlag, Prefix: "k", Command: "kiro", Enabled: true,
		Models:    map[string]ModelSpec{"o": {Model: "kiro-opus", Efforts: true}},
		Profiles:  map[string]Profile{},
		ModelFlag: []string{"--model"}}
	vc := plainListVC(t, cfg)
	vc.st = ProjectStatus{Path: "/repo/.clau.toml", Trusted: true, Applied: true}
	vc.projTools = map[string]bool{"kiro": true}
	vc.installed["kiro"] = true
	lines := listView(vc)
	if l := lineWith(t, lines, "kiro · prefix k"); l != "kiro · prefix k · project" {
		t.Errorf("heading = %q", l)
	}
	if l := lineWith(t, lines, "kiro-opus"); !strings.Contains(l, "project · clau ko") {
		t.Errorf("o row = %q, want project · clau ko", l)
	}
	if l := lines[len(lines)-1]; !strings.Contains(l, " · 1 project-only · ") {
		t.Errorf("footer = %q, want ko counted as project-only", l)
	}

	// A project-only token of a linked tool keeps the prefix hint.
	vc = toolsListVC(t)
	vc.cfg.Tools["codex"].Profiles["gma"] = Profile{Model: "gpt-6.2-sol"}
	vc.st = ProjectStatus{Path: "/repo/.clau.toml", Trusted: true, Applied: true}
	vc.proj = projectDecl{Tools: map[string]toolDecl{"codex": {Profiles: map[string]bool{"gma": true}}}}
	if l := lineWith(t, listView(vc), "gma"); !strings.Contains(l, "project · x gma") {
		t.Errorf("codex gma row = %q, want project · x gma", l)
	}
}

func TestMaskedEnvName(t *testing.T) {
	cases := map[string]bool{
		"ANTHROPIC_AUTH_TOKEN":           true,
		"OPENAI_API_KEY":                 true,
		"MY_SECRET":                      true,
		"DB_PASSWORD":                    true,
		"anthropic_auth_token":           true,
		"TOKEN_EXPIRY":                   true,  // the segment can sit anywhere
		"CLAUDE_CODE_MAX_CONTEXT_TOKENS": false, // segment is TOKENS, not TOKEN
		"KEYS":                           false,
		"SECRETS":                        false,
		"PASSWORDS":                      false,
		"ANTHROPIC_BASE_URL":             false,
		"MONKEYS":                        false,
	}
	for name, want := range cases {
		if got := maskedEnvName(name); got != want {
			t.Errorf("maskedEnvName(%q) = %v, want %v", name, got, want)
		}
	}
}

// showVC builds a plain viewContext with one flattened ollama profile.
func showVC(t *testing.T) viewContext {
	t.Helper()
	cfg := defaultConfig()
	cfg.Tools["claude"].Models["k"] = ModelSpec{Model: "kimi"} // opted out of effort digits
	cfg.Bases["ollama"] = Profile{Flags: []string{"--bare"}}
	cfg.Tools["claude"].Profiles["gem"] = Profile{
		Model: "gemma4:12b", Extends: "ollama",
		Flags: []string{"--bare", "--strict-mcp-config"},
		Env: map[string]string{
			"ANTHROPIC_AUTH_TOKEN": "ollama",
			"ANTHROPIC_BASE_URL":   "http://localhost:11434",
		},
	}
	return plainListVC(t, cfg)
}

func TestShowViewProfile(t *testing.T) {
	lines, err := showView(showVC(t), "gem")
	if err != nil {
		t.Fatal(err)
	}
	out := strings.Join(lines, "\n")
	for _, want := range []string{
		"gem → cgem",
		"kind      profile · extends base: ollama",
		"source    global (" + contractHome("/g/config.toml") + ")",
		"linked    no — run clau link", // global token: link can fix it
		"launches  claude --model gemma4:12b --bare --strict-mcp-config",
		"ANTHROPIC_AUTH_TOKEN=•••",
		"ANTHROPIC_BASE_URL=http://localhost:11434",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ANTHROPIC_AUTH_TOKEN=ollama") {
		t.Errorf("auth token value leaked:\n%s", out)
	}
}

func TestShowViewKinds(t *testing.T) {
	vc := showVC(t)
	cases := map[string]string{
		"o":  "model letter: opus · effort digits 1-5",
		"h":  "model letter: haiku · effort digits 1-5",
		"k":  "model letter: kimi · no effort digits",
		"o3": "grammar: o (opus) + 3 (effort high)",
		"4":  "digit alone: claude's default model + 4 (effort xhigh)",
	}
	for token, want := range cases {
		lines, err := showView(vc, token)
		if err != nil {
			t.Fatalf("%s: %v", token, err)
		}
		if out := strings.Join(lines, "\n"); !strings.Contains(out, want) {
			t.Errorf("%s: missing %q in:\n%s", token, want, out)
		}
	}

	cl := vc.cfg.Tools["claude"]
	cl.DefaultModel = "opus"
	vc.cfg.Tools["claude"] = cl
	lines, err := showView(vc, "4")
	if err != nil {
		t.Fatal(err)
	}
	want := "digit alone: opus (default_model) + 4 (effort xhigh)"
	if out := strings.Join(lines, "\n"); !strings.Contains(out, want) {
		t.Errorf("missing %q in:\n%s", want, out)
	}
}

func TestShowViewPlainProfileKind(t *testing.T) {
	vc := showVC(t)
	vc.cfg.Tools["claude"].Profiles["rev"] = Profile{Model: "opus", Effort: "high"}
	lines, err := showView(vc, "rev")
	if err != nil {
		t.Fatal(err)
	}
	if l := lineWith(t, lines, "kind"); l != "  kind      profile" {
		t.Errorf("plain profile kind row = %q, want exactly profile", l)
	}
}

func TestShowViewFallbacksAndErrors(t *testing.T) {
	vc := showVC(t)

	lines, err := showView(vc, "cgem") // command-name fallback
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "gem → cgem") {
		t.Errorf("c-prefix fallback failed:\n%s", strings.Join(lines, "\n"))
	}

	if _, err := showView(vc, "zz"); err == nil ||
		!strings.Contains(err.Error(), `unknown token "zz"`) ||
		!strings.Contains(err.Error(), "clau list") {
		t.Errorf("unknown-token error = %v", err)
	}

	if _, err := showView(vc, "ge"); err == nil ||
		!strings.Contains(err.Error(), `did you mean "gem"?`) {
		t.Errorf("did-you-mean missing: %v", err)
	}

	if _, err := showView(vc, "k3"); err == nil ||
		!strings.Contains(err.Error(), `efforts = false is set for "k" in [models]`) {
		t.Errorf("resolver error must surface: %v", err)
	}
}

func TestShowViewProjectSourceAndLinked(t *testing.T) {
	vc := showVC(t)
	vc.st = ProjectStatus{Path: "/repo/.clau.toml", Trusted: true, Applied: true}
	vc.proj = projectDecl{Tools: map[string]toolDecl{"claude": {Profiles: map[string]bool{"gem": true}}}}
	delete(vc.globalCmds, "cgem")
	lines, err := showView(vc, "gem")
	if err != nil {
		t.Fatal(err)
	}
	out := strings.Join(lines, "\n")
	if !strings.Contains(out, "source    project (/repo/.clau.toml)") {
		t.Errorf("project source missing:\n%s", out)
	}
	if !strings.Contains(out, "project shortcuts launch as c gem") {
		t.Errorf("project-only linked hint missing:\n%s", out)
	}

	if err := os.Symlink(vc.clauPath, filepath.Join(vc.dir, "cgem")); err != nil {
		t.Fatal(err)
	}
	lines, err = showView(vc, "gem")
	if err != nil {
		t.Fatal(err)
	}
	if out := strings.Join(lines, "\n"); !strings.Contains(out, "linked    yes → ") {
		t.Errorf("linked-yes line missing:\n%s", out)
	}
}

func TestShowViewProjectLadderSource(t *testing.T) {
	vc := showVC(t)
	vc.cfg.Efforts = map[string]string{"6": "max"}
	vc.st = ProjectStatus{Path: "/repo/.clau.toml", Trusted: true, Applied: true}
	vc.proj.Efforts = true
	lines, err := showView(vc, "o6")
	if err != nil {
		t.Fatal(err)
	}
	if out := strings.Join(lines, "\n"); !strings.Contains(out, "source    project (/repo/.clau.toml)") {
		t.Errorf("project-ladder digit token must be project-sourced:\n%s", out)
	}
	lines, err = showView(vc, "o")
	if err != nil {
		t.Fatal(err)
	}
	if out := strings.Join(lines, "\n"); !strings.Contains(out, "source    global (") {
		t.Errorf("bare global letter must stay global-sourced:\n%s", out)
	}
	vc.cfg.Tools["claude"].Profiles["v2"] = Profile{Model: "opus"}
	lines, err = showView(vc, "v2")
	if err != nil {
		t.Fatal(err)
	}
	if out := strings.Join(lines, "\n"); !strings.Contains(out, "source    global (") {
		t.Errorf("global profile ending in a digit must stay global-sourced:\n%s", out)
	}
}

// showOut runs showView and joins its lines, failing the test on error.
func showOut(t *testing.T, vc viewContext, arg string) string {
	t.Helper()
	lines, err := showView(vc, arg)
	if err != nil {
		t.Fatalf("show %s: %v", arg, err)
	}
	return strings.Join(lines, "\n")
}

// noteRows returns show's note rows: the first labelled, the rest not.
func noteRows(out string) []string {
	var notes []string
	inNotes := false
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "  note      "):
			inNotes = true
		case !strings.HasPrefix(l, "            "): // another row's label
			inNotes = false
		}
		if inNotes {
			notes = append(notes, strings.TrimSpace(strings.TrimPrefix(l, "  note")))
		}
	}
	return notes
}

func TestShowViewOtherTools(t *testing.T) {
	vc := toolsListVC(t)
	out := showOut(t, vc, "xs4")
	for _, want := range []string{
		"s4 → xs4",
		"  kind      grammar: s (gpt-6.2-sol) + 4 (effort xhigh)\n  tool      codex (prefix x)\n",
		"source    global (",
		"linked    no — run clau link",
		"launches  codex -m gpt-6.2-sol -c model_reasoning_effort=xhigh",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("xs4: missing %q in:\n%s", want, out)
		}
	}
	if notes := noteRows(out); len(notes) != 1 || !strings.Contains(notes[0], "-c model_reasoning_effort") {
		t.Errorf("xs4 notes = %q, want the -c model_reasoning_effort note", notes)
	}
	if notes := noteRows(showOut(t, vc, "xs")); len(notes) != 0 {
		t.Errorf("xs carries no effort, so no notes; got %q", notes)
	}
	if out := showOut(t, vc, "x4"); !strings.Contains(out, "kind      digit alone: gpt-6.2-sol (default_model) + 4 (effort xhigh)") {
		t.Errorf("x4 kind missing:\n%s", out)
	}

	// The Claude reading wins, and says what else the word names.
	vc.cfg.Tools["claude"].Models["x"] = ModelSpec{Model: "xenon", Efforts: true}
	out = showOut(t, vc, "x4")
	for _, want := range []string{"x4 → cx4", "tool      claude (prefix c)", "launches  claude --model xenon --effort xhigh"} {
		if !strings.Contains(out, want) {
			t.Errorf("x4 with claude letter x: missing %q in:\n%s", want, out)
		}
	}
	if notes := noteRows(out); len(notes) != 1 || !strings.Contains(notes[0], "also names a codex command") {
		t.Errorf("x4 notes = %q, want the also-names note", notes)
	}
	if notes := noteRows(showOut(t, vc, "o5")); len(notes) != 0 {
		t.Errorf("o5 names nothing else, got notes %q", notes)
	}

	vc.installed["codex"] = false
	if out := showOut(t, vc, "xs4"); !strings.Contains(out, "linked    no — codex not on PATH") {
		t.Errorf("uninstalled codex linked row missing:\n%s", out)
	}

	out = showOut(t, vc, "po")
	if !strings.Contains(out, "launches  pi --model anthropic/claude-opus-5-5") {
		t.Errorf("po launches missing:\n%s", out)
	}
	// pi is installed, but link skips a disabled tool and po can't launch.
	if l := lineWith(t, strings.Split(out, "\n"), "  linked "); l != "  linked    no — pi is disabled" {
		t.Errorf("po linked row = %q, want no — pi is disabled", l)
	}
	if notes := noteRows(out); len(notes) != 1 || !strings.Contains(notes[0], "pi is disabled") {
		t.Errorf("po notes = %q, want pi is disabled", notes)
	}

	if _, err := showView(vc, "xs9"); err == nil || !strings.Contains(err.Error(), `unknown token "xs9"`) {
		t.Errorf("xs9: err = %v", err)
	}
	if _, err := showView(showVC(t), "cge"); err == nil || !strings.Contains(err.Error(), `did you mean "cgem"?`) {
		t.Errorf("command-name did-you-mean missing: %v", err)
	}
}

func TestShowViewProjectOnlyToolHint(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["kiro"] = Tool{Name: "kiro", Kind: kindFlag, Prefix: "k", Command: "kiro", Enabled: true,
		Models:    map[string]ModelSpec{"o": {Model: "kiro-opus", Efforts: true}},
		Profiles:  map[string]Profile{},
		ModelFlag: []string{"--model"}}
	vc := plainListVC(t, cfg)
	vc.st = ProjectStatus{Path: "/repo/.clau.toml", Trusted: true, Applied: true}
	vc.projTools = map[string]bool{"kiro": true}
	vc.installed["kiro"] = true
	out := showOut(t, vc, "ko")
	for _, want := range []string{
		"o → ko",
		"tool      kiro (prefix k)",
		"source    project (/repo/.clau.toml)",
		"linked    no — project shortcuts launch as clau ko",
		"launches  kiro --model kiro-opus",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("ko: missing %q in:\n%s", want, out)
		}
	}
}

// A profile with its own binary is linked and launches while its tool's
// binary is missing, so the list still shows it.
func TestListViewUninstalledToolKeepsRunnableProfiles(t *testing.T) {
	cfg := onlyClaude(defaultConfig())
	cfg.Bases["gateway"] = Profile{}
	cfg.Tools["claude"].Profiles["alt"] = Profile{Command: "claude-alt"}
	cfg.Tools["claude"].Profiles["gw"] = Profile{Command: "claude-alt", Model: "opus", Extends: "gateway"}
	cfg.Tools["claude"].Profiles["fork"] = Profile{Command: "claude-fork"} // also missing
	cfg.Tools["claude"].Profiles["rev"] = Profile{Model: "sonnet"}         // needs claude
	vc := plainListVC(t, cfg)
	vc.installed = map[string]bool{"claude-alt": true}
	vc.globalCmds = map[string]bool{"calt": true, "cgw": true}
	lines := listView(vc)
	want := []string{
		"claude · prefix c · not installed (claude not on PATH)",
		"GATEWAY  base",
		"  gw  opus   not linked — run clau link",
		"",
		"PROFILES",
		"  alt  (env/flags)   not linked — run clau link",
		"",
	}
	if len(lines) < len(want) || !reflect.DeepEqual(lines[:len(want)], want) {
		t.Errorf("list =\n%s\nwant it to start\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// Claude's reading wins under clau, and a project-only tool has no
// command of its own, so nothing reaches a token that is also Claude's.
func TestProjectOnlyToolShadowedByClaude(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["rev"] = Profile{Model: "opus"}
	for name, prefix := range map[string]string{"opencode": "o", "rover": "r"} {
		cfg.Tools[name] = Tool{Name: name, Kind: kindFlag, Prefix: prefix, Command: name, Enabled: true,
			Models:    map[string]ModelSpec{"ev": {Model: name + "-ev", Efforts: true}},
			Profiles:  map[string]Profile{},
			ModelFlag: []string{"--model"}, EffortFlag: []string{"--effort"}}
	}
	vc := plainListVC(t, cfg)
	vc.st = ProjectStatus{Path: "/repo/.clau.toml", Trusted: true, Applied: true}
	vc.projTools = map[string]bool{"opencode": true, "rover": true}
	vc.installed["opencode"], vc.installed["rover"] = true, true

	want := []string{"o5 also names a opencode command, which nothing launches: Claude's reading wins, and a tool only the project defines isn't linked; give opencode another prefix"}
	if notes := noteRows(showOut(t, vc, "o5")); !reflect.DeepEqual(notes, want) {
		t.Errorf("o5 notes = %q, want %q", notes, want)
	}
	lines := listView(vc)
	if l := lineWith(t, lines, "rover-ev"); !strings.HasSuffix(l, "project · clau rev launches claude") {
		t.Errorf("rover's ev row = %q, want it to say clau rev launches claude", l)
	}
	if l := lineWith(t, lines, "opencode-ev"); !strings.HasSuffix(l, "project · clau oev") {
		t.Errorf("opencode's ev row = %q, want project · clau oev", l)
	}
}

// Uncommenting a letter alone adds it to its own tool, not to Claude's
// [models] or whichever table came before.
func TestStarterLettersUncommentIntoTheirTool(t *testing.T) {
	for name, text := range map[string]string{
		"static": starterText(nil, ""),
		"seeded": starterText(codexStarterLetters([]byte(codexCatalogFixture)), "codex debug models"),
	} {
		for _, c := range []struct{ line, tool, letter, model string }{
			{`l = "gpt-6-luna"`, "codex", "l", "gpt-6-luna"},
			{`n = "gemini-4-neon"`, "agy", "n", "gemini-4-neon"},
		} {
			if strings.Count(text, "\n#"+c.line+"\n") != 1 {
				t.Fatalf("%s starter lacks the line #%s", name, c.line)
			}
			cfg, err := loadConfig(writeConfig(t, strings.Replace(text, "\n#"+c.line+"\n", "\n"+c.line+"\n", 1)))
			if err != nil {
				t.Fatalf("%s with %s: %v", name, c.line, err)
			}
			if got := cfg.Tools[c.tool].Models[c.letter].Model; got != c.model {
				t.Errorf("%s with %s: %s letter %s = %q", name, c.line, c.tool, c.letter, got)
			}
			if got := cfg.Tools["claude"].Models; !reflect.DeepEqual(got, defaultConfig().Tools["claude"].Models) {
				t.Errorf("%s with %s: claude models = %v", name, c.line, got)
			}
		}
	}
}
