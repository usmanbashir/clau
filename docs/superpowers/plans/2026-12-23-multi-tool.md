# clau for other coding agents — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** clau launches Codex, Antigravity (`agy`) and user-defined flag-style tools with the same one-word grammar it gives Claude Code (`xs4`, `an2`, `c4`). Nothing an existing Claude Code user relies on changes.

**Architecture:** A `Tool` type becomes the unit of config. `Config.Tools` holds `claude`, `codex`, `agy` and any user tools; today's top-level keys are aliases for `claude`. Each tool's kind picks an adapter that turns a resolved model and effort into argv. Claude Code and flag-style tools share one flag adapter, and Codex has its own file. Resolution is per tool, and argv[0] dispatch maps a command's first letter to a tool prefix after loading config. Linking, list, show, doctor, init and completions all iterate over the tools.

**Tech Stack:** Go (go.mod floor 1.22), stdlib plus BurntSushi/toml v1.6.0. Unit tests are table-driven in `*_test.go`. `integration_test.go` builds clau and a fake agent once in `TestMain`.

**Spec:** `docs/superpowers/specs/2026-12-23-multi-tool-design.md`. Research: `docs/superpowers/research/2026-12-22-other-harnesses.md`. Read the spec's Anti-goals and Rules before any task.

## Global Constraints

- **One dependency.** `go.mod` stays `github.com/BurntSushi/toml v1.6.0`. No imports outside the stdlib.
- **No launch-time probes.** Nothing on a launch path (`runCommand`, `runClau`, `cmdRun`, `__as`, `__launch`) runs another program before the final exec. The `exec.LookPath` inside `execTool` stays the only lookup. `clau doctor` and `clau init` may run `codex` and `agy`; `clau link`, `list` and `completions` may call `exec.LookPath`.
- **Flags and env only.** clau never reads or writes another tool's config or state files, and never writes temp files.
- **Strict config.** Every new key is typed; unknown keys stay an error.
- **No template language.** User tools get plain fields only: `command`, `prefix`, `enabled`, `default_model`, `model_flag`, `effort_flag`, `args`, `models`, `efforts`, `profiles`.
- **Today's behaviour holds.** `co5`, `crev`, `c "prompt"`, `clau o5`, `clau run o5`, `clau show o5`, `clau list --tokens` and every v0.5 config key behave as before. The only intended differences are under "Behaviour changes" below; any other change is a bug.
- **Exec model unchanged.** Exec-and-disappear on Unix, spawn-and-wait on Windows (`exec_unix.go`, `exec_windows.go`).
- **Errors** go through `fatal()` (stderr, exit 1). No new exit codes.
- **Existing tests keep every expected value.** A task may change how a test reaches its value (field paths, signatures) mechanically. An expected value may change only where that task's "Expected-value changes" line says so.
- **After every task:** `go build ./...`, `go vet ./...` and `go test ./...` pass, and `gofmt -l .` prints nothing.
- **Commits:** one short imperative sentence, no prefix (match `git log`), no attribution or "Generated with" lines. Never stage `.gitignore`; it holds the owner's unrelated change.
- **Branching:** work on a branch (`multi-tool`), never on `main`. Ask the owner before the first commit. CI runs only on PRs, so open a draft and run `gh pr ready` once it's green.

### Behaviour changes (all from the spec)

1. **The user's flag wins.** When the user passes the tool's model or effort flag, clau omits its own. `co5 --model sonnet` now execs `claude --effort max --model sonnet`; before, it was `--model opus --effort max --model sonnet`.
2. **Digit-only tokens.** `c4`, `clau 4` and `c 4` launch `claude --effort xhigh`. (`clau 4` and `c 4` used to pass `4` as a prompt.) `clau list --tokens` gains `1` to `5`.
3. **Full command names.** `clau xs4` and `clau a2` launch that tool when the Claude reading doesn't match. They used to pass the word to Claude as a prompt.
4. **Linking.** `clau link` links a tool only when its command is on PATH. It links `x…` and `a…` for an installed Codex and agy, never creates a command named `clau`, and names the tools it linked.
5. **list and doctor.** `clau list` groups by tool. `clau doctor` checks each tool, and reports a missing tool with no links as WARN instead of FAIL.
6. **Windows shims** call `clau __as <command> %*`. The spec suggests `__launch <tool> [token]`; spelling it as the command name makes a shim do exactly what the symlink does. Old shims (`run o5`, `__launch`) keep working until `clau link` rewrites them.

## Review Focus

1. **Prompt text that starts with a tool letter.** `clau "a quick fix"`, `clau "x marks it"` and `x "a2 broke"` must reach the intended tool with the text untouched. Only a word that fully resolves as a token dispatches. Test: Task 6, `TestIntegrationPromptStartingWithPrefix`.
2. **Upgrading with v0.5 links in place.** Symlinks and `.cmd` shims from v0.5 keep launching before the next `clau link`, and that link rewrites the shims. Tests: Task 6, `TestIntegrationLegacyShimVerbs` and `TestSyncLinksRewritesLegacyShims`.
3. **A machine without Claude Code.** A Codex-only user gets `x…` links with a one-line "skipped claude" note. `clau doctor` exits 0 when no `c…` links exist, `clau list` shows Claude as one dim line, and completions skip `c`. Tests: Task 3 `TestSyncLinksNeedsTheToolInstalled`, Task 7 `TestListViewUninstalledTool`, Task 8 `TestDoctorMissingToolWithoutLinksWarns`, Task 10 `TestCompletionsOnlyGivenTools`.
4. **Text that looks like an override but isn't.** A flag spelling after `--`, inside a longer argument (`co5 "explain --model"`), or in a profile's own `flags` must not suppress clau's flag. Tests: Task 2 `TestFlagValues` and `TestUserFlagWins`; Task 4 `TestCodexAdapterSeesUserFlags`.
5. **macOS with XQuartz.** On a case-insensitive filesystem, `/opt/X11/bin/X` collides with a bare one-letter command. Link must skip only that command, say why, and still link the rest. Test: Task 3 `TestSyncLinksCaseInsensitiveCollision`. It runs on the macOS CI runner and skips on case-sensitive filesystems.

## Live checks before building

These come from the spec's "Verify before building". Tasks 1–7 don't depend on them. Task 4 rechecks its spelling table against C1, and Tasks 8 and 11 use the rest. Record every result, with the tool's version, in a new "Verification results (2026-12-23)" section at the end of the research doc.

**Method.** Run each interactive check in a detached tmux session, in a fresh `mktemp -d` directory. Read the screen with `tmux capture-pane -p`. Exit without sending a prompt unless the check says to send one. Change nothing in the tools' own config.

- **C1, Codex spellings.** Codex is installed here. Try each of `-mgpt-6.2-sol`, `--model=gpt-6.2-sol`, `-m=gpt-6.2-sol`, `-cmodel_reasoning_effort=high`, `-c=model_reasoning_effort=high`, `--config=model_reasoning_effort=high` and `-c 'model_reasoning_effort = "high"'`. Does the screen open, and does the status line show that model or effort?
  - A spelling Codex accepts but Task 4's table marks false is a bug in the table.
  - A spelling Codex rejects can stay true, because detecting it only drops clau's own flag.
- **C2, Codex startup cost of `-c`.** Time how long the input prompt takes to appear, with and without `-c model_reasoning_effort=high`, three runs each. If `-c` adds more than about 1 s, Task 11 mentions it in the README's Codex note.
- **C3, Codex unsupported effort.** Send one prompt ("reply with ok") with `-m gpt-6-luna -c model_reasoning_effort=ultra`, and again with `-m gpt-5.5 -c model_reasoning_effort=max`. This uses a little of the owner's Codex quota, so say so first. Does Codex error, silently downgrade, or accept? Task 8's warning wording follows the answer.
- **A1–A5, agy.** These need a signed-in session; ask the owner to sign in, or to run them.
  - A1: does a repeated `--model` or `--effort` take the last value?
  - A2: how does agy exit on an unsupported effort (`--model gemini-4-carbon --effort xhigh`)?
  - A3: what does `agy "some words"` do?
  - A4: what does `agy models` print? Task 8 matches slugs as whole words, which works for any format; confirm it.
  - A5: is `--settings '{"modelProvider":"gemini"}'` honoured with `GEMINI_API_KEY` set? Task 11's README note depends on the answer.

---

### Task 1: Tools as the unit of config, Claude Code first (pure refactor)

**Files:**
- Create: `tool.go`, `adapter.go`, `tool_test.go`
- Modify: `config.go`, `resolve.go`, `main.go`, `link.go`, `commands.go`, `exec_unix.go`, `exec_windows.go`
- Test: every `*_test.go` (mechanical edits only)

**Interfaces:**
- Produces (`tool.go`):
  ```go
  type toolKind int

  const kindClaude toolKind = iota // Task 4 adds kindCodex, Task 5 kindFlag

  type Tool struct {
  	Name         string // the [tools.<name>] key
  	Kind         toolKind
  	Builtin      bool
  	Prefix       string // one lowercase letter
  	Command      string // binary to exec
  	Enabled      bool
  	DefaultModel string // used by digit-only tokens (Task 2)
  	Models       map[string]ModelSpec
  	Efforts      map[string]string // empty: the shared ladder applies
  	Profiles     map[string]Profile
  	ModelFlag    []string // flag-style only (Task 5)
  	EffortFlag   []string // flag-style only; empty: takes no effort
  	Args         []string // flag-style only: leading args
  }

  type Config struct {
  	Efforts map[string]string // the shared digit ladder
  	Bases   map[string]Profile
  	Tools   map[string]Tool
  }

  func cloneTool(t Tool) Tool                           // fresh maps and slices
  func (c Config) toolNames() []string                 // "claude" first, then sorted
  func (c Config) ladder(tool string) map[string]string // the tool's Efforts if non-empty, else c.Efforts
  ```
- Produces: `Profile.Command` replaces `Profile.Claude`, with the same meaning: the binary a profile execs.
- Produces (`adapter.go`):
  ```go
  type adapter interface {
  	modelArgs(model string) []string
  	effortArgs(level string) []string
  }
  type flagAdapter struct{ model, effort []string } // emits model[0] / effort[0]
  var claudeFlags = flagAdapter{model: []string{"--model"}, effort: []string{"--effort"}}
  func adapterFor(t Tool) adapter // kindClaude → claudeFlags
  ```
- Produces (`resolve.go`):
  ```go
  type TokenResolution struct {
  	Tool    string            // tool name; always set
  	Model   string            // "" = the tool's own default
  	Effort  string            // "" = none
  	Flags   []string          // profile flags only
  	Env     map[string]string
  	Command string            // a profile's own binary; "" = the tool's
  }
  func resolveToken(cfg Config, tool, token string) (TokenResolution, bool, error)
  func launchArgv(cfg Config, res TokenResolution, extra []string) (target string, args []string)
  func buildLaunch(cfg Config, res TokenResolution, extra []string) Launch // launchArgv + overlayEnv(os.Environ(), res.Env)
  ```
  `launchArgv` emits, in order: the tool's `Args`, the adapter's model args (if `Model != ""`), its effort args (if `Effort != ""`), `res.Flags`, then `extra`.
- Produces: `tokensOf(cfg Config, tool string) []string`, and `execTool(l Launch) error` (renamed from `execClaude`).

**Expected-value changes:** none.

- [ ] **Step 1: Write the failing tests** in `tool_test.go`:

  ```go
  func TestDefaultConfigClaudeTool(t *testing.T) {
  	cl, ok := defaultConfig().Tools["claude"]
  	if !ok || cl.Name != "claude" || cl.Kind != kindClaude || !cl.Builtin ||
  		cl.Prefix != "c" || cl.Command != "claude" || !cl.Enabled {
  		t.Fatalf("claude tool = %+v", cl)
  	}
  	if got := strings.Join(sortedKeys(cl.Models), " "); got != "f h o s" {
  		t.Errorf("claude letters = %q", got)
  	}
  }

  func TestToolNamesClaudeFirst(t *testing.T) {
  	cfg := Config{Tools: map[string]Tool{"pi": {}, "codex": {}, "claude": {}, "agy": {}}}
  	if got := cfg.toolNames(); !reflect.DeepEqual(got, []string{"claude", "agy", "codex", "pi"}) {
  		t.Errorf("toolNames = %v", got)
  	}
  }

  func TestLaunchArgvClaude(t *testing.T) {
  	cfg := testConfig()
  	res, _, _ := resolveToken(cfg, "claude", "s3")
  	if target, args := launchArgv(cfg, res, []string{"hi"}); target != "claude" ||
  		!reflect.DeepEqual(args, []string{"--model", "sonnet", "--effort", "high", "hi"}) {
  		t.Errorf("s3 = %q %v", target, args)
  	}
  	res, _, _ = resolveToken(cfg, "claude", "work")
  	if target, args := launchArgv(cfg, res, nil); target != "claude-alt" || len(args) != 0 {
  		t.Errorf("work = %q %v", target, args)
  	}
  }
  ```
  Also add:
  - `TestCloneToolIsDeep`: mutating the clone's Models, Profiles, Efforts and Args leaves the original unchanged.
  - `TestLadderFallsBackToShared`: a tool whose Efforts is nil or empty gets `cfg.Efforts`; a tool with `{"6": "ultra"}` gets that table.
  - `TestApplyConfigDataDoesNotMutateTools`: layer `[models]\nz = "zed"\n[profiles.p]\nmodel = "x"\n` over `defaultConfig()`; the base's claude tool has no `z` and no `p` afterwards.

- [ ] **Step 2: Run** `go test ./...`. Expect compile errors (`Tools`, `cloneTool` and `launchArgv` are undefined).

- [ ] **Step 3: Implement the refactor.**
  - `defaultConfig()` returns today's five-level `Efforts`, empty `Bases`, and a `Tools` map with one entry, `"claude"`: today's four letters, `Prefix "c"`, `Command "claude"`, `Builtin`, `Enabled`.
  - `applyConfigData` writes the top-level `claude`, `[models]` and `[profiles]` into a cloned `Tools["claude"]`. It clones `Tools` and every tool it touches, so the cfg argument is never mutated.
  - `rawProfile` and `rawBase` keep the `claude` TOML key and store it in `Profile.Command`. `flattenProfile` fills `Command` where it used to fill `Claude`.
  - `resolveToken` keeps today's rules and error text, reading `cfg.Tools[tool]` and `cfg.ladder(tool)`. An unknown tool name returns `found=false`.
  - Every caller passes `"claude"`: `runLauncher`, `runNamed`, `cmdRun`, `showView`, `linkNames`, `tokensOf`, the list and show helpers, and `doctorFindings` (whose shadow check builds a profile-less copy of the claude tool).
  - `showView`'s `launches` row prints the target and `launchArgv(cfg, res, nil)`, joined by spaces.
  - `dispatch` and `shimContent` don't change.

- [ ] **Step 4: Update the existing tests mechanically**, and nothing else:

  | Was | Becomes |
  |---|---|
  | `cfg.Models`, `cfg.Profiles` | `cfg.Tools["claude"].Models`, `cfg.Tools["claude"].Profiles` |
  | `cfg.Claude` (read) | `cfg.Tools["claude"].Command` |
  | `cfg.Claude = X` | `setToolCommand(cfg, "claude", X)`, a helper in `tool_test.go` that copies the tool, sets `Command` and stores it back |
  | `Profile{Claude: X}`, `p.Claude`, `res.Claude` | `Command` |
  | `resolveToken(cfg, tok)` | `resolveToken(cfg, "claude", tok)` |
  | an assertion on `res.Flags` | an assertion on `argvOf(cfg, res)`, a helper returning `launchArgv(cfg, res, nil)`'s args |
  | `TokenResolution{}` | `TokenResolution{Tool: "claude"}` |
  | `tokensOf(cfg)` | `tokensOf(cfg, "claude")` |

- [ ] **Step 5: Verify.** `go test ./...` passes, and `git diff -- '*_test.go'` changes no string or number literal in any expectation.

- [ ] **Step 6: Commit.** `git commit -m "Hold each coding agent's config in a Tool, starting with Claude Code"`

---

### Task 2: The user's flag wins, and digit-only tokens

**Files:**
- Create: `adapter_test.go`
- Modify: `adapter.go`, `resolve.go`, `link.go`, `commands.go` (`kindLine`)
- Test: `resolve_test.go`, `link_test.go`, `commands_test.go`, `integration_test.go`

**Interfaces:**
- Consumes: Task 1's `adapter`, `flagAdapter`, `launchArgv` and `Tool.DefaultModel`.
- Produces:
  ```go
  // flagValues returns the value of every occurrence of a flag in args, in order.
  func flagValues(args, spellings []string) []string
  // added to the adapter interface:
  setsModel(userArgs []string) bool
  setsEffort(userArgs []string) bool
  // true unless the tool is flag-style with no EffortFlag (Task 5 adds that kind),
  // so claude and codex always take effort
  func (t Tool) takesEffort() bool
  ```
- Produces: `resolveToken(cfg, tool, "4")` returns `{Tool, Model: t.DefaultModel, Effort: ladder["4"]}` when the tool takes effort. `tokensOf` and `linkNames` include the ladder digits on their own (`4`, `c4`).

**Rules for `flagValues`** (put them in its doc comment):
- Every arg is examined on its own; values are never skipped. Scanning stops at a bare `--`.
- For each spelling `s`:
  - `arg == s` takes the next arg as its value, or `""` at the end of args;
  - `strings.HasPrefix(arg, s+"=")` takes the rest of the arg;
  - a one-letter single-dash spelling (`-m`) also matches attached (`-mX` gives `X`). Check the `=` form before the attached form.

**Override rule.**
- `flagAdapter.setsModel` is true when `flagValues(args, a.model)` is non-empty. `setsEffort` is the same, and is false when `a.effort` is empty.
- `launchArgv` emits model args only if `Model != ""` and `!ad.setsModel(extra)`; the same holds for effort.
- Profile flags are never scanned.

**Digit-only show text.** `kindLine` for a digit-only token reads `digit alone: claude's default model + 4 (effort xhigh)`, or `digit alone: opus (default_model) + 4 (effort xhigh)` when the tool sets one.

**Expected-value changes:**
- `TestTokensOf`: the wanted string gains `1 2 3 4 5 ` at the front.
- `TestLinkNames`: gains `c1` to `c5` after `c`.
- `TestSyncLinksCreatesAndPrunes`: the counts go from 26 to 31.
- `TestFooterLine`:
  - `24` becomes `29`.
  - `5 project-only` becomes `6`, because the project ladder's lone digit `6` is now a project-only token.
  - `23 of 24` becomes `28 of 29`.

- [ ] **Step 1: Write the failing tests.**

  `adapter_test.go`:
  ```go
  func TestFlagValues(t *testing.T) {
  	sp := []string{"--model", "-m"}
  	cases := []struct{ args, want []string }{
  		{[]string{"--model", "x"}, []string{"x"}},
  		{[]string{"--model=x"}, []string{"x"}},
  		{[]string{"-m", "x"}, []string{"x"}},
  		{[]string{"-mx"}, []string{"x"}},
  		{[]string{"-m=x"}, []string{"x"}},
  		{[]string{"--model"}, []string{""}},
  		{[]string{"hi", "--model", "a", "--model=b"}, []string{"a", "b"}},
  		{[]string{"--modelx", "y"}, nil},
  		{[]string{"explain --model"}, nil},
  		{[]string{"--", "--model", "x"}, nil},
  	}
  	for _, c := range cases {
  		if got := flagValues(c.args, sp); !reflect.DeepEqual(got, c.want) {
  			t.Errorf("flagValues(%q) = %q, want %q", c.args, got, c.want)
  		}
  	}
  }
  ```
  `resolve_test.go`:
  ```go
  func TestUserFlagWins(t *testing.T) {
  	cfg := testConfig()
  	cfg.Tools["claude"].Profiles["pinned"] = Profile{Model: "opus", Flags: []string{"--model", "x"}}
  	cases := []struct {
  		token       string
  		extra, want []string
  	}{
  		{"o5", []string{"--model", "sonnet"}, []string{"--effort", "max", "--model", "sonnet"}},
  		{"o5", []string{"--model=sonnet", "hi"}, []string{"--effort", "max", "--model=sonnet", "hi"}},
  		{"o5", []string{"--effort", "low"}, []string{"--model", "opus", "--effort", "low"}},
  		{"o5", []string{"--effort=low", "--model", "x"}, []string{"--effort=low", "--model", "x"}},
  		{"o5", []string{"explain --model"}, []string{"--model", "opus", "--effort", "max", "explain --model"}},
  		{"o5", []string{"--", "--model", "x"}, []string{"--model", "opus", "--effort", "max", "--", "--model", "x"}},
  		{"rev", []string{"--effort", "low"}, []string{"--model", "opus", "--append-system-prompt", "Review code.", "--effort", "low"}},
  		{"pinned", nil, []string{"--model", "opus", "--model", "x"}}, // profile flags aren't scanned
  	}
  	// for each: res := resolveToken(cfg, "claude", c.token); args of launchArgv(cfg, res, c.extra) == c.want
  }
  ```
  Also add:
  - `TestResolveDigitOnly`:
    - `"4"` is found, with Model `""` and Effort `"xhigh"`, and argv `[--effort xhigh]`;
    - `"9"` is not found;
    - with `DefaultModel: "opus"` on the claude tool, argv is `[--model opus --effort xhigh]`.
  - `TestShowViewKinds`: gains the two digit-only kind lines above.
  - Integration tests:
    - `TestIntegrationUserModelFlagWins`: `runShortcut(t, bin, "co5", integrationConfig, "--model", "sonnet", "hi")` records `--effort\tmax\t--model\tsonnet\thi`.
    - `TestIntegrationDigitOnly`: invoking `c4` records `--effort\txhigh`.

- [ ] **Step 2: Run** `go test ./...`. Expect `flagValues` undefined.
- [ ] **Step 3: Implement** the rules above.
- [ ] **Step 4: Apply the expected-value changes, then run `go test ./...`.** Expect PASS.
- [ ] **Step 5: Commit.** `git commit -m "Let the user's own model or effort flag replace clau's, and add digit-only tokens"`

---

### Task 3: Link only installed tools

**Files:**
- Modify: `link.go`, `main.go` (`cmdLink`)
- Test: `link_test.go`, `integration_test.go`

**Interfaces:**
- Consumes: `Config.toolNames`, `tokensOf`.
- Produces:
  ```go
  type linkEntry struct {
  	Name    string // command name, e.g. "co5"
  	Tool    string
  	Command string // what it execs: the profile's own Command, else the tool's
  }
  func linkEntries(cfg Config) []linkEntry // enabled tools only, sorted by Name, never "clau"
  func linkNames(cfg Config) []string      // the Names of linkEntries
  func onPath(command string) bool         // exec.LookPath(command) == nil
  func syncLinks(cfg Config, dir, clauPath, goos string, force bool, installed func(command string) bool) (linkReport, error)
  type linkReport struct {
  	Created, Kept, Skipped, Pruned []string
  	Missing []string // "claude: `claude` not found on PATH" (a tool's command) or "cwork: `claude-alt` not found on PATH" (a profile's own)
  	Tools   []string // tools with a command created or kept, in toolNames order
  }
  ```
- **Rules:**
  - An entry whose Command isn't installed is neither created nor pruned, so a transient PATH can't wipe existing links.
  - Missing gets one line per tool command and one per profile command.
  - Skipped still counts only collisions and existing foreign files.
  - Everything else works as today.
- **`cmdLink` output:**
  - each Missing line goes to stderr as `clau: skipped <line>`;
  - the summary is `linked %d, kept %d, skipped %d, pruned %d in %s for <Tools joined by ", ">`, without ` for …` when Tools is empty.

**Expected-value changes:** none. Existing `syncLinks` calls gain `onPathOnly("claude")`.

- [ ] **Step 1: Write the failing tests** in `link_test.go`:

  ```go
  // onPathOnly reports the named commands as installed and nothing else.
  func onPathOnly(cmds ...string) func(string) bool

  func TestLinkEntries(t *testing.T) {
  	cfg := defaultConfig()
  	cfg.Tools["claude"].Profiles["lau"] = Profile{Model: "opus"} // would be the command "clau"
  	cfg.Tools["claude"].Profiles["work"] = Profile{Command: "claude-alt"}
  	// no entry is named "clau";
  	// "cwork" is {cwork claude claude-alt}; "co5" is {co5 claude claude}
  }

  func TestSyncLinksNeedsTheToolInstalled(t *testing.T) {
  	// owned links co5 and cgone already exist in dir; nothing is installed
  	rep, err := syncLinks(cfg, dir, clauPath, runtime.GOOS, false, onPathOnly())
  	// rep.Created is empty; rep.Missing == ["claude: `claude` not found on PATH"];
  	// co5 still exists; rep.Pruned == ["cgone"]; rep.Tools is empty
  }
  ```
  Also add:
  - `TestSyncLinksChecksProfileCommand`: profile `work` has Command `claude-alt` and only `claude` is installed. `cwork` isn't created, Missing is `["cwork: `claude-alt` not found on PATH"]`, and Tools is `["claude"]`.
  - `TestSyncLinksCaseInsensitiveCollision`:
    - Write an executable `C` (`C.exe` on Windows) into a PATH dir. If stat-ing `c` (`c.exe`) in that dir fails, `t.Skip("case-sensitive filesystem")`.
    - Otherwise, `rep.Skipped` has an entry starting `c (collides with`, and `co5` is created.
  - `TestIntegrationLinkSkipsMissingCommand`:
    - Config `[profiles.work]\nclaude = "missing-claude-wrapper"\n`, with `PATH=fakeClaudeDir`.
    - stderr contains ``clau: skipped cwork: `missing-claude-wrapper` not found on PATH``, and stdout contains ` for claude`. Don't pin the whole tool list: from Task 6 on, `fakeClaudeDir` also holds `codex` and `agy`.
    - The link dir has `co5` and no `cwork`.

- [ ] **Step 2: Run** `go test ./...`. Expect compile errors (`linkEntries` undefined, `syncLinks` argument count).
- [ ] **Step 3: Implement** the rules above. Excluding `clau` fixes a latent bug: a Claude profile named `lau` used to target the clau binary's own name.
- [ ] **Step 4: Run** `go test ./...`. Expect PASS.
- [ ] **Step 5: Commit.** `git commit -m "Link only the tools whose command is on PATH"`

---

### Task 4: Codex adapter

**Files:**
- Create: `adapter_codex.go`, `adapter_codex_test.go`
- Modify: `tool.go` (`kindCodex`), `adapter.go` (`adapterFor` case)

**Interfaces:**
- Consumes: `flagValues`.
- Produces: `kindCodex`, and `type codexAdapter struct{}` implementing `adapter`:
  - `modelArgs(m)` returns `["-m", m]`; `effortArgs(l)` returns `["-c", "model_reasoning_effort=" + l]`.
  - `setsModel`: `flagValues(args, ["-m", "--model"])` is non-empty.
  - `setsEffort`: some value of `flagValues(args, ["-c", "--config"])` has the key `model_reasoning_effort`. The key is the text before the first `=`, with spaces trimmed.
  - `const codexEffortKey = "model_reasoning_effort"`. Its comment cites openai/codex#65357 (`-c` frozen to legacy keys) and says to switch once Codex ships a dedicated effort flag.

- [ ] **Step 1: Write the failing tests:**

  ```go
  func TestCodexAdapterEmits(t *testing.T) {
  	a := adapterFor(Tool{Kind: kindCodex})
  	if got := a.modelArgs("gpt-6.2-sol"); !reflect.DeepEqual(got, []string{"-m", "gpt-6.2-sol"}) {
  		t.Errorf("modelArgs = %q", got)
  	}
  	if got := a.effortArgs("xhigh"); !reflect.DeepEqual(got, []string{"-c", "model_reasoning_effort=xhigh"}) {
  		t.Errorf("effortArgs = %q", got)
  	}
  }

  func TestCodexAdapterSeesUserFlags(t *testing.T) {
  	a := codexAdapter{}
  	model := map[string]bool{
  		"-m x": true, "-mx": true, "--model x": true, "--model=x": true, "-m=x": true,
  		"--modelx": false, "-- -m x": false, "-c model=x": false, "hi": false,
  	}
  	effort := map[string]bool{
  		"-c model_reasoning_effort=low":          true,
  		"-cmodel_reasoning_effort=low":           true,
  		"--config model_reasoning_effort=low":    true,
  		"--config=model_reasoning_effort=low":    true,
  		"-c=model_reasoning_effort=low":          true,
  		`-c model_reasoning_effort = "low"`:      true, // split as two args: "-c", `model_reasoning_effort = "low"`
  		"-c model_reasoning_summary=auto":        false,
  		"-c model=x":                             false,
  		"-- -c model_reasoning_effort=low":       false,
  		"--configx model_reasoning_effort=low":   false,
  	}
  	// split each key on the first space into args (keep the rest whole); assert setsModel/setsEffort
  }
  ```

- [ ] **Step 2: Run** `go test -run Codex ./...`. Expect `kindCodex` undefined.
- [ ] **Step 3: Implement** `adapter_codex.go` and the `adapterFor` case.
- [ ] **Step 4: Run** `go test ./...`. Expect PASS. Check the table against live check C1 if it has run.
- [ ] **Step 5: Commit.** `git commit -m "Add the Codex adapter"`

---

### Task 5: `[tools.*]` config, built-in Codex and agy, user-defined tools

**Files:**
- Modify:
  - `config.go`, `tool.go` (defaults, `kindFlag`, `takesEffort`), `adapter.go` (the `kindFlag` case), `resolve.go` (error text);
  - the `applyConfigData` callers in `project.go` and `commands.go` (`cmdTrust`).
- Test: `config_test.go`, `resolve_test.go`, `project_test.go`, `link_test.go`

**Interfaces:**
- Consumes: `Tool`, `cloneTool`, `flagAdapter`, `codexAdapter`.
- Produces:
  ```go
  const kindFlag toolKind // flag-style: the agy preset and user tools
  func applyConfigData(cfg Config, path string, data []byte, project bool) (Config, error)
  func applyConfigFile(cfg Config, path string, project bool) (Config, error)
  func modelsTable(tool string) string // "[models]" for claude, "[tools.<name>.models]" otherwise
  ```
- `defaultConfig()` adds two built-in tools, both with empty Models and Profiles:
  - `codex`: `kindCodex`, `Builtin`, `Prefix "x"`, `Command "codex"`, `Enabled`.
  - `agy`: `kindFlag`, `Builtin`, `Prefix "a"`, `Command "agy"`, `Enabled`, `ModelFlag ["--model"]`, `EffortFlag ["--effort"]`.
- `takesEffort` for `kindFlag` is `len(EffortFlag) > 0`. `adapterFor(kindFlag)` returns `flagAdapter{t.ModelFlag, t.EffortFlag}`.
- `resolveToken` changes:
  - A letter+digit token on a tool without effort is an error: `tool "pi" takes no effort digits: it has no effort_flag`.
  - A digit-only token there is not found.
  - The `efforts = false` error names `modelsTable(tool)`.
- `loadConfig` passes `project=false`. `loadEffectiveConfig` and `cmdTrust` pass `true`.

**Raw schema:**
- `rawConfig.Tools map[string]rawTool \`toml:"tools"\``.
- `rawTool` fields:

  | Key | Type | Notes |
  |---|---|---|
  | `command`, `prefix`, `default_model` | `*string` | |
  | `enabled` | `*bool` | |
  | `models` | `map[string]toml.Primitive` | |
  | `efforts` | `map[string]string` | |
  | `profiles` | `map[string]rawToolProfile` | |
  | `model_flag`, `effort_flag` | `any` | a string or an array of strings |
  | `args` | `[]string` | presence from `md.IsDefined` |

- `rawToolProfile` is `rawProfile` with a `command` key and no `claude` key.
- `rawProfile` and `rawBase` gain `Command string \`toml:"command"\``.

**Rules for each layer.** Every error names the file, as today; the quoted text is the substring the tests pin.
1. **Both spellings in one file.** Error `keep one` for any of: top-level `claude` with `[tools.claude] command`; `[models]` with `[tools.claude.models]`; `[profiles]` with `[tools.claude.profiles]`; a profile or base with both `claude` and `command`.
2. **Tool names** must match `profileNameRe`: `invalid tool name`.
3. **Built-in flags.** `claude` or `codex` with `model_flag`, `effort_flag` or `args`: `<name> is built in; its flags aren't configurable`.
4. **Prefix values.** A prefix must match `^[a-z]$`: `must be one lowercase letter`.
5. **Prefixes in a project layer.**
   - Setting a prefix for a tool cfg already has: `can't be set in a project file`.
   - A new tool whose prefix equals any tool's prefix in cfg, enabled or not: `the global config gives it to <name>`.
6. **Empty values.** `command` or `default_model` set to `""`: `empty command` or `empty default_model`.
7. **`model_flag` and `effort_flag`.**
   - A string becomes a one-entry list; an array of strings is used as is.
   - Any other type: `string or an array of strings`.
   - An empty string, empty array or empty entry: `empty`.
   - An entry not starting with `-`: `must start with "-"`.
8. **Models, efforts and profiles.**
   - `models` parse with the same rules and errors as `[models]`; factor out `parseModels`.
   - `efforts` parse like `[efforts]`; a non-empty table replaces the tool's Efforts.
   - `profiles` work like `[profiles]`: `extends` resolves against `cfg.Bases`, and the "is a profile" check looks at this tool's profiles.
9. **New tools.** A name not in cfg is a user tool: `kindFlag`, `Command` defaults to the name, `Enabled` defaults to true. By the end of the layer it must have a Prefix (`need a prefix`) and a ModelFlag (`need a model_flag`).
10. **Merging.**
    - models merge per key;
    - profiles replace their namesakes wholesale;
    - a non-empty efforts table replaces wholesale;
    - `command`, `default_model`, `enabled`, `prefix` (global layer only), `model_flag`, `effort_flag` and `args` override when set.

**After each layer**, prefixes must be unique among enabled tools: `prefix "x" is used by both codex and grok`.

**Expected-value changes:**
- `TestLinkNames`: gains `a a1 a2 a3 a4 a5` and `x x1 x2 x3 x4 x5`, sorted in.
- Existing `applyConfigFile` and `applyConfigData` calls in tests that layer a project gain `true`.

- [ ] **Step 1: Write the failing tests** in `config_test.go`:

  ```go
  func TestLoadConfigTools(t *testing.T) {
  	cfg, err := loadConfig(writeConfig(t, `
  [tools.codex]
  default_model = "gpt-6.2-sol"
  [tools.codex.models]
  s = "gpt-6.2-sol"
  o = { model = "gpt-5.5", efforts = false }
  [tools.codex.efforts]
  6 = "ultra"
  [tools.codex.profiles.rev]
  model = "gpt-6.2-sol"
  effort = "high"
  flags = ["-s", "read-only"]
  command = "codex-nightly"

  [tools.pi]
  prefix = "p"
  model_flag = ["--model", "-m"]
  effort_flag = "--thinking"
  args = ["chat"]
  [tools.pi.models]
  o = "anthropic/claude-opus-5-5"
  `))
  	// codex: DefaultModel gpt-6.2-sol; Models s, and o with Efforts false; Efforts {"6": "ultra"};
  	//   profile rev with Command codex-nightly
  	// pi: kindFlag, Prefix p, Command "pi", ModelFlag [--model -m], EffortFlag [--thinking], Args [chat], Enabled
  	// cfg.Efforts is still the shared five
  }

  func TestLoadConfigRejectsBadTools(t *testing.T) {
  	cases := []struct{ name, body, wantErr string }{
  		{"claude twice", "claude = \"a\"\n[tools.claude]\ncommand = \"b\"\n", "keep one"},
  		{"models twice", "[models]\ng = \"x\"\n[tools.claude.models]\nh = \"y\"\n", "keep one"},
  		{"profiles twice", "[profiles.a]\nmodel = \"x\"\n[tools.claude.profiles.b]\nmodel = \"y\"\n", "keep one"},
  		{"claude and command", "[profiles.a]\nclaude = \"x\"\ncommand = \"y\"\n", "keep one"},
  		{"claude in tool profile", "[tools.codex.profiles.a]\nclaude = \"x\"\n", "claude"},
  		{"codex flags", "[tools.codex]\nmodel_flag = \"-m\"\n", "codex is built in"},
  		{"claude args", "[tools.claude]\nargs = []\n", "claude is built in"},
  		{"no prefix", "[tools.pi]\nmodel_flag = \"--model\"\n", "need a prefix"},
  		{"no model_flag", "[tools.pi]\nprefix = \"p\"\n", "need a model_flag"},
  		{"long prefix", "[tools.codex]\nprefix = \"xx\"\n", "one lowercase letter"},
  		{"upper prefix", "[tools.codex]\nprefix = \"X\"\n", "one lowercase letter"},
  		{"prefix clash", "[tools.pi]\nprefix = \"x\"\nmodel_flag = \"--model\"\n", "used by both"},
  		{"tool name", "[tools.Bad_Name]\nprefix = \"b\"\nmodel_flag = \"--m\"\n", "tool name"},
  		{"flag type", "[tools.pi]\nprefix = \"p\"\nmodel_flag = 5\n", "string or an array"},
  		{"flag empty", "[tools.pi]\nprefix = \"p\"\nmodel_flag = []\n", "empty"},
  		{"flag no dash", "[tools.pi]\nprefix = \"p\"\nmodel_flag = \"model\"\n", `start with "-"`},
  		{"empty default_model", "[tools.codex]\ndefault_model = \"\"\n", "empty default_model"},
  		{"empty command", "[tools.codex]\ncommand = \"\"\n", "empty command"},
  		{"unknown key", "[tools.codex]\ncomand = \"x\"\n", "comand"},
  		{"model key", "[tools.codex.models]\nS = \"x\"\n", "model key"},
  	}
  	// as TestLoadConfigRejectsBadInput
  }
  ```
  Also add:
  - `TestDefaultConfigBuiltinTools`: codex and agy match the defaults above, with no letters.
  - `TestLoadConfigClaudeToolSpelling`: `[tools.claude] command = "ccr"`, `[tools.claude.models] g = "glm"` and `[tools.claude.profiles.q] command = "x"` load the same as the top-level spellings.
  - `TestDisabledToolFreesItsPrefix`: `[tools.codex] enabled = false` with `[tools.grok] prefix = "x"`, `model_flag = "-m"` loads.
  - `TestApplyProjectLayerTools`. Global config: codex letter `s`, codex profile `rev` with flags, and tool `pi`.
    - Applying these with `project=true` gives:
      - `[tools.codex.models] t = "gpt-6.1-terra"`: both `s` and `t` exist;
      - `[tools.codex.profiles.rev] model = "other"`: rev replaced, with no flags;
      - `[tools.codex.efforts] 6 = "ultra"`: codex's ladder is `{6}`, and claude's is still the shared five;
      - `[tools.codex] enabled = false`: codex is disabled;
      - `[tools.agy] model_flag = "--model-id"`: agy's ModelFlag is replaced;
      - a new `[tools.kiro] prefix = "k"`, `model_flag = "--model"`, `args = ["chat"]`: added.
    - These are errors with `project=true`:
      - `[tools.codex] prefix = "q"` and `[tools.pi] prefix = "q"`: `can't be set in a project file`. The codex line loads with `project=false`.
      - With codex disabled globally, a new `[tools.grok] prefix = "x"`, `model_flag = "-m"`: `global config gives it to codex`.
  - `TestResolveOtherTools` in `resolve_test.go`. Load a config with codex letters `s` and `o` (efforts false), `default_model = "gpt-6.2-sol"` and profile `rev` as above; agy `n = "gemini-4-neon"`; and pi with no `effort_flag`, `args = ["chat"]` and letter `o`. Each row gives the tool, token, extra args, then the expected target and args:
    - `codex s4` → `codex [-m gpt-6.2-sol -c model_reasoning_effort=xhigh]`
    - `codex 4` → the same; `default_model` supplies the model
    - `codex s4 -m other` → `codex [-c model_reasoning_effort=xhigh -m other]`
    - `codex o3` → error `efforts = false is set for "o" in [tools.codex.models]`
    - `codex rev` → `codex-nightly [-m gpt-6.2-sol -c model_reasoning_effort=high -s read-only]`
    - `agy n2` → `agy [--model gemini-4-neon --effort medium]`
    - `agy 2` → `agy [--effort medium]`
    - `pi o hi` → `pi [chat --model anthropic/claude-opus-5-5 hi]`
    - `pi o3` → error `takes no effort digits`
    - `pi 3` → not found

- [ ] **Step 2: Run** `go test ./...`. Expect FAIL (unknown key `tools`, `kindFlag` undefined).
- [ ] **Step 3: Implement** the schema and rules above.
- [ ] **Step 4: Apply the expected-value changes, then run `go test ./...`.** Expect PASS.
- [ ] **Step 5: Commit.** `git commit -m "Add [tools.*] config with built-in Codex and agy and user-defined tools"`

---

### Task 6: Dispatch and launch for every tool

**Files:**
- Modify: `main.go`, `link.go` (`shimContent`, `writeLink`, the shim comparison in `syncLinks`), `commands.go` (doctor's stale-link check), `testdata/fakeclaude/main.go`
- Test: `main_test.go`, `link_test.go`, `commands_test.go`, `integration_test.go`

**Interfaces:**
- Consumes: `resolveToken`, `buildLaunch`, `Config.Tools`, `linkEntries`.
- Produces:
  ```go
  type action struct {
  	kind string // "management", "launch" (clau's own launcher), "command" (any other name)
  	verb string
  	name string // the invoked command name, for kind "command"
  	args []string
  }
  func dispatch(name string, args []string) action // pure; "clau" is handled as today
  // toolForCommand maps a command name to the tool whose prefix is its first
  // letter (an enabled tool wins over a disabled one with that prefix) and the
  // token after it ("" for the bare prefix). ok is false when no tool has that prefix.
  func toolForCommand(cfg Config, name string) (t Tool, token string, ok bool)
  // resolveArg reads `clau <arg>`, `clau run <arg>` and `clau show <arg>`:
  // the Claude token first, then a full command name with a non-empty token.
  func resolveArg(cfg Config, arg string) (TokenResolution, bool, error)
  func disabledErr(t Tool) error // "codex is disabled ([tools.codex] enabled = false); run `clau link` to remove its commands"
  func runCommand(name string, args []string)              // argv[0] dispatch and __as
  func runLauncher(cfg Config, tool string, args []string) // bare prefix: "--" passthrough, a resolving first arg, else passthrough
  func launch(cfg Config, res TokenResolution, extra []string) // fatal(disabledErr) for a disabled tool, then exec
  func shimContent(clauPath, name string) string            // `"<clau>" __as <name> %*`
  ```
- **Verbs.**
  - `reservedVerbs` gains `__as`. `clau __as <name> [args]` calls `runCommand`.
  - `clau __launch [args]` stays the Claude launcher, for v0.5 shims.
  - `clau run <arg>` uses `resolveArg`, else `unknown shortcut token`.
- **`clau [args]` (`runClau`).**
  - No args, or `--` first: Claude passthrough.
  - `resolveArg` finds it: launch. An error from it is fatal.
  - Otherwise: Claude passthrough.
- **Errors.**
  - Unknown prefix: `unrecognized invocation name %q; expected clau or a tool prefix (c, x, a)`, listing enabled prefixes in `toolNames` order.
  - A named token that no longer resolves keeps `shortcut %q no longer exists in config; …`, with the token after the prefix.
- **Doctor's stale-link check** classifies each owned link with `toolForCommand`:
  - no tool: stale, `(no tool uses the prefix q)`;
  - a disabled tool: stale, `(codex is disabled)`;
  - a bare prefix: fine;
  - a token that doesn't resolve: today's message.
- **Fake agent.**
  - `testdata/fakeclaude/main.go` also writes `BIN\t<os.Args[0] basename, .exe trimmed>`, and records `CLAU_FAKE_*` env vars next to `ANTHROPIC_*`.
  - `TestMain` copies the built fake to `codex`, `agy` and `fakeagent` in `fakeClaudeDir` (`.exe` on Windows).
  - `recorded` gains `bin string`.
  - Add `runShortcutFails(t, bin, invokeAs, cfg, args...) string`, which returns the combined output and fails the test on exit 0.

**Expected-value changes:**
- `TestDispatch`: `c`, `co5`, `crev` and `weird` become `action{kind: "command", name: <same>}`.
- `TestShimContent` and `TestSyncLinksWindowsWritesShims`: `run o5 %*` becomes `__as co5 %*`, and `__launch %*` becomes `__as c %*`.

- [ ] **Step 1: Write the failing tests.**

  Integration:
  ```go
  const toolsConfig = `
  [tools.codex.models]
  s = "gpt-6.2-sol"
  [tools.agy.models]
  n = "gemini-4-neon"
  [tools.pi]
  command = "fakeagent"
  prefix = "p"
  model_flag = "--model"
  effort_flag = "--thinking"
  args = ["chat"]
  [tools.pi.models]
  o = "anthropic/claude-opus-5-5"
  `

  func TestIntegrationToolShortcuts(t *testing.T) {
  	cases := []struct {
  		invokeAs   string
  		args       []string
  		bin, argv  string // argv tab-joined
  	}{
  		{"xs4", []string{"hi"}, "codex", "-m\tgpt-6.2-sol\t-c\tmodel_reasoning_effort=xhigh\thi"},
  		{"x4", nil, "codex", "-c\tmodel_reasoning_effort=xhigh"},
  		{"xs4", []string{"-m", "other"}, "codex", "-c\tmodel_reasoning_effort=xhigh\t-m\tother"},
  		{"an2", nil, "agy", "--model\tgemini-4-neon\t--effort\tmedium"},
  		{"po3", []string{"hi"}, "fakeagent", "chat\t--model\tanthropic/claude-opus-5-5\t--thinking\thigh\thi"},
  		{"x", []string{"s4", "fix it"}, "codex", "-m\tgpt-6.2-sol\t-c\tmodel_reasoning_effort=xhigh\tfix it"},
  		{"x", []string{"fix it"}, "codex", "fix it"},
  		{"x", []string{"--", "s4"}, "codex", "s4"},
  		{"clau", []string{"xs4", "hi"}, "codex", "-m\tgpt-6.2-sol\t-c\tmodel_reasoning_effort=xhigh\thi"},
  		{"clau", []string{"run", "an2"}, "agy", "--model\tgemini-4-neon\t--effort\tmedium"},
  		{"clau", []string{"__as", "xs4", "hi"}, "codex", "-m\tgpt-6.2-sol\t-c\tmodel_reasoning_effort=xhigh\thi"},
  		{"clau", []string{"o5"}, "claude", "--model\topus\t--effort\tmax"},
  	}
  	// run each case in its own t.Run, so runShortcut's Windows skip for symlink
  	// names skips only that case; then runShortcut(t, bin, c.invokeAs, toolsConfig, c.args...)
  	// and check rec.bin and the joined argv
  }

  func TestIntegrationPromptStartingWithPrefix(t *testing.T) {
  	// clau ["x marks it"] → claude, argv "x marks it"
  	// clau ["a quick fix"] → claude, argv "a quick fix"
  	// x ["a2 broke"]       → codex, argv "a2 broke"
  	// c ["xs4"]            → claude, argv "xs4" (c's launcher reads Claude tokens only)
  }
  ```
  Also add:
  - `TestIntegrationLegacyShimVerbs`: `clau __launch hi` launches claude with `hi`, and `clau run o5` launches claude with `--model opus --effort max`.
  - `TestIntegrationDisabledToolErrors`: with `toolsConfig` plus `[tools.codex]\nenabled = false`, both invoking `xs4` and `clau xs4` fail with `codex is disabled`.
  - `TestIntegrationUnknownPrefixErrors`: invoking `zq` fails with `unrecognized invocation name "zq"`.
  - `TestIntegrationProjectOnlyTool`: a trusted `.clau.toml` defines `[tools.kiro]` with `command = "fakeagent"`, `prefix = "k"`, `model_flag = "--model"` and letter `o`. `clau ko` (through `runInProject`) runs `fakeagent` with `--model …`.

  Unit tests:
  - `TestToolForCommand` uses `defaultConfig()` plus `pi` on prefix `p`:
    - `c` → claude, `""`; `co5` → claude, `o5`; `xs4` → codex, `s4`; `a` → agy, `""`; `pq` → pi, `q`;
    - `zq` and `""` → ok false;
    - with codex disabled and grok on `x`, `x4` → grok;
    - with codex disabled alone, `x4` → codex, with `Enabled` false.
  - `TestResolveArg` uses codex letter `s`:
    - `o5` and `co5` → claude; `xs4` and `x4` → codex; `4` → claude;
    - `fix it` and `x marks it` → not found;
    - with a claude letter `x = "xmodel"`, `x4` → claude, because the Claude reading wins.
  - `TestSyncLinksRewritesLegacyShims`: goos `"windows"`, and `co5.cmd` holds the v0.5 body `@echo off\r\n:: clau-shim\r\n"<clau>" run o5 %*\r\n`. After `syncLinks`, `co5` is in Created and its body contains `__as co5`.
  - `TestDoctorStaleLinksAcrossTools` uses owned links and codex letter `s`:
    - `xs4` is not stale;
    - `xq` is stale with today's message;
    - `zq` is stale with `no tool uses the prefix`;
    - with codex disabled, `x4` is stale with `codex is disabled`.

- [ ] **Step 2: Run** `go test ./...`. Expect FAIL.
- [ ] **Step 3: Implement.** Today's `runNamed` folds into `runCommand`.
- [ ] **Step 4: Apply the expected-value changes, then run `go test ./...`.** Expect PASS.
- [ ] **Step 5: Commit.** `git commit -m "Dispatch every tool's commands by prefix"`

---

### Task 7: list and show for every tool

**Files:**
- Modify: `commands.go`, `project.go` (`projectDeclarations`), `adapter.go` and `adapter_codex.go` (`note`)
- Test: `commands_test.go`, `project_test.go`, `integration_test.go`

**Interfaces:**
- Consumes: `toolNames`, `tokensOf`, `linkEntries`, `onPath`, `resolveArg`, `toolForCommand`, `launchArgv`, `adapterFor`.
- Produces:
  ```go
  type toolDecl struct {
  	Models, Profiles map[string]bool
  	Efforts          bool // [tools.<name>.efforts] is non-empty
  }
  type projectDecl struct {
  	Efforts bool                // the top-level [efforts] is non-empty
  	Tools   map[string]toolDecl // "claude" also gets the top-level [models] and [profiles]
  }
  func projectDeclarations(path string) (projectDecl, error)

  type viewContext struct {
  	cfg           Config
  	st            ProjectStatus
  	globalPath    string
  	dir, clauPath string
  	goos          string
  	proj          projectDecl
  	projTools     map[string]bool // tools that only the project file defines
  	globalCmds    map[string]bool // prefix+token for every token of the global config's enabled, installed tools (no bare prefixes)
  	toolInstalled map[string]bool // tool name → its command is on PATH
  	pal           palette
  }
  func (vc viewContext) linked(command string) bool
  func (vc viewContext) tokenSource(tool, token string) string
  func familyStates(tool, letter string, vc viewContext) (linkable, linked bool) // letter "" = the digit-only family
  // added to the adapter interface; "" except codexAdapter when res.Effort != "":
  note(res TokenResolution) string // "effort goes through -c model_reasoning_effort, which Codex marks deprecated"
  ```
- **`tokenSource(tool, token)`**, extending today's rules. A token is project-sourced when:
  - its tool is in projTools;
  - it's a profile the project declares for that tool;
  - its letters are a model the project declares for that tool;
  - it ends in a digit and the tool's ladder comes from the project, through `proj.Tools[tool].Efforts`, or `proj.Efforts` while the tool has no ladder of its own in `vc.cfg`.

  Any other profile is global, and so is everything else.

**List layout** (plain palette shown; the heading is bold and the parts after it dim):
```
claude · prefix c
MODELS    letter alone = model, +digit 1-5 = effort low..max
  1-5  (claude's default)
  f    fable
  …
PROFILES
  rev  opus (high)

agy · prefix a · not installed (agy not on PATH)

codex · prefix x
MODELS    letter alone = model, +digit 1-5 = effort low..max
  1-5  gpt-6.2-sol (default_model)
  s    gpt-6.2-sol

pi · prefix p · disabled

all 41 commands linked in ~/.local/bin · details: clau show <token>
```
- **Tool groups.**
  - Tools appear in `toolNames` order, with a blank line between groups.
  - An enabled, installed tool gets its heading and today's sections: MODELS, one section per base, and PROFILES.
  - An uninstalled or disabled tool gets just the single dim line.
  - A tool only the project defines gets ` · project` on its heading. Its rows' hint badge is `clau <command>`, because it's never linked.
  - A project-only token of a linked tool keeps today's hint, `<prefix> <token>` (`c gma`, `x gma`).
- **MODELS.**
  - The digit row's token cell is `digitSpan` of the tool's ladder. Its cell is `<default_model> (default_model)`, or a dim `(<tool>'s default)`. Its badges come from `familyStates(tool, "", vc)`. A tool without effort has no digit row.
  - The legend uses the tool's ladder. A tool without effort shows `letter alone = model`.
- **Footer.** It counts `globalCmds` across every tool. The project-only count is the effective commands of enabled, installed tools that aren't in `globalCmds`.
- **Flags.**
  - `clau list --tokens` is unchanged: Claude's tokens.
  - `--tokens --tool NAME` prints that tool's tokens, enabled or not.
  - An unknown tool is fatal: `unknown tool %q`. `--tool` without `--tokens` is a usage error.

**Show:**
- It reads its argument with `resolveArg`. The header is `<token> → <command>`.
- A new row, `tool      <name> (prefix <p>)`, follows `kind`.
- `launches` is the target and `launchArgv`'s args. A `note` row carries the adapter note.
- When the Claude reading wins and `toolForCommand` also resolves the argument for another tool, a `note` row contains `also names a <tool> command`. A disabled tool gets the note `<name> is disabled`.
- The `linked` row says `no — <command> not on PATH` when the link is missing and the tool isn't installed.
- `uniquePrefixMatch` suggests from Claude's tokens and every tool's command names.

**Expected-value changes:**
- Tests that build a `viewContext` move from `globalTokens`, `projModels`, `projProfiles` and `projEfforts` to `globalCmds` and `proj`.
- `familyStates` and `tokenSource` calls gain `"claude"`.
- `plainListVC` sets `toolInstalled: {"claude": true}` and builds `globalCmds` from Claude's tokens, so footer counts stay 29.
- `TestProjectDeclarations*` read the new struct.

- [ ] **Step 1: Write the failing tests:**
  - `TestListViewGroupsByTool`. The config has codex letter `s` and `default_model = "gpt-6.2-sol"`. Claude and codex are installed; agy isn't; pi is disabled.
    - `claude · prefix c` comes first, then `agy · prefix a · not installed (agy not on PATH)`, then `codex · prefix x`, then `pi · prefix p · disabled`.
    - The codex group contains `  1-5  gpt-6.2-sol (default_model)` and an `s` row.
  - `TestListViewUninstalledTool`: with Claude not installed, the output has `claude · prefix c · not installed (claude not on PATH)` and no `opus` row.
  - `TestListViewProjectOnlyTool`: with `projTools{"kiro"}`, the heading contains `· project` and the `o` row's badge contains `clau ko`.
  - `TestTokenSourceAcrossTools`:
    - codex declared in the project has `s` project-sourced and claude's `s` global;
    - top-level project `[efforts]` makes `x4` project-sourced, unless codex has its own global ladder.
  - `TestShowViewOtherTools`:
    - `xs4` shows `s4 → xs4`, `tool      codex (prefix x)`, `launches  codex -m gpt-6.2-sol -c model_reasoning_effort=xhigh`, and a note containing `-c model_reasoning_effort`.
    - With a claude letter `x`, `x4` shows Claude's resolution plus a note containing `also names a codex command`.
    - With codex not installed, it shows `linked    no — codex not on PATH`.
  - `TestIntegrationListTokensForTool`, with `toolsConfig`:
    - `clau list --tokens --tool codex` prints `1 2 3 4 5 s s1 s2 s3 s4 s5`, one per line;
    - `clau list --tokens` prints Claude's set;
    - `--tool nope` fails with `unknown tool`.

- [ ] **Step 2: Run** `go test ./...`. Expect FAIL.
- [ ] **Step 3: Implement.** `renderSection`, `rowBadges`, `profileCell` and `footerLine`'s wording stay.
- [ ] **Step 4: Apply the expected-value changes, then run `go test ./...`.** Expect PASS, including `TestIntegrationListShowsProvenance` unchanged.
- [ ] **Step 5: Commit.** `git commit -m "Group clau list by tool and let clau show take any command name"`

---

### Task 8: doctor for every tool

**Files:**
- Create: `probe.go`, `probe_test.go`
- Modify: `commands.go`
- Test: `commands_test.go`

**Interfaces:**
- Consumes: `toolNames`, `toolForCommand`, `linkEntries`, `onPath`, `isOwned`, `projectDeclarations`.
- Produces:
  ```go
  // runner runs a probe and returns its stdout. Only doctor and init use one.
  type runner func(name string, args ...string) ([]byte, error)
  func probe(name string, args ...string) ([]byte, error) // exec.CommandContext with a 10 s timeout; empty stdin; stderr discarded
  type codexModel struct {
  	Slug       string `json:"slug"`
  	Visibility string `json:"visibility"`
  	Priority   int    `json:"priority"`
  	Levels     []struct {
  		Effort string `json:"effort"`
  	} `json:"supported_reasoning_levels"`
  }
  func parseCodexCatalog(data []byte) ([]codexModel, error) // the {"models": [...]} document
  func modelFindings(cfg Config, run runner, installed func(string) bool) []finding
  ```
- `finding.Level` gains `"note"`, printed as `NOTE`. A note never fails.

**`doctorFindings`** keeps its signature and checks each tool in `toolNames` order:
- Command lines:
  - found: `ok   <tool>: exec target "<cmd>" found`;
  - missing, with no owned link for the tool in dir: `warn <tool>: exec target "<cmd>" not found on PATH; set [tools.<tool>] enabled = false if you don't use it`;
  - missing, with owned links: `fail <tool>: exec target "<cmd>" not found on PATH, and 1 linked command launches it`, or `and N linked commands launch it`;
  - disabled: `ok   <tool>: disabled`.
- Shadow warnings run per tool. Claude keeps `profile %q shadows grammar token %q`; other tools prefix it with `<tool> `.
- Collision warnings cover only the link entries whose Command is installed.
- `projectFindings`' `project layer defines …` line adds per-tool parts (`codex models: s`, `codex profiles: rev`) and project-only tools (`tools: kiro`).

**`modelFindings`:**
- **codex** runs when it's enabled and installed and has letters or a `default_model`:
  - Run `<cmd> debug models`. On error, run `<cmd> debug models --bundled`. If both fail: `warn codex: couldn't read its model list: <err>`.
  - Each letter and the `default_model` must be a catalog slug, in any visibility:
    - `warn codex: letter s (gpt-9) isn't in codex's model list`;
    - `warn codex: default_model gpt-9 isn't in codex's model list`.
  - Each ladder level of each letter that takes efforts must be in its model's levels: `warn codex: xo5 asks gpt-5.5 for effort "max", which it doesn't list (low, medium, high, xhigh)`. Adjust the clause after the comma to match live check C3.
  - If everything matches: `ok   codex: model letters match codex's model list`.
- **agy** runs when it's enabled and installed and has letters:
  - Run `<cmd> models`. On error: `note agy: model check skipped; ` + "`agy models`" + ` failed (it needs sign-in)`.
  - Each letter's slug must appear in the output as a whole word, meaning no `[A-Za-z0-9._-]` touches it on either side. Otherwise: `warn agy: letter n (gemini-9) isn't in agy's model list`.
  - If everything matches: `ok   agy: model letters match agy's model list`.
- A tool with no letters isn't probed and gets no line.
- `cmdDoctor` appends `modelFindings(cfg, probe, onPath)` when the config loaded.

**Expected-value changes:** `TestDoctorFindings` first creates an owned link `co5 → /nonexistent/clau` in dir, so the missing claude stays a FAIL.

- [ ] **Step 1: Write the failing tests.**

  `probe_test.go` defines the shared fixture, a trimmed copy of `codex debug models --bundled` from codex 0.179.0:
  ```go
  const codexCatalogFixture = `{"models":[
  {"slug":"gpt-6.3-astra","visibility":"list","priority":1,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"},{"effort":"ultra"},{"effort":"persistent"}]},
  {"slug":"gpt-6.2-sol","visibility":"list","priority":2,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"},{"effort":"ultra"}]},
  {"slug":"gpt-6.1-terra","visibility":"list","priority":4,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"},{"effort":"ultra"}]},
  {"slug":"gpt-6-luna","visibility":"list","priority":8,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"}]},
  {"slug":"gpt-5.6-sol","visibility":"list","priority":9,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"},{"effort":"ultra"}]},
  {"slug":"gpt-daybreak-blue-latest","visibility":"hide","priority":12,"supported_reasoning_levels":[{"effort":"low"}]},
  {"slug":"gpt-5.5","visibility":"list","priority":14,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"}]},
  {"slug":"codex-auto-review","visibility":"hide","priority":43,"supported_reasoning_levels":[{"effort":"low"}]}
  ]}`
  ```
  Tests:
  - `TestParseCodexCatalog`: 8 models, and gpt-6-luna's levels are `low medium high xhigh max`.
  - `TestModelFindingsCodex` uses codex letters `s=gpt-6.2-sol`, `o=gpt-5.5` and `z=gpt-9`, the shared ladder, and a fake runner returning the fixture:
    - it warns `letter z (gpt-9) isn't in codex's model list` and `xo5 asks gpt-5.5 for effort "max"`, and nothing about `s`;
    - a runner that fails `debug models` but succeeds on `--bundled` gives the same findings;
    - a runner that fails both gives `couldn't read`;
    - with no codex letters, the runner is never called.
  - `TestModelFindingsAgy`:
    - a runner error gives a `note` containing `needs sign-in`;
    - with output `gemini-4-neon\ngemini-4-neon-xhigh\n`, letter `n=gemini-4-neon` is ok, and `c=gemini-4` warns.

  `commands_test.go`:
  - `TestDoctorMissingToolWithoutLinksWarns`: with `PATH=dir` and no links, there are no `fail` findings, and claude, codex and agy each get a warn containing `enabled = false`.
  - `TestDoctorMissingToolWithLinksFails`: an owned `xs4` link and codex letter `s` give a fail containing `codex: exec target "codex" not found on PATH, and 1 linked command launches it`.
  - `TestDoctorDisabledTool`: codex disabled gives `ok codex: disabled`.

- [ ] **Step 2: Run** `go test ./...`. Expect FAIL.
- [ ] **Step 3: Implement** the checks above.
- [ ] **Step 4: Apply the expected-value change, then run `go test ./...`.** Expect PASS. Also run `go run . doctor` on this machine, where codex is installed and agy isn't signed in. Expect OK lines for codex and a NOTE line for agy if any agy letters are set.
- [ ] **Step 5: Commit.** `git commit -m "Check every tool in clau doctor, including the Codex and agy model lists"`

---

### Task 9: init seeds Codex letters and gains --print

**Files:**
- Modify: `commands.go` (`starterConfig` becomes `starterText`; `cmdInit`), `probe.go`
- Test: `commands_test.go`, `integration_test.go`

**Interfaces:**
- Consumes: `parseCodexCatalog`, `probe`, `onPath`.
- Produces:
  ```go
  // codexStarterLetters turns Codex's catalog into commented letter lines:
  // the newest listed model of each family, by priority.
  func codexStarterLetters(catalog []byte) []string
  func starterText(codexLetters []string) string
  ```
- **Family rule.**
  - Only models with visibility `"list"` count.
  - A slug's family is its last `-` segment, when that segment is `[a-z]+` and the one before it starts with a digit (`gpt-6.2-sol` → `sol`).
  - Each family takes its lowest-priority model. Its letter is the family's first letter; a family whose letter an earlier family took is skipped.
  - Lines are in priority order, formatted `#s = "gpt-6.2-sol"`.
  - Unparseable JSON gives nil.
- **`starterText`.**
  - With nil, the Codex section carries static example lines. With letters, it carries `# From codex debug models --bundled:` followed by them.
  - The starter's header line reads `launch your coding agent pre-configured in one word`.
- **New sections** after the Claude ones:
  - Codex: what `x4` does with no setup; `#[tools.codex]` with `#default_model`; `#[tools.codex.models]` and its letter lines; and a commented `#[tools.codex.profiles.local]` with `flags = ["--oss", "--local-provider", "ollama"]` and `model = "gemma4:12b"`.
  - agy: `#[tools.agy.models]` with `#n = "gemini-4-neon"`, and a note that slugs come from `agy models`.
  - A user tool: `#[tools.pi]` with `#prefix = "p"`, `#model_flag = "--model"` and `#effort_flag = "--thinking"`, then `#[tools.pi.models]` with `#o = "anthropic/claude-opus-5-5"`.
  - Every new line is commented, so the starter loads to exactly `defaultConfig()`.
- **`cmdInit`.**
  - It takes `--force` and `--print`; usage `clau init [--force] [--print]`.
  - It seeds only when `onPath("codex")`, using `probe("codex", "debug", "models", "--bundled")`. Any error falls back to the static lines.
  - `--print` writes to stdout and touches no file.

**Expected-value changes:** `TestStarterConfigIsValidAndInert` runs over both `starterText(nil)` and `starterText(<seeded>)`. It also checks that every tool's Models and Profiles equal `defaultConfig()`'s and that there are no extra tools.

- [ ] **Step 1: Write the failing tests:**

  ```go
  func TestCodexStarterLetters(t *testing.T) {
  	got := codexStarterLetters([]byte(codexCatalogFixture))
  	want := []string{`#a = "gpt-6.3-astra"`, `#s = "gpt-6.2-sol"`, `#t = "gpt-6.1-terra"`, `#l = "gpt-6-luna"`}
  	if !reflect.DeepEqual(got, want) {
  		t.Errorf("letters = %q, want %q", got, want)
  	}
  	if got := codexStarterLetters([]byte("not json")); got != nil {
  		t.Errorf("bad JSON = %q, want nil", got)
  	}
  }
  ```
  Also add:
  - `TestCodexStarterLettersSkipsTakenLetter`: the fixture plus `gpt-6-sky` (list, priority 20) gives exactly one line starting `#s `.
  - `TestStarterTextSeeds`:
    - `starterText([]string{`#s = "gpt-6.2-sol"`})` has `#[tools.codex.models]` followed by that line;
    - `starterText(nil)` contains `#[tools.codex.models]`, `#[tools.agy.models]` and `#[tools.pi]`.
  - `TestIntegrationInitPrint`: `CLAU_CONFIG` points at an existing file holding `X`, and `PATH` is an empty temp dir. `clau init --print` exits 0, stdout contains `[tools.codex.models]` and `clau configuration`, and the file still holds `X`.

- [ ] **Step 2: Run** `go test ./...`. Expect FAIL.
- [ ] **Step 3: Implement** the rules above.
- [ ] **Step 4: Apply the expected-value change, then run `go test ./...`.** Expect PASS. Also run `go run . init --print | head -80` here and read the Codex section, which should be seeded from the real catalog.
- [ ] **Step 5: Commit.** `git commit -m "Seed Codex letters in clau init and add init --print"`

---

### Task 10: completions for every tool

**Files:**
- Modify: `completions.go`, `main.go` (`cmdCompletions`)
- Test: `completions_test.go`, `integration_test.go`

**Interfaces:**
- Consumes: `toolNames`, `onPath`, and `clau list --tokens --tool` from Task 7.
- Produces:
  ```go
  type completionTool struct{ Name, Prefix string }
  func completionScript(shell string, tools []completionTool) (string, error)
  ```
- **Script shape.**
  - The `clau` part of each script stays as today.
  - Each tool adds a registration for its prefix that completes the first argument from `clau list --tokens --tool <name> 2>/dev/null`:
    - fish: `complete -c <p> -f -n 'test (count (commandline -opc)) -eq 1' -a '(clau list --tokens --tool <name> 2>/dev/null)'`
    - bash: a function `_clau_tool_<p>`, plus `complete -o default -F _clau_tool_<p> <p>`
    - zsh: a function `_clau_tool_<p>`, plus `compdef _clau_tool_<p> <p>`
  - Each script's header comment adds "Regenerate after adding a tool or changing a prefix."
- **`cmdCompletions`** calls `loadConfig(configPath())`. On error it prints `clau: <err>; completions use the built-in tools` to stderr and uses `defaultConfig()`. The tools are the enabled ones whose command is on PATH, in `toolNames` order.

**Expected-value changes:** `TestCompletionScript` and its siblings call `completionScript(shell, []completionTool{{"claude", "c"}})`, and their assertions still hold.

- [ ] **Step 1: Write the failing tests:**
  - `TestCompletionsRegisterEveryTool`, with tools `{claude c}`, `{codex x}` and `{kiro-cli k}`:
    - every shell's script contains `clau list --tokens --tool codex` and `--tool kiro-cli`;
    - fish contains the exact `x` line above, bash contains `complete -o default -F _clau_tool_x x`, and zsh contains `compdef _clau_tool_x x`.
  - `TestCompletionsOnlyGivenTools`: with only `{codex x}`, no script contains `complete -c c `, `_clau_tool_c` or `compdef _clau_tool_c`, and the clau verb list is still there.
  - `TestCompletionScriptsParse`: for bash, and zsh when it's on PATH, run `<shell> -n` over a script with three tools. Skip on Windows or when the shell is missing.
  - `TestIntegrationCompletionsReadConfig`:
    - with `toolsConfig` and `PATH=fakeClaudeDir`, `clau completions fish` contains `complete -c p ` and `--tool pi`;
    - with a broken config, it exits 0 and stderr contains `completions use the built-in tools`.

- [ ] **Step 2: Run** `go test ./...`. Expect FAIL.
- [ ] **Step 3: Implement** the script shape above.
- [ ] **Step 4: Apply the expected-value change, then run `go test ./...`.** Expect PASS.
- [ ] **Step 5: Commit.** `git commit -m "Generate completions for every installed tool's prefix"`

---

### Task 11: Docs and pitch

**Files:**
- Modify: `README.md`, `main.go` (`helpText`), `.goreleaser.yaml:33`, `commands.go` (the starter header, if Task 9 left it)

**Description.** Use "Launch your coding agent pre-configured in one word" in `.goreleaser.yaml:33`, `helpText`'s first line (`clau — launch your coding agent pre-configured in one word`), the README's opening paragraph, and the starter header. The logo and tagline stay.

**`helpText` usage block (exact copy):**
```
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

Config: $CLAU_CONFIG or ~/.config/clau/config.toml ([models], [profiles], [tools.*])
```
The `Per-project:` and `Project:` lines stay as they are.

**README:**
- **Opening.** Lead with your coding agent, then a mixed example: `co5` (claude --model opus --effort max), `xs4` (codex on your `s` model at xhigh), `an2` (agy on your `n` model at medium), `crev`, and `c "fix this bug"`.
- **Quick start.** `clau link` links every installed tool, and `x4` works with zero config.
- **The grammar.** A tool letter goes in front. Explain digit-only tokens (`c4`, `x4`), and that `clau init` seeds Codex letters.
- **A new `## Tools` section** after The grammar:
  - the built-ins (claude `c`, codex `x`, agy `a`);
  - how Codex receives effort (`-c model_reasoning_effort`, which Codex marks deprecated), plus the C2 startup note if `-c` measured over 1 s;
  - the user-defined tool example (`[tools.pi]`), and `enabled = false`;
  - one line saying a shell alias or function named `x` or `a` shadows clau's command;
  - "OpenCode is waiting on upstream: its full-screen mode can't take a model at launch yet."
- **Profiles.** A `[tools.codex.profiles.rev]` → `xrev` example.
- **Other backends.**
  - Codex: a profile with `flags = ["--oss", "--local-provider", "ollama"]`.
  - agy: if A5 confirmed it, `env = { GEMINI_API_KEY = "…" }` plus `flags = ["--settings", "{\"modelProvider\":\"gemini\"}"]`. Otherwise, the key in a profile's env and `modelProvider` set in agy's own settings.
- **Commands, completions and Config.** Cover `list --tool`, `init --print` and `show <command>`; regenerating completions after adding a tool; and the `[tools.*]` keys.

**Not in this task.**
- Changing the GitHub repo description is outward-facing; ask the owner.
- Re-recording the demo is optional; skip it.

- [ ] **Step 1: Edit** the files above.
- [ ] **Step 2: Verify.**
  - `grep -rn "launch Claude Code pre-configured\|Launch Claude Code pre-configured" README.md main.go .goreleaser.yaml commands.go` prints nothing.
  - `go test ./...` passes.
  - `go run . help` matches the block above.
- [ ] **Step 3: Commit.** `git commit -m "Pitch clau as a launcher for any coding agent and document tools"`

---

## After the last task

- Run one whole-branch review against the spec's Anti-goals and this plan's Review Focus.
- **Suggested PRs**, each merged before the next branch starts, with no release in between:
  1. Tasks 1–3: no new tools; the override rule, digit-only tokens and installed-only links.
  2. Tasks 4–6: Codex, agy and user tools launch and link.
  3. Tasks 7–10: list, show, doctor, init and completions.
  4. Task 11: docs.
- The owner tags v0.6.0. Tagging and the release note aren't part of this plan.
