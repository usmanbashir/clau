package main

import (
	"fmt"
	"strings"
)

// completionTool is one tool whose prefix command gets completions.
type completionTool struct{ Name, Prefix string }

const fishCompletions = `# clau completions for fish. Load now: clau completions fish | source
# Persist: clau completions fish > ~/.config/fish/conf.d/clau.fish
# (conf.d, not completions/: this file registers completions for clau and
# each tool's prefix, and the completions/ autoloader only loads a file for
# the command matching its filename.)
# Regenerate after adding a tool or changing a prefix.
complete -c clau -f -n 'test (count (commandline -opc)) -eq 1' -a 'link unlink list show run init trust untrust doctor completions version help'
complete -c clau -f -n 'test (count (commandline -opc)) -eq 1' -a '(clau list --tokens 2>/dev/null)'
complete -c clau -f -n 'contains -- (commandline -opc)[2] run show; and test (count (commandline -opc)) -eq 2' -a '(clau list --tokens 2>/dev/null)'
complete -c clau -f -n 'contains -- (commandline -opc)[2] completions; and test (count (commandline -opc)) -eq 2' -a 'fish zsh bash'
`

const bashCompletions = `# clau completions for bash. Load: eval "$(clau completions bash)"
# Regenerate after adding a tool or changing a prefix.
_clau() {
  if [ "$COMP_CWORD" -eq 1 ]; then
    COMPREPLY=($(compgen -W "link unlink list show run init trust untrust doctor completions version help $(clau list --tokens 2>/dev/null)" -- "${COMP_WORDS[1]}"))
  elif { [ "${COMP_WORDS[1]}" = run ] || [ "${COMP_WORDS[1]}" = show ]; } && [ "$COMP_CWORD" -eq 2 ]; then
    COMPREPLY=($(compgen -W "$(clau list --tokens 2>/dev/null)" -- "${COMP_WORDS[2]}"))
  fi
}
complete -o default -F _clau clau
`

const zshCompletions = `# clau completions for zsh. Load: eval "$(clau completions zsh)"
# Regenerate after adding a tool or changing a prefix.
_clau() {
  if (( CURRENT == 2 )); then
    local -a items
    items=(link unlink list show run init trust untrust doctor completions version help)
    items+=(${(f)"$(clau list --tokens 2>/dev/null)"})
    _describe 'clau' items
  elif [[ ${words[2]} == (run|show) ]] && (( CURRENT == 3 )); then
    local -a tokens
    tokens=(${(f)"$(clau list --tokens 2>/dev/null)"})
    _describe 'token' tokens
  else
    _files
  fi
}
compdef _clau clau
`

// The per-tool registrations: %[1]s is the prefix, %[2]s the tool name.
// Both are restricted by the config to characters no shell treats specially.
const fishToolCompletion = `complete -c %[1]s -f -n 'test (count (commandline -opc)) -eq 1' -a '(clau list --tokens --tool %[2]s 2>/dev/null)'
`

const bashToolCompletion = `_clau_tool_%[1]s() {
  if [ "$COMP_CWORD" -eq 1 ]; then
    COMPREPLY=($(compgen -W "$(clau list --tokens --tool %[2]s 2>/dev/null)" -- "${COMP_WORDS[1]}"))
  fi
}
complete -o default -F _clau_tool_%[1]s %[1]s
`

const zshToolCompletion = `_clau_tool_%[1]s() {
  if (( CURRENT == 2 )); then
    local -a tokens
    tokens=(${(f)"$(clau list --tokens --tool %[2]s 2>/dev/null)"})
    _describe 'token' tokens
  else
    _files
  fi
}
compdef _clau_tool_%[1]s %[1]s
`

// completionScript is shell's script for clau and each tool's prefix.
func completionScript(shell string, tools []completionTool) (string, error) {
	var script, perTool string
	switch shell {
	case "fish":
		script, perTool = fishCompletions, fishToolCompletion
	case "bash":
		script, perTool = bashCompletions, bashToolCompletion
	case "zsh":
		script, perTool = zshCompletions, zshToolCompletion
	default:
		return "", fmt.Errorf("unsupported shell %q (want fish, zsh, or bash)", shell)
	}
	var b strings.Builder
	b.WriteString(script)
	for _, t := range tools {
		fmt.Fprintf(&b, perTool, t.Prefix, t.Name)
	}
	return b.String(), nil
}
