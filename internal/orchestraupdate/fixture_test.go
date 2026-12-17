package orchestraupdate

// Shared fixtures for the orchestraupdate tests. Nothing here touches
// the network for real (every server is a local httptest TLS server),
// nothing touches a real HOME (every home is a temporary directory
// resolved to its real path, because macOS temporary roots sit behind
// the /var symlink the updater rightly refuses), and nothing executes
// a downloaded binary.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"agentkit/internal/kit"
)

// realTemp returns a temporary directory whose every component is a
// real directory, so the updater's root-down ancestor checks pass the
// way they would under a real HOME.
func realTemp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolving the temporary root: %v", err)
	}
	return dir
}

// writeFileRel writes content to the slash-relative path rel under
// root, creating parent directories as needed.
func writeFileRel(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create parent for %s: %v", rel, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// lstatIs reports whether the Lstat of path has the wanted shape.
type lstatShape struct {
	absent    bool
	symlink   bool
	regular   bool
	dir       bool
	nonEmpty  bool
	perm0o755 bool
}

func checkLstat(t *testing.T, path string, want lstatShape) {
	t.Helper()
	info, err := os.Lstat(path)
	if want.absent {
		if err == nil {
			t.Fatalf("%s exists, want absent", path)
		}
		if !os.IsNotExist(err) {
			t.Fatalf("Lstat %s: %v", path, err)
		}
		return
	}
	if err != nil {
		t.Fatalf("Lstat %s: %v", path, err)
	}
	if got := info.Mode()&os.ModeSymlink != 0; got != want.symlink {
		t.Fatalf("%s symlink = %v, want %v", path, got, want.symlink)
	}
	if got := info.Mode().IsRegular(); got != want.regular {
		t.Fatalf("%s regular = %v, want %v", path, got, want.regular)
	}
	if got := info.IsDir(); got != want.dir {
		t.Fatalf("%s dir = %v, want %v", path, got, want.dir)
	}
	if want.nonEmpty && info.Size() == 0 {
		t.Fatalf("%s is empty, want non-empty", path)
	}
	if want.perm0o755 && info.Mode().Perm() != 0o755 {
		t.Fatalf("%s mode = %o, want 755", path, info.Mode().Perm())
	}
}

// sortedKeys returns m's keys, sorted.
func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// minimalKit returns a kit that passes kit.Validate, mirroring the
// minimal valid kit internal/kit's own tests use as their base: a
// version-1 agentsync.yaml granting all five canonical tools to their
// tiers plus the disabled example-target, a non-empty AGENTS.base.md,
// an empty hooks list, and one valid maestro role.
// TestMinimalKitFixturePassesKitValidate pins this against the real
// validator, so every bundle these fixtures build holds a kit the
// update flow will accept.
func minimalKit() map[string]string {
	return map[string]string{
		"agentsync.yaml":   "version: 1\n\ntools:\n  read:\n    tiers: [maestro, fast, strong]\n  search:\n    tiers: [maestro, fast, strong]\n  shell:\n    tiers: [maestro, strong]\n  edit:\n    tiers: [fast, strong]\n  web:\n    tiers: [maestro, strong]\n\ntargets:\n  example-target:\n    maestro:\n      enabled: false\n      model: \"REPLACE_WITH_INSTALLED_MODEL\"\n",
		"AGENTS.base.md":   "Base instructions for every agent.\n",
		"hooks.yaml":       "[]\n",
		"roles/maestro.md": "---\nname: maestro\ndescription: Orchestrates the kit.\nmodel_tier: maestro\ncapabilities: [read, search, shell, web]\nskills: []\n---\n\nRole body.\n",
	}
}

// TestMinimalKitFixturePassesKitValidate pins the fixture kit against
// the real validator: every bundle these fixtures build embeds
// minimalKit, so a kit the validator rejects would fail every update
// test misleadingly late.
func TestMinimalKitFixturePassesKitValidate(t *testing.T) {
	root := t.TempDir()
	for rel, content := range minimalKit() {
		writeFileRel(t, root, rel, content)
	}
	if errs := kit.Validate(root); len(errs) != 0 {
		for _, err := range errs {
			t.Errorf("kit.Validate: %v", err)
		}
	}
}

// bundlePayload builds the inner file set of a bundle for a tag (the
// orchestra binary plus the minimal kit, all relative to the bundle
// root), together with the stage SHA256SUMS text covering exactly
// those files — the same two-space sha256sum format the release
// packaging writes.
func bundlePayload(tag string) (map[string]string, string) {
	files := map[string]string{
		binaryName: fmt.Sprintf("fake orchestra binary %s\n", tag),
	}
	for rel, content := range minimalKit() {
		files[kitDirName+"/"+rel] = content
	}
	lines := make([]string, 0, len(files))
	for _, rel := range sortedKeys(files) {
		sum := sha256.Sum256([]byte(files[rel]))
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+rel)
	}
	return files, strings.Join(lines, "\n") + "\n"
}

// tarEntry is one archive member for buildTarGz.
type tarEntry struct {
	name     string
	typeflag byte
	data     []byte
	link     string
	// declaredSize overrides the data length in the header, for
	// bound-injection tests.
	declaredSize int64
}

// buildTarGz assembles a gzipped tar from entries. Regular entries
// whose declared size exceeds their data are zero-padded so the
// archive is internally consistent.
func buildTarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		size := int64(len(e.data))
		if e.declaredSize > size {
			size = e.declaredSize
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     0o644,
			Size:     size,
			Typeflag: e.typeflag,
			Linkname: e.link,
		}
		if hdr.Typeflag == tar.TypeDir {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write tar header for %s: %v", e.name, err)
		}
		if hdr.Typeflag == tar.TypeReg || hdr.Typeflag == tar.TypeRegA || hdr.Typeflag == 0 {
			data := e.data
			if int64(len(data)) < size {
				data = append(append([]byte{}, data...), make([]byte, size-int64(len(data)))...)
			}
			if _, err := tw.Write(data); err != nil {
				t.Fatalf("write tar data for %s: %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar writer: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip writer: %v", err)
	}
	return buf.Bytes()
}

// goodBundleTarGz builds the tarball the release packaging shape
// implies for tag/platform: the bundle directory entry, every payload
// file, and the stage SHA256SUMS.
func goodBundleTarGz(t *testing.T, tag, goos, goarch string) []byte {
	t.Helper()
	top := bundleDirName(tag, goos, goarch)
	files, sums := bundlePayload(tag)
	entries := []tarEntry{{name: top + "/", typeflag: tar.TypeDir}}
	for _, rel := range sortedKeys(files) {
		entries = append(entries, tarEntry{name: top + "/" + rel, typeflag: tar.TypeReg, data: []byte(files[rel])})
	}
	entries = append(entries, tarEntry{name: top + "/" + sumsFileName, typeflag: tar.TypeReg, data: []byte(sums)})
	return buildTarGz(t, entries)
}

// distSumsText builds the release-level SHA256SUMS asset covering the
// given tarball plus one other-platform line for realism.
func distSumsText(tarball []byte, tag, goos, goarch string) string {
	sum := sha256.Sum256(tarball)
	other := sha256.Sum256([]byte("pretend linux amd64 tarball"))
	return hex.EncodeToString(sum[:]) + "  " + bundleDirName(tag, goos, goarch) + ".tar.gz\n" +
		hex.EncodeToString(other[:]) + "  orchestra-" + tag + "-linux-amd64.tar.gz\n"
}

// releaseFixture describes what the local release server serves.
type releaseFixture struct {
	tag           string
	goos, goarch  string
	tarball       []byte
	sums          string
	apiStatus     int    // 200 unless overridden
	apiBody       []byte // overrides the generated release JSON when set
	redirectAsset bool   // serve the tarball through one same-host redirect
	apiCalls      *int   // incremented on every API request when non-nil
}

// newReleaseServer starts a local HTTPS test server shaped exactly
// like the real endpoints: the API route under
// /repos/jvmazagao/orchestra/releases/latest, and asset routes under
// /jvmazagao/orchestra/releases/download/. It returns the Options
// wired to it (API base URL, allowlisted host, trusting client) and a
// shutdown function.
func newReleaseServer(t *testing.T, fx releaseFixture) (Options, func()) {
	t.Helper()
	tag, goos, goarch := fx.tag, fx.goos, fx.goarch
	if goos == "" {
		goos = "darwin"
	}
	if goarch == "" {
		goarch = "arm64"
	}
	topName := bundleDirName(tag, goos, goarch)
	tarballName := topName + ".tar.gz"
	sumsName := "orchestra-" + tag + "-" + sumsFileName
	tarball := fx.tarball
	if tarball == nil {
		tarball = goodBundleTarGz(t, tag, goos, goarch)
	}
	sums := fx.sums
	if sums == "" && fx.apiStatus == 0 {
		sums = distSumsText(tarball, tag, goos, goarch)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/jvmazagao/orchestra/releases/latest":
			if fx.apiCalls != nil {
				*fx.apiCalls++
			}
			status := fx.apiStatus
			if status == 0 {
				status = http.StatusOK
			}
			body := fx.apiBody
			if body == nil && status == http.StatusOK {
				body = mustJSON(t, map[string]any{
					"tag_name":   tag,
					"draft":      false,
					"prerelease": false,
					"assets": []map[string]any{
						{
							"name":                 tarballName,
							"browser_download_url": "https://" + r.Host + "/jvmazagao/orchestra/releases/download/" + tarballName,
							"size":                 int64(len(tarball)),
						},
						{
							"name":                 sumsName,
							"browser_download_url": "https://" + r.Host + "/jvmazagao/orchestra/releases/download/" + sumsName,
							"size":                 int64(len(sums)),
						},
					},
				})
			}
			w.WriteHeader(status)
			if body != nil {
				_, _ = w.Write(body)
			}
		case r.URL.Path == "/jvmazagao/orchestra/releases/download/"+tarballName:
			if fx.redirectAsset {
				http.Redirect(w, r, "/release-assets/"+tarballName, http.StatusFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(tarball)
		case r.URL.Path == "/jvmazagao/orchestra/releases/download/"+sumsName:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(sums))
		case r.URL.Path == "/release-assets/"+tarballName:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(tarball)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	host := strings.TrimPrefix(server.URL, "https://")
	opts := Options{
		APIBaseURL: server.URL,
		ExtraHosts: []string{host},
		HTTPClient: server.Client(),
	}
	return opts, server.Close
}

// mustJSON marshals v or fails the test.
func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal release JSON: %v", err)
	}
	return data
}

// installFakeBundle writes a managed-shaped bundle directory under
// home/opt for a tag, with a stage SHA256SUMS matching its files, and
// (when link is true) the command link pointing at its binary with the
// full ~/.local chain in place. It is the stand-in for "the previous
// version installed by an earlier run".
func installFakeBundle(t *testing.T, home, tag string, link bool) (bundleDir string) {
	t.Helper()
	dir := filepath.Join(home, "opt", bundleDirName(tag, "darwin", "arm64"))
	files, sums := bundlePayload(tag)
	for rel, content := range files {
		writeFileRel(t, dir, rel, content)
	}
	writeFileRel(t, dir, sumsFileName, sums)
	if err := os.Chmod(filepath.Join(dir, binaryName), 0o755); err != nil {
		t.Fatalf("chmod fake binary: %v", err)
	}
	if link {
		linkDir := filepath.Join(home, ".local", "bin")
		if err := os.MkdirAll(linkDir, 0o755); err != nil {
			t.Fatalf("create link dir: %v", err)
		}
		if err := os.Symlink(filepath.Join(dir, binaryName), filepath.Join(linkDir, binaryName)); err != nil {
			t.Fatalf("symlink command link: %v", err)
		}
	}
	return dir
}

// noStagingLeft asserts that ~/opt holds only the named bundle
// directories — no leftover .orchestra-update-* scratch.
func noStagingLeft(t *testing.T, home string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(home, "opt"))
	if err != nil {
		t.Fatalf("ReadDir ~/opt: %v", err)
	}
	got := make([]string, 0, len(entries))
	for _, e := range entries {
		got = append(got, e.Name())
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("~/opt entries = %v, want exactly %v (no staging leftovers)", got, want)
	}
}
