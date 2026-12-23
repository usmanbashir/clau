package main

import (
	"slices"
	"strings"
)

// codexEffortKey is the config key that sets Codex's reasoning effort.
// Codex has no effort flag, and openai/codex#65357 freezes -c to legacy
// keys; switch to a dedicated effort flag once Codex ships one.
const codexEffortKey = "model_reasoning_effort"

// codexAdapter passes the model after -m and the effort as a -c
// config override.
type codexAdapter struct{}

func (codexAdapter) modelArgs(model string) []string {
	return []string{"-m", model}
}

func (codexAdapter) effortArgs(level string) []string {
	return []string{"-c", codexEffortKey + "=" + level}
}

func (codexAdapter) setsModel(userArgs []string) bool {
	return len(flagValues(userArgs, []string{"-m", "--model"})) > 0
}

func (codexAdapter) setsEffort(userArgs []string) bool {
	return slices.ContainsFunc(flagValues(userArgs, []string{"-c", "--config"}), func(override string) bool {
		key, _, _ := strings.Cut(override, "=")
		return strings.TrimSpace(key) == codexEffortKey
	})
}

func (codexAdapter) note(res TokenResolution) string {
	if res.Effort == "" {
		return ""
	}
	return "effort goes through -c " + codexEffortKey + ", which Codex marks deprecated"
}
