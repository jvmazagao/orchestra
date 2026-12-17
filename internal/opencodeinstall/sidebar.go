package opencodeinstall

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	SidebarPluginID  = "opencode-subagent-sidebar"
	SidebarSourceRel = "plugins/opencode-subagent-sidebar/tui.tsx"
)

const sidebarSnapshotWarning = "the plugin is an experimental snapshot, not a live status view: while mounted it re-reads session state synchronously every 1000ms and, while it shows a running indicator, its spinner frame ticks every 100ms, but OpenCode may not apply those updates to the display, so the view is not guaranteed to be current; its running indicators may animate based on last observed status, not proof of live execution, and it may never show a subagent even while one runs"

type SidebarAction int

const (
	SidebarCreate SidebarAction = iota
	SidebarNone
	SidebarReplace
)

type SidebarOptions struct {
	KitRoot    string
	GlobalRoot string
	DryRun     bool
	Now        func() time.Time
	Hook       func(stage string) error
}

type SidebarPlan struct {
	Source     string
	Target     string
	Action     SidebarAction
	BackupName string
	Warnings   []string
}

type SidebarResult struct {
	DryRun     bool
	Plan       *SidebarPlan
	BackupPath string
}

func sidebarBackupBase(globalRoot string) string {
	return filepath.Join(globalRoot, "plugins", SidebarPluginID+".tui.tsx")
}

func RunSidebarInstall(opts SidebarOptions) (*SidebarResult, error) {
	if opts.KitRoot == "" {
		return nil, errors.New("opencodeinstall: kit root is required")
	}
	if opts.GlobalRoot == "" {
		return nil, errors.New("opencodeinstall: global root is required")
	}
	var err error
	if opts.KitRoot, err = filepath.Abs(opts.KitRoot); err != nil {
		return nil, fmt.Errorf("resolving kit path: %w", err)
	}
	if opts.GlobalRoot, err = filepath.Abs(opts.GlobalRoot); err != nil {
		return nil, fmt.Errorf("resolving global path: %w", err)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	stamp := opts.Now().Format("20060102-150405")

	source := filepath.Join(opts.KitRoot, "plugins", SidebarPluginID, "tui.tsx")
	pluginDir := filepath.Join(opts.GlobalRoot, "plugins", SidebarPluginID)
	target := filepath.Join(pluginDir, "tui.tsx")

	var refused []string
	sourceData, sourceMode, sourceErr := readSidebarSource(opts.KitRoot, source)
	if sourceErr != nil {
		refused = append(refused, sourceErr.Error())
	}
	chainErr := sidebarDirChain(opts.GlobalRoot, pluginDir, false, nil)
	if chainErr != nil {
		refused = append(refused, chainErr.Error())
	}
	action := SidebarCreate
	var targetData []byte
	var targetMode os.FileMode
	if sourceErr == nil && chainErr == nil {
		var assessErr error
		action, targetData, targetMode, assessErr = assessSidebarTarget(pluginDir, target, sourceData)
		if assessErr != nil {
			refused = append(refused, assessErr.Error())
		}
	}
	if len(refused) > 0 {
		return nil, &RefusedError{Reasons: refused}
	}

	plan := &SidebarPlan{
		Source:   source,
		Target:   target,
		Action:   action,
		Warnings: []string{sidebarSnapshotWarning},
	}
	if action == SidebarReplace {
		plan.BackupName = backupName(sidebarBackupBase(opts.GlobalRoot), stamp, 1)
	}
	if opts.DryRun {
		return &SidebarResult{DryRun: true, Plan: plan}, nil
	}

	w := &writer{opts: Options{Hook: opts.Hook}, stamp: stamp}
	backup, writeErr := writeSidebarTarget(w, plan, opts.GlobalRoot, pluginDir, sourceData, sourceMode, targetMode, targetData)
	if writeErr != nil {
		return nil, writeErr
	}
	return &SidebarResult{Plan: plan, BackupPath: backup}, nil
}

func (p *SidebarPlan) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "plugin:   %s\n", SidebarPluginID)
	fmt.Fprintf(&b, "source:   %s\n", p.Source)
	fmt.Fprintf(&b, "target:   %s\n", p.Target)
	switch p.Action {
	case SidebarNone:
		b.WriteString("plan:     no-op — the installed file is byte-identical to the kit's plugin source; nothing is written and nothing pre-existing is modified\n")
	case SidebarReplace:
		fmt.Fprintf(&b, "plan:     replace the existing, different file: a unique timestamped backup (%s) of its original bytes and mode is written first beside the plugin directory (never inside it, so later installs keep working), then the new content is renamed into place atomically with the original mode preserved; the backup is kept on success\n", filepath.Base(p.BackupName))
	default:
		b.WriteString("plan:     create the plugin file (O_EXCL, never overwriting); its directory chain is created one level at a time and only what this run creates is ever removed\n")
	}
	for _, warning := range p.Warnings {
		fmt.Fprintf(&b, "warning:  %s\n", warning)
	}
	return b.String()
}

func readSidebarSource(kitRoot, source string) ([]byte, os.FileMode, error) {
	pluginsDir := filepath.Join(kitRoot, "plugins")
	sourceDir := filepath.Dir(source)
	for _, dir := range []string{kitRoot, pluginsDir, sourceDir} {
		info, err := os.Lstat(dir)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, 0, fmt.Errorf("plugin source %s not found under the kit root (this command installs exactly %s from the kit)", source, SidebarSourceRel)
			}
			return nil, 0, fmt.Errorf("%s: %v", dir, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, 0, fmt.Errorf("%s is a symbolic link; refusing to read the plugin source through it", dir)
		}
		if !info.IsDir() {
			return nil, 0, fmt.Errorf("%s exists and is not a directory; refusing to read the plugin source through it", dir)
		}
	}
	info, err := os.Lstat(source)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, fmt.Errorf("plugin source %s not found under the kit root (this command installs exactly %s from the kit)", source, SidebarSourceRel)
		}
		return nil, 0, fmt.Errorf("plugin source %s: %v", source, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, 0, fmt.Errorf("%s is a symbolic link; refusing to install from it", source)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("%s exists and is not a regular file; refusing", source)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return nil, 0, fmt.Errorf("plugin source %s could not be read (content withheld): %v", source, err)
	}
	if len(data) == 0 {
		return nil, 0, fmt.Errorf("plugin source %s is empty; refusing to install a broken plugin", source)
	}
	return data, info.Mode().Perm(), nil
}

func sidebarDirChain(globalRoot, pluginDir string, create bool, ownDirs *[]string) error {
	anchor := globalRoot
	for {
		info, err := os.Lstat(anchor)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s is a symbolic link; refusing to install the plugin through it", anchor)
			}
			if !info.IsDir() {
				return fmt.Errorf("%s exists and is not a directory; refusing to install the plugin through it", anchor)
			}
			break
		}
		if !os.IsNotExist(err) {
			return err
		}
		parent := filepath.Dir(anchor)
		if parent == anchor {
			return fmt.Errorf("no existing directory above %s; refusing to create the plugin directory chain", globalRoot)
		}
		anchor = parent
	}
	for _, dir := range dirChainBelow(anchor, pluginDir) {
		info, err := os.Lstat(dir)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s is a symbolic link; refusing to install the plugin through it", dir)
			}
			if !info.IsDir() {
				return fmt.Errorf("%s exists and is not a directory; refusing to install the plugin through it", dir)
			}
			continue
		}
		if !os.IsNotExist(err) {
			return err
		}
		if !create {
			continue
		}
		if err := os.Mkdir(dir, 0o755); err != nil {
			if os.IsExist(err) {
				return fmt.Errorf("%s appeared concurrently while this run was creating its directory chain; refusing — rerun the command", dir)
			}
			return err
		}
		if ownDirs != nil {
			*ownDirs = append(*ownDirs, dir)
		}
		after, aerr := os.Lstat(dir)
		if aerr != nil || !after.IsDir() || after.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s did not remain the real directory this run just created; refusing — rerun the command", dir)
		}
	}
	return nil
}

func dirChainBelow(anchor, dir string) []string {
	rel, relErr := filepath.Rel(anchor, dir)
	if relErr != nil {
		return []string{dir}
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	chain := make([]string, 0, len(parts))
	current := anchor
	for _, part := range parts {
		if part == "." || part == "" {
			continue
		}
		current = filepath.Join(current, part)
		chain = append(chain, current)
	}
	return chain
}

func assessSidebarTarget(pluginDir, target string, sourceData []byte) (SidebarAction, []byte, os.FileMode, error) {
	info, err := os.Lstat(pluginDir)
	if err != nil {
		if os.IsNotExist(err) {
			return SidebarCreate, nil, 0, nil
		}
		return SidebarCreate, nil, 0, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return SidebarCreate, nil, 0, fmt.Errorf("%s is a symbolic link; refusing to install the plugin through it", pluginDir)
	}
	if !info.IsDir() {
		return SidebarCreate, nil, 0, fmt.Errorf("%s exists and is not a directory; refusing to install the plugin through it", pluginDir)
	}
	entries, err := os.ReadDir(pluginDir)
	if err != nil {
		return SidebarCreate, nil, 0, fmt.Errorf("%s could not be listed; refusing (content withheld): %v", pluginDir, err)
	}
	targetName := filepath.Base(target)
	hasTarget := false
	extra := 0
	for _, entry := range entries {
		if entry.Name() == targetName {
			hasTarget = true
			continue
		}
		extra++
	}
	if extra > 0 {
		return SidebarCreate, nil, 0, fmt.Errorf("%s holds %d other file%s besides %s; refusing — review the directory and rerun (this command only ever manages %s)", pluginDir, extra, pluralS(extra), targetName, targetName)
	}
	if !hasTarget {
		return SidebarCreate, nil, 0, nil
	}
	tinfo, err := os.Lstat(target)
	if err != nil {
		return SidebarCreate, nil, 0, fmt.Errorf("installed plugin file %s: %v", target, err)
	}
	if tinfo.Mode()&os.ModeSymlink != 0 {
		return SidebarCreate, nil, 0, fmt.Errorf("%s is a symbolic link; refusing to install through it", target)
	}
	if !tinfo.Mode().IsRegular() {
		return SidebarCreate, nil, 0, fmt.Errorf("%s exists and is not a regular file; refusing", target)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return SidebarCreate, nil, 0, fmt.Errorf("installed plugin file %s could not be read; refusing (content withheld): %v", target, err)
	}
	if bytes.Equal(data, sourceData) {
		return SidebarNone, data, tinfo.Mode().Perm(), nil
	}
	return SidebarReplace, data, tinfo.Mode().Perm(), nil
}

func writeSidebarTarget(w *writer, plan *SidebarPlan, globalRoot, pluginDir string, sourceData []byte, sourceMode, targetMode os.FileMode, targetData []byte) (backupPath string, err error) {
	var ownDirs []string
	createdTarget := false
	replaced := false
	defer func() {
		if err == nil {
			return
		}
		leftovers := rollbackSidebarTarget(plan.Target, targetData, targetMode, backupPath, createdTarget, replaced, ownDirs, w.stamp)
		switch {
		case len(leftovers) > 0:
			err = fmt.Errorf("%w; rollback incomplete, these paths need manual review: %s", err, strings.Join(leftovers, ", "))
		case replaced:
			err = fmt.Errorf("%w; rolled back: the original plugin file was restored and the backup was removed", err)
		default:
			err = fmt.Errorf("%w; rolled back: no paths created by this run remain", err)
		}
	}()

	switch plan.Action {
	case SidebarNone:
		return "", nil
	case SidebarCreate:
		if err = w.hook("sidebar:create"); err != nil {
			return "", err
		}
		if err = sidebarDirChain(globalRoot, pluginDir, true, &ownDirs); err != nil {
			return "", err
		}
		if err = recheckSidebarPluginDir(pluginDir, filepath.Base(plan.Target), false); err != nil {
			return "", err
		}
		if err = writeNewFile(plan.Target, sourceData, sourceMode); err != nil {
			return "", err
		}
		createdTarget = true
		if err = w.hook("verify"); err != nil {
			return "", err
		}
		if err = verifySidebarTarget(plan.Target, sourceData, sourceMode); err != nil {
			return "", err
		}
		return "", nil
	default:
		if err = w.hook("sidebar:backup"); err != nil {
			return "", err
		}
		for _, dir := range []string{globalRoot, filepath.Join(globalRoot, "plugins"), pluginDir} {
			if err = checkRealDir(dir); err != nil {
				return "", err
			}
		}
		if err = recheckSidebarPluginDir(pluginDir, filepath.Base(plan.Target), true); err != nil {
			return "", err
		}
		if err = sidebarDriftRefusal(plan.Target, targetData, targetMode); err != nil {
			return "", err
		}
		backupPath, err = w.createUniqueRawBackup(sidebarBackupBase(globalRoot), targetData, targetMode)
		if err != nil {
			return "", err
		}
		if err = w.hook("sidebar:replace"); err != nil {
			return backupPath, err
		}
		if err = sidebarDriftRefusal(plan.Target, targetData, targetMode); err != nil {
			return backupPath, err
		}
		if err = replaceFileAtomic(plan.Target, sourceData, targetMode, w.stamp); err != nil {
			os.Remove(backupPath)
			backupPath = ""
			return "", err
		}
		replaced = true
		if err = w.hook("verify"); err != nil {
			return backupPath, err
		}
		if err = verifySidebarTarget(plan.Target, sourceData, targetMode); err != nil {
			return backupPath, err
		}
		return backupPath, nil
	}
}

func recheckSidebarPluginDir(pluginDir, targetName string, requireTarget bool) error {
	entries, err := os.ReadDir(pluginDir)
	if err != nil {
		if os.IsNotExist(err) && !requireTarget {
			return nil
		}
		return err
	}
	seenTarget := false
	for _, entry := range entries {
		if entry.Name() == targetName {
			seenTarget = true
			continue
		}
		return fmt.Errorf("%s gained another entry (%s) since it was planned; refusing — rerun the command", pluginDir, entry.Name())
	}
	if requireTarget && !seenTarget {
		return fmt.Errorf("%s no longer holds %s; refusing to touch it — rerun the command", pluginDir, targetName)
	}
	return nil
}

func sidebarDriftRefusal(target string, data []byte, mode os.FileMode) error {
	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("%s is no longer the regular file it was planned as; refusing to touch it — rerun the command", target)
	}
	if info.Mode().Perm() != mode {
		return fmt.Errorf("%s has mode %v, expected the planned %v; refusing to touch it — rerun the command", target, info.Mode().Perm(), mode)
	}
	current, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, data) {
		return fmt.Errorf("%s changed since it was read; refusing to touch it — rerun the command", target)
	}
	return nil
}

func rollbackSidebarTarget(target string, targetData []byte, targetMode os.FileMode, backupPath string, createdTarget, replaced bool, ownDirs []string, stamp string) []string {
	var leftovers []string
	note := func(path string, err error) {
		if err != nil && !os.IsNotExist(err) {
			leftovers = append(leftovers, path)
		}
	}
	if replaced {
		if err := replaceFileAtomic(target, targetData, targetMode, stamp); err != nil {
			leftovers = append(leftovers, fmt.Sprintf("%s (rollback could not restore this file)", target))
			if backupPath != "" {
				leftovers = append(leftovers, fmt.Sprintf("%s (backup kept: the original is preserved here, restore it by hand)", backupPath))
			}
		} else if backupPath != "" {
			note(backupPath, os.Remove(backupPath))
		}
	} else if backupPath != "" {
		note(backupPath, os.Remove(backupPath))
	}
	if createdTarget {
		note(target, os.Remove(target))
	}
	for i := len(ownDirs) - 1; i >= 0; i-- {
		note(ownDirs[i], os.Remove(ownDirs[i]))
	}
	return leftovers
}

func verifySidebarTarget(path string, data []byte, mode os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("verification failed: %s: %v", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("verification failed: %s is not the regular file this run wrote", path)
	}
	if info.Mode().Perm() != mode {
		return fmt.Errorf("verification failed: %s has mode %v, expected %v", path, info.Mode().Perm(), mode)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("verification failed: %s: %v", path, err)
	}
	if !bytes.Equal(current, data) {
		return fmt.Errorf("verification failed: %s does not hold the content this run wrote", path)
	}
	return nil
}
