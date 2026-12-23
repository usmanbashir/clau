package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// runner runs a probe and returns its stdout. Only doctor and init use one.
type runner func(name string, args ...string) ([]byte, error)

const probeTimeout = 10 * time.Second

// probe is the real runner. The program gets empty stdin and its stderr
// is discarded.
func probe(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	// A grandchild holding stdout open mustn't outlast the timeout.
	cmd.WaitDelay = time.Second
	// Not Output(), which would capture stderr; a nil Stderr discards it.
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	return stdout.Bytes(), err
}

// codexModel is one entry of Codex's model catalog.
type codexModel struct {
	Slug       string `json:"slug"`
	Visibility string `json:"visibility"`
	Priority   int    `json:"priority"`
	Levels     []struct {
		Effort string `json:"effort"`
	} `json:"supported_reasoning_levels"`
}

// parseCodexCatalog reads the {"models": [...]} document that
// `codex debug models` prints.
func parseCodexCatalog(data []byte) ([]codexModel, error) {
	var doc struct {
		Models []codexModel `json:"models"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Models) == 0 {
		return nil, errors.New("no models in the catalog")
	}
	return doc.Models, nil
}

// modelFindings asks Codex and agy which models they have and checks
// their letters against the answer. A tool that is disabled, not
// installed or has nothing to check is not probed.
func modelFindings(cfg Config, run runner, installed func(string) bool) []finding {
	var fs []finding
	if t := cfg.Tools["codex"]; t.Enabled && (len(t.Models) > 0 || t.DefaultModel != "") && installed(t.Command) {
		fs = append(fs, codexFindings(cfg, run)...)
	}
	if t := cfg.Tools["agy"]; t.Enabled && (len(t.Models) > 0 || t.DefaultModel != "") && installed(t.Command) {
		fs = append(fs, agyFindings(cfg, run)...)
	}
	return fs
}

// tryCodexCatalogs asks command for Codex's catalog: the account's list
// first, then the one built into the binary, which needs no network. It
// hands each answer to use and stops at the first use accepts (nil),
// returning the args that printed it; else the last error.
func tryCodexCatalogs(command string, run runner, use func(out []byte) error) ([]string, error) {
	var err error
	for _, args := range [][]string{{"debug", "models"}, {"debug", "models", "--bundled"}} {
		var out []byte
		if out, err = run(command, args...); err != nil {
			continue
		}
		if err = use(out); err == nil {
			return args, nil
		}
	}
	return nil, err
}

// codexCatalog reads Codex's catalog, in tryCodexCatalogs' order.
func codexCatalog(command string, run runner) ([]codexModel, error) {
	var models []codexModel
	_, err := tryCodexCatalogs(command, run, func(out []byte) (err error) {
		models, err = parseCodexCatalog(out)
		return err
	})
	if err != nil {
		return nil, err
	}
	return models, nil
}

// letterEffort is a <letter><digit> token and the level its digit asks for.
type letterEffort struct{ token, level string }

// letterEfforts lists the grammar tokens of tool's letter that ask for an
// effort; letter "" lists the digit-only tokens. A profile of the same
// name wins over the grammar, so its token is left out.
func letterEfforts(cfg Config, tool, letter string) []letterEffort {
	t := cfg.Tools[tool]
	if !t.takesEffort() || (letter != "" && !t.Models[letter].Efforts) {
		return nil
	}
	ladder := cfg.ladder(tool)
	var out []letterEffort
	for _, d := range sortedKeys(ladder) {
		if _, isProfile := t.Profiles[letter+d]; !isProfile {
			out = append(out, letterEffort{letter + d, ladder[d]})
		}
	}
	return out
}

func codexFindings(cfg Config, run runner) []finding {
	t := cfg.Tools["codex"]
	models, err := codexCatalog(t.Command, run)
	if err != nil {
		return []finding{{"warn", fmt.Sprintf("codex: couldn't read its model list: %v", err)}}
	}
	levels := map[string][]string{} // slug → supported efforts
	for _, m := range models {
		levels[m.Slug] = []string{}
		for _, l := range m.Levels {
			levels[m.Slug] = append(levels[m.Slug], l.Effort)
		}
	}
	var fs []finding
	// unlistedEfforts warns for each of letter's tokens asking model for an
	// effort it doesn't list.
	unlistedEfforts := func(letter, model string, supported []string) {
		for _, e := range letterEfforts(cfg, "codex", letter) {
			if !slices.Contains(supported, e.level) {
				fs = append(fs, finding{"warn", fmt.Sprintf(
					"codex: %s%s asks %s for effort %q, which it doesn't list (%s); Codex silently uses the model's default effort instead",
					t.Prefix, e.token, model, e.level, strings.Join(supported, ", "))})
			}
		}
	}
	for _, letter := range sortedKeys(t.Models) {
		model := t.Models[letter].Model
		supported, listed := levels[model]
		if !listed {
			fs = append(fs, finding{"warn", fmt.Sprintf("codex: letter %s (%s) isn't in codex's model list", letter, model)})
			continue
		}
		unlistedEfforts(letter, model, supported)
	}
	if t.DefaultModel != "" {
		if supported, listed := levels[t.DefaultModel]; !listed {
			fs = append(fs, finding{"warn", fmt.Sprintf("codex: default_model %s isn't in codex's model list", t.DefaultModel)})
		} else {
			unlistedEfforts("", t.DefaultModel, supported) // the digit-only commands
		}
	}
	if len(fs) == 0 {
		fs = []finding{{"ok", "codex: model letters match codex's model list"}}
	}
	return fs
}

// agyLevels are the efforts `agy models` suffixes its slugs with.
var agyLevels = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// cutAgyLevel splits a slug that names its own effort into the base slug
// and that effort, "" when it names none.
func cutAgyLevel(slug string) (base, level string) {
	for _, l := range agyLevels {
		if b, ok := strings.CutSuffix(slug, "-"+l); ok {
			return b, l
		}
	}
	return slug, ""
}

func agyFindings(cfg Config, run runner) []finding {
	t := cfg.Tools["agy"]
	out, err := run(t.Command, "models")
	// An empty list vouches for no letter, so it counts as a failed run.
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return []finding{{"note", "agy: model check skipped; `agy models` failed (it needs sign-in, and can fail outside an SSH or tmux session even when agy is signed in)"}}
	}
	// One "<slug>\t<display name>" per line, the slug usually ending in
	// its effort. No token of a display name looks like a slug.
	listed := map[string]bool{}
	for _, word := range strings.Fields(string(out)) {
		listed[word] = true
	}
	var fs []finding
	// check reports on what (a letter or default_model) naming model, whose
	// effort tokens are letter's.
	check := func(what, letter, model string) {
		efforts := letterEfforts(cfg, "agy", letter)
		if slices.ContainsFunc(agyLevels, func(level string) bool { return listed[model+"-"+level] }) {
			for _, e := range efforts {
				if !listed[model+"-"+e.level] {
					fs = append(fs, finding{"warn", fmt.Sprintf(
						"agy: %s%s asks %s for effort %q, which agy models doesn't list; agy drops the chosen model for an unsupported effort",
						t.Prefix, e.token, model, e.level)})
				}
			}
			return
		}
		if !listed[model] {
			fs = append(fs, finding{"warn", fmt.Sprintf("agy: %s isn't in agy's model list", what)})
			return
		}
		base, own := cutAgyLevel(model)
		var clash []string
		for _, e := range efforts {
			if own != "" && e.level != own {
				clash = append(clash, t.Prefix+e.token)
			}
		}
		if len(clash) > 0 {
			fs = append(fs, finding{"warn", fmt.Sprintf(
				"agy: %s already names an effort, so %s make agy drop the model; use %s and let the digit pick the effort",
				what, strings.Join(clash, ", "), base)})
		}
	}
	for _, letter := range sortedKeys(t.Models) {
		model := t.Models[letter].Model
		check(fmt.Sprintf("letter %s (%s)", letter, model), letter, model)
	}
	if t.DefaultModel != "" {
		check("default_model "+t.DefaultModel, "", t.DefaultModel) // the digit-only commands
	}
	if len(fs) == 0 {
		fs = []finding{{"ok", "agy: model letters match agy's model list"}}
	}
	return fs
}
