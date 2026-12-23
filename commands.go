package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// digitSpan renders sorted ladder digits compactly: "1-5" when
// contiguous, else "1,3,7". The byte arithmetic relies on every key
// being a single digit, which effortKeyRe in config.go enforces.
func digitSpan(digits []string) string {
	contiguous := len(digits) > 1
	for i := 1; i < len(digits); i++ {
		if digits[i][0] != digits[i-1][0]+1 {
			contiguous = false
			break
		}
	}
	if contiguous {
		return digits[0] + "-" + digits[len(digits)-1]
	}
	return strings.Join(digits, ",")
}

// effortsLegend is the MODELS header note that teaches the grammar
// once, instead of one row per effort token.
func effortsLegend(efforts map[string]string) string {
	digits := sortedKeys(efforts)
	if len(digits) == 0 {
		return "letter alone = model"
	}
	if len(digits) == 1 {
		return fmt.Sprintf("letter alone = model, +digit %s = effort %s", digits[0], efforts[digits[0]])
	}
	return fmt.Sprintf("letter alone = model, +digit %s = effort %s..%s",
		digitSpan(digits), efforts[digits[0]], efforts[digits[len(digits)-1]])
}

func tokensOf(cfg Config, tool string) []string {
	var tokens []string
	t := cfg.Tools[tool]
	digits := sortedKeys(cfg.ladder(tool))
	if t.takesEffort() {
		tokens = append(tokens, digits...)
	}
	for letter, spec := range t.Models {
		tokens = append(tokens, letter)
		if spec.Efforts && t.takesEffort() {
			for _, d := range digits {
				tokens = append(tokens, letter+d)
			}
		}
	}
	seen := make(map[string]bool, len(tokens))
	for _, tok := range tokens {
		seen[tok] = true
	}
	for name := range t.Profiles {
		if !seen[name] { // a profile shadowing a grammar token is one shortcut, not two
			tokens = append(tokens, name)
		}
	}
	sort.Strings(tokens)
	return tokens
}

// viewContext carries everything the list and show renderers need,
// assembled once per command so the renderers stay pure and testable.
type viewContext struct {
	cfg          Config
	st           ProjectStatus
	globalPath   string // loaded global config path (show's source line)
	dir          string // link dir being inspected
	clauPath     string // this binary for isOwned ("" if unknown)
	goos         string
	projModels   map[string]bool // model letters the project file declares
	projProfiles map[string]bool // profile names the project file declares
	globalTokens map[string]bool // tokens `clau link` would create (global set)
	projEfforts  bool            // the project file declares a non-empty [efforts]
	pal          palette
}

func (vc viewContext) linked(token string) bool {
	return isOwned(filepath.Join(vc.dir, linkFileName("c"+token, vc.goos)), vc.clauPath)
}

// tokenSource reports where a token's effective definition comes from:
// "project" for profiles the project file declares, for grammar tokens
// of project-declared model letters, and for every digit token when the
// project declares [efforts] (it replaces the whole ladder, so even a
// digit the global ladder also had is the project's), else "global".
// A profile the project does not declare is global whatever its name
// looks like: profiles beat the grammar in resolveToken, so the digit
// rules never apply to one.
func (vc viewContext) tokenSource(token string) string {
	if vc.projProfiles[token] {
		return "project"
	}
	if _, ok := vc.cfg.Tools["claude"].Profiles[token]; ok {
		return "global"
	}
	letters := token
	digit := false
	if last := token[len(token)-1]; last >= '0' && last <= '9' {
		letters = token[:len(token)-1]
		digit = true
	}
	if vc.projModels[letters] || (digit && vc.projEfforts) {
		return "project"
	}
	return "global"
}

// joinBadges dim-joins non-empty annotation parts with " · ".
func joinBadges(pal palette, parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, pal.dim+" · "+pal.reset)
}

// rowBadges renders the annotations after a row's model cell. Missing
// links are a yellow warning only when `clau link` could fix them;
// project-only tokens get the argument-style launch hint instead.
func rowBadges(token string, project, linkable, linked bool, pal palette) string {
	var parts []string
	if project {
		parts = append(parts, pal.dim+"project"+pal.reset)
	}
	if !linked {
		if linkable {
			parts = append(parts, pal.yellow+"not linked — run clau link"+pal.reset)
		} else {
			parts = append(parts, pal.dim+"c "+token+pal.reset)
		}
	}
	return joinBadges(pal, parts...)
}

// profileCell is the middle column of a profile row: the recall anchor.
func profileCell(p Profile, pal palette) string {
	switch {
	case p.Model == "":
		return pal.dim + "(env/flags)" + pal.reset
	case p.Effort != "":
		return p.Model + " " + pal.dim + "(" + p.Effort + ")" + pal.reset
	}
	return p.Model
}

// familyStates aggregates link state over a model letter's grammar
// family as `clau link` manages it: the letter plus the digit tokens in
// the global set. Linkable when any of those is global, linked when
// every one has its command. The effective ladder is deliberately not
// consulted: link is global-only, so under a project [efforts]
// replacement it would warn forever about commands link never creates
// while missing the global ones it prunes. A project-only digit token
// shows up in the footer count and in `clau show`, not on the row.
// A profile named like a digit token (o5, o7) is skipped: it wins
// resolution, so its command is the profile row's to warn about.
func familyStates(letter string, vc viewContext) (linkable, linked bool) {
	toks := []string{letter}
	for d := '1'; d <= '9'; d++ {
		t := letter + string(d)
		if _, isProfile := vc.cfg.Tools["claude"].Profiles[t]; isProfile {
			continue
		}
		if vc.globalTokens[t] {
			toks = append(toks, t)
		}
	}
	linked = true
	for _, t := range toks {
		if vc.globalTokens[t] {
			linkable = true
		}
		if !vc.linked(t) {
			linked = false
		}
	}
	return linkable, linked
}

// listRowV is one row of the sectioned list: token, recall cell, badges.
type listRowV struct{ token, cell, badges string }

// renderSection aligns a section's rows by visible width (ANSI codes in
// cells make tabwriter miscount, so padding is manual).
func renderSection(header string, rows []listRowV, pal palette) []string {
	lines := []string{header}
	tokW, cellW := 0, 0
	for _, r := range rows {
		if n := visibleLen(r.token); n > tokW {
			tokW = n
		}
		if n := visibleLen(r.cell); n > cellW {
			cellW = n
		}
	}
	for _, r := range rows {
		line := "  " + padCell(pal.cyan+r.token+pal.reset, tokW) + "  " +
			padCell(r.cell, cellW) + "   " + r.badges
		lines = append(lines, strings.TrimRight(line, " "))
	}
	return lines
}

// footerLine summarizes link health: linkable commands are the whole
// global token set (what `clau link` creates and prunes, whether or not
// the project layer still exposes them); effective tokens outside that
// set are project-only.
func footerLine(vc viewContext) string {
	linkable, linked, projectOnly := 0, 0, 0
	for t := range vc.globalTokens {
		linkable++
		if vc.linked(t) {
			linked++
		}
	}
	for _, t := range tokensOf(vc.cfg, "claude") {
		if !vc.globalTokens[t] {
			projectOnly++
		}
	}
	dir := contractHome(vc.dir)
	var b strings.Builder
	if linked == linkable {
		b.WriteString(vc.pal.dim + fmt.Sprintf("all %d commands linked in %s", linkable, dir) + vc.pal.reset)
	} else {
		b.WriteString(vc.pal.yellow + fmt.Sprintf("%d of %d commands linked in %s — run clau link", linked, linkable, dir) + vc.pal.reset)
	}
	if projectOnly > 0 {
		b.WriteString(vc.pal.dim + fmt.Sprintf(" · %d project-only", projectOnly) + vc.pal.reset)
	}
	b.WriteString(vc.pal.dim + " · details: clau show <token>" + vc.pal.reset)
	return b.String()
}

// listView renders the whole sectioned list as lines.
func listView(vc viewContext) []string {
	pal := vc.pal
	var out []string

	if vc.st.Path != "" {
		state := pal.green + "(trusted)" + pal.reset
		switch {
		case vc.st.Changed:
			state = pal.bold + pal.yellow + "(changed, NOT applied — run `clau trust` to re-allow)" + pal.reset
		case !vc.st.Trusted:
			state = pal.bold + pal.yellow + "(NOT trusted, NOT applied — run `clau trust`)" + pal.reset
		}
		out = append(out, "project: "+vc.st.Path+" "+state, "")
	}

	claude := vc.cfg.Tools["claude"]
	var mrows []listRowV
	for _, letter := range sortedKeys(claude.Models) {
		spec := claude.Models[letter]
		linkable, linked := familyStates(letter, vc)
		note := ""
		if !spec.Efforts {
			note = pal.dim + "no effort digits" + pal.reset
		}
		badges := joinBadges(pal, note,
			rowBadges(letter, vc.projModels[letter], linkable, linked, pal))
		mrows = append(mrows, listRowV{token: letter, cell: spec.Model, badges: badges})
	}
	header := pal.bold + "MODELS" + pal.reset + "    " +
		pal.dim + effortsLegend(vc.cfg.ladder("claude")) + pal.reset
	out = append(out, renderSection(header, mrows, pal)...)

	groups := map[string][]string{}
	for name, p := range claude.Profiles {
		groups[p.Extends] = append(groups[p.Extends], name)
	}
	profileRow := func(name string) listRowV {
		p := claude.Profiles[name]
		return listRowV{
			token: name,
			cell:  profileCell(p, pal),
			badges: rowBadges(name, vc.projProfiles[name],
				vc.globalTokens[name], vc.linked(name), pal),
		}
	}
	for _, base := range sortedKeys(groups) {
		if base == "" {
			continue
		}
		sort.Strings(groups[base])
		var rows []listRowV
		for _, name := range groups[base] {
			rows = append(rows, profileRow(name))
		}
		header := pal.bold + strings.ToUpper(base) + pal.reset + "  " + pal.dim + "base" + pal.reset
		out = append(out, "")
		out = append(out, renderSection(header, rows, pal)...)
	}
	if names := groups[""]; len(names) > 0 {
		sort.Strings(names)
		var rows []listRowV
		for _, name := range names {
			rows = append(rows, profileRow(name))
		}
		out = append(out, "")
		out = append(out, renderSection(pal.bold+"PROFILES"+pal.reset, rows, pal)...)
	}

	out = append(out, "", footerLine(vc))
	return out
}

// maskedEnvName reports whether an env var's value must render masked:
// any _-separated segment equal to TOKEN, KEY, SECRET, or PASSWORD.
// Plural segments (TOKENS) stay visible — they are sizes, not secrets.
func maskedEnvName(name string) bool {
	for _, seg := range strings.Split(strings.ToUpper(name), "_") {
		switch seg {
		case "TOKEN", "KEY", "SECRET", "PASSWORD":
			return true
		}
	}
	return false
}

// uniquePrefixMatch returns the single token arg prefixes, or "".
func uniquePrefixMatch(cfg Config, arg string) string {
	match := ""
	for _, t := range tokensOf(cfg, "claude") {
		if strings.HasPrefix(t, arg) {
			if match != "" {
				return ""
			}
			match = t
		}
	}
	return match
}

// kindLine explains what shape of shortcut a resolvable token is.
func kindLine(vc viewContext, token string) string {
	cfg := vc.cfg
	claude := cfg.Tools["claude"]
	if p, ok := claude.Profiles[token]; ok {
		if p.Extends != "" {
			return "profile " + vc.pal.dim + "· extends base: " + p.Extends + vc.pal.reset
		}
		return "profile"
	}
	if spec, ok := claude.Models[token]; ok {
		if !spec.Efforts {
			return fmt.Sprintf("model letter: %s · no effort digits", spec.Model)
		}
		return fmt.Sprintf("model letter: %s · effort digits %s",
			spec.Model, digitSpan(sortedKeys(cfg.ladder("claude"))))
	}
	d := string(token[len(token)-1])
	letter := token[:len(token)-1]
	if letter == "" {
		model := claude.Name + "'s default model"
		if claude.DefaultModel != "" {
			model = claude.DefaultModel + " (default_model)"
		}
		return fmt.Sprintf("digit alone: %s + %s (effort %s)", model, d, cfg.ladder("claude")[d])
	}
	return fmt.Sprintf("grammar: %s (%s) + %s (effort %s)",
		letter, claude.Models[letter].Model, d, cfg.ladder("claude")[d])
}

// showView renders everything about one token. The error message is
// ready for fatal() verbatim.
func showView(vc viewContext, arg string) ([]string, error) {
	pal := vc.pal
	token := arg
	res, found, err := resolveToken(vc.cfg, "claude", token)
	if !found && err == nil && len(arg) > 1 && strings.HasPrefix(arg, "c") {
		if r2, f2, e2 := resolveToken(vc.cfg, "claude", arg[1:]); f2 {
			token, res, found, err = arg[1:], r2, f2, e2
		}
	}
	if err != nil {
		return nil, err
	}
	if !found {
		msg := fmt.Sprintf("unknown token %q", arg)
		if hint := uniquePrefixMatch(vc.cfg, arg); hint != "" {
			msg += fmt.Sprintf(" — did you mean %q?", hint)
		}
		return nil, fmt.Errorf("%s; run `clau list` to see every token", msg)
	}

	row := func(label, value string) string {
		return fmt.Sprintf("  %-8s  %s", label, value)
	}
	out := []string{pal.cyan + token + pal.reset + " → c" + token}
	out = append(out, row("kind", kindLine(vc, token)))

	src := "global (" + contractHome(vc.globalPath) + ")"
	if vc.tokenSource(token) == "project" {
		src = "project (" + vc.st.Path + ")"
	}
	out = append(out, row("source", src))

	command := "c" + token
	linkPath := filepath.Join(vc.dir, linkFileName(command, vc.goos))
	switch {
	case isOwned(linkPath, vc.clauPath):
		out = append(out, row("linked", "yes → "+contractHome(linkPath)))
	case vc.globalTokens[token]:
		out = append(out, row("linked", "no "+pal.yellow+"— run clau link"+pal.reset))
	default:
		out = append(out, row("linked", "no "+pal.dim+"— project shortcuts launch as c "+token+pal.reset))
	}

	target, args := launchArgv(vc.cfg, res, nil)
	out = append(out, row("launches", strings.Join(append([]string{target}, args...), " ")))

	for i, k := range sortedKeys(res.Env) {
		v := res.Env[k]
		if maskedEnvName(k) {
			v = "•••"
		}
		label := ""
		if i == 0 {
			label = "env"
		}
		out = append(out, row(label, k+"="+v))
	}
	return out, nil
}

func cmdList(args []string) {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	tokens := fs.Bool("tokens", false, "print bare tokens only")
	dir := fs.String("dir", defaultLinkDir(), "directory checked for links")
	parseFlagsOnly(fs, args, "clau list [--tokens] [--dir DIR]")
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	cfg, st, err := loadEffectiveConfig(cwd, false)
	if err != nil {
		fatal("%v", err)
	}
	if *tokens {
		for _, t := range tokensOf(cfg, "claude") {
			fmt.Println(t)
		}
		return
	}
	for _, line := range listView(newViewContext(cfg, st, *dir)) {
		fmt.Println(line)
	}
}

func cmdShow(args []string) {
	fs := flag.NewFlagSet("show", flag.ExitOnError)
	dir := fs.String("dir", defaultLinkDir(), "directory checked for links")
	// flag stops at the first non-flag, so set each token aside and keep
	// parsing: --dir then works on either side of the token.
	fs.Parse(args)
	var tokens []string
	for fs.NArg() > 0 {
		tokens = append(tokens, fs.Arg(0))
		fs.Parse(fs.Args()[1:])
	}
	if len(tokens) != 1 {
		fatal("usage: clau show <token> [--dir DIR]")
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	cfg, st, err := loadEffectiveConfig(cwd, false)
	if err != nil {
		fatal("%v", err)
	}
	lines, err := showView(newViewContext(cfg, st, *dir), tokens[0])
	if err != nil {
		fatal("%v", err)
	}
	for _, l := range lines {
		fmt.Println(l)
	}
}

// newViewContext assembles the renderer inputs from the loaded config
// and the live environment (TTY, links, project declarations).
func newViewContext(cfg Config, st ProjectStatus, dir string) viewContext {
	vc := viewContext{
		cfg: cfg, st: st, globalPath: configPath(), dir: dir, goos: runtime.GOOS,
		pal: newPalette(colorChoice(stdoutIsTTY(), runtime.GOOS, os.Getenv)),
	}
	if p, err := clauExecutable(); err == nil {
		vc.clauPath = p
	}
	globalCfg := cfg
	if st.Applied {
		if g, err := loadConfig(configPath()); err == nil {
			globalCfg = g
		}
		vc.projModels, vc.projProfiles, vc.projEfforts, _ = projectDeclarations(st.Path)
	}
	vc.globalTokens = map[string]bool{}
	for _, t := range tokensOf(globalCfg, "claude") {
		vc.globalTokens[t] = true
	}
	return vc
}

const starterConfig = `# clau configuration — https://github.com/usmanbashir/clau
# Shortcut grammar: <letter><digit>. Letters come from [models]; the digit
# 1..5 maps to effort low medium high xhigh max. co5 = opus at max effort.

# Binary to exec (name on PATH or absolute path). Default: claude
#claude = "claude"

[models]
o = "opus"
s = "sonnet"
f = "fable"
h = "haiku"
# Add your own — one line yields <letter>, <letter>1..5 and, after
# "clau link", their commands. The model must be one your backend
# serves; for another backend use a profile (see below).
#g = "glm-5.2"
# A model without effort support opts out of the digits — clau then
# rejects k1..k5 rather than let claude drop the effort silently:
#k = { model = "kimi", efforts = false }

# The digit ladder is configurable too — a non-empty [efforts] table
# maps digits 1..9 to --effort values and replaces the default five:
#[efforts]
#1 = "low"
#2 = "medium"
#3 = "high"
#4 = "xhigh"
#5 = "max"

# Profiles: named shortcuts carrying flags and env.
# Run "clau link" after editing to sync shortcut commands.

# Persona:
#[profiles.rev]
#model = "opus"
#effort = "high"
#flags = ["--append-system-prompt", "You are a meticulous code reviewer."]

# Cheap one-shot pipeline tool:
#[profiles.q]
#model = "haiku"
#flags = ["-p", "--max-budget-usd", "0.25"]

# LLM gateway / account switch:
#[profiles.work]
#env = { ANTHROPIC_BASE_URL = "https://gateway.corp.example" }

# Local backend — anything speaking the Anthropic Messages API works
# (Ollama, LM Studio, LiteLLM): https://code.claude.com/docs/en/llm-gateway
# Shared backend settings live in [bases]; profiles opt in with
# extends. A base is never a command itself. env merges per key,
# flags concatenate (base's first), model/effort/claude fill in where
# the profile leaves them unset.
# BASE_URL carries no /v1 suffix; the auth token is a throwaway the
# server ignores, Claude Code just needs one set; DEFAULT_HAIKU_MODEL keeps
# background tasks on the local model too.
#[bases.ollama]
#flags = ["--bare", "--strict-mcp-config"]  # small models drown in big context
#[bases.ollama.env]
#ANTHROPIC_BASE_URL = "http://localhost:11434"
#ANTHROPIC_AUTH_TOKEN = "ollama"

#[profiles.gem]
#extends = "ollama"
#model = "gemma4:12b"
#env = { ANTHROPIC_DEFAULT_HAIKU_MODEL = "gemma4:12b" }

#[profiles.qwen]
#extends = "ollama"
#model = "qwen3.6:27b"
#env = { ANTHROPIC_DEFAULT_HAIKU_MODEL = "qwen3.6:27b" }

# Lean startup (skip hooks, MCP, plugins):
#[profiles.lean]
#flags = ["--bare", "--strict-mcp-config"]
`

func cmdInit(args []string) {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	force := fs.Bool("force", false, "overwrite an existing config")
	parseFlagsOnly(fs, args, "clau init [--force]")
	path := configPath()
	if _, err := os.Stat(path); err == nil && !*force {
		fatal("%s already exists (use --force to overwrite)", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fatal("%v", err)
	}
	if err := os.WriteFile(path, []byte(starterConfig), 0o644); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("wrote %s\n", path)
}

type finding struct {
	Level string // "ok", "warn", "fail"
	Msg   string
}

func doctorFindings(cfg Config, cfgErr error, dir, clauPath, goos string) []finding {
	if cfgErr != nil {
		return []finding{{"fail", fmt.Sprintf("config: %v", cfgErr)}}
	}
	var fs []finding
	fs = append(fs, finding{"ok", fmt.Sprintf("config: %s", configPath())})
	claude := cfg.Tools["claude"]
	if _, err := exec.LookPath(claude.Command); err != nil {
		fs = append(fs, finding{"fail", fmt.Sprintf("exec target %q not found on PATH", claude.Command)})
	} else {
		fs = append(fs, finding{"ok", fmt.Sprintf("exec target %q found", claude.Command)})
	}
	if !dirOnPath(dir) {
		fs = append(fs, finding{"warn", fmt.Sprintf("link dir %s is not on PATH", dir)})
	} else {
		fs = append(fs, finding{"ok", fmt.Sprintf("link dir %s is on PATH", dir)})
	}
	bare := claude
	bare.Profiles = nil
	grammar := Config{Efforts: cfg.Efforts, Tools: map[string]Tool{"claude": bare}}
	for _, name := range sortedKeys(claude.Profiles) {
		if _, found, _ := resolveToken(grammar, "claude", name); found {
			fs = append(fs, finding{"warn", fmt.Sprintf("profile %q shadows grammar token %q", name, name)})
		}
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			name := strings.TrimSuffix(e.Name(), ".cmd")
			if name == "clau" || name == "" {
				continue
			}
			path := filepath.Join(dir, e.Name())
			if !isOwned(path, clauPath) {
				continue
			}
			t, token, ok := toolForCommand(cfg, name)
			why := ""
			switch {
			case !ok:
				why = fmt.Sprintf("no tool uses the prefix %q", name[:1])
			case !t.Enabled:
				why = t.Name + " is disabled"
			case token == "":
				// The bare prefix: the tool's launcher.
			default:
				if _, found, err := resolveToken(cfg, t.Name, token); !found || err != nil {
					why = fmt.Sprintf("token %q no longer resolves", token)
				}
			}
			if why != "" {
				fs = append(fs, finding{"warn", fmt.Sprintf("stale link %s (%s); run `clau link`", e.Name(), why)})
			}
		}
	}
	for _, name := range linkNames(cfg) {
		if foreign := foreignInPath(name, dir, clauPath, goos); foreign != "" {
			fs = append(fs, finding{"warn", fmt.Sprintf("command %s would collide with %s", name, foreign)})
		}
	}
	return fs
}

// projectFindings reports the project layer's state for doctor. Nothing
// here is a "fail": an untrusted file blocking launches is the designed
// safe state, not a broken installation.
func projectFindings(st ProjectStatus, store map[string]string, corrupt bool) []finding {
	var fs []finding
	if corrupt {
		fs = append(fs, finding{"warn", fmt.Sprintf("trust store %s is unreadable; treating it as empty", trustPath())})
	}
	switch {
	case st.Path == "":
		fs = append(fs, finding{"ok", "no project config in effect"})
	case st.Applied:
		fs = append(fs, finding{"ok", fmt.Sprintf("project config %s trusted and applied", st.Path)})
		if models, profiles, _, err := projectDeclarations(st.Path); err == nil {
			var parts []string
			if len(models) > 0 {
				keys := make([]string, 0, len(models))
				for k := range models {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				parts = append(parts, "models: "+strings.Join(keys, ", "))
			}
			if len(profiles) > 0 {
				names := make([]string, 0, len(profiles))
				for n := range profiles {
					names = append(names, n)
				}
				sort.Strings(names)
				parts = append(parts, "profiles: "+strings.Join(names, ", "))
			}
			if len(parts) > 0 {
				fs = append(fs, finding{"ok", "project layer defines " + strings.Join(parts, "; ")})
			}
		}
	case st.Changed:
		fs = append(fs, finding{"warn", fmt.Sprintf("project config %s changed since it was trusted; launches will fail until `clau trust`", st.Path)})
	default:
		fs = append(fs, finding{"warn", fmt.Sprintf("project config %s is not trusted; launches will fail until `clau trust`", st.Path)})
	}
	paths := make([]string, 0, len(store))
	for p := range store {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			fs = append(fs, finding{"warn", fmt.Sprintf("trust entry for missing file %s", p)})
		}
	}
	return fs
}

func cmdDoctor(args []string) {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	dir := fs.String("dir", defaultLinkDir(), "directory checked for links")
	parseFlagsOnly(fs, args, "clau doctor [--dir DIR]")
	cfg, cfgErr := loadConfig(configPath())
	clauPath, err := clauExecutable()
	if err != nil {
		clauPath = ""
	}
	findings := doctorFindings(cfg, cfgErr, *dir, clauPath, runtime.GOOS)
	if cfgErr == nil {
		if cwd, err := os.Getwd(); err == nil {
			if _, st, effErr := loadEffectiveConfig(cwd, false); effErr != nil {
				findings = append(findings, finding{"fail", fmt.Sprintf("project config: %v", effErr)})
			} else {
				store, corrupt := loadTrust(trustPath())
				findings = append(findings, projectFindings(st, store, corrupt)...)
			}
		}
	}
	failed := false
	for _, f := range findings {
		fmt.Printf("%-4s %s\n", strings.ToUpper(f.Level), f.Msg)
		if f.Level == "fail" {
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}

func cmdTrust(args []string) {
	fs := flag.NewFlagSet("trust", flag.ExitOnError)
	show := fs.Bool("show", false, "print the project config instead of trusting it")
	parseFlagsOnly(fs, args, "clau trust [--show]")
	cwd, err := os.Getwd()
	if err != nil {
		fatal("%v", err)
	}
	proj := discoverProject(cwd)
	if proj == "" {
		fatal("no .clau.toml found from %s upward", cwd)
	}
	if *show {
		data, err := os.ReadFile(proj)
		if err != nil {
			fatal("%v", err)
		}
		fmt.Printf("-- %s\n", proj)
		os.Stdout.Write(data)
		return
	}
	global, err := loadConfig(configPath())
	if err != nil {
		fatal("%v", err)
	}
	data, err := os.ReadFile(proj)
	if err != nil {
		fatal("%v", err)
	}
	if _, err := applyConfigData(global, proj, data, true); err != nil {
		fatal("refusing to trust: %v", err)
	}
	hash := hashBytes(data)
	store, corrupt := loadTrust(trustPath())
	if corrupt {
		fmt.Fprintf(os.Stderr, "clau: trust store was unreadable; rewriting %s\n", trustPath())
	}
	store[proj] = hash
	if err := saveTrust(trustPath(), store); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("trusted %s (%s)\n", proj, hash[:12])
}

func cmdUntrust(args []string) {
	cwd, err := os.Getwd()
	if err != nil {
		fatal("%v", err)
	}
	proj := discoverProject(cwd)
	if proj == "" {
		fatal("no .clau.toml found from %s upward", cwd)
	}
	store, _ := loadTrust(trustPath())
	if _, ok := store[proj]; !ok {
		fatal("%s is not in the trust store", proj)
	}
	delete(store, proj)
	if err := saveTrust(trustPath(), store); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("untrusted %s\n", proj)
}
