package orchestraupdate

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// checkRealDirChain walks the prefix components of an absolute path from
// the filesystem root down and refuses any EXISTING component that is a
// symbolic link or not a directory — the same read-only ancestor walk
// the legacy installer performs, so a symlinked HOME, ~/opt, ~/.local,
// or ~/.local/bin can never redirect this run's writes. Missing
// components are fine: they are created later, one level at a time,
// after this walk has passed.
func checkRealDirChain(abs string) error {
	if !filepath.IsAbs(abs) {
		return fmt.Errorf("internal: the path %s is not absolute", abs)
	}
	cur := string(filepath.Separator)
	for _, part := range strings.Split(filepath.Clean(abs), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("checking %s: %v", cur, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing: %s is a symbolic link — orchestra update never reads or writes through symlinked directories; pass the real path instead, or remove the link yourself", cur)
		}
		if !info.IsDir() {
			return fmt.Errorf("refusing: %s exists and is not a directory", cur)
		}
	}
	return nil
}

// ensureDirComponents creates the missing components of abs below the
// already-verified directory from, one level at a time with exclusive
// mkdir semantics: an existing component must be a real directory, and
// a component raced in between the check and the mkdir is re-inspected
// and refused unless it is a real directory. The mode is fixed (0755
// here); no umask surprise can make a staged path world-writable
// because the staging root itself is 0700.
func ensureDirComponents(from, abs string, mode os.FileMode) error {
	rel, err := filepath.Rel(from, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("internal: %s is not below %s", abs, from)
	}
	cur := filepath.Clean(from)
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		info, lerr := os.Lstat(cur)
		if lerr == nil {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return fmt.Errorf("refusing: %s exists and is not a real directory — orchestra update never creates or writes through symlinks; remove or repair it yourself", cur)
			}
			continue
		}
		if !os.IsNotExist(lerr) {
			return fmt.Errorf("checking %s: %v", cur, lerr)
		}
		if merr := os.Mkdir(cur, mode); merr != nil {
			if os.IsExist(merr) {
				info, lerr2 := os.Lstat(cur)
				if lerr2 != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
					return fmt.Errorf("refusing: %s appeared during this run and is not a real directory", cur)
				}
				continue
			}
			return fmt.Errorf("creating the directory %s: %v", cur, merr)
		}
	}
	return nil
}

// existingLink describes the command link state this run found: a
// recognized orchestra-managed symlink to a canonical prior bundle of
// the same platform, with a read-only assessment of that bundle's
// basic layout.
type existingLink struct {
	Tag         string
	BundleDir   string
	BinaryPath  string
	LayoutValid bool
	// LayoutReason explains an invalid layout; it is only set when
	// LayoutValid is false.
	LayoutReason string
}

// recognizeManagedTarget decides whether a symlink target is a
// canonical managed bundle binary path for the current platform: an
// absolute, clean path directly inside ~/opt, named
// orchestra-<tag>-<goos>-<goarch>/orchestra with a valid release tag
// for the SAME os/arch. Anything else — a relative path, a path under
// a different root, a nested directory, another platform, or a foreign
// name — is not recognized and is never touched.
func recognizeManagedTarget(target, optDir, goos, goarch string) (bundleDir, tag string, ok bool) {
	if !filepath.IsAbs(target) || filepath.Clean(target) != target {
		return "", "", false
	}
	if filepath.Base(target) != binaryName {
		return "", "", false
	}
	dir := filepath.Dir(target)
	if dir == optDir {
		return "", "", false
	}
	rel, err := filepath.Rel(optDir, dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", false
	}
	if strings.ContainsRune(rel, filepath.Separator) {
		return "", "", false
	}
	prefix := "orchestra-"
	suffix := "-" + goos + "-" + goarch
	if !strings.HasPrefix(rel, prefix) || !strings.HasSuffix(rel, suffix) {
		return "", "", false
	}
	tag = strings.TrimSuffix(strings.TrimPrefix(rel, prefix), suffix)
	if !validTag(tag) {
		return "", "", false
	}
	return dir, tag, true
}

// checkBundleLayout performs the read-only basic layout check of a
// managed bundle directory: a real directory holding a regular
// non-empty orchestra binary, a real kit/ directory, and a regular
// kit/agentsync.yaml marker. It is the same shape the packaged-kit
// resolver requires, applied to the managed layout.
func checkBundleLayout(bundleDir string) (bool, string) {
	info, err := os.Lstat(bundleDir)
	if err != nil {
		return false, fmt.Sprintf("the bundle directory cannot be read: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return false, "the bundle path is not a real directory"
	}
	bin := filepath.Join(bundleDir, binaryName)
	binfo, err := os.Lstat(bin)
	if err != nil {
		return false, fmt.Sprintf("the bundle binary %s cannot be read: %v", bin, err)
	}
	if !binfo.Mode().IsRegular() || binfo.Size() == 0 {
		return false, fmt.Sprintf("the bundle binary %s is not a regular non-empty file", bin)
	}
	kinfo, err := os.Lstat(filepath.Join(bundleDir, kitDirName))
	if err != nil {
		return false, fmt.Sprintf("the bundle kit directory cannot be read: %v", err)
	}
	if kinfo.Mode()&os.ModeSymlink != 0 || !kinfo.IsDir() {
		return false, "the bundle kit directory is not a real directory"
	}
	minfo, err := os.Lstat(filepath.Join(bundleDir, kitDirName, kitMarkerName))
	if err != nil {
		return false, fmt.Sprintf("the bundle kit marker cannot be read: %v", err)
	}
	if !minfo.Mode().IsRegular() {
		return false, "the bundle kit marker is not a regular file"
	}
	return true, ""
}

// inspectExistingLink reads the command link state read-only: no link
// means bootstrap, a recognized managed link means update, and
// anything else — a regular file, a directory, or an unrecognized
// symlink — is refused untouched, naming the exact path and the manual
// action.
func inspectExistingLink(linkPath, optDir, goos, goarch string) (*existingLink, error) {
	info, err := os.Lstat(linkPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("checking the command link %s: %v", linkPath, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return nil, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s exists and is not a symbolic link — this updater never clobbers unknown files; move it aside yourself (mv '%s' '%s.keep') and rerun if you want orchestra update to manage the command", linkPath, linkPath, linkPath)}}
	}
	target, err := os.Readlink(linkPath)
	if err != nil {
		return nil, fmt.Errorf("reading the existing symlink %s: %v", linkPath, err)
	}
	bundleDir, tag, ok := recognizeManagedTarget(target, optDir, goos, goarch)
	if !ok {
		return nil, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: the existing command link %s -> %s is not a recognized orchestra-managed link (expected an absolute path directly under %s naming an orchestra-<tag>-<goos>-<goarch> bundle for this same platform) — remove it yourself (rm '%s') and rerun if you want orchestra update to manage the command", linkPath, target, optDir, linkPath)}}
	}
	layoutValid, reason := checkBundleLayout(bundleDir)
	return &existingLink{
		Tag:          tag,
		BundleDir:    bundleDir,
		BinaryPath:   target,
		LayoutValid:  layoutValid,
		LayoutReason: reason,
	}, nil
}

// firstExecutableOnPath finds the first directory on the given PATH
// holding an executable regular entry named name, following symlinks
// exactly like a shell's PATH lookup does; it returns "" when none
// exists. The returned path is the candidate inside the PATH directory,
// never the symlink's resolved target.
func firstExecutableOnPath(pathEnv, name string) string {
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		info, err := os.Stat(candidate)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return candidate
	}
	return ""
}

// linkHitAllowed reports whether a PATH hit is one of this run's own
// managed command paths (the link itself, the recognized prior
// bundle's binary, or their symlink-resolved forms) rather than a
// foreign command this run would silently shadow. A hit that is a
// foreign symlink ALIASING the managed link or the prior binary is
// intentionally allowed, not refused: it already resolves to managed
// state, so it is a user convenience, not a shadow — an alias through
// the managed link follows the swap to the new bundle, while a direct
// alias of the prior binary keeps serving that same managed bundle.
// Every other hit is foreign and refused.
func linkHitAllowed(hit, linkPath string, old *existingLink) bool {
	allowed := map[string]bool{linkPath: true}
	if old != nil {
		allowed[old.BinaryPath] = true
	}
	for p := range allowed {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			allowed[real] = true
		}
	}
	if allowed[hit] {
		return true
	}
	if real, err := filepath.EvalSymlinks(hit); err == nil && allowed[real] {
		return true
	}
	return false
}

// pathHasDir reports whether dir appears as an entry on the given PATH.
func pathHasDir(pathEnv, dir string) bool {
	for _, entry := range filepath.SplitList(pathEnv) {
		if entry == "" {
			continue
		}
		if filepath.Clean(entry) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

// randomToken returns 8 bytes of crypto-random hex for this run's
// private scratch names.
func randomToken() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// publishBundle moves the verified staged bundle into its final managed
// path with reserve-then-populate semantics, exactly like the legacy
// installer: ONE exclusive mkdir reserves the exact bundle path, so
// anything that exists there — a file, a directory, or a symlink,
// even one created concurrently — refuses the run and the path itself
// can never be clobbered; the entries are then renamed in one by one,
// each refused if anything already occupies its target; the published
// layout is re-verified before the run may claim success. Nothing
// pre-existing is ever read, merged, or replaced. A failure after
// entries moved in deletes NOTHING under the reserved path (the
// already-moved entries cannot be told apart from raced-in data at
// every depth); a still-empty reserve is removed with rmdir, which
// cannot touch data.
func publishBundle(stagedTop, destDir string) error {
	if err := os.Mkdir(destDir, 0o700); err != nil {
		if os.IsExist(err) {
			return &RefusedError{Reasons: []string{fmt.Sprintf("could not reserve the bundle path %s — something already exists there (perhaps created after this run started); move it aside yourself and rerun; nothing was overwritten", destDir)}}
		}
		return fmt.Errorf("reserving the bundle path %s: %v (nothing was overwritten)", destDir, err)
	}
	var moved []string
	fail := func(err error) error {
		if len(moved) == 0 {
			// The reserve is still this run's own empty artifact; rmdir
			// refuses a directory that contains anything, so raced-in
			// data cannot be taken with it.
			if rerr := os.Remove(destDir); rerr != nil {
				return fmt.Errorf("%v; the reserved directory %s could not be removed (it is not empty or permissions refused) — it was left in place; inspect it by hand and rerun", err, destDir)
			}
			return err
		}
		return fmt.Errorf("%v; nothing under %s was deleted — the entries this run already moved in (%s) stay there for manual inspection; remove or keep them yourself, then rerun", err, destDir, strings.Join(moved, ", "))
	}
	for _, name := range []string{binaryName, kitDirName, sumsFileName} {
		src := filepath.Join(stagedTop, name)
		if _, serr := os.Lstat(src); serr != nil {
			return fail(fmt.Errorf("the staged bundle is missing %s: %v", name, serr))
		}
		dst := filepath.Join(destDir, name)
		if _, derr := os.Lstat(dst); derr == nil {
			return fail(fmt.Errorf("refusing to publish '%s' into %s: something already exists there — the reserved directory was not empty; inspect it by hand", name, destDir))
		} else if !os.IsNotExist(derr) {
			return fail(fmt.Errorf("checking %s: %v", dst, derr))
		}
		if rerr := os.Rename(src, dst); rerr != nil {
			return fail(fmt.Errorf("moving '%s' into %s: %v", name, destDir, rerr))
		}
		moved = append(moved, name)
	}
	// Re-verify the published layout before claiming success.
	if info, err := os.Lstat(filepath.Join(destDir, binaryName)); err != nil || !info.Mode().IsRegular() {
		return fail(fmt.Errorf("publication check failed: %s is not a regular file", filepath.Join(destDir, binaryName)))
	}
	if info, err := os.Lstat(filepath.Join(destDir, kitDirName)); err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fail(fmt.Errorf("publication check failed: %s is not a real directory", filepath.Join(destDir, kitDirName)))
	}
	if info, err := os.Lstat(filepath.Join(destDir, kitDirName, kitMarkerName)); err != nil || !info.Mode().IsRegular() {
		return fail(fmt.Errorf("publication check failed: %s is not a regular file", filepath.Join(destDir, kitDirName, kitMarkerName)))
	}
	if err := os.Chmod(destDir, 0o755); err != nil {
		return fmt.Errorf("the bundle IS published at %s, but its directory permission could not be set — finish it by hand: chmod 0755 '%s' (%v)", destDir, destDir, err)
	}
	return nil
}

// createOrSwapLink puts the new bundle's binary behind the command link:
//
//   - no link existed (bootstrap): the ~/.local chain is created one
//     level at a time and the link is created with plain Symlink, which
//     refuses any raced-in occupant;
//   - a recognized prior managed link: the swap is an atomic rename of a
//     freshly verified temporary symlink over the old link — the RENAME
//     itself is atomic, so the command never breaks: it either keeps
//     working through the old bundle or points at the new one. This is
//     documented best-effort, NOT compare-and-swap: the old target is
//     re-read immediately before the rename and the link is re-verified
//     after it, but the window between recheck and rename cannot be
//     closed with Go's standard library (no renameat2, no conditional
//     link replacement), so a same-UID writer racing in that instant
//     can have its concurrent change overwritten — accepted by operator
//     decision, never claimed safe. Any drift observed BEFORE the
//     rename is refused with the old link preserved; a postcheck
//     failure after the rename is reported for hand inspection;
//   - anything else — a file, a directory, a foreign or raced-in
//     symlink — is refused, never clobbered.
func createOrSwapLink(home, linkDir, linkPath, newBin string, old *existingLink) (created, swapped bool, err error) {
	if err := ensureDirComponents(home, linkDir, 0o755); err != nil {
		return false, false, err
	}
	info, lerr := os.Lstat(linkPath)
	switch {
	case lerr != nil && os.IsNotExist(lerr):
		if old != nil {
			return false, false, fmt.Errorf("refusing: the command link %s disappeared during this run — the new bundle IS published at %s; rerun orchestra update to retry the link", linkPath, newBin)
		}
		if serr := os.Symlink(newBin, linkPath); serr != nil {
			if os.IsExist(serr) {
				return false, false, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: something appeared at %s during this run — the new bundle IS published at %s; inspect the path and rerun", linkPath, newBin)}}
			}
			return false, false, fmt.Errorf("creating the command link %s: %v (the new bundle IS published at %s; create the link by hand if you still want it: ln -s '%s' '%s')", linkPath, serr, newBin, newBin, linkPath)
		}
		got, rerr := os.Readlink(linkPath)
		if rerr != nil || got != newBin {
			return false, false, fmt.Errorf("verifying the command link this run just created at %s failed (it points at %q, expected %q) — inspect it by hand; the new bundle IS published at %s", linkPath, got, newBin, newBin)
		}
		return true, false, nil
	case lerr != nil:
		return false, false, fmt.Errorf("checking the command link %s: %v", linkPath, lerr)
	case info.Mode()&os.ModeSymlink == 0:
		return false, false, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s exists and is not a symbolic link — it appeared or changed during this run; the new bundle IS published at %s; move it aside yourself and rerun", linkPath, newBin)}}
	}
	cur, err := os.Readlink(linkPath)
	if err != nil {
		return false, false, fmt.Errorf("reading the command link %s: %v (the old link was preserved; the new bundle IS published at %s)", linkPath, err, newBin)
	}
	if old == nil {
		return false, false, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: a symbolic link appeared at %s during this run (-> %s) — it was not touched; the new bundle IS published at %s; remove the link yourself and rerun", linkPath, cur, newBin)}}
	}
	if cur != old.BinaryPath {
		return false, false, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: the command link %s changed during this run (now -> %s, preflight saw -> %s) — it was not touched; the new bundle IS published at %s; inspect it and rerun", linkPath, cur, old.BinaryPath, newBin)}}
	}
	// Atomic swap: temporary link, verified, then renamed over the old
	// one. The old link keeps working until the rename lands.
	token, terr := randomToken()
	if terr != nil {
		return false, false, fmt.Errorf("generating a scratch name for the link swap: %v (the old link was preserved; the new bundle IS published at %s)", terr, newBin)
	}
	tmp := filepath.Join(linkDir, ".orchestra-link-new-"+token)
	if serr := os.Symlink(newBin, tmp); serr != nil {
		return false, false, fmt.Errorf("creating the temporary link for the swap: %v (the old link was preserved; the new bundle IS published at %s)", serr, newBin)
	}
	removeTmp := func() {
		if ti, terr := os.Lstat(tmp); terr == nil && ti.Mode()&os.ModeSymlink != 0 {
			if got, rerr := os.Readlink(tmp); rerr == nil && got == newBin {
				_ = os.Remove(tmp)
			}
		}
	}
	if got, gerr := os.Readlink(tmp); gerr != nil || got != newBin {
		removeTmp()
		return false, false, fmt.Errorf("the temporary swap link %s does not point at this run's binary (verifying failed) — the old link was preserved; the new bundle IS published at %s", tmp, newBin)
	}
	if cur2, cerr := os.Readlink(linkPath); cerr != nil || cur2 != old.BinaryPath {
		removeTmp()
		return false, false, fmt.Errorf("the command link %s changed during the swap (now -> %q, expected %q) — the old link was preserved; the new bundle IS published at %s; inspect it and rerun", linkPath, cur2, old.BinaryPath, newBin)
	}
	if rerr := os.Rename(tmp, linkPath); rerr != nil {
		removeTmp()
		return false, false, fmt.Errorf("swapping the command link: %v — the OLD link was preserved and still works; the new bundle IS published at %s; swap it by hand if you want it: ln -sfn '%s' '%s'", rerr, newBin, newBin, linkPath)
	}
	got, gerr := os.Readlink(linkPath)
	if gerr != nil || got != newBin {
		return false, false, fmt.Errorf("verifying the swapped command link %s failed (it points at %q, expected %q) — inspect it by hand; the new bundle IS published at %s", linkPath, got, newBin, newBin)
	}
	return false, true, nil
}
