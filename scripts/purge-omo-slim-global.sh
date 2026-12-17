#!/bin/sh
# purge-omo-slim-global.sh — remove the oh-my-opencode-slim plugin from the
# OpenCode GLOBAL configuration root, leaving every other agent, skill,
# plugin, and configuration key untouched.
#
# Runbook (pt-BR): docs/purge-omo-slim-global-runbook.md — read it before
# running this for the first time.
#
# Usage (no chmod needed; invoked through sh):
#
#     sh scripts/purge-omo-slim-global.sh --dry-run
#     sh scripts/purge-omo-slim-global.sh
#
# Exit codes:
#   0    success, nothing to do, or a clean --dry-run preview
#   1    refused for safety, or failed (the full-root backup, once written,
#        is always preserved)
#   2    usage error
#
# This file is a thin POSIX-sh wrapper. All logic lives in the embedded
# python3 program between the BEGIN/END markers below; the wrapper extracts
# it to a temporary file at run time so stdin stays free for the
# interactive confirmation prompt.

set -eu

for tool in python3 mktemp awk; do
    if ! command -v "$tool" >/dev/null 2>&1; then
        echo "purge-omo-slim-global: $tool is required but was not found on PATH" >&2
        exit 1
    fi
done

# Everything this script creates — the extracted program file, the
# full-root backup, the quarantine, the config temp file — must stay
# private to the owner; the global root can hold sensitive config.
umask 077

tmp=$(mktemp "${TMPDIR:-/tmp}/purge-omo-slim-global.XXXXXXXX") || {
    echo "purge-omo-slim-global: could not create a temporary file" >&2
    exit 1
}

# The embedded program is extracted from this very file. The marker lines
# themselves are python comments, so they can be included as-is.
if ! awk '/^# purge-omo-slim-python-BEGIN$/,/^# purge-omo-slim-python-END$/' "$0" > "$tmp"; then
    rm -f "$tmp"
    echo "purge-omo-slim-global: could not extract the embedded python program from $0" >&2
    echo "purge-omo-slim-global: run this script from the repository as 'sh scripts/purge-omo-slim-global.sh', not through a pipe" >&2
    exit 1
fi

rc=0
python3 "$tmp" "$@" || rc=$?
rm -f "$tmp"
exit "$rc"

# purge-omo-slim-python-BEGIN
#!/usr/bin/env python3
"""purge-omo-slim-global: remove the oh-my-opencode-slim plugin from the
OpenCode GLOBAL configuration root, leaving every other agent, skill,
plugin, and configuration key untouched.

Exact matches only (never substrings, never lookalikes):
  - top-level "plugin" object keys equal to "oh-my-opencode-slim" or
    "oh-my-opencode-slim@<version>" whose value is not the literal false;
  - top-level "plugins" array elements equal to "oh-my-opencode-slim" or
    "oh-my-opencode-slim@<version>";
  - directories directly under <global root>/plugins/ whose base name
    matches the same pattern.

Disable entries are PRESERVED, never removed: "-oh-my-opencode-slim"
inside a "plugins" array and a literal false value for the plugin key in
the "plugin" object are the locks that keep the plugin off; removing such
a lock could re-activate a plugin that is still resolvable from a cache,
a registry, or some other configuration source. The script reports them
and leaves the decision to the operator.

The global root is $XDG_CONFIG_HOME/opencode (absolute only, otherwise
refused) or ~/.config/opencode — the same resolution the kit installer
uses (internal/opencodeinstall/config.go, GlobalRoot). OPENCODE_CONFIG
and OPENCODE_CONFIG_CONTENT must not be set to a non-empty value; the run
is refused otherwise, exactly like the installer's CheckEnvironment.

Nothing is mutated until preflight completes and the operator confirms.
Before any mutation a full-root backup copy is written outside the root
and is never deleted by this script — the backup is private: every
directory in the copy (the backup root itself included) is created and
kept at 0700 while files keep their exact modes, so a permissive
original root mode can never widen access to the copy; restores
reconcile directory modes by hand. Matched plugin directories are MOVED
to a quarantine directory outside the root, separate from the frozen
backup (never into it, so no duplicated nested paths can arise). The
config is rewritten last, atomically (temp file + rename, original file
mode kept). On failure the script rolls its own moves back as far as it
can and always preserves the backup.

pt-BR runbook: docs/purge-omo-slim-global-runbook.md.
"""

import json
import os
import re
import shutil
import stat
import sys
import time

PLUGIN_ID = "oh-my-opencode-slim"
PLUGIN_ID_RE = re.compile("^" + re.escape(PLUGIN_ID) + r"(@[^@\s]+)?$")
NEGATIVE_ID_RE = re.compile("^-" + re.escape(PLUGIN_ID) + r"(@[^@\s]+)?$")
RUNBOOK = "docs/purge-omo-slim-global-runbook.md"


class ScriptError(Exception):
    """A refusal-quality failure with a message safe to show the user."""


def jsonc_to_json(text):
    """Strip // and /* */ comments and trailing commas from JSONC text,
    without ever touching string contents. Used only to DETECT that a
    .jsonc file carries comments/trailing commas (which this script
    refuses to rewrite); the stripped text is never written anywhere."""
    out = []
    i = 0
    n = len(text)
    in_string = False
    pending_comma = -1
    while i < n:
        c = text[i]
        if in_string:
            out.append(c)
            if c == "\\" and i + 1 < n:
                out.append(text[i + 1])
                i += 1
            elif c == '"':
                in_string = False
            i += 1
            continue
        if c == '"':
            in_string = True
            pending_comma = -1
            out.append(c)
            i += 1
            continue
        if c == "/" and i + 1 < n and text[i + 1] == "/":
            while i < n and text[i] != "\n":
                i += 1
            continue
        if c == "/" and i + 1 < n and text[i + 1] == "*":
            i += 2
            while i + 1 < n and not (text[i] == "*" and text[i + 1] == "/"):
                i += 1
            i = min(i + 2, n)
            continue
        if c == ",":
            pending_comma = len(out)
            out.append(c)
            i += 1
            continue
        if c == "}" or c == "]":
            if pending_comma >= 0 and all(
                    ch in " \t\r\n" for ch in out[pending_comma + 1:]):
                del out[pending_comma:]
            pending_comma = -1
            out.append(c)
            i += 1
            continue
        if c not in " \t\r\n":
            pending_comma = -1
        out.append(c)
        i += 1
    return "".join(out)

def unique_dir(parent, prefix, stamp):
    """Create an exclusively-owned, private (0700) directory named
    <prefix>.<stamp>.<n> next to the root. Never overwrites an existing
    name; bumps n on collision, up to 999."""
    last = None
    for attempt in range(1, 1000):
        path = os.path.join(parent, "%s.%s.%d" % (prefix, stamp, attempt))
        try:
            os.mkdir(path, 0o700)
        except FileExistsError:
            last = path
            continue
        except OSError as exc:
            raise ScriptError("cannot create %s: %s" % (path, exc))
        return path
    raise ScriptError(
        "could not create a unique %s.<stamp>.<n> directory next to %s "
        "(last tried: %s)" % (prefix, parent, last))


def copy_entry(src, dst):
    """Symlink-safe copy of one entry. Symbolic links are recreated as
    links (never followed); directories are recursed (created private,
    0700, and left that way — a permissive original mode must never
    expose the backup); regular files are STREAMED (never read whole
    into memory) and keep their exact modes; anything else is refused
    rather than guessed."""
    st = os.lstat(src)
    if stat.S_ISLNK(st.st_mode):
        os.symlink(os.readlink(src), dst)
        return
    if stat.S_ISDIR(st.st_mode):
        # Children are copied while the new directory is fresh and
        # owner-writable, and no restrictive chmod ever happens before
        # them: the copy works even when the source directory is
        # read-only. The copy stays 0700; restores reconcile directory
        # modes by hand (see the runbook).
        os.mkdir(dst, 0o700)
        for name in sorted(os.listdir(src)):
            copy_entry(os.path.join(src, name), os.path.join(dst, name))
        return
    if stat.S_ISREG(st.st_mode):
        fd = os.open(dst, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        try:
            with os.fdopen(fd, "wb") as dst_fh, open(src, "rb") as src_fh:
                shutil.copyfileobj(src_fh, dst_fh, length=1024 * 1024)
            os.chmod(dst, stat.S_IMODE(st.st_mode))
        except OSError:
            try:
                os.unlink(dst)
            except OSError:
                pass
            raise
        return
    raise ScriptError(
        "%s is neither a directory, a regular file, nor a symbolic link; "
        "refusing to guess how to back it up" % src)


def backup_tree(root, backup_dir):
    """Copy every entry of the root into the freshly created backup_dir.
    Files keep their exact modes; every directory in the copy — the
    backup root itself included — is created private (0700) and stays
    that way, so a permissive original root mode (e.g. 0755) can never
    expose a sensitive global config through the backup. Symlinks are
    recreated, never followed. A restore must reconcile directory modes
    by hand (see the runbook)."""
    for name in sorted(os.listdir(root)):
        copy_entry(os.path.join(root, name), os.path.join(backup_dir, name))


def rollback_moves(done):
    """Best effort: move already-quarantined directories back to where
    they came from. Returns the leftovers that need manual attention."""
    leftovers = []
    for name, src, dst in reversed(done):
        try:
            os.rename(dst, src)
        except OSError:
            leftovers.append(
                "%s (could not be moved back to %s — both paths keep "
                "their contents)" % (dst, src))
    return leftovers


def leftover_suffix(leftovers, moved):
    """Explain, in one clause, how far the rollback of moves got."""
    if moved == 0:
        return "; no plugin directories had been moved yet"
    if not leftovers:
        return ("; the moved plugin directories were moved back to their "
                "original locations")
    return ("; rollback incomplete, these need manual attention: "
            + "; ".join(leftovers))


def replace_config_atomic(path, data, mode, stamp):
    """Write data to a unique temp file next to path, set the original
    file mode on it, then rename it into place (atomic). Nothing observes
    a half-written config; the original survives any failure before the
    rename. Temp-name collisions bump the attempt suffix."""
    directory = os.path.dirname(path)
    name = os.path.basename(path)
    last = None
    for attempt in range(1, 1000):
        tmp = os.path.join(directory, ".%s.purge-omo-slim-tmp.%s.%d"
                            % (name, stamp, attempt))
        try:
            fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        except FileExistsError:
            last = tmp
            continue
        except OSError as exc:
            raise ScriptError("cannot create the temp file %s: %s"
                              % (tmp, exc))
        try:
            with os.fdopen(fd, "wb") as fh:
                fh.write(data)
            os.chmod(tmp, mode)
            os.replace(tmp, path)
        except OSError as exc:
            try:
                os.unlink(tmp)
            except OSError:
                pass
            raise ScriptError("cannot rewrite %s: %s" % (path, exc))
        return
    raise ScriptError("could not create a unique temp file next to %s "
                      "(last tried: %s)" % (path, last))

def main(argv):
    if len(argv) == 2 and argv[1] == "--dry-run":
        dry_run = True
    elif len(argv) == 1:
        dry_run = False
    else:
        sys.stderr.write(
            "usage: sh scripts/purge-omo-slim-global.sh [--dry-run]\n"
            "  --dry-run  print the full plan and exit; nothing is written "
            "and no prompt is shown\n")
        return 2

    # Preflight: collect every refusal reason before touching anything.
    reasons = []    # any one of these stops the run before any mutation
    notes = []      # manual-review items that never stop the run
    removals = []  # planned config edits, human-readable
    preserved = []  # disable entries kept on purpose, human-readable
    moves = []     # (name, source path) of exact-named plugin directories

    root = None
    root_ok = False
    config_path = None
    config_is_jsonc = False
    config_raw = None
    config_mode = None
    config_obj = None
    new_obj = None
    config_changed = False

    # 1. OpenCode must read the very file this script manages.
    env_set = [name for name in ("OPENCODE_CONFIG", "OPENCODE_CONFIG_CONTENT")
               if os.environ.get(name, "") != ""]
    if env_set:
        joined = " and ".join(env_set)
        verb = "is" if len(env_set) == 1 else "are"
        reasons.append(
            "%s %s set, so OpenCode reads its configuration from there "
            "instead of the global config file this script manages; unset "
            "%s or manage that configuration manually" % (joined, verb, joined))

    # 2. Resolve the global root exactly like the kit installer does.
    xdg = os.environ.get("XDG_CONFIG_HOME", "")
    if xdg != "":
        if not os.path.isabs(xdg):
            reasons.append(
                "XDG_CONFIG_HOME is set but is not an absolute path; "
                "refusing to guess where OpenCode's global configuration "
                "lives")
        else:
            root = os.path.join(xdg, "opencode")
    else:
        home = os.environ.get("HOME", "")
        if home == "":
            reasons.append("cannot resolve the user home directory (HOME is empty)")
        elif not os.path.isabs(home):
            reasons.append(
                "HOME is set but is not an absolute path; refusing to guess "
                "where OpenCode's global configuration lives")
        else:
            root = os.path.join(home, ".config", "opencode")

    if root is not None:
        try:
            st = os.lstat(root)
        except FileNotFoundError:
            reasons.append(
                "OpenCode global root %s does not exist; nothing to purge — "
                "if you expected a global configuration, check "
                "XDG_CONFIG_HOME/HOME" % root)
        except OSError as exc:
            reasons.append("cannot inspect OpenCode global root %s: %s"
                           % (root, exc))
        else:
            if stat.S_ISLNK(st.st_mode):
                reasons.append(
                    "OpenCode global root %s is a symbolic link; refusing"
                    % root)
            elif not stat.S_ISDIR(st.st_mode):
                reasons.append(
                    "OpenCode global root %s exists and is not a directory"
                    % root)
            else:
                root_ok = True

    # 3. The global config file: exactly one of the two known names.
    if root_ok:
        json_path = os.path.join(root, "opencode.json")
        jsonc_path = os.path.join(root, "opencode.jsonc")
        json_exists = os.path.lexists(json_path)
        jsonc_exists = os.path.lexists(jsonc_path)
        if json_exists and jsonc_exists:
            reasons.append(
                "both %s and %s exist; refusing to guess which one OpenCode "
                "reads — keep exactly one (delete the other) and rerun"
                % (json_path, jsonc_path))
        elif json_exists or jsonc_exists:
            config_path = json_path if json_exists else jsonc_path
            config_is_jsonc = jsonc_exists and not json_exists
            try:
                cst = os.lstat(config_path)
            except OSError as exc:
                reasons.append("cannot inspect global config %s: %s"
                               % (config_path, exc))
            else:
                if stat.S_ISLNK(cst.st_mode):
                    reasons.append(
                        "global config file %s is a symbolic link; refusing "
                        "to write through it" % config_path)
                elif not stat.S_ISREG(cst.st_mode):
                    reasons.append(
                        "global config %s exists and is not a regular file; "
                        "refusing" % config_path)
                else:
                    config_mode = stat.S_IMODE(cst.st_mode)
                    try:
                        with open(config_path, "rb") as fh:
                            config_raw = fh.read()
                    except OSError as exc:
                        reasons.append("cannot read global config %s: %s"
                                       % (config_path, exc))

    # 4. Parse the config. A .jsonc file must already be strict JSON:
    #    this script never silently drops comments or trailing commas.
    if config_raw is not None:
        try:
            text = config_raw.decode("utf-8")
        except UnicodeDecodeError:
            reasons.append(
                "global config %s is not valid UTF-8 (content withheld); "
                "refusing — normalize the file by hand and rerun"
                % os.path.basename(config_path))
        else:
            if text.strip() == "":
                config_obj = {}
            else:
                try:
                    config_obj = json.loads(text)
                except ValueError:
                    config_obj = None
                    stripped = (jsonc_to_json(text) if config_is_jsonc
                                else None)
                    relaxed = None
                    if stripped is not None:
                        try:
                            relaxed = json.loads(stripped)
                        except ValueError:
                            relaxed = None
                    if relaxed is not None:
                        reasons.append(
                            "global config %s is JSONC with comments or "
                            "trailing commas; this script never silently "
                            "rewrites comments — remove them by hand (or "
                            "convert the file to plain JSON) and rerun"
                            % os.path.basename(config_path))
                    else:
                        reasons.append(
                            "global config %s is not valid JSON%s (content "
                            "withheld); refusing"
                            % (os.path.basename(config_path),
                               " even after stripping JSONC comments and "
                               "trailing commas" if config_is_jsonc else ""))
            if config_obj is not None and not isinstance(config_obj, dict):
                reasons.append(
                    "global config %s: the top level is not a JSON object "
                    "(content withheld); refusing"
                    % os.path.basename(config_path))
                config_obj = None

    # 5. Find the omo-slim references in the config (top-level keys only,
    #    the same vocabulary the installer reports; nothing deeper is
    #    guessed). Disable entries are preserved and reported, never
    #    removed: removing a lock that keeps the plugin off could
    #    re-activate a plugin still resolvable from a cache or registry.
    if config_obj is not None:
        new_obj = dict(config_obj)
        if "plugin" in config_obj:
            value = config_obj["plugin"]
            if not isinstance(value, dict):
                reasons.append(
                    'global config %s: the top-level "plugin" entry is not '
                    "an object (content withheld); refusing — review it by "
                    "hand and rerun" % os.path.basename(config_path))
            else:
                drop = []
                for key in sorted(value.keys()):
                    if PLUGIN_ID_RE.match(key):
                        if value[key] is False:
                            preserved.append(
                                'top-level "plugin" key %r is set to false '
                                "(a disable entry) and is PRESERVED — "
                                "removing a disable entry could re-activate "
                                "the plugin if it is still resolvable from a "
                                "cache, a registry, or another configuration "
                                "source" % key)
                        else:
                            drop.append(key)
                if drop:
                    config_changed = True
                    dropped = set(drop)
                    remaining = {k: v for k, v in value.items()
                                 if k not in dropped}
                    if remaining:
                        new_obj["plugin"] = remaining
                        removals.append(
                            'rewrite the top-level "plugin" object without '
                            "the omo-slim key(s): %s" % ", ".join(drop))
                    else:
                        del new_obj["plugin"]
                        removals.append(
                            'remove the top-level "plugin" key entirely '
                            "(its only entr%s %s omo-slim references)"
                            % ("y is" if len(drop) == 1 else "ies are",
                               ", ".join(drop)))
        if "plugins" in config_obj:
            value = config_obj["plugins"]
            if not isinstance(value, list):
                reasons.append(
                    'global config %s: the top-level "plugins" entry is '
                    "not an array (content withheld); refusing — review it "
                    "by hand and rerun" % os.path.basename(config_path))
            else:
                keep = []
                dropped = []
                for element in value:
                    if isinstance(element, str) and PLUGIN_ID_RE.match(element):
                        dropped.append(element)
                    elif (isinstance(element, str)
                          and NEGATIVE_ID_RE.match(element)):
                        preserved.append(
                            '"plugins" array element %r is a disable entry '
                            "and is PRESERVED — removing a disable entry "
                            "could re-activate the plugin if it is still "
                            "resolvable from a cache, a registry, or another "
                            "configuration source" % element)
                        keep.append(element)
                    else:
                        keep.append(element)
                if dropped:
                    config_changed = True
                    if keep:
                        new_obj["plugins"] = keep
                        removals.append(
                            'rewrite the top-level "plugins" array without '
                            "the omo-slim element(s): %s" % ", ".join(dropped))
                    else:
                        del new_obj["plugins"]
                        removals.append(
                            'remove the now-empty top-level "plugins" key '
                            "(its only elements were omo-slim references)")

    # 6. Exact-named plugin directories directly under <root>/plugins/.
    #    Nothing deeper is guessed; symlinks and odd file types are
    #    reported for manual handling instead of moved.
    plugins_dir = os.path.join(root, "plugins") if root is not None else None
    if root_ok:
        if os.path.lexists(plugins_dir):
            try:
                pst = os.lstat(plugins_dir)
            except OSError as exc:
                reasons.append("cannot inspect %s: %s" % (plugins_dir, exc))
            else:
                if stat.S_ISLNK(pst.st_mode):
                    reasons.append(
                        "%s is a symbolic link; refusing to move anything "
                        "out of it — handle it manually" % plugins_dir)
                elif not stat.S_ISDIR(pst.st_mode):
                    reasons.append(
                        "%s exists and is not a directory; refusing"
                        % plugins_dir)
                else:
                    try:
                        names = sorted(os.listdir(plugins_dir))
                    except OSError as exc:
                        reasons.append("cannot list %s: %s"
                                       % (plugins_dir, exc))
                    else:
                        for name in names:
                            if not PLUGIN_ID_RE.match(name):
                                continue
                            entry = os.path.join(plugins_dir, name)
                            try:
                                est = os.lstat(entry)
                            except OSError as exc:
                                notes.append(
                                    "cannot inspect %s (%s); it is left "
                                    "untouched — review it manually"
                                    % (entry, exc))
                                continue
                            if stat.S_ISLNK(est.st_mode):
                                notes.append(
                                    "%s is a symbolic link with an omo-slim "
                                    "name; it is NOT moved automatically — "
                                    "review and remove or relocate it "
                                    "manually" % entry)
                            elif stat.S_ISDIR(est.st_mode):
                                moves.append((name, entry))
                            else:
                                notes.append(
                                    "%s has an omo-slim name but is not a "
                                    "directory; it is NOT moved "
                                    "automatically — review it manually"
                                    % entry)
        legacy_dir = os.path.join(root, "plugin")
        if os.path.lexists(legacy_dir):
            notes.append(
                "a legacy singular %s entry exists; this script never "
                "touches it — review it manually" % legacy_dir)

    # Preflight is over. Any refusal stops the whole run before mutations.
    if reasons:
        sys.stdout.write("refusing to purge: %d reason%s\n"
                         % (len(reasons), "" if len(reasons) == 1 else "s"))
        for reason in reasons:
            sys.stdout.write("  - %s\n" % reason)
        sys.stdout.write(
            "Nothing was changed. The runbook (%s) lists the manual fix "
            "for each refusal.\n" % RUNBOOK)
        return 1

    # Idempotency: a second run must find nothing and change nothing.
    if not removals and not moves:
        if preserved or notes:
            sys.stdout.write(
                "Nothing to change under %s: no positive omo-slim "
                "references and no exact-named plugin directories were "
                "found.\n" % root)
            for item in preserved:
                sys.stdout.write("preserved: %s\n" % item)
            for item in notes:
                sys.stdout.write("note: %s\n" % item)
        else:
            sys.stdout.write(
                "Nothing to do: no positive references to %s and no "
                "exact-named plugin directories were found under %s.\n"
                % (PLUGIN_ID, root))
        return 0

    # The plan. Printed for both --dry-run and the real run.
    stamp = time.strftime("%Y%m%d-%H%M%S")
    parent = os.path.dirname(root)
    base = os.path.basename(root)
    backup_pred = os.path.join(
        parent, "%s.purge-omo-slim.backup.%s.1" % (base, stamp))
    quarantine_pred = os.path.join(
        parent, "%s.purge-omo-slim.quarantine.%s.1" % (base, stamp))

    sys.stdout.write("OpenCode global root: %s\n" % root)
    if config_path is not None:
        sys.stdout.write("Global config:      %s\n" % config_path)
    sys.stdout.write("\nPlanned changes:\n")
    for item in removals:
        sys.stdout.write("  - %s\n" % item)
    for name, src in moves:
        sys.stdout.write(
            "  - quarantine the exact-named plugin directory %s\n" % src)
    if preserved:
        sys.stdout.write(
            "\nPreserved on purpose (disable entries are never removed "
            "automatically):\n")
        for item in preserved:
            sys.stdout.write("  - %s\n" % item)
    if notes:
        sys.stdout.write(
            "\nManual-review notes (never changed by this script):\n")
        for item in notes:
            sys.stdout.write("  - %s\n" % item)
    sys.stdout.write(
        "\nA full copy of the root is written BEFORE any change, is "
        "never deleted by this script, and is kept private (0700):\n"
        "  backup:     %s\n"
        "Matched plugin directories are MOVED outside the root, to a "
        "quarantine directory separate from the frozen backup (never into "
        "it, so no duplicated nested paths can arise):\n"
        "  quarantine: %s\n"
        "(The .1 suffix bumps to .2, .3, ... if a name is already "
        "taken.)\n" % (backup_pred, quarantine_pred))
    sys.stdout.write(
        "\nEverything else stays untouched: agents/, skills/, other "
        "plugins and plugin names (including the non-slim "
        "oh-my-opencode), every other config key, and every project-level "
        ".opencode/ configuration.\n")

    if dry_run:
        sys.stdout.write(
            "\nDry run: nothing was written and no backup was created. To "
            "apply, run: sh scripts/purge-omo-slim-global.sh\n")
        return 0

    # Fail closed without an interactive terminal, like the installer.
    if not sys.stdin.isatty():
        sys.stdout.write(
            "\nrefusing to run: stdin is not an interactive terminal; "
            "this script fails closed so a pipe or CI job can never "
            "confirm a purge — run it from a terminal, or use --dry-run "
            "for a preview. Nothing was changed.\n")
        return 1
    try:
        answer = input("\nProceed with the purge described above? [y/N] ")
    except EOFError:
        answer = ""
    if answer.strip().lower() not in ("y", "yes"):
        sys.stdout.write(
            "Aborted at the confirmation prompt; nothing was changed.\n")
        return 1

    # Mutations start here, in this order: full-root backup first, then
    # the quarantine moves, then the config rewrite last. The backup is
    # preserved no matter what happens next.

    try:
        backup_dir = unique_dir(parent, base + ".purge-omo-slim.backup",
                                 stamp)
    except ScriptError as exc:
        sys.stdout.write("refusing to continue: %s\nNothing was changed.\n"
                         % exc)
        return 1
    sys.stdout.write("Writing the full-root backup to %s ...\n" % backup_dir)
    try:
        backup_tree(root, backup_dir)
    except (OSError, ScriptError) as exc:
        shutil.rmtree(backup_dir, ignore_errors=True)
        sys.stdout.write(
            "refusing to continue: the full-root backup could not be "
            "written (%s). Nothing was changed.\n" % exc)
        if os.path.lexists(backup_dir):
            sys.stdout.write(
                "The partial copy at %s could not be fully removed — "
                "delete it manually; it is NOT a complete backup.\n"
                % backup_dir)
        return 1
    sys.stdout.write("Backup complete.\n")

    done = []
    try:
        quarantine_dir = unique_dir(
            parent, base + ".purge-omo-slim.quarantine", stamp)
        os.mkdir(os.path.join(quarantine_dir, "plugins"), 0o700)
        for name, src in moves:
            dst = os.path.join(quarantine_dir, "plugins", name)
            os.rename(src, dst)
            done.append((name, src, dst))
    except (OSError, ScriptError) as exc:
        leftovers = rollback_moves(done)
        sys.stdout.write(
            "failed while quarantining plugin directories: %s%s. The "
            "full-root backup at %s is preserved.\n"
            % (exc, leftover_suffix(leftovers, len(done)), backup_dir))
        return 1
    if done:
        sys.stdout.write(
            "Quarantined %d plugin director%s into %s.\n"
            % (len(done), "y" if len(done) == 1 else "ies",
               os.path.join(quarantine_dir, "plugins")))

    # The config is rewritten last, and only after proving it did not
    # change since preflight read it.
    if config_changed:
        try:
            with open(config_path, "rb") as fh:
                current = fh.read()
        except OSError as exc:
            leftovers = rollback_moves(done)
            sys.stdout.write(
                "cannot re-read %s: %s%s. The full-root backup at %s is "
                "preserved.\n"
                % (config_path, exc,
                   leftover_suffix(leftovers, len(done)), backup_dir))
            return 1
        if current != config_raw:
            leftovers = rollback_moves(done)
            sys.stdout.write(
                "%s changed since it was read; refusing to rewrite it%s. "
                "The full-root backup at %s is preserved.\n"
                % (config_path, leftover_suffix(leftovers, len(done)),
                   backup_dir))
            return 1
        data = (json.dumps(new_obj, indent=2, ensure_ascii=False)
                + "\n").encode("utf-8")
        try:
            replace_config_atomic(config_path, data, config_mode, stamp)
        except (OSError, ScriptError) as exc:
            leftovers = rollback_moves(done)
            sys.stdout.write(
                "failed to rewrite %s: %s%s. The original config was not "
                "replaced; the full-root backup at %s is preserved.\n"
                % (config_path, exc,
                   leftover_suffix(leftovers, len(done)), backup_dir))
            return 1
        sys.stdout.write(
            "Global config rewritten: omo-slim references removed; every "
            "other key and value preserved (indentation is normalized to "
            "two spaces; the file keeps its name and mode).\n")

    if done:
        try:
            if os.listdir(plugins_dir) == []:
                notes.append(
                    "%s is now empty; you may remove it manually if you "
                    "want" % plugins_dir)
        except OSError:
            pass

    sys.stdout.write("\nPurge complete.\n")
    if config_changed:
        sys.stdout.write(
            "  - omo-slim references removed from the global config.\n")
    for name, src, dst in done:
        sys.stdout.write("  - %s -> %s\n" % (src, dst))
    if notes:
        sys.stdout.write("\nManual follow-ups:\n")
        for item in notes:
            sys.stdout.write("  - %s\n" % item)
    if preserved:
        sys.stdout.write(
            "\nDisable entries still active in your config (kept on "
            "purpose; see the runbook before removing them by hand):\n")
        for item in preserved:
            sys.stdout.write("  - %s\n" % item)
    sys.stdout.write(
        "\nFull-root backup (frozen copy from before any change; keep it "
        "until you are satisfied, then delete it yourself):\n  %s\n"
        % backup_dir)
    sys.stdout.write(
        "Quarantine (the moved plugin directories; delete them after "
        "verifying, or move them back to roll back):\n  %s\n"
        % quarantine_dir)
    sys.stdout.write(
        "\nVerify by re-running: sh scripts/purge-omo-slim-global.sh "
        "--dry-run (it should report nothing to do).\n")
    sys.stdout.write(
        "Then follow the runbook (%s) for the post-purge kit install "
        "commands.\n" % RUNBOOK)
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv))
    except KeyboardInterrupt:
        sys.stdout.write(
            "\npurge-omo-slim-global: interrupted — nothing was cleaned "
            "up automatically from this point; if a backup or quarantine "
            "was already created, both keep their contents and are listed "
            "above; see the rollback section of %s.\n" % RUNBOOK)
        sys.exit(130)
# purge-omo-slim-python-END
