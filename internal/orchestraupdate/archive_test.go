package orchestraupdate

// Extraction and bundle-verification tests: corrupt archives, unsafe
// paths, link and special entries, duplicates, bounds, and manifest
// mismatches — all against temporary directories and in-memory
// archives.

import (
	"archive/tar"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// extractInto extracts the given archive bytes under a fresh temporary
// directory and returns that directory.
func extractInto(t *testing.T, data []byte, top string) string {
	t.Helper()
	dest := t.TempDir()
	tarball := filepath.Join(dest, "bundle.tar.gz")
	if err := os.WriteFile(tarball, data, 0o600); err != nil {
		t.Fatalf("write tarball: %v", err)
	}
	extractDir := filepath.Join(dest, "extract")
	if err := os.Mkdir(extractDir, 0o755); err != nil {
		t.Fatalf("mkdir extract: %v", err)
	}
	return extractDir
}

func TestExtractTarGzHappy(t *testing.T) {
	dest := t.TempDir()
	tarball := filepath.Join(dest, "b.tar.gz")
	if err := os.WriteFile(tarball, goodBundleTarGz(t, "v0.9.1", "darwin", "arm64"), 0o600); err != nil {
		t.Fatalf("write tarball: %v", err)
	}
	extractDir := filepath.Join(dest, "extract")
	if err := os.Mkdir(extractDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := extractTarGz(tarball, extractDir, bundleDirName("v0.9.1", "darwin", "arm64")); err != nil {
		t.Fatalf("extractTarGz: %v", err)
	}
	files, _ := bundlePayload("v0.9.1")
	top := filepath.Join(extractDir, bundleDirName("v0.9.1", "darwin", "arm64"))
	for rel := range files {
		checkLstat(t, filepath.Join(top, filepath.FromSlash(rel)), lstatShape{regular: true})
	}
	checkLstat(t, filepath.Join(top, sumsFileName), lstatShape{regular: true})
	data, err := os.ReadFile(filepath.Join(top, binaryName))
	if err != nil || string(data) != files[binaryName] {
		t.Fatalf("extracted binary mismatch (err=%v)", err)
	}
	if err := verifyExtractedBundle(top); err != nil {
		t.Fatalf("verifyExtractedBundle: %v", err)
	}
}

func TestExtractTarGzRefuses(t *testing.T) {
	top := bundleDirName("v0.9.1", "darwin", "arm64")
	tests := []struct {
		name    string
		entries []tarEntry
		wantErr string
	}{
		{
			name:    "not gzip at all",
			entries: nil, // handled by raw bytes below
			wantErr: "",
		},
		{
			name:    "absolute entry is refused",
			entries: []tarEntry{{name: "/etc/passwd", typeflag: tar.TypeReg, data: []byte("x")}},
			wantErr: "absolute path",
		},
		{
			name:    "dotdot escape is refused",
			entries: []tarEntry{{name: top + "/../evil", typeflag: tar.TypeReg, data: []byte("x")}},
			wantErr: "'..'",
		},
		{
			name:    "dotdot folded away by Clean is refused on the raw name",
			entries: []tarEntry{{name: top + "/../" + top + "/evil", typeflag: tar.TypeReg, data: []byte("x")}},
			wantErr: "'..'",
		},
		{
			name:    "double slash is refused as an empty raw component",
			entries: []tarEntry{{name: top + "//evil", typeflag: tar.TypeReg, data: []byte("x")}},
			wantErr: "empty path component",
		},
		{
			name:    "leading dot-slash is refused on the raw name",
			entries: []tarEntry{{name: "./" + top + "/evil", typeflag: tar.TypeReg, data: []byte("x")}},
			wantErr: "'.'",
		},
		{
			name:    "interior dot component is refused on the raw name",
			entries: []tarEntry{{name: top + "/./evil", typeflag: tar.TypeReg, data: []byte("x")}},
			wantErr: "'.'",
		},
		{
			name:    "entry outside the expected top is refused",
			entries: []tarEntry{{name: "other/orchestra", typeflag: tar.TypeReg, data: []byte("x")}},
			wantErr: "expected bundle directory",
		},
		{
			name: "duplicate entry is refused",
			entries: []tarEntry{
				{name: top + "/orchestra", typeflag: tar.TypeReg, data: []byte("x")},
				{name: top + "/orchestra", typeflag: tar.TypeReg, data: []byte("y")},
			},
			wantErr: "duplicate",
		},
		{
			name:    "symlink entry is refused",
			entries: []tarEntry{{name: top + "/kit", typeflag: tar.TypeSymlink, link: "elsewhere"}},
			wantErr: "not a regular file or a directory",
		},
		{
			name:    "hardlink entry is refused",
			entries: []tarEntry{{name: top + "/orchestra", typeflag: tar.TypeLink, link: top + "/other"}},
			wantErr: "not a regular file or a directory",
		},
		{
			name:    "character device entry is refused",
			entries: []tarEntry{{name: top + "/dev", typeflag: tar.TypeChar}},
			wantErr: "not a regular file or a directory",
		},
		{
			name:    "fifo entry is refused",
			entries: []tarEntry{{name: top + "/pipe", typeflag: tar.TypeFifo}},
			wantErr: "not a regular file or a directory",
		},
		{
			name:    "directory entry is still confined to the top",
			entries: []tarEntry{{name: "elsewhere/", typeflag: tar.TypeDir}},
			wantErr: "expected bundle directory",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var data []byte
			if tt.entries == nil {
				data = []byte("this is not gzip data at all")
			} else {
				data = buildTarGz(t, tt.entries)
			}
			err := extractTarGz(bytesToTarball(t, data), extractInto(t, data, top), top)
			if err == nil {
				t.Fatalf("extractTarGz succeeded, want error containing %q", tt.wantErr)
			}
			if tt.entries != nil && !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("extractTarGz error = %q, want containing %q", err.Error(), tt.wantErr)
			}
		})
	}
}

// bytesToTarball writes archive bytes to a scratch file the extractor
// can open.
func bytesToTarball(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bundle.tar.gz")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write tarball: %v", err)
	}
	return path
}

func TestExtractTarGzBounds(t *testing.T) {
	top := bundleDirName("v0.9.1", "darwin", "arm64")
	t.Run("oversize file entry", func(t *testing.T) {
		old := maxExtractFileBytes
		maxExtractFileBytes = 10
		defer func() { maxExtractFileBytes = old }()
		data := buildTarGz(t, []tarEntry{{name: top + "/big", typeflag: tar.TypeReg, data: []byte("x"), declaredSize: 20}})
		err := extractTarGz(bytesToTarball(t, data), extractInto(t, data, top), top)
		if err == nil || !strings.Contains(err.Error(), "per-file bound") {
			t.Fatalf("extractTarGz error = %v, want per-file bound refusal", err)
		}
	})
	t.Run("entry count bound", func(t *testing.T) {
		old := maxArchiveEntries
		maxArchiveEntries = 2
		defer func() { maxArchiveEntries = old }()
		entries := []tarEntry{
			{name: top + "/a", typeflag: tar.TypeReg, data: []byte("a")},
			{name: top + "/b", typeflag: tar.TypeReg, data: []byte("b")},
			{name: top + "/c", typeflag: tar.TypeReg, data: []byte("c")},
		}
		data := buildTarGz(t, entries)
		err := extractTarGz(bytesToTarball(t, data), extractInto(t, data, top), top)
		if err == nil || !strings.Contains(err.Error(), "entries") {
			t.Fatalf("extractTarGz error = %v, want entry-count refusal", err)
		}
	})
	t.Run("total size bound", func(t *testing.T) {
		old := maxExtractTotalBytes
		maxExtractTotalBytes = 5
		defer func() { maxExtractTotalBytes = old }()
		entries := []tarEntry{
			{name: top + "/a", typeflag: tar.TypeReg, data: []byte("aaaa")},
			{name: top + "/b", typeflag: tar.TypeReg, data: []byte("bbbb")},
		}
		data := buildTarGz(t, entries)
		err := extractTarGz(bytesToTarball(t, data), extractInto(t, data, top), top)
		if err == nil || !strings.Contains(err.Error(), "total extracted size") {
			t.Fatalf("extractTarGz error = %v, want total-size refusal", err)
		}
	})
	t.Run("truncated archive", func(t *testing.T) {
		full := goodBundleTarGz(t, "v0.9.1", "darwin", "arm64")
		cut := full[:len(full)-40]
		err := extractTarGz(bytesToTarball(t, cut), extractInto(t, cut, top), top)
		if err == nil {
			t.Fatal("extractTarGz succeeded on a truncated archive, want error")
		}
	})
	t.Run("empty archive", func(t *testing.T) {
		data := buildTarGz(t, nil)
		err := extractTarGz(bytesToTarball(t, data), extractInto(t, data, top), top)
		if err == nil || !strings.Contains(err.Error(), "no entries") {
			t.Fatalf("extractTarGz error = %v, want no-entries refusal", err)
		}
	})
}

// TestExtractTarGzAcceptsLegacyNulRegular pins that the deprecated NUL
// regular-file flag (tar.TypeRegA, the byte 0) is still accepted as a
// regular entry: one case value covers the flag and its literal-0
// spelling, which are the same byte.
func TestExtractTarGzAcceptsLegacyNulRegular(t *testing.T) {
	top := bundleDirName("v0.9.1", "darwin", "arm64")
	data := buildTarGz(t, []tarEntry{{name: top + "/legacy", typeflag: tar.TypeRegA, data: []byte("legacy payload")}})
	dest := extractInto(t, data, top)
	if err := extractTarGz(bytesToTarball(t, data), dest, top); err != nil {
		t.Fatalf("extractTarGz: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, top, "legacy"))
	if err != nil || string(got) != "legacy payload" {
		t.Fatalf("extracted legacy file = %q (err=%v), want the payload", got, err)
	}
}

// extractedFixture extracts a good bundle and returns its top
// directory, ready for verifyExtractedBundle tests.
func extractedFixture(t *testing.T, tag string) string {
	t.Helper()
	dest := t.TempDir()
	tarball := filepath.Join(dest, "b.tar.gz")
	if err := os.WriteFile(tarball, goodBundleTarGz(t, tag, "darwin", "arm64"), 0o600); err != nil {
		t.Fatalf("write tarball: %v", err)
	}
	extractDir := filepath.Join(dest, "extract")
	if err := os.Mkdir(extractDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	top := bundleDirName(tag, "darwin", "arm64")
	if err := extractTarGz(tarball, extractDir, top); err != nil {
		t.Fatalf("extractTarGz: %v", err)
	}
	return filepath.Join(extractDir, top)
}

func TestVerifyExtractedBundleRefuses(t *testing.T) {
	t.Run("missing stage sums is refused", func(t *testing.T) {
		top := extractedFixture(t, "v0.9.1")
		if err := os.Remove(filepath.Join(top, sumsFileName)); err != nil {
			t.Fatalf("remove sums: %v", err)
		}
		if err := verifyExtractedBundle(top); err == nil || !strings.Contains(err.Error(), sumsFileName) {
			t.Fatalf("verifyExtractedBundle error = %v, want missing-SHA256SUMS refusal", err)
		}
	})
	t.Run("extra top-level entry is refused", func(t *testing.T) {
		top := extractedFixture(t, "v0.9.1")
		if err := os.WriteFile(filepath.Join(top, "notes.txt"), []byte("x"), 0o644); err != nil {
			t.Fatalf("write extra: %v", err)
		}
		if err := verifyExtractedBundle(top); err == nil || !strings.Contains(err.Error(), "unexpected top-level entries") {
			t.Fatalf("verifyExtractedBundle error = %v, want unexpected-entry refusal", err)
		}
	})
	t.Run("empty binary is refused", func(t *testing.T) {
		top := extractedFixture(t, "v0.9.1")
		if err := os.WriteFile(filepath.Join(top, binaryName), nil, 0o644); err != nil {
			t.Fatalf("truncate binary: %v", err)
		}
		if err := verifyExtractedBundle(top); err == nil || !strings.Contains(err.Error(), "non-empty file") {
			t.Fatalf("verifyExtractedBundle error = %v, want empty-binary refusal", err)
		}
	})
	t.Run("tampered file fails its stage checksum", func(t *testing.T) {
		top := extractedFixture(t, "v0.9.1")
		if err := os.WriteFile(filepath.Join(top, kitDirName, "agentsync.yaml"), []byte("tampered\n"), 0o644); err != nil {
			t.Fatalf("tamper: %v", err)
		}
		if err := verifyExtractedBundle(top); err == nil || !strings.Contains(err.Error(), "mismatch") {
			t.Fatalf("verifyExtractedBundle error = %v, want checksum mismatch", err)
		}
	})
	t.Run("a stage entry naming a missing file is refused", func(t *testing.T) {
		top := extractedFixture(t, "v0.9.1")
		if err := os.Remove(filepath.Join(top, kitDirName, "roles", "maestro.md")); err != nil {
			t.Fatalf("remove file: %v", err)
		}
		if err := verifyExtractedBundle(top); err == nil || !strings.Contains(err.Error(), "not a file in the bundle") {
			t.Fatalf("verifyExtractedBundle error = %v, want missing-manifest-file refusal", err)
		}
	})
	t.Run("an unlisted raced-in file is refused", func(t *testing.T) {
		top := extractedFixture(t, "v0.9.1")
		if err := os.Mkdir(filepath.Join(top, kitDirName, "sneaky"), 0o755); err != nil {
			t.Fatalf("mkdir sneaky: %v", err)
		}
		if err := os.WriteFile(filepath.Join(top, kitDirName, "sneaky", "x"), []byte("x"), 0o644); err != nil {
			t.Fatalf("write sneaky: %v", err)
		}
		if err := verifyExtractedBundle(top); err == nil || !strings.Contains(err.Error(), "not listed") {
			t.Fatalf("verifyExtractedBundle error = %v, want unlisted-file refusal", err)
		}
	})
	t.Run("a symlink raced into the tree is refused", func(t *testing.T) {
		top := extractedFixture(t, "v0.9.1")
		if err := os.Symlink(filepath.Join(top, binaryName), filepath.Join(top, kitDirName, "link")); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		if err := verifyExtractedBundle(top); err == nil || !strings.Contains(err.Error(), "neither a regular file nor a real directory") {
			t.Fatalf("verifyExtractedBundle error = %v, want link refusal", err)
		}
	})
	t.Run("an empty extra directory is refused", func(t *testing.T) {
		top := extractedFixture(t, "v0.9.1")
		if err := os.Mkdir(filepath.Join(top, kitDirName, "empty"), 0o755); err != nil {
			t.Fatalf("mkdir empty: %v", err)
		}
		if err := verifyExtractedBundle(top); err == nil || !strings.Contains(err.Error(), "unexpected or empty directory") {
			t.Fatalf("verifyExtractedBundle error = %v, want empty-dir refusal", err)
		}
	})
}
