package opencodeinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// newModelsFor returns a fresh set of model choices distinct from
// validModels(), for update tests.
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
		// The backup holds the pre-update bytes with the original mode.
		backup := filepath.Join(global, "agents", spec.id+".md") + ".agentsync.backup." + fixtureStamp + ".1"
		backupData, err := os.ReadFile(backup)
		if err != nil || string(backupData) != before[spec.id] {
			t.Errorf("agent %s: backup does not hold the original bytes (err=%v)", spec.id, err)
		}
	}

	// The global config and skills are untouched by a model update.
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
	// A hand edit on one agent makes the whole update fail closed.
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
	// Change a kit role after install: regeneration no longer matches the
	// installed file, so the update refuses instead of guessing.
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

	// Fail at the second agent's write: the first agent was already
	// replaced, so rollback must restore it from the in-memory original.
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

	// Fail after every replacement: all agents restore.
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
	// Only builder changes; the other five agents are no-ops.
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
	// The error names both the unrestorable file and the preserved
	// backup — a failed restore never deletes the backup.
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
	// Overwrite the installed researcher with the frozen legacy
	// composition under the same model: the model-only update never
	// migrates an agent's semantics, so it refuses instead.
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
	// Nothing was written through the link.
	if entries, err := os.ReadDir(real); err != nil || len(entries) != 0 {
		t.Errorf("the symlinked root was touched: %v", entries)
	}

	// A symlinked agents directory is refused the same way.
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
