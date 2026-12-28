// Package orchestraupdate implements "orchestra update": an anonymous,
// public-HTTPS-only updater that installs the latest stable release of
// the public repository jvmazagao/orchestra into the managed layout under
// the user's HOME — ~/opt/orchestra-<tag>-<goos>-<goarch>/ holding the
// orchestra executable, its kit/, and the bundle's own SHA256SUMS — and
// atomically switches the ~/.local/bin/orchestra command link to the
// new bundle's binary.
//
// The whole command is fail-closed and no-force, under one safety
// contract for public releases:
//
//   - Network: exactly one anonymous GitHub API call
//     (GET /repos/jvmazagao/orchestra/releases/latest) over public
//     HTTPS, then downloads of exactly two release assets — the platform
//     tarball orchestra-<tag>-<goos>-<goarch>.tar.gz and
//     orchestra-<tag>-SHA256SUMS — from their official release asset
//     URLs. No gh, no tokens, no Authorization header, no .netrc. Every
//     URL and every redirect hop must stay HTTPS on an allowlisted
//     GitHub host; every response is size- and time-bounded. A private
//     repository, a missing release, or an auth demand is a clear error
//     suggesting bootstrap/manual download, never a private-auth
//     fallback.
//   - Release integrity: only a stable release (draft and prerelease
//     flags rejected) with a v1.2.3-style tag is accepted. The tarball's
//     SHA-256 must match exactly one SHA256SUMS entry from the SAME
//     release — same-release integrity, not a signature: a compromised
//     release publisher is not covered. The extracted bundle must also
//     carry its own stage SHA256SUMS listing every packaged file, and
//     every extracted file must match it, and the extracted kit/ must
//     pass kit.Validate. The downloaded binary is never executed.
//   - Extraction: Go standard library tar/gzip only. Only regular
//     files and directories are accepted — symlinks, hardlinks, and
//     special entries abort; so do duplicate entries, ".." or absolute
//     or empty path components, entries outside the one expected bundle
//     root, and per-file/total/entry-count bounds. Fixed safe modes are
//     always used (never the archive's mode bits).
//   - Publication: everything downloads and extracts into a private
//     staging directory under ~/opt (same filesystem as the target).
//     The bundle path is then reserved with a single exclusive mkdir
//     that refuses ANY existing entry, populated by renames that refuse
//     per-entry collisions, re-verified, and finally chmod 0755. The
//     command link is created only when absent (a plain Symlink, which
//     refuses any raced-in occupant), and — an explicit, documented
//     best-effort decision — replaced by an atomic rename swap when
//     the existing symlink is a recognized orchestra-managed link to a
//     canonical prior bundle of the same platform with a valid layout.
//     The swap is NOT compare-and-swap and never claims to be: the
//     link's target is re-read immediately before the rename and the
//     link is re-verified after it, but Go's standard library offers no
//     conditional replacement (no renameat2, no unlink-by-descriptor),
//     so a same-UID writer racing in the unclosable window between the
//     recheck and the rename can have its concurrent change
//     overwritten. That window is accepted by operator decision, not
//     papered over. An unknown file, an unrecognized symlink, a
//     damaged prior bundle behind a recognized link (refused before
//     any network call or write, for every release), or a different
//     'orchestra' earlier on PATH is refused, never clobbered; on
//     every observed failure the old link is preserved.
//     No symlinked ancestor is ever written through.
//   - The previous bundle is NEVER deleted. Race-free tree deletion
//     cannot be built from Go's standard-library path APIs (no
//     unlink-by-descriptor, no renameat2; every verified removal is
//     check-then-act on a name), and a prior bundle is user-managed
//     state, so every update keeps the old directory in place and
//     reports it, leaving inspection and removal entirely to the user
//     once the new link is confirmed working — the updater never
//     verifies old bundle contents, so it never suggests a deletion
//     command for them. What this
//     updater does remove is only its own per-run scratch: the private
//     staging directory, deleted by a type-checked descent that
//     rechecks every entry immediately before acting, requires each
//     directory to be observed empty before its rmdir, aborts on
//     every anomaly (a raced-in symlink, a special file, an unexpected
//     entry) preserving everything, and warns when it could not
//     finish. os.RemoveAll appears nowhere.
//   - Shell rc files and the PATH are never edited; when
//     ~/.local/bin is not on PATH the command prints the export line
//     for the user to add themselves.
package orchestraupdate

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"

	"agentkit/internal/kit"
)

// Phase is one coarse progress phase of an update run — the
// vocabulary a caller renders however it likes, because this package
// itself never prints. PhaseChecking is the run's initial state: a
// caller that wants an initial line renders it BEFORE Run begins,
// and Run signals only the transitions that follow, each exactly
// once, synchronously on the calling goroutine — PhaseDownloading
// immediately before the release assets are fetched, PhaseInstalling
// immediately before the bundle is extracted, verified, published,
// and linked. An already-up-to-date run signals nothing, and a run
// that fails signals only the phases it actually reached.
type Phase int

const (
	PhaseChecking Phase = iota
	PhaseDownloading
	PhaseInstalling
)

type Options struct {
	Home string

	Goos, Goarch string

	APIBaseURL string

	ExtraHosts []string

	HTTPClient *http.Client

	Path string

	// OnPhase, when non-nil, receives the run's phase transitions
	// (see Phase). Optional and purely informational: nil changes no
	// behavior, and a callback only observes — it can slow a run, but
	// never reorder or cancel one.
	OnPhase func(Phase)
}

type Result struct {
	Already bool

	Tag string

	BundleDir string

	LinkPath string

	LinkTarget string

	LinkCreated bool

	LinkSwapped bool

	OldBundleDir string

	PathMissing bool

	Notices []string
}

type KitInvalidError struct{ Problems []error }

func (e *KitInvalidError) Error() string {
	return fmt.Sprintf("the kit inside the downloaded bundle is invalid: %d problem%s", len(e.Problems), pluralS(len(e.Problems)))
}

type RefusedError struct{ Reasons []string }

func (e *RefusedError) Error() string {
	return fmt.Sprintf("refusing to update: %d reason%s", len(e.Reasons), pluralS(len(e.Reasons)))
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

const (
	binaryName = "orchestra"

	kitDirName = "kit"

	kitMarkerName = "agentsync.yaml"

	sumsFileName = "SHA256SUMS"

	defaultAPIBaseURL = "https://api.github.com"

	stagingPrefix = ".orchestra-update-"
)

var tagPattern = regexp.MustCompile(`^v[0-9][A-Za-z0-9._+-]{0,62}$`)

func validTag(tag string) bool {
	return len(tag) <= 64 && tagPattern.MatchString(tag)
}

func bundleDirName(tag, goos, goarch string) string {
	return "orchestra-" + tag + "-" + goos + "-" + goarch
}

var supportedPlatforms = map[string]bool{
	"darwin/amd64": true,
	"darwin/arm64": true,
	"linux/amd64":  true,
	"linux/arm64":  true,
}

func (o Options) withDefaults() Options {
	if o.Goos == "" {
		o.Goos = runtime.GOOS
	}
	if o.Goarch == "" {
		o.Goarch = runtime.GOARCH
	}
	if o.APIBaseURL == "" {
		o.APIBaseURL = defaultAPIBaseURL
	}
	return o
}

// phase signals one phase transition to the caller's callback, if any.
func (o Options) phase(p Phase) {
	if o.OnPhase != nil {
		o.OnPhase(p)
	}
}

// RetentionNoticePrefix opens the kept-previous-bundle notice Run
// appends when an update leaves a prior bundle in place — the one
// warning a quiet default still renders, in a shorter actionable form,
// while a verbose rendering prints the notice verbatim. The prefix is
// the shared marker that lets a renderer tell the two apart without
// truncating arbitrary notice text.
const RetentionNoticePrefix = "the previous bundle "

func checkPlatform(goos, goarch string) error {
	if !supportedPlatforms[goos+"/"+goarch] {
		return fmt.Errorf("no orchestra release bundle exists for %s/%s — the published releases cover darwin/amd64, darwin/arm64, linux/amd64, and linux/arm64 only", goos, goarch)
	}
	return nil
}

func Run(o Options) (res *Result, finalErr error) {
	o = o.withDefaults()

	if err := checkPlatform(o.Goos, o.Goarch); err != nil {
		return nil, err
	}
	if o.Home == "" {
		return nil, errors.New("the home directory is not set; orchestra update manages only ~/opt and ~/.local/bin under HOME and never writes anywhere else")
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
		return nil, fmt.Errorf("refusing: the home directory %s is not a real directory — orchestra update never writes through symlinks", home)
	}

	optDir := filepath.Join(home, "opt")
	linkDir := filepath.Join(home, ".local", "bin")
	linkPath := filepath.Join(linkDir, binaryName)

	if err := checkRealDirChain(optDir); err != nil {
		return nil, err
	}
	if err := checkRealDirChain(linkDir); err != nil {
		return nil, err
	}

	old, err := inspectExistingLink(linkPath, optDir, o.Goos, o.Goarch)
	if err != nil {
		return nil, err
	}

	if old != nil && !old.LayoutValid {
		return nil, &RefusedError{Reasons: []string{fmt.Sprintf("the command link %s points at the managed bundle %s, which is not in a valid state (%s) — refusing to update on top of a damaged prior bundle for any release; inspect it, then move it aside yourself (mv '%s' '%s.old') and rerun; nothing was touched", linkPath, old.BundleDir, old.LayoutReason, old.BundleDir, old.BundleDir)}}
	}
	if o.Path != "" {
		if hit := firstExecutableOnPath(o.Path, binaryName); hit != "" && !linkHitAllowed(hit, linkPath, old) {
			return nil, &RefusedError{Reasons: []string{fmt.Sprintf("an 'orchestra' command already resolves earlier on your PATH at %s — refusing to silently replace or shadow it; remove or rename that command yourself first if you want the managed one at %s", hit, linkPath)}}
		}
	}

	rel, err := fetchLatestRelease(o)
	if err != nil {
		return nil, fmt.Errorf("checking the latest release: %v", err)
	}
	if rel.Draft || rel.Prerelease {
		return nil, fmt.Errorf("the latest release of jvmazagao/orchestra (tag %q) is flagged draft=%v prerelease=%v — only stable, published releases are ever installed (GitHub's /releases/latest normally returns only non-draft, non-prerelease releases, so this is unexpected); inspect the repository's Releases page yourself", rel.Tag, rel.Draft, rel.Prerelease)
	}
	if !validTag(rel.Tag) {
		return nil, fmt.Errorf("the latest release's tag %q is not a valid orchestra release tag — expected 'v' followed by a digit (v1.2.3 style), the exact charset the release packaging enforces; refusing", rel.Tag)
	}
	newTag := rel.Tag
	topName := bundleDirName(newTag, o.Goos, o.Goarch)
	tarballName := topName + ".tar.gz"
	sumsName := "orchestra-" + newTag + "-" + sumsFileName
	tarAsset, sumsAsset, err := findAssets(rel, tarballName, sumsName)
	if err != nil {
		return nil, err
	}

	bundleDir := filepath.Join(optDir, topName)
	newBin := filepath.Join(bundleDir, binaryName)

	if old != nil && old.Tag == newTag {
		return &Result{
			Already:      true,
			Tag:          newTag,
			BundleDir:    old.BundleDir,
			LinkPath:     linkPath,
			LinkTarget:   old.BinaryPath,
			OldBundleDir: old.BundleDir,
			PathMissing:  !pathHasDir(o.Path, linkDir),
		}, nil
	}

	if _, err := os.Lstat(bundleDir); err == nil {
		return nil, &RefusedError{Reasons: []string{fmt.Sprintf("the bundle path %s already exists — refusing to overwrite it; inspect it, then move it aside yourself (mv '%s' '%s.old') or remove it, and rerun", bundleDir, bundleDir, bundleDir)}}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("checking the bundle path %s: %v", bundleDir, err)
	}

	if err := ensureDirComponents(home, optDir, 0o755); err != nil {
		return nil, err
	}
	staging, err := os.MkdirTemp(optDir, stagingPrefix)
	if err != nil {
		return nil, fmt.Errorf("creating a staging directory under %s: %v (nothing was written elsewhere)", optDir, err)
	}
	res = &Result{
		Tag:        newTag,
		BundleDir:  bundleDir,
		LinkPath:   linkPath,
		LinkTarget: newBin,
	}
	if old != nil {
		res.OldBundleDir = old.BundleDir
	}

	defer func() {
		if rerr := removeVerifiedTree(staging); rerr != nil {
			warn := fmt.Sprintf("could not fully clean up this run's staging directory %s: %v — it was left in place; inspect it and remove it yourself", staging, rerr)
			if finalErr != nil {
				finalErr = errors.Join(finalErr, errors.New(warn))
				return
			}
			res.Notices = append(res.Notices, warn)
		}
	}()

	o.phase(PhaseDownloading)
	sumsData, err := fetchAsset(o, sumsAsset, sumsMaxBytes)
	if err != nil {
		finalErr = fmt.Errorf("downloading %s: %v — nothing was installed", sumsName, err)
		return
	}
	tarballPath := filepath.Join(staging, tarballName)
	if _, tarSum, err := fetchAssetToFile(o, tarAsset, tarballMaxBytes, tarballPath); err != nil {
		finalErr = fmt.Errorf("downloading %s: %v — nothing was installed", tarballName, err)
		return
	} else {
		sums, perr := parseSums(sumsData, sumsName)
		if perr != nil {
			finalErr = fmt.Errorf("%v — nothing was installed", perr)
			return
		}
		wantSum, werr := tarballHashFromSums(sums, tarballName, newTag)
		if werr != nil {
			finalErr = fmt.Errorf("%v — nothing was installed", werr)
			return
		}
		if tarSum != wantSum {
			finalErr = fmt.Errorf("SHA-256 mismatch for %s — the downloaded tarball does not match the release's checksum manifest (downloaded %s, the manifest says %s); nothing was installed; rerun, and if it persists inspect the repository's release by hand", tarballName, tarSum, wantSum)
			return
		}
	}

	o.phase(PhaseInstalling)
	extractDir := filepath.Join(staging, "extract")
	if err := os.Mkdir(extractDir, 0o755); err != nil {
		finalErr = fmt.Errorf("creating the extraction directory under the staging area: %v", err)
		return
	}
	if err := extractTarGz(tarballPath, extractDir, topName); err != nil {
		finalErr = fmt.Errorf("%v — nothing was installed", err)
		return
	}
	topDir := filepath.Join(extractDir, topName)
	if err := verifyExtractedBundle(topDir); err != nil {
		finalErr = fmt.Errorf("%v — nothing was installed", err)
		return
	}
	if problems := kit.Validate(filepath.Join(topDir, kitDirName)); len(problems) > 0 {
		finalErr = &KitInvalidError{Problems: problems}
		return
	}

	if err := os.Chmod(filepath.Join(topDir, binaryName), 0o755); err != nil {
		finalErr = fmt.Errorf("setting the executable permission on the downloaded binary: %v", err)
		return
	}

	if err := publishBundle(topDir, bundleDir); err != nil {
		finalErr = err
		return
	}
	created, swapped, err := createOrSwapLink(home, linkDir, linkPath, newBin, old)
	if err != nil {
		finalErr = err
		return
	}
	res.LinkCreated, res.LinkSwapped = created, swapped
	if info, err := os.Lstat(newBin); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		finalErr = fmt.Errorf("the new command link is in place but %s is not a regular non-empty file — inspect %s by hand; nothing else was changed", newBin, linkPath)
		return
	}

	if old != nil && old.BundleDir != bundleDir {
		res.Notices = append(res.Notices, fmt.Sprintf("%s%s was kept — this updater never deletes a prior version (race-free deletion cannot be guaranteed with Go's standard-library APIs) and does not verify old bundle contents, so it offers no deletion command for it: once you have confirmed the new version runs via %s, inspect the old directory yourself and remove it yourself if you no longer want it", RetentionNoticePrefix, old.BundleDir, linkPath))
	}
	res.PathMissing = !pathHasDir(o.Path, linkDir)
	return res, nil
}
