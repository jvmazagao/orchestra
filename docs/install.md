---
type: Reference
title: install — bootstrap, manual steps, and the trust boundary
description: >-
  Installing orchestra without Go or sudo: the curl|sh bootstrap
  contract — what it downloads, verifies, extracts, and hands off —
  the inspect-first alternative, and the manual release-tarball
  steps, with the exact trust boundary of each path.
tags: [orchestra, install, bootstrap, reference]
---

# Installing orchestra

Two paths install a published release into the managed layout
(`~/opt/orchestra-<tag>-<os>-<arch>/` plus the `~/.local/bin/orchestra`
command link): the bootstrap one-liner and the manual tarball steps
below. Neither needs Go, `git`, or `sudo`; both need macOS or Linux
(amd64/x86_64 or arm64/aarch64). This document does not assert which
tags are published today.

## The bootstrap one-liner

```sh
curl -qfsSL https://raw.githubusercontent.com/jvmazagao/orchestra/main/install.sh | sh
```

The script takes exactly one optional argument, `--verbose`, which
adds its own technical trace and is forwarded to the updater it
hands off to for the full detail:

```sh
curl -qfsSL https://raw.githubusercontent.com/jvmazagao/orchestra/main/install.sh | sh -s -- --verbose
```

The bootstrap becomes available once the branch carrying it is
merged to `main` and a stable release is published whose binaries
include the current `update` command (older release binaries without
it do not self-update); older releases may not include the menu.

**Requirements.** A POSIX `sh` plus `curl`, `tar`, `mktemp`, `awk`,
`grep`, `wc`, `tr`, `chmod`, `rm`, `uname`, and `sha256sum` or
`shasum` — the defaults of macOS and mainstream Linux
distributions. Anything other than macOS (Darwin) or Linux on
amd64/x86_64 or arm64/aarch64 is refused before any network request.

**What it does, exactly:**

- Resolves the latest **stable** release of `jvmazagao/orchestra`
  from the `releases/latest` redirect — no JSON; the tag must match
  the updater's charset.
- Downloads the release `SHA256SUMS` and the platform tarball over
  per-hop validated HTTPS redirects only: allowlisted GitHub hosts,
  no credentials, no ports, bounded size and time. `curl` never
  follows a redirect on its own — every hop is checked first.
- Verifies the tarball digest against the manifest entry — a
  computed comparison, never `<sha tool> -c` over untrusted names.
- Extracts **only** the `orchestra` binary, stdout-only, into a
  private `0700` temporary directory — the full archive is never
  unpacked to disk. Any error — a malformed manifest, a checksum
  mismatch, a hostile archive member — aborts before the candidate
  runs: the script fails closed and writes nothing outside its own
  temporary directory.
- Runs `<candidate> update </dev/null>` — forwarding `--verbose`
  only when the script itself was invoked with it — and propagates
  its exit code. Every global decision belongs to that updater:
  the `~/opt` + `~/.local/bin` layout, refusing an unknown existing
  CLI at `~/.local/bin/orchestra`, refusing a different `orchestra`
  earlier on `PATH`, keeping the previous bundle, and never editing
  your `PATH` or shell configuration — the export line is printed
  for you when needed.

**Output.** Quiet by default: on success the script itself prints
nothing — the updater it hands off to prints the short summary and
any `PATH` note. Failures are never quieted: every refusal or
error dies on stderr with a nonzero exit.

**Duplicate downloads; latest is not pinned.** The updater
re-resolves and re-downloads the release itself: the bootstrap
fetches the tarball once to verify the candidate, then `update`
fetches it again. The two resolutions are independent — a release
published in between can be the one installed. No version-pin
guarantee is made: both take "latest stable at their own moment".

**Trust boundary.** Integrity, not authenticity: same-release
`SHA256SUMS` over anonymous public HTTPS — no signature, no tokens,
and a compromised release publisher is not covered. The script
itself is fetched from `raw.githubusercontent.com` on `main`:
mutable, and not covered by any release checksum. Careful
engineering, not a strongest guarantee. If the mutable-script part
matters to you, use the inspect-first form next.

## Inspect first, then run

Piping runs whatever arrives. The safer order is download, confirm
the download succeeded, read, then run — in a fresh directory, since
`-o` overwrites any existing `orchestra-install.sh`:

1. Download the script:

   ```sh
   curl -qfsSL https://raw.githubusercontent.com/jvmazagao/orchestra/main/install.sh -o orchestra-install.sh
   ```

2. Read what you downloaded — only once `curl` has reported success;
   never run the file if the download errored (a failed download can
   leave a partial file behind). The read itself is optional:

   ```sh
   less orchestra-install.sh
   ```

   Or do both in one command, which makes the ordering explicit:

   ```sh
   curl -qfsSL https://raw.githubusercontent.com/jvmazagao/orchestra/main/install.sh -o orchestra-install.sh && less orchestra-install.sh
   ```

3. Run it:

   ```sh
   sh orchestra-install.sh
   ```

## Manual install (release tarball)

The same six steps as before — no bootstrap, nothing piped. `vX.Y.Z`
is a placeholder for the release you chose; the example uses the
macOS Apple Silicon (`darwin-arm64`) asset.

### 1. Pick a release

Open <https://github.com/jvmazagao/orchestra/releases> and choose the
release you want. A published release carries five assets:

- `orchestra-vX.Y.Z-darwin-amd64.tar.gz` (macOS, Intel)
- `orchestra-vX.Y.Z-darwin-arm64.tar.gz` (macOS, Apple Silicon) —
  the example below
- `orchestra-vX.Y.Z-linux-amd64.tar.gz` (Linux, x86-64)
- `orchestra-vX.Y.Z-linux-arm64.tar.gz` (Linux, ARM64)
- `orchestra-vX.Y.Z-SHA256SUMS` — checksums of the four tarballs

Pick the artifact matching your machine: a bundle for a different
platform will not run, and `orchestra update` adopts prior bundles
only for the platform it runs on.

### 2. Download

From the release page in your browser, or with `curl` (`-O` keeps
the asset's own name, `-L` follows GitHub's redirect):

```sh
curl -LO https://github.com/jvmazagao/orchestra/releases/download/vX.Y.Z/orchestra-vX.Y.Z-darwin-arm64.tar.gz
curl -LO https://github.com/jvmazagao/orchestra/releases/download/vX.Y.Z/orchestra-vX.Y.Z-SHA256SUMS
```

### 3. Verify the tarball

`SHA256SUMS` lists all four tarballs, so checking the whole file
would report the three you did not download as missing. Select
your tarball's line and check only it:

```sh
grep 'orchestra-vX\.Y\.Z-darwin-arm64\.tar\.gz$' orchestra-vX.Y.Z-SHA256SUMS | shasum -a 256 -c -
```

Or compare by hand: `shasum -a 256
orchestra-vX.Y.Z-darwin-arm64.tar.gz` against the manifest line
ending in that name; on Linux `sha256sum` works the same way. This is
same-release integrity against the release's checksum manifest, not
a signature: no publisher authentication is performed.

### 4. Extract into a fresh destination

Check **first** that no `orchestra-vX.Y.Z-darwin-arm64` folder
exists at your chosen destination — `tar` overwrites without
asking, so extract only where that folder is absent. `$HOME/opt` is
the layout the CLI's own update command manages:

```sh
mkdir -p "$HOME/opt"
tar -xzf orchestra-vX.Y.Z-darwin-arm64.tar.gz -C "$HOME/opt"
```

This creates `$HOME/opt/orchestra-vX.Y.Z-darwin-arm64/` with the
binary sitting directly beside `kit/` — the required layout: the
executable resolves its kit from its own real path and requires a
real, non-symlink `kit/` directory marked by a regular
`kit/agentsync.yaml`. If a folder with that name already exists at
your destination, extract somewhere else rather than over it.

### 5. Put the command on your PATH

Check **first** that nothing at all exists at
`$HOME/.local/bin/orchestra` — no file, link, or directory
(`ls -l "$HOME/.local/bin/orchestra"`). Plain `ln -s` refuses an
existing file or link, but with a directory at that path it would
silently create the link inside it — the check is yours. If any
entry is there, stop and decide what to do with it yourself. Only
then create the link:

```sh
mkdir -p "$HOME/.local/bin"
ln -s "$HOME/opt/orchestra-vX.Y.Z-darwin-arm64/orchestra" "$HOME/.local/bin/orchestra"
```

A link created exactly as above — an absolute target directly under
`$HOME/opt`, inside an `orchestra-<tag>-<os>-<arch>/` bundle — is
what `orchestra update` recognizes and manages later.

### 6. Add PATH and run

No part of orchestra ever edits your `PATH` or any shell startup
file. Add `~/.local/bin` yourself — in your current session:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

and put the same export line in your shell's startup file so future
shells keep it. Then:

```sh
orchestra version
orchestra validate
```

`orchestra validate` with no arguments validates the packaged kit
beside the executable — the kit you just installed, not whatever
directory you are standing in.

## After either path

Start the guided menu with `orchestra` (a bare call opens the same
menu as `orchestra interactive`; it needs a real terminal and fails
closed without one), or use the direct commands — preview with
`--dry-run`, omit the flag to apply:

```sh
orchestra install opencode --global --dry-run
orchestra install claude --global --dry-run
```

Updating is `orchestra update` (`--verbose` for the full detail);
removing is `uninstall opencode|claude|cli`. Every command's exact
contract is documented in [cli/features/](cli/features/index.md).
No step of any of this requires Go — the binary and its updater
are in the release.

## Verification status

The bootstrap script and its offline test suite are current-source
surfaces: no agent has executed or tested them — every check
(`sh -n install.sh`, the unittest suite, any real run) is the
user's, per
[contributing](contributing.md#the-bootstrap-script-and-its-tests).
