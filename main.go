package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
)

var version = "dev"

// versionString prefers the goreleaser-stamped version, falling back to
// the module version for `go install` builds ("dev" for local builds,
// whose build info carries no usable version).
func versionString() string {
	if version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return version
}

var reservedVerbs = map[string]bool{
	"link": true, "unlink": true, "list": true, "show": true, "run": true,
	"init": true, "trust": true, "untrust": true,
	"doctor": true, "completions": true,
	"version": true, "help": true, "__launch": true, "__as": true,
}

type action struct {
	kind string // "management", "launch" (clau's own launcher), "command" (any other name)
	verb string
	name string // the invoked command name, for kind "command"
	args []string
}

func invocationName(argv0 string) string {
	name := filepath.Base(filepath.ToSlash(argv0))
	if i := strings.LastIndexByte(argv0, '\\'); i >= 0 {
		name = argv0[i+1:]
	}
	name = strings.TrimSuffix(strings.TrimSuffix(name, ".exe"), ".cmd")
	return name
}

// dispatch classifies an invocation without reading config, so
// management verbs work with a broken config. Every name but clau is a
// tool's command, classified by runCommand once config is loaded.
func dispatch(name string, args []string) action {
	if name != "clau" {
		return action{kind: "command", name: name, args: args}
	}
	if len(args) > 0 {
		verb := args[0]
		switch verb {
		case "--help", "-h":
			verb = "help"
		case "--version", "-v":
			verb = "version"
		}
		if reservedVerbs[verb] {
			return action{kind: "management", verb: verb, args: args[1:]}
		}
	}
	return action{kind: "launch", args: args}
}

// toolForCommand maps a command name to the tool whose prefix is its first
// letter (an enabled tool wins over a disabled one with that prefix) and the
// token after it ("" for the bare prefix). ok is false when no tool has that prefix.
func toolForCommand(cfg Config, name string) (t Tool, token string, ok bool) {
	if name == "" {
		return Tool{}, "", false
	}
	for _, n := range cfg.toolNames() {
		candidate := cfg.Tools[n]
		if candidate.Prefix != name[:1] {
			continue
		}
		if candidate.Enabled {
			return candidate, name[1:], true
		}
		if !ok {
			t, token, ok = candidate, name[1:], true
		}
	}
	return t, token, ok
}

// resolveArg reads `clau <arg>`, `clau run <arg>` and `clau show <arg>`:
// the Claude token first, then a full command name with a non-empty token.
func resolveArg(cfg Config, arg string) (TokenResolution, bool, error) {
	if res, found, err := resolveToken(cfg, "claude", arg); found || err != nil {
		return res, found, err
	}
	t, token, ok := toolForCommand(cfg, arg)
	if !ok || token == "" {
		return TokenResolution{}, false, nil
	}
	return resolveToken(cfg, t.Name, token)
}

// disabledErr says why t can't launch. `clau link` reads only the global
// config, so it's no help when the project file turned t off.
func disabledErr(t Tool) error {
	if t.OffInProject {
		return fmt.Errorf("%s is disabled by the project's .clau.toml ([tools.%s] enabled = false); CLAU_NO_PROJECT=1 skips it", t.Name, t.Name)
	}
	return fmt.Errorf("%s is disabled ([tools.%s] enabled = false); run `clau link` to remove its commands", t.Name, t.Name)
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "clau: "+format+"\n", a...)
	os.Exit(1)
}

// parseFlagsOnly parses a command that takes flags and nothing else.
// flag stops at the first non-flag, so a stray argument would otherwise
// drop every flag after it without a word.
func parseFlagsOnly(fs *flag.FlagSet, args []string, usage string) {
	fs.Parse(args)
	if fs.NArg() > 0 {
		fatal("usage: %s", usage)
	}
}

func mustLoadConfig() Config {
	cfg, err := loadConfig(configPath())
	if err != nil {
		fatal("%v", err)
	}
	return cfg
}

// mustLoadEffectiveConfig is mustLoadConfig plus the trusted project
// layer; launch paths use it so an untrusted .clau.toml is a hard error.
func mustLoadEffectiveConfig() Config {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	cfg, _, err := loadEffectiveConfig(cwd, true)
	if err != nil {
		fatal("%v", err)
	}
	return cfg
}

func launch(cfg Config, res TokenResolution, extra []string) {
	if t := cfg.Tools[res.Tool]; !t.Enabled {
		fatal("%v", disabledErr(t))
	}
	l := buildLaunch(cfg, res, extra)
	if err := execTool(l); err != nil {
		fatal("cannot exec %q: %v (is it on PATH?)", l.Target, err)
	}
}

// runCommand launches a tool's command: argv[0] of a link, or the name
// a Windows shim passes to `clau __as`.
func runCommand(name string, args []string) {
	cfg := mustLoadEffectiveConfig()
	t, token, ok := toolForCommand(cfg, name)
	if !ok {
		var prefixes []string
		for _, n := range cfg.toolNames() {
			if cfg.Tools[n].Enabled {
				prefixes = append(prefixes, cfg.Tools[n].Prefix)
			}
		}
		fatal("unrecognized invocation name %q; expected clau or a tool prefix (%s)", name, strings.Join(prefixes, ", "))
	}
	if !t.Enabled {
		fatal("%v", disabledErr(t))
	}
	if token == "" {
		runLauncher(cfg, t.Name, args)
		return
	}
	res, found, err := resolveToken(cfg, t.Name, token)
	if err != nil {
		fatal("%v", err)
	}
	if !found {
		fatal("shortcut %q no longer exists in config; run `clau list` to see shortcuts, `clau link` to sync commands", token)
	}
	launch(cfg, res, args)
}

// runLauncher is a bare prefix's argument-style launcher: "--" forces
// passthrough, a first arg that is one of tool's tokens launches it, and
// anything else passes through.
func runLauncher(cfg Config, tool string, args []string) {
	if len(args) > 0 {
		if args[0] == "--" {
			launch(cfg, TokenResolution{Tool: tool}, args[1:])
			return
		}
		res, found, err := resolveToken(cfg, tool, args[0])
		if err != nil {
			fatal("%v", err)
		}
		if found {
			launch(cfg, res, args[1:])
			return
		}
	}
	launch(cfg, TokenResolution{Tool: tool}, args)
}

// runClau is `clau [args]` without a verb: a first arg resolveArg reads
// launches that, anything else passes through to Claude Code.
func runClau(args []string) {
	cfg := mustLoadEffectiveConfig()
	if len(args) > 0 && args[0] == "--" {
		launch(cfg, TokenResolution{Tool: "claude"}, args[1:])
		return
	}
	if len(args) > 0 {
		res, found, err := resolveArg(cfg, args[0])
		if err != nil {
			fatal("%v", err)
		}
		if found {
			launch(cfg, res, args[1:])
			return
		}
	}
	launch(cfg, TokenResolution{Tool: "claude"}, args)
}

func cmdRun(args []string) {
	if len(args) == 0 {
		fatal("run requires a shortcut token; see `clau list`")
	}
	cfg := mustLoadEffectiveConfig()
	res, found, err := resolveArg(cfg, args[0])
	if err != nil {
		fatal("%v", err)
	}
	if !found {
		fatal("unknown shortcut token %q; run `clau list`", args[0])
	}
	launch(cfg, res, args[1:])
}

func runManagement(verb string, args []string) {
	switch verb {
	case "link":
		cmdLink(args)
	case "unlink":
		cmdUnlink(args)
	case "list":
		cmdList(args)
	case "show":
		cmdShow(args)
	case "run":
		cmdRun(args)
	case "__launch": // v0.5 shims: the Claude launcher
		runLauncher(mustLoadEffectiveConfig(), "claude", args)
	case "__as": // shims: run as the named command
		if len(args) == 0 {
			fatal("usage: clau __as <command> [args...]")
		}
		runCommand(args[0], args[1:])
	case "init":
		cmdInit(args)
	case "trust":
		cmdTrust(args)
	case "untrust":
		cmdUntrust(args)
	case "doctor":
		cmdDoctor(args)
	case "completions":
		cmdCompletions(args)
	case "version":
		cmdVersion()
	case "help":
		cmdHelp()
	}
}

func main() {
	a := dispatch(invocationName(os.Args[0]), os.Args[1:])
	switch a.kind {
	case "management":
		runManagement(a.verb, a.args)
	case "launch":
		runClau(a.args)
	case "command":
		runCommand(a.name, a.args)
	}
}

func cmdLink(args []string) {
	fs := flag.NewFlagSet("link", flag.ExitOnError)
	dir := fs.String("dir", defaultLinkDir(), "directory for shortcut commands")
	force := fs.Bool("force", false, "create even over collisions")
	parseFlagsOnly(fs, args, "clau link [--dir DIR] [--force]")
	cfg := mustLoadConfig()
	clauPath, err := clauExecutable()
	if err != nil {
		fatal("%v", err)
	}
	rep, err := syncLinks(cfg, *dir, clauPath, runtime.GOOS, *force, onPath)
	if err != nil {
		fatal("%v", err)
	}
	for _, s := range slices.Concat(rep.Missing, rep.Skipped) {
		fmt.Fprintf(os.Stderr, "clau: skipped %s\n", s)
	}
	tools := ""
	if len(rep.Tools) > 0 {
		tools = " for " + strings.Join(rep.Tools, ", ")
	}
	fmt.Printf("linked %d, kept %d, skipped %d, pruned %d in %s%s\n",
		len(rep.Created), len(rep.Kept), len(rep.Skipped), len(rep.Pruned), *dir, tools)
	if !dirOnPath(*dir) {
		fmt.Fprintf(os.Stderr, "clau: %s is not on PATH, so these commands won't be found; add it to PATH in your shell config (clau doctor re-checks)\n", contractHome(*dir))
	}
}

func cmdUnlink(args []string) {
	fs := flag.NewFlagSet("unlink", flag.ExitOnError)
	dir := fs.String("dir", defaultLinkDir(), "directory for shortcut commands")
	parseFlagsOnly(fs, args, "clau unlink [--dir DIR]")
	clauPath, err := clauExecutable()
	if err != nil {
		fatal("%v", err)
	}
	removed, err := removeOwned(*dir, clauPath)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("removed %d clau-owned commands from %s\n", len(removed), *dir)
}

func cmdCompletions(args []string) {
	if len(args) != 1 {
		fatal("usage: clau completions fish|zsh|bash")
	}
	cfg, err := loadConfig(configPath())
	if err != nil {
		fmt.Fprintf(os.Stderr, "clau: %v; completions use the built-in tools\n", err)
		cfg = defaultConfig()
	}
	// An rc file often generates the script before the tool's PATH entry
	// is set, so a bare prefix clau has linked counts as installed, and
	// Claude Code's is always registered, as it was before other tools.
	clauPath, _ := clauExecutable()
	linkDir := defaultLinkDir()
	var tools []completionTool
	for _, name := range cfg.toolNames() {
		t := cfg.Tools[name]
		if !t.Enabled {
			continue
		}
		if name == "claude" || onPath(t.Command) || isOwned(filepath.Join(linkDir, linkFileName(t.Prefix, runtime.GOOS)), clauPath) {
			tools = append(tools, completionTool{Name: name, Prefix: t.Prefix})
		}
	}
	s, err := completionScript(args[0], tools)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Print(s)
}

func cmdVersion() {
	fmt.Println("clau " + versionString())
	fmt.Println("Copyright (C) 2026 Usman Bashir. License GPL-3.0-or-later.")
	fmt.Println("https://github.com/usmanbashir/clau")
}
func cmdHelp() { fmt.Print(helpText) }

const helpText = `clau — launch your coding agent pre-configured in one word

Usage:
  clau <token> [args...]           launch a Claude token (o5) or any command (xs4)
  <p> [<token>] [args...]          launch tool <p> (c claude, x codex, a agy, or
                                   your own); an unknown first arg passes through
  <p><token> [args...]             launch via a generated command (co5, xs4, a2)
  <p> -- [args...]                 force raw passthrough

Management (clau only):
  clau link [--dir DIR] [--force]  sync commands for every installed tool
  clau unlink [--dir DIR]          remove clau-owned commands
  clau list [--tokens [--tool NAME]] [--dir DIR]
                                   every shortcut at a glance, grouped by tool
  clau show <token> [--dir DIR]    everything about one shortcut
  clau run <token> [args...]       explicit launcher (errors on unknown token)
  clau init [--force] [--print]    write (or print) a starter config
  clau trust [--show]              allow (or print) the project .clau.toml
  clau untrust                     revoke trust for the project config
  clau doctor [--dir DIR]          check config, tools, PATH, links
  clau completions <shell>         fish|zsh|bash completion script
  clau version | help

Config: $CLAU_CONFIG or ~/.config/clau/config.toml ([models], [bases], [profiles], [tools.*])
Per-project: nearest .clau.toml once allowed via clau trust (CLAU_NO_PROJECT=1 skips)
Project: https://github.com/usmanbashir/clau
`
