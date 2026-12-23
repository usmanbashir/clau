package main

// adapter spells a model and an effort level as a tool's arguments.
type adapter interface {
	modelArgs(model string) []string
	effortArgs(level string) []string
}

// flagAdapter passes each value after a flag.
type flagAdapter struct{ model, effort []string }

func (a flagAdapter) modelArgs(model string) []string {
	return []string{a.model[0], model}
}

func (a flagAdapter) effortArgs(level string) []string {
	return []string{a.effort[0], level}
}

var claudeFlags = flagAdapter{model: []string{"--model"}, effort: []string{"--effort"}}

// adapterFor picks the adapter for t's kind; Claude Code is the only one.
func adapterFor(t Tool) adapter {
	return claudeFlags
}
