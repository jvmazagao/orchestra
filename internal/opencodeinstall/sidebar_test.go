package opencodeinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtureSidebarNew = "// sidebar plugin fixture MARKER-SIDEBAR-NEW\n"

const fixtureSidebarOld = "// sidebar plugin fixture MARKER-SIDEBAR-OLD\n"

func writeSidebarKit(t *testing.T, content string) string {
	t.Helper()
	kit := t.TempDir()
	writeFileT(t, filepath.Join(kit, "plugins", SidebarPluginID, "tui.tsx"), content, 0o644)
	return kit
}

func sidebarTargetOf(globalRoot string) string {
	return filepath.Join(globalRoot, "plugins", SidebarPluginID, "tui.tsx")
}

func sidebarPluginDirOf(globalRoot string) string {
	return filepath.Join(globalRoot, "plugins", SidebarPluginID)
}

func sidebarBackupOf(globalRoot string) string {
	return fmt.Sprintf("%s.agentsync.backup.%s.%d", filepath.Join(globalRoot, "plugins", SidebarPluginID+".tui.tsx"), fixtureStamp, 1)
}

func runSidebar(t *testing.T, kitRoot, globalRoot string, dryRun bool, hook func(string) error) (*SidebarResult, error) {
	t.Helper()
	return RunSidebarInstall(SidebarOptions{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		DryRun:     dryRun,
		Now:        fixedClock,
		Hook:       hook,
	})
}

func readTarget(t *testing.T, path string) (string, os.FileMode) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	return string(data), info.Mode().Perm()
}

func TestSidebarInstallCreatesFreshTarget(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	base := t.TempDir()
	globalRoot := filepath.Join(base, "xdg", "opencode")

	res, err := runSidebar(t, kit, globalRoot, false, nil)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if res.Plan.Action != SidebarCreate {
		t.Errorf("action = %v, want SidebarCreate", res.Plan.Action)
	}
	if res.BackupPath != "" {
		t.Errorf("backup path = %q, want empty on create", res.BackupPath)
	}
	target := sidebarTargetOf(globalRoot)
	content, mode := readTarget(t, target)
	if content != fixtureSidebarNew {
		t.Errorf("target content = %q, want fixture", content)
	}
	if mode != 0o644 {
		t.Errorf("target mode = %v, want 0644 (source mode)", mode)
	}
}

func TestSidebarInstallCreatesIntoExistingEmptyPluginDir(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	if err := os.MkdirAll(sidebarPluginDirOf(globalRoot), 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := runSidebar(t, kit, globalRoot, false, nil)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if res.Plan.Action != SidebarCreate {
		t.Errorf("action = %v, want SidebarCreate", res.Plan.Action)
	}
	if _, err := os.Lstat(sidebarTargetOf(globalRoot)); err != nil {
		t.Errorf("target missing after create: %v", err)
	}
}

func TestSidebarDryRunPlansWithoutWriting(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	base := t.TempDir()
	globalRoot := filepath.Join(base, "opencode")

	res, err := runSidebar(t, kit, globalRoot, true, nil)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if !res.DryRun {
		t.Error("result is not marked as dry-run")
	}
	if res.Plan.Action != SidebarCreate {
		t.Errorf("action = %v, want SidebarCreate", res.Plan.Action)
	}
	if res.Plan.Source != filepath.Join(kit, "plugins", SidebarPluginID, "tui.tsx") {
		t.Errorf("plan source = %q", res.Plan.Source)
	}
	if !hasString(res.Plan.Warnings, "experimental snapshot, not a live") {
		t.Errorf("plan warnings missing the not-live warning: %v", res.Plan.Warnings)
	}
	if !hasString(res.Plan.Warnings, "every 1000ms") {
		t.Errorf("plan warnings missing the 1000ms synchronous re-read cadence: %v", res.Plan.Warnings)
	}
	if !hasString(res.Plan.Warnings, "may not apply") {
		t.Errorf("plan warnings missing the host-may-not-apply caveat: %v", res.Plan.Warnings)
	}
	if hasString(res.Plan.Warnings, "only when OpenCode re-renders the sidebar slot") {
		t.Errorf("plan warnings still claim updates happen only on host re-render: %v", res.Plan.Warnings)
	}
	if got := allPaths(t, base); len(got) != 0 {
		t.Errorf("dry-run wrote paths: %v", got)
	}
}

func TestSidebarNoOpWhenIdentical(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	target := sidebarTargetOf(globalRoot)
	writeFileT(t, target, fixtureSidebarNew, 0o600)

	res, err := runSidebar(t, kit, globalRoot, false, nil)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if res.Plan.Action != SidebarNone {
		t.Errorf("action = %v, want SidebarNone", res.Plan.Action)
	}
	if res.BackupPath != "" {
		t.Errorf("backup path = %q, want empty on no-op", res.BackupPath)
	}
	if _, err := os.Lstat(sidebarBackupOf(globalRoot)); !os.IsNotExist(err) {
		t.Error("a backup file exists after a no-op run")
	}
	content, mode := readTarget(t, target)
	if content != fixtureSidebarNew {
		t.Errorf("target content = %q, want untouched fixture", content)
	}
	if mode != 0o600 {
		t.Errorf("target mode = %v, want untouched 0600", mode)
	}
}

func TestSidebarReplaceBacksUpAndKeepsOriginalMode(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	target := sidebarTargetOf(globalRoot)
	writeFileT(t, target, fixtureSidebarOld, 0o640)

	res, err := runSidebar(t, kit, globalRoot, false, nil)
	if err != nil {
		t.Fatalf("install: %v", describeInstallErr(err))
	}
	if res.Plan.Action != SidebarReplace {
		t.Errorf("action = %v, want SidebarReplace", res.Plan.Action)
	}
	if res.BackupPath != sidebarBackupOf(globalRoot) {
		t.Errorf("backup path = %q, want %q", res.BackupPath, sidebarBackupOf(globalRoot))
	}
	if res.Plan.BackupName != sidebarBackupOf(globalRoot) {
		t.Errorf("plan backup name = %q, want %q", res.Plan.BackupName, sidebarBackupOf(globalRoot))
	}
	content, mode := readTarget(t, target)
	if content != fixtureSidebarNew {
		t.Errorf("target content = %q, want new fixture", content)
	}
	if mode != 0o640 {
		t.Errorf("target mode = %v, want original 0640 preserved", mode)
	}
	backupContent, backupMode := readTarget(t, sidebarBackupOf(globalRoot))
	if backupContent != fixtureSidebarOld {
		t.Errorf("backup content = %q, want original bytes", backupContent)
	}
	if backupMode != 0o640 {
		t.Errorf("backup mode = %v, want original 0640", backupMode)
	}
}

func TestSidebarNoOpAfterReplaceKeepsAdjacentBackup(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	target := sidebarTargetOf(globalRoot)
	writeFileT(t, target, fixtureSidebarOld, 0o644)

	res, err := runSidebar(t, kit, globalRoot, false, nil)
	if err != nil {
		t.Fatalf("first install: %v", describeInstallErr(err))
	}
	if res.Plan.Action != SidebarReplace {
		t.Fatalf("first action = %v, want SidebarReplace", res.Plan.Action)
	}
	backup := sidebarBackupOf(globalRoot)
	if _, lerr := os.Lstat(backup); lerr != nil {
		t.Fatalf("backup missing after replace: %v", lerr)
	}

	dry, err := runSidebar(t, kit, globalRoot, true, nil)
	if err != nil {
		t.Fatalf("dry-run after replace: %v", err)
	}
	if dry.Plan.Action != SidebarNone {
		t.Errorf("dry-run action = %v, want SidebarNone", dry.Plan.Action)
	}

	res2, err := runSidebar(t, kit, globalRoot, false, nil)
	if err != nil {
		t.Fatalf("second install: %v", describeInstallErr(err))
	}
	if res2.Plan.Action != SidebarNone {
		t.Errorf("second action = %v, want SidebarNone", res2.Plan.Action)
	}
	if _, lerr := os.Lstat(backup); lerr != nil {
		t.Errorf("backup removed by a later run: %v", lerr)
	}
	backupContent, backupMode := readTarget(t, backup)
	if backupContent != fixtureSidebarOld || backupMode != 0o644 {
		t.Errorf("backup content/mode changed: %q %v", backupContent, backupMode)
	}
	entries, rerr := os.ReadDir(sidebarPluginDirOf(globalRoot))
	if rerr != nil {
		t.Fatalf("read plugin dir: %v", rerr)
	}
	if len(entries) != 1 || entries[0].Name() != "tui.tsx" {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Errorf("plugin dir entries = %v, want exactly [tui.tsx]", names)
	}
}

func TestSidebarRefusesExtraFilesInPluginDir(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	pluginDir := sidebarPluginDirOf(globalRoot)
	writeFileT(t, sidebarTargetOf(globalRoot), fixtureSidebarOld, 0o644)
	writeFileT(t, filepath.Join(pluginDir, "notes.txt"), "user notes\n", 0o644)

	_, err := runSidebar(t, kit, globalRoot, false, nil)
	if err == nil {
		t.Fatal("install succeeded with extra files present; want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("error = %v, want *RefusedError", describeInstallErr(err))
	}
	if !hasString(refused.Reasons, pluginDir) || !hasString(refused.Reasons, "other file") {
		t.Errorf("refusal reasons do not name the extra files: %v", refused.Reasons)
	}
	content, _ := readTarget(t, sidebarTargetOf(globalRoot))
	if content != fixtureSidebarOld {
		t.Errorf("target content = %q, want untouched", content)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "notes.txt")); err != nil {
		t.Errorf("user file removed or unreadable: %v", err)
	}
}

func TestSidebarRefusesSymlinkedPaths(t *testing.T) {
	t.Run("global root", func(t *testing.T) {
		kit := writeSidebarKit(t, fixtureSidebarNew)
		base := t.TempDir()
		real := filepath.Join(base, "real")
		if err := os.Mkdir(real, 0o755); err != nil {
			t.Fatal(err)
		}
		globalRoot := filepath.Join(base, "opencode")
		if err := os.Symlink(real, globalRoot); err != nil {
			t.Fatal(err)
		}
		_, err := runSidebar(t, kit, globalRoot, false, nil)
		if err == nil {
			t.Fatal("install succeeded through a symlinked global root; want refusal")
		}
		refused := err.(*RefusedError)
		if !hasString(refused.Reasons, "symbolic link") {
			t.Errorf("refusal reasons = %v", refused.Reasons)
		}
	})
	t.Run("plugins dir", func(t *testing.T) {
		kit := writeSidebarKit(t, fixtureSidebarNew)
		globalRoot := t.TempDir()
		real := filepath.Join(globalRoot, "real")
		if err := os.Mkdir(real, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, filepath.Join(globalRoot, "plugins")); err != nil {
			t.Fatal(err)
		}
		_, err := runSidebar(t, kit, globalRoot, false, nil)
		if err == nil {
			t.Fatal("install succeeded through a symlinked plugins dir; want refusal")
		}
	})
	t.Run("plugin dir", func(t *testing.T) {
		kit := writeSidebarKit(t, fixtureSidebarNew)
		globalRoot := t.TempDir()
		if err := os.Mkdir(filepath.Join(globalRoot, "plugins"), 0o755); err != nil {
			t.Fatal(err)
		}
		real := filepath.Join(globalRoot, "plugins", "real")
		if err := os.Mkdir(real, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, sidebarPluginDirOf(globalRoot)); err != nil {
			t.Fatal(err)
		}
		_, err := runSidebar(t, kit, globalRoot, false, nil)
		if err == nil {
			t.Fatal("install succeeded through a symlinked plugin dir; want refusal")
		}
	})
	t.Run("target file", func(t *testing.T) {
		kit := writeSidebarKit(t, fixtureSidebarNew)
		globalRoot := t.TempDir()
		real := filepath.Join(globalRoot, "real.tsx")
		writeFileT(t, real, fixtureSidebarOld, 0o644)
		if err := os.MkdirAll(sidebarPluginDirOf(globalRoot), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, sidebarTargetOf(globalRoot)); err != nil {
			t.Fatal(err)
		}
		_, err := runSidebar(t, kit, globalRoot, false, nil)
		if err == nil {
			t.Fatal("install succeeded through a symlinked target; want refusal")
		}
		refused := err.(*RefusedError)
		if !hasString(refused.Reasons, "symbolic link") {
			t.Errorf("refusal reasons = %v", refused.Reasons)
		}
	})
	t.Run("kit root", func(t *testing.T) {
		realKit := writeSidebarKit(t, fixtureSidebarNew)
		base := t.TempDir()
		kit := filepath.Join(base, "kitlink")
		if err := os.Symlink(realKit, kit); err != nil {
			t.Fatal(err)
		}
		_, err := runSidebar(t, kit, t.TempDir(), false, nil)
		if err == nil {
			t.Fatal("install succeeded through a symlinked kit root; want refusal")
		}
		refused := err.(*RefusedError)
		if !hasString(refused.Reasons, "symbolic link") {
			t.Errorf("refusal reasons = %v", refused.Reasons)
		}
	})
	t.Run("source file", func(t *testing.T) {
		kit := t.TempDir()
		real := filepath.Join(kit, "plugins", SidebarPluginID, "real.tsx")
		writeFileT(t, real, fixtureSidebarNew, 0o644)
		if err := os.Symlink(real, filepath.Join(kit, "plugins", SidebarPluginID, "tui.tsx")); err != nil {
			t.Fatal(err)
		}
		_, err := runSidebar(t, kit, t.TempDir(), false, nil)
		if err == nil {
			t.Fatal("install succeeded from a symlinked source; want refusal")
		}
		refused := err.(*RefusedError)
		if !hasString(refused.Reasons, "symbolic link") {
			t.Errorf("refusal reasons = %v", refused.Reasons)
		}
	})
	t.Run("source plugins dir", func(t *testing.T) {
		kit := t.TempDir()
		real := t.TempDir()
		writeFileT(t, filepath.Join(real, SidebarPluginID, "tui.tsx"), fixtureSidebarNew, 0o644)
		if err := os.Symlink(real, filepath.Join(kit, "plugins")); err != nil {
			t.Fatal(err)
		}
		_, err := runSidebar(t, kit, t.TempDir(), false, nil)
		if err == nil {
			t.Fatal("install succeeded through a symlinked source dir; want refusal")
		}
		refused := err.(*RefusedError)
		if !hasString(refused.Reasons, "symbolic link") {
			t.Errorf("refusal reasons = %v", refused.Reasons)
		}
	})
}

func TestSidebarRefusesMissingSource(t *testing.T) {
	kit := t.TempDir()
	_, err := runSidebar(t, kit, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("install succeeded without a plugin source; want refusal")
	}
	refused := err.(*RefusedError)
	if !hasString(refused.Reasons, "not found") {
		t.Errorf("refusal reasons = %v", refused.Reasons)
	}
}

func TestSidebarRefusesEmptySource(t *testing.T) {
	kit := t.TempDir()
	writeFileT(t, filepath.Join(kit, "plugins", SidebarPluginID, "tui.tsx"), "", 0o644)
	_, err := runSidebar(t, kit, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("install succeeded from an empty source; want refusal")
	}
	refused := err.(*RefusedError)
	if !hasString(refused.Reasons, "is empty") {
		t.Errorf("refusal reasons = %v", refused.Reasons)
	}
}

func TestSidebarRefusesUnreadableTarget(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: chmod-based unreadability is not enforceable")
	}
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	target := sidebarTargetOf(globalRoot)
	writeFileT(t, target, fixtureSidebarOld, 0o000)
	defer os.Chmod(target, 0o644)

	_, err := runSidebar(t, kit, globalRoot, false, nil)
	if err == nil {
		t.Fatal("install succeeded with an unreadable target; want refusal")
	}
	refused := err.(*RefusedError)
	if !hasString(refused.Reasons, "could not be read") {
		t.Errorf("refusal reasons = %v", refused.Reasons)
	}
}

func TestSidebarRefusesNonDirectoryGlobalRoot(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	base := t.TempDir()
	globalRoot := filepath.Join(base, "opencode")
	writeFileT(t, globalRoot, "not a directory\n", 0o644)

	_, err := runSidebar(t, kit, globalRoot, false, nil)
	if err == nil {
		t.Fatal("install succeeded with a non-directory global root; want refusal")
	}
	refused := err.(*RefusedError)
	if !hasString(refused.Reasons, "not a directory") {
		t.Errorf("refusal reasons = %v", refused.Reasons)
	}
}

func TestSidebarRefusesNonRegularTarget(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	if err := os.MkdirAll(sidebarTargetOf(globalRoot), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := runSidebar(t, kit, globalRoot, false, nil)
	if err == nil {
		t.Fatal("install succeeded onto a directory target; want refusal")
	}
	refused := err.(*RefusedError)
	if !hasString(refused.Reasons, "not a regular file") {
		t.Errorf("refusal reasons = %v", refused.Reasons)
	}
}

func TestSidebarDriftRefusesReplace(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	target := sidebarTargetOf(globalRoot)
	writeFileT(t, target, fixtureSidebarOld, 0o644)

	hook := func(stage string) error {
		if stage == "sidebar:backup" {
			if werr := os.WriteFile(target, []byte("// drifted concurrently\n"), 0o644); werr != nil {
				return werr
			}
		}
		return nil
	}
	_, err := runSidebar(t, kit, globalRoot, false, hook)
	if err == nil {
		t.Fatal("replace succeeded despite drift; want refusal")
	}
	if !strings.Contains(err.Error(), "changed since it was read") {
		t.Fatalf("error = %v, want a drift refusal", err)
	}
	content, _ := readTarget(t, target)
	if content != "// drifted concurrently\n" {
		t.Errorf("target content = %q, want the drifted bytes untouched", content)
	}
	if _, lerr := os.Lstat(sidebarBackupOf(globalRoot)); !os.IsNotExist(lerr) {
		t.Error("a backup file exists after a drift refusal")
	}
}

func TestSidebarDriftAfterBackupRefusesReplace(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	target := sidebarTargetOf(globalRoot)
	writeFileT(t, target, fixtureSidebarOld, 0o644)

	hook := func(stage string) error {
		if stage == "sidebar:replace" {
			if werr := os.WriteFile(target, []byte("// drifted after backup\n"), 0o644); werr != nil {
				return werr
			}
		}
		return nil
	}
	_, err := runSidebar(t, kit, globalRoot, false, hook)
	if err == nil {
		t.Fatal("replace succeeded despite drift after the backup; want refusal")
	}
	if !strings.Contains(err.Error(), "changed since it was read") {
		t.Fatalf("error = %v, want a drift refusal", err)
	}
	if !strings.Contains(err.Error(), "rolled back") {
		t.Errorf("error = %v, want a rolled-back report", err)
	}
	content, mode := readTarget(t, target)
	if content != "// drifted after backup\n" {
		t.Errorf("target content = %q, want the drifted bytes untouched", content)
	}
	if mode != 0o644 {
		t.Errorf("target mode = %v, want the drifted 0644 untouched", mode)
	}
	if _, lerr := os.Lstat(sidebarBackupOf(globalRoot)); !os.IsNotExist(lerr) {
		t.Error("a backup file remains after a post-backup drift refusal")
	}
}

func TestSidebarVerifyFailureRollsBackReplace(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	target := sidebarTargetOf(globalRoot)
	writeFileT(t, target, fixtureSidebarOld, 0o644)

	res, err := runSidebar(t, kit, globalRoot, false, failedAt("verify"))
	if err == nil {
		t.Fatal("run succeeded despite an injected verify failure")
	}
	if res != nil {
		t.Fatalf("result = %+v, want nil on failure", res)
	}
	if !strings.Contains(err.Error(), "rolled back") {
		t.Errorf("error = %v, want a rolled-back report", err)
	}
	content, mode := readTarget(t, target)
	if content != fixtureSidebarOld {
		t.Errorf("target content = %q, want the original restored", content)
	}
	if mode != 0o644 {
		t.Errorf("target mode = %v, want the original 0644 restored", mode)
	}
	if _, lerr := os.Lstat(sidebarBackupOf(globalRoot)); !os.IsNotExist(lerr) {
		t.Error("a backup file remains after a successful rollback")
	}
}

func TestSidebarRollbackKeepsBackupWhenRestoreFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: chmod-based write removal is not enforceable")
	}
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	pluginDir := sidebarPluginDirOf(globalRoot)
	target := sidebarTargetOf(globalRoot)
	writeFileT(t, target, fixtureSidebarOld, 0o644)

	hook := func(stage string) error {
		if stage == "verify" {
			if err := os.Chmod(pluginDir, 0o500); err != nil {
				return err
			}
			return fmt.Errorf("injected failure at %s", stage)
		}
		return nil
	}
	defer os.Chmod(pluginDir, 0o755)

	_, err := runSidebar(t, kit, globalRoot, false, hook)
	if err == nil {
		t.Fatal("run succeeded despite an injected verify failure")
	}
	if !strings.Contains(err.Error(), "backup kept") {
		t.Errorf("error = %v, want the backup kept and named", err)
	}
	backup := sidebarBackupOf(globalRoot)
	if _, lerr := os.Lstat(backup); lerr != nil {
		t.Fatalf("backup missing after a failed restore: %v", lerr)
	}
	if err := os.Chmod(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content, _ := readTarget(t, backup)
	if content != fixtureSidebarOld {
		t.Errorf("backup content = %q, want the original bytes", content)
	}
}

func TestSidebarCreateFailureCleansCreatedPaths(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	base := t.TempDir()
	globalRoot := filepath.Join(base, "xdg", "opencode")

	_, err := runSidebar(t, kit, globalRoot, false, failedAt("verify"))
	if err == nil {
		t.Fatal("run succeeded despite an injected verify failure")
	}
	if !strings.Contains(err.Error(), "rolled back") {
		t.Errorf("error = %v, want a rolled-back report", err)
	}
	if got := allPaths(t, base); len(got) != 0 {
		t.Errorf("created paths remain after rollback: %v", got)
	}
}

func TestSidebarPlanDescribesBackupAndWarning(t *testing.T) {
	kit := writeSidebarKit(t, fixtureSidebarNew)
	globalRoot := t.TempDir()
	writeFileT(t, sidebarTargetOf(globalRoot), fixtureSidebarOld, 0o644)

	res, err := runSidebar(t, kit, globalRoot, true, nil)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	text := res.Plan.Describe()
	if !strings.Contains(text, filepath.Base(sidebarBackupOf(globalRoot))) {
		t.Errorf("describe missing the backup hint:\n%s", text)
	}
	if !strings.Contains(text, "experimental snapshot, not a live") {
		t.Errorf("describe missing the not-live warning:\n%s", text)
	}
	if !strings.Contains(text, "every 1000ms") {
		t.Errorf("describe missing the 1000ms synchronous re-read cadence:\n%s", text)
	}
	if !strings.Contains(text, "may not apply") {
		t.Errorf("describe missing the host-may-not-apply caveat:\n%s", text)
	}
	if strings.Contains(text, "only when OpenCode re-renders the sidebar slot") {
		t.Errorf("describe still claims updates happen only on host re-render:\n%s", text)
	}
	if !strings.Contains(text, "replace the existing, different file") {
		t.Errorf("describe missing the replace action:\n%s", text)
	}
}
