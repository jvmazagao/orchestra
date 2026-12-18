# orchestra

A shared agent kit for **OpenCode V2** and **Claude Code**: seven
specialized roles and eighteen reusable skills, composed into either
harness's own configuration by one opt-in command. Install a
published release in the [Quick start](#quick-start) — no toolchain,
no build.

[Install](#quick-start) · [Commands](#commands) ·
[OpenCode](#installing-into-opencode-opt-in) ·
[Claude Code](#installing-into-claude-code-opt-in) ·
[Limits](#limits) · [Contributing](#contributing) ·
[License](#license)

## What this is

`orchestra` composes a fixed set of authored agent instructions into
one harness's own documented configuration. Supported harnesses:
OpenCode V2 (global configuration) and Claude Code (user-level
configuration); no other harness is supported.

- **Seven fixed roles** — `maestro` (orchestration and
  reconciliation), `ranger` (read-only discovery), `designer`
  (UI/UX planning and review, no edits), `builder` (implementation
  on maestro-confirmed ownership), `scout` (optional read-only
  research), `validator` (one-shot post-implementation
  verification), and `researcher` (an independent research
  principal you invoke directly).
- **Eighteen starter skills**, copied by both installers — the
  catalog, grants, and licenses are in
  [docs/contributing.md](docs/contributing.md#the-starter-skill-catalog).
- **A `validate` command** that checks the kit's schemas and
  cross-references — kit-internal consistency only.
- **A hooks schema** that is validated but inert: no hook ships,
  and nothing executes hooks.

The roles are authored instructions in plain markdown — the kit
validates their structure and never sequences, invokes, or enforces
anything at runtime.

## Quick start

Install from a published release tarball. You need nothing but a
terminal on one of the four release platforms (macOS or Linux, amd64
or arm64): no Go toolchain, no `git clone`, no build — and there is
no `curl | sh` one-liner. The steps below are the whole install.

### 1. Pick a release

Open <https://github.com/jvmazagao/orchestra/releases> and choose the
release you want. A published release carries five assets:

- `orchestra-vX.Y.Z-darwin-amd64.tar.gz` (macOS, Intel)
- `orchestra-vX.Y.Z-darwin-arm64.tar.gz` (macOS, Apple Silicon) —
  the example below
- `orchestra-vX.Y.Z-linux-amd64.tar.gz` (Linux, x86-64)
- `orchestra-vX.Y.Z-linux-arm64.tar.gz` (Linux, ARM64)
- `orchestra-vX.Y.Z-SHA256SUMS` — checksums of the four tarballs

`vX.Y.Z` throughout is a placeholder for the tag of the release you
actually chose; this document does not assert which tags are
published today. Pick the artifact matching your machine's operating
system and CPU: a bundle for a different platform will not run, and
`orchestra update` adopts prior bundles only for the platform it
runs on.

### 2. Download

Download the tarball and the checksum manifest from the release
page in your browser, or with `curl` (`-O` keeps the asset's own
name, `-L` follows GitHub's redirect):

```sh
curl -LO https://github.com/jvmazagao/orchestra/releases/download/vX.Y.Z/orchestra-vX.Y.Z-darwin-arm64.tar.gz
curl -LO https://github.com/jvmazagao/orchestra/releases/download/vX.Y.Z/orchestra-vX.Y.Z-SHA256SUMS
```

### 3. Verify the tarball

`SHA256SUMS` lists all four tarballs, so checking the whole file
would report the three you did not download as missing. Select your
tarball's line and check only it:

```sh
grep 'orchestra-vX\.Y\.Z-darwin-arm64\.tar\.gz$' orchestra-vX.Y.Z-SHA256SUMS | shasum -a 256 -c -
```

Or compare by hand: run
`shasum -a 256 orchestra-vX.Y.Z-darwin-arm64.tar.gz` and match its
hash against the manifest line ending in
`orchestra-vX.Y.Z-darwin-arm64.tar.gz`. On Linux, `sha256sum` works
the same way; both read the `<sha256>  <name>` line format. This is
same-release integrity against the release's checksum manifest, not
a signature: no publisher authentication is performed.

### 4. Extract into a fresh destination

The tarball's root folder is `orchestra-vX.Y.Z-darwin-arm64/`,
holding the `orchestra` binary, its `kit/` directory, and the
bundle's own internal `SHA256SUMS`. `tar` overwrites without
asking, so extract into a destination where that folder does not
exist yet — `$HOME/opt` is the layout the CLI's own update command
manages:

```sh
mkdir -p "$HOME/opt"
tar -xzf orchestra-vX.Y.Z-darwin-arm64.tar.gz -C "$HOME/opt"
```

This creates `$HOME/opt/orchestra-vX.Y.Z-darwin-arm64/` with the
binary sitting directly beside `kit/` — the required layout: the
executable resolves its kit from its own real path and requires a
real, non-symlink `kit/` directory marked by a regular
`kit/agentsync.yaml`. If a folder with that name already exists at
your chosen destination, extract somewhere else rather than over it.

### 5. Put the command on your PATH

Create the command link yourself:

```sh
mkdir -p "$HOME/.local/bin"
ln -s "$HOME/opt/orchestra-vX.Y.Z-darwin-arm64/orchestra" "$HOME/.local/bin/orchestra"
```

Before running it, check that nothing at all exists at
`$HOME/.local/bin/orchestra` — no file, link, or directory (`ls -l
"$HOME/.local/bin/orchestra"`). If any entry is there, stop and
decide what to do with it yourself; do not re-run the command
blindly. Plain `ln -s` refuses an existing file or link, but with a
directory at that path it would silently create the link inside it,
so the check is yours — no inherent no-overwrite guarantee is
claimed for the command. No part of orchestra ever edits your `PATH`
or any shell startup file. Add `~/.local/bin` yourself — in your
current session:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

and put the same export line in your shell's startup file so future
shells keep it. A link created exactly as above — an absolute
target directly under `$HOME/opt`, inside an
`orchestra-<tag>-<os>-<arch>/` bundle — is what `orchestra update`
recognizes and manages later.

### 6. Run it

```sh
orchestra version
orchestra validate
```

`orchestra validate` with no arguments validates the packaged kit
beside the executable — the kit you just installed, not whatever
directory you happen to be standing in. `--kit path` validates any
other kit explicitly.

The harness installs are one command each, previewed first with
`--dry-run`:

```sh
orchestra install opencode --global --dry-run
orchestra install claude --global --dry-run
```

### Updating

`orchestra update` is the built-in self-updater: over anonymous,
public HTTPS only, it takes the latest **stable** release of
`jvmazagao/orchestra` (drafts and prereleases are ignored), verifies
the tarball against the same release's `SHA256SUMS` and every
extracted file against the bundle's internal manifest, validates the
kit inside, and installs it into the same managed layout — a
recognized command link is switched atomically (a documented
best-effort, never claimed race-free), and the previous bundle is
always kept, never deleted. Your `PATH` is never edited; when
`~/.local/bin` is missing from it, the command prints the export
line for you to add yourself.

This works once the public repository has a published stable
release carrying the platform bundles and their checksums; until one
exists the command fails with that exact explanation. Release
binaries predating the `update` command do not self-update — obtain
a current binary through the steps above. Full contract:
[docs/cli/features/update.md](docs/cli/features/update.md).

## Commands

Once installed, `orchestra` runs from any directory. Each command's
exact contract — flags, scope, refusals, exit codes — is documented
page by page in [docs/cli/features/](docs/cli/features/); the kit's
field-by-field schemas are in [schemas/README.md](schemas/README.md).

```sh
orchestra version                                 # the build's version; release builds inject it, local builds show dev
orchestra validate [--kit path]                   # check a kit's schemas and cross-references (read-only)
orchestra install opencode --global [--dry-run]   # opt-in: roles and starter skills into OpenCode V2 global config
orchestra install claude --global [--dry-run]      # opt-in: roles and starter skills into Claude Code user-level config
orchestra models opencode --global [--dry-run]    # opt-in: change ONLY the model of the installed OpenCode agents
orchestra plugin install opencode-subagent-sidebar --global [--dry-run]
                                                  # opt-in: the experimental OpenCode TUI sidebar plugin
orchestra update                                  # self-update to the latest stable release
```

Exit codes are shared across commands: `0` success (clean dry-run
previews included), `1` any failure or safety refusal, `2` usage
error — including when no kit source can be resolved. Without
`--kit`, a command uses the packaged kit beside the executable; with
none there, the current directory only when it is itself a kit root;
anything else is an error naming `--kit`. No upward, home, or
registry search is ever performed.

### Current working tree (not yet released)

The two command groups below are implemented in this repository's
current source and documented page by page, but they are the newest
surfaces: whether the release tarball you installed carries them
depends on its tag — the pages describe the current checkout, not
any released version.

```sh
orchestra                                            # the guided menu by default — the exact same menu as orchestra interactive
orchestra interactive                                 # guided menu — install, models, uninstall, update as prompt flows
orchestra uninstall opencode --global [--dry-run]     # move the kit's recorded OpenCode agents into a backup; nothing is deleted
orchestra uninstall claude --global [--dry-run]       # move the kit's recorded Claude Code agents into a backup; nothing is deleted
orchestra uninstall cli [--dry-run]                   # move the orchestra command link into a backup; bundles are kept
```

`interactive` needs a real terminal and runs the same Go handlers
the direct commands run; a bare `orchestra` opens the exact same
menu and adds no automatic action — nothing runs until it is chosen
and confirmed there, and without an interactive terminal (stdin or
stdout not a TTY) it fails closed with exit 1. A cancel (ctrl-c or
escape) stops only the current operation — operations already
completed earlier in the session keep their changes. `uninstall`
takes exactly one target
per invocation and only moves files the installer's own manifest
recorded, each into a unique new backup directory. Pages:
[interactive](docs/cli/features/interactions/index.md) ·
[uninstall](docs/cli/features/uninstall.md).

## Installing into OpenCode (opt-in)

`orchestra install opencode --global` composes the kit's seven fixed
roles and eighteen starter skills into OpenCode V2's **global**
configuration (`~/.config/opencode`, or `$XDG_CONFIG_HOME/opencode`
when that variable is set to an absolute path). It is opt-in —
nothing runs it automatically — and global-only: project
configuration is never written.

- **Models, prompted only where needed.** Install prompts for an
  explicit model choice only for **new** agents, listed from the
  installed harness's own `opencode models` command; an existing
  agent file keeps its own valid model line (the one field an
  install preserves), and an existing file without a valid model
  line refuses the run rather than being silently overwritten.
  `orchestra models opencode --global` later changes only the
  `model` line of all seven installed agents — it is
  OpenCode-only. `--dry-run` is a full interactive preview that
  prompts exactly like a real run and writes nothing; run it
  first.
- **Existing state is never blindly overwritten.** Ambiguous or
  unsafe conflicts refuse the whole run before anything is
  written: agents defined inline in the global config (including
  legacy layouts), both `opencode.json` and `opencode.jsonc`
  present, an unreadable config, or
  `OPENCODE_CONFIG`/`OPENCODE_CONFIG_CONTENT` set. A regular
  existing agent file that differs from what the run generates is
  replaced only after a unique timestamped backup — a
  byte-identical file is a true no-op — an installation from an
  older kit layout is migrated automatically, per file, with
  backups and rollback on failure, and existing starter skill
  directories are preserved untouched (only a missing skill is
  created). `default_agent` is set to `"maestro"`, with a
  timestamped backup when replacing a different value.
- **What the install composes.** The researcher is composed as a
  primary agent you select explicitly, the validator as a
  maestro-dispatched verification subagent, and maestro's skill
  allowlist carries the eight product-management skills and
  `commit-pr` (see [Limits](#limits)).

Full behavior — the exact role/skill/permission mapping, conflict
and warning semantics, the model-selection prompt, the `models`
subcommand, the `default_agent` replacement behavior, and the
backup/rollback safety model — is documented in
[docs/opencode-global-install.md](docs/opencode-global-install.md);
the CLI contract page is
[docs/cli/features/install.md](docs/cli/features/install.md).

A separate opt-in command installs exactly one file — the kit's
experimental OpenCode TUI subagent sidebar panel:

```sh
orchestra plugin install opencode-subagent-sidebar --global
```

It is not part of `install opencode`, prompts for no model, never
reads or rewrites the global config file, never touches project
configuration, and supports `--dry-run` (it prints the full plan
and writes nothing). An existing identical file is a true no-op; a
different one is replaced only after a unique timestamped backup.
The plugin is an experimental snapshot, not a live status view —
see
[docs/opencode-subagent-sidebar.md](docs/opencode-subagent-sidebar.md).

## Installing into Claude Code (opt-in)

`orchestra install claude --global` composes the same seven fixed
roles and the same eighteen starter skills into Claude Code's
**user-level** configuration (`~/.claude/agents/<id>.md` and
`~/.claude/skills/<id>/`). It is opt-in and global-only. The direct
command is **non-interactive**: no model is enumerated or prompted
for — a **new** agent is generated with Claude Code's documented
`model: inherit`, while a reinstall preserves the valid model
already in an existing agent file (the one kit field a reinstall
keeps). No Claude model selector or `models` command is implemented,
and none is claimed; the `interactive` menu adds only its own
confirmation prompt — the direct install stays non-interactive.

- `~/.claude/settings.json` is never read or modified, no
  permission mode is configured, and no default agent is written:
  every session starts explicitly, for example
  `claude --agent maestro` — or `claude --agent researcher` for the
  kit's independent research principal.
- Generated agents carry explicit `tools` allowlists — availability
  bounds, not security isolation: sub-agents inherit the session's
  permission rules, and prompts happen only where those settings
  permit them. The scout and the researcher are generated without
  any shell tool; the researcher preloads its three research
  skills; maestro preloads `context-task`, the eight
  product-management skills, and `commit-pr` (see [Limits](#limits)).
- Against existing user-level state the install is **best effort,
  by explicit user choice, and may be partial**: a safe, cleanly
  identified collision is backed up and replaced; an unsafe or
  ambiguous one is skipped and left untouched with its reason; a
  run with skips reports PARTIAL / INCOMPLETE and still exits 0,
  while an invalid kit or any write failure exits 1. `--dry-run`
  prints the full plan, writes nothing, and announces whether a
  real run over that state would be PARTIAL — run it first.

Full behavior — the exact role/skill/tools mapping, the maestro
preload and the researcher research-skill preloads, the guardrail
policy and its limits, the operator validation rule, precedence
cautions, and the replace/skip/refuse taxonomy with the
backup/rollback safety model — is documented in
[docs/claude-code-global-install.md](docs/claude-code-global-install.md).

## Limits

- **The kit itself is validate-only.** `roles/`, `skills/`,
  `agentsync.yaml`, and `hooks.yaml` are schema-checked by
  `orchestra validate`; nothing generates, syncs, or executes
  anything, and no part of the kit sequences, invokes, or hands
  off work between roles at runtime. The two installers are
  separate, narrower surfaces for exactly OpenCode V2 and Claude
  Code; neither is a general cross-harness generator, and no other
  harness is supported.
- **No tool-specific validity is claimed by `orchestra validate`.**
  Validation checks kit-internal consistency only; `model` values
  are opaque strings to it. The one exception is the OpenCode
  installer, which lists real available models through the
  installed harness's own `opencode models` command before
  prompting.
- **Hooks are inert.** The hooks schema is validated; no hook ships
  with the kit, hook execution remains unimplemented, and nothing
  ever runs a hook. `blocking` semantics are documented, not
  enforced.
- **Starter skills.** Both installers copy the same eighteen:
  `context-task` (the brief skill), `commit-pr` (the task-scoped
  Git/PR workflow, applied only on your explicit request), the
  researcher's three research skills, the three stack skills, the
  opt-in `project-docs` and `no-ai-slop`, and the eight
  product-management skills granted to the maestro alone, whose
  outputs stay drafts. The full catalog — grants, semantics, and
  licenses — is in
  [docs/contributing.md](docs/contributing.md#the-starter-skill-catalog);
  the license exceptions are stated under [License](#license).
- **Lexical path checks.** The kit's traversal protection rejects
  absolute paths, empty paths, and `..` segments lexically before
  joining to the kit root; it does not resolve symlinks.
- **Existing configurations elsewhere are untouched.** Both
  installers are global-only, never write project configuration,
  and never blindly overwrite a pre-existing asset: unsafe
  conflicts are refused (OpenCode) or skipped and reported (Claude
  Code), and every replacement follows the backup rules described
  above. The kit must not be pointed at, or synced onto, other
  projects' configuration.

## Contributing

This README is the user surface. Developing the kit — running the
CLI from source, the operator-run checks, the architecture,
packaging, and releases — is documented in
[docs/contributing.md](docs/contributing.md). The repository has a
single maintainer, [@jvmazagao](https://github.com/jvmazagao).

## License

MIT — the root [LICENSE](LICENSE) (`Copyright (c) 2026 João Victor
Mazagão`) covers the entire repository as authored here: the
`orchestra` CLI (`cmd/agentsync`, `internal/`), the kit
(`AGENTS.base.md`, `agentsync.yaml`, `hooks.yaml`, `roles/`,
`schemas/`), the skills authored for this kit, the OpenCode plugin,
the scripts, and the documentation.

Third-party exceptions: `skills/no-ai-slop/` is an upstream skill,
not authored here, and keeps its own `skills/no-ai-slop/LICENSE`
(MIT, `Copyright (c) 2026 Peter Yang`) as the separate, authoritative
license for that subtree; the root LICENSE does not replace or
relicense it. The eight product-management skills
(`competitive-brief` through `write-spec`) are likewise derived from
upstream, not authored here: each keeps its own
`skills/<name>/LICENSE` — an Apache-2.0 notice of the modifications
(added frontmatter and provenance, an in-file connectors note, and
by-name usage replacing the upstream slash command) above the
verbatim Apache License 2.0 text — as the separate, authoritative
license for that subtree.

Packaged release bundles carry the license inside the kit, never at
the bundle root: `scripts/package_orchestra.sh` copies the root
`LICENSE` to `kit/LICENSE` beside `kit/agentsync.yaml` (preflight
requires it, and it is checksummed in each `SHA256SUMS` like every
packaged file), the updater's expected-tree check accepts
it there, and each skill subtree's own `LICENSE` —
`skills/no-ai-slop/LICENSE` and every product-management skill's
Apache-2.0 `LICENSE` — rides
along unchanged under `kit/skills/`. MIT governs every copy you
legitimately obtain — source checkout or packaged release bundle
alike.
