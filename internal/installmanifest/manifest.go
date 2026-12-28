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

const Schema = 1

const (
	HarnessOpencode = "opencode"
	HarnessClaude   = "claude"
)

const manifestDirName = ".orchestra"

const maxManifestBytes = 1 << 20

var FixedAgentIDs = []string{
	"maestro",
	"ranger",
	"designer",
	"builder",
	"scout",
	"researcher",
	"validator",
	"sentinel",
}

type AgentRecord struct {
	ID string `json:"id"`

	Path string `json:"path"`

	SHA256 string `json:"sha256"`

	Bytes int64 `json:"bytes"`
}

type Manifest struct {
	Schema  int           `json:"schema"`
	Harness string        `json:"harness"`
	Agents  []AgentRecord `json:"agents"`
}

func Dir(root string) string {
	return filepath.Join(root, manifestDirName)
}

func Path(root string) string {
	return filepath.Join(root, manifestDirName, "install-manifest.json")
}

func BackupsDir(root string) string {
	return filepath.Join(root, manifestDirName, "backups", "uninstall")
}

func AgentRelPath(id string) string {
	return "agents/" + id + ".md"
}

func Record(id string, rel string, data []byte) AgentRecord {
	return AgentRecord{
		ID:     id,
		Path:   rel,
		SHA256: Sum(data),
		Bytes:  int64(len(data)),
	}
}

func Sum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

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

type wire struct {
	Schema  int            `json:"schema"`
	Harness string         `json:"harness"`
	Agents  *[]AgentRecord `json:"agents"`
}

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

func JoinRoot(root, rel string) (string, error) {
	if !ValidRelPath(rel) {
		return "", fmt.Errorf("the relative path %q is not a safe path under %s", rel, root)
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}

func (m *Manifest) Encode() ([]byte, error) {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encoding the install manifest: %v", err)
	}
	return append(data, '\n'), nil
}
