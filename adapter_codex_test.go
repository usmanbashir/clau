package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestCodexAdapterEmits(t *testing.T) {
	a := adapterFor(Tool{Kind: kindCodex})
	if got := a.modelArgs("gpt-6.2-sol"); !reflect.DeepEqual(got, []string{"-m", "gpt-6.2-sol"}) {
		t.Errorf("modelArgs = %q", got)
	}
	if got := a.effortArgs("xhigh"); !reflect.DeepEqual(got, []string{"-c", "model_reasoning_effort=xhigh"}) {
		t.Errorf("effortArgs = %q", got)
	}
	if !(Tool{Kind: kindCodex}).takesEffort() {
		t.Error("takesEffort = false, want true")
	}
}

func TestCodexAdapterSeesUserFlags(t *testing.T) {
	a := codexAdapter{}
	model := map[string]bool{
		"-m x": true, "-mx": true, "--model x": true, "--model=x": true, "-m=x": true,
		"--modelx": false, "-- -m x": false, "hi": false,
		// Codex runs -m over -c model=, so clau's -m would beat the user's.
		"-c model=x": true, "-cmodel=x": true, "--config=model=x": true, `-c model = "x"`: true,
		"-c model_provider=x": false, "-- -c model=x": false,
	}
	effort := map[string]bool{
		"-c model_reasoning_effort=low":        true,
		"-cmodel_reasoning_effort=low":         true,
		"--config model_reasoning_effort=low":  true,
		"--config=model_reasoning_effort=low":  true,
		"-c=model_reasoning_effort=low":        true,
		`-c model_reasoning_effort = "low"`:    true,
		"-c model_reasoning_summary=auto":      false,
		"-c model=x":                           false,
		"-- -c model_reasoning_effort=low":     false,
		"--configx model_reasoning_effort=low": false,
	}
	// A line is split at its first space, so a config value may hold
	// spaces. A leading "--" is its own arg, so that what follows it
	// would match if scanning did not stop there.
	split := func(line string) []string {
		var args []string
		if rest, ok := strings.CutPrefix(line, "-- "); ok {
			args, line = []string{"--"}, rest
		}
		return append(args, strings.SplitN(line, " ", 2)...)
	}
	for line, want := range model {
		if got := a.setsModel(split(line)); got != want {
			t.Errorf("setsModel(%q) = %v, want %v", split(line), got, want)
		}
	}
	for line, want := range effort {
		if got := a.setsEffort(split(line)); got != want {
			t.Errorf("setsEffort(%q) = %v, want %v", split(line), got, want)
		}
	}
}
