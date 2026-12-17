#!/usr/bin/env python3
"""Remove the exact entry 'oh-my-opencode-slim@3.0.4' from the top-level
'plugin' array of the GLOBAL opencode config file
($XDG_CONFIG_HOME/opencode/opencode.jsonc, default ~/.config/opencode/opencode.jsonc)
without touching any other byte of that file.

Usage
-----
    python3 scripts/remove-omo-slim-global-plugin.py             # dry run (default): preview only
    python3 scripts/remove-omo-slim-global-plugin.py --apply     # preview, interactive confirm, write

--apply requires an interactive terminal: the confirmation is read from
/dev/tty only and never from a pipe.

The script takes no file argument and never edits anything inside this
repository; it only ever edits the global config file described above.

Behaviour
---------
* Dry run by default. The global config is not touched unless --apply is
  given AND the operator answers an interactive confirmation read
  exclusively from /dev/tty. Non-interactive --apply runs (pipes,
  heredocs, cron, closed stdin) are refused outright; there is no
  fallback and the answer is never echoed.
* Only the single array entry "oh-my-opencode-slim@3.0.4" inside the
  top-level 'plugin' array is removed, together with the one comma and
  the whitespace that separated it. Every other byte of the file --
  comments, formatting, other keys, other plugins -- is preserved exactly.
* Before writing, the WHOLE file is strictly parsed (JSON plus // and
  /* */ comments, nothing else), the removal is planned as one exact
  character span, and the edited result is re-parsed and structurally
  compared with the original. Only then is anything written.
* The preview is leak-free: it shows only the known target name, its
  position, and sizes/counts -- never other plugin names, raw file
  text, comments, environment values, or the confirmation answer.
* Following the repo precedent (scripts/purge-omo-slim-global.sh runs
  under umask 077), every file this script generates is created under a
  private umask 077: a 0600 backup holding the original bytes, and a
  same-directory temp file carrying the new content (original
  permission bits, fsync after chmod), moved into place with an atomic
  rename. Backups/temp files from earlier runs are never read,
  overwritten, or deleted.
* The script assumes nothing about the current state of the config: if
  the entry is already gone (e.g. an earlier run removed it), it says so
  and exits non-zero without writing anything.

Fail-closed refusals (the global config is left unchanged; exit code 1)
------------------------------------------------------
* the target entry is absent from the top-level 'plugin' array
  (possibly already removed by an earlier run)
* the file is missing, is not valid UTF-8, or is not parseable as JSON
  with comments (this includes trailing commas in any array or object)
* duplicate object keys anywhere in the file
* top-level 'plugin' is not an array of plain strings (e.g. nested arrays)
* the target string appears more than once, or also somewhere else in the
  file (only the single top-level 'plugin' entry may ever be removed)
* comments, or anything other than whitespace plus one comma, inside the
  region that would have to be removed
* OPENCODE_CONFIG or OPENCODE_CONFIG_CONTENT is set in the environment
  (names reported, never their values; matches internal/opencodeinstall)
* XDG_CONFIG_HOME is set but not an absolute path
* both opencode.json and opencode.jsonc exist, or only opencode.json
* any existing path component, from the filesystem root down to the
  config file (the whole HOME/XDG chain), is a symlink
* the file changes (size / mtime / inode) at any point during the run
* --apply is not attached to an interactive terminal, or the
  confirmation is declined or unreadable

Exit codes
----------
    0  change applied and verified
    1  refused / aborted / verification failed (nothing claimed success)

Note: a tiny race window remains between the final stat check and the
atomic rename; that is inherent to POSIX and closed here as far as
practical. The original permission bits are preserved on the new file;
filesystem extended attributes/ACLs are not carried over by the rename.
"""

import argparse
import datetime
import json
import os
import re
import stat
import sys
import tempfile

TARGET = "oh-my-opencode-slim@3.0.4"
PLUGIN_KEY = "plugin"
CONFIG_DIR_NAME = "opencode"
CONFIG_FILE_NAME = "opencode.jsonc"
OTHER_CONFIG_FILE_NAME = "opencode.json"

_NUMBER_RE = re.compile(r"-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?")


class Refused(Exception):
    """Fail-closed refusal: no changes are made."""


def line_of(text, offset):
    """1-based line number of a character offset."""
    return text.count("\n", 0, max(0, min(offset, len(text)))) + 1


def snapshot_of(st):
    """Identity snapshot used to detect concurrent modification."""
    return {
        "dev": st.st_dev,
        "ino": st.st_ino,
        "size": st.st_size,
        "mtime_ns": st.st_mtime_ns,
        "mode": st.st_mode,
    }


# --------------------------------------------------------------------------
# Strict JSONC parser (JSON + // and /* */ comments, nothing else) that
# records exact source spans so the edit can be byte-precise.
# --------------------------------------------------------------------------

class Node(object):
    """Parsed value with its exact source span (character offsets)."""

    __slots__ = ("kind", "start", "end", "data")

    def __init__(self, kind, start, end, data):
        self.kind = kind
        self.start = start
        self.end = end
        self.data = data


class JsoncParser(object):
    """Strict JSON parser that also accepts comments as whitespace.

    Records every string (decoded, start, end). Anything not strictly
    valid -- duplicate keys, trailing commas, invalid escapes, raw control
    characters, unterminated comments, trailing garbage -- is refused.
    """

    def __init__(self, text):
        self.text = text
        self.pos = 0
        self.strings = []  # every JSON string: (decoded, start, end)

    def _refuse(self, msg, offset=None):
        if offset is None:
            offset = self.pos
        raise Refused("%s (line %d)" % (msg, line_of(self.text, offset)))

    def _peek(self):
        if self.pos >= len(self.text):
            self._refuse("unexpected end of input")
        return self.text[self.pos]

    def _skip_ws(self):
        text, n = self.text, len(self.text)
        while self.pos < n:
            ch = text[self.pos]
            if ch in " \t\r\n":
                self.pos += 1
            elif ch == "/" and text.startswith("//", self.pos):
                nl = text.find("\n", self.pos)
                self.pos = n if nl == -1 else nl
            elif ch == "/" and text.startswith("/*", self.pos):
                end = text.find("*/", self.pos + 2)
                if end == -1:
                    self._refuse("unterminated /* comment")
                self.pos = end + 2
            else:
                return

    def parse(self):
        if self.text.startswith("\ufeff", self.pos):
            self.pos += 1  # UTF-8 BOM; preserved on output (outside any span)
        self._skip_ws()
        root = self._value()
        self._skip_ws()
        if self.pos != len(self.text):
            self._refuse("trailing content after the top-level value")
        return root

    def _value(self):
        self._skip_ws()
        ch = self._peek()
        if ch == "{":
            return self._object()
        if ch == "[":
            return self._array()
        if ch == '"':
            return self._string_node()
        if ch == "-" or ch in "0123456789":
            return self._number()
        for lit, data in (("true", True), ("false", False), ("null", None)):
            if self.text.startswith(lit, self.pos):
                start = self.pos
                self.pos += len(lit)
                return Node(lit, start, self.pos, data)
        self._refuse("unexpected character (character suppressed)")

    def _object(self):
        start = self.pos
        self.pos += 1  # '{'
        pairs = []
        seen = set()
        self._skip_ws()
        if self._peek() == "}":
            self.pos += 1
            return Node("object", start, self.pos, pairs)
        while True:
            self._skip_ws()
            if self._peek() != '"':
                self._refuse("expected an object key string")
            key_node = self._string_node()
            key = key_node.data
            if key in seen:
                self._refuse("duplicate object key (key suppressed)",
                         key_node.start)
            seen.add(key)
            self._skip_ws()
            if self._peek() != ":":
                self._refuse("expected ':' after the object key")
            self.pos += 1
            value = self._value()
            pairs.append((key, key_node, value))
            self._skip_ws()
            ch = self._peek()
            if ch == ",":
                self.pos += 1
                self._skip_ws()
                if self._peek() == "}":
                    self._refuse("trailing comma in an object")
                continue
            if ch == "}":
                self.pos += 1
                return Node("object", start, self.pos, pairs)
            self._refuse("expected ',' or '}' in an object")

    def _array(self):
        start = self.pos
        self.pos += 1  # '['
        items = []
        self._skip_ws()
        if self._peek() == "]":
            self.pos += 1
            return Node("array", start, self.pos, items)
        while True:
            items.append(self._value())
            self._skip_ws()
            ch = self._peek()
            if ch == ",":
                self.pos += 1
                self._skip_ws()
                if self._peek() == "]":
                    self._refuse("trailing comma in an array")
                continue
            if ch == "]":
                self.pos += 1
                return Node("array", start, self.pos, items)
            self._refuse("expected ',' or ']' in an array")

    def _string_node(self):
        start = self.pos
        text = self.text
        self.pos += 1  # opening quote
        while True:
            if self.pos >= len(text):
                self._refuse("unterminated string", start)
            ch = text[self.pos]
            if ch == '"':
                self.pos += 1
                break
            if ch == "\\":
                if self.pos + 1 >= len(text):
                    self._refuse("unterminated escape sequence", start)
                self.pos += 2
                continue
            if ord(ch) < 0x20:
                self._refuse("raw control character inside a string", self.pos)
            self.pos += 1
        raw = text[start:self.pos]
        try:
            decoded = json.loads(raw)
        except ValueError:
            raise Refused("invalid JSON string at line %d (details suppressed)"
                          % line_of(text, start))
        self.strings.append((decoded, start, self.pos))
        return Node("string", start, self.pos, decoded)

    def _number(self):
        match = _NUMBER_RE.match(self.text, self.pos)
        if match is None:
            self._refuse("invalid number")
        try:
            data = json.loads(match.group(0))
        except ValueError:
            self._refuse("invalid number")
        start, self.pos = match.start(), match.end()
        return Node("number", start, self.pos, data)


def plain(node):
    """Plain Python value of a parsed node (for structural comparison)."""
    if node.kind == "object":
        return dict((key, plain(value)) for (key, _key_node, value) in node.data)
    if node.kind == "array":
        return [plain(item) for item in node.data]
    if node.kind in ("string", "number"):
        return node.data
    if node.kind == "true":
        return True
    if node.kind == "false":
        return False
    if node.kind == "null":
        return None
    raise AssertionError("unknown node kind %r" % node.kind)


def analyze(text):
    """Strictly parse the whole file and locate the top-level 'plugin'.

    Returns (root_node, plugin_pair_or_None, all_strings). plugin_pair is
    (key_node, value_node) for the single top-level 'plugin' key.
    """
    parser = JsoncParser(text)
    root = parser.parse()
    if root.kind != "object":
        raise Refused("the top-level JSON value is not an object")
    plugin_pair = None
    for key, key_node, value in root.data:
        if key == PLUGIN_KEY:
            plugin_pair = (key_node, value)
            break
    if plugin_pair is not None:
        value = plugin_pair[1]
        if value.kind != "array":
            raise Refused("the top-level 'plugin' value is not an array (line %d)"
                          % line_of(text, value.start))
        for item in value.data:
            if item.kind != "string":
                raise Refused("the top-level 'plugin' array contains a non-string "
                              "entry (nested array/object) at line %d; refusing"
                              % line_of(text, item.start))
    return root, plugin_pair, parser.strings


def require_clean_gap(text, start, end, what):
    """The removed separator region may only hold whitespace and one comma."""
    commas = 0
    for i in range(start, end):
        ch = text[i]
        if ch == ",":
            commas += 1
        elif ch not in " \t\r\n":
            raise Refused("a comment or non-whitespace character (content "
                          "suppressed) at line %d lies inside the region that "
                          "would be removed (%s); refusing"
                          % (line_of(text, i), what))
    if commas != 1:
        raise Refused("expected exactly one comma in the %s, found %d; refusing"
                      % (what, commas))


def removal_span(text, elements, idx):
    """Exact span to delete so exactly one entry and one comma disappear.

    First/middle entry: the entry plus the comma and whitespace after it.
    Last entry: the comma and whitespace before it plus the entry.
    Only entry: just the entry (the array becomes empty, whitespace and
    comments inside the brackets are preserved).
    """
    elem = elements[idx]
    if len(elements) == 1:
        return elem.start, elem.end
    if idx < len(elements) - 1:
        nxt = elements[idx + 1]
        require_clean_gap(text, elem.end, nxt.start, "separator region after the entry")
        return elem.start, nxt.start
    prv = elements[idx - 1]
    require_clean_gap(text, prv.end, elem.start, "separator region before the entry")
    return prv.end, elem.end


def plan(text, plugin_pair, strings):
    """Plan the removal; refuse anything ambiguous. Never returns None."""
    occurrences = [(s, e) for (decoded, s, e) in strings if decoded == TARGET]
    if plugin_pair is None:
        if occurrences:
            locs = ", ".join("line %d" % line_of(text, s) for (s, _e) in occurrences)
            raise Refused("the target entry exists in the file (line(s) %s) but "
                          "there is no top-level 'plugin' key; this script only "
                          "edits a top-level 'plugin' array - refusing" % locs)
        raise Refused("the target entry %r is not present: the file has no "
                      "top-level 'plugin' key. Nothing was written; the entry "
                      "may already have been removed by an earlier run." % TARGET)
    arr = plugin_pair[1]
    elem_spans = set((item.start, item.end) for item in arr.data)
    in_array = [(s, e) for (s, e) in occurrences if (s, e) in elem_spans]
    elsewhere = [(s, e) for (s, e) in occurrences if (s, e) not in elem_spans]
    if elsewhere:
        locs = ", ".join("line %d" % line_of(text, s) for (s, _e) in elsewhere)
        if in_array:
            raise Refused("the target entry appears in the top-level 'plugin' "
                          "array but also elsewhere in the file (line(s) %s); "
                          "ambiguous - refusing" % locs)
        raise Refused("the target entry appears in the file but only outside "
                      "the top-level 'plugin' array (line(s) %s); this script "
                      "refuses to edit anything else" % locs)
    if not in_array:
        raise Refused("the target entry %r is not present in the top-level "
                      "'plugin' array (%d entries remain). Nothing was "
                      "written; it may already have been removed by an "
                      "earlier run." % (TARGET, len(arr.data)))
    if len(in_array) > 1:
        raise Refused("the target entry appears %d times inside the top-level "
                      "'plugin' array; dedupe manually and re-run - refusing"
                      % len(in_array))
    idx = next(i for (i, item) in enumerate(arr.data)
               if (item.start, item.end) == in_array[0])
    a, b = removal_span(text, arr.data, idx)
    return a, b, idx, arr


def verify_edit(old_root, new_root):
    """Structurally confirm the splice: identical top-level key set, the
    'plugin' array lost exactly the target entry, every other top-level
    value equal.

    Byte preservation outside the deleted span is a property of the
    textual splice itself (only that span is removed); this check
    verifies semantics, not bytes.
    """
    if new_root.kind != "object":
        raise Refused("internal error: the edited text lost its top-level object")
    old_map = dict((key, value) for (key, _kn, value) in old_root.data)
    new_map = dict((key, value) for (key, _kn, value) in new_root.data)
    if set(old_map) != set(new_map):
        raise Refused("internal error: the top-level key set would change")
    for key, old_val in old_map.items():
        new_val = new_map[key]
        if key == PLUGIN_KEY:
            if new_val.kind != "array":
                raise Refused("internal error: 'plugin' would stop being an array")
            expected = [x for x in (plain(i) for i in old_val.data) if x != TARGET]
            actual = [plain(i) for i in new_val.data]
            if actual != expected:
                raise Refused("internal error: 'plugin' array contents mismatch "
                              "after the edit")
        elif plain(new_val) != plain(old_val):
            raise Refused("internal error: the top-level key %r would change" % key)


def print_preview(text, arr, a, b, idx):
    """Leak-free preview.

    Prints only the known target constant, its position, and sizes/counts.
    Never other plugin names, raw file text, or comments: the config may
    hold private material and this output may be shared.
    """
    elements = arr.data
    print("\nplanned change (no config content is shown):")
    print("  top-level 'plugin' entries       : %d" % len(elements))
    print("  target %r is entry %d of %d (line %d)"
          % (TARGET, idx + 1, len(elements), line_of(text, a)))
    print("  bytes to remove                  : %d"
          % len(text[a:b].encode("utf-8")))
    print("  removal span (character offsets) : %d..%d" % (a, b))
    print("  entries remaining after removal  : %d" % (len(elements) - 1))


# --------------------------------------------------------------------------
# Locating and guarding the global config file.
# --------------------------------------------------------------------------

def reject_dotdot(value, what):
    """Refuse paths whose meaning could change across symlinks."""
    if ".." in value.split(os.sep):
        raise Refused("%s contains a '..' component, so its meaning depends "
                      "on symlink resolution - refusing (value suppressed)"
                      % what)


def require_no_symlink_ancestors(path):
    """Refuse if any EXISTING path component, from the filesystem root
    down to `path` inclusive, is a symbolic link (the full HOME/XDG chain).

    The walk stops at the first missing component; existence and type of
    the deeper components are checked (fail closed) by the caller.
    """
    current = os.sep
    for part in os.path.normpath(os.path.abspath(path)).split(os.sep)[1:]:
        current = os.path.join(current, part)
        try:
            st = os.lstat(current)
        except FileNotFoundError:
            return
        except OSError as exc:
            raise Refused("cannot inspect the path component %s (%s); "
                          "refusing" % (current, exc))
        if stat.S_ISLNK(st.st_mode):
            raise Refused("the path component %s is a symbolic link; refusing "
                          "to operate through symlinks" % current)


def require_real(path, what):
    """lstat a path component; refuse if it is a symlink; return the stat."""
    try:
        st = os.lstat(path)
    except FileNotFoundError:
        raise Refused("%s does not exist: %s" % (what, path))
    except OSError as exc:
        raise Refused("cannot inspect the %s (%s): %s" % (what, path, exc))
    if stat.S_ISLNK(st.st_mode):
        raise Refused("%s is a symbolic link; refusing to operate through "
                      "symlinks: %s" % (what, path))
    return st


def resolve_config_path():
    # Matches internal/opencodeinstall/config.go CheckEnvironment:
    # OPENCODE_CONFIG and OPENCODE_CONFIG_CONTENT redirect opencode away
    # from the global config file. Names are reported, never their values.
    for var in ("OPENCODE_CONFIG", "OPENCODE_CONFIG_CONTENT"):
        if os.environ.get(var):
            raise Refused("%s is set in the environment; opencode reads its "
                          "configuration from there instead of the global "
                          "config file this script manages, so editing that "
                          "file is refused. Unset the variable and re-run if "
                          "this is intended." % var)
    xdg = os.environ.get("XDG_CONFIG_HOME", "")
    if xdg:
        if not os.path.isabs(xdg):
            raise Refused("XDG_CONFIG_HOME is set but not an absolute path "
                          "(value suppressed); refusing to guess")
        reject_dotdot(xdg, "XDG_CONFIG_HOME")
        root = xdg
    else:
        home = os.environ.get("HOME", "")
        if not home:
            raise Refused("neither XDG_CONFIG_HOME nor HOME is set; cannot "
                          "locate the config directory")
        if not os.path.isabs(home):
            raise Refused("HOME is set but not an absolute path "
                          "(value suppressed); refusing to guess")
        reject_dotdot(home, "HOME")
        root = os.path.join(home, ".config")
    root_st = require_real(root, "config root")
    if not stat.S_ISDIR(root_st.st_mode):
        raise Refused("the config root is not a directory: %s" % root)
    cfg_dir = os.path.join(root, CONFIG_DIR_NAME)
    dir_st = require_real(cfg_dir, "opencode config directory")
    if not stat.S_ISDIR(dir_st.st_mode):
        raise Refused("the opencode config directory is not a directory: %s" % cfg_dir)
    json_path = os.path.join(cfg_dir, OTHER_CONFIG_FILE_NAME)
    jsonc_path = os.path.join(cfg_dir, CONFIG_FILE_NAME)
    require_no_symlink_ancestors(jsonc_path)
    json_present = os.path.lexists(json_path)
    try:
        jsonc_st = os.lstat(jsonc_path)
    except FileNotFoundError:
        if json_present:
            raise Refused("only %s exists; this script only edits "
                          "opencode.jsonc - refusing" % json_path)
        raise Refused("no global opencode config found at %s" % jsonc_path)
    except OSError as exc:
        raise Refused("cannot inspect the config file (%s): %s" % (jsonc_path, exc))
    if stat.S_ISLNK(jsonc_st.st_mode):
        raise Refused("the opencode config file is a symbolic link; refusing: %s" % jsonc_path)
    if json_present:
        raise Refused("both %s and %s exist; it is ambiguous which one "
                      "opencode uses - refusing" % (json_path, jsonc_path))
    if not stat.S_ISREG(jsonc_st.st_mode):
        raise Refused("the config file is not a regular file: %s" % jsonc_path)
    return jsonc_path


def read_file_snapshot(path):
    """Open without following symlinks, read all bytes, return (bytes, stat-snapshot)."""
    flags = os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0)
    try:
        fd = os.open(path, flags)
    except OSError as exc:
        raise Refused("cannot open the config file (%s): %s" % (path, exc))
    try:
        st = os.fstat(fd)
        if not stat.S_ISREG(st.st_mode):
            raise Refused("the config file is not a regular file")
        chunks = []
        while True:
            chunk = os.read(fd, 1024 * 1024)
            if not chunk:
                break
            chunks.append(chunk)
        data = b"".join(chunks)
        if len(data) != st.st_size:
            raise Refused("the file changed while it was being read; aborting")
        return data, snapshot_of(st)
    finally:
        os.close(fd)


def verify_unchanged(path, snap):
    """Refuse to continue if the file no longer matches the snapshot."""
    try:
        st = os.lstat(path)
    except OSError as exc:
        raise Refused("cannot stat %s (%s); aborting" % (path, exc))
    if stat.S_ISLNK(st.st_mode):
        raise Refused("%s became a symbolic link during the run; aborting" % path)
    if snapshot_of(st) != snap:
        raise Refused("%s changed during the run (size/mtime/inode mismatch); "
                      "aborting" % path)


def decode_utf8(data):
    try:
        return data.decode("utf-8")
    except UnicodeDecodeError as exc:
        raise Refused("the config file is not valid UTF-8 (%s); refusing" % exc)


# --------------------------------------------------------------------------
# Interactive confirmation (/dev/tty only; non-interactive runs refuse).
# --------------------------------------------------------------------------

def confirm(path):
    """Interactive confirmation, read exclusively from /dev/tty.

    Two separate RAW descriptors are opened on /dev/tty: one write-only
    for the prompt, one read-only for the answer. /dev/tty must never be
    opened through Python's read+write buffered interface: a character
    device is not seekable, and a read+write buffered stream requires a
    seekable file -- open("/dev/tty", "r+") fails with "File or stream
    is not seekable" (io.UnsupportedOperation, an OSError subclass),
    which is exactly the refusal this function used to raise even on a
    fully interactive terminal. Raw os descriptors carry no wrapper at
    all, so nothing here ever seeks.

    Opening /dev/tty at all requires a controlling terminal, and both
    descriptors are verified to be teletypes; that is the interactivity
    requirement. There is deliberately no stdin fallback: a piped or
    otherwise non-interactive --apply must fail closed instead of being
    answerable by a pipe. The prompt is written to the tty itself
    (visible even when stdout is redirected) and the answer is never
    echoed back by this script.
    """
    prompt = ("\nApply the change to %s? A private backup will be kept in "
              "the same directory.\nType 'yes' (or 'y') to continue: " % path)
    out_fd = None
    in_fd = None
    try:
        try:
            out_fd = os.open("/dev/tty", os.O_WRONLY)
            in_fd = os.open("/dev/tty", os.O_RDONLY)
        except OSError as exc:
            raise Refused("cannot ask for confirmation: /dev/tty could not "
                          "be opened (%s). An interactive controlling "
                          "terminal is required; run --apply from an "
                          "interactive terminal. The global config file "
                          "was not modified" % exc)
        if not (os.isatty(in_fd) and os.isatty(out_fd)):
            raise Refused("/dev/tty does not describe an interactive "
                          "terminal; refusing. The global config file was "
                          "not modified")
        # ValueError is caught alongside OSError so that even a prompt
        # encoding failure refuses cleanly instead of tracebacking (in
        # practice os.fsencode cannot fail: it round-trips any path).
        try:
            data = os.fsencode(prompt)
            view = memoryview(data)
            off = 0
            while off < len(data):
                off += os.write(out_fd, view[off:])
            answer = b""
            while b"\n" not in answer:
                chunk = os.read(in_fd, 256)
                if not chunk:
                    break
                answer += chunk
        except (OSError, ValueError) as exc:
            raise Refused("failed to write the confirmation prompt to "
                          "/dev/tty or to read the answer from it (%s); "
                          "the global config file was not modified" % exc)
    finally:
        # Both descriptors are closed on every path: success, Refused, or
        # an unexpected exception propagating out of this function.
        for fd in (in_fd, out_fd):
            if fd is not None:
                try:
                    os.close(fd)
                except OSError:
                    pass
    if not answer:
        raise Refused("no confirmation was read (EOF on /dev/tty); the global "
                      "config file was not modified. Run --apply from an "
                      "interactive terminal")
    # 'replace' keeps answer bytes from ever raising here; anything that
    # is not exactly 'y'/'yes' after strip+lower is a refusal (fail closed).
    line = answer.decode("utf-8", "replace")
    if line.strip().lower() not in ("y", "yes"):
        raise Refused("confirmation declined; the global config file was "
                      "not modified")


# --------------------------------------------------------------------------
# Writing: private unique backup, atomic same-directory rename, mode kept.
# Existing backups/temp files from earlier runs are never touched.
# --------------------------------------------------------------------------

class PrivateUmask(object):
    """Temporarily enforce a private umask (077) around file creation.

    Repo precedent: scripts/purge-omo-slim-global.sh runs entirely under
    umask 077. mkstemp's own 0600 stays authoritative; the umask guards
    every other creation path while this script generates files.
    """

    def __init__(self):
        self._previous = None

    def __enter__(self):
        self._previous = os.umask(0o077)
        return self

    def __exit__(self, exc_type, exc, traceback):
        os.umask(self._previous)
        return False


def write_private_file(dir_path, prefix, data, mode):
    """Create a unique private file in dir_path, write data, chmod, fsync.

    Creation happens under umask 077; the fsync runs after the chmod so
    the permission change is durable together with the data.
    """
    with PrivateUmask():
        try:
            fd, tmp_path = tempfile.mkstemp(dir=dir_path, prefix=prefix)
        except OSError as exc:
            raise Refused("cannot create a file in %s (%s); the global "
                          "config file was not modified" % (dir_path, exc))
        try:
            view = memoryview(data)
            off = 0
            while off < len(data):
                off += os.write(fd, view[off:])
            os.fchmod(fd, mode)
            os.fsync(fd)
        except OSError as exc:
            try:
                os.close(fd)
            except OSError:
                pass
            try:
                os.unlink(tmp_path)
            except OSError:
                pass
            raise Refused("failed writing %s (%s); the global config file "
                          "was not modified" % (tmp_path, exc))
        os.close(fd)
        return tmp_path


def fsync_dir(dir_path):
    """Best-effort durability of the rename; never a failure condition."""
    try:
        fd = os.open(dir_path, os.O_RDONLY)
    except OSError:
        return
    try:
        os.fsync(fd)
    except OSError:
        pass
    finally:
        os.close(fd)


def safe_write(path, dir_path, old_bytes, new_bytes, snap):
    """Backup the original, then atomically move the new content into place.

    Only the temp file created by THIS run may ever be unlinked. Backups
    are always kept once created and their path is reported. The original
    file is never modified in place; any failure leaves it untouched.
    """
    stamp = datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    backup_path = None
    try:
        backup_path = write_private_file(
            dir_path, CONFIG_FILE_NAME + ".bak-" + stamp + "-", old_bytes, 0o600)
        temp_path = write_private_file(
            dir_path, "." + CONFIG_FILE_NAME + ".new-",
            new_bytes, stat.S_IMODE(snap["mode"]))
        try:
            verify_unchanged(path, snap)
            os.replace(temp_path, path)
        except BaseException:
            try:
                os.unlink(temp_path)
            except OSError:
                pass
            raise
    except BaseException as exc:
        if backup_path is None:
            raise
        if isinstance(exc, Refused):
            raise Refused("%s; the global config file was NOT modified; a "
                          "backup made by this run is at %s (kept)"
                          % (exc, backup_path))
        raise Refused("write failed (%s: %s); the global config file was NOT "
                      "modified; a backup made by this run is at %s (kept)"
                      % (type(exc).__name__, exc, backup_path))
    fsync_dir(dir_path)
    return backup_path


def post_verify(path, expected_plugins):
    """Re-read the written file and confirm the on-disk result."""
    data, _snap = read_file_snapshot(path)
    text = decode_utf8(data)
    _root, plugin_pair, _strings = analyze(text)
    if plugin_pair is None:
        raise Refused("the top-level 'plugin' key is missing from the written file")
    actual = [plain(item) for item in plugin_pair[1].data]
    if actual != expected_plugins:
        raise Refused("the written 'plugin' array does not match the plan")


# --------------------------------------------------------------------------
# Entry point.
# --------------------------------------------------------------------------

def parse_args(argv):
    parser = argparse.ArgumentParser(
        prog="remove-omo-slim-global-plugin.py",
        description="Safely remove the exact entry 'oh-my-opencode-slim@3.0.4' "
                    "from the top-level 'plugin' array of the global opencode "
                    "config (~/.config/opencode/opencode.jsonc), preserving "
                    "every other byte. Dry run by default.",
        epilog="examples:\n"
               "  python3 scripts/remove-omo-slim-global-plugin.py          "
               "# preview only, nothing written\n"
               "  python3 scripts/remove-omo-slim-global-plugin.py --apply  "
               "# preview, interactive confirmation, then write\n",
        formatter_class=argparse.RawDescriptionHelpFormatter,
    )
    parser.add_argument(
        "--apply", action="store_true",
        help="write the change after an interactive /dev/tty confirmation; "
             "requires a controlling terminal (default: dry-run preview "
             "only)")
    return parser.parse_args(argv)


def main(argv=None):
    args = parse_args(argv)
    print("remove-omo-slim-global-plugin")
    print("target entry : %r" % TARGET)
    print("mode         : %s"
          % ("APPLY (interactive confirmation required)" if args.apply
             else "dry run (the global config will not be touched)"))
    applied = False     # True once the config file has been replaced
    backup_path = None  # set once a backup has been created in this run
    try:
        path = resolve_config_path()
        old_bytes, snap = read_file_snapshot(path)
        verify_unchanged(path, snap)
        print("config file  : %s (%d bytes, mode %s)"
              % (path, len(old_bytes), oct(stat.S_IMODE(snap["mode"]))))
        text = decode_utf8(old_bytes)
        root, plugin_pair, strings = analyze(text)
        a, b, idx, arr = plan(text, plugin_pair, strings)
        print_preview(text, arr, a, b, idx)
        new_text = text[:a] + text[b:]
        new_root = JsoncParser(new_text).parse()
        verify_edit(root, new_root)
        expected_plugins = [x for x in (plain(i) for i in arr.data) if x != TARGET]
        print("\nverified: the planned result still parses strictly, the "
              "'plugin' array loses exactly the target entry, and every "
              "other top-level value is structurally identical. Bytes "
              "outside the removed span are untouched by construction of "
              "the splice.")
        if not args.apply:
            print("\nDry run: the global config was not touched.")
            print("To apply, re-run from an interactive terminal with:")
            print("    python3 scripts/remove-omo-slim-global-plugin.py --apply")
            return 0
        confirm(path)
        backup_path = safe_write(path, os.path.dirname(path),
                                 old_bytes, new_text.encode("utf-8"), snap)
        applied = True
        try:
            post_verify(path, expected_plugins)
        except Refused as exc:
            print("ERROR: the config file WAS modified, but post-write "
                  "verification failed: %s" % exc, file=sys.stderr)
            print("Backup of the pre-change file: %s" % backup_path,
                  file=sys.stderr)
            print("Restore it with:  cp '%s' '%s'" % (backup_path, path),
                  file=sys.stderr)
            return 1
        print("\nDone. The entry was removed; bytes outside the removed span "
              "are untouched (by construction of the splice).")
        print("Backup of the pre-change file: %s" % backup_path)
        print("If anything looks wrong, restore with:")
        print("    cp '%s' '%s'" % (backup_path, path))
        return 0
    except Refused as exc:
        if applied:
            # Never claim the config is unchanged once it has been replaced.
            print("ERROR after the config was modified: %s" % exc,
                  file=sys.stderr)
            if backup_path:
                print("Backup of the pre-change file: %s" % backup_path,
                      file=sys.stderr)
                print("Restore it with:  cp '%s' '%s'" % (backup_path, path),
                      file=sys.stderr)
        else:
            print("REFUSED: %s" % exc, file=sys.stderr)
            print("The global config file was not modified. (A backup made "
                  "by this run, if any, is kept; its path appears in the "
                  "message above.)", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        if applied:
            print("\nInterrupted AFTER the config was modified; verify the "
                  "result or restore the backup: %s" % backup_path,
                  file=sys.stderr)
        else:
            print("\nInterrupted. The global config file was not modified in "
                  "place; only files created by this run may remain (any "
                  "backup made is reported above or kept in the config "
                  "directory).", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
