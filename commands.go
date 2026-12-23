package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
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
	cfg           Config
	st            ProjectStatus
	globalPath    string // loaded global config path (show's source line)
	dir, clauPath string // link dir being inspected; this binary for isOwned ("" if unknown)
	goos          string
	proj          projectDecl
	projTools     map[string]bool // tools that only the project file defines
	globalCmds    map[string]bool // the commands `clau link` makes from the global config (tokenCommands)
	installed     map[string]bool // command → on PATH, for every tool's and profile's binary
	pal           palette
}

func (vc viewContext) linked(command string) bool {
	return isOwned(filepath.Join(vc.dir, linkFileName(command, vc.goos)), vc.clauPath)
}

// tokenSource reports where a token of tool's effective definition comes
// from: "project" for every token of a tool only the project defines,
// for profiles the project file declares, for grammar tokens of
// project-declared model letters, and for every digit token when the
// tool's ladder is the project's (a non-empty efforts table replaces the
// whole ladder, so even a digit the global ladder also had is the
// project's), else "global". A profile the project does not declare is
// global whatever its name looks like: profiles beat the grammar in
// resolveToken, so the digit rules never apply to one.
func (vc viewContext) tokenSource(tool, token string) string {
	if vc.projTools[tool] {
		return "project"
	}
	decl := vc.proj.Tools[tool]
	if decl.Profiles[token] {
		return "project"
	}
	if _, ok := vc.cfg.Tools[tool].Profiles[token]; ok {
		return "global"
	}
	letters := token
	digit := false
	if last := token[len(token)-1]; last >= '0' && last <= '9' {
		letters = token[:len(token)-1]
		digit = true
	}
	projectLadder := decl.Efforts || (vc.proj.Efforts && len(vc.cfg.Tools[tool].Efforts) == 0)
	if decl.Models[letters] || (digit && projectLadder) {
		return "project"
	}
	return "global"
}

// launchHint is how a token without its own command launches: through
// the tool's bare prefix, or through clau for a tool only the project
// defines, which is never linked. clau reads a Claude token first, so
// the hint says when that takes the word.
func (vc viewContext) launchHint(tool, token string) string {
	prefix := vc.cfg.Tools[tool].Prefix
	if vc.projTools[tool] {
		hint := "clau " + prefix + token
		if _, claudeReading, _ := resolveToken(vc.cfg, "claude", prefix+token); claudeReading {
			hint += " launches claude"
		}
		return hint
	}
	return prefix + " " + token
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
// project-only tokens get hint, how they launch, instead.
func rowBadges(hint string, project, linkable, linked bool, pal palette) string {
	var parts []string
	if project {
		parts = append(parts, pal.dim+"project"+pal.reset)
	}
	if !linked {
		if linkable {
			parts = append(parts, pal.yellow+"not linked — run clau link"+pal.reset)
		} else {
			parts = append(parts, pal.dim+hint+pal.reset)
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

// familyStates aggregates link state over one of tool's grammar
// families as `clau link` manages it: the model letter plus the digit
// tokens in the global set, or for letter "" the digit-only tokens in
// the global set. Linkable when any of those is global, linked when
// every one has its command. The effective ladder is deliberately not
// consulted: link is global-only, so under a project [efforts]
// replacement it would warn forever about commands link never creates
// while missing the global ones it prunes. A project-only digit token
// shows up in the footer count and in `clau show`, not on the row.
// A profile named like a digit token (o5, o7) is skipped: it wins
// resolution, so its command is the profile row's to warn about.
func familyStates(tool, letter string, vc viewContext) (linkable, linked bool) {
	t := vc.cfg.Tools[tool]
	var cmds []string
	if letter != "" {
		cmds = append(cmds, t.Prefix+letter)
	}
	for d := '1'; d <= '9'; d++ {
		tok := letter + string(d)
		if _, isProfile := t.Profiles[tok]; isProfile {
			continue
		}
		if vc.globalCmds[t.Prefix+tok] {
			cmds = append(cmds, t.Prefix+tok)
		}
	}
	linked = true
	for _, c := range cmds {
		if vc.globalCmds[c] {
			linkable = true
		}
		if !vc.linked(c) {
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

// tokenCommands is the set of commands `clau link` makes for cfg's
// tokens, bare prefixes aside: those whose own binary (a profile's, else
// the tool's) installed accepts, as syncLinks checks them.
func tokenCommands(cfg Config, installed func(command string) bool) map[string]bool {
	cmds := map[string]bool{}
	for _, e := range linkEntries(cfg) {
		if e.Name != cfg.Tools[e.Tool].Prefix && installed(e.Command) {
			cmds[e.Name] = true
		}
	}
	return cmds
}

// footerLine summarizes link health: linkable commands are the whole
// global command set (what `clau link` creates and prunes, whether or not
// the project layer still exposes them); effective commands with an
// installed binary outside that set are project-only.
func footerLine(vc viewContext) string {
	linkable, linked, projectOnly := 0, 0, 0
	for c := range vc.globalCmds {
		linkable++
		if vc.linked(c) {
			linked++
		}
	}
	for c := range tokenCommands(vc.cfg, func(command string) bool { return vc.installed[command] }) {
		if !vc.globalCmds[c] {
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
	b.WriteString(vc.pal.dim + " · details: clau show <prefix><token>" + vc.pal.reset)
	return b.String()
}

// listView renders the whole sectioned list as lines: the project
// header, one group per tool, and the footer.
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

	for i, name := range vc.cfg.toolNames() {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, toolGroup(vc, name)...)
	}

	out = append(out, "", footerLine(vc))
	return out
}

// toolGroup renders one tool's part of the list: a heading and its
// MODELS, base and PROFILES sections, or a single dim line for a tool
// that is disabled or not installed. Under an uninstalled tool's line
// come only the profiles that launch an installed binary of their own.
func toolGroup(vc viewContext, name string) []string {
	pal := vc.pal
	t := vc.cfg.Tools[name]
	head := name + " · prefix " + t.Prefix
	if !t.Enabled {
		return []string{pal.dim + head + " · disabled" + pal.reset}
	}
	if !vc.installed[t.Command] {
		runnable := map[string]Profile{}
		for pname, p := range t.Profiles {
			if p.Command != "" && vc.installed[p.Command] {
				runnable[pname] = p
			}
		}
		line := pal.dim + head + " · not installed (" + t.Command + " not on PATH)" + pal.reset
		return joinSections(line, profileSections(vc, name, runnable))
	}
	heading := pal.bold + name + pal.reset + pal.dim + " · prefix " + t.Prefix
	if vc.projTools[name] {
		heading += " · project"
	}
	heading += pal.reset
	return joinSections(heading, append(modelSections(vc, name), profileSections(vc, name, t.Profiles)...))
}

// joinSections puts sections under heading, a blank line between them.
func joinSections(heading string, sections [][]string) []string {
	out := []string{heading}
	for i, sec := range sections {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, sec...)
	}
	return out
}

// modelSections is tool name's MODELS section, or none when it has no rows.
func modelSections(vc viewContext, name string) [][]string {
	pal := vc.pal
	t := vc.cfg.Tools[name]
	var mrows []listRowV
	ladder := vc.cfg.ladder(name)
	if !t.takesEffort() {
		ladder = nil
	}
	if digits := sortedKeys(ladder); len(digits) > 0 {
		cell := pal.dim + "(" + name + "'s default)" + pal.reset
		if t.DefaultModel != "" {
			cell = t.DefaultModel + " " + pal.dim + "(default_model)" + pal.reset
		}
		linkable, linked := familyStates(name, "", vc)
		project := vc.tokenSource(name, digits[0]) == "project"
		mrows = append(mrows, listRowV{token: digitSpan(digits), cell: cell,
			badges: rowBadges(vc.launchHint(name, digits[0]), project, linkable, linked, pal)})
	}
	for _, letter := range sortedKeys(t.Models) {
		spec := t.Models[letter]
		linkable, linked := familyStates(name, letter, vc)
		note := ""
		if !spec.Efforts && t.takesEffort() {
			note = pal.dim + "no effort digits" + pal.reset
		}
		project := vc.projTools[name] || vc.proj.Tools[name].Models[letter]
		badges := joinBadges(pal, note,
			rowBadges(vc.launchHint(name, letter), project, linkable, linked, pal))
		mrows = append(mrows, listRowV{token: letter, cell: spec.Model, badges: badges})
	}
	if len(mrows) == 0 {
		return nil
	}
	header := pal.bold + "MODELS" + pal.reset + "    " + pal.dim + effortsLegend(ladder) + pal.reset
	return [][]string{renderSection(header, mrows, pal)}
}

// profileSections renders those of tool name's profiles: a section per
// base they extend, then PROFILES for the rest.
func profileSections(vc viewContext, name string, profiles map[string]Profile) [][]string {
	pal := vc.pal
	t := vc.cfg.Tools[name]
	var sections [][]string
	groups := map[string][]string{}
	for pname, p := range profiles {
		groups[p.Extends] = append(groups[p.Extends], pname)
	}
	profileRows := func(names []string) []listRowV {
		sort.Strings(names)
		var rows []listRowV
		for _, pname := range names {
			p := profiles[pname]
			hint := vc.launchHint(name, pname)
			if p.Command != "" && !vc.installed[p.Command] {
				hint = p.Command + " not on PATH" // link skips it, and it can't launch
			}
			rows = append(rows, listRowV{
				token: pname,
				cell:  profileCell(p, pal),
				badges: rowBadges(hint, vc.tokenSource(name, pname) == "project",
					vc.globalCmds[t.Prefix+pname], vc.linked(t.Prefix+pname), pal),
			})
		}
		return rows
	}
	for _, base := range sortedKeys(groups) {
		if base == "" {
			continue
		}
		header := pal.bold + strings.ToUpper(base) + pal.reset + "  " + pal.dim + "base" + pal.reset
		sections = append(sections, renderSection(header, profileRows(groups[base]), pal))
	}
	if names := groups[""]; len(names) > 0 {
		sections = append(sections, renderSection(pal.bold+"PROFILES"+pal.reset, profileRows(names), pal))
	}
	return sections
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

// uniquePrefixMatch returns the single Claude token or command name arg
// prefixes, or "". Command names are every tool's, bare prefixes aside.
func uniquePrefixMatch(cfg Config, arg string) string {
	candidates := map[string]bool{}
	for _, t := range tokensOf(cfg, "claude") {
		candidates[t] = true
	}
	for _, name := range cfg.toolNames() {
		for _, t := range tokensOf(cfg, name) {
			candidates[cfg.Tools[name].Prefix+t] = true
		}
	}
	match := ""
	for c := range candidates {
		if strings.HasPrefix(c, arg) {
			if match != "" {
				return ""
			}
			match = c
		}
	}
	return match
}

// kindLine explains what shape of shortcut a resolvable token of tool is.
func kindLine(vc viewContext, tool, token string) string {
	cfg := vc.cfg
	t := cfg.Tools[tool]
	if p, ok := t.Profiles[token]; ok {
		if p.Extends != "" {
			return "profile " + vc.pal.dim + "· extends base: " + p.Extends + vc.pal.reset
		}
		return "profile"
	}
	if spec, ok := t.Models[token]; ok {
		if !spec.Efforts || !t.takesEffort() {
			return fmt.Sprintf("model letter: %s · no effort digits", spec.Model)
		}
		return fmt.Sprintf("model letter: %s · effort digits %s",
			spec.Model, digitSpan(sortedKeys(cfg.ladder(tool))))
	}
	d := string(token[len(token)-1])
	letter := token[:len(token)-1]
	if letter == "" {
		model := t.Name + "'s default model"
		if t.DefaultModel != "" {
			model = t.DefaultModel + " (default_model)"
		}
		return fmt.Sprintf("digit alone: %s + %s (effort %s)", model, d, cfg.ladder(tool)[d])
	}
	return fmt.Sprintf("grammar: %s (%s) + %s (effort %s)",
		letter, t.Models[letter].Model, d, cfg.ladder(tool)[d])
}

// showView renders everything about one Claude token or command name,
// read as resolveArg reads it. The error message is ready for fatal()
// verbatim.
func showView(vc viewContext, arg string) ([]string, error) {
	pal := vc.pal
	res, found, err := resolveArg(vc.cfg, arg)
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
	t := vc.cfg.Tools[res.Tool]
	var notes []string
	token := arg
	if _, claudeReading, _ := resolveToken(vc.cfg, "claude", arg); claudeReading {
		// The word may also be another command; the Claude reading wins.
		if other, tok, ok := toolForCommand(vc.cfg, arg); ok && other.Enabled && tok != "" {
			if _, f, _ := resolveToken(vc.cfg, other.Name, tok); f {
				how := fmt.Sprintf(" (run %s itself for that one)", arg)
				if vc.projTools[other.Name] {
					how = fmt.Sprintf(", which nothing launches: Claude's reading wins, and a tool only the project defines isn't linked; give %s another prefix", other.Name)
				}
				notes = append(notes, fmt.Sprintf("%s also names a %s command%s", arg, other.Name, how))
			}
		}
	} else {
		token = arg[1:]
	}
	command := t.Prefix + token

	row := func(label, value string) string {
		return fmt.Sprintf("  %-8s  %s", label, value)
	}
	out := []string{pal.cyan + token + pal.reset + " → " + command}
	out = append(out, row("kind", kindLine(vc, t.Name, token)))
	out = append(out, row("tool", fmt.Sprintf("%s (prefix %s)", t.Name, t.Prefix)))

	src := "global (" + contractHome(vc.globalPath) + ")"
	if vc.tokenSource(t.Name, token) == "project" {
		src = "project (" + vc.st.Path + ")"
	}
	out = append(out, row("source", src))

	linkPath := filepath.Join(vc.dir, linkFileName(command, vc.goos))
	exe := cmp.Or(res.Command, t.Command)
	switch {
	case isOwned(linkPath, vc.clauPath):
		out = append(out, row("linked", "yes → "+contractHome(linkPath)))
	case !t.Enabled: // link skips it, and its commands can't launch
		out = append(out, row("linked", "no "+pal.dim+"— "+t.Name+" is disabled"+pal.reset))
	case !vc.installed[exe]:
		out = append(out, row("linked", "no "+pal.dim+"— "+exe+" not on PATH"+pal.reset))
	case vc.globalCmds[command]:
		out = append(out, row("linked", "no "+pal.yellow+"— run clau link"+pal.reset))
	default:
		out = append(out, row("linked", "no "+pal.dim+"— project shortcuts launch as "+vc.launchHint(t.Name, token)+pal.reset))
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

	if n := adapterFor(t).note(res); n != "" {
		notes = append([]string{n}, notes...)
	}
	if !t.Enabled {
		notes = append(notes, fmt.Sprintf("%s is disabled ([tools.%s] enabled = false)", t.Name, t.Name))
	}
	for i, n := range notes {
		label := ""
		if i == 0 {
			label = "note"
		}
		out = append(out, row(label, n))
	}
	return out, nil
}

func cmdList(args []string) {
	const usage = "clau list [--tokens] [--dir DIR]; clau list --tokens --tool NAME"
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	tokens := fs.Bool("tokens", false, "print bare tokens only")
	tool := fs.String("tool", "claude", "with --tokens: the tool whose tokens to print")
	dir := fs.String("dir", defaultLinkDir(), "directory checked for links")
	parseFlagsOnly(fs, args, usage)
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "tool" && !*tokens {
			fatal("usage: %s", usage)
		}
	})
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	cfg, st, err := loadEffectiveConfig(cwd, false)
	if err != nil {
		fatal("%v", err)
	}
	if *tokens {
		if _, ok := cfg.Tools[*tool]; !ok {
			fatal("unknown tool %q", *tool)
		}
		for _, t := range tokensOf(cfg, *tool) {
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
		vc.proj, _ = projectDeclarations(st.Path)
		vc.projTools = map[string]bool{}
		for name := range cfg.Tools {
			if _, ok := globalCfg.Tools[name]; !ok {
				vc.projTools[name] = true
			}
		}
	}
	found := map[string]bool{} // command → on PATH, looked up once
	installed := func(command string) bool {
		if _, ok := found[command]; !ok {
			found[command] = onPath(command)
		}
		return found[command]
	}
	for _, t := range cfg.Tools {
		installed(t.Command)
		for _, p := range t.Profiles {
			if p.Command != "" {
				installed(p.Command)
			}
		}
	}
	// clau link checks the global config's commands, so this does too.
	vc.globalCmds = tokenCommands(globalCfg, installed)
	vc.installed = found
	return vc
}

// starterText is the config clau init writes, every example commented
// out. The Codex and agy models headers are active, though empty, so an
// uncommented letter lands in its own tool's table. codexLetters and
// source (the command whose catalog they came from) fill the Codex
// letters; with no letters it shows fixed examples.
func starterText(codexLetters []string, source string) string {
	codex := []string{
		"# Examples; `codex debug models` lists the slugs your account has:",
		`#s = "gpt-6.2-sol"`,
		`#l = "gpt-6-luna"`,
	}
	if len(codexLetters) > 0 {
		codex = append([]string{"# From " + source + ":"}, codexLetters...)
	}
	return starterClaude + starterCodex + strings.Join(codex, "\n") + "\n" + starterRest
}

const starterClaude = `# clau configuration — https://github.com/usmanbashir/clau
# launch your coding agent pre-configured in one word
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

const starterCodex = `
# Codex: commands start with x. With no setup, x4 runs Codex's own
# default model at effort xhigh (digits as above).
#[tools.codex]
#default_model = "gpt-6.2-sol"  # the model digit-only commands use

# A letter gives x<letter> and x<letter><digit>.
[tools.codex.models]
`

const starterRest = `
# A profile for a local model (the command is x<name>):
#[tools.codex.profiles.local]
#flags = ["--oss", "--local-provider", "ollama"]
#model = "gemma4:12b"

# agy: commands start with a. Take a slug from "agy models" without its
# effort (gemini-4-neon-high is gemini-4-neon); the digit picks that.
[tools.agy.models]
#n = "gemini-4-neon"

# Any other agent CLI: name it, give it a free prefix letter and say how
# it takes a model and an effort. Uncomment both headers with their keys.
#[tools.pi]
#prefix = "p"
#model_flag = "--model"
#effort_flag = "--thinking"
#[tools.pi.models]
#o = "anthropic/claude-opus-5-5"
`

// codexStarterLetters turns Codex's catalog into commented letter lines:
// the newest listed model of each family, by priority.
func codexStarterLetters(catalog []byte) []string {
	models, err := parseCodexCatalog(catalog)
	if err != nil {
		return nil
	}
	slices.SortStableFunc(models, func(a, b codexModel) int { return cmp.Compare(a.Priority, b.Priority) })
	seenFamily, takenLetter := map[string]bool{}, map[byte]bool{}
	var lines []string
	for _, m := range models {
		parts := codexFamilyRe.FindStringSubmatch(m.Slug)
		if m.Visibility != "list" || parts == nil {
			continue
		}
		family := parts[1]
		if seenFamily[family] {
			continue
		}
		seenFamily[family] = true
		if takenLetter[family[0]] {
			continue
		}
		takenLetter[family[0]] = true
		lines = append(lines, fmt.Sprintf("#%c = %q", family[0], m.Slug))
	}
	return lines
}

// codexFamilyRe matches a slug ending in a version segment and a family
// name, as in gpt-6.2-sol, and captures the family.
var codexFamilyRe = regexp.MustCompile(`(?:^|-)[0-9][^-]*-([a-z]+)$`)

// seedCodexLetters asks command for Codex's catalog, in the order doctor
// does (tryCodexCatalogs), moving on from a catalog that gives no letters.
// source is the command line that answered, empty when neither gave any.
func seedCodexLetters(command string, run runner) (letters []string, source string) {
	args, err := tryCodexCatalogs(command, run, func(out []byte) error {
		if letters = codexStarterLetters(out); len(letters) == 0 {
			return errors.New("no letters in the catalog")
		}
		return nil
	})
	if err != nil {
		return nil, ""
	}
	return letters, command + " " + strings.Join(args, " ")
}

func cmdInit(args []string) {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	force := fs.Bool("force", false, "overwrite an existing config")
	print := fs.Bool("print", false, "write the starter config to stdout instead")
	parseFlagsOnly(fs, args, "clau init [--force] [--print]")
	starter := func() string {
		// The config being replaced or added to may name another Codex. One
		// that doesn't load can't, and init is how to replace it.
		cfg, err := loadConfig(configPath())
		if err != nil {
			cfg = defaultConfig()
		}
		codex := cfg.Tools["codex"].Command
		if !onPath(codex) {
			return starterText(nil, "")
		}
		return starterText(seedCodexLetters(codex, probe))
	}
	if *print {
		fmt.Print(starter())
		return
	}
	path := configPath()
	if _, err := os.Stat(path); err == nil && !*force {
		fatal("%s already exists (use --force to overwrite)", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fatal("%v", err)
	}
	if err := os.WriteFile(path, []byte(starter()), 0o644); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("wrote %s\n", path)
}

type finding struct {
	Level string // "ok", "note", "warn", "fail"
	Msg   string
}

func doctorFindings(cfg Config, cfgErr error, dir, clauPath, goos string) []finding {
	if cfgErr != nil {
		return []finding{{"fail", fmt.Sprintf("config: %v", cfgErr)}}
	}
	var fs []finding
	fs = append(fs, finding{"ok", fmt.Sprintf("config: %s", configPath())})
	for _, name := range cfg.toolNames() {
		fs = append(fs, commandFinding(cfg, name, dir, clauPath, goos))
		fs = append(fs, profileCommandFindings(cfg, name)...)
	}
	if !dirOnPath(dir) {
		fs = append(fs, finding{"warn", fmt.Sprintf("link dir %s is not on PATH", dir)})
	} else {
		fs = append(fs, finding{"ok", fmt.Sprintf("link dir %s is on PATH", dir)})
	}
	for _, name := range cfg.toolNames() {
		fs = append(fs, shadowFindings(cfg, name)...)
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
	// link makes no command whose binary is missing, so none can collide.
	for _, e := range linkEntries(cfg) {
		if !onPath(e.Command) {
			continue
		}
		if foreign := foreignInPath(e.Name, dir, clauPath, goos); foreign != "" {
			fs = append(fs, finding{"warn", fmt.Sprintf("command %s would collide with %s", e.Name, foreign)})
		}
	}
	return fs
}

// commandFinding reports whether tool's binary can be run. A missing one
// fails only when a linked command would launch it.
func commandFinding(cfg Config, tool, dir, clauPath, goos string) finding {
	t := cfg.Tools[tool]
	if !t.Enabled {
		return finding{"ok", tool + ": disabled"}
	}
	if onPath(t.Command) {
		return finding{"ok", fmt.Sprintf("%s: exec target %q found", tool, t.Command)}
	}
	linked := 0
	for _, e := range linkEntries(cfg) {
		// A profile with its own binary doesn't launch the tool's.
		if e.Tool == tool && e.Command == t.Command &&
			isOwned(filepath.Join(dir, linkFileName(e.Name, goos)), clauPath) {
			linked++
		}
	}
	missing := fmt.Sprintf("%s: exec target %q not found on PATH", tool, t.Command)
	switch linked {
	case 0:
		return finding{"warn", fmt.Sprintf("%s; set [tools.%s] enabled = false if you don't use it", missing, tool)}
	case 1:
		return finding{"fail", missing + ", and 1 linked command launches it"}
	}
	return finding{"fail", fmt.Sprintf("%s, and %d linked commands launch it", missing, linked)}
}

// profileCommandFindings warns about tool's profiles whose own binary
// isn't on PATH: `clau link` makes no command for them, and they can't
// launch. A disabled tool's profiles can't launch anyway, so get none.
func profileCommandFindings(cfg Config, tool string) []finding {
	t := cfg.Tools[tool]
	if !t.Enabled {
		return nil
	}
	var fs []finding
	for _, name := range sortedKeys(t.Profiles) {
		// The tool's own binary is commandFinding's to report.
		if c := t.Profiles[name].Command; c != "" && c != t.Command && !onPath(c) {
			fs = append(fs, finding{"warn", fmt.Sprintf("%s profile %q: command %q not found on PATH", tool, name, c)})
		}
	}
	return fs
}

// shadowFindings warns about tool's profiles that take over a grammar
// token. A disabled tool's commands can't launch, so it gets none.
func shadowFindings(cfg Config, tool string) []finding {
	t := cfg.Tools[tool]
	if !t.Enabled {
		return nil
	}
	bare := t
	bare.Profiles = nil
	grammar := Config{Efforts: cfg.Efforts, Tools: map[string]Tool{tool: bare}}
	var fs []finding
	for _, name := range sortedKeys(t.Profiles) {
		_, found, err := resolveToken(grammar, tool, name)
		// A tool that takes no efforts has no digit tokens to shadow.
		if found && (err == nil || t.takesEffort()) {
			fs = append(fs, finding{"warn", fmt.Sprintf("%sprofile %q shadows grammar token %q", toolLabel(tool), name, name)})
		}
	}
	return fs
}

// projectDefines lists what an applied project file declares: Claude's
// letters and profiles, then each other tool's under its name, then the
// tools only the project defines.
func projectDefines(path string) []string {
	decl, err := projectDeclarations(path)
	if err != nil {
		return nil
	}
	var parts []string
	tools := Config{Tools: map[string]Tool{}}
	for name := range decl.Tools {
		tools.Tools[name] = Tool{}
	}
	for _, name := range tools.toolNames() {
		d := decl.Tools[name]
		if len(d.Models) > 0 {
			parts = append(parts, toolLabel(name)+"models: "+strings.Join(sortedKeys(d.Models), ", "))
		}
		if len(d.Profiles) > 0 {
			parts = append(parts, toolLabel(name)+"profiles: "+strings.Join(sortedKeys(d.Profiles), ", "))
		}
	}
	if global, err := loadConfig(configPath()); err == nil {
		var added []string
		for _, name := range sortedKeys(decl.Tools) {
			if _, ok := global.Tools[name]; !ok {
				added = append(added, name)
			}
		}
		if len(added) > 0 {
			parts = append(parts, "tools: "+strings.Join(added, ", "))
		}
	}
	return parts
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
		if parts := projectDefines(st.Path); len(parts) > 0 {
			fs = append(fs, finding{"ok", "project layer defines " + strings.Join(parts, "; ")})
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
		findings = append(findings, modelFindings(cfg, probe, onPath)...)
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
