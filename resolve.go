package main

import (
	"fmt"
	"os"
	"strings"
)

type TokenResolution struct {
	Tool    string   // tool name; always set
	Model   string   // "" = the tool's own default
	Effort  string   // "" = none
	Flags   []string // profile flags only
	Env     map[string]string
	Command string // a profile's own binary; "" = the tool's
}

// resolveToken maps a token to one of tool's shortcuts. Exact
// profile-name match wins over the grammar. A ladder digit on its own is
// that effort with the tool's default model. found=false means the token
// is not a shortcut; err is non-nil only for a matched-but-invalid token.
func resolveToken(cfg Config, tool, token string) (TokenResolution, bool, error) {
	t, ok := cfg.Tools[tool]
	if !ok || token == "" {
		return TokenResolution{}, false, nil
	}
	if p, ok := t.Profiles[token]; ok {
		return TokenResolution{
			Tool: tool, Model: p.Model, Effort: p.Effort,
			Flags: p.Flags, Env: p.Env, Command: p.Command,
		}, true, nil
	}
	last := token[len(token)-1]
	if last >= '0' && last <= '9' {
		level, inLadder := cfg.ladder(tool)[string(last)]
		rest := token[:len(token)-1]
		if rest == "" && inLadder && t.takesEffort() {
			return TokenResolution{Tool: tool, Model: t.DefaultModel, Effort: level}, true, nil
		}
		spec, isModel := t.Models[rest]
		if inLadder && isModel {
			if !t.takesEffort() {
				return TokenResolution{}, true,
					fmt.Errorf("tool %q takes no effort digits: it has no effort_flag", tool)
			}
			if !spec.Efforts {
				return TokenResolution{}, true,
					fmt.Errorf("model %q (%s) takes no effort digits: efforts = false is set for %q in %s",
						rest, spec.Model, rest, modelsTable(tool))
			}
			return TokenResolution{Tool: tool, Model: spec.Model, Effort: level}, true, nil
		}
		return TokenResolution{}, false, nil
	}
	if spec, ok := t.Models[token]; ok {
		return TokenResolution{Tool: tool, Model: spec.Model}, true, nil
	}
	return TokenResolution{}, false, nil
}

type Launch struct {
	Target string
	Args   []string
	Env    []string
}

func overlayEnv(base []string, overlay map[string]string) []string {
	if len(overlay) == 0 {
		return base
	}
	seen := map[string]bool{}
	var out []string
	for _, kv := range base {
		key, _, _ := strings.Cut(kv, "=")
		if v, ok := overlay[key]; ok {
			if !seen[key] {
				out = append(out, key+"="+v)
				seen[key] = true
			}
			continue
		}
		out = append(out, kv)
	}
	for key, v := range overlay {
		if !seen[key] {
			out = append(out, key+"="+v)
		}
	}
	return out
}

// launchArgv is what a resolution runs: the binary, then the tool's
// leading args, model, effort, profile flags and the caller's extra args.
// A model or effort flag in the extra args replaces clau's own; profile
// flags aren't scanned.
func launchArgv(cfg Config, res TokenResolution, extra []string) (target string, args []string) {
	t := cfg.Tools[res.Tool]
	target = t.Command
	if res.Command != "" {
		target = res.Command
	}
	a := adapterFor(t)
	args = append([]string{}, t.Args...)
	if res.Model != "" && !a.setsModel(extra) {
		args = append(args, a.modelArgs(res.Model)...)
	}
	if res.Effort != "" && !a.setsEffort(extra) {
		args = append(args, a.effortArgs(res.Effort)...)
	}
	args = append(args, res.Flags...)
	return target, append(args, extra...)
}

func buildLaunch(cfg Config, res TokenResolution, extra []string) Launch {
	target, args := launchArgv(cfg, res, extra)
	return Launch{Target: target, Args: args, Env: overlayEnv(os.Environ(), res.Env)}
}
