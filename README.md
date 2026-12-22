# orchestra

A shared agent kit for **OpenCode V2** and **Claude Code**: seven
authored roles and a starter skill catalog, composed into one
harness's own configuration by one opt-in command — plain markdown
roles, validated structure, no runtime scheduler.

## Install

One line:

```sh
curl -qfsSL https://raw.githubusercontent.com/jvmazagao/orchestra/main/install.sh | sh
```

This bootstrap is available after the branch is merged and a stable
release is published — macOS or Linux (amd64/arm64), no Go, no
`sudo`. Inspect the script, the manual steps, or the checksum
details first: [docs/install.md](docs/install.md).

## Start

```sh
orchestra
```

The guided menu — install, models, uninstall, update — needs a real
terminal; review the planned installation changes before
confirming. The direct form works too: preview with `--dry-run`,
omit the flag to apply:

```sh
orchestra install opencode --global --dry-run
orchestra install claude --global --dry-run
```

Installing is strictly opt-in: `orchestra` never auto-installs
agents into either harness — you choose the command and the moment.

## Roles

| Role | Purpose |
| --- | --- |
| maestro | orchestration: assembles the brief, reconciles ownership and grants, dispatches |
| ranger | read-only discovery; returns an evidenced impact tree |
| designer | plans and reviews UI/UX work; never edits |
| builder | implements only within maestro-confirmed ownership |
| scout | optional read-only research on an uncertainty maestro names |
| validator | one-shot post-implementation verification |
| researcher | an independent research principal you invoke directly |

## Full CLI

`version`, `validate`, `install opencode|claude --global`, `models`,
`plugin install`, `interactive`, `uninstall opencode|claude|cli`, and
`update` — every command's contract, including uninstall and
update: [docs/cli/features/](docs/cli/features/).

Review changes before applying them. Existing configurations and files are
preserved or backed up according to each command; see the full CLI reference.

## Skills

A starter skill catalog is composed with the roles — catalog, grants,
and licenses: [docs/contributing.md](docs/contributing.md#the-starter-skill-catalog).
Every install includes the mandatory context-task skill; the rest are chosen
[per installation](docs/cli/features/install.md) — English descriptions, `--skills`, saved per environment.

## Contributing

Development — running from source, validation delegated to the
validator role, packaging, releases — is documented in
[docs/contributing.md](docs/contributing.md); single maintainer
[@jvmazagao](https://github.com/jvmazagao).

## License

MIT; bundled third-party skills retain their own licenses. See
[LICENSE](LICENSE) and the contributor
[license notes](docs/contributing.md#license-notes-for-contributors).
