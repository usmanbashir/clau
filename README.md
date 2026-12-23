<img src="docs/brand/logo.svg" width="80" height="80" alt="">

# clau

**Claw back your time.**

[![CI](https://github.com/usmanbashir/clau/actions/workflows/ci.yml/badge.svg)](https://github.com/usmanbashir/clau/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/usmanbashir/clau)](https://github.com/usmanbashir/clau/releases)

Launch your coding agent pre-configured in one word. Every task wants
it launched differently — the top model at max effort for the hard
bug, a cheap one for a quick question, your code-review setup for PRs.
That's a long flag incantation or another trip through the model
picker, every single time.

clau makes the choice the command name, for
[Claude Code](https://code.claude.com),
[Codex](https://github.com/openai/codex),
[Antigravity](https://antigravity.google)'s `agy`, and any agent CLI
that takes a model flag:

    co5                  # claude --model opus --effort max
    xs4                  # codex on your s model at xhigh effort
    an2                  # agy on your n model at medium effort
    crev                 # your code-review persona: model + effort + flags
    c "fix this bug"     # unknown token? passes straight through

![Demo: co5 launches Opus at max effort; the grouped clau list; clau show details one shortcut](docs/demo.gif)

## Install

    brew install usmanbashir/tap/clau               # macOS and Linux
    go install github.com/usmanbashir/clau@latest   # anywhere with Go

Prebuilt archives for six platforms are on the
[releases page](https://github.com/usmanbashir/clau/releases).

## Quick start

    clau link            # generate commands in ~/.local/bin for every installed agent
    co5                  # you're in Claude Code on Opus at max effort
    x4                   # or in Codex on its default model at xhigh

Zero config needed — Claude Code's built-in letters and every tool's
digit-only commands (`c4`, `x4`, `a2`) work out of the box.
`clau link` skips any tool or profile whose binary isn't on PATH, and
keeps the links it already made, so a Codex-only machine gets just the
`x…` commands and a script run with a short PATH can't wipe your
links. If a shortcut isn't found, run `clau doctor` — it checks your
config, every tool, PATH, collisions, and links, and says what to fix.

## The grammar

`<tool><letter><digit>`. A tool letter goes in front: `c` Claude
Code, `x` Codex, `a` agy. The next letter picks a model from that
tool's letters in your config, and the digit 1–5 picks effort
low/medium/high/xhigh/max. Letter alone = model only. Digit alone =
the tool's own default model at that effort: `c4`, `x4`. Claude Code
has built-in letters: `o` opus, `s` sonnet, `f` fable, `h` haiku. The
digit ladder is itself config: an `[efforts]` table remaps digits
`1`–`9` to effort values, replacing the default five for every tool.

Codex and agy ship no letters. Their model IDs change every few weeks
and depend on your plan, and a stale built-in letter would quietly
launch an older model. `clau init` seeds Codex letters from Codex's
own model list as commented-out lines: uncomment the letters you want,
then re-run `clau link`. For agy, take a slug from `agy models` and drop
the effort it ends in: `gemini-4-neon-high` goes in as `gemini-4-neon`,
and the digit picks the effort.

Add a model in one line — `g = "glm-5.2"` under `[models]` — and `g`,
`g1`…`g5` all resolve (re-run `clau link` and the commands `cg`,
`cg1`…`cg5` exist too). Another tool's letters go under its table:
`s = "gpt-6.2-sol"` in `[tools.codex.models]` gives `xs`, `xs1`…`xs5`.
A model without effort support opts out with the table form —
`k = { model = "kimi", efforts = false }` — and clau rejects its
digits instead of letting the tool drop the effort silently. One line
is enough when your backend serves the model; to aim a shortcut at a
different backend, use a profile — see
[Other backends](#other-backends).

The tool letter alone is a launcher too: `x s4 "explain this"` is
`xs4 "explain this"`, and an unknown first argument passes straight
through, as in `c "fix this bug"`. `clau` itself takes any full
command name, linked or not (`clau xs4`, `clau po3`), and `clau o5`
still means Claude Code's `o5`. A bare prefix like `x` on its own isn't
a command name there: `clau x "fix this"` hands `x` to Claude Code as
text.

## Tools

clau ships three tools, each a `[tools.<name>]` table you can tune:

- **Claude Code** (`claude`, prefix `c`) runs
  `claude --model <id> --effort <level>`.
- **Codex** (`codex`, prefix `x`) runs
  `codex -m <id> -c model_reasoning_effort=<level>`. Codex has no
  effort flag, so clau sets the config key, which Codex marks
  deprecated and warns about on launch. Codex also runs an effort its
  model doesn't support at the model's default, without a word;
  `clau doctor` checks your letters against Codex's model list and
  flags those.
- **Antigravity** (`agy`, prefix `a`) runs
  `agy --model <slug> --effort <level>`. agy takes a prompt only
  through `-i` or `-p` and rejects a bare one, so it's
  `a n2 -i "explain this"`. An effort a model lacks, or one that differs
  from the effort its slug ends in, makes agy fall back to its saved
  default model; `clau doctor` checks your letters and `default_model`
  against `agy models` and flags both (that needs agy signed in).

Every key is optional for the built-ins:

```toml
[tools.codex]
command = "codex"              # the binary to exec
prefix = "x"                   # one lowercase letter, unique across tools
default_model = "gpt-6.2-sol"  # what digit-only commands like x4 launch

[tools.codex.models]           # same forms as [models]
s = "gpt-6.2-sol"
l = "gpt-6-luna"
```

A `[tools.codex.efforts]` table replaces the shared `[efforts]` ladder
for Codex alone.

Any other agent CLI that takes a model flag is a few lines:

```toml
[tools.pi]
prefix = "p"                 # required for your own tools
model_flag = "--model"       # required
effort_flag = "--thinking"   # optional; without it the tool takes no digits
#command = "pi"              # default: the tool's name
#args = ["chat"]             # leading args, for CLIs like hermes or kiro-cli

[tools.pi.models]
o = "anthropic/claude-opus-5-5"
```

`po3` runs `pi --model anthropic/claude-opus-5-5 --thinking high`. A
flag given as an array (`["--model", "-m"]`) lists every spelling:
clau emits the first and recognizes all of them when you pass your
own, as `-m x` or `-m=x` but not joined as `-mx`. agy's flags can be
set the same way, should agy rename one before clau catches up; Claude
Code's and Codex's can't.

`enabled = false` turns any tool off, built-ins included: `clau link`
removes its commands and `clau list` shows it as one dim line.

A shell alias or function named `x` or `a` shadows clau's command of
that name.

OpenCode is waiting on upstream: its full-screen mode can't take a
model at launch yet.

## Profiles

Named shortcuts that carry flags and environment — the two things a
model letter can't hold. The name is the whole token (no effort
digits; pin `effort` here or pass an effort flag at launch), and a
profile can also name the `claude` binary it should exec — a
wrapper, a fork, a pinned version. Top-level `[profiles]` are Claude
Code's. Four directions:

```toml
[profiles.rev]           # persona
model = "opus"
effort = "high"
flags = ["--append-system-prompt", "You are a meticulous code reviewer."]

[profiles.q]             # cheap one-shot pipeline tool: git diff | cq -p ...
model = "haiku"
flags = ["-p", "--max-budget-usd", "0.25"]

[profiles.work]          # LLM gateway / account switch
env = { ANTHROPIC_BASE_URL = "https://gateway.corp.example" }

[profiles.lean]          # context loadout: fast, hookless startup
flags = ["--bare", "--strict-mcp-config"]
```

Other tools keep their profiles under their own table, so a Claude
`rev` and a Codex `rev` live side by side as `crev` and `xrev`. They
name their binary with `command`:

```toml
[tools.codex.profiles.rev]   # xrev
model = "gpt-6.2-sol"
effort = "high"
flags = ["-s", "read-only"]
```

Your own flags always win: `crev --model sonnet` runs the rev profile
on Sonnet. clau leaves out its own model or effort flag when you pass
one, which Codex needs, since it rejects a repeated `-m`:
`xrev -m gpt-6-luna` just works, and so does
`xrev -c model=gpt-6-luna`. `c -- anything` (or `x --`, `a --`)
skips resolution entirely.

When several profiles share flags or environment — five local models
on one backend, say — put the shared parts in a base and point each
profile at it with `extends`. A base is never a command itself, and
any tool's profile can extend one. `env` merges per key, `flags`
concatenate (base's first), and `model`, `effort`, and the binary
fill in only where the profile leaves them unset: change the host
once and every profile built on it follows. The worked example is in
[Other backends](#other-backends), backend sharing being the
motivating case.

## Other backends

Claude Code will talk to any endpoint that speaks the Anthropic
Messages API — Ollama and LM Studio serve it natively, LiteLLM
translates for everything else, and
[LLM gateways](https://code.claude.com/docs/en/llm-gateway) add org
auth and routing on top. Switching backends is environment, and
environment lives in profiles — shared through a base when several
models ride the same backend:

```toml
[bases.ollama]
flags = ["--bare", "--strict-mcp-config"]  # small models drown in big context

[bases.ollama.env]
# no /v1 suffix — Claude Code appends /v1/messages itself
ANTHROPIC_BASE_URL = "http://localhost:11434"
# throwaway: the server ignores it, Claude Code just needs one set
ANTHROPIC_AUTH_TOKEN = "ollama"

[profiles.gem]           # gemma on the local Ollama
extends = "ollama"
model = "gemma4:12b"
# background tasks stay on the local model too
env = { ANTHROPIC_DEFAULT_HAIKU_MODEL = "gemma4:12b" }

[profiles.q27]
extends = "ollama"
model = "qwen3.6:27b"
env = { ANTHROPIC_DEFAULT_HAIKU_MODEL = "qwen3.6:27b" }
```

`cgem` and `cq27` run Claude Code entirely against the local model;
`co5` still talks to Anthropic, and changing the host is one edit. A
single profile can of course carry the env inline without a base. A
`[models]` letter can't switch backends — it only picks a model
name, served by whatever backend your environment already points at.
(Which is why, behind a LiteLLM router fronting many models, one
`[models]` line per model really is the whole job.)

Codex and agy switch backends the same way, with a profile's flags and
env:

```toml
[tools.codex.profiles.local]   # xlocal: Codex on a local Ollama model
model = "gemma4:12b"
flags = ["--oss", "--local-provider", "ollama"]

[tools.agy.profiles.key]       # akey: agy on a Gemini API key, not your sign-in
env = { GEMINI_API_KEY = "…" }
flags = ["--settings", "{\"modelProvider\":\"gemini\"}"]
```

Codex's `--local-provider` also takes `lmstudio`. Any other Codex
backend lives in Codex's own config, which clau never edits; a profile
can still pick one of your Codex config profiles with
`flags = ["-p", "work"]`. agy's `--settings` applies to that session
only and is never saved.

## Per-project config

A repo can carry its own `.clau.toml` — same format — and clau layers
it over your global config when you launch from inside the project:
`[models]` merge per key, a project profile, base, or `[efforts]`
table replaces its global namesake wholesale, and `[tools.*]` tables
follow the same rules per tool. A project file can't change the prefix
of a built-in or global tool, and a tool only the project defines is
never linked: reach it with `clau <command>` and a full command name,
such as `clau ko`. Claude Code's tokens win there (`clau o5` is always
its `o5`), so give the tool a prefix that isn't one of your `[models]`
letters. A project profile may
extend a global base, but inheritance resolves when each file is
read — overriding a base in a project file only affects profiles
that file itself declares. Commit the file and the whole team shares
the project's launch shapes.

Because a repo file can set env and flags, nothing applies until you
allow it once:

    clau trust --show    # read what the project wants
    clau trust           # allow it (re-asks whenever the file changes)

Untrusted or changed files are a hard error at launch — never silently
applied. `clau list`, `clau show`, and `clau doctor` still work
untrusted; `list` and `doctor` show that a project file is present.
Project-only profiles stay argument-style (`c deploy`); `clau link`
links global tokens only, and a linked global command like `crev`
picks up the project's override automatically. `CLAU_NO_PROJECT=1`
skips the layer entirely.

## Why not shell aliases?

clau began as fish functions in my dotfiles, generalized so the same
idea works without fish — or any shell config at all:

- One static binary and one TOML file, identical in fish, zsh, bash,
  and on Windows. No dotfiles to sync.
- Linked shortcuts are real commands, so editors, scripts, and anything
  else that execs can use them — not just your interactive shell.
- Profiles bundle model, effort, flags, *and* env as data, not shell
  syntax.
- Tab completion in fish, zsh, and bash.
- Collision protection: a profile named `at` will not silently shadow
  `cat` — `clau link` warns, skips, and moves on.

## Config

`$CLAU_CONFIG` or `${XDG_CONFIG_HOME:-~/.config}/clau/config.toml`.
Missing file = defaults. A top-level `claude = "..."` names the
binary every Claude Code shortcut execs (default: `claude` on PATH; a
profile or base can override it per shortcut). `[models]` entries
merge over the built-in letters, profiles and bases are all yours
(none are built in), and a non-empty `[efforts]` table replaces the
digit ladder wholesale, for every tool.

Each `[tools.<name>]` table takes `command`, `prefix`, `enabled` and
`default_model`, plus `models`, `efforts` and `profiles` sub-tables.
Your own tools and agy also take `model_flag`, `effort_flag` and `args`.
Top-level `claude`, `[models]` and `[profiles]` are aliases for
`[tools.claude]`'s `command`, `models` and `profiles`; use one
spelling per file. Unknown keys are an error, so a typo never passes
silently.

`clau init` writes a fully commented reference config. When Codex is
installed, the Codex letters in it come from Codex's model list (the
account's live list from `codex debug models`, else the one built into
Codex), written as commented lines like the rest; uncomment the letters
to use them.
`clau init --print` writes it to stdout instead, so you can copy new
sections into a config you already have.

## Commands

    clau <token> [args...]            launch a Claude token (o5) or any command (xs4)
    clau link [--dir DIR] [--force]   sync commands for every installed tool (symlinks; .cmd shims on Windows)
    clau unlink [--dir DIR]           remove everything clau created
    clau list [--tokens [--tool NAME]] [--dir DIR]
                                      every shortcut at a glance, grouped by tool
    clau show <token or command> [--dir DIR]
                                      everything about one shortcut, and the exact command it runs
    clau run <token> [args...]        the same launch, but errors on an unknown token
    clau init [--force] [--print]     write (or print) a starter config
    clau trust [--show]               allow (or print) the project .clau.toml
    clau untrust                      revoke that trust
    clau doctor [--dir DIR]           config, tools, PATH, collisions, stale links
    clau completions fish|zsh|bash    tab completion
    clau version | help               version and license / command help

`clau list --tokens` prints Claude Code's tokens; add `--tool codex`
(or any tool's name) for another tool's.

For fish, persist completions with
`clau completions fish > ~/.config/fish/conf.d/clau.fish` (`conf.d`,
not `completions/` — the file registers `clau`, `c` and every other
installed tool's prefix). The prefixes are read from your config
when the script is generated, so regenerate a saved script after
adding a tool or changing a prefix.

## How it works

clau is strictly a launcher. It reads argv[0] to know which shortcut
you called, resolves it against your config, sets flags and env, and
execs the tool — no wrapper process, no runtime, no telemetry, nothing
between you and your session. (On Windows, where exec doesn't exist,
it spawns and waits instead.) A launch runs nothing before that exec,
and clau never reads or writes a tool's own config. Only `clau doctor`
(Codex and agy) and `clau init` (Codex) run a tool, to read its model
list.

## License

GPL-3.0-or-later. See [COPYING](COPYING).
