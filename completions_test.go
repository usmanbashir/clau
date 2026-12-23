package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var claudeOnly = []completionTool{{"claude", "c"}}

var threeTools = []completionTool{{"claude", "c"}, {"codex", "x"}, {"kiro-cli", "k"}}

func TestCompletionScript(t *testing.T) {
	for _, shell := range []string{"fish", "zsh", "bash"} {
		s, err := completionScript(shell, claudeOnly)
		if err != nil {
			t.Fatalf("%s: %v", shell, err)
		}
		if !strings.Contains(s, "clau list --tokens") {
			t.Errorf("%s script does not query tokens live:\n%s", shell, s)
		}
	}
	if _, err := completionScript("powershell", claudeOnly); err == nil {
		t.Error("unknown shell must error")
	}
}

func TestCompletionsIncludeTrustVerbs(t *testing.T) {
	for _, shell := range []string{"fish", "zsh", "bash"} {
		s, err := completionScript(shell, claudeOnly)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(s, "trust untrust") {
			t.Errorf("%s completions missing trust verbs", shell)
		}
	}
}

// TestCompletionsPlaceShow checks show is a first-word verb and that
// its second word completes tokens like run's does, per shell.
func TestCompletionsPlaceShow(t *testing.T) {
	cases := []struct {
		shell  string
		verbs  *regexp.Regexp // captures the literal verb list
		branch string         // the run/show token-completion guard
	}{
		{"fish", regexp.MustCompile(`-a '(link [^']*)'`), "contains -- (commandline -opc)[2] run show;"},
		{"bash", regexp.MustCompile(`compgen -W "(link [^"$]*)`), `[ "${COMP_WORDS[1]}" = show ]`},
		{"zsh", regexp.MustCompile(`items=\((link [^)]*)\)`), "${words[2]} == (run|show)"},
	}
	for _, c := range cases {
		s, err := completionScript(c.shell, claudeOnly)
		if err != nil {
			t.Fatal(err)
		}
		m := c.verbs.FindStringSubmatch(s)
		if m == nil {
			t.Fatalf("%s: verb list not found:\n%s", c.shell, s)
		}
		inVerbs := false
		for _, v := range strings.Fields(m[1]) {
			if v == "show" {
				inVerbs = true
			}
		}
		if !inVerbs {
			t.Errorf("%s: show missing from the verb list %q", c.shell, m[1])
		}
		if !strings.Contains(s, c.branch) {
			t.Errorf("%s: show missing from the token-completion branch (want %q):\n%s", c.shell, c.branch, s)
		}
	}
}

func TestCompletionsRegisterEveryTool(t *testing.T) {
	registration := map[string]string{
		"fish": "complete -c x -f -n 'test (count (commandline -opc)) -eq 1' -a '(clau list --tokens --tool codex 2>/dev/null)'",
		"bash": "complete -o default -F _clau_tool_x x",
		"zsh":  "compdef _clau_tool_x x",
	}
	for shell, line := range registration {
		s, err := completionScript(shell, threeTools)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"clau list --tokens --tool codex", "--tool kiro-cli", line,
			"Regenerate after adding a tool or changing a prefix.",
		} {
			if !strings.Contains(s, want) {
				t.Errorf("%s script lacks %q:\n%s", shell, want, s)
			}
		}
	}
}

func TestCompletionsOnlyGivenTools(t *testing.T) {
	for _, shell := range []string{"fish", "zsh", "bash"} {
		s, err := completionScript(shell, []completionTool{{"codex", "x"}})
		if err != nil {
			t.Fatal(err)
		}
		for _, unwanted := range []string{"complete -c c ", "_clau_tool_c", "compdef _clau_tool_c"} {
			if strings.Contains(s, unwanted) {
				t.Errorf("%s script registers c without claude (%q):\n%s", shell, unwanted, s)
			}
		}
		if !strings.Contains(s, "trust untrust") {
			t.Errorf("%s script lost the clau verb list:\n%s", shell, s)
		}
	}
}

func TestCompletionScriptsParse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix shells to parse with")
	}
	for shell, flag := range map[string]string{"bash": "-n", "zsh": "-n", "fish": "--no-execute"} {
		t.Run(shell, func(t *testing.T) {
			bin, err := exec.LookPath(shell)
			if err != nil {
				t.Skipf("%s not on PATH", shell)
			}
			s, err := completionScript(shell, threeTools)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "completions")
			if err := os.WriteFile(file, []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(bin, flag, file).CombinedOutput(); err != nil {
				t.Errorf("%s %s: %v\n%s", shell, flag, err, out)
			}
		})
	}
}
