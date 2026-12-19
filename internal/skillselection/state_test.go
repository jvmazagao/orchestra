package skillselection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeStateFile(t *testing.T, root string, raw string) string {
	t.Helper()
	if err := os.MkdirAll(StateDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	p := StatePath(root)
	if err := os.WriteFile(p, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEncodeSelectionCanonicalBytes(t *testing.T) {
	sel, err := FromIDs([]string{"react", "commit-pr"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := EncodeSelection(sel, HarnessOpencode)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "schema": 1,
  "harness": "opencode",
  "skills": [
    "context-task",
    "commit-pr",
    "react"
  ]
}
`
	if string(raw) != want {
		t.Fatalf("encoded state is:\n%s\nwant:\n%s", string(raw), want)
	}

	again, err := EncodeSelection(sel, HarnessOpencode)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(raw) {
		t.Fatal("encoding the same selection twice must be byte-identical")
	}

	if _, err := EncodeSelection(sel, "bogus"); err == nil {
		t.Fatal("an unknown harness must be refused at encode time")
	}
}

func TestLoadSelectionRoundTrip(t *testing.T) {
	root := t.TempDir()
	sel, err := FromIDs([]string{"react", "web-research", "docs-research", "papers-research"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := EncodeSelection(sel, HarnessClaude)
	if err != nil {
		t.Fatal(err)
	}
	writeStateFile(t, root, string(raw))
	got, err := LoadSelection(root, HarnessClaude)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, *got, "context-task", "react", "web-research", "docs-research", "papers-research")
	if got.Len() != sel.Len() {
		t.Fatalf("round trip lost skills: %v", got.IDs())
	}
}

func TestLoadSelectionAbsentIsNil(t *testing.T) {
	root := t.TempDir()
	got, err := LoadSelection(root, HarnessOpencode)
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("a missing state must load as nil, got %v", got.IDs())
	}

	missing, err := LoadSelection(filepath.Join(root, "nope"), HarnessOpencode)
	if err != nil {
		t.Fatal(err)
	}
	if missing != nil {
		t.Fatal("a state under a missing root must load as nil")
	}
}

func TestLoadSelectionInvalidContentRefuses(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"unknown field", `{"schema":1,"harness":"opencode","skills":["context-task"],"extra":1}`, "not a valid skills selection object"},
		{"trailing content", `{"schema":1,"harness":"opencode","skills":["context-task"]} trailing`, "trailing content"},
		{"wrong schema", `{"schema":2,"harness":"opencode","skills":["context-task"]}`, "schema 2 is not the supported schema 1"},
		{"unknown harness", `{"schema":1,"harness":"vscode","skills":["context-task"]}`, `"vscode" is not a known harness`},
		{"missing skills key", `{"schema":1,"harness":"opencode"}`, "the skills array is missing"},
		{"empty skills array", `{"schema":1,"harness":"opencode","skills":[]}`, "the skills array is empty"},
		{"missing mandatory", `{"schema":1,"harness":"opencode","skills":["react"]}`, "must include the mandatory skill"},
		{"unknown skill", `{"schema":1,"harness":"opencode","skills":["context-task","bogus"]}`, `"bogus" is not one of the starter skills`},
		{"repeated skill", `{"schema":1,"harness":"opencode","skills":["context-task","react","react"]}`, `"react" is repeated`},
		{"partial research", `{"schema":1,"harness":"opencode","skills":["context-task","web-research"]}`, "indivisible"},
		{"not json", `nope`, "not a valid skills selection object"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeStateFile(t, root, tc.raw)
			_, err := LoadSelection(root, HarnessOpencode)
			if err == nil {
				t.Fatalf("%s state must be refused", tc.name)
			}
			for _, want := range []string{"refusing to proceed", tc.want} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q must mention %q", err.Error(), want)
				}
			}
		})
	}
}

func TestLoadSelectionWrongHarnessRefuses(t *testing.T) {
	root := t.TempDir()
	raw, err := EncodeSelection(Core(), HarnessClaude)
	if err != nil {
		t.Fatal(err)
	}
	writeStateFile(t, root, string(raw))
	_, err = LoadSelection(root, HarnessOpencode)
	if err == nil {
		t.Fatal("a claude state read as opencode must be refused")
	}
	if !strings.Contains(err.Error(), "belongs to the other harness") {
		t.Fatalf("error %q must name the harness mismatch", err.Error())
	}
}

func TestLoadSelectionRefusesSymlinkedStateFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "elsewhere"), 0o755); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(root, "elsewhere", "state.json")
	if err := os.WriteFile(real, []byte(`{"schema":1,"harness":"opencode","skills":["context-task"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(StateDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, StatePath(root)); err != nil {
		t.Fatal(err)
	}
	_, err := LoadSelection(root, HarnessOpencode)
	if err == nil {
		t.Fatal("a symlinked state file must be refused")
	}
	if !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("error %q must name the regular-file rule", err.Error())
	}
}

func TestLoadSelectionRefusesSymlinkedParentDirectory(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real-orchestra")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, stateFileName), []byte(`{"schema":1,"harness":"opencode","skills":["context-task"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, StateDir(root)); err != nil {
		t.Fatal(err)
	}
	_, err := LoadSelection(root, HarnessOpencode)
	if err == nil {
		t.Fatal("a state read through a symlinked .orchestra must be refused")
	}
	if !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("error %q must name the symlink refusal", err.Error())
	}
}

func TestLoadSelectionRefusesNonRegularAndOversizeFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(StatePath(root), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := LoadSelection(root, HarnessOpencode)
	if err == nil {
		t.Fatal("a directory at the state path must be refused")
	}
	if !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("error %q must name the regular-file rule", err.Error())
	}

	// Oversize by exactly one byte: truncating past EOF keeps the
	// JSON and zero-fills to maxStateBytes+1. Writing at offset 0
	// (the original approach) only ever produced a file of exactly
	// maxStateBytes, so the refusal came from the content decode,
	// never the size cap.
	big := t.TempDir()
	p := writeStateFile(t, big, `{"schema":1,"harness":"opencode","skills":["context-task"]}`)
	f, err := os.OpenFile(p, os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(int64(maxStateBytes) + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() <= maxStateBytes {
		t.Fatalf("fixture must exceed the cap: got %d bytes, cap %d", fi.Size(), maxStateBytes)
	}
	_, err = LoadSelection(big, HarnessOpencode)
	if err == nil {
		t.Fatal("an oversize state must be refused")
	}
	if !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("error %q must name the size cap", err.Error())
	}
}

// The size cap is a strict >, not >=: a state of exactly maxStateBytes
// (valid JSON padded with trailing whitespace to the cap) must load,
// proving the boundary and that whitespace-only padding is not
// "trailing content".
func TestLoadSelectionAcceptsStateAtExactSizeCap(t *testing.T) {
	root := t.TempDir()
	base := `{"schema":1,"harness":"opencode","skills":["context-task"]}`
	pad := maxStateBytes - len(base)
	if pad < 0 {
		t.Fatalf("the stub state (%d bytes) already exceeds the %d-byte cap", len(base), maxStateBytes)
	}
	p := writeStateFile(t, root, base+strings.Repeat(" ", pad))
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() != maxStateBytes {
		t.Fatalf("fixture must be exactly the cap: got %d bytes, want %d", fi.Size(), maxStateBytes)
	}
	got, err := LoadSelection(root, HarnessOpencode)
	if err != nil {
		t.Fatalf("a state of exactly the %d-byte cap must load: %v", maxStateBytes, err)
	}
	wantIDs(t, *got, Mandatory)
}

func TestSelectionSummaryLine(t *testing.T) {
	sel, err := FromIDs([]string{"react"})
	if err != nil {
		t.Fatal(err)
	}
	got := SelectionSummary(sel)
	if got != "2 of 10 starter skills selected: context-task, react" {
		t.Fatalf("summary %q is not the canonical rendering", got)
	}
}
