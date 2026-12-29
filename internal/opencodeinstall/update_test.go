package opencodeinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"agentkit/internal/installmanifest"
	"agentkit/internal/skillselection"
)

func newModelsFor() map[string]string {
	models := map[string]string{}
	for _, spec := range fixedRoles {
		models[spec.id] = "provider2/m2-" + spec.id
	}
	return models
}

func runUpdate(t *testing.T, kitRoot, globalRoot string, newModels map[string]string, dryRun bool, hook func(string) error) (*UpdateResult, error) {
	t.Helper()
	return RunModelsUpdate(UpdateOptions{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		NewModels:  newModels,
		DryRun:     dryRun,
		Now:        fixedClock,
		Hook:       hook,
	})
}

func TestModelsUpdateChangesOnlyModelLines(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	configBefore, err := os.ReadFile(filepath.Join(global, "opencode.json"))
	if err != nil {
		t.Fatal(err)
	}

	before := map[string]string{}
	for _, spec := range fixedRoles {
		data, err := os.ReadFile(filepath.Join(global, "agents", spec.id+".md"))
		if err != nil {
			t.Fatal(err)
		}
		before[spec.id] = string(data)
	}

	res, err := runUpdate(t, kit, global, newModelsFor(), false, nil)
	if err != nil {
		t.Fatalf("models update: %v", err)
	}
	if len(res.Updates) != len(fixedRoles) {
		t.Fatalf("updates = %d, want %d", len(res.Updates), len(fixedRoles))
	}
	if len(res.Backups) != len(fixedRoles) {
		t.Errorf("backups = %d, want one per changed agent", len(res.Backups))
	}

	for _, spec := range fixedRoles {
		data, err := os.ReadFile(filepath.Join(global, "agents", spec.id+".md"))
		if err != nil {
			t.Fatal(err)
		}
		after := string(data)
		want := strings.Replace(before[spec.id], "model: provider/m-"+spec.id, "model: provider2/m2-"+spec.id, 1)
		if after != want {
			t.Errorf("agent %s: content changed beyond the model line", spec.id)
		}

		backup := filepath.Join(global, "agents", spec.id+".md") + ".agentsync.backup." + fixtureStamp + ".1"
		backupData, err := os.ReadFile(backup)
		if err != nil || string(backupData) != before[spec.id] {
			t.Errorf("agent %s: backup does not hold the original bytes (err=%v)", spec.id, err)
		}
	}

	configAfter, err := os.ReadFile(filepath.Join(global, "opencode.json"))
	if err != nil || !reflect.DeepEqual(configBefore, configAfter) {
		t.Error("models update touched the global config")
	}
}

func TestModelsUpdateUnchangedModelWritesNothing(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	before := allPaths(t, global)

	res, err := runUpdate(t, kit, global, validModels(), false, nil)
	if err != nil {
		t.Fatalf("models update with identical choices: %v", err)
	}
	for _, u := range res.Updates {
		if u.Changed {
			t.Errorf("agent %s marked changed for identical models", u.ID)
		}
	}
	if len(res.Backups) != 0 {
		t.Errorf("backups taken for a no-op update: %v", res.Backups)
	}
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Error("no-op update changed the global state")
	}
}

func TestModelsUpdateDryRunWritesNothing(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	before := allPaths(t, global)

	res, err := runUpdate(t, kit, global, newModelsFor(), true, nil)
	if err != nil {
		t.Fatalf("dry-run update: %v", err)
	}
	if !res.DryRun {
		t.Error("result is not marked as dry-run")
	}
	for _, u := range res.Updates {
		if !u.Changed {
			t.Errorf("dry-run plan does not show the change for %s", u.ID)
		}
	}
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Error("dry-run update wrote something")
	}
	if !strings.Contains(res.Describe(), "provider/m-") || !strings.Contains(res.Describe(), "provider2/m2-") {
		t.Errorf("Describe does not show old -> new models:\n%s", res.Describe())
	}
}

func TestModelsUpdateRefusesChangedFromTemplate(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}

	edited := filepath.Join(global, "agents", RoleRanger+".md")
	data, err := os.ReadFile(edited)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(edited, append(data, []byte("hand edit\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	before := allPaths(t, global)

	_, err = runUpdate(t, kit, global, newModelsFor(), false, nil)
	if err == nil {
		t.Fatal("update over a hand-edited agent: want refusal")
	}
	refused := err.(*RefusedError)
	if !hasString(refused.Reasons, "changed from the owned template") || !hasString(refused.Reasons, RoleRanger) {
		t.Errorf("refusal does not identify the drifted file: %v", refused.Reasons)
	}
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Error("refused update still wrote or backed up something")
	}
}

func TestModelsUpdateRefusesKitDrift(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}

	path := filepath.Join(kit, "roles", RoleBuilder+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, []byte("kit drift\n")...), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = runUpdate(t, kit, global, newModelsFor(), false, nil)
	if err == nil {
		t.Fatal("update after kit drift: want refusal")
	}
	if !hasString(err.(*RefusedError).Reasons, "kit changed since install") {
		t.Errorf("refusal does not mention the kit change: %v", err.(*RefusedError).Reasons)
	}
}

func TestModelsUpdateRefusesNotInstalled(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	_, err := runUpdate(t, kit, global, newModelsFor(), false, nil)
	if err == nil {
		t.Fatal("update without an install: want refusal")
	}
	refused := err.(*RefusedError)
	if len(refused.Reasons) != len(fixedRoles) {
		t.Errorf("refusal reasons = %v, want one per agent", refused.Reasons)
	}
	if !hasString(refused.Reasons, "not installed globally") {
		t.Errorf("refusal does not say the agents are missing: %v", refused.Reasons)
	}
}

func TestModelsUpdateRequiresChoices(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}

	_, err := runUpdate(t, kit, global, nil, false, nil)
	if err == nil {
		t.Fatal("update without model choices: want refusal")
	}
	if !hasString(err.(*RefusedError).Reasons, "model choice is required") {
		t.Errorf("refusal does not explain the missing choice: %v", err.(*RefusedError).Reasons)
	}
}

func TestModelsUpdateRollsBackOnFailure(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	maestroPath := filepath.Join(global, "agents", RoleMaestro+".md")
	original, err := os.ReadFile(maestroPath)
	if err != nil {
		t.Fatal(err)
	}

	_, err = runUpdate(t, kit, global, newModelsFor(), false, failedAt("update:"+RoleRanger))
	if err == nil {
		t.Fatal("injected update failure: want error")
	}
	if !strings.Contains(err.Error(), "rolled back") {
		t.Errorf("error does not mention rollback: %v", err)
	}
	restored, err := os.ReadFile(maestroPath)
	if err != nil || string(restored) != string(original) {
		t.Error("the replaced agent file was not restored on rollback")
	}
	if got := allPaths(t, global); hasString(got, ".agentsync.backup.") {
		t.Errorf("rollback left a backup behind: %v", got)
	}

	_, err = runUpdate(t, kit, global, newModelsFor(), false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	if !strings.Contains(err.Error(), "every agent file was restored") {
		t.Errorf("error does not describe the full restore: %v", err)
	}
	for _, spec := range fixedRoles {
		data, err := os.ReadFile(filepath.Join(global, "agents", spec.id+".md"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "model: provider/m-"+spec.id) {
			t.Errorf("agent %s was not restored to its original model", spec.id)
		}
	}
	if got := allPaths(t, global); hasString(got, ".agentsync.backup.") {
		t.Errorf("rollback left a backup behind: %v", got)
	}
}

func TestModelsUpdateInvalidKitRefused(t *testing.T) {
	empty := t.TempDir()
	_, err := runUpdate(t, empty, t.TempDir(), newModelsFor(), false, nil)
	if err == nil {
		t.Fatal("update from an invalid kit: want refusal")
	}
	if _, ok := err.(*KitInvalidError); !ok {
		t.Fatalf("error type = %T, want *KitInvalidError", err)
	}
}

func TestModelsUpdateFailedRestorePreservesBackup(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}

	models := validModels()
	models[RoleBuilder] = "provider2/m2-builder"
	builderPath := filepath.Join(global, "agents", RoleBuilder+".md")
	original, err := os.ReadFile(builderPath)
	if err != nil {
		t.Fatal(err)
	}

	// Sabotage: after the replace, block the restore by turning the
	// agent path into a directory; a rename onto a directory fails,
	// so the rollback cannot restore the file.
	hook := func(stage string) error {
		if stage == "verify" {
			if err := os.Remove(builderPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(builderPath, 0o755); err != nil {
				t.Fatal(err)
			}
			return fmt.Errorf("injected failure at %s", stage)
		}
		return nil
	}
	_, err = runUpdate(t, kit, global, models, false, hook)
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}

	wantBackup := builderPath + ".agentsync.backup." + fixtureStamp + ".1"
	if !strings.Contains(err.Error(), "rollback incomplete") {
		t.Errorf("error does not report the incomplete rollback: %v", err)
	}
	if !strings.Contains(err.Error(), wantBackup) {
		t.Errorf("error does not name the preserved backup %s: %v", wantBackup, err)
	}
	if !strings.Contains(err.Error(), "backup kept") {
		t.Errorf("error does not explain the backup was kept: %v", err)
	}
	backup, err := os.ReadFile(wantBackup)
	if err != nil || string(backup) != string(original) {
		t.Errorf("the backup holding the original was lost: err=%v", err)
	}
}

func TestModelsUpdateRefusesLegacyResearcher(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}

	researcherPath := filepath.Join(global, "agents", RoleResearcher+".md")
	legacy := legacyResearcherFile(t, "provider/m-researcher")
	writeFileT(t, researcherPath, legacy, 0o644)
	before := allPaths(t, global)

	_, err := runUpdate(t, kit, global, newModelsFor(), false, nil)
	if err == nil {
		t.Fatal("update over a legacy researcher: want refusal")
	}
	refused := err.(*RefusedError)
	if !hasString(refused.Reasons, "changed from the owned template") || !hasString(refused.Reasons, RoleResearcher) {
		t.Errorf("refusal does not identify the legacy researcher: %v", refused.Reasons)
	}
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Error("refused update still wrote or backed up something")
	}
	data, err := os.ReadFile(researcherPath)
	if err != nil || string(data) != legacy {
		t.Errorf("the legacy researcher file was touched: err=%v", err)
	}
}

func TestModelsUpdateRefusesSymlinkRootAndAgentsDir(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_, err := runUpdate(t, kit, link, newModelsFor(), false, nil)
	if err == nil {
		t.Fatal("symlinked global root: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("error type = %T, want *RefusedError", err)
	}
	if !hasString(refused.Reasons, "symbolic link") {
		t.Errorf("reasons = %v, want a symlink refusal", refused.Reasons)
	}

	if entries, err := os.ReadDir(real); err != nil || len(entries) != 0 {
		t.Errorf("the symlinked root was touched: %v", entries)
	}

	root := t.TempDir()
	if err := os.Symlink(filepath.Join(root, "elsewhere"), filepath.Join(root, "agents")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_, err = runUpdate(t, kit, root, newModelsFor(), false, nil)
	if err == nil {
		t.Fatal("symlinked agents directory: want refusal")
	}
	refused, ok = err.(*RefusedError)
	if !ok {
		t.Fatalf("error type = %T, want *RefusedError", err)
	}
	if !hasString(refused.Reasons, filepath.Join(root, "agents")+" is a symbolic link") {
		t.Errorf("reasons = %v, want the agents dir symlink refusal", refused.Reasons)
	}
}

func TestModelsUpdateMovesChangedRecordToNewHash(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	prior := loadManifestT(t, global)

	models := validModels()
	models[RoleBuilder] = "provider2/m2-builder"
	if _, err := runUpdate(t, kit, global, models, false, nil); err != nil {
		t.Fatalf("models update: %v", err)
	}
	m := loadManifestT(t, global)
	wantAgentRecords(t, m, global)

	var priorBuilder installmanifest.AgentRecord
	for _, rec := range prior.Agents {
		if rec.ID == RoleBuilder {
			priorBuilder = rec
		}
	}
	for _, rec := range m.Agents {
		switch rec.ID {
		case RoleBuilder:
			if rec.SHA256 == priorBuilder.SHA256 {
				t.Error("builder's record kept the old hash after a model change")
			}
		default:
			want := priorRecordByID(t, prior, rec.ID)
			if rec != want {
				t.Errorf("unchanged agent %s's record moved: got %+v want %+v", rec.ID, rec, want)
			}
		}
	}
}

func priorRecordByID(t *testing.T, m *installmanifest.Manifest, id string) installmanifest.AgentRecord {
	t.Helper()
	for _, rec := range m.Agents {
		if rec.ID == id {
			return rec
		}
	}
	t.Fatalf("no record for %s in the prior manifest", id)
	return installmanifest.AgentRecord{}
}

func TestModelsUpdateNoChangeWritesNoManifest(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	before, err := os.ReadFile(installmanifest.Path(global))
	if err != nil {
		t.Fatal(err)
	}

	var stages []string
	if _, err := runUpdate(t, kit, global, validModels(), false, recordHook(&stages)); err != nil {
		t.Fatalf("unchanged models update: %v", err)
	}
	if hasString(stages, "manifest:write") {
		t.Errorf("an unchanged update fired the manifest stage: %v", stages)
	}
	after, err := os.ReadFile(installmanifest.Path(global))
	if err != nil || string(after) != string(before) {
		t.Errorf("the unchanged update rewrote the manifest: err=%v", err)
	}
}

func TestModelsUpdateVerifyFailureRestoresManifest(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	before, err := os.ReadFile(installmanifest.Path(global))
	if err != nil {
		t.Fatal(err)
	}

	_, err = runUpdate(t, kit, global, newModelsFor(), false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	after, err := os.ReadFile(installmanifest.Path(global))
	if err != nil || string(after) != string(before) {
		t.Errorf("the manifest was not restored byte-exactly: err=%v", err)
	}
	if got := allPaths(t, global); hasString(got, ".agentsync.backup.") {
		t.Errorf("rollback left a backup behind: %v", got)
	}
}

func TestModelsUpdateSeedsManifestWhenAbsent(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}

	if err := os.Remove(installmanifest.Path(global)); err != nil {
		t.Fatal(err)
	}

	models := validModels()
	models[RoleRanger] = "provider2/m2-ranger"
	if _, err := runUpdate(t, kit, global, models, false, nil); err != nil {
		t.Fatalf("models update over a missing manifest: %v", err)
	}
	m := loadManifestT(t, global)
	if m.Harness != installmanifest.HarnessOpencode {
		t.Errorf("seeded manifest harness = %s, want opencode", m.Harness)
	}
	wantAgentRecords(t, m, global)
}

func TestModelsUpdateRefusesHostileManifest(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	maestroPath := filepath.Join(global, "agents", RoleMaestro+".md")
	original, err := os.ReadFile(maestroPath)
	if err != nil {
		t.Fatal(err)
	}

	hostile := `{"schema": 1, "harness": "opencode", "agents": [{"id": "intruder", "path": "agents/intruder.md", "sha256": "` + strings.Repeat("0", 64) + `", "bytes": 1}]}` + "\n"
	writeFileT(t, installmanifest.Path(global), hostile, 0o644)
	before := allPaths(t, global)

	_, err = runUpdate(t, kit, global, newModelsFor(), false, nil)
	if err == nil {
		t.Fatal("a hostile manifest must refuse the models update")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("error type = %T, want *RefusedError:\n%s", err, describeInstallErr(err))
	}
	if !hasString(refused.Reasons, installmanifest.Path(global)) {
		t.Errorf("refusal does not name the manifest: %v", refused.Reasons)
	}
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Errorf("the refused update changed the tree: %v", after)
	}
	if data, err := os.ReadFile(maestroPath); err != nil || string(data) != string(original) {
		t.Errorf("the refused update touched an agent file: err=%v", err)
	}
}

func TestModelsUpdateRecomposesUnderSavedSelection(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	sel, err := skillselection.FromIDs([]string{SkillCommitPR})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runInstall(t, kit, global, false, nil, &sel); err != nil {
		t.Fatalf("install under an explicit selection: %v", describeInstallErr(err))
	}
	stateBefore, err := os.ReadFile(skillselection.StatePath(global))
	if err != nil {
		t.Fatalf("reading the selection state: %v", err)
	}

	before := map[string]string{}
	for _, spec := range fixedRoles {
		data, err := os.ReadFile(filepath.Join(global, "agents", spec.id+".md"))
		if err != nil {
			t.Fatal(err)
		}
		before[spec.id] = string(data)
	}
	// Sanity: the installed researcher carries none of its unselected
	// research grants under this selection, and the update must keep
	// it that way.
	if strings.Contains(before[RoleResearcher], SkillWebResearch) {
		t.Fatal("the researcher was not composed under the saved selection")
	}

	res, err := runUpdate(t, kit, global, newModelsFor(), false, nil)
	if err != nil {
		t.Fatalf("models update under a saved selection: %v", describeInstallErr(err))
	}
	if len(res.Updates) != len(fixedRoles) {
		t.Fatalf("updates = %d, want %d", len(res.Updates), len(fixedRoles))
	}
	for _, spec := range fixedRoles {
		data, err := os.ReadFile(filepath.Join(global, "agents", spec.id+".md"))
		if err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(before[spec.id], "model: provider/m-"+spec.id, "model: provider2/m2-"+spec.id, 1)
		if string(data) != want {
			t.Errorf("agent %s: the update changed more than the model line under the saved selection", spec.id)
		}
	}
	if after, err := os.ReadFile(filepath.Join(global, "agents", RoleResearcher+".md")); err != nil || strings.Contains(string(after), SkillWebResearch) {
		t.Errorf("the recomposed researcher regained an unselected grant: err=%v", err)
	}
	stateAfter, err := os.ReadFile(skillselection.StatePath(global))
	if err != nil || string(stateAfter) != string(stateBefore) {
		t.Errorf("the models update rewrote the selection state: err=%v", err)
	}
}

func TestModelsUpdateRefusesCorruptSelectionState(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", describeInstallErr(err))
	}
	writeFileT(t, skillselection.StatePath(global), "not a selection state\n", 0o644)
	before := allPaths(t, global)

	_, err := runUpdate(t, kit, global, newModelsFor(), true, nil)
	if err == nil {
		t.Fatal("a corrupt selection state must refuse even a dry-run update")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("error type = %T, want *RefusedError:\n%s", err, describeInstallErr(err))
	}
	if !hasString(refused.Reasons, skillselection.StatePath(global)) {
		t.Errorf("refusal does not name the state file: %v", refused.Reasons)
	}
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Errorf("the refused update changed the tree: %v", after)
	}
}

func TestModelsUpdateUsesInjectedMetadataSource(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", describeInstallErr(err))
	}

	src := &countingMetadata{}
	if _, err := RunModelsUpdate(UpdateOptions{
		KitRoot:    kit,
		GlobalRoot: global,
		NewModels:  newModelsFor(),
		Now:        fixedClock,
		Metadata:   src,
	}); err != nil {
		t.Fatalf("models update with an injected metadata source: %v", describeInstallErr(err))
	}
	if src.roleCalls != 2*len(fixedRoles) {
		t.Errorf("ProcessRole called %d times, want %d (validation plus per-role loading)", src.roleCalls, 2*len(fixedRoles))
	}
	if src.skillCalls != len(starterSkills) {
		t.Errorf("ProcessSkill called %d times, want %d (validation)", src.skillCalls, len(starterSkills))
	}

	_, err := RunModelsUpdate(UpdateOptions{
		KitRoot:    kit,
		GlobalRoot: global,
		NewModels:  newModelsFor(),
		Now:        fixedClock,
		Metadata:   &recordingMetadata{},
	})
	if err == nil {
		t.Fatal("an update whose regenerated content comes from an injected source must refuse the installed file")
	}
	if got := describeInstallErr(err); !strings.Contains(got, "changed from the owned template") {
		t.Errorf("refusal does not name the template drift: %s", got)
	}
}
