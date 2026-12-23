package main

import "strings"

// adapter spells a model and an effort level as a tool's arguments.
type adapter interface {
	modelArgs(model string) []string
	effortArgs(level string) []string
	// setsModel and setsEffort report whether the user's own args
	// already pick the value, in which case theirs replaces clau's.
	setsModel(userArgs []string) bool
	setsEffort(userArgs []string) bool
	// note is what `clau show` says about how res reaches the tool, or "".
	note(res TokenResolution) string
}

// flagAdapter passes each value after a flag.
type flagAdapter struct{ model, effort []string }

func (a flagAdapter) modelArgs(model string) []string {
	if len(a.model) == 0 {
		return nil
	}
	return []string{a.model[0], model}
}

func (a flagAdapter) effortArgs(level string) []string {
	if len(a.effort) == 0 {
		return nil
	}
	return []string{a.effort[0], level}
}

func (a flagAdapter) setsModel(userArgs []string) bool {
	return len(flagValues(userArgs, a.model, false)) > 0
}

func (a flagAdapter) setsEffort(userArgs []string) bool {
	return len(flagValues(userArgs, a.effort, false)) > 0
}

func (flagAdapter) note(TokenResolution) string { return "" }

// flagValues returns the value of every occurrence of a flag in args, in
// order. spellings are the flag's names, such as "--model" and "-m".
//
// Every arg is examined on its own; values are never skipped. Scanning
// stops at a bare "--". For each spelling s:
//   - an arg equal to s takes the next arg as its value, or "" at the
//     end of args;
//   - an arg starting with s+"=" takes the rest of the arg;
//   - with joined, a one-letter single-dash spelling (-m) also matches
//     -mX, giving X. The "=" form is checked first. Only for a tool known
//     to parse flags that way: elsewhere -max-turns would read as -m.
func flagValues(args, spellings []string, joined bool) []string {
	var values []string
	for i, arg := range args {
		if arg == "--" {
			break
		}
		for _, s := range spellings {
			if arg == s {
				next := ""
				if i+1 < len(args) {
					next = args[i+1]
				}
				values = append(values, next)
			} else if v, ok := strings.CutPrefix(arg, s+"="); ok {
				values = append(values, v)
			} else if joined && len(s) == 2 && s[0] == '-' && s[1] != '-' && len(arg) > 2 && strings.HasPrefix(arg, s) {
				values = append(values, arg[2:])
			} else {
				continue
			}
			break
		}
	}
	return values
}

var claudeFlags = flagAdapter{model: []string{"--model"}, effort: []string{"--effort"}}

// adapterFor picks the adapter for t's kind.
func adapterFor(t Tool) adapter {
	switch t.Kind {
	case kindCodex:
		return codexAdapter{}
	case kindFlag:
		return flagAdapter{model: t.ModelFlag, effort: t.EffortFlag}
	}
	return claudeFlags
}
