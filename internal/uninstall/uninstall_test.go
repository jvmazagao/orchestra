package uninstall

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"agentkit/internal/installmanifest"
)

func realTemp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolving the temporary root: %v", err)
	}
	return dir
}

var fixtureTime = time.Date(2026, 12, 17, 9, 30, 0, 0, time.UTC)

func fixtureOpts(harness, root string) Options {
	return Options{
		Harness: harness,
		Root:    root,
		Now:     func() time.Time { return fixtureTime },
	}
}

const fixtureStamp = "20261217-093000"

func bodyFor(id string) string {
	return fmt.Sprintf("%s agent body BODY-MARKER do not print\n", id)
}

func writeFileT(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create parent for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func seedAgents(t *testing.T, root string, ids []string) map[string]string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "agents"), 0o755); err != nil {
		t.Fatalf("create agents dir: %v", err)
	}
	paths := make(map[string]string, len(ids))
	for _, id := range ids {
		path := filepath.Join(root, "agents", id+".md")
		writeFileT(t, path, bodyFor(id), 0o644)
		paths[id] = path
	}
	return paths
}

func writeManifestState(t *testing.T, root, harness string, ids []string) []byte {
	t.Helper()
	recs := make([]installmanifest.AgentRecord, 0, len(ids))
	for _, id := range ids {
		data, err := os.ReadFile(filepath.Join(root, "agents", id+".md"))
		if err != nil {
			t.Fatalf("read %s for the manifest fixture: %v", id, err)
		}
		recs = append(recs, installmanifest.Record(id, installmanifest.AgentRelPath(id), data))
	}
	mf := &installmanifest.Manifest{Schema: installmanifest.Schema, Harness: harness, Agents: recs}
	raw, err := mf.Encode()
	if err != nil {
		t.Fatalf("encode manifest fixture: %v", err)
	}
	writeFileT(t, installmanifest.Path(root), string(raw), 0o644)
	return raw
}

func seedHarness(t *testing.T, root, harness string, ids []string) map[string]string {
	t.Helper()
	paths := seedAgents(t, root, ids)
	writeManifestState(t, root, harness, ids)
	return paths
}

func allPaths(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(out)
	return out
}

func errText(err error) string {
	full := err.Error()
	var refused *RefusedError
	if errors.As(err, &refused) {
		full = fmt.Sprintf("%s: %s", full, strings.Join(refused.Reasons, "; "))
	}
	return full
}

func wantRefusal(t *testing.T, err error, plan *Plan, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want a refusal mentioning %q, got plan %+v", want, plan)
	}
	if plan != nil {
		t.Fatalf("a refused run must return no plan, got %+v", plan)
	}
	if full := errText(err); !strings.Contains(full, want) {
		t.Errorf("error %q does not mention %q", full, want)
	}
}

func planNote(plan *Plan, want string) bool {
	for _, note := range plan.Notes {
		if strings.Contains(note, want) {
			return true
		}
	}
	return false
}

func TestPrepareRejectsBadOptions(t *testing.T) {
	root := realTemp(t)
	plan, err := Prepare(Options{Harness: "vscode", Root: root, Now: func() time.Time { return fixtureTime }})
	wantRefusal(t, err, plan, "harness must be opencode or claude")

	plan, err = Prepare(fixtureOpts(installmanifest.HarnessOpencode, ""))
	wantRefusal(t, err, plan, "harness root is required")
}

func TestPrepareMissingRootIsNoop(t *testing.T) {
	base := realTemp(t)
	root := filepath.Join(base, "opencode")
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatalf("a missing harness root is a no-op, not a failure: %v", err)
	}
	if !plan.Noop() || len(plan.Items) != 0 {
		t.Errorf("missing root must plan nothing: %+v", plan)
	}
	if !planNote(plan, "harness root does not exist") {
		t.Errorf("missing root note missing: %v", plan.Notes)
	}
	if got := allPaths(t, base); !reflect.DeepEqual(got, []string{"."}) {
		t.Errorf("planning wrote something: %v", got)
	}
}

func TestPrepareRefusesNonDirectoryRoot(t *testing.T) {
	base := realTemp(t)
	root := filepath.Join(base, "notadir")
	writeFileT(t, root, "regular file standing where a harness root belongs", 0o644)
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	wantRefusal(t, err, plan, "exists and is not a directory")
}

func TestPrepareRefusesSymlinkedAncestor(t *testing.T) {
	base := realTemp(t)
	holder := filepath.Join(base, "holder")
	if err := os.MkdirAll(holder, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(holder, link); err != nil {
		t.Fatal(err)
	}
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, filepath.Join(link, "opencode")))
	wantRefusal(t, err, plan, "symbolic link")
	if full := errText(err); !strings.Contains(full, link) {
		t.Errorf("the refusal must name the symlinked component %s: %s", link, full)
	}
}

func TestPrepareRefusesSymlinkedRootAndAgentsDir(t *testing.T) {
	base := realTemp(t)

	decoy := filepath.Join(base, "decoy-root")
	if err := os.MkdirAll(decoy, 0o755); err != nil {
		t.Fatal(err)
	}
	rootLink := filepath.Join(base, "root-link")
	if err := os.Symlink(decoy, rootLink); err != nil {
		t.Fatal(err)
	}
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, rootLink))
	wantRefusal(t, err, plan, "is a symbolic link")
	if full := errText(err); !strings.Contains(full, rootLink) {
		t.Errorf("the refusal must name the symlinked root %s: %s", rootLink, full)
	}

	root := filepath.Join(base, "opencode")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	agentsDecoy := filepath.Join(base, "agents-decoy")
	if err := os.MkdirAll(agentsDecoy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(agentsDecoy, filepath.Join(root, "agents")); err != nil {
		t.Fatal(err)
	}
	plan, err = Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	wantRefusal(t, err, plan, "agents is not a real directory")
}

func TestPrepareNoManifestWithLegacyAgentsRefuses(t *testing.T) {
	cases := []struct {
		harness string
		command string
	}{
		{installmanifest.HarnessOpencode, "orchestra install opencode --global"},
		{installmanifest.HarnessClaude, "orchestra install claude --global"},
	}
	for _, tc := range cases {
		root := realTemp(t)
		paths := seedAgents(t, root, []string{"maestro", "ranger"})
		before := allPaths(t, root)

		plan, err := Prepare(fixtureOpts(tc.harness, root))
		wantRefusal(t, err, plan, "no install manifest is recorded")
		full := errText(err)

		if !strings.Contains(full, tc.command) {
			t.Errorf("the refusal must name the reinstall command %s: %s", tc.command, full)
		}
		if !strings.Contains(full, "not a harmless fix") {
			t.Errorf("the refusal must not present reinstalling as harmless: %s", full)
		}
		if !strings.Contains(full, "replaces agent files with the kit's versions") {
			t.Errorf("the refusal must say the install replaces agent files: %s", full)
		}
		for _, path := range paths {
			if !strings.Contains(full, path) {
				t.Errorf("the refusal must name %s: %s", path, full)
			}
		}
		if !strings.Contains(full, "never claims to recognize legacy files") {
			t.Errorf("the refusal must say plainly that legacy files are not recognized: %s", full)
		}
		if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
			t.Errorf("the refusal wrote something:\nbefore=%v\nafter=%v", before, after)
		}
	}
}

func TestPrepareNoManifestRefusesSymlinkAndDirectoryCandidates(t *testing.T) {

	base := realTemp(t)
	root := filepath.Join(base, "opencode")
	if err := os.MkdirAll(filepath.Join(root, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	decoy := filepath.Join(base, "decoy-maestro.md")
	writeFileT(t, decoy, "decoy BODY-MARKER", 0o644)
	maestro := filepath.Join(root, "agents", "maestro.md")
	if err := os.Symlink(decoy, maestro); err != nil {
		t.Fatal(err)
	}
	before := allPaths(t, root)

	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	wantRefusal(t, err, plan, "no install manifest is recorded")
	if full := errText(err); !strings.Contains(full, maestro) || !strings.Contains(full, "not even a regular file") {
		t.Errorf("the refusal must name the symlinked candidate %s: %s", maestro, full)
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("the refusal wrote something:\nbefore=%v\nafter=%v", before, after)
	}
	if data, rerr := os.ReadFile(decoy); rerr != nil || string(data) != "decoy BODY-MARKER" {
		t.Errorf("the decoy behind the symlink was touched: err=%v", rerr)
	}

	root = realTemp(t)
	dirCandidate := filepath.Join(root, "agents", "maestro.md")
	if err := os.MkdirAll(dirCandidate, 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err = Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	wantRefusal(t, err, plan, "no install manifest is recorded")
	if full := errText(err); !strings.Contains(full, dirCandidate) {
		t.Errorf("the refusal must name the directory candidate %s: %s", dirCandidate, full)
	}
}

func TestPrepareNoManifestNoAgentsIsNoop(t *testing.T) {
	root := realTemp(t)
	if err := os.MkdirAll(filepath.Join(root, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	if err != nil {
		t.Fatalf("absent agents without a manifest is a no-op: %v", err)
	}
	if !plan.Noop() {
		t.Errorf("want a no-op plan, got %+v", plan)
	}
	if !planNote(plan, "no install manifest is recorded") {
		t.Errorf("the no-op note is missing: %v", plan.Notes)
	}
}

func TestPrepareRefusesWrongHarnessManifest(t *testing.T) {
	root := realTemp(t)
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	wantRefusal(t, err, plan, "records the opencode harness, not claude")
}

func TestPrepareRefusesForeignRecords(t *testing.T) {

	root := realTemp(t)
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	raw := "{\n  \"schema\": 1,\n  \"harness\": \"opencode\",\n  \"agents\": [\n    {\n      \"id\": \"maestro\",\n      \"path\": \"docs/maestro.md\",\n      \"sha256\": \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\n      \"bytes\": 3\n    }\n  ]\n}\n"
	writeFileT(t, installmanifest.Path(root), raw, 0o644)
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	wantRefusal(t, err, plan, "not a file this kit's installer writes")

	root = realTemp(t)
	seedAgents(t, root, []string{"maestro"})
	writeManifestState(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	decoy := filepath.Join(root, "agents", "intruder.md")
	writeFileT(t, decoy, bodyFor("intruder"), 0o644)
	raw = "{\n  \"schema\": 1,\n  \"harness\": \"opencode\",\n  \"agents\": [\n    {\n      \"id\": \"intruder\",\n      \"path\": \"agents/intruder.md\",\n      \"sha256\": \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\n      \"bytes\": 3\n    }\n  ]\n}\n"
	writeFileT(t, installmanifest.Path(root), raw, 0o644)
	plan, err = Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	wantRefusal(t, err, plan, "not a file this kit's installer writes")
}

func TestPrepareRefusesSymlinkedAgentFile(t *testing.T) {
	base := realTemp(t)
	root := filepath.Join(base, "opencode")
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro", "ranger"})
	// Swap one recorded file for a symlink to a decoy OUTSIDE the
	// root: the run must refuse rather than read or move through it.
	maestro := filepath.Join(root, "agents", "maestro.md")
	if err := os.Remove(maestro); err != nil {
		t.Fatal(err)
	}
	decoy := filepath.Join(base, "decoy.md")
	writeFileT(t, decoy, "decoy BODY-MARKER", 0o644)
	if err := os.Symlink(decoy, maestro); err != nil {
		t.Fatal(err)
	}
	before := allPaths(t, root)

	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	wantRefusal(t, err, plan, "is not a regular file")
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("the refusal wrote something:\nbefore=%v\nafter=%v", before, after)
	}
	if data, err := os.ReadFile(decoy); err != nil || string(data) != "decoy BODY-MARKER" {
		t.Errorf("the decoy behind the symlink was touched: err=%v data=%q", err, data)
	}
}

func TestPrepareRefusesSymlinkedBookkeepingDir(t *testing.T) {
	base := realTemp(t)
	root := filepath.Join(base, "opencode")
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	if err := os.MkdirAll(installmanifest.BackupsDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	decoy := filepath.Join(base, "backups-decoy")
	if err := os.MkdirAll(decoy, 0o755); err != nil {
		t.Fatal(err)
	}
	uninstallLink := installmanifest.BackupsDir(root)
	if err := os.Remove(uninstallLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(decoy, uninstallLink); err != nil {
		t.Fatal(err)
	}
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	wantRefusal(t, err, plan, "uninstall is not a real directory")
}

func TestPrepareReportsAbsentRecords(t *testing.T) {
	root := realTemp(t)
	paths := seedHarness(t, root, installmanifest.HarnessClaude, []string{"maestro", "ranger", "builder", "scout"})

	if err := os.Remove(paths["scout"]); err != nil {
		t.Fatal(err)
	}
	before := allPaths(t, root)

	plan, err := Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	if err != nil {
		t.Fatalf("a recorded agent whose file is already gone plans, it does not refuse: %v", err)
	}
	if len(plan.AbsentIDs) != 1 || plan.AbsentIDs[0] != "scout" {
		t.Errorf("AbsentIDs = %v, want [scout]", plan.AbsentIDs)
	}
	if len(plan.Items) != 3 {
		t.Fatalf("Items = %d, want the three present files", len(plan.Items))
	}
	for i, wantID := range []string{"maestro", "ranger", "builder"} {
		if plan.Items[i].ID != wantID {
			t.Errorf("Items[%d].ID = %s, want %s (fixed-ID order)", i, plan.Items[i].ID, wantID)
		}
		if plan.Items[i].Source != paths[wantID] {
			t.Errorf("Items[%d].Source = %s, want %s", i, plan.Items[i].Source, paths[wantID])
		}
	}
	if !planNote(plan, "never touched") {
		t.Errorf("the preservation note is missing: %v", plan.Notes)
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("Prepare wrote something:\nbefore=%v\nafter=%v", before, after)
	}
}

func TestPrepareRefusesModifiedRecordedAgent(t *testing.T) {
	root := realTemp(t)
	paths := seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro", "ranger", "builder"})

	if err := os.Chmod(paths["ranger"], 0o600); err != nil {
		t.Fatal(err)
	}

	writeFileT(t, paths["builder"], "edited builder body BODY-MARKER\n", 0o644)

	otherRoot := realTemp(t)
	seedHarness(t, otherRoot, installmanifest.HarnessClaude, []string{"maestro"})
	otherBefore := allPaths(t, otherRoot)
	before := allPaths(t, root)

	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	wantRefusal(t, err, plan, "was modified after the install that recorded it")
	if full := errText(err); !strings.Contains(full, paths["builder"]) {
		t.Errorf("the refusal must name the modified file %s: %s", paths["builder"], full)
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("the refusal wrote something:\nbefore=%v\nafter=%v", before, after)
	}

	data, err := os.ReadFile(paths["maestro"])
	if err != nil || string(data) != bodyFor("maestro") {
		t.Errorf("the clean maestro was touched: err=%v", err)
	}
	info, err := os.Lstat(paths["ranger"])
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the clean ranger's mode did not survive: err=%v mode=%v", err, info)
	}
	if otherAfter := allPaths(t, otherRoot); !reflect.DeepEqual(otherBefore, otherAfter) {
		t.Errorf("the other harness was touched:\nbefore=%v\nafter=%v", otherBefore, otherAfter)
	}
}

func TestPrepareRefusesUnrecordedCandidateWithManifest(t *testing.T) {

	root := realTemp(t)
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	decoyPath := filepath.Join(root, "agents", "ranger.md")
	writeFileT(t, decoyPath, "hand-written ranger BODY-MARKER\n", 0o644)
	before := allPaths(t, root)

	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	wantRefusal(t, err, plan, "does not record it")
	if full := errText(err); !strings.Contains(full, decoyPath) {
		t.Errorf("the refusal must name the unrecorded file %s: %s", decoyPath, full)
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("the refusal wrote something:\nbefore=%v\nafter=%v", before, after)
	}

	root = realTemp(t)
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	decoy := filepath.Join(root, "agents", "decoy-ranger.md")
	writeFileT(t, decoy, "decoy BODY-MARKER", 0o644)
	rangerPath := filepath.Join(root, "agents", "ranger.md")
	if err := os.Symlink(decoy, rangerPath); err != nil {
		t.Fatal(err)
	}
	plan, err = Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	wantRefusal(t, err, plan, "does not record it")
	if full := errText(err); !strings.Contains(full, "symbolic link") || !strings.Contains(full, rangerPath) {
		t.Errorf("the refusal must name the unrecorded symlink %s: %s", rangerPath, full)
	}
	if data, rerr := os.ReadFile(decoy); rerr != nil || string(data) != "decoy BODY-MARKER" {
		t.Errorf("the decoy behind the symlink was touched: err=%v", rerr)
	}

	root = realTemp(t)
	seedHarness(t, root, installmanifest.HarnessClaude, []string{"maestro"})
	dirPath := filepath.Join(root, "agents", "ranger.md")
	if err := os.MkdirAll(dirPath, 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err = Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	wantRefusal(t, err, plan, "does not record it")
	if full := errText(err); !strings.Contains(full, dirPath) {
		t.Errorf("the refusal must name the unrecorded directory %s: %s", dirPath, full)
	}
}

func TestPrepareOpenCodeDefaultAgentWarning(t *testing.T) {

	root := realTemp(t)
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro", "ranger"})
	writeFileT(t, filepath.Join(root, "opencode.json"), "{\"default_agent\": \"maestro\"}\n", 0o644)
	before := allPaths(t, root)

	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatalf("a default_agent finding is a warning, not a refusal: %v", err)
	}
	if !planNote(plan, "names default_agent maestro") {
		t.Errorf("the default_agent warning is missing: %v", plan.Notes)
	}
	if !planNote(plan, "the config file itself is never modified") {
		t.Errorf("the warning must say the config is never modified: %v", plan.Notes)
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("Prepare touched the config:\nbefore=%v\nafter=%v", before, after)
	}

	root = realTemp(t)
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	writeFileT(t, filepath.Join(root, "opencode.jsonc"), "// pick a default\n{\n  \"default_agent\": \"maestro\" // the one\n}\n", 0o644)
	plan, err = Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatalf("jsonc config probe: %v", err)
	}
	if !planNote(plan, "names default_agent maestro") {
		t.Errorf("the jsonc default_agent warning is missing: %v", plan.Notes)
	}

	root = realTemp(t)
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	writeFileT(t, filepath.Join(root, "opencode.json"), "{\"default_agent\": \"validator\"}\n", 0o644)
	plan, err = Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatalf("unrelated default_agent: %v", err)
	}
	if planNote(plan, "default_agent") {
		t.Errorf("a default_agent outside the removed set must not warn: %v", plan.Notes)
	}

	root = realTemp(t)
	seedHarness(t, root, installmanifest.HarnessClaude, []string{"maestro"})
	writeFileT(t, filepath.Join(root, "opencode.json"), "{\"default_agent\": \"maestro\"}\n", 0o644)
	plan, err = Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	if err != nil {
		t.Fatalf("claude prepare: %v", err)
	}
	if planNote(plan, "default_agent") {
		t.Errorf("claude never probes default_agent: %v", plan.Notes)
	}
}

func TestPlanRenderingNeverPrintsFileContents(t *testing.T) {
	root := realTemp(t)
	paths := seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro", "ranger", "builder"})

	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatal(err)
	}
	for name, rendered := range map[string]string{
		"Summary":  plan.Summary(),
		"Describe": plan.Describe(),
	} {
		if strings.Contains(rendered, "BODY-MARKER") {
			t.Errorf("%s leaks file contents:\n%s", name, rendered)
		}
		if !strings.Contains(rendered, paths["maestro"]) {
			t.Errorf("%s does not name the moving file %s:\n%s", name, paths["maestro"], rendered)
		}
	}
	if !strings.Contains(plan.Summary(), "Type yes to continue") {
		t.Errorf("Summary must carry the confirmation ask:\n%s", plan.Summary())
	}
	if !strings.Contains(plan.Summary(), installmanifest.BackupsDir(plan.Root)) {
		t.Errorf("Summary must name the backup base:\n%s", plan.Summary())
	}
}

func TestApplyMovesFilesAndDropsOnlyMovedRecords(t *testing.T) {
	root := realTemp(t)
	paths := seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro", "ranger", "builder", "scout"})

	if err := os.Chmod(paths["ranger"], 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(paths["scout"]); err != nil {
		t.Fatal(err)
	}

	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Apply(fixtureOpts(installmanifest.HarnessOpencode, root), plan)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}

	wantDir := filepath.Join(installmanifest.BackupsDir(root), fixtureStamp+".1")
	if res.BackupDir != wantDir {
		t.Errorf("BackupDir = %s, want %s", res.BackupDir, wantDir)
	}
	if len(res.Moved) != 3 || res.Moved[0] != paths["maestro"] || res.Moved[1] != paths["ranger"] || res.Moved[2] != paths["builder"] {
		t.Errorf("Moved = %v, want the three present files in fixed-ID order", res.Moved)
	}
	if !res.ManifestRewritten {
		t.Error("the manifest rewrite must be reported")
	}

	for _, id := range []string{"maestro", "ranger", "builder"} {
		src := paths[id]
		if _, err := os.Lstat(src); !os.IsNotExist(err) {
			t.Errorf("%s still exists after the move (lstat: %v)", src, err)
		}
		dst := filepath.Join(wantDir, id+".md")
		data, err := os.ReadFile(dst)
		if err != nil {
			t.Fatalf("the moved file is not in the backup: %v", err)
		}
		wantBody := bodyFor(id)
		if string(data) != wantBody {
			t.Errorf("the backup copy of %s is not byte-identical", id)
		}
		info, err := os.Lstat(dst)
		if err != nil {
			t.Fatal(err)
		}
		wantMode := os.FileMode(0o644)
		if id == "ranger" {
			wantMode = 0o600
		}
		if info.Mode().Perm() != wantMode {
			t.Errorf("the backup copy of %s has mode %v, want %v", id, info.Mode().Perm(), wantMode)
		}
	}

	sidecarRaw, err := os.ReadFile(filepath.Join(wantDir, sidecarName))
	if err != nil {
		t.Fatalf("the backup record is missing: %v", err)
	}
	if strings.Contains(string(sidecarRaw), "BODY-MARKER") {
		t.Errorf("the backup record leaks file contents:\n%s", sidecarRaw)
	}
	var sidecar struct {
		Schema  int    `json:"schema"`
		Kind    string `json:"kind"`
		Harness string `json:"harness"`
		Time    string `json:"time"`
		Moved   []struct {
			ID     string `json:"id"`
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
			Bytes  int64  `json:"bytes"`
		} `json:"moved"`
	}
	if err := json.Unmarshal(sidecarRaw, &sidecar); err != nil {
		t.Fatalf("the backup record does not decode: %v", err)
	}
	if sidecar.Kind != "uninstall-backup" || sidecar.Harness != installmanifest.HarnessOpencode || sidecar.Time == "" {
		t.Errorf("backup record header = %+v", sidecar)
	}
	if len(sidecar.Moved) != 3 {
		t.Fatalf("backup record entries = %d, want 3", len(sidecar.Moved))
	}
	for i, wantID := range []string{"maestro", "ranger", "builder"} {
		e := sidecar.Moved[i]
		if e.ID != wantID || e.Path != installmanifest.AgentRelPath(wantID) {
			t.Errorf("backup record entry %d = %+v, want %s at %s", i, e, wantID, installmanifest.AgentRelPath(wantID))
		}
		if e.SHA256 == "" || e.Bytes == 0 {
			t.Errorf("backup record entry %d lacks hash or size: %+v", i, e)
		}
	}

	m, _, err := installmanifest.Load(root)
	if err != nil {
		t.Fatalf("the rewritten manifest must still decode strictly: %v", err)
	}
	if len(m.Agents) != 1 || m.Agents[0].ID != "scout" {
		t.Errorf("the rewritten manifest = %+v, want only the stale scout record", m.Agents)
	}

	if info, err := os.Lstat(filepath.Join(root, "agents")); err != nil || !info.IsDir() {
		t.Errorf("the agents directory must survive the uninstall: err=%v", err)
	}
	if rendered := res.Describe(); !strings.Contains(rendered, "nothing was deleted") {
		t.Errorf("Describe must say nothing was deleted:\n%s", rendered)
	}
	if strings.Contains(res.Describe(), "BODY-MARKER") {
		t.Errorf("Describe leaks file contents:\n%s", res.Describe())
	}
}

func TestApplyNoopNeverWrites(t *testing.T) {
	root := realTemp(t)

	paths := seedHarness(t, root, installmanifest.HarnessClaude, []string{"maestro", "ranger"})
	for _, path := range paths {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	before := allPaths(t, root)

	plan, err := Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Noop() {
		t.Fatalf("want a no-op plan, got %+v", plan)
	}
	res, err := Apply(fixtureOpts(installmanifest.HarnessClaude, root), plan)
	if err != nil {
		t.Fatalf("a no-op apply must succeed: %v", err)
	}
	if res.BackupDir != "" || len(res.Moved) != 0 || res.ManifestRewritten {
		t.Errorf("a no-op apply reported work: %+v", res)
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("a no-op apply wrote something:\nbefore=%v\nafter=%v", before, after)
	}
}

func TestApplyRejectsForeignPlan(t *testing.T) {
	root := realTemp(t)
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Apply(fixtureOpts(installmanifest.HarnessOpencode, root), nil); err == nil {
		t.Error("a nil plan must be refused")
	}

	if _, err := Apply(fixtureOpts(installmanifest.HarnessClaude, root), plan); err == nil {
		t.Error("a plan for another harness must be refused")
	}

	other := realTemp(t)
	if _, err := Apply(fixtureOpts(installmanifest.HarnessOpencode, other), plan); err == nil {
		t.Error("a plan for another root must be refused")
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(wd, root); err == nil {
		opts := fixtureOpts(installmanifest.HarnessOpencode, rel)
		if _, err := Apply(opts, plan); err != nil {
			t.Errorf("a relative spelling of the same root must be accepted: %v", err)
		}
	}
}

func TestApplyPreflightManifestChangedAbortsBeforeAnyWrite(t *testing.T) {
	root := realTemp(t)
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro", "ranger"})
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatal(err)
	}

	manifestPath := installmanifest.Path(root)
	writeFileT(t, manifestPath, "{\n  \"schema\": 1,\n  \"harness\": \"opencode\",\n  \"agents\": []\n}\n", 0o644)
	before := allPaths(t, root)
	if _, err := Apply(fixtureOpts(installmanifest.HarnessOpencode, root), plan); err == nil {
		t.Fatal("a changed manifest must abort the apply")
	} else if !strings.Contains(err.Error(), "changed or disappeared") {
		t.Errorf("the abort must name the changed manifest: %v", err)
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("the abort wrote something:\nbefore=%v\nafter=%v", before, after)
	}

	root = realTemp(t)
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	plan, err = Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(installmanifest.Path(root)); err != nil {
		t.Fatal(err)
	}
	before = allPaths(t, root)
	if _, err := Apply(fixtureOpts(installmanifest.HarnessOpencode, root), plan); err == nil {
		t.Fatal("a vanished manifest must abort the apply")
	} else if !strings.Contains(err.Error(), "changed or disappeared") {
		t.Errorf("the abort must name the vanished manifest: %v", err)
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("the abort wrote something:\nbefore=%v\nafter=%v", before, after)
	}
}

func TestApplyPreflightFileChangedAbortsBeforeAnyWrite(t *testing.T) {
	root := realTemp(t)
	paths := seedHarness(t, root, installmanifest.HarnessClaude, []string{"maestro", "ranger"})
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	if err != nil {
		t.Fatal(err)
	}

	writeFileT(t, paths["ranger"], "edited after planning BODY-MARKER\n", 0o644)
	before := allPaths(t, root)
	if _, err := Apply(fixtureOpts(installmanifest.HarnessClaude, root), plan); err == nil {
		t.Fatal("a changed file must abort the apply")
	} else {
		full := errText(err)
		if !strings.Contains(full, "was modified after the install that recorded it") {
			t.Errorf("the abort must say the file drifted: %s", full)
		}
		if !strings.Contains(full, paths["ranger"]) {
			t.Errorf("the abort must name the changed file: %s", full)
		}
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("the abort wrote something — even a backup directory:\nbefore=%v\nafter=%v", before, after)
	}

	m, _, err := installmanifest.Load(root)
	if err != nil || len(m.Agents) != 2 {
		t.Errorf("the manifest must be untouched after an aborted apply: err=%v agents=%+v", err, m)
	}
}

func TestApplyPreflightSymlinkSwapAbortsBeforeAnyWrite(t *testing.T) {
	base := realTemp(t)
	root := filepath.Join(base, "claude")
	paths := seedHarness(t, root, installmanifest.HarnessClaude, []string{"maestro"})
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(paths["maestro"]); err != nil {
		t.Fatal(err)
	}
	decoy := filepath.Join(base, "decoy.md")
	writeFileT(t, decoy, "decoy", 0o644)
	if err := os.Symlink(decoy, paths["maestro"]); err != nil {
		t.Fatal(err)
	}
	before := allPaths(t, root)
	if _, err := Apply(fixtureOpts(installmanifest.HarnessClaude, root), plan); err == nil {
		t.Fatal("a swapped file must abort the apply")
	} else {
		full := errText(err)
		if !strings.Contains(full, "is not a regular file") {
			t.Errorf("the abort must refuse the swapped file: %s", full)
		}
		if !strings.Contains(full, paths["maestro"]) {
			t.Errorf("the abort must name the swapped file: %s", full)
		}
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("the abort wrote something:\nbefore=%v\nafter=%v", before, after)
	}
}

func TestApplyStopsWhenUnrecordedCandidateAppears(t *testing.T) {
	root := realTemp(t)
	seedHarness(t, root, installmanifest.HarnessClaude, []string{"maestro", "ranger"})
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	if err != nil {
		t.Fatal(err)
	}

	intruder := filepath.Join(root, "agents", "builder.md")
	writeFileT(t, intruder, "appeared after planning BODY-MARKER\n", 0o644)
	before := allPaths(t, root)

	_, err = Apply(fixtureOpts(installmanifest.HarnessClaude, root), plan)
	if err == nil {
		t.Fatal("an unrecorded candidate appearing after confirmation must stop the apply")
	}
	full := errText(err)
	if !strings.Contains(full, "does not record it") || !strings.Contains(full, intruder) {
		t.Errorf("the stop must name the unrecorded candidate: %s", full)
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("the stopped apply wrote something:\nbefore=%v\nafter=%v", before, after)
	}

	for _, id := range []string{"maestro", "ranger"} {
		path := filepath.Join(root, "agents", id+".md")
		data, rerr := os.ReadFile(path)
		if rerr != nil || string(data) != bodyFor(id) {
			t.Errorf("%s did not survive untouched: err=%v", path, rerr)
		}
	}
}

func TestApplyStopsWhenRecordedAbsentFileAppears(t *testing.T) {
	root := realTemp(t)
	paths := seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro", "scout"})
	if err := os.Remove(paths["scout"]); err != nil {
		t.Fatal(err)
	}
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Items) != 1 || len(plan.AbsentIDs) != 1 || plan.AbsentIDs[0] != "scout" {
		t.Fatalf("the fixture plan is wrong: items=%d absent=%v", len(plan.Items), plan.AbsentIDs)
	}

	writeFileT(t, paths["scout"], bodyFor("scout"), 0o644)
	before := allPaths(t, root)

	_, err = Apply(fixtureOpts(installmanifest.HarnessOpencode, root), plan)
	if err == nil {
		t.Fatal("a recorded agent appearing after confirmation must stop the apply")
	}
	full := errText(err)
	if !strings.Contains(full, "was not present when the plan was confirmed") || !strings.Contains(full, paths["scout"]) {
		t.Errorf("the stop must name the appeared agent: %s", full)
	}
	if after := allPaths(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("the stopped apply wrote something:\nbefore=%v\nafter=%v", before, after)
	}
}

func TestApplyChainChangedToSymlinkAborts(t *testing.T) {
	base := realTemp(t)
	root := filepath.Join(base, "opencode")
	seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro"})
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(root, root+".moved"); err != nil {
		t.Fatal(err)
	}
	decoy := filepath.Join(base, "decoy-root")
	if err := os.MkdirAll(decoy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(decoy, root); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(fixtureOpts(installmanifest.HarnessOpencode, root), plan); err == nil {
		t.Fatal("a symlinked root must abort the apply")
	} else if full := errText(err); !strings.Contains(full, "symbolic link") {
		t.Errorf("the abort must name the symlinked chain: %s", full)
	}
}

func TestApplyRollsBackWhenManifestUpdateFails(t *testing.T) {
	root := realTemp(t)
	paths := seedHarness(t, root, installmanifest.HarnessOpencode, []string{"maestro", "ranger"})
	manifestRaw, err := os.ReadFile(installmanifest.Path(root))
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(installmanifest.BackupsDir(root), 0o755); err != nil {
		t.Fatal(err)
	}

	plan, err := Prepare(fixtureOpts(installmanifest.HarnessOpencode, root))
	if err != nil {
		t.Fatal(err)
	}

	// Sabotage: after the moves, the manifest rewrite needs to create
	// its temp file inside .orchestra — a read-only .orchestra fails
	// that, and the run must put every moved file back.
	if err := os.Chmod(installmanifest.Dir(root), 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(installmanifest.Dir(root), 0o755) }()

	_, err = Apply(fixtureOpts(installmanifest.HarnessOpencode, root), plan)
	if err == nil {
		t.Fatal("the blocked manifest rewrite must fail the apply")
	}
	if !strings.Contains(err.Error(), "the install manifest") {
		t.Errorf("the failure must name the manifest: %v", err)
	}
	if !strings.Contains(err.Error(), "rolled back: every moved file was restored") {
		t.Errorf("the failure must report the full restore: %v", err)
	}

	for _, id := range []string{"maestro", "ranger"} {
		data, err := os.ReadFile(paths[id])
		if err != nil || string(data) != bodyFor(id) {
			t.Errorf("%s was not restored: err=%v", paths[id], err)
		}
	}
	if _, err := os.Lstat(filepath.Join(installmanifest.BackupsDir(root), fixtureStamp+".1")); !os.IsNotExist(err) {
		t.Errorf("the backup directory survived a fully rolled-back run (lstat: %v)", err)
	}

	current, err := os.ReadFile(installmanifest.Path(root))
	if err != nil || string(current) != string(manifestRaw) {
		t.Errorf("the manifest was modified by the failed run: err=%v", err)
	}
}

func TestApplyBackupDirCollisionBumpsAttempt(t *testing.T) {
	root := realTemp(t)
	seedHarness(t, root, installmanifest.HarnessClaude, []string{"maestro"})
	plan, err := Prepare(fixtureOpts(installmanifest.HarnessClaude, root))
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(installmanifest.BackupsDir(root), fixtureStamp+".1"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := Apply(fixtureOpts(installmanifest.HarnessClaude, root), plan)
	if err != nil {
		t.Fatalf("apply with a colliding backup name: %v", err)
	}
	if want := filepath.Join(installmanifest.BackupsDir(root), fixtureStamp+".2"); res.BackupDir != want {
		t.Errorf("BackupDir = %s, want %s", res.BackupDir, want)
	}
}

func TestRefusedErrorPluralization(t *testing.T) {
	if got := (&RefusedError{Reasons: []string{"one"}}).Error(); got != "refusing to uninstall: 1 reason" {
		t.Errorf("single reason renders %q", got)
	}
	if got := (&RefusedError{Reasons: []string{"one", "two"}}).Error(); got != "refusing to uninstall: 2 reasons" {
		t.Errorf("two reasons render %q", got)
	}
}
