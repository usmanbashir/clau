# clau for other coding agents — design

clau today launches Claude Code: `co5` execs `claude --model opus
--effort max`. This design extends the same one-word launches and
profiles to other terminal coding agents ("tools").

- **First release:** OpenAI Codex (`codex`) and Google Antigravity's CLI
  (`agy`), plus any tool a user adds that takes a model flag and an
  effort flag.
- **OpenCode** follows once its interactive screen can take a model at
  launch (see OpenCode, deferred).

Target release: v0.6.0.

Research behind this (the landscape, each tool's flags, live test
results): `docs/superpowers/research/2026-12-22-other-harnesses.md`.
Read it before building; this document doesn't repeat it.

Decided with the user in the 2026-12-22/23 sessions; my own calls are
marked **(call)**.

## Intent

The owner uses Codex, OpenCode and Antigravity daily (Codex and OpenCode
most), switching both model and effort per task. clau should cover them
the way it covers Claude Code.

It should also stand as a product for people who never use Claude Code.
Claude Code holds about 65% of agent usage. Codex is next at about 30%
and OpenCode about 14% (Stack Overflow 2026). No existing tool offers
short model×effort commands across agents; cc-switch and its kin
switch providers, not launch shapes.

## Goals

- One-word launches for Codex and Antigravity with the same grammar: a
  tool letter, a model letter, an effort digit. Later OpenCode too.
- Profiles (flags, env, a different binary) for every tool.
- A Codex-only user gets a working setup without Claude Code installed
  and without seeing Claude-specific commands.
- Users can add a tool clau doesn't ship (Pi, Copilot CLI, Grok Build,
  Kiro, …) in a few config lines when it takes a model flag and an
  effort flag.

## Non-goals

- Provider, account, or credential switching. Backends stay what they
  are today: env and flags inside profiles.
- Tools whose interactive mode can't take a model and effort through
  flags at launch. That's OpenCode v2 today, plus Crush and Gemini
  CLI. Gemini CLI is enterprise-only now anyway.
- Built-in model letters for the new tools (see Decisions).
- Built-in Copilot, Grok Build or Pi. They are left to user-defined
  tools for now and become presets later.

## Anti-goals

These would make it a failure even if it technically works.

- **Any existing config, command or link behaving differently.**
  - `co5`, `crev`, `c "prompt"`, `clau o5`, `clau run`, `clau show`,
    completions scripts users already persisted (fish `conf.d`), and
    every key in today's config schema keep working as they do now.
  - The one permitted argv difference is the duplicate-flag rule below.
    It only drops a clau-emitted flag the user also passed, so the
    result is the same.
- **Launch-time probes.** clau never runs another program before it
  execs the tool. No model lookups, no version checks. `clau doctor`
  and `clau init` may probe; launch never does.
- **Reading or writing other tools' config or state files,** or writing
  temp files. clau passes flags and env only. Exec can't clean up after
  itself.
- **Becoming a template language.** Approach B was rejected for this
  reason; keep user-defined tools to plain fields.

## Constraints

- Go, one static binary, the BurntSushi/toml dependency only.
  Exec-and-disappear on Unix; spawn-and-wait on Windows (`.cmd` shims).
- Strict config: unknown keys are an error. New keys keep that.
- The per-project trust model is unchanged. A `.clau.toml` may set
  what the global config can (with the one prefix exception below),
  including new `[tools.*]` tables, and nothing applies until
  `clau trust`.
- The tools move fast. Codex shipped six stable releases in two weeks,
  and `agy` auto-updates. Adapters must be small and isolated, so a
  vendor's flag change is a one-file fix.

## Approaches considered

- **A. Tools in Go only.** Each tool is code. Config only names letters
  and the command. Quirks are handled properly, but every new tool or
  vendor flag change waits for a clau release, and the long tail never
  gets covered.
- **B. Every tool described in config** with `{model}`/`{effort}`
  templates; built-ins are presets. Anyone can add or fix a tool
  without a release. But it adds a template language that must stay
  stable forever, and it widens what an untrusted project file can
  express.
- **C. Mixed (picked).** Tools that need real logic (Claude Code, Codex,
  later OpenCode) are Go adapters. Tools that take a plain model flag
  and effort flag use a small flag-style definition. Antigravity ships
  as a flag-style preset, and users write their own the same way.

  The user picked C. It keeps hard cases tested in code, lets the long
  tail grow without the owner's time (a few hours a week), and keeps
  config free of templates.

## Decisions made with the user

1. **Grammar: a tool letter in front of today's grammar.** `c` Claude
   Code (unchanged), `x` Codex, `a` Antigravity, and later `o` for
   OpenCode. `xs4` = Codex on the user's `s` model at xhigh. The tool
   letters are defaults the user can change.
2. **The name stays clau.** The description, README opening, help text
   and Homebrew blurb are reworded to lead with "your coding agent"
   instead of Claude Code. The logo and tagline ("Claw back your time")
   stay.
3. **No built-in model letters for the new tools.** Codex model IDs
   change every few weeks and Antigravity's depend on the user's Google
   plan. A stale built-in letter would silently give an older model.
   - Digit-only commands give zero-setup use: `x4` runs the tool's own
     default model at xhigh. `c4` works for Claude Code too.
   - `clau init` seeds Codex letters from Codex's own model list.
   - `clau doctor` flags letters whose model the tool no longer lists.
4. **Approach C**, above.
5. **OpenCode is deferred, keeping its full screen.**
   - The user works in OpenCode's full interactive screen. `opencode
     mini` (which does take `-m`) isn't an acceptable substitute.
   - The full screen can't currently be launched on a chosen model; see
     OpenCode, deferred.
   - OpenCode ships once the upstream project brings back a model flag
     for that screen. The owner will ask upstream or send a small fix.
6. **First release:** Codex and Antigravity, plus user-defined
   flag-style tools. Copilot CLI, Grok Build and Pi can follow as
   presets.
7. **Out of scope:** provider switching, and anything that breaks
   today's behaviour.

### A call that refines what was said in chat

**Profiles live under their tool's table** (`[tools.codex.profiles.rev]`
→ `xrev`). Chat said "a profile names its tool". With one shared
`[profiles]` table and a `tool =` field, a Claude `rev` and a Codex
`rev` couldn't coexist (`crev` and `xrev`), because profile names are
one TOML namespace. Top-level `[profiles]` stays Claude's. **(call)**

## Design

### Vocabulary

- **Tool:** a coding agent clau launches. It has:
  - a *name*: the `[tools.<name>]` key, e.g. `claude`, `codex`, `agy`;
  - a *prefix*: one lowercase letter that starts its commands;
  - a *command*: the binary to exec;
  - *model letters*, an optional *effort ladder* and *profiles*;
  - a *kind*: a built-in Go adapter, or flag-style.
- **Built-in adapters (Go):** `claude`, `codex`.
- **Flag-style tools:** described by `model_flag`/`effort_flag`.
  Antigravity (`agy`) ships as a built-in flag-style preset. Users add
  their own.

### Commands

| Typed | Means |
|---|---|
| `co5`, `xs4`, `an2` | prefix + model letter + digit, as today |
| `cs`, `xs` | model letter alone (model only) |
| `c4`, `x4`, `a2` | **new:** digit alone, i.e. the tool's default model at that effort |
| `crev`, `xrev` | prefix + profile name; profiles are per tool |
| `c`, `x`, `a` | bare prefix: argument-style launcher (`x s4 "prompt"`); an unknown first argument passes straight through, as `c` does today; `x -- …` forces raw passthrough |
| `clau <token>`, `clau run <token>`, `clau show <token>` | a Claude token (unchanged), **or** a full command name (`xs4`, `co5`). The Claude reading wins when both match, for back-compat; `show` mentions the ambiguity **(call)** |

**Digit-only tokens.**
- They exist for every tool whose ladder applies. A digit-only token
  emits only the effort, so the tool uses its own default model.
- If the tool sets `default_model`, the token emits that model too.
- A tool without effort support (flag-style with no `effort_flag`) has
  no digit-only tokens.

**Prefixes.**
- Exactly one lowercase letter, unique across tools.
- A command named `clau` is never linked or dispatched as a token.
- `clau link`'s existing collision check covers bare prefixes (`x`,
  `a`), including case-insensitive macOS filesystems, where `x` can hit
  `/opt/X11/bin/X`.
- `o` isn't taken by default in v0.6.0. See OpenCode, deferred, for
  what happens when a user tool claims it.

### Config schema

Everything today stays valid and keeps its meaning. New keys:

```toml
# Today's keys, unchanged and still Claude's:
claude = "claude"            # alias of [tools.claude] command
[models]                     # alias of [tools.claude.models]
o = "opus"
[efforts]                    # the shared digit ladder, for every tool
[bases.ollama]               # shared bases; any tool's profile may extend one
[profiles.rev]               # alias of [tools.claude.profiles.rev]

# New:
[tools.codex]                # built-in adapter; every key optional
command = "codex"            # default
prefix = "x"                 # default
enabled = true               # default; false turns the tool off
default_model = "gpt-6.2-sol"  # optional; used by digit-only tokens

[tools.codex.models]         # same forms as [models]
s = "gpt-6.2-sol"
a = "gpt-6.3-astra"
o = { model = "gpt-5.5", efforts = false }

[tools.codex.efforts]        # optional; replaces the shared ladder for this tool
6 = "ultra"                  # (non-empty table replaces wholesale, like [efforts])

[tools.codex.profiles.rev]   # same fields as a profile today, `command` for the binary
model = "gpt-6.2-sol"
effort = "high"
flags = ["-s", "read-only"]

[tools.codex.profiles.local] # local models through Codex's own --oss
extends = "codex-ollama"     # global [bases] still work
model = "gemma4:12b"

[tools.agy.models]           # agy is a built-in flag-style preset
n = "gemini-4-neon"

[tools.pi]                   # a user-defined flag-style tool
command = "pi"               # default: the tool name
prefix = "p"                 # required for user tools
model_flag = "--model"       # required; string or array (see below)
effort_flag = "--thinking"   # optional; omitted = the tool takes no digits
args = []                    # optional leading args, e.g. ["chat"] for hermes/kiro-cli
[tools.pi.models]
o = "anthropic/claude-opus-5-5"
```

**Rules.**
- **Tool names** use the profile name rule (`^[a-z][a-z0-9-]*$`).
  `claude`, `codex` and `agy` are built in. Any other name is a user
  tool and must set `prefix` and `model_flag`.
- **Built-in adapters** (`claude`, `codex`) reject `model_flag`,
  `effort_flag` and `args`: "codex is built in; its flags aren't
  configurable". The `agy` preset accepts them, so a user can follow an
  `agy` flag rename without waiting for a release **(call)**.
- **`model_flag` / `effort_flag`** take a string or an array. clau
  emits the first entry. Every entry counts when it checks whether the
  user passed their own (e.g. `["--model", "-m"]`).
- **Aliases.**
  - Top-level `[models]`, `[profiles]` and `claude` are aliases for
    `[tools.claude.models]`, `[tools.claude.profiles]` and
    `[tools.claude] command`.
  - A profile's `claude` key is an alias for `command`. Only top-level
    `[profiles]` and `[bases]` accept `claude`; `[tools.*.profiles]`
    accept only `command`.
  - Using both spellings for the same thing in one file is an error.
- **Effort ladders.** The top-level `[efforts]` ladder is shared by all
  tools. `[tools.X.efforts]` replaces it for tool X only.
- **Profile fields.** Profiles under any tool have today's fields:
  `model`, `effort`, `flags`, `env`, `command`, `extends`.
  - `model` and `effort` are interpreted by the tool's adapter.
  - Bases stay global and tool-agnostic. Pointing a Codex profile at a
    base full of Claude flags is the user's mistake to make.
- **Project files (`.clau.toml`)** layer with today's rules, applied per
  tool:
  - model letters merge per key;
  - a profile replaces its namesake wholesale;
  - a non-empty efforts table replaces wholesale;
  - `command`, `default_model` and `enabled` override.
  - **`prefix` can't be set in a project file** for a built-in tool or a
    tool the global config defines; that's an error. A project-only
    tool's prefix must not collide with any global prefix **(call)**.
    Reason: dispatch maps a linked command's first letter to a tool,
    and links come from the global config, so a project prefix change
    would silently re-route `xs4`.
  - A project file may define a new user tool. Like project-only
    profiles, a project-only tool is never linked; reach it with
    `clau <command-name>`.

### Resolution and launch

`resolveToken` and `buildLaunch` (`resolve.go`) become per-tool. Today
Claude's `--model`/`--effort` are hard-coded at `resolve.go:26-29,46`.
The resolved launch is: the tool's command; args = adapter-emitted
model and effort args, then profile `flags`, then the user's args; env
= process env overlaid with profile env.

**The user's own flag wins without a duplicate-flag error.**
- clau scans the user's args (everything after the token) for the
  tool's model flag in any spelling (`--model X`, `--model=X`, and for
  short flags `-m X` and `-mX`).
- If it finds one, clau omits its own model arg. The same applies to
  effort.
- This replaces today's reliance on Claude Code's last-wins parsing:
  Codex errors on a repeated `-m` (verified locally).
- It applies to every tool, Claude included; for Claude the effective
  behaviour is unchanged **(call)**.
- Profile `flags` are not scanned.

**`claude` adapter.** Today's behaviour exactly: `--model <id>`,
`--effort <level>`.
- Override spellings: `--model`, `--model=`, `--effort`, `--effort=`.

**`codex` adapter.**
- Model: `-m <id>`. Effort: `-c model_reasoning_effort=<level>`.
- Override spellings:
  - model: `-m`, `-m<v>`, `--model`, `--model=`;
  - effort: `-c` or `--config` (in all four attached/detached forms)
    whose value starts with `model_reasoning_effort=`.
- Known risks:
  - `-c` is deprecated. PR openai/codex#65357 froze it to a legacy-key
    list that includes `model_reasoning_effort`, with no removal date.
    When Codex ships a dedicated effort flag, switch to it. Watch Codex
    release notes.
  - Per Codex's source, a non-feature `-c` makes Codex start an embedded
    server instead of attaching to its shared daemon. Measure the cost
    before release (see Verify).
- Codex's own `-p <profile>` stays available through profile `flags`.
- **Per-model effort sets.** Codex's model list
  (`supported_reasoning_levels`) says which levels each model takes.
  `gpt-5.5` stops at xhigh; most GPT-6.x models add `ultra`. clau
  doesn't check at launch; `clau doctor` does.

**Flag-style tools (`agy` preset and user tools).**
- Launch: `<command> <args…> <model_flag[0]> <model> <effort_flag[0]> <level> <profile flags> <user args>`.
- Override detection uses all spellings in `model_flag`/`effort_flag`,
  in both `--flag v` and `--flag=v` forms.
- The `agy` preset: `command = "agy"`, `prefix = "a"`,
  `model_flag = "--model"`, `effort_flag = "--effort"`.
- Per-model effort gaps are left to each tool. `agy` appears to error
  on an unsupported level; Pi clamps.

### OpenCode, deferred

**Why it can't ship now** (live tests on OpenCode 2.5.1, 2026-12-23;
details in the research doc):
- The v2 full screen has no model flag.
- **Injected config is ignored.** Passing the model through
  `OPENCODE_CONFIG_CONTENT` (with `--standalone`, which only a private
  server reads) loads fine in `opencode debug config`. But the full
  screen still opened on the most recently used model, both for a root
  `model` and for an `agents.build.model` override.
- **Saved efforts win.** A variant the user once picked inside OpenCode
  beats a configured one.
- **`opencode mini -m provider/model#variant` works,** but the owner
  wants the full screen.

**What unblocks it.** Upstream (anomalyco/opencode) passes a model, and
ideally an agent, from the default command to the full screen.
- v1 had `-m/--model` on its TUI.
- In v2 the screen code still reads `args.model` (`app.tsx`, and
  `fallbackModel` in `packages/tui/src/context/local.tsx`). Only the
  launcher (`packages/cli/src/commands/handlers/default.ts`) stopped
  passing it. So the fix is small.
- The owner asks upstream or sends that fix. It's outward-facing, so
  it's the owner's to do.
- The issue could also mention that configured and agent models lose to
  recents, contrary to `local.tsx`'s own precedence.

**When unblocked,** OpenCode becomes a small Go adapter:
- `opencode --model <provider/model>#<level>` with prefix `o`.
- Digit-only tokens need `default_model`, because a variant needs a
  model.
- Decide then whether to support v1 (npm `latest` still ships v1, whose
  TUI takes `-m`).
- Add the `opencode models` doctor check and an init pointer (the model
  list is too long to seed: 86 models on the owner's machine).

**Before then, `o` is free.** A user may define a flag-style tool on
`o` (for example `opencode mini`, model-only). When the built-in lands,
a user tool named `opencode` or holding `o` needs a migration note in
that release **(call)**.

### Linking and dispatch

- **argv[0] dispatch** (`main.go:66-72`) maps the first letter of the
  invoked name to a tool prefix.
  - The name `clau` is checked first, as today.
  - A bare prefix means that tool's launcher; prefix + rest means a
    named token.
  - User-defined prefixes require reading config before classifying
    the name. Launch paths load config anyway.
- **`clau link`** creates, for each enabled tool:
  - the bare prefix,
  - every model letter, letter+digit and digit-only token,
  - every global profile.
- **Linking needs the tool installed.** `clau link` only creates a
  tool's commands when its `command` resolves on PATH (`exec.LookPath`).
  - A profile with its own `command` is checked against that.
  - When a tool isn't found, `link` says so (e.g. "skipped codex:
    `codex` not found on PATH").
  - Existing links for an uninstalled tool are kept, not pruned, so a
    transient PATH in a script doesn't wipe them **(call)**.
  - Links for tokens that no longer exist in config are pruned as today.
- **Tools are on by default when installed;** `[tools.X] enabled = false`
  turns one off **(call)**. A disabled tool:
  - gets no links (existing ones are pruned);
  - has no list section, just a dim line;
  - can't be launched: its prefix commands error with a hint.

  So an existing Claude user's next `clau link` adds `x…` and `a…` for
  whatever is installed. The output names each tool it linked. This is
  safe for shell aliases and functions named `x`/`a`: they shadow PATH,
  so at worst clau's command is unreachable, and the README says so.
  PATH binaries are already caught by the collision check.
- **Windows `.cmd` shims** call an internal, unambiguous form:
  `clau __launch <tool> [token]`. Today they call `run <token>`, which
  is Claude-only.

### list, show, doctor, init, completions

- **`clau list`:**
  - One section group per tool (Claude first, then alphabetical),
    headed by the tool name and its prefix. Rows keep the current
    format.
  - An uninstalled or disabled tool shows as a single dim line.
  - Follow the principles in `2026-08-12-clau-list-ux-design.md`; the
    exact layout is the builder's.
- **`clau list --tokens`:**
  - Unchanged: Claude tokens only. Completion scripts users already
    persisted depend on it.
  - New `--tool NAME` prints that tool's tokens.
- **`clau show`** accepts full command names. It shows the tool, the
  exact argv clau would exec, and tool-specific notes (Codex's
  deprecated `-c`).
- **`clau doctor`:**
  - Command on PATH, per enabled tool. Missing is a WARN, or a FAIL when
    that tool has linked commands, which would fail at launch.
  - **Model-list check** (best effort, with a timeout):
    - Codex: `codex debug models` (falling back to `--bundled`, which
      is offline). Warn for letters whose model isn't listed, and for
      ladder levels a letter's model doesn't support.
    - agy: `agy models` needs sign-in, so skip it with a note when it
      fails.
  - Prefix collisions and stale links, as today, across every tool.
- **`clau init`:**
  - The starter config gains commented sections for Codex, agy and a
    user-defined tool.
  - If `codex` is installed, it runs `codex debug models --bundled`.
    It writes the newest visible model of each family as commented
    letter lines, suggesting the family's first letter: astra→`a`,
    sol→`s`, terra→`t`, luna→`l`.
  - New `clau init --print` writes the starter to stdout, so existing
    users can copy the new sections without `--force` overwriting their
    config **(call)**.
- **`clau completions`** generates registrations for every tool's bare
  prefix, calling `clau list --tokens --tool NAME`. Prefixes are read
  from config at generation time; the docs say to regenerate after
  adding a tool.

### Docs and pitch

- **Reworded description:** "Launch your coding agent pre-configured in
  one word". Update it in the README opening, `helpText` (`main.go`),
  the cask description (`.goreleaser.yaml:33`) and `starterConfig`.
- **README:**
  - Lead with a mixed example (`co5`, `xs4`, `an2`).
  - Add a "Tools" section: the built-ins, a user-defined example, and a
    line saying OpenCode is waiting on upstream.
  - Add per-tool backend notes from the research matrix:
    - Codex: `--oss --local-provider ollama`.
    - agy: the Gemini API key route.
- **Changing the GitHub repo description** is an outward-facing action.
  Ask the owner first.
- **Re-recording the demo** follows the harness in the owner's notes;
  it's optional for this release.

## Left to the builder

- Internal types and how adapters are structured. A small interface or
  a switch on kind are both fine.
- The `clau list` layout within the principles above.
- Error message wording.
- How `__launch <tool>` is spelled internally.
- The heuristic edges of `clau init`'s letter suggestions.
- Splitting the work into PRs, and test structure. Existing tests are
  table-driven in `*_test.go` plus `integration_test.go`.

## Verify before building

These need a live session; the research couldn't run them.

1. **Codex:**
   - The startup cost of `-c model_reasoning_effort` forcing an
     embedded server.
   - What happens with an effort the model lacks: `ultra` on `gpt-6-luna`
     (listed with only low–max), or `max` on `gpt-5.5` (only low–xhigh).
   - The `-c`/`--config` and `-m` spellings it accepts (attached `-mX`,
     `--model=X`), so override detection matches the real parser.
2. **agy:** needs a signed-in session.
   - Last-wins for repeated `--model`/`--effort`.
   - Exit behaviour for an unsupported effort.
   - What a bare positional argument does.
   - The exact model slugs, from `agy models`.

## Suggested order

1. Introduce tools internally, with Claude Code as the first adapter and
   no behaviour change. Add the override rule and digit-only tokens.
   The existing tests must pass unchanged, apart from argv-order
   assertions the override rule touches.
2. The `codex` adapter, `[tools.*]` config, linking and dispatch.
3. Flag-style tools and the `agy` preset.
4. list, show, doctor, init, completions.
5. Docs and pitch. Release as v0.6.0.
6. Separately, whenever the owner is ready: the OpenCode upstream
   request. The OpenCode adapter becomes its own later release.
