// The per-harness skills-selection state: .orchestra/skills-selection.json
// under the harness root, a file separate from the install manifest and
// read with strictness no weaker than the manifest's. The file is
// user-local state, not an authorization boundary: it records what the
// user chose at install time so later runs — a models update, a second
// install, the interactive prompt's preselection — resolve the same
// selection instead of guessing. A file that exists but cannot be read,
// is not a regular file, is oversize, or fails any validation is an
// error, and the callers refuse to proceed — even a dry run — rather
// than overwrite or ignore it.
package skillselection

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const stateSchema = 1

const (
	HarnessOpencode = "opencode"
	HarnessClaude   = "claude"
)

const stateFileName = "skills-selection.json"

const maxStateBytes = 1 << 20

func StateDir(root string) string {
	return filepath.Join(root, ".orchestra")
}

func StatePath(root string) string {
	return filepath.Join(root, ".orchestra", stateFileName)
}

func LoadSelection(root, harness string) (*Selection, error) {
	p := StatePath(root)
	info, err := os.Lstat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("checking the skills selection state %s: %v", p, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing: the skills selection state %s is not a regular file; inspect or remove it yourself, then rerun", p)
	}
	if info.Size() > maxStateBytes {
		return nil, fmt.Errorf("refusing: the skills selection state %s is larger than %d bytes and cannot be one this kit wrote; inspect or remove it yourself, then rerun", p, maxStateBytes)
	}
	dir := StateDir(root)
	dinfo, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("checking the skills selection directory %s: %v", dir, err)
	}
	if dinfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing: the skills selection directory %s is a symbolic link; inspect or resolve it yourself, then rerun", dir)
	}
	if !dinfo.IsDir() {
		return nil, fmt.Errorf("refusing: the skills selection directory %s is not a directory; inspect or remove it yourself, then rerun", dir)
	}
	rinfo, err := os.Lstat(root)
	if err != nil {
		return nil, fmt.Errorf("checking the harness root %s: %v", root, err)
	}
	if rinfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing: the harness root %s is a symbolic link; inspect or resolve it yourself, then rerun", root)
	}
	if !rinfo.IsDir() {
		return nil, fmt.Errorf("refusing: the harness root %s is not a directory; inspect or resolve it yourself, then rerun", root)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("reading the skills selection state %s: %v", p, err)
	}
	sel, err := decodeSelection(raw, harness, p)
	if err != nil {
		return nil, err
	}
	return sel, nil
}

type stateDoc struct {
	Schema  int      `json:"schema"`
	Harness string   `json:"harness"`
	Skills  []string `json:"skills"`
}

func decodeSelection(raw []byte, harness string, p string) (*Selection, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var w stateDoc
	if err := dec.Decode(&w); err != nil {
		return nil, invalid(p, fmt.Errorf("not a valid skills selection object: %v", err))
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, invalid(p, errors.New("trailing content after the skills selection object"))
	}
	if w.Schema != stateSchema {
		return nil, invalid(p, fmt.Errorf("schema %d is not the supported schema %d", w.Schema, stateSchema))
	}
	switch w.Harness {
	case HarnessOpencode, HarnessClaude:
	default:
		return nil, invalid(p, fmt.Errorf("harness %q is not a known harness (%s or %s)", w.Harness, HarnessOpencode, HarnessClaude))
	}
	if w.Harness != harness {
		return nil, invalid(p, fmt.Errorf("harness %q belongs to the other harness; this one is %s", w.Harness, harness))
	}
	if w.Skills == nil {
		return nil, invalid(p, errors.New("the skills array is missing"))
	}
	if len(w.Skills) == 0 {
		return nil, invalid(p, errors.New("the skills array is empty"))
	}
	sel, err := fromIDs(w.Skills, true)
	if err != nil {
		return nil, invalid(p, err)
	}
	return &sel, nil
}

func invalid(p string, err error) error {
	return fmt.Errorf("the skills selection state %s is invalid: %v; refusing to proceed — inspect or remove it yourself, then rerun", p, err)
}

// EncodeSelection renders a selection as the exact bytes a writer
// stores: two-space indented JSON with a trailing newline, the skills
// in canonical order, so two runs resolving the same selection encode
// byte-identically and a rewrite with unchanged content can be
// detected and skipped.
func EncodeSelection(sel Selection, harness string) ([]byte, error) {
	switch harness {
	case HarnessOpencode, HarnessClaude:
	default:
		return nil, fmt.Errorf("harness %q is not a known harness (%s or %s)", harness, HarnessOpencode, HarnessClaude)
	}
	doc := stateDoc{Schema: stateSchema, Harness: harness, Skills: sel.IDs()}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encoding the skills selection state: %v", err)
	}
	return append(data, '\n'), nil
}

func SelectionSummary(sel Selection) string {
	return fmt.Sprintf("%d of %d starter skills selected: %s", sel.Len(), len(IDs), sel.String())
}
