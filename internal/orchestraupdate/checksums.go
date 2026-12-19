package orchestraupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

var familyPattern = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)

type sumsEntry struct {
	Sum  string
	Name string
}

func isLowerHex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func parseSums(data []byte, source string) ([]sumsEntry, error) {
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return nil, fmt.Errorf("%s: the checksum file is empty — refusing", source)
	}
	lines := strings.Split(text, "\n")
	entries := make([]sumsEntry, 0, len(lines))
	seen := make(map[string]bool, len(lines))
	for i, line := range lines {
		if line == "" {
			return nil, fmt.Errorf("%s: line %d is empty — the strict '<sha256>  <name>' form is required", source, i+1)
		}
		if len(line) < 67 {
			return nil, fmt.Errorf("%s: line %d is too short to be a '<sha256>  <name>' entry", source, i+1)
		}
		sum := line[:64]
		if !isLowerHex(sum) {
			return nil, fmt.Errorf("%s: line %d: the digest is not 64 lowercase hexadecimal characters", source, i+1)
		}
		if line[64:66] != "  " {
			return nil, fmt.Errorf("%s: line %d: expected exactly two spaces between the digest and the name", source, i+1)
		}
		name := line[66:]
		if name == "" || strings.TrimSpace(name) != name || strings.ContainsRune(name, 0) {
			return nil, fmt.Errorf("%s: line %d: the name is empty or has surrounding whitespace", source, i+1)
		}
		if seen[name] {
			return nil, fmt.Errorf("%s: duplicate entry for %q — refusing", source, name)
		}
		seen[name] = true
		entries = append(entries, sumsEntry{Sum: sum, Name: name})
	}
	return entries, nil
}

func tarballHashFromSums(entries []sumsEntry, tarballName, tag string) (string, error) {
	family := "orchestra-" + tag + "-"
	var want string
	count := 0
	for _, e := range entries {
		if !strings.HasPrefix(e.Name, family) || !strings.HasSuffix(e.Name, ".tar.gz") {
			return "", fmt.Errorf("SHA256SUMS: the entry %q does not belong to this release's tarball family (expected names like orchestra-%s-<platform>.tar.gz) — refusing", e.Name, tag)
		}
		middle := strings.TrimSuffix(strings.TrimPrefix(e.Name, family), ".tar.gz")
		if !familyPattern.MatchString(middle) {
			return "", fmt.Errorf("SHA256SUMS: the entry %q has an unexpected platform field — refusing", e.Name)
		}
		if e.Name == tarballName {
			count++
			want = e.Sum
		}
	}
	if count != 1 {
		return "", fmt.Errorf("SHA256SUMS: expected exactly one entry for %s, found %d — refusing", tarballName, count)
	}
	return want, nil
}

// safeRelName validates one manifest name as a clean relative slash
// path: no absolute path, no backslash, and no empty, ".", or ".."
// component. It is the traversal guard for every path that comes from
// a checksum manifest.
func safeRelName(name string) error {
	if name == "" {
		return errors.New("empty name")
	}
	if strings.HasPrefix(name, "/") {
		return fmt.Errorf("absolute path %q", name)
	}
	if strings.Contains(name, "\\") {
		return fmt.Errorf("backslash in %q", name)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" {
			return fmt.Errorf("empty path component in %q", name)
		}
		if seg == "." || seg == ".." {
			return fmt.Errorf("%q component in %q", seg, name)
		}
	}
	return nil
}

func stageManifest(data []byte, source string) (map[string]string, error) {
	entries, err := parseSums(data, source)
	if err != nil {
		return nil, err
	}
	manifest := make(map[string]string, len(entries))
	for _, e := range entries {
		if serr := safeRelName(e.Name); serr != nil {
			return nil, fmt.Errorf("%s: the manifest name %q is not a safe relative path: %v", source, e.Name, serr)
		}
		manifest[e.Name] = e.Sum
	}
	return manifest, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
