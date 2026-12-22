package orchestraupdate

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testGoos   = "darwin"
	testGoarch = "arm64"
)

func updateOpts(base Options, home, path string) Options {
	base.Home = home
	base.Goos = testGoos
	base.Goarch = testGoarch
	base.Path = path
	return base
}

func isRefused(err error) (*RefusedError, bool) {
	var refused *RefusedError
	if errors.As(err, &refused) {
		return refused, true
	}
	return nil, false
}

func tarballForFiles(t *testing.T, tag string, files map[string]string) []byte {
	t.Helper()
	top := bundleDirName(tag, testGoos, testGoarch)
	var lines []string
	for _, rel := range sortedKeys(files) {
		sum := sha256.Sum256([]byte(files[rel]))
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+rel)
	}
	sums := strings.Join(lines, "\n") + "\n"
	entries := []tarEntry{{name: top + "/", typeflag: tar.TypeDir}}
	for _, rel := range sortedKeys(files) {
		entries = append(entries, tarEntry{name: top + "/" + rel, typeflag: tar.TypeReg, data: []byte(files[rel])})
	}
	entries = append(entries, tarEntry{name: top + "/" + sumsFileName, typeflag: tar.TypeReg, data: []byte(sums)})
	return buildTarGz(t, entries)
}

func TestUpdateFreshBootstrap(t *testing.T) {
	home := realTemp(t)
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
	res, err := Run(updateOpts(base, home, ""))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Already || !res.LinkCreated || res.LinkSwapped || res.Tag != "v0.9.1" {
		t.Fatalf("Result = %+v, want a fresh v0.9.1 install with a created link", res)
	}
	bundleDir := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64")
	if res.BundleDir != bundleDir {
		t.Fatalf("BundleDir = %q, want %q", res.BundleDir, bundleDir)
	}
	checkLstat(t, bundleDir, lstatShape{dir: true, perm0o755: true})
	bin := filepath.Join(bundleDir, binaryName)
	checkLstat(t, bin, lstatShape{regular: true, nonEmpty: true, perm0o755: true})
	checkLstat(t, filepath.Join(bundleDir, kitDirName, kitMarkerName), lstatShape{regular: true})
	checkLstat(t, filepath.Join(bundleDir, sumsFileName), lstatShape{regular: true})
	linkPath := filepath.Join(home, ".local", "bin", binaryName)
	checkLstat(t, linkPath, lstatShape{symlink: true})
	if got, rerr := os.Readlink(linkPath); rerr != nil || got != bin {
		t.Fatalf("link = %q (err=%v), want %q", got, rerr, bin)
	}
	if !res.PathMissing {
		t.Fatal("PathMissing = false with an empty PATH, want true")
	}
	noStagingLeft(t, home, "orchestra-v0.9.1-darwin-arm64")
}

func TestUpdateSwapsLinkAndKeepsOldBundle(t *testing.T) {
	home := realTemp(t)
	oldDir := installFakeBundle(t, home, "v0.8.0", true)
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
	linkDir := filepath.Join(home, ".local", "bin")
	res, err := Run(updateOpts(base, home, linkDir))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Already || res.LinkCreated || !res.LinkSwapped {
		t.Fatalf("Result = %+v, want a swapped link", res)
	}
	if res.OldBundleDir != oldDir {
		t.Fatalf("OldBundleDir = %q, want %q", res.OldBundleDir, oldDir)
	}
	if res.PathMissing {
		t.Fatal("PathMissing = true with the link dir on PATH, want false")
	}
	newBin := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64", binaryName)
	if got, rerr := os.Readlink(filepath.Join(linkDir, binaryName)); rerr != nil || got != newBin {
		t.Fatalf("link = %q (err=%v), want %q", got, rerr, newBin)
	}

	checkLstat(t, oldDir, lstatShape{dir: true})
	checkLstat(t, filepath.Join(oldDir, binaryName), lstatShape{regular: true})
	if !hasNotice(res, "was kept") {
		t.Fatalf("Result notices = %v, want a kept-old-bundle warning", res.Notices)
	}
	noStagingLeft(t, home, "orchestra-v0.8.0-darwin-arm64", "orchestra-v0.9.1-darwin-arm64")
}

func TestUpdateAlreadyUpToDate(t *testing.T) {
	home := realTemp(t)
	oldDir := installFakeBundle(t, home, "v0.9.1", true)
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
	linkDir := filepath.Join(home, ".local", "bin")
	res, err := Run(updateOpts(base, home, linkDir))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.Already || res.Tag != "v0.9.1" {
		t.Fatalf("Result = %+v, want already-up-to-date v0.9.1", res)
	}

	if got, rerr := os.Readlink(filepath.Join(linkDir, binaryName)); rerr != nil || got != filepath.Join(oldDir, binaryName) {
		t.Fatalf("link = %q (err=%v), want %q", got, rerr, filepath.Join(oldDir, binaryName))
	}
	checkLstat(t, oldDir, lstatShape{dir: true})
	noStagingLeft(t, home, "orchestra-v0.9.1-darwin-arm64")
}

// TestUpdateRefusesDamagedPriorBundle pins the fail-closed preflight
// rule: a recognized managed link whose prior bundle is not in a
// valid state is refused for EVERY latest tag — before any network
// call (the API counter stays at zero) and before any write (no
// staging scratch, no new bundle; the old link and the damaged
// directory are preserved untouched).
func TestUpdateRefusesDamagedPriorBundle(t *testing.T) {
	t.Run("different latest tag", func(t *testing.T) {
		home := realTemp(t)
		oldDir := installFakeBundle(t, home, "v0.8.0", true)

		if err := os.Remove(filepath.Join(oldDir, kitDirName, kitMarkerName)); err != nil {
			t.Fatalf("remove the kit marker: %v", err)
		}
		calls := 0
		base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1", apiCalls: &calls})
		res, err := Run(updateOpts(base, home, ""))
		refused, ok := isRefused(err)
		if !ok || !strings.Contains(strings.Join(refused.Reasons, "; "), "not in a valid state") {
			t.Fatalf("Run error = %v, want a damaged-prior-bundle refusal", err)
		}
		if res != nil {
			t.Fatalf("Result = %+v, want nil", res)
		}
		if calls != 0 {
			t.Fatalf("the GitHub API was called %d time(s), want 0 — the refusal must be decided before any network call", calls)
		}
		noStagingLeft(t, home, "orchestra-v0.8.0-darwin-arm64")
		checkLstat(t, oldDir, lstatShape{dir: true})
		if got, rerr := os.Readlink(filepath.Join(home, ".local", "bin", binaryName)); rerr != nil || got != filepath.Join(oldDir, binaryName) {
			t.Fatalf("link = %q (err=%v), still want the old target %q", got, rerr, filepath.Join(oldDir, binaryName))
		}
	})
	t.Run("same latest tag", func(t *testing.T) {
		home := realTemp(t)
		oldDir := installFakeBundle(t, home, "v0.8.0", true)
		if err := os.Remove(filepath.Join(oldDir, kitDirName, kitMarkerName)); err != nil {
			t.Fatalf("remove the kit marker: %v", err)
		}
		calls := 0
		base, _ := newReleaseServer(t, releaseFixture{tag: "v0.8.0", apiCalls: &calls})
		res, err := Run(updateOpts(base, home, ""))
		refused, ok := isRefused(err)
		if !ok || !strings.Contains(strings.Join(refused.Reasons, "; "), "not in a valid state") {
			t.Fatalf("Run error = %v, want a damaged-prior-bundle refusal", err)
		}
		if res != nil {
			t.Fatalf("Result = %+v, want nil", res)
		}
		if calls != 0 {
			t.Fatalf("the GitHub API was called %d time(s), want 0 — the refusal must be decided before any network call", calls)
		}
		noStagingLeft(t, home, "orchestra-v0.8.0-darwin-arm64")
		checkLstat(t, oldDir, lstatShape{dir: true})
		if got, rerr := os.Readlink(filepath.Join(home, ".local", "bin", binaryName)); rerr != nil || got != filepath.Join(oldDir, binaryName) {
			t.Fatalf("link = %q (err=%v), still want the old target %q", got, rerr, filepath.Join(oldDir, binaryName))
		}
	})
}

func TestUpdateRefusesUnrecognizedLink(t *testing.T) {
	home := realTemp(t)
	linkDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Symlink("/usr/local/bin/orchestra", filepath.Join(linkDir, binaryName)); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
	_, err := Run(updateOpts(base, home, ""))
	refused, ok := isRefused(err)
	if !ok || !strings.Contains(strings.Join(refused.Reasons, "; "), "not a recognized orchestra-managed link") {
		t.Fatalf("Run error = %v, want an unrecognized-link refusal", err)
	}
	if got, rerr := os.Readlink(filepath.Join(linkDir, binaryName)); rerr != nil || got != "/usr/local/bin/orchestra" {
		t.Fatalf("the unrecognized link was touched: now %q (err=%v)", got, rerr)
	}
	checkLstat(t, filepath.Join(home, "opt"), lstatShape{absent: true})
}

func TestUpdateRefusesForeignFileAtLink(t *testing.T) {
	home := realTemp(t)
	linkDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	linkPath := filepath.Join(linkDir, binaryName)
	if err := os.WriteFile(linkPath, []byte("user's own"), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
	_, err := Run(updateOpts(base, home, ""))
	if _, ok := isRefused(err); !ok {
		t.Fatalf("Run error = %v, want RefusedError", err)
	}
	data, rerr := os.ReadFile(linkPath)
	if rerr != nil || string(data) != "user's own" {
		t.Fatalf("the user's file was clobbered (err=%v)", rerr)
	}
}

func TestUpdatePrivateOrMissingRepo(t *testing.T) {
	home := realTemp(t)
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1", apiStatus: http.StatusNotFound})
	_, err := Run(updateOpts(base, home, ""))
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "anonymous-only") {
		t.Fatalf("Run error = %v, want a 404 message naming the anonymous-only design and bootstrap", err)
	}
	checkLstat(t, filepath.Join(home, "opt"), lstatShape{absent: true})
}

func TestUpdateRefusesDraftAndPrerelease(t *testing.T) {
	for _, flags := range []struct {
		name       string
		draft      bool
		prerelease bool
	}{
		{"draft", true, false},
		{"prerelease", false, true},
	} {
		t.Run(flags.name, func(t *testing.T) {
			home := realTemp(t)
			body, jerr := json.Marshal(map[string]any{
				"tag_name":   "v0.9.1",
				"draft":      flags.draft,
				"prerelease": flags.prerelease,
				"assets":     []any{},
			})
			if jerr != nil {
				t.Fatalf("marshal: %v", jerr)
			}
			base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1", apiBody: body})
			_, err := Run(updateOpts(base, home, ""))
			if err == nil || !strings.Contains(err.Error(), flags.name) {
				t.Fatalf("Run error = %v, want a %s refusal", err, flags.name)
			}
			checkLstat(t, filepath.Join(home, "opt"), lstatShape{absent: true})
		})
	}
}

func TestUpdateRefusesBadTag(t *testing.T) {
	home := realTemp(t)
	body, jerr := json.Marshal(map[string]any{
		"tag_name":   "1.2.3",
		"draft":      false,
		"prerelease": false,
		"assets":     []any{},
	})
	if jerr != nil {
		t.Fatalf("marshal: %v", jerr)
	}
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1", apiBody: body})
	_, err := Run(updateOpts(base, home, ""))
	if err == nil || !strings.Contains(err.Error(), "not a valid orchestra release tag") {
		t.Fatalf("Run error = %v, want a bad-tag refusal", err)
	}
	checkLstat(t, filepath.Join(home, "opt"), lstatShape{absent: true})
}

func TestUpdateRefusesIncompleteRelease(t *testing.T) {
	home := realTemp(t)
	body, jerr := json.Marshal(map[string]any{
		"tag_name":   "v0.9.1",
		"draft":      false,
		"prerelease": false,
		"assets": []map[string]any{
			{"name": "only-the-sums", "browser_download_url": "https://example.invalid/x", "size": 1},
		},
	})
	if jerr != nil {
		t.Fatalf("marshal: %v", jerr)
	}
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1", apiBody: body})
	_, err := Run(updateOpts(base, home, ""))
	if err == nil || !strings.Contains(err.Error(), "does not provide the required asset") {
		t.Fatalf("Run error = %v, want a missing-asset refusal", err)
	}
	checkLstat(t, filepath.Join(home, "opt"), lstatShape{absent: true})
}

func TestUpdateRefusesForeignAssetURL(t *testing.T) {
	home := realTemp(t)
	tarball := goodBundleTarGz(t, "v0.9.1", testGoos, testGoarch)
	sums := distSumsText(tarball, "v0.9.1", testGoos, testGoarch)
	body, jerr := json.Marshal(map[string]any{
		"tag_name":   "v0.9.1",
		"draft":      false,
		"prerelease": false,
		"assets": []map[string]any{
			{
				"name":                 "orchestra-v0.9.1-darwin-arm64.tar.gz",
				"browser_download_url": "https://evil.example/jvmazagao/orchestra/releases/download/orchestra-v0.9.1-darwin-arm64.tar.gz",
				"size":                 int64(len(tarball)),
			},
			{
				"name":                 "orchestra-v0.9.1-SHA256SUMS",
				"browser_download_url": "https://evil.example/jvmazagao/orchestra/releases/download/orchestra-v0.9.1-SHA256SUMS",
				"size":                 int64(len(sums)),
			},
		},
	})
	if jerr != nil {
		t.Fatalf("marshal: %v", jerr)
	}
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1", apiBody: body})
	_, err := Run(updateOpts(base, home, ""))
	if err == nil || !strings.Contains(err.Error(), "not allowlisted") {
		t.Fatalf("Run error = %v, want a host-allowlist refusal", err)
	}

	noStagingLeft(t, home)
}

func TestUpdateRefusesExistingBundleTarget(t *testing.T) {
	home := realTemp(t)
	installFakeBundle(t, home, "v0.8.0", true)
	if err := os.Mkdir(filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64"), 0o755); err != nil {
		t.Fatalf("mkdir occupied: %v", err)
	}
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
	_, err := Run(updateOpts(base, home, ""))
	refused, ok := isRefused(err)
	if !ok || !strings.Contains(strings.Join(refused.Reasons, "; "), "already exists") {
		t.Fatalf("Run error = %v, want an existing-target refusal", err)
	}

	oldBin := filepath.Join(home, "opt", "orchestra-v0.8.0-darwin-arm64", binaryName)
	if got, rerr := os.Readlink(filepath.Join(home, ".local", "bin", binaryName)); rerr != nil || got != oldBin {
		t.Fatalf("the old link was touched: now %q (err=%v)", got, rerr)
	}
	noStagingLeft(t, home, "orchestra-v0.8.0-darwin-arm64", "orchestra-v0.9.1-darwin-arm64")
}

func TestUpdateTarballChecksumMismatchLeavesOldLinkWorking(t *testing.T) {
	home := realTemp(t)
	installFakeBundle(t, home, "v0.8.0", true)
	good := goodBundleTarGz(t, "v0.9.1", testGoos, testGoarch)
	tampered := append([]byte{}, good...)
	tampered[len(tampered)/2] ^= 0xff
	base, _ := newReleaseServer(t, releaseFixture{
		tag:     "v0.9.1",
		tarball: tampered,
		sums:    distSumsText(good, "v0.9.1", testGoos, testGoarch),
	})
	_, err := Run(updateOpts(base, home, ""))
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("Run error = %v, want a checksum-mismatch refusal", err)
	}
	oldBin := filepath.Join(home, "opt", "orchestra-v0.8.0-darwin-arm64", binaryName)
	if got, rerr := os.Readlink(filepath.Join(home, ".local", "bin", binaryName)); rerr != nil || got != oldBin {
		t.Fatalf("the old link was touched: now %q (err=%v)", got, rerr)
	}
	noStagingLeft(t, home, "orchestra-v0.8.0-darwin-arm64")
}

func TestUpdateStageChecksumMismatchRefuses(t *testing.T) {
	home := realTemp(t)

	files, origSums := bundlePayload("v0.9.1")
	tamperedFiles := make(map[string]string, len(files))
	for k, v := range files {
		tamperedFiles[k] = v
	}
	tamperedFiles[fmt.Sprintf("%s/agentsync.yaml", kitDirName)] = "tampered kit\n"
	top := bundleDirName("v0.9.1", testGoos, testGoarch)
	entries := []tarEntry{{name: top + "/", typeflag: tar.TypeDir}}
	for _, rel := range sortedKeys(tamperedFiles) {
		entries = append(entries, tarEntry{name: top + "/" + rel, typeflag: tar.TypeReg, data: []byte(tamperedFiles[rel])})
	}
	entries = append(entries, tarEntry{name: top + "/" + sumsFileName, typeflag: tar.TypeReg, data: []byte(origSums)})
	tarball := buildTarGz(t, entries)
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1", tarball: tarball})
	_, err := Run(updateOpts(base, home, ""))
	if err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("Run error = %v, want a stage-manifest mismatch refusal", err)
	}

	noStagingLeft(t, home)
}

func TestUpdateInvalidKitInsideBundleRefuses(t *testing.T) {
	home := realTemp(t)
	files, _ := bundlePayload("v0.9.1")
	badKit := make(map[string]string, len(files))
	for k, v := range files {
		badKit[k] = v
	}

	badKit[kitDirName+"/roles/maestro.md"] = "---\nname: someone-else\ndescription: Mismatched.\nmodel_tier: maestro\ncapabilities:\n  - read\n---\nBody.\n"
	tarball := tarballForFiles(t, "v0.9.1", badKit)
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1", tarball: tarball})
	_, err := Run(updateOpts(base, home, ""))
	var invalid *KitInvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("Run error = %v, want a KitInvalidError", err)
	}

	noStagingLeft(t, home)
}

func TestUpdateAlwaysKeepsOldBundle(t *testing.T) {
	t.Run("an old bundle with an extra user file is kept", func(t *testing.T) {
		home := realTemp(t)
		oldDir := installFakeBundle(t, home, "v0.8.0", true)
		if err := os.WriteFile(filepath.Join(oldDir, "notes.txt"), []byte("user note"), 0o644); err != nil {
			t.Fatalf("write note: %v", err)
		}
		base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
		res, err := Run(updateOpts(base, home, ""))
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		checkLstat(t, filepath.Join(oldDir, "notes.txt"), lstatShape{regular: true})
		if !hasNotice(res, "was kept") {
			t.Fatalf("Result notices = %v, want a kept warning", res.Notices)
		}
	})
	t.Run("an old bundle with a symlink inside is kept with the same warning", func(t *testing.T) {
		home := realTemp(t)
		oldDir := installFakeBundle(t, home, "v0.8.0", true)
		if err := os.Symlink(filepath.Join(oldDir, binaryName), filepath.Join(oldDir, "kit", "link")); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
		res, err := Run(updateOpts(base, home, ""))
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		checkLstat(t, filepath.Join(oldDir, "kit", "link"), lstatShape{symlink: true})
		if !hasNotice(res, "was kept") {
			t.Fatalf("Result notices = %v, want a kept warning", res.Notices)
		}
	})
}

func hasNotice(res *Result, needle string) bool {
	for _, n := range res.Notices {
		if strings.Contains(n, needle) {
			return true
		}
	}
	return false
}

func TestUpdateRefusesPATHShadow(t *testing.T) {
	home := realTemp(t)

	foreignBin := realTemp(t)
	if err := os.WriteFile(filepath.Join(foreignBin, binaryName), []byte("x"), 0o755); err != nil {
		t.Fatalf("write foreign: %v", err)
	}
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
	_, err := Run(updateOpts(base, home, foreignBin))
	refused, ok := isRefused(err)
	if !ok || !strings.Contains(strings.Join(refused.Reasons, "; "), "already resolves earlier on your PATH") {
		t.Fatalf("Run error = %v, want a PATH-shadow refusal", err)
	}
	checkLstat(t, filepath.Join(home, "opt"), lstatShape{absent: true})
}

func TestUpdateRefusesSymlinkedOpt(t *testing.T) {
	home := realTemp(t)
	real := filepath.Join(home, "real-opt")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatalf("mkdir real: %v", err)
	}
	if err := os.Symlink(real, filepath.Join(home, "opt")); err != nil {
		t.Fatalf("symlink opt: %v", err)
	}
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
	_, err := Run(updateOpts(base, home, ""))
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("Run error = %v, want a symlinked-opt refusal", err)
	}
}

func TestUpdateRefusesUnsupportedPlatform(t *testing.T) {
	home := realTemp(t)
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
	opts := updateOpts(base, home, "")
	opts.Goos, opts.Goarch = "windows", "amd64"
	_, err := Run(opts)
	if err == nil || !strings.Contains(err.Error(), "no orchestra release bundle exists for windows/amd64") {
		t.Fatalf("Run error = %v, want an unsupported-platform refusal", err)
	}
	checkLstat(t, filepath.Join(home, "opt"), lstatShape{absent: true})
}

func TestUpdateDownloadsThroughAllowlistedRedirect(t *testing.T) {
	home := realTemp(t)
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1", redirectAsset: true})
	res, err := Run(updateOpts(base, home, ""))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Tag != "v0.9.1" || !res.LinkCreated {
		t.Fatalf("Result = %+v, want a successful redirected download", res)
	}
	bin := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64", binaryName)
	if got, rerr := os.Readlink(filepath.Join(home, ".local", "bin", binaryName)); rerr != nil || got != bin {
		t.Fatalf("link = %q (err=%v), want %q", got, rerr, bin)
	}
}

// phaseNames renders a phase slice for failure messages.
func phaseNames(phases []Phase) string {
	names := make([]string, len(phases))
	for i, p := range phases {
		switch p {
		case PhaseChecking:
			names[i] = "checking"
		case PhaseDownloading:
			names[i] = "downloading"
		case PhaseInstalling:
			names[i] = "installing"
		default:
			names[i] = fmt.Sprintf("phase(%d)", int(p))
		}
	}
	return strings.Join(names, " ")
}

// TestUpdateSignalsPhases pins the OnPhase contract: a real install
// signals exactly downloading (immediately before the release assets
// are fetched) then installing (immediately before extraction and
// publication), an already-up-to-date run signals nothing at all,
// and a failing run reports only the phases it actually reached —
// the callback observes, it never reorders or cancels.
func TestUpdateSignalsPhases(t *testing.T) {
	t.Run("fresh install", func(t *testing.T) {
		home := realTemp(t)
		base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
		var phases []Phase
		opts := updateOpts(base, home, "")
		opts.OnPhase = func(p Phase) { phases = append(phases, p) }
		if _, err := Run(opts); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if len(phases) != 2 || phases[0] != PhaseDownloading || phases[1] != PhaseInstalling {
			t.Fatalf("phases = [%s], want exactly [downloading installing]", phaseNames(phases))
		}
	})
	t.Run("already up to date signals nothing", func(t *testing.T) {
		home := realTemp(t)
		installFakeBundle(t, home, "v0.9.1", true)
		base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
		var phases []Phase
		opts := updateOpts(base, home, filepath.Join(home, ".local", "bin"))
		opts.OnPhase = func(p Phase) { phases = append(phases, p) }
		if _, err := Run(opts); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if len(phases) != 0 {
			t.Fatalf("phases = [%s], want none — nothing is downloaded or installed", phaseNames(phases))
		}
	})
	t.Run("a checksum failure reached only downloading", func(t *testing.T) {
		home := realTemp(t)
		good := goodBundleTarGz(t, "v0.9.1", testGoos, testGoarch)
		tampered := append([]byte{}, good...)
		tampered[len(tampered)/2] ^= 0xff
		base, _ := newReleaseServer(t, releaseFixture{
			tag:     "v0.9.1",
			tarball: tampered,
			sums:    distSumsText(good, "v0.9.1", testGoos, testGoarch),
		})
		var phases []Phase
		opts := updateOpts(base, home, "")
		opts.OnPhase = func(p Phase) { phases = append(phases, p) }
		if _, err := Run(opts); err == nil {
			t.Fatal("the tampered tarball must fail the run")
		}
		if len(phases) != 1 || phases[0] != PhaseDownloading {
			t.Fatalf("phases = [%s], want [downloading] only — the run failed before installing", phaseNames(phases))
		}
	})
	t.Run("a nil callback changes nothing", func(t *testing.T) {
		home := realTemp(t)
		base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
		res, err := Run(updateOpts(base, home, ""))
		if err != nil {
			t.Fatalf("Run without OnPhase: %v", err)
		}
		if res.Tag != "v0.9.1" || !res.LinkCreated {
			t.Fatalf("Result = %+v, want the same fresh install as a callback-less run", res)
		}
	})
}

// TestKeptBundleNoticeCarriesTheRetentionPrefix pins the renderer
// contract behind the CLI's quiet default: the kept-previous-bundle
// notice Run appends opens with RetentionNoticePrefix — the marker
// that lets a quiet rendering show that one warning in a shorter
// actionable form while a verbose rendering prints the notice in
// full.
func TestKeptBundleNoticeCarriesTheRetentionPrefix(t *testing.T) {
	home := realTemp(t)
	installFakeBundle(t, home, "v0.8.0", true)
	base, _ := newReleaseServer(t, releaseFixture{tag: "v0.9.1"})
	res, err := Run(updateOpts(base, home, ""))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !hasNotice(res, RetentionNoticePrefix) {
		t.Fatalf("notices = %v, want the kept-bundle notice to open with %q", res.Notices, RetentionNoticePrefix)
	}
}
