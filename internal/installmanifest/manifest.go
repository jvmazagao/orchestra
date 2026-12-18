// Package installmanifest reads, validates, and encodes the shared
// install manifest the kit's installers write under each harness root:
// .orchestra/install-manifest.json. The manifest records exactly the
// agent files an installer wrote — never skills, never configuration —
// as one record per agent: the fixed agent ID, the file's
// slash-separated path relative to the harness root, the SHA-256 of
// the file's final bytes, and that byte count.
//
// The manifest is TRUSTED USER-LOCAL STATE, not an authorization
// boundary: it is written by this kit's own installers, and its hashes
// let a later uninstall tell the user when an agent file drifted from
// what the installer wrote. It never grants anything — an uninstall
// still confirms interactively and moves files into backups rather
// than deleting them — and nothing here treats a matching hash as
// proof of anything beyond "these bytes are what the installer
// recorded".
//
// Decoding is strict and fail-closed: an unknown schema, an unknown
// field, a duplicate record, a traversal-shaped or absolute path, an
// unknown harness, or a manifest that is not a regular file is an
// error, and the callers refuse to overwrite a manifest they could
// not read and validate.
package installmanifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Schema is the one manifest schema version this package reads and
// writes. A manifest carrying any other schema is refused rather than
// guessed past.
const Schema = 1

// Harness names the manifest records. Exactly these two exist; a
// manifest naming anything else is refused.
const (
	HarnessOpencode = "opencode"
	HarnessClaude   = "claude"
)

// manifestDirName is the per-harness directory holding the manifest
// and this kit's other harness-local bookkeeping.
const manifestDirName = ".orchestra"

// maxManifestBytes caps the manifest read. The real manifest is a few
// kilobytes; anything past one megabyte is not a manifest this kit
// wrote, and it is refused instead of read.
const maxManifestBytes = 1 << 20

// FixedAgentIDs is the closed set of fixed agent IDs the kit's
// installers write for BOTH harnesses — the IDs a manifest record may
// carry and the IDs an uninstall checks the legacy candidate paths
// for. The order mirrors the kit's install order; membership, not
// order, is what callers rely on. Both installer packages keep their
// own role definitions (with per-harness order and grants); this set
// exists so the shared manifest vocabulary and the uninstall planner
// do not have to import either installer.
var FixedAgentIDs = []string{
	"maestro",
	"ranger",
	"designer",
	"builder",
	"scout",
	"researcher",
	"validator",
}

// AgentRecord is one installer-written agent file.
type AgentRecord struct {
	// ID is the fixed agent ID, e.g. "maestro".
	ID string `json:"id"`
	// Path is the agent file's location relative to the harness
	// root, slash-separated regardless of platform, e.g.
	// "agents/maestro.md".
	Path string `json:"path"`
	// SHA256 is the hex SHA-256 of the file's final bytes as the
	// installer wrote them.
	SHA256 string `json:"sha256"`
	// Bytes is the length of the file's final bytes.
	Bytes int64 `json:"bytes"`
}

// Manifest is the parsed install manifest.
type Manifest struct {
	Schema  int           `json:"schema"`
	Harness string        `json:"harness"`
	Agents  []AgentRecord `json:"agents"`
}

// Dir is the per-harness bookkeeping directory under root.
func Dir(root string) string {
	return filepath.Join(root, manifestDirName)
}

// Path is the manifest file's location under root.
func Path(root string) string {
	return filepath.Join(root, manifestDirName, "install-manifest.json")
}

// BackupsDir is the directory an uninstall creates its unique backup
// directories under: <root>/.orchestra/backups/uninstall/.
func BackupsDir(root string) string {
	return filepath.Join(root, manifestDirName, "backups", "uninstall")
}

// AgentRelPath is the slash-separated manifest path for one fixed
// agent ID: agents/<id>.md. Both harnesses write their agent files at
// exactly this shape under their roots.
func AgentRelPath(id string) string {
	return "agents/" + id + ".md"
}

// Record builds the record for one agent file's final bytes.
func Record(id string, rel string, data []byte) AgentRecord {
	return AgentRecord{
		ID:     id,
		Path:   rel,
		SHA256: Sum(data),
		Bytes:  int64(len(data)),
	}
}

// Sum returns the hex SHA-256 of data.
func Sum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// RecordsEqual reports whether two record slices are identical in
// order and content. Callers use it to skip a manifest rewrite whose
// records would not change.
func RecordsEqual(a, b []AgentRecord) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// RemoveIDs returns a NEW manifest holding every record of m whose ID
// is not in ids, preserving order. m itself is never mutated. An empty
// id set returns m's records unchanged.
func RemoveIDs(m *Manifest, ids []string) *Manifest {
	drop := make(map[string]bool, len(ids))
	for _, id := range ids {
		drop[id] = true
	}
	kept := make([]AgentRecord, 0, len(m.Agents))
	for _, rec := range m.Agents {
		if drop[rec.ID] {
			continue
		}
		kept = append(kept, rec)
	}
	return &Manifest{Schema: m.Schema, Harness: m.Harness, Agents: kept}
}

// Load reads and strictly validates the install manifest under root.
// A missing manifest returns (nil, nil, nil): the caller treats
// absence as "no manifest yet". A manifest that exists but cannot be
// read, is not a regular file, is oversize, or fails any validation
// returns an error, and the caller must refuse to overwrite it. The
// raw bytes are returned alongside the parsed manifest so a writer
// that is about to replace the file can hold the exact original for a
// byte-identical rollback.
func Load(root string) (*Manifest, []byte, error) {
	p := Path(root)
	info, err := os.Lstat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("checking the install manifest %s: %v", p, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("refusing: the install manifest %s is not a regular file; inspect or remove it yourself, then rerun", p)
	}
	if info.Size() > maxManifestBytes {
		return nil, nil, fmt.Errorf("refusing: the install manifest %s is larger than %d bytes and cannot be one this kit wrote; inspect or remove it yourself, then rerun", p, maxManifestBytes)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the install manifest %s: %v", p, err)
	}
	m, err := decodeStrict(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("the install manifest %s is invalid: %v; refusing to overwrite it — inspect or remove it yourself, then rerun", p, err)
	}
	return m, raw, nil
}

// wire mirrors Manifest with a pointer Agents field so a MISSING or
// null "agents" key is distinguishable from a present empty array: an
// uninstall that moved every recorded agent legitimately leaves "[]",
// while a manifest without the key at all is malformed.
type wire struct {
	Schema  int            `json:"schema"`
	Harness string         `json:"harness"`
	Agents  *[]AgentRecord `json:"agents"`
}

// decodeStrict decodes raw as one manifest object with unknown fields
// refused at every depth, no trailing content, and every record
// validated. Error text names the rule that failed; it never quotes
// the document.
func decodeStrict(raw []byte) (*Manifest, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var w wire
	if err := dec.Decode(&w); err != nil {
		return nil, fmt.Errorf("not a valid manifest object: %v", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing content after the manifest object")
	}
	if w.Schema != Schema {
		return nil, fmt.Errorf("schema %d is not the supported schema %d", w.Schema, Schema)
	}
	switch w.Harness {
	case HarnessOpencode, HarnessClaude:
	default:
		return nil, fmt.Errorf("harness %q is not a known harness (%s or %s)", w.Harness, HarnessOpencode, HarnessClaude)
	}
	if w.Agents == nil {
		return nil, errors.New("the agents array is missing")
	}
	m := &Manifest{Schema: w.Schema, Harness: w.Harness, Agents: *w.Agents}
	seenIDs := make(map[string]bool, len(m.Agents))
	seenPaths := make(map[string]bool, len(m.Agents))
	for _, rec := range m.Agents {
		if !validAgentID(rec.ID) {
			return nil, fmt.Errorf("agent record has an invalid ID %q", rec.ID)
		}
		if !ValidRelPath(rec.Path) {
			return nil, fmt.Errorf("agent %s records an invalid relative path %q", rec.ID, rec.Path)
		}
		if !validSHA256(rec.SHA256) {
			return nil, fmt.Errorf("agent %s records an invalid sha256", rec.ID)
		}
		if rec.Bytes < 0 {
			return nil, fmt.Errorf("agent %s records a negative byte count", rec.ID)
		}
		if seenIDs[rec.ID] {
			return nil, fmt.Errorf("agent %s is recorded more than once", rec.ID)
		}
		if seenPaths[rec.Path] {
			return nil, fmt.Errorf("the path %s is recorded more than once", rec.Path)
		}
		seenIDs[rec.ID] = true
		seenPaths[rec.Path] = true
	}
	return m, nil
}

// validAgentID accepts the closed ID shape both harnesses write:
// lowercase letters, digits, and internal dashes, starting and
// ending with a letter or digit, never longer than 64 runes. A
// separator, dot, slash, or whitespace in an ID is refused — an ID
// is never a path.
func validAgentID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '-':
			if i == 0 || i == len(id)-1 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// ValidRelPath reports whether rel is a safe slash-separated path
// relative to a harness root: non-empty, clean, never absolute, with
// no empty, ".", or ".." segment and no backslash. It is the shape
// check every recorded path and every joined path must pass; the
// semantic check (exactly which paths a harness's records may carry)
// belongs to the callers.
func ValidRelPath(rel string) bool {
	if rel == "" || rel == "." || strings.HasPrefix(rel, "/") {
		return false
	}
	if strings.Contains(rel, "\\") {
		return false
	}
	if path.Clean(rel) != rel {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// validSHA256 accepts exactly 64 lowercase hex characters.
func validSHA256(sum string) bool {
	if len(sum) != 64 {
		return false
	}
	for _, r := range sum {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// JoinRoot validates rel and joins it under root, returning the
// platform path. An invalid rel is an error, never a guess: callers use
// this to resolve a recorded path without ever traversing outside the
// harness root.
func JoinRoot(root, rel string) (string, error) {
	if !ValidRelPath(rel) {
		return "", fmt.Errorf("the relative path %q is not a safe path under %s", rel, root)
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}

// Encode renders m as the exact bytes a writer stores: two-space
// indented JSON with a trailing newline, fields and records in the
// order they appear in the structs. Records are never reordered here;
// callers build them in a deterministic order so two runs over the
// same state encode byte-identically.
func (m *Manifest) Encode() ([]byte, error) {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encoding the install manifest: %v", err)
	}
	return append(data, '\n'), nil
}
