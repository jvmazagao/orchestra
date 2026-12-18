// The CLI-managed command-link uninstall: orchestra uninstall cli.
//
// It removes exactly one thing — the ~/.local/bin/orchestra symlink
// this kit's updater manages — by MOVING it into a unique backup
// directory under ~/.local/share/orchestra/backups/uninstall/, never
// deleting it. The managed bundles under ~/opt are always preserved
// and reported: only the link goes, no disk is reclaimed, and the
// user removes old bundles by hand when they choose.
//
// The two-phase shape matches the harness uninstall: Prepare is
// read-only and describes everything, the caller confirms
// interactively, and Apply re-verifies the world against the plan
// before the single rename. A link this run does not recognize —
// absent (a clean no-op), a regular file, a directory, or a symlink
// to anything other than a canonical managed bundle of the same
// platform in a valid layout — is never touched; the recognition
// rules are exactly the updater's (inspectExistingLink), so the
// uninstall can never remove a link some other tool or the user
// placed by hand.
package orchestraupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// cliBackupRootName is the directory tree CLI-link backups live
// under, relative to the home directory: ~/.local/share/orchestra/
// backups/uninstall/. It is deliberately outside ~/opt and
// ~/.local/bin, the two trees the updater writes: a backup is
// bookkeeping, not a managed install.
var cliBackupParts = []string{".local", "share", "orchestra", "backups", "uninstall"}

// LinkUninstallOptions configures one command-link uninstall.
type LinkUninstallOptions struct {
	// Home is the user's home directory — required, absolute, and a
	// real directory; the run never manages anything outside it.
	Home string
	// Goos and Goarch select the platform whose managed bundles are
	// recognized; empty means the running platform.
	Goos, Goarch string
	// Now is the clock for backup directory naming; nil uses
	// time.Now. Backup directory names embed the stamp so repeated
	// runs never collide.
	Now func() time.Time
}

// LinkUninstallPlan is the read-only result of PrepareLinkUninstall:
// the link this run would move, the bundle it points at, and every
// managed bundle that stays behind. Nothing is written at planning
// time.
type LinkUninstallPlan struct {
	// Home is the resolved, verified home directory.
	Home string
	// LinkPath is ~/.local/bin/orchestra.
	LinkPath string
	// LinkTarget is the absolute managed bundle binary the link
	// points at today.
	LinkTarget string
	// BundleDir is the recognized managed bundle directory behind
	// the link, and Tag its release tag.
	BundleDir string
	Tag       string
	// BackupBase is ~/.local/share/orchestra/backups/uninstall, the
	// parent of the unique backup directory Apply creates.
	BackupBase string
	// NoLink is true when no command link exists at all: the run is
	// a clean no-op with nothing to confirm.
	NoLink bool
	// PreservedBundles are the managed bundle directories under
	// ~/opt that this run leaves untouched, named so the report can
	// say plainly that no disk is reclaimed.
	PreservedBundles []string
}

// Describe renders the plan for the caller's confirmation. Nothing
// outside the link is ever described as touched.
func (p *LinkUninstallPlan) Describe() string {
	var b strings.Builder
	if p.NoLink {
		fmt.Fprintf(&b, "no orchestra command link exists at %s: nothing to uninstall\n", p.LinkPath)
		return b.String()
	}
	fmt.Fprintf(&b, "uninstall cli:\n")
	fmt.Fprintf(&b, "  move the command link %s\n", p.LinkPath)
	fmt.Fprintf(&b, "  it points at the managed bundle %s (release %s)\n", p.BundleDir, p.Tag)
	fmt.Fprintf(&b, "  the link moves into a new unique directory under %s\n", p.BackupBase)
	if len(p.PreservedBundles) > 0 {
		fmt.Fprintf(&b, "  these managed bundles stay untouched (no disk is reclaimed):\n")
		for _, dir := range p.PreservedBundles {
			fmt.Fprintf(&b, "    %s\n", dir)
		}
	}
	b.WriteString("  PATH and shell startup files are never touched\n")
	return b.String()
}

// LinkUninstallResult reports what ApplyLinkUninstall did.
type LinkUninstallResult struct {
	Plan *LinkUninstallPlan
	// BackupDir is the unique directory the link moved into.
	BackupDir string
	// PreservedBundles are the managed bundles left in place,
	// re-verified at apply time.
	PreservedBundles []string
}

// Describe renders the completed uninstall.
func (r *LinkUninstallResult) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "moved the command link %s into %s\n", r.Plan.LinkPath, r.BackupDir)
	fmt.Fprintf(&b, "no orchestra command resolves at %s anymore; remove the backup directory by hand once you are done with it\n", r.Plan.LinkPath)
	if len(r.PreservedBundles) > 0 {
		fmt.Fprintf(&b, "these managed bundles were left untouched (no disk was reclaimed):\n")
		for _, dir := range r.PreservedBundles {
			fmt.Fprintf(&b, "  %s\n", dir)
		}
		b.WriteString("remove any of them yourself with rm -rf when you no longer need them\n")
	}
	return b.String()
}

// PrepareLinkUninstall computes the command-link uninstall read-only.
// It never writes — no directories, no temp files, no backups — so a
// dry run is state-preserving and needs no terminal.
func PrepareLinkUninstall(o LinkUninstallOptions) (*LinkUninstallPlan, error) {
	if o.Goos == "" {
		o.Goos = runtime.GOOS
	}
	if o.Goarch == "" {
		o.Goarch = runtime.GOARCH
	}
	if o.Home == "" {
		return nil, errors.New("the home directory is not set; orchestra uninstall cli manages only ~/.local/bin/orchestra under HOME and never writes anywhere else")
	}
	home := filepath.Clean(o.Home)
	if !filepath.IsAbs(home) {
		return nil, fmt.Errorf("the home directory %q is not an absolute path", o.Home)
	}
	if err := checkRealDirChain(home); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(home); err != nil {
		return nil, fmt.Errorf("checking the home directory %s: %v", home, err)
	} else if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("refusing: the home directory %s is not a real directory — orchestra uninstall cli never reads or writes through symlinks", home)
	}

	optDir := filepath.Join(home, "opt")
	linkDir := filepath.Join(home, ".local", "bin")
	linkPath := filepath.Join(linkDir, binaryName)
	backupBase := filepath.Join(home, filepath.Join(cliBackupParts...))

	// No symlinked or non-directory component may sit anywhere above
	// the paths this run reads or writes; missing components are fine
	// (created at apply time, one level at a time).
	for _, dir := range []string{optDir, linkDir, backupBase} {
		if err := checkRealDirChain(dir); err != nil {
			return nil, err
		}
	}

	// The existing link decides everything: absent is a clean no-op,
	// a recognized managed link of this platform with a valid bundle
	// layout is uninstallable, and anything else is refused
	// untouched — exactly the updater's recognition rules, so a link
	// placed by hand or by another tool is never claimed.
	old, err := inspectExistingLink(linkPath, optDir, o.Goos, o.Goarch)
	if err != nil {
		return nil, err
	}
	plan := &LinkUninstallPlan{
		Home:       home,
		LinkPath:   linkPath,
		BackupBase: backupBase,
	}
	if old == nil {
		plan.NoLink = true
		return plan, nil
	}
	if !old.LayoutValid {
		return nil, &RefusedError{Reasons: []string{fmt.Sprintf("the command link %s points at the managed bundle %s, which is not in a valid state (%s) — refusing to remove the link on top of a damaged bundle; inspect it, then move it aside yourself (mv '%s' '%s.old') and rerun; nothing was touched", linkPath, old.BundleDir, old.LayoutReason, old.BundleDir, old.BundleDir)}}
	}
	plan.LinkTarget = old.BinaryPath
	plan.BundleDir = old.BundleDir
	plan.Tag = old.Tag
	plan.PreservedBundles = managedBundles(optDir, o.Goos, o.Goarch)
	return plan, nil
}

// ApplyLinkUninstall executes a confirmed plan. It re-verifies the
// world first — the home chain, and the link's own recognition and
// exact target — and any mismatch aborts with nothing written. The
// move is one rename of the link into this run's own fresh backup
// directory, followed by the metadata sidecar; a failure after the
// rename puts the link back, and an undo that cannot complete is
// reported with the backup preserved. The managed bundles are
// re-verified untouched, never deleted.
func ApplyLinkUninstall(o LinkUninstallOptions, plan *LinkUninstallPlan) (*LinkUninstallResult, error) {
	if plan == nil {
		return nil, errors.New("uninstall cli: a plan is required")
	}
	if o.Goos == "" {
		o.Goos = runtime.GOOS
	}
	if o.Goarch == "" {
		o.Goarch = runtime.GOARCH
	}
	if o.Home == "" || filepath.Clean(o.Home) != plan.Home {
		return nil, errors.New("uninstall cli: the plan does not belong to these options")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	home := plan.Home
	stamp := o.Now().Format("20060102-150405")

	// A no-op plan never writes anything; re-verify only that the
	// link slot is still absent so a link that appeared since
	// planning is reported rather than silently ignored.
	if plan.Noop() {
		if _, err := os.Lstat(plan.LinkPath); err == nil {
			return nil, fmt.Errorf("a command link appeared at %s since the plan was made; nothing was written — rerun the command", plan.LinkPath)
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("checking %s: %v", plan.LinkPath, err)
		}
		return &LinkUninstallResult{Plan: plan}, nil
	}

	// Preflight: the whole world must still match what Prepare saw.
	if err := checkRealDirChain(home); err != nil {
		return nil, err
	}
	optDir := filepath.Join(home, "opt")
	old, err := inspectExistingLink(plan.LinkPath, optDir, o.Goos, o.Goarch)
	if err != nil {
		return nil, err
	}
	if old == nil {
		return nil, fmt.Errorf("the command link %s disappeared since the plan was made; nothing was written — rerun the command", plan.LinkPath)
	}
	if old.BinaryPath != plan.LinkTarget || !old.LayoutValid {
		return nil, fmt.Errorf("the command link %s no longer points at the planned managed bundle %s (it points at %s now, layout valid=%v); nothing was written — rerun the command", plan.LinkPath, plan.LinkTarget, old.BinaryPath, old.LayoutValid)
	}

	// Reserve the unique backup directory below the home, creating the
	// missing ~/.local/share/orchestra/backups/uninstall chain one
	// level at a time.
	if err := ensureDirComponents(home, plan.BackupBase, 0o755); err != nil {
		return nil, err
	}
	backupDir, err := reserveUniqueLinkBackup(plan.BackupBase, stamp)
	if err != nil {
		return nil, err
	}

	res := &LinkUninstallResult{Plan: plan, BackupDir: backupDir}
	undo := func(cause error) error {
		// The link was renamed away; put it back. If the restore
		// cannot complete, both paths are named and the backup is
		// preserved — never forced, never deleted.
		if rerr := os.Rename(filepath.Join(backupDir, binaryName), plan.LinkPath); rerr != nil {
			return fmt.Errorf("%v; the command link could not be restored: %v — it is preserved at %s; restore it by hand", cause, rerr, filepath.Join(backupDir, binaryName))
		}
		_ = os.Remove(filepath.Join(backupDir, linkSidecarName))
		if rerr := os.Remove(backupDir); rerr != nil && !os.IsNotExist(rerr) {
			return fmt.Errorf("%v; the backup directory %s could not be removed — it is not empty or permissions refused; inspect it by hand", cause, backupDir)
		}
		return fmt.Errorf("%v; rolled back: the command link was restored and this run's own empty directories were removed; the state is as it was", cause)
	}

	// The one move. The target IS the link itself — the single
	// documented exception where the run's own managed path is the
	// thing being removed — and a rename is the whole write.
	dst := filepath.Join(backupDir, binaryName)
	if _, err := os.Lstat(dst); err == nil {
		if rerr := os.Remove(backupDir); rerr != nil && !os.IsNotExist(rerr) {
			return nil, fmt.Errorf("refusing to move the link onto %s: something already exists there; the reserved directory %s could not be removed — inspect it by hand", dst, backupDir)
		}
		return nil, fmt.Errorf("refusing to move the link onto %s: something already exists there; nothing was written", dst)
	} else if !os.IsNotExist(err) {
		if rerr := os.Remove(backupDir); rerr != nil && !os.IsNotExist(rerr) {
			return nil, fmt.Errorf("checking %s: %v; the reserved directory %s could not be removed — inspect it by hand", dst, err, backupDir)
		}
		return nil, fmt.Errorf("checking %s: %v; nothing was written", dst, err)
	}
	if err := os.Rename(plan.LinkPath, dst); err != nil {
		// The link itself was never touched by a failed rename.
		_ = os.Remove(filepath.Join(backupDir, linkSidecarName))
		if rerr := os.Remove(backupDir); rerr != nil && !os.IsNotExist(rerr) {
			return nil, fmt.Errorf("moving the command link into the backup: %v; the reserved directory %s could not be removed — inspect it by hand", err, backupDir)
		}
		return nil, fmt.Errorf("moving the command link %s into the backup: %v (the link was not touched)", plan.LinkPath, err)
	}
	if _, ierr := os.Lstat(plan.LinkPath); ierr == nil || !os.IsNotExist(ierr) {
		return nil, undo(fmt.Errorf("the post-move check failed: the link path %s still exists after the rename (lstat: %v)", plan.LinkPath, ierr))
	}
	if binfo, berr := os.Lstat(dst); berr != nil || binfo.Mode()&os.ModeSymlink == 0 {
		return nil, undo(fmt.Errorf("the post-move check failed: %s is not the symbolic link the move placed there", dst))
	}

	// The metadata sidecar: the link's original path, its target, and
	// the time — never a bundle's contents.
	sidecar, err := renderLinkSidecar(plan, o.Now())
	if err != nil {
		return nil, undo(fmt.Errorf("encoding the backup record: %v", err))
	}
	if err := writeLinkSidecar(filepath.Join(backupDir, linkSidecarName), sidecar); err != nil {
		return nil, undo(fmt.Errorf("writing the backup record: %v", err))
	}

	res.PreservedBundles = managedBundles(optDir, o.Goos, o.Goarch)
	return res, nil
}

// Noop reports a plan with no link to move.
func (p *LinkUninstallPlan) Noop() bool { return p.NoLink }

// linkSidecarName is the metadata sidecar written next to the moved
// link.
const linkSidecarName = "uninstall-record.json"

// managedBundles lists the managed bundle directories under optDir
// for the platform — read-only, sorted, and shape-checked by name
// only (a bundle's own validity never gates a report).
func managedBundles(optDir, goos, goarch string) []string {
	entries, err := os.ReadDir(optDir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "orchestra-") || !strings.HasSuffix(name, "-"+goos+"-"+goarch) {
			continue
		}
		tag := strings.TrimSuffix(strings.TrimPrefix(name, "orchestra-"), "-"+goos+"-"+goarch)
		if !validTag(tag) {
			continue
		}
		out = append(out, filepath.Join(optDir, name))
	}
	sort.Strings(out)
	return out
}

// renderLinkSidecar encodes the backup's metadata.
func renderLinkSidecar(plan *LinkUninstallPlan, now time.Time) ([]byte, error) {
	doc := struct {
		Schema int    `json:"schema"`
		Kind   string `json:"kind"`
		Time   string `json:"time"`
		Link   string `json:"link"`
		Target string `json:"target"`
		Tag    string `json:"tag"`
	}{
		Schema: 1,
		Kind:   "cli-uninstall-backup",
		Time:   now.UTC().Format(time.RFC3339),
		Link:   plan.LinkPath,
		Target: plan.LinkTarget,
		Tag:    plan.Tag,
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// writeLinkSidecar creates the sidecar file exclusively, writes data,
// sets the exact mode, and removes the partial file on failure.
func writeLinkSidecar(path string, data []byte) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(0o644); err != nil {
		return err
	}
	return nil
}

// reserveUniqueLinkBackup exclusively creates backupBase/<stamp>.
// <attempt> with the same bump-on-collision semantics as the harness
// uninstall: a candidate already holding a real directory bumps the
// attempt counter — a same-second rerun is ordinary — while anything
// else squatting on a candidate name is refused untouched.
func reserveUniqueLinkBackup(backupBase, stamp string) (string, error) {
	var lastErr error
	for attempt := 1; attempt <= 999; attempt++ {
		candidate := filepath.Join(backupBase, fmt.Sprintf("%s.%d", stamp, attempt))
		info, err := os.Lstat(candidate)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return "", &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s exists and is not a real directory — inspect it yourself and rerun", candidate)}}
			}
			lastErr = fmt.Errorf("%s already exists", candidate)
			continue
		}
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("checking %s: %v", candidate, err)
		}
		if err := os.Mkdir(candidate, 0o700); err != nil {
			if os.IsExist(err) {
				lastErr = err
				continue
			}
			return "", fmt.Errorf("creating the backup directory %s: %v", candidate, err)
		}
		return candidate, nil
	}
	return "", fmt.Errorf("could not reserve a unique backup directory under %s: %v", backupBase, lastErr)
}
