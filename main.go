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
	"version": true, "help": true, "__launch": true,
}

type action struct {
	kind  string // "management", "launch", "named", "badname"
	verb  string
	token string
	args  []string
}

func invocationName(argv0 string) string {
	name := filepath.Base(filepath.ToSlash(argv0))
	if i := strings.LastIndexByte(argv0, '\\'); i >= 0 {
		name = argv0[i+1:]
	}
	name = strings.TrimSuffix(strings.TrimSuffix(name, ".exe"), ".cmd")
	return name
}

func dispatch(name string, args []string) action {
	switch {
	case name == "clau":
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
	case name == "c":
		return action{kind: "launch", args: args}
	case strings.HasPrefix(name, "c"):
		return action{kind: "named", token: name[1:], args: args}
	default:
		return action{kind: "badname"}
	}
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
	l := buildLaunch(cfg, res, extra)
	if err := execTool(l); err != nil {
		fatal("cannot exec %q: %v (is it on PATH?)", l.Target, err)
	}
}

func runLauncher(args []string) {
	cfg := mustLoadEffectiveConfig()
	if len(args) > 0 {
		if args[0] == "--" {
			launch(cfg, TokenResolution{Tool: "claude"}, args[1:])
			return
		}
		res, found, err := resolveToken(cfg, "claude", args[0])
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

func runNamed(token string, args []string) {
	cfg := mustLoadEffectiveConfig()
	res, found, err := resolveToken(cfg, "claude", token)
	if err != nil {
		fatal("%v", err)
	}
	if !found {
		fatal("shortcut %q no longer exists in config; run `clau list` to see shortcuts, `clau link` to sync commands", token)
	}
	launch(cfg, res, args)
}

func cmdRun(args []string) {
	if len(args) == 0 {
		fatal("run requires a shortcut token; see `clau list`")
	}
	cfg := mustLoadEffectiveConfig()
	res, found, err := resolveToken(cfg, "claude", args[0])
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
	case "__launch":
		runLauncher(args)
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
		runLauncher(a.args)
	case "named":
		runNamed(a.token, a.args)
	default:
		fatal("unrecognized invocation name %q; expected clau, c, or c<token>", invocationName(os.Args[0]))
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
	s, err := completionScript(args[0])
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

const helpText = `clau — launch Claude Code pre-configured in one word

Usage:
  clau <token> [claude args...]    launch via shortcut token (same as c <token>)
  c [<token>] [claude args...]     launch; unknown first arg passes through
  c<token> [claude args...]        launch via generated shortcut command
  c -- [claude args...]            force raw passthrough

Management (clau only):
  clau link [--dir DIR] [--force]  sync shortcut commands (symlinks/shims)
  clau unlink [--dir DIR]          remove clau-owned commands
  clau list [--tokens] [--dir DIR] every shortcut at a glance, grouped
  clau show <token> [--dir DIR]    everything about one shortcut
  clau run <token> [args...]       explicit launcher (errors on unknown token)
  clau init [--force]              write a starter config
  clau trust [--show]              allow (or print) the project .clau.toml
  clau untrust                     revoke trust for the project config
  clau doctor [--dir DIR]          check config, claude, PATH, links
  clau completions <shell>         fish|zsh|bash completion script
  clau version | help

Config: $CLAU_CONFIG or ~/.config/clau/config.toml ([models], [bases] + [profiles])
Per-project: nearest .clau.toml once allowed via clau trust (CLAU_NO_PROJECT=1 skips)
Project: https://github.com/usmanbashir/clau
`
