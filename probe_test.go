package main

import (
	"errors"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// codexCatalogFixture is a trimmed copy of `codex debug models --bundled`
// from codex 0.179.0.
const codexCatalogFixture = `{"models":[
{"slug":"gpt-6.3-astra","visibility":"list","priority":1,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"},{"effort":"ultra"},{"effort":"persistent"}]},
{"slug":"gpt-6.2-sol","visibility":"list","priority":2,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"},{"effort":"ultra"}]},
{"slug":"gpt-6.1-terra","visibility":"list","priority":4,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"},{"effort":"ultra"}]},
{"slug":"gpt-6-luna","visibility":"list","priority":8,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"}]},
{"slug":"gpt-5.6-sol","visibility":"list","priority":9,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"},{"effort":"ultra"}]},
{"slug":"gpt-daybreak-blue-latest","visibility":"hide","priority":12,"supported_reasoning_levels":[{"effort":"low"}]},
{"slug":"gpt-5.5","visibility":"list","priority":14,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"}]},
{"slug":"codex-auto-review","visibility":"hide","priority":43,"supported_reasoning_levels":[{"effort":"low"}]}
]}`

// fakeRunner answers each command line (name and args joined by spaces)
// with its entry in outputs, fails any other, and records every call.
func fakeRunner(outputs map[string]string, calls *[]string) runner {
	return func(name string, args ...string) ([]byte, error) {
		line := strings.Join(append([]string{name}, args...), " ")
		*calls = append(*calls, line)
		out, ok := outputs[line]
		if !ok {
			return nil, errors.New("exit status 1")
		}
		return []byte(out), nil
	}
}

func findingText(fs []finding) string {
	var b strings.Builder
	for _, f := range fs {
		b.WriteString(f.Level + " " + f.Msg + "\n")
	}
	return b.String()
}

func TestParseCodexCatalog(t *testing.T) {
	models, err := parseCodexCatalog([]byte(codexCatalogFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 8 {
		t.Fatalf("got %d models, want 8", len(models))
	}
	var levels []string
	for _, m := range models {
		if m.Slug == "gpt-6-luna" {
			for _, l := range m.Levels {
				levels = append(levels, l.Effort)
			}
		}
	}
	if got := strings.Join(levels, " "); got != "low medium high xhigh max" {
		t.Errorf("gpt-6-luna levels = %q", got)
	}
	if _, err := parseCodexCatalog([]byte("not json")); err == nil {
		t.Error("want an error for a non-JSON catalog")
	}
}

func codexConfig(letters map[string]string) Config {
	cfg := defaultConfig()
	for letter, model := range letters {
		cfg.Tools["codex"].Models[letter] = ModelSpec{Model: model, Efforts: true}
	}
	return cfg
}

func TestModelFindingsCodex(t *testing.T) {
	cfg := codexConfig(map[string]string{"s": "gpt-6.2-sol", "o": "gpt-5.5", "z": "gpt-9"})
	installed := onPathOnly("codex")
	var calls []string

	got := findingText(modelFindings(cfg, fakeRunner(map[string]string{
		"codex debug models": codexCatalogFixture,
	}, &calls), installed))
	want := "warn codex: xo5 asks gpt-5.5 for effort \"max\", which it doesn't list (low, medium, high, xhigh); Codex silently uses the model's default effort instead\n" +
		"warn codex: letter z (gpt-9) isn't in codex's model list\n"
	if got != want {
		t.Errorf("findings:\n%swant:\n%s", got, want)
	}
	if !slices.Equal(calls, []string{"codex debug models"}) {
		t.Errorf("calls = %q", calls)
	}

	calls = nil
	got = findingText(modelFindings(cfg, fakeRunner(map[string]string{
		"codex debug models --bundled": codexCatalogFixture,
	}, &calls), installed))
	if got != want {
		t.Errorf("bundled findings:\n%swant:\n%s", got, want)
	}

	got = findingText(modelFindings(cfg, fakeRunner(nil, &calls), installed))
	if !strings.HasPrefix(got, "warn codex: couldn't read its model list: ") {
		t.Errorf("both runs failing: %q", got)
	}

	ok := codexConfig(map[string]string{"s": "gpt-6.2-sol"})
	got = findingText(modelFindings(ok, fakeRunner(map[string]string{
		"codex debug models": codexCatalogFixture,
	}, &calls), installed))
	if want := "ok codex: model letters match codex's model list\n"; got != want {
		t.Errorf("all matching: %q, want %q", got, want)
	}

	codex := ok.Tools["codex"]
	codex.DefaultModel = "gpt-9"
	codex.Models = map[string]ModelSpec{}
	ok.Tools["codex"] = codex
	got = findingText(modelFindings(ok, fakeRunner(map[string]string{
		"codex debug models": codexCatalogFixture,
	}, &calls), installed))
	if want := "warn codex: default_model gpt-9 isn't in codex's model list\n"; got != want {
		t.Errorf("default_model only: %q, want %q", got, want)
	}

	calls = nil
	modelFindings(defaultConfig(), fakeRunner(nil, &calls), installed)
	modelFindings(cfg, fakeRunner(nil, &calls), onPathOnly())
	codex = cfg.Tools["codex"]
	codex.Enabled = false
	cfg.Tools["codex"] = codex
	modelFindings(cfg, fakeRunner(nil, &calls), installed)
	if len(calls) != 0 {
		t.Errorf("probed with no letters, uninstalled or disabled: %q", calls)
	}
}

// Digit-only commands ask default_model for each ladder level.
func TestModelFindingsCodexDefaultModelLevels(t *testing.T) {
	cfg := defaultConfig()
	codex := cfg.Tools["codex"]
	codex.DefaultModel = "gpt-5.5"
	cfg.Tools["codex"] = codex
	var calls []string
	run := fakeRunner(map[string]string{"codex debug models": codexCatalogFixture}, &calls)
	want := "warn codex: x5 asks gpt-5.5 for effort \"max\", which it doesn't list (low, medium, high, xhigh); Codex silently uses the model's default effort instead\n"
	if got := findingText(modelFindings(cfg, run, onPathOnly("codex"))); got != want {
		t.Errorf("findings = %q, want %q", got, want)
	}

	codex.DefaultModel = "gpt-6.2-sol"
	cfg.Tools["codex"] = codex
	if got, want := findingText(modelFindings(cfg, run, onPathOnly("codex"))), "ok codex: model letters match codex's model list\n"; got != want {
		t.Errorf("findings = %q, want %q", got, want)
	}
}

func TestModelFindingsAgy(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["agy"].Models["h"] = ModelSpec{Model: "gemini-4-hydrogen", Efforts: true}
	installed := onPathOnly("agy")
	var calls []string

	got := findingText(modelFindings(cfg, fakeRunner(nil, &calls), installed))
	if !strings.HasPrefix(got, "note agy: model check skipped; `agy models` failed") || !strings.Contains(got, "needs sign-in") {
		t.Errorf("runner error: %q", got)
	}

	list := "gemini-4-hydrogen-high\tGemini Hydrogen (High)\n" +
		"gemini-4-hydrogen-xhigh\tGemini Hydrogen (XHigh)\n" +
		"gemini-4-hydrogen-medium\tGemini Hydrogen (Medium)\n" +
		"gemini-4-hydrogen-low\tGemini Hydrogen (Low)\n"
	run := fakeRunner(map[string]string{"agy models": list}, &calls)
	maxWarn := "warn agy: ah5 asks gemini-4-hydrogen for effort \"max\", which agy models doesn't list; agy drops the chosen model for an unsupported effort\n"
	if got := findingText(modelFindings(cfg, run, installed)); got != maxWarn {
		t.Errorf("findings = %q, want %q", got, maxWarn)
	}

	cfg.Tools["agy"].Models["c"] = ModelSpec{Model: "gemini-4", Efforts: true}
	want := "warn agy: letter c (gemini-4) isn't in agy's model list\n" + maxWarn
	if got := findingText(modelFindings(cfg, run, installed)); got != want {
		t.Errorf("findings = %q, want %q", got, want)
	}

	// A bare slug is listed as it stands, and so is one without digits.
	bare := defaultConfig()
	bare.Tools["agy"].Models["n"] = ModelSpec{Model: "gemini-4-neon", Efforts: false}
	bare.Tools["agy"].Models["h"] = ModelSpec{Model: "gemini-4-hydrogen", Efforts: false}
	run = fakeRunner(map[string]string{"agy models": list + "gemini-4-neon\tGemini Neon\n"}, &calls)
	if got, want := findingText(modelFindings(bare, run, installed)), "ok agy: model letters match agy's model list\n"; got != want {
		t.Errorf("findings = %q, want %q", got, want)
	}

	calls = nil
	modelFindings(defaultConfig(), fakeRunner(nil, &calls), installed)
	if len(calls) != 0 {
		t.Errorf("probed with no letters: %q", calls)
	}
}

// An empty list vouches for no letter, so it's skipped like a failed run.
func TestModelFindingsAgyEmptyList(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["agy"].Models["h"] = ModelSpec{Model: "gemini-4-hydrogen", Efforts: true}
	var calls []string
	for _, empty := range []string{"", " \n\t\n"} {
		run := fakeRunner(map[string]string{"agy models": empty}, &calls)
		got := findingText(modelFindings(cfg, run, onPathOnly("agy")))
		if !strings.HasPrefix(got, "note agy: model check skipped; `agy models` failed") || strings.Count(got, "\n") != 1 {
			t.Errorf("output %q: findings = %q, want the skip note alone", empty, got)
		}
	}
}

func TestProbeDiscardsStderr(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	out, err := probe("sh", "-c", "echo out; echo noise >&2")
	if err != nil || string(out) != "out\n" {
		t.Errorf("probe = %q, %v", out, err)
	}
	_, err = probe("sh", "-c", "echo noise >&2; exit 1")
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("err = %v, want an exit error", err)
	}
	if len(exit.Stderr) != 0 {
		t.Errorf("stderr was captured: %q", exit.Stderr)
	}
}

const agyListFixture = "gemini-helium-high\tGemini Helium (High)\n" +
	"gemini-4-hydrogen-high\tGemini Hydrogen (High)\n" +
	"gemini-4-hydrogen-xhigh\tGemini Hydrogen (XHigh)\n" +
	"gemini-4-hydrogen-medium\tGemini Hydrogen (Medium)\n" +
	"gemini-4-hydrogen-low\tGemini Hydrogen (Low)\n"

// `agy models` lists slugs that end in an effort. agy drops such a model
// when --effort asks for another one, so its digits need the base slug.
func TestModelFindingsAgySuffixedSlug(t *testing.T) {
	const ok = "ok agy: model letters match agy's model list\n"
	cases := []struct {
		name  string
		spec  ModelSpec
		shape func(*Config)
		want  string
	}{
		{"every digit", ModelSpec{Model: "gemini-4-hydrogen-high", Efforts: true}, nil,
			"warn agy: letter n (gemini-4-hydrogen-high) already names an effort, so an1, an2, an4, an5 make agy drop the model; use gemini-4-hydrogen and let the digit pick the effort\n"},
		{"no digits", ModelSpec{Model: "gemini-4-hydrogen-high", Efforts: false}, nil, ok},
		{"only its own effort", ModelSpec{Model: "gemini-4-hydrogen-high", Efforts: true},
			func(cfg *Config) { cfg.Efforts = map[string]string{"3": "high"} }, ok},
		{"suffix agy doesn't list", ModelSpec{Model: "gemini-4-hydrogen-max", Efforts: true}, nil,
			"warn agy: letter n (gemini-4-hydrogen-max) isn't in agy's model list\n"},
	}
	for _, c := range cases {
		cfg := defaultConfig()
		cfg.Tools["agy"].Models["n"] = c.spec
		if c.shape != nil {
			c.shape(&cfg)
		}
		var calls []string
		run := fakeRunner(map[string]string{"agy models": agyListFixture}, &calls)
		if got := findingText(modelFindings(cfg, run, onPathOnly("agy"))); got != c.want {
			t.Errorf("%s: findings = %q, want %q", c.name, got, c.want)
		}
	}
}

// Digit-only commands launch agy's default_model, so it's checked as the
// letters are, even when there are none.
func TestModelFindingsAgyDefaultModel(t *testing.T) {
	for model, want := range map[string]string{
		"gemini-4-nope":          "warn agy: default_model gemini-4-nope isn't in agy's model list\n",
		"gemini-4-hydrogen":      "warn agy: a5 asks gemini-4-hydrogen for effort \"max\", which agy models doesn't list; agy drops the chosen model for an unsupported effort\n",
		"gemini-4-hydrogen-high": "warn agy: default_model gemini-4-hydrogen-high already names an effort, so a1, a2, a4, a5 make agy drop the model; use gemini-4-hydrogen and let the digit pick the effort\n",
	} {
		cfg := defaultConfig()
		agy := cfg.Tools["agy"]
		agy.DefaultModel = model
		cfg.Tools["agy"] = agy
		var calls []string
		run := fakeRunner(map[string]string{"agy models": agyListFixture}, &calls)
		if got := findingText(modelFindings(cfg, run, onPathOnly("agy"))); got != want {
			t.Errorf("default_model %s: findings = %q, want %q", model, got, want)
		}
	}
}
