package orchestraupdate

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Extraction bounds. Package vars so tests can tighten them for cheap
// failure injection; production values are generous but finite.
var (
	maxArchiveEntries          = 20000
	maxExtractFileBytes  int64 = 256 << 20
	maxExtractTotalBytes int64 = 1 << 30
)

// extractTarGz extracts the staged tarball into destDir, accepting ONLY
// what an orchestra release bundle may contain:
//
//   - every entry must sit inside the one expected top-level directory
//     (expectedTop): no absolute paths; no empty, "." or ".." path
//     components — checked on the RAW entry name BEFORE any
//     path.Clean, so "top/../top/x", "top//x", and "./top/x" are
//     refused instead of being silently folded into acceptable names;
//     no entries anywhere else in the archive;
//   - only regular files and directories: symlinks, hardlinks, character
//     and block devices, FIFOs, and any other typeflag abort before a
//     single byte of that entry is written;
//   - no duplicate entry names (the later copy of a duplicate would
//     silently win on disk);
//   - fixed safe modes only — the archive's own mode bits are NEVER
//     honored (no setuid/setgid bits can survive extraction), files are
//     created 0644 with O_EXCL, directories 0755;
//   - per-entry, total, and entry-count bounds.
//
// Extraction happens only inside this run's private 0700 staging
// directory, so no reachable path exists outside it; the walk below
// still refuses to create or write through any symlinked component.
func extractTarGz(tarballPath, destDir, expectedTop string) error {
	f, err := os.Open(tarballPath)
	if err != nil {
		return fmt.Errorf("opening the downloaded tarball %s: %v", tarballPath, err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("the downloaded tarball %s is not valid gzip data: %v", filepath.Base(tarballPath), err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := make(map[string]bool)
	entries := 0
	var total int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("reading the archive %s: %v (corrupt or truncated — refusing)", filepath.Base(tarballPath), err)
		}
		entries++
		if entries > maxArchiveEntries {
			return fmt.Errorf("the archive holds more than %d entries — refusing", maxArchiveEntries)
		}
		name := hdr.Name
		if name == "" {
			return fmt.Errorf("unsafe archive entry (empty name)")
		}
		if strings.HasPrefix(name, "/") {
			return fmt.Errorf("unsafe archive entry (absolute path): %s", name)
		}
		trimmed := strings.TrimSuffix(name, "/")
		if trimmed == "" {
			return fmt.Errorf("unsafe archive entry (empty name): %s", name)
		}
		// Reject invalid components on the RAW name, before any
		// path.Clean: Clean would silently fold "top/../top/x",
		// "top//x", and "./top/x" into acceptable-looking names.
		for _, seg := range strings.Split(trimmed, "/") {
			if seg == "" {
				return fmt.Errorf("unsafe archive entry (empty path component): %s", name)
			}
			if seg == "." || seg == ".." {
				return fmt.Errorf("unsafe archive entry ('%s' component): %s", seg, name)
			}
		}
		clean := path.Clean(trimmed)
		if clean != trimmed {
			// Unreachable given the checks above; kept as defense in
			// depth so a future change in path semantics still fails
			// closed rather than accepting a non-canonical name.
			return fmt.Errorf("unsafe archive entry (non-canonical path): %s", name)
		}
		if clean != expectedTop && !strings.HasPrefix(clean, expectedTop+"/") {
			return fmt.Errorf("unexpected archive entry %q — every entry must sit inside the expected bundle directory %q", name, expectedTop)
		}
		if seen[clean] {
			return fmt.Errorf("duplicate archive entry: %s", clean)
		}
		seen[clean] = true
		target := filepath.Join(destDir, filepath.FromSlash(clean))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := ensureDirComponents(destDir, target, 0o755); err != nil {
				return fmt.Errorf("creating the directory %s from the archive: %v", target, err)
			}
		// tar.TypeRegA is the deprecated NUL ('\x00') regular-file flag;
		// it IS the value 0, so one case covers both spellings —
		// listing 0 again would be a duplicate case value.
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 {
				return fmt.Errorf("the archive entry %s declares a negative size — refusing", clean)
			}
			if hdr.Size > maxExtractFileBytes {
				return fmt.Errorf("the archive file %s declares %d bytes, over the %d-byte per-file bound — refusing", clean, hdr.Size, maxExtractFileBytes)
			}
			total += hdr.Size
			if total > maxExtractTotalBytes {
				return fmt.Errorf("the archive's total extracted size exceeds the %d-byte bound — refusing", maxExtractTotalBytes)
			}
			if err := ensureDirComponents(destDir, filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("creating the parent directory for %s from the archive: %v", target, err)
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
			if err != nil {
				return fmt.Errorf("creating %s from the archive: %v", target, err)
			}
			n, cerr := io.Copy(out, tr)
			xerr := out.Close()
			if cerr != nil {
				return fmt.Errorf("extracting %s: %v", target, cerr)
			}
			if xerr != nil {
				return fmt.Errorf("closing %s after extraction: %v", target, xerr)
			}
			if n != hdr.Size {
				return fmt.Errorf("extracting %s: the entry declares %d bytes but %d were read — truncated or corrupt archive", target, hdr.Size, n)
			}
		default:
			return fmt.Errorf("the archive entry %s is not a regular file or a directory (tar type %q) — links and special files are never accepted", clean, string(hdr.Typeflag))
		}
	}
	if entries == 0 {
		return fmt.Errorf("the archive holds no entries — refusing")
	}
	return nil
}

// joinNames lists a ReadDir's entry names for error messages.
func joinNames(entries []os.DirEntry) string {
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, ", ")
}

// impliedDirSet returns every directory a manifest's file names imply,
// plus "." for the root. A bundle directory tree may hold exactly these
// directories and no others — an empty or extra directory makes the tree
// not the exact bundle the manifest describes.
func impliedDirSet(names []string) map[string]bool {
	dirs := map[string]bool{".": true}
	for _, name := range names {
		parts := strings.Split(name, "/")
		acc := ""
		for i := 0; i < len(parts)-1; i++ {
			if acc == "" {
				acc = parts[i]
			} else {
				acc = acc + "/" + parts[i]
			}
			dirs[acc] = true
		}
	}
	return dirs
}

// verifyExtractedBundle checks the extracted tree against the exact
// shape the release packaging produces, before anything is published:
// exactly the three top-level entries (the orchestra binary, the kit/
// directory, and the stage SHA256SUMS), a non-empty regular binary, a
// real kit/ directory with its regular agentsync.yaml marker, and a
// stage manifest that lists EXACTLY the files on disk (SHA256SUMS never
// lists itself) with every hash matching. Any raced-in entry, missing
// or extra file, or hash mismatch aborts the update. The kit's own
// schema validation (kit.Validate) is the caller's next step.
func verifyExtractedBundle(topDir string) error {
	entries, err := os.ReadDir(topDir)
	if err != nil {
		return fmt.Errorf("reading the extracted bundle %s: %v", topDir, err)
	}
	have := make(map[string]bool, len(entries))
	for _, e := range entries {
		have[e.Name()] = true
	}
	for _, need := range []string{binaryName, kitDirName, sumsFileName} {
		if !have[need] {
			return fmt.Errorf("the extracted bundle is missing the required entry %q (top-level entries found: [%s])", need, joinNames(entries))
		}
	}
	if len(have) != 3 {
		return fmt.Errorf("the extracted bundle holds unexpected top-level entries (expected exactly %s, %s, and %s; found: [%s])", binaryName, kitDirName, sumsFileName, joinNames(entries))
	}
	binInfo, err := os.Lstat(filepath.Join(topDir, binaryName))
	if err != nil {
		return fmt.Errorf("checking the extracted %s: %v", binaryName, err)
	}
	if !binInfo.Mode().IsRegular() || binInfo.Size() == 0 {
		return fmt.Errorf("the extracted %s is not a regular non-empty file", binaryName)
	}
	kitInfo, err := os.Lstat(filepath.Join(topDir, kitDirName))
	if err != nil {
		return fmt.Errorf("checking the extracted %s directory: %v", kitDirName, err)
	}
	if kitInfo.Mode()&os.ModeSymlink != 0 || !kitInfo.IsDir() {
		return fmt.Errorf("the extracted %s is not a real directory", kitDirName)
	}
	markerInfo, err := os.Lstat(filepath.Join(topDir, kitDirName, kitMarkerName))
	if err != nil {
		return fmt.Errorf("checking the extracted kit marker %s: %v", kitMarkerName, err)
	}
	if !markerInfo.Mode().IsRegular() {
		return fmt.Errorf("the extracted kit marker %s is not a regular file", kitMarkerName)
	}
	sumsPath := filepath.Join(topDir, sumsFileName)
	sumsInfo, err := os.Lstat(sumsPath)
	if err != nil {
		return fmt.Errorf("checking the extracted %s: %v", sumsFileName, err)
	}
	if !sumsInfo.Mode().IsRegular() {
		return fmt.Errorf("the extracted %s is not a regular file", sumsFileName)
	}
	if sumsInfo.Size() > sumsMaxBytes {
		return fmt.Errorf("the extracted %s is %d bytes, over the %d-byte bound", sumsFileName, sumsInfo.Size(), sumsMaxBytes)
	}
	data, err := os.ReadFile(sumsPath)
	if err != nil {
		return fmt.Errorf("reading the extracted %s: %v", sumsFileName, err)
	}
	manifest, err := stageManifest(data, sumsPath)
	if err != nil {
		return err
	}

	var fileNames []string
	diskFiles := make(map[string]bool)
	diskDirs := make(map[string]bool)
	werr := filepath.WalkDir(topDir, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		rel, rerr := filepath.Rel(topDir, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir():
			diskDirs[rel] = true
			return nil
		case d.Type().IsRegular():
			diskFiles[rel] = true
			fileNames = append(fileNames, rel)
			return nil
		default:
			return fmt.Errorf("the extracted bundle contains an entry that is neither a regular file nor a real directory: %s — refusing", p)
		}
	})
	if werr != nil {
		return fmt.Errorf("scanning the extracted bundle: %v", werr)
	}
	// The manifest never lists itself.
	delete(diskFiles, sumsFileName)
	for name := range manifest {
		if !diskFiles[name] {
			return fmt.Errorf("the bundle's %s lists %q, which is not a file in the bundle — refusing", sumsFileName, name)
		}
	}
	for name := range diskFiles {
		if _, ok := manifest[name]; !ok {
			return fmt.Errorf("the extracted file %q is not listed in the bundle's %s — refusing", name, sumsFileName)
		}
	}
	implied := impliedDirSet(manifestNames(manifest))
	for d := range diskDirs {
		if !implied[d] {
			return fmt.Errorf("the extracted bundle holds an unexpected or empty directory %q — refusing", d)
		}
	}
	for d := range implied {
		if !diskDirs[d] {
			return fmt.Errorf("the bundle's %s implies the directory %q, which is missing — refusing", sumsFileName, d)
		}
	}
	for _, name := range fileNames {
		if name == sumsFileName {
			continue
		}
		got, err := fileSHA256(filepath.Join(topDir, filepath.FromSlash(name)))
		if err != nil {
			return fmt.Errorf("hashing the extracted %s: %v", name, err)
		}
		if got != manifest[name] {
			return fmt.Errorf("SHA-256 mismatch for the extracted %s (the bundle's %s says %s, the file is %s) — the bundle does not match its own checksum manifest", name, sumsFileName, manifest[name], got)
		}
	}
	return nil
}

// manifestNames returns a manifest's names, sorted for determinism.
func manifestNames(manifest map[string]string) []string {
	names := make([]string, 0, len(manifest))
	for name := range manifest {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
