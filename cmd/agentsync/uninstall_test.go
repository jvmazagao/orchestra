package main

// Unit tests for the uninstall command surfaces: usage contracts, the
// read-only dry run, the fail-closed no-terminal refusal, the confirm
// seam's cancel and apply paths, the no-manifest attribution refusal,
// and the clean no-ops. Every test materializes its whole world under
// a temporary tree and points HOME / XDG_CONFIG_HOME at it, so no real
// user state is ever read or written.

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"agentkit/internal/installmanifest"
)

// realTempT returns the test temporary directory with symlinks
// resolved, so every chain check below it sees real directories
// (macOS hands t.TempDir() a path under /var, itself a symlink).
func realTempT(t *testing.T) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolving the temporary root: %v", err)
	}
	return real
}

// uninstallStateT materializes an installed harness state under root:
// one regular agent file per fixed ID and a strict-decoding manifest
// recording every one of them, in fixed order, with hashes of the exact
// bytes on disk.
func uninstallStateT(t *testing.T, root, harness string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &installmanifest.Manifest{Schema: installmanifest.Schema, Harness: harness}
	for _, id := range installmanifest.FixedAgentIDs {
		data := []byte("---\nname: " + id + "\nmodel: provider/m-" + id + "\n---\n\nmanaged agent body\n")
		if err := os.WriteFile(filepath.Join(root, "agents", id+".md"), data, 0o644); err != nil {
			t.Fatal(err)
		}
		m.Agents = append(m.Agents, installmanifest.Record(id, installmanifest.AgentRelPath(id), data))
	}
	enc, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(installmanifest.Dir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installmanifest.Path(root), enc, 0o644); err != nil {
		t.Fatal(err)
	}
}

// cmdTree lists every path under root, slash-relative, so tests can
// assert a command changed nothing.
func cmdTree(t *testing.T, root string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	return paths
}

// TestRunUninstallUsageErrors pins the usage contract: exactly one
// known target, --global required for the harness targets, no extra
// positional arguments — every violation is exit 2 before any
// home-directory, manifest, or filesystem work.
func TestRunUninstallUsageErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"no target", nil},
		{"unknown target", []string{"bogus", "--dry-run"}},
		{"opencode without --global", []string{"opencode", "--dry-run"}},
		{"claude without --global", []string{"claude", "--dry-run"}},
		{"opencode with an unexpected argument", []string{"opencode", "--global", "extra"}},
		{"claude with an unexpected argument", []string{"claude", "--global", "extra"}},
		{"cli with an unexpected argument", []string{"cli", "extra"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if code := runUninstall(tc.args); code != 2 {
				t.Fatalf("runUninstall(%v) = %d, want usage exit 2", tc.args, code)
			}
		})
	}
}

// TestUninstallOpencodeDryRunWritesNothing pins the dry run over a
// fully attributed OpenCode state: the plan prints, exit 0, and the
// tree is byte-for-byte unchanged — no terminal is asked for.
func TestUninstallOpencodeDryRunWritesNothing(t *testing.T) {
	xdg := realTempT(t)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	root := filepath.Join(xdg, "opencode")
	uninstallStateT(t, root, installmanifest.HarnessOpencode)
	before := cmdTree(t, xdg)

	if code := runUninstall([]string{"opencode", "--global", "--dry-run"}); code != 0 {
		t.Fatalf("dry run code = %d, want 0", code)
	}
	if after := cmdTree(t, xdg); !reflect.DeepEqual(before, after) {
		t.Errorf("the dry run changed the tree:\nbefore=%v\nafter=%v", before, after)
	}
}

// TestUninstallClaudeDryRunWritesNothing is the Claude Code twin of the
// OpenCode dry-run test: the user-level root under HOME, exit 0, and
// nothing written.
func TestUninstallClaudeDryRunWritesNothing(t *testing.T) {
	home := realTempT(t)
	t.Setenv("HOME", home)
	root := filepath.Join(home, ".claude")
	uninstallStateT(t, root, installmanifest.HarnessClaude)
	before := cmdTree(t, home)

	if code := runUninstall([]string{"claude", "--global", "--dry-run"}); code != 0 {
		t.Fatalf("dry run code = %d, want 0", code)
	}
	if after := cmdTree(t, home); !reflect.DeepEqual(before, after) {
		t.Errorf("the dry run changed the tree:\nbefore=%v\nafter=%v", before, after)
	}
}

// TestUninstallRealRunWithoutTTYFailsClosed pins the terminal contract:
// a real uninstall needs a human confirmation, and without an
// interactive terminal it never asks — the run fails closed with exit 1
// and nothing written. (go test runs the binary over pipes, so stdout
// is not a character device here.)
func TestUninstallRealRunWithoutTTYFailsClosed(t *testing.T) {
	xdg := realTempT(t)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	root := filepath.Join(xdg, "opencode")
	uninstallStateT(t, root, installmanifest.HarnessOpencode)
	before := cmdTree(t, xdg)

	if code := runUninstall([]string{"opencode", "--global"}); code != 1 {
		t.Fatalf("a real run without an interactive terminal = %d, want fail-closed exit 1", code)
	}
	if after := cmdTree(t, xdg); !reflect.DeepEqual(before, after) {
		t.Errorf("the fail-closed run changed the tree:\nbefore=%v\nafter=%v", before, after)
	}
}

// TestUninstallConfirmCancelWritesNothing drives the confirm seam
// directly: a declined confirmation is a clean cancellation — exit 0,
// nothing written.
func TestUninstallConfirmCancelWritesNothing(t *testing.T) {
	xdg := realTempT(t)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	root := filepath.Join(xdg, "opencode")
	uninstallStateT(t, root, installmanifest.HarnessOpencode)
	before := cmdTree(t, xdg)

	code := uninstallHarness("opencode", false, func(string) (bool, error) { return false, nil })
	if code != 0 {
		t.Fatalf("a declined confirm = %d, want cancellation exit 0", code)
	}
	if after := cmdTree(t, xdg); !reflect.DeepEqual(before, after) {
		t.Errorf("the cancelled run changed the tree:\nbefore=%v\nafter=%v", before, after)
	}
}

// TestUninstallConfirmApplyMovesFiles drives an accepted confirm
// through the shared harness handler: every recorded agent file MOVES
// into exactly one unique backup directory, survives byte-identical,
// and lands beside the run's metadata sidecar; the manifest drops the
// moved records; the agents directory itself is never removed.
func TestUninstallConfirmApplyMovesFiles(t *testing.T) {
	xdg := realTempT(t)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	root := filepath.Join(xdg, "opencode")
	uninstallStateT(t, root, installmanifest.HarnessOpencode)
	originals := map[string][]byte{}
	for _, id := range installmanifest.FixedAgentIDs {
		data, err := os.ReadFile(filepath.Join(root, "agents", id+".md"))
		if err != nil {
			t.Fatal(err)
		}
		originals[id] = data
	}

	code := uninstallHarness("opencode", false, func(string) (bool, error) { return true, nil })
	if code != 0 {
		t.Fatalf("an accepted confirm = %d, want 0", code)
	}

	for _, id := range installmanifest.FixedAgentIDs {
		if _, err := os.Lstat(filepath.Join(root, "agents", id+".md")); !os.IsNotExist(err) {
			t.Errorf("agent %s's file was not moved (lstat: %v)", id, err)
		}
	}
	backupBase := installmanifest.BackupsDir(root)
	entries, err := os.ReadDir(backupBase)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("the backup base holds %v (err=%v), want exactly one run directory", entries, err)
	}
	backupDir := filepath.Join(backupBase, entries[0].Name())
	for _, id := range installmanifest.FixedAgentIDs {
		data, err := os.ReadFile(filepath.Join(backupDir, id+".md"))
		if err != nil || !bytes.Equal(data, originals[id]) {
			t.Errorf("agent %s did not survive the move byte-identically: err=%v", id, err)
		}
	}
	if _, err := os.Stat(filepath.Join(backupDir, "uninstall-record.json")); err != nil {
		t.Errorf("the run's metadata sidecar is missing: %v", err)
	}
	m, _, err := installmanifest.Load(root)
	if err != nil {
		t.Fatalf("reloading the manifest after the move: %v", err)
	}
	if m == nil || len(m.Agents) != 0 {
		t.Errorf("the manifest still records moved agents: %v", m)
	}
	if info, err := os.Lstat(filepath.Join(root, "agents")); err != nil || !info.IsDir() {
		t.Errorf("the agents directory did not survive the move (lstat: %v)", err)
	}
}

// TestUninstallWithoutManifestRefuses pins the attribution rule: fixed
// agent files with no install manifest cannot be recognized as
// kit-written, so the run refuses — even as a dry run — and nothing is
// touched.
func TestUninstallWithoutManifestRefuses(t *testing.T) {
	xdg := realTempT(t)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	root := filepath.Join(xdg, "opencode")
	if err := os.MkdirAll(filepath.Join(root, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range installmanifest.FixedAgentIDs {
		if err := os.WriteFile(filepath.Join(root, "agents", id+".md"), []byte("unattributed body "+id+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := cmdTree(t, xdg)

	if code := runUninstall([]string{"opencode", "--global", "--dry-run"}); code != 1 {
		t.Fatalf("an unattributable state = %d, want refusal exit 1", code)
	}
	if after := cmdTree(t, xdg); !reflect.DeepEqual(before, after) {
		t.Errorf("the refused run changed the tree:\nbefore=%v\nafter=%v", before, after)
	}
}

// TestUninstallModifiedAgentRefusesEvenDryRun pins the CLI surface of
// the drift contract: a recorded agent file edited after its install
// blocks the whole scope — a dry run refuses with exit 1 instead of
// printing a plan, a real run refuses before any confirmation is
// asked, and both leave the tree byte-for-byte identical.
func TestUninstallModifiedAgentRefusesEvenDryRun(t *testing.T) {
	xdg := realTempT(t)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	root := filepath.Join(xdg, "opencode")
	uninstallStateT(t, root, installmanifest.HarnessOpencode)
	modified := filepath.Join(root, "agents", "ranger.md")
	if err := os.WriteFile(modified, []byte("hand-edited ranger body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := cmdTree(t, xdg)

	if code := runUninstall([]string{"opencode", "--global", "--dry-run"}); code != 1 {
		t.Fatalf("a drifted agent over a dry run = %d, want refusal exit 1", code)
	}
	if after := cmdTree(t, xdg); !reflect.DeepEqual(before, after) {
		t.Errorf("the refused dry run changed the tree:\nbefore=%v\nafter=%v", before, after)
	}

	// A real run never even asks for its terminal confirmation: the
	// refusal comes first, so no TTY is needed to prove it.
	if code := runUninstall([]string{"opencode", "--global"}); code != 1 {
		t.Fatalf("a drifted agent over a real run = %d, want refusal exit 1", code)
	}
	if after := cmdTree(t, xdg); !reflect.DeepEqual(before, after) {
		t.Errorf("the refused real run changed the tree:\nbefore=%v\nafter=%v", before, after)
	}
}

// TestUninstallOverAbsentRootIsNoop pins the clean no-op: nothing was
// ever installed here, so a REAL run — no terminal needed — reports
// nothing to uninstall, exit 0, and creates nothing.
func TestUninstallOverAbsentRootIsNoop(t *testing.T) {
	xdg := realTempT(t)
	t.Setenv("XDG_CONFIG_HOME", xdg)

	if code := runUninstall([]string{"opencode", "--global"}); code != 0 {
		t.Fatalf("an absent root = %d, want no-op exit 0", code)
	}
	if got := cmdTree(t, xdg); len(got) != 0 {
		t.Errorf("the no-op created paths: %v", got)
	}
}

// TestUninstallCLINoLinkIsNoop pins the command-link no-op: with no
// ~/.local/bin/orchestra at all, the run reports nothing to uninstall
// and writes nothing — before any confirmation is asked.
func TestUninstallCLINoLinkIsNoop(t *testing.T) {
	home := realTempT(t)
	t.Setenv("HOME", home)

	if code := runUninstall([]string{"cli"}); code != 0 {
		t.Fatalf("cli without a command link = %d, want no-op exit 0", code)
	}
	if got := cmdTree(t, home); len(got) != 0 {
		t.Errorf("the no-op created paths: %v", got)
	}
}
