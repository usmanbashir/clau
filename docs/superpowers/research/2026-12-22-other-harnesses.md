# Other coding harnesses: landscape and launch interfaces

Research for expanding clau beyond Claude Code. Checked on 2026-12-22.

**Method.** Four research passes read primary sources: official docs,
GitHub repos and changelogs, the GitHub, npm and Homebrew APIs, and the
Stack Overflow 2026 survey. Separately, the installed binaries were read
directly: `codex-cli 0.179.0`, `agy 1.6.2` (it auto-updated from 1.6.1
during the session) and `opencode v2.5.1`. Facts marked **(local)** come
from those binaries' own `--help` output or behaviour. Facts marked
**UNVERIFIED** could not be confirmed; test them before building on
them.

This is a point-in-time record. These CLIs release weekly or faster, so
re-check flags before implementing.

## Summary

- **The effort ladder has become a standard.** Claude Code, Antigravity
  `agy`, Copilot CLI, Grok Build, Kiro, Codex, Pi and Mistral Vibe all
  use `low | medium | high | xhigh | max` or a superset of it. clau's
  digits 1–5 transfer as they are. What differs is how each harness
  *receives* the effort (flag name, config override, env var, or a
  suffix on the model ID). Per-model gaps differ too.
- **No existing tool does clau's short model×effort commands across
  harnesses.** Provider and config switching is crowded: cc-switch has
  163k stars and covers about ten harnesses. clau should stay out of
  that and keep to launch shortcuts.
- **Model letters can't be universal.** Every harness has its own model
  IDs. Codex and agy have no short aliases (unlike Claude Code's
  `opus`/`sonnet`), and their IDs change every few weeks.
- **Recommended order:** Codex, then `agy`, then Copilot CLI and Grok
  Build, then Pi. OpenCode is large, but its v2 TUI has no model flag;
  defer it until a smoke test proves the workaround. Skip Gemini CLI.

## Landscape (ranked by usage signals)

Stars come from the GitHub API, read 2026-12-22. "npm/wk" is downloads
for Dec 15–21. "SO" is the Stack Overflow 2026 share of respondents who
used the agent in the past year
(https://survey.stackoverflow.co/2026/ai/data/ai-code-agent, n=12,255).
npm and brew counts include CI and updates, so treat them as relative
signals only.

| # | Harness | Binary | Maker | Signals | Status |
|---|---|---|---|---|---|
| 1 | Claude Code | `claude` | Anthropic | SO 65.5%; 160k stars; npm 14.9M/wk | Active |
| 2 | Codex CLI | `codex` | OpenAI | SO 29.5%; 140k stars; npm 30.0M/wk; brew cask 478k/30d | Active; ~6 stable releases in two weeks |
| 3 | OpenCode | `opencode` | Anomaly | SO 13.6%; 235k stars; npm 4.0M/wk | Active; v2.6.7. npm `latest` is still v1, so both majors are in use |
| 4 | Copilot CLI | `copilot` | GitHub | npm 2.5M/wk; cask 26.5k; 11.6k stars | Active |
| 5 | Pi | `pi` | Earendil | 128k stars; npm 9.95M/wk; #2 on OpenRouter apps; SO 4.4% | Active; moved from `badlogic/pi-mono` |
| 6 | Antigravity CLI | `agy` | Google | cask 79.8k/30d; 3.9k stars (docs-only repo); SO 16.0% (all Antigravity surfaces) | Active; Google's consumer CLI since 2026-06-18 |
| 7 | DeepSeek Harness | `dsh` | DeepSeek | 299k stars; npm 807k/wk | Developer preview since Aug 2026; terminal share UNVERIFIED |
| 8 | Hermes Agent | `hermes` | Nous Research | 275k stars; #1 on OpenRouter apps | Active; mostly a personal assistant, codes as a side use |
| 9 | Grok Build (was Cursor CLI) | `grok` (legacy `cursor-agent`) | SpaceXAI | SO 25.5% (all Cursor); 28k stars | Cursor was renamed Grok Build on 2026-11-30; `cursor.com/docs` redirects to `docs.grok.com/build` |
| 10 | Gemini CLI | `gemini` | Google | 110k stars; npm 622k/wk | Enterprise and paid keys only since 2026-06-18 |
| 11 | Qwen Code | `qwen` | Alibaba | 31.5k stars; npm 364k/wk | Active |

**Next tier:** oh-my-pi (`omp`, 42k stars), Goose (58k, now
`aaif-goose/goose`), Cline CLI (72k for the repo), Crush (30k), Kilo
(28k, an OpenCode fork), Kimi Code (8.5k; the old kimi-cli is
archived), Amp (spun out of Sourcegraph), Factory Droid, Kiro CLI and
Mistral Vibe.

**Fading:** Aider (last push 2026-05-22) and Roo Code (archived).

Other surveys, all from search excerpts:
- JetBrains, May–Jul 2026
  (https://blog.jetbrains.com/research/2026/08/ai-coding-agent-adoption-2026/):
  Claude Code 39% at work, Copilot 21%, Codex 16%, Cursor 12%, OpenCode
  7%.
- Pragmatic Engineer, early 2026: Claude Code the most loved tool.

### Antigravity and Gemini CLI

- **Antigravity** is Google's agent platform. It has four surfaces:
  desktop (Antigravity 2.0), CLI (`agy`), SDK and IDE.
- **`agy` replaced Gemini CLI for consumers.** This was announced
  2026-05-19
  (https://developers.googleblog.com/an-important-update-transitioning-gemini-cli-to-antigravity-cli/).
  Since 2026-06-18, Gemini CLI no longer serves free, AI Pro or AI Ultra
  users.
- **Gemini CLI is still maintained** (v0.74.1, 2026-12-17), but only for
  Code Assist Standard/Enterprise and paid API or Vertex keys. Its
  README says it is not tuned for Gemini 4 or later.

## Launch-interface matrix

This matrix is what clau needs from each harness: how to pass a model,
how to pass an effort, and how to switch backends without editing the
user's config file.

| Harness | Model at launch | Effort at launch | Effort values | Backend switch at launch | Repeated flag | Fit |
|---|---|---|---|---|---|---|
| Claude Code | `--model` (aliases) | `--effort` | low–max | env (`ANTHROPIC_BASE_URL`…) | last wins | today |
| Codex | `-m` (full IDs) | `-c model_reasoning_effort=X` (deprecated) | none, minimal, low–max, ultra | `--oss --local-provider`; otherwise config or `-p` profile file | **`-m` twice is an error (local)** | partial |
| agy | `--model` (slugs) | `--effort` | low–max (`none` in help); per-model subsets | `GEMINI_API_KEY` + `modelProvider` setting; `AGY_LLM_GATEWAY_*` env | accepted (local); last-wins UNVERIFIED | clean |
| Copilot CLI | `--model` / `COPILOT_MODEL` | `--effort` / `--reasoning-effort` | low–max | `COPILOT_PROVIDER_BASE_URL`, `_TYPE`, `_API_KEY` env | UNVERIFIED | clean |
| Grok Build | `-m` | `--effort` | none, minimal, low–max | `GROK_MODELS_BASE_URL`, `XAI_API_KEY` | effort last-wins; `-m` UNVERIFIED | clean |
| Pi | `--model` (fuzzy, `provider/id[:thinking]`) | `--thinking` | off, minimal, low–max; clamps | provider key env; base URL needs `models.json` | last wins | clean |
| Hermes | `hermes chat -m` | `--reasoning` | none … max, ultra | `--base-url`, `CUSTOM_BASE_URL` | UNVERIFIED | clean, needs `chat` |
| Kiro CLI | `kiro-cli chat --model` | `--effort` | low–max | none (closed backend) | UNVERIFIED | clean, needs `chat` |
| Mistral Vibe | `--model` (alias) | `--thinking` | off, low–max | `VIBE_HOME`, env | last wins | clean |
| Amp | `--model provider/name` | `--effort` | per model | account config only | UNVERIFIED | clean model×effort, no local backends |
| Goose | `GOOSE_MODEL` env (flags only on `session`) | `GOOSE_THINKING_EFFORT` env | off, low, medium, high, max | `GOOSE_PROVIDER__HOST` | n/a (env) | clean via env |
| Cline CLI | `-P provider -m id` | `--thinking` | none … xhigh (no max) | base URL persisted by `cline auth` | UNVERIFIED | clean-ish |
| Factory Droid | `-m` (shown for `exec`) | `--reasoning-effort` (`-r` means resume interactively) | per model | `--settings <file>` | UNVERIFIED | partial |
| OpenCode v2 | **TUI has no model flag (local)**; `run -m provider/model#variant` | `#variant` suffix (names vary per model) | per model | inline JSON in `OPENCODE_CONFIG_CONTENT` | UNVERIFIED | partial |
| Kilo | `-m` | `run --variant` only | per model | `KILO_CONFIG_CONTENT` | UNVERIFIED | partial |
| Qwen Code | `--model` | none at launch (setting only) | low–max in settings | `--openai-base-url`, `OPENAI_BASE_URL`, `ANTHROPIC_BASE_URL` | UNVERIFIED | partial |
| Kimi Code | `-m` (aliases from its config) | `KIMI_MODEL_THINKING_EFFORT` env | — | `KIMI_MODEL_*` env | rejects unknown options | partial |
| Gemini CLI | `-m` (`pro`, `flash`, …) | none (settings file only) | — | `GEMINI_API_KEY`, `GOOGLE_GEMINI_BASE_URL` | last wins | poor, skip |
| Crush | `run -m` only | `run --reasoning-effort` only | — | config only | — | poor |
| Aider | `--model` | `--reasoning-effort`, `--thinking-tokens` | free-form | `--openai-api-base`, `AIDER_*` env | — | partial, stalling |

## Top targets in detail

### Codex CLI (OpenAI) — partial fit, biggest audience

- **Install:** npm `@openai/codex`, Homebrew cask, or the curl or
  PowerShell installers. The README offers native Windows; the install
  doc still says WSL2. Release cadence is several stable releases a
  week.
- **Model:** `-m/--model` takes full IDs only. Current IDs are
  `gpt-6.3-astra`, `gpt-6.2-sol`, `gpt-6.1-terra` and `gpt-6-luna`
  (https://learn.chatgpt.com/docs/models.md). Codex has no short
  aliases. List models with `codex debug models`.
- **Effort:** there is no dedicated flag **(local)**.
  `-c model_reasoning_effort=X` works in 0.179 **(local)**, but `-c` is
  "Deprecated. Override a legacy configuration key" **(local)**.
  - PR openai/codex#65357 (merged 2026-12-02) froze `-c` to a list of
    legacy keys. `model_reasoning_effort` is on that list.
  - PR #65578 adds metrics "as Codex phases out `--config`". No removal
    date has been announced.
  - A `--reasoning-effort` flag existed in 2025 (PR #314) and was
    removed. No PR to restore it was found (brief search).
  - Values: `none, minimal, low, medium, high, xhigh, max, ultra`. The
    GPT-6.x models take low–max, and all but Luna also take `ultra`.
  - An unknown value is accepted at parse time; what the API does with
    it is UNVERIFIED.
- **Profiles:** `-p name` layers `$CODEX_HOME/name.config.toml`
  **(local)**. Codex accepts only one `-p`.
- **Backends:** Codex speaks only the Responses API (`wire_api="chat"`
  was removed).
  - Custom endpoints need `[model_providers.x]` in config, or the legacy
    `-c` overrides. No env-only base URL for the interactive TUI was
    found; `CODEX_API_KEY` applies to `exec` only.
  - Local models: `--oss --local-provider ollama|lmstudio` **(local)**,
    plus `CODEX_OSS_BASE_URL` (experimental). This is flags and env
    only, so it fits clau profiles.
- **Launcher gotchas:**
  - **Repeating `-m` is a hard error (local).** clau can't rely on
    "last one wins" here. It must drop its own `-m` when the user passes
    one.
  - The first positional is the prompt, unless it names a subcommand
    (`exec`, `resume`, `review`, …).
  - `-p`, non-feature `-c` and `--oss` force an embedded server instead
    of the shared daemon. So clau's effort mechanism changes how Codex
    starts.

### Antigravity CLI `agy` (Google) — clean fit

- **Install:** curl or PowerShell installer; native Windows. Auto-update
  is on by default (`AGY_CLI_DISABLE_AUTO_UPDATE` turns it off).
- **Model:** `--model` **(local)** takes slugs such as `gemini-4-neon`.
  Slugs with a built-in effort, like `gemini-4-neon-xhigh`, also exist.
  - Models: Gemini 4 (Neon, Carbon, Helium, Hydrogen, Argon), Gemini 3.x
    Flash and 3.1 Pro, Claude Opus 5.5 and Sonnet 5.5, and
    "Orchestrator". Availability depends on plan
    (https://antigravity.google/docs/models).
  - `agy models` lists them but needs sign-in **(local)**.
  - An unknown model warns and falls back interactively, and is an
    error in `-p` mode.
- **Effort:** `--effort none|low|medium|high|xhigh|max` **(local)**.
  - Levels vary by model: Neon, Helium and Hydrogen reach xhigh; Carbon,
    Argon and Flash have low–high; 3.1 Pro has only low and high.
    Effort doesn't apply to Orchestrator.
  - Unsupported levels appear to error (strings in the binary). Exit
    behaviour is UNVERIFIED.
- **Settings:** `--settings` takes session-only JSON, inline or a file
  path **(local)**. There is no named-profile mechanism.
- **Backends:**
  - Gemini API key: `GEMINI_API_KEY` plus `modelProvider: "gemini"`.
    That setting can probably go through `--settings`, which keeps it
    flags-only (UNVERIFIED).
  - Vertex: `AGY_ADC_AUTH=true`.
  - Enterprise gateway: `AGY_LLM_GATEWAY_URL`, `…_API_KEY` and
    `…_WIRE_PROTOCOL=genai|openai`. It allows plain http for localhost
    only. Whether it works outside an enterprise setup is UNVERIFIED.
- **Gotchas:** `-c` is `--continue` and `-p` is `--print`. A repeated
  `--model` is accepted **(local)**. Behaviour with a bare positional
  prompt is UNVERIFIED; the docs show `-i` and `-p`.

### Copilot CLI (GitHub) — clean fit

- **Flags:** `--model` (full IDs or `auto`), or the `COPILOT_MODEL`
  env var. Effort is `--effort` or `--reasoning-effort`, low–max. An
  unsupported level warns and is not applied.
- **BYOK env:** `COPILOT_PROVIDER_BASE_URL`, `_TYPE`
  (`openai`, `azure` or `anthropic`), `_API_KEY` and `_MODEL_ID`. No
  Copilot subscription is needed for BYOK. Ollama on localhost is
  auto-discovered.
- **Docs conflict on precedence** between env vars and `providers.json`.
  Test this.
- **Prompts:** `-i` gives the initial prompt; `-p` runs headless.
- **Docs:** https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference

### Grok Build (formerly Cursor CLI) — clean fit

- **Binary:** the unified CLI is `grok` (2.0.x). The legacy
  `cursor-agent` is still served; it puts effort inside the model ID as
  bracket overrides.
- **Flags:** `-m/--model`, `--effort` and `grok models`
  (https://docs.grok.com/build/cli/reference, confirmed 2026-12-22).
- **Backends:** `GROK_MODELS_BASE_URL` + `XAI_API_KEY`, or `[model.*]`
  tables in `~/.grok/config.toml`. `GROK_HOME` relocates everything.
- **Note:** the public source mirror (`xai-org/grok-build`, last pushed
  2026-09-29) lags the shipped binary.

### Pi (Earendil) — clean fit

- **Flags:** `--model` takes a pattern, an ID or `provider/id[:thinking]`
  (fuzzy matched). Effort is `--thinking off|minimal|low|medium|high|xhigh|max`,
  and unsupported levels clamp to the nearest supported one. Repeated
  flags are last-wins.
- **Typos pass silently:** unknown `--flags` are accepted as extension
  flags.
- **Backends:** `--api-key` and provider key env vars. A custom base URL
  needs `models.json`; `PI_CODING_AGENT_DIR` swaps the whole config
  directory.
- **oh-my-pi:** `omp` has similar flags, plus `--profile`.

### OpenCode (Anomaly) — partial fit, defer

- **The v2 TUI takes no model or agent flag (local).** Only
  `opencode run -m provider/model#variant` (headless) and
  `opencode mini -m` (minimal UI) accept a model. v1 had a TUI
  `-m/--model`; npm `latest` still ships v1.
- **A "variant" is a named per-model option set,** usually reasoning
  effort. Variant names differ per model.
- **Launching the TUI with a model and effort,** derived from source
  and untested:

  ```
  OPENCODE_CONFIG_CONTENT='{"default_agent":"clau","agents":{"clau":{"mode":"primary","model":"openai/gpt-6.1-sol#high"}}}' opencode --standalone
  ```

  - `--standalone` is required: an already-running background service
    would never see the env var.
  - A variant the user picked in the UI earlier overrides this one.

  **Config injection verified (local, v2.5.1):** with that env var set,
  `opencode debug agents --standalone` lists an agent `clau` with model
  `{id: gpt-6.1-sol, providerID: openai, variant: high}`.
  `opencode debug agents` through the background service does not list
  it. Still UNVERIFIED: whether the full TUI actually opens on that
  agent through `default_agent` (that needs an interactive run), and
  what `--standalone` costs (a private server per launch, startup time,
  whether sessions are shared with the service).
  **But the full TUI ignores the injected model (local, v2.5.1, tested
  2026-12-23).**
  - **Method:** launched in tmux in an empty directory, read the screen,
    exited without sending a prompt.
  - **Root `model` only:** the TUI showed the most recently used model
    from `~/.local/state/opencode/model.json` (`recent[0]`) instead.
  - **`agents.build.model` with a variant:** same result, even though
    `opencode debug config --standalone` lists the injected content as
    a `document` source.
  - **The source disagrees:** reading
    `packages/tui/src/context/local.tsx` (v2.5.1), agent model and
    configured model should beat recents. So this may be a bug, but it
    is the shipped behaviour.
  - **UI-saved variants:** the same file shows a variant saved in the
    UI (`model.json` → `variant[provider/model]`) beats an agent's or
    config's variant.
- **`opencode mini`** is an interactive minimal UI that takes
  `-m provider/model[#variant]` and `--agent` (local help). Its source
  says so explicitly (`packages/cli/src/mini.ts`, `parseModel`:
  "--model must use the format provider/model[#variant]").
  - **Live test (local, 2026-12-23):** `opencode mini -m
    'opencode/deepseek-v4-flash-free#high'` opened on that model, both
    with and without `--standalone`, so it adds no startup cost.
  - **Variant UNVERIFIED:** the screen shows no variant, so whether
    `#high` took couldn't be confirmed.
  - **State:** no state files changed in any of these tests.
- **Positionals:** the positional is a directory, and an unknown word
  is an error.

## Competing tools

| Tool | What it does | Harnesses | Stars | Short model×effort commands? |
|---|---|---|---|---|
| cc-switch | Desktop provider and config switcher | Claude, Codex, Gemini, Grok, OpenCode, Pi, Hermes, dsh, agy, Copilot … | 163k | No |
| claude-code-router | Model gateway plus agent profiles | Claude, Codex, Grok, Kimi, OpenCode, Pi … | 39k | Model only |
| CLIProxyAPI | Exposes subscriptions as APIs (proxy) | Codex, Claude, agy, Grok | 61k | No |
| cc-switch-cli | Terminal provider switcher | Claude, Codex, Gemini, Pi | 5.7k | No |
| ccs | Profile and account manager | Claude, Codex, Droid | 2.9k | Partly: model suffixes like `-high` set Codex effort |
| `ollama launch` | Starts an agent wired to Ollama | Claude, Codex, OpenCode, Pi, Droid, Goose, Copilot, Cline … | — | `--model` only |
| claude-squad | Session manager | Claude, Codex, OpenCode, Amp | 9k | No |

The main substitute for clau is still hand-written shell aliases.

## Implications for clau's design

These are inputs for the design conversation, not decisions.

1. **Per-harness adapter.** Each harness needs:
   - its binary;
   - its command prefix (today `c`);
   - its own letter→model table;
   - how to emit the model and the effort: a flag (`--effort X`,
     `--thinking X`, `--reasoning X`), a config override
     (`-c model_reasoning_effort=X`), an env var
     (`GOOSE_THINKING_EFFORT`), or a suffix on the model ID
     (`#high`, `[effort=high]`);
   - in some cases, a required subcommand (`hermes chat`,
     `kiro-cli chat`).

   Most of this can be data, so built-in harnesses could be presets of
   the same schema users write for their own.
2. **"Your flags win" needs real work.** Today clau relies on Claude
   Code's last-wins parsing. Codex errors on a repeated `-m`, so the
   adapter has to notice the user's own model or effort flag and drop
   clau's. Each harness has its own flag spellings and short forms.
3. **The digit ladder can stay global.** Per-model gaps (agy Carbon
   tops out at high, Cline has no max, Goose has no xhigh) could follow
   clau's current rule: let the harness reject. But Codex appears to
   pass unknown values to the API, and Pi clamps silently.
4. **Built-in model letters go stale fast for non-Claude harnesses.**
   Codex and agy have no aliases, and their IDs change monthly. Built-in
   letters would need a clau release whenever a vendor ships a model.
5. **Backend profiles carry over** through the existing `env` and
   `flags`, but each harness has its own variables (see the matrix).
   The "one env block points it at Ollama" story is strongest for
   Claude Code, Copilot and Grok. Codex gets it through `--oss`.
6. **The config key `claude = "..."`** (the binary to exec) would need
   a harness-neutral name with a back-compat alias.

## Verify before building

These need a signed-in session or a clean install, so they weren't run
in this research pass.

- `agy`:
  - What a bare positional argument does.
  - Last-wins for repeated `--model` and `--effort`.
  - Exit behaviour for an effort the model lacks.
  - Whether `--settings '{"modelProvider":"gemini"}'` is honoured.
- Codex: what the API does with an effort the model doesn't support
  (for example `ultra` on Luna).
- Copilot CLI: repeated flags; precedence between env and
  `providers.json`.
- OpenCode: the full TUI ignores injected config (tested; see the
  OpenCode section). `opencode mini -m` works. Still to check: whether
  mini applies `#variant`.
- Grok Build: whether a repeated `-m` errors.

## Verification results (2026-12-23)

Versions: `codex-cli 0.179.0` (the already-running shared app-server daemon is 0.180.0; an update prompt to 0.180.0 appeared on most launches and was skipped with Esc) and Antigravity CLI `agy` 1.6.3. Each interactive check ran in detached tmux. Codex ran in a fresh `mktemp -d`. agy ran in `~/noop/tmp`, an empty, already-trusted folder, because a fresh directory raises a trust prompt that writes to `settings.json`. Both config files were unchanged afterwards (same checksum).

### C1: Codex spellings

Command: `codex <spelling>`. All were accepted and opened the input screen.

| Spelling | Accepted? | Status line shows the value? |
|---|---|---|
| `-m gpt-6.2-sol` (baseline) | yes | yes: `gpt-6.2-sol default` |
| `-mgpt-6.2-sol` | yes | yes: `gpt-6.2-sol default` |
| `--model=gpt-6.2-sol` | yes | yes: `gpt-6.2-sol default` |
| `-m=gpt-6.2-sol` | yes | yes, with the `=` stripped: `gpt-6.2-sol default` |
| `-c model_reasoning_effort=high` (baseline) | yes | yes: `GPT-6-Luna high` |
| `-cmodel_reasoning_effort=high` | yes | yes: `GPT-6-Luna high` |
| `-c=model_reasoning_effort=high` | yes | yes: `GPT-6-Luna high` |
| `--config=model_reasoning_effort=high` | yes | yes: `GPT-6-Luna high` |
| `-c 'model_reasoning_effort = "high"'` | yes | yes: `GPT-6-Luna high` |

Also seen:
- `gpt-6.2-sol` is not in this account's model list. The screen still opens and warns: ``Your ChatGPT model list doesn't include `gpt-6.2-sol`. Check the spelling or use /model to choose another model.``
- Every `-c` run warns ``-c/--config is deprecated for model_reasoning_effort. Save defaults in config.toml.`` and ``Running without the shared background server: a command-line configuration override (-c, --enable, or --disable) requires embedded mode.``

### C2: Codex startup cost of `-c`

Commands: `codex` and `codex -c model_reasoning_effort=high` (model `gpt-6-luna`, the default), alternated. Seconds from session start until the input box and status line were visible, polled every 0.1 s. Every run showed the update prompt, which was dismissed with Esc.

| Run | No `-c`: total | No `-c`: after Esc | `-c`: total | `-c`: after Esc |
|---|---|---|---|---|
| 1 | 2.73 | 1.95 | 3.04 | 2.59 |
| 2 | 2.83 | 2.05 | 3.68 | 3.23 |
| 3 | 2.84 | 2.06 | 3.04 | 2.59 |
| median | 2.83 | 2.05 | 3.04 | 2.59 |

`-c` adds about 0.2 s in total, or 0.5 s measured from the Esc. Both are under 1 s. In the first `-c` run the status line still read `default` when first seen; the later runs read `high`.

### C3: Codex unsupported effort

Two prompts sent, both "reply with ok".

- `codex -m gpt-6-luna -c model_reasoning_effort=ultra`: **silent downgrade to `medium`**, Luna's default. The status line read `GPT-6-Luna medium` before anything was sent, no warning mentioned effort, and the reply came back `• ok`. The session rollout file records `"effort":"medium"`.
- `codex -m gpt-5.5 -c model_reasoning_effort=max`: **inconclusive for effort**. The status line read `gpt-5.5 max`, and the send failed with `■ The 'gpt-5.5' model is not supported when using Codex with a ChatGPT account.`
- `codex debug models` lists no `gpt-5.5`. It gives `gpt-6-luna` the efforts low, medium, high, xhigh and max.

### A1: repeated `--model` / `--effort`

The last value wins, in both orders. No prompt sent.

| Command | Footer |
|---|---|
| `agy --model gemini-4-hydrogen-low --model gemini-helium-medium` | `Gemini Helium · medium` |
| `agy --model gemini-helium-medium --model gemini-4-hydrogen-low` | `Gemini Hydrogen · low` |
| `agy --model gemini-4-hydrogen --effort low --effort xhigh` | `Gemini Hydrogen · xhigh` |
| `agy --model gemini-4-hydrogen --effort xhigh --effort low` | `Gemini Hydrogen · low` |

### A2: unsupported effort

Interactive: it does not exit. It warns and **replaces the requested model with the saved default** (`Gemini Helium (High)` here), dropping both flags.

- `agy --model gemini-4-carbon --effort xhigh`: `⚠ Warning ⎿ --effort is not supported for model "gemini-4-carbon". Using "Gemini Helium (High)" instead.` (`gemini-4-carbon` is not in this account's list, so this may not be the message for a listed model.)
- `agy --model gemini-4-hydrogen --effort max`: `⚠ Warning ⎿ gemini-4-hydrogen has no "max" effort (available: low, medium, high, xhigh). Using "Gemini Helium (High)" instead.`
- Both sessions exited 0 on Ctrl-C.

Print mode: `agy --model gemini-4-hydrogen --effort max -p 'reply with ok'` exits **1**, with empty stdout and `error: invalid model selection (--model "gemini-4-hydrogen" --effort "max"): gemini-4-hydrogen has no "max" effort (available: low, medium, high, xhigh)`. It failed at validation, so no model reply was produced.

### A3: bare positional

`agy "reply with ok"` exits **2** without opening the UI or sending anything:

```
Error: unexpected argument "reply with ok".
Prompts are read only from -p/--print, -i/--prompt-interactive, or stdin, so this argument would have been ignored.
```

### A4: `agy models`

Run under tmux: exit 0, `Fetching available models...` on stderr, and this on stdout (tab-separated slug and display name):

```
gemini-helium-high	Gemini Helium (High)
gemini-helium-xhigh	Gemini Helium (XHigh)
gemini-helium-medium	Gemini Helium (Medium)
gemini-helium-low	Gemini Helium (Low)
gemini-4-hydrogen-high	Gemini Hydrogen (High)
gemini-4-hydrogen-xhigh	Gemini Hydrogen (XHigh)
gemini-4-hydrogen-medium	Gemini Hydrogen (Medium)
gemini-4-hydrogen-low	Gemini Hydrogen (Low)
```

- Only effort-suffixed slugs are listed. The base slug `gemini-4-hydrogen`, which `--model` accepts (A1), never appears as a whole token. It matches only if `-` counts as a word boundary, and then `gemini-4` would match too.
- **Sign-in depends on the environment.** From a shell without SSH variables, `agy models` failed with `Error: Please sign in to view available models. Launch the CLI without arguments to sign in.` It succeeded with `SSH_TTY` and `SSH_CLIENT` set (tried with `env -i`), and under this machine's tmux server, which has them. Likely cause (not verified): the token was saved to a file during an SSH sign-in, and agy looks elsewhere outside SSH.

### A5: `--settings` with `GEMINI_API_KEY`

**Honoured.** The key was a fake one and no prompt was sent, so API calls with a real key are untested.

- `env GEMINI_API_KEY=<fake> agy --settings '{"modelProvider":"gemini"}'`: the header reads `Gemini API key`, and the log says `ChainedAuth: authenticated via gemini_api_key`. The saved model was replaced: `"Gemini Helium (High)" is no longer available. Using "Gemini 4 Neon (High)".`
- Same key without `--settings`: stays on the signed-in account (`Antigravity Starter Quota`).
- `--settings` without the key: exits 1 with `modelProvider is set to "gemini" in settings.json, but the GEMINI_API_KEY environment variable is not set. ...` (the message blames `settings.json` even though the value came from the flag).

### Implications for clau

- **C1:** Codex accepts every attached, `=` and spaced spelling tested, so clau must detect all of them as a user-supplied model or effort. Any that Task 4's table marks false is a bug.
- **C2:** `-c` costs under 1 s, so Task 11 needs no startup-time note. It does force embedded mode (no shared daemon) and prints a deprecation warning on every launch.
- **C3:** Codex will not report an unsupported effort; it runs at the model's default. Task 8's warning should say the effort is silently replaced, not that Codex errors. Shown only for `ultra` on `gpt-6-luna`.
- **A1:** agy is last-one-wins, so a user's later `--model` or `--effort` overrides clau's.
- **A2:** an unsupported effort in the TUI also discards the chosen model. clau should avoid emitting an effort the model lacks, or warn clearly. With `-p` it is a hard error.
- **A3:** clau must not pass a bare prompt to agy; use `-i` (or `-p`).
- **A4:** whole-word slug matching needs care: list entries carry an effort suffix. `agy models` can also fail while the TUI is signed in, so a failure must not mean "model unknown".
- **A5:** the README can offer `--settings '{"modelProvider":"gemini"}'` plus `GEMINI_API_KEY` as a flags-and-env route.
