package installmanifest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Unit tests for the shared install manifest: strict decoding against
// hostile input, absence handling, the safety shape checks, and the
// pure record helpers. Every case materializes files under t.TempDir();
// nothing outside the test's temporary tree is read or written.

// writeManifestFile writes content at the manifest path under root,
// creating the .orchestra parent as needed.
func writeManifestFile(t *testing.T, root, content string) {
	t.Helper()
	p := Path(root)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// validManifestJSON is a minimal, well-formed manifest for the
// opencode harness with one recorded agent.
const validManifestJSON = `{
  "schema": 1,
  "harness": "opencode",
  "agents": [
    {
      "id": "maestro",
      "path": "agents/maestro.md",
      "sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      "bytes": 12
    }
  ]
}
`

// wantLoadFail asserts Load(root) fails with an error whose text
// contains want.
func wantLoadFail(t *testing.T, root, want string) {
	t.Helper()
	m, raw, err := Load(root)
	if err == nil {
		t.Fatalf("want a load failure mentioning %q, got manifest %+v raw %q", want, m, raw)
	}
	if m != nil || raw != nil {
		t.Fatalf("a failed load must return no manifest and no raw bytes, got %+v %q", m, raw)
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not mention %q", err.Error(), want)
	}
}

func TestLoadAbsentManifestReturnsNil(t *testing.T) {
	root := t.TempDir()
	m, raw, err := Load(root)
	if err != nil {
		t.Fatalf("absent manifest: %v", err)
	}
	if m != nil || raw != nil {
		t.Errorf("absent manifest must load as (nil, nil), got %+v %q", m, raw)
	}
}

func TestLoadValidManifest(t *testing.T) {
	root := t.TempDir()
	writeManifestFile(t, root, validManifestJSON)
	m, raw, err := Load(root)
	if err != nil {
		t.Fatalf("valid manifest: %v", err)
	}
	if m.Schema != Schema || m.Harness != HarnessOpencode {
		t.Errorf("schema/harness = %d/%q", m.Schema, m.Harness)
	}
	if len(m.Agents) != 1 || m.Agents[0].ID != "maestro" || m.Agents[0].Bytes != 12 {
		t.Errorf("record = %+v", m.Agents[0])
	}
	if string(raw) != validManifestJSON {
		t.Errorf("raw bytes are not the file's exact bytes:\n%q", raw)
	}
}

func TestLoadRefusesNonRegularManifest(t *testing.T) {
	root := t.TempDir()
	// A symlink standing where the manifest belongs: never read
	// through it.
	if err := os.MkdirAll(Dir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	target := filepath.Join(outside, "decoy.json")
	if err := os.WriteFile(target, []byte(validManifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, Path(root)); err != nil {
		t.Fatal(err)
	}
	wantLoadFail(t, root, "not a regular file")

	// A directory standing where the manifest belongs.
	root2 := t.TempDir()
	if err := os.MkdirAll(Path(root2), 0o755); err != nil {
		t.Fatal(err)
	}
	wantLoadFail(t, root2, "not a regular file")
}

func TestLoadRefusesOversizeManifest(t *testing.T) {
	root := t.TempDir()
	writeManifestFile(t, root, validManifestJSON)
	p := Path(root)
	if err := os.Truncate(p, maxManifestBytes+1); err != nil {
		t.Fatal(err)
	}
	wantLoadFail(t, root, "larger than")
}

func TestDecodeStrictRefusesHostileDocuments(t *testing.T) {
	cases := []struct {
		name string
		json string
		want string
	}{
		{"unknown top-level field", `{"schema":1,"harness":"opencode","agents":[],"extra":1}`, "not a valid manifest object"},
		{"unknown record field", `{"schema":1,"harness":"claude","agents":[{"id":"maestro","path":"agents/maestro.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1,"mode":493}]}`, "not a valid manifest object"},
		{"wrong schema", `{"schema":2,"harness":"opencode","agents":[]}`, "schema 2 is not the supported schema"},
		{"zero schema", `{"schema":0,"harness":"opencode","agents":[]}`, "schema 0 is not the supported schema"},
		{"unknown harness", `{"schema":1,"harness":"vscode","agents":[]}`, "harness \"vscode\" is not a known harness"},
		{"empty harness", `{"schema":1,"harness":"","agents":[]}`, "harness \"\" is not a known harness"},
		{"missing agents key", `{"schema":1,"harness":"opencode"}`, "agents array is missing"},
		{"null agents", `{"schema":1,"harness":"opencode","agents":null}`, "agents array is missing"},
		{"empty agents is valid", `{"schema":1,"harness":"opencode","agents":[]}`, ""},
		{"duplicate id", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"agents/maestro.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1},{"id":"maestro","path":"agents/maestro.md","sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","bytes":2}]}`, "recorded more than once"},
		{"duplicate path", `{"schema":1,"harness":"claude","agents":[{"id":"maestro","path":"agents/maestro.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1},{"id":"ranger","path":"agents/maestro.md","sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","bytes":2}]}`, "recorded more than once"},
		{"traversal path", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"../../etc/passwd","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1}]}`, "invalid relative path"},
		{"dotdot segment", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"agents/../agents/maestro.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1}]}`, "invalid relative path"},
		{"absolute path", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"/etc/hosts","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1}]}`, "invalid relative path"},
		{"backslash path", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"agents\\maestro.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1}]}`, "invalid relative path"},
		{"empty segment path", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"agents//maestro.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1}]}`, "invalid relative path"},
		{"dot prefix path", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"./agents/maestro.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1}]}`, "invalid relative path"},
		{"empty path", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1}]}`, "invalid relative path"},
		{"id with slash", `{"schema":1,"harness":"opencode","agents":[{"id":"../evil","path":"agents/maestro.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1}]}`, "invalid ID"},
		{"id with dot", `{"schema":1,"harness":"opencode","agents":[{"id":"../evil.md","path":"agents/x.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1}]}`, "invalid ID"},
		{"empty id", `{"schema":1,"harness":"opencode","agents":[{"id":"","path":"agents/x.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":1}]}`, "invalid ID"},
		{"short sha256", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"agents/maestro.md","sha256":"aaaa","bytes":1}]}`, "invalid sha256"},
		{"uppercase sha256", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"agents/maestro.md","sha256":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","bytes":1}]}`, "invalid sha256"},
		{"non-hex sha256", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"agents/maestro.md","sha256":"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz","bytes":1}]}`, "invalid sha256"},
		{"negative bytes", `{"schema":1,"harness":"opencode","agents":[{"id":"maestro","path":"agents/maestro.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bytes":-1}]}`, "negative byte count"},
		{"trailing content", validManifestJSON + `{"schema":1}`, "trailing content"},
		{"empty document", "", "not a valid manifest object"},
		{"array document", `[]`, "not a valid manifest object"},
		{"null document", `null`, "schema 0 is not the supported schema"},
	}
	for _, tc := range cases {
		if tc.want == "" {
			continue
		}
		root := t.TempDir()
		writeManifestFile(t, root, tc.json)
		wantLoadFail(t, root, tc.want)
	}
}

func TestDecodeAcceptsEmptyAgentsArray(t *testing.T) {
	root := t.TempDir()
	writeManifestFile(t, root, `{"schema":1,"harness":"opencode","agents":[]}`)
	m, _, err := Load(root)
	if err != nil {
		t.Fatalf("empty agents array is legitimate post-uninstall state: %v", err)
	}
	if m == nil || len(m.Agents) != 0 {
		t.Errorf("want an empty record set, got %+v", m)
	}
}

func TestEncodeRoundTripsThroughLoad(t *testing.T) {
	m := &Manifest{
		Schema:  Schema,
		Harness: HarnessClaude,
		Agents: []AgentRecord{
			Record("scout", AgentRelPath("scout"), []byte("scout bytes\n")),
			Record("ranger", AgentRelPath("ranger"), nil),
		},
	}
	raw, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeManifestFile(t, root, string(raw))
	back, raw2, err := Load(root)
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	if !RecordsEqual(back.Agents, m.Agents) {
		t.Errorf("round trip changed the records: %+v vs %+v", back.Agents, m.Agents)
	}
	if string(raw2) != string(raw) {
		t.Errorf("round trip changed the bytes:\n%q\n%q", raw2, raw)
	}
	if !strings.HasSuffix(string(raw), "}\n") {
		t.Errorf("encoded manifest lacks a trailing newline: %q", raw)
	}
}

func TestRecordAndSum(t *testing.T) {
	data := []byte("hello")
	rec := Record("builder", AgentRelPath("builder"), data)
	if rec.SHA256 != Sum(data) || rec.Bytes != 5 || rec.Path != "agents/builder.md" {
		t.Errorf("record = %+v", rec)
	}
	if Sum(nil) != Sum([]byte{}) {
		t.Error("the hash of no bytes must be stable")
	}
	if len(Sum(data)) != 64 || strings.ToUpper(Sum(data)) == Sum(data) {
		t.Errorf("Sum must be 64 lowercase hex chars, got %q", Sum(data))
	}
}

func TestRecordsEqual(t *testing.T) {
	a := []AgentRecord{{ID: "a"}, {ID: "b"}}
	if !RecordsEqual(a, []AgentRecord{{ID: "a"}, {ID: "b"}}) {
		t.Error("identical slices must be equal")
	}
	if RecordsEqual(a, []AgentRecord{{ID: "b"}, {ID: "a"}}) {
		t.Error("order is significant")
	}
	if RecordsEqual(a, []AgentRecord{{ID: "a"}}) {
		t.Error("length is significant")
	}
	if !RecordsEqual(nil, nil) {
		t.Error("two nil slices are equal vacuous cases")
	}
	if !RecordsEqual(nil, []AgentRecord{}) {
		t.Error("a nil slice and an empty slice are equal vacuous cases")
	}
}

func TestRemoveIDsPreservesUnmentionedRecordsAndOrder(t *testing.T) {
	m := &Manifest{
		Schema:  Schema,
		Harness: HarnessOpencode,
		Agents: []AgentRecord{
			{ID: "maestro", Path: "agents/maestro.md"},
			{ID: "ranger", Path: "agents/ranger.md"},
			{ID: "scout", Path: "agents/scout.md"},
		},
	}
	out := RemoveIDs(m, []string{"ranger"})
	if len(out.Agents) != 2 || out.Agents[0].ID != "maestro" || out.Agents[1].ID != "scout" {
		t.Errorf("RemoveIDs = %+v", out.Agents)
	}
	if len(m.Agents) != 3 {
		t.Errorf("RemoveIDs mutated its input: %+v", m.Agents)
	}
	if out.Schema != m.Schema || out.Harness != m.Harness {
		t.Errorf("RemoveIDs lost schema/harness: %+v", out)
	}
	if all := RemoveIDs(m, nil); !RecordsEqual(all.Agents, m.Agents) {
		t.Errorf("RemoveIDs with no ids must keep every record: %+v", all.Agents)
	}
}

func TestJoinRootValidatesBeforeJoining(t *testing.T) {
	root := filepath.Join(t.TempDir(), "harness")
	joined, err := JoinRoot(root, "agents/maestro.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "agents", "maestro.md"); joined != want {
		t.Errorf("JoinRoot = %q, want %q", joined, want)
	}
	for _, rel := range []string{"", "..", "../evil", "/abs", "agents//x", `a\b`, "./agents/x"} {
		if _, err := JoinRoot(root, rel); err == nil {
			t.Errorf("JoinRoot accepted the hostile path %q", rel)
		}
	}
}

func TestFixedAgentIDsAndHelpersAgree(t *testing.T) {
	seen := map[string]bool{}
	for _, id := range FixedAgentIDs {
		if seen[id] {
			t.Errorf("duplicate fixed ID %q", id)
		}
		seen[id] = true
		if !validAgentID(id) {
			t.Errorf("the fixed ID %q fails the manifest's own ID validation", id)
		}
		rel := AgentRelPath(id)
		if !ValidRelPath(rel) {
			t.Errorf("the fixed ID's relative path %q fails the path validation", rel)
		}
	}
	if len(FixedAgentIDs) != 7 {
		t.Errorf("the kit writes seven fixed roles, got %d", len(FixedAgentIDs))
	}
}

func TestValidAgentIDShape(t *testing.T) {
	valid := []string{"maestro", "a", "a-b-c", "role2"}
	invalid := []string{"", "-leading", "trailing-", "UPPER", "with space", "with/slash", "with.dot", "with_underscore", fmt.Sprintf("%65s", "a")}
	for _, id := range valid {
		if !validAgentID(id) {
			t.Errorf("validAgentID rejected %q", id)
		}
	}
	for _, id := range invalid {
		if validAgentID(id) {
			t.Errorf("validAgentID accepted %q", id)
		}
	}
}
