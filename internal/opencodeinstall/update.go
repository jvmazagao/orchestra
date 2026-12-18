package opencodeinstall

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentkit/internal/installmanifest"
	"agentkit/internal/kit"

	"gopkg.in/yaml.v3"
)

// UpdateOptions configures one RunModelsUpdate: changing only the model
// line of the globally installed, agentsync-managed agents.
type UpdateOptions struct {
	// KitRoot is the kit directory that produced the installed agents.
	// It is re-validated and used to regenerate the owned template for
	// comparison, so non-model content is preserved exactly.
	KitRoot string
	// GlobalRoot is the OpenCode global root.
	GlobalRoot string
	// DryRun plans and checks everything but writes nothing.
	DryRun bool
	// NewModels maps agent ID to the user's new explicit model choice.
	// Every fixed agent requires a valid choice.
	NewModels map[string]string
	// Now is the clock for backup naming; nil uses time.Now.
	Now func() time.Time
	// Hook, when non-nil, is invoked before each write stage with names
	// "update:<id>", "manifest:write", and "verify". The
	// "manifest:write" stage fires only when the run plans a manifest
	// mutation (a changed model, or a legacy install whose manifest is
	// absent and can now be seeded). It exists so tests can exercise
	// rollback deterministically.
	Hook func(stage string) error
}

// AgentModelUpdate is one agent's planned model change.
type AgentModelUpdate struct {
	ID       string
	Path     string
	OldModel string
	NewModel string
	// Changed is false when old and new models match: nothing is
	// written for that agent.
	Changed bool
}

// UpdateResult reports what a RunModelsUpdate did.
type UpdateResult struct {
	DryRun   bool
	Updates  []*AgentModelUpdate
	Backups  []string
	Warnings []string
}

// RunModelsUpdate changes only the `model` frontmatter line of the seven
// globally installed, agentsync-managed agents. Safety model:
//
//   - The kit is re-validated; every agent requires a new model choice.
//   - Each installed agent file must still be byte-identical to the
//     template this installer would regenerate from the same kit and the
//     file's own current model. A file the user (or any other tool)
//     edited, or a kit that changed since install, refuses the update —
//     nothing is written. A legacy pre-migration researcher file (the
//     former subagent composition) no longer matches the owned template
//     and refuses here too: the model-only update never changes an
//     agent's semantics — run the install path, which migrates any
//     differing legacy file backup-first, or clean up by hand.
//   - Unchanged agents are not rewritten; the global config, skills, and
//     any non-managed agent files are never touched. A symlinked global
//     root or agents directory is refused.
//   - Changed files are replaced atomically (temp + rename) with the
//     original mode, and each original gets a unique timestamped backup
//     first. On any failure every change is rolled back from the
//     in-memory original; a backup whose restore failed is preserved and
//     named in the error, never deleted.
func RunModelsUpdate(opts UpdateOptions) (*UpdateResult, error) {
	if opts.KitRoot == "" {
		return nil, errors.New("opencodeinstall: kit root is required")
	}
	if opts.GlobalRoot == "" {
		return nil, errors.New("opencodeinstall: global root is required")
	}
	var err error
	if opts.KitRoot, err = filepath.Abs(opts.KitRoot); err != nil {
		return nil, fmt.Errorf("resolving kit path: %w", err)
	}
	if opts.GlobalRoot, err = filepath.Abs(opts.GlobalRoot); err != nil {
		return nil, fmt.Errorf("resolving global path: %w", err)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	stamp := opts.Now().Format("20060102-150405")

	if problems := kit.Validate(opts.KitRoot); len(problems) > 0 {
		return nil, &KitInvalidError{Problems: problems}
	}
	refused := validateModelChoices(opts.NewModels)

	// The global root and the agents directory must be real
	// directories, never symlinks: the updater only rewrites regular
	// files it can attribute to this kit, reached through a real path.
	if info, err := os.Lstat(opts.GlobalRoot); err == nil && info.Mode()&os.ModeSymlink != 0 {
		refused = append(refused, fmt.Sprintf("global root %s is a symbolic link; refusing to update through it", opts.GlobalRoot))
	}
	agentsDir := filepath.Join(opts.GlobalRoot, "agents")
	if info, err := os.Lstat(agentsDir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		refused = append(refused, fmt.Sprintf("%s is a symbolic link; refusing to update through it", agentsDir))
	}

	// Plan every agent first; nothing is written while any check fails.
	var changes []plannedChange
	updates := make([]*AgentModelUpdate, 0, len(fixedRoles))
	for _, spec := range fixedRoles {
		role, err := loadRole(opts.KitRoot, spec)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		path := filepath.Join(opts.GlobalRoot, "agents", spec.id+".md")
		info, err := os.Lstat(path)
		if err != nil {
			if os.IsNotExist(err) {
				refused = append(refused, fmt.Sprintf("agent %s is not installed globally (%s missing) — run `agentsync install opencode --global` first", spec.id, path))
			} else {
				refused = append(refused, fmt.Sprintf("agent %s: %v", spec.id, err))
			}
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			refused = append(refused, fmt.Sprintf("global agent file %s is not a regular file; refusing", path))
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			refused = append(refused, fmt.Sprintf("agent %s: %v", spec.id, err))
			continue
		}
		oldModel, err := managedModel(string(data))
		if err != nil {
			refused = append(refused, fmt.Sprintf("agent %s: %s (%s)", spec.id, err, path))
			continue
		}
		// The file must still be exactly what this installer generated
		// from this kit with the file's own model: any drift — a user
		// edit, another tool's rewrite, or a kit change since install —
		// refuses the update for that agent.
		regenerated, err := agentMarkdown(role, spec, oldModel)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		if regenerated != string(data) {
			refused = append(refused, fmt.Sprintf("global agent file %s changed from the owned template (or the kit changed since install); refusing to touch it — clean up and reinstall, or edit the model line by hand", path))
			continue
		}
		newModel := opts.NewModels[spec.id]
		update := &AgentModelUpdate{ID: spec.id, Path: path, OldModel: oldModel, NewModel: newModel, Changed: oldModel != newModel}
		updates = append(updates, update)
		if update.Changed {
			content, err := agentMarkdown(role, spec, newModel)
			if err != nil {
				refused = append(refused, err.Error())
				continue
			}
			changes = append(changes, plannedChange{id: spec.id, path: path, content: content, data: data, mode: info.Mode().Perm()})
		}
	}
	if len(refused) > 0 {
		return nil, &RefusedError{Reasons: refused}
	}

	// The update proved every one of the seven files byte-identical to
	// what this kit composes under each file's own model, so the
	// manifest's final records — all seven agents, in install order,
	// carrying each file's FINAL bytes — are attested, not guessed: a
	// changed agent's record moves to the new hash in this same run,
	// and an unchanged agent's record is refreshed to the bytes the
	// run just verified. A manifest that exists but cannot be read or
	// strictly decoded refuses the run; an unknown manifest is never
	// overwritten. When the records would not change — every model
	// already current over an up-to-date manifest — nothing is
	// written.
	man, manReason := planModelsManifest(opts.GlobalRoot, changes)
	if manReason != "" {
		return nil, &RefusedError{Reasons: []string{manReason}}
	}

	if opts.DryRun {
		return &UpdateResult{DryRun: true, Updates: updates}, nil
	}

	w := &writer{opts: Options{Hook: opts.Hook}, stamp: stamp}
	backups, err := w.applyModelChanges(changes, man)
	if err != nil {
		return nil, err
	}
	return &UpdateResult{Updates: updates, Backups: backups}, nil
}

// managedModel extracts and validates the `model` line from an installed
// agent file's frontmatter. A file without a model line is not an
// agentsync-managed agent.
func managedModel(content string) (string, error) {
	front, _, err := splitFrontmatter(content)
	if err != nil {
		return "", errors.New("not an agentsync-managed agent file (no YAML frontmatter)")
	}
	var fields map[string]any
	if err := yaml.Unmarshal([]byte(front), &fields); err != nil {
		return "", errors.New("not an agentsync-managed agent file (frontmatter does not parse)")
	}
	model, ok := fields["model"].(string)
	if !ok || model == "" {
		return "", errors.New("not an agentsync-managed agent file (no model line)")
	}
	if err := ValidateModelID(model); err != nil {
		return "", fmt.Errorf("not an agentsync-managed agent file (invalid model line: %v)", err)
	}
	return model, nil
}

// plannedChange is one agent file rewrite planned by RunModelsUpdate: the
// regenerated content plus the original bytes and mode for the backup and
// the rollback. It lives at package scope because applyModelChanges
// consumes it.
type plannedChange struct {
	id      string
	path    string
	content string
	data    []byte
	mode    os.FileMode
}

// replacedFile records one atomic replacement for rollback.
type replacedFile struct {
	path   string
	data   []byte
	mode   os.FileMode
	backup string
}

// applyModelChanges backs up and atomically replaces each planned agent
// file, then updates the install manifest's records for this run's final
// bytes, then verifies the result. On any failure every replacement is
// rolled back from the in-memory original, the backups are removed, and
// the manifest is restored to the bytes planning read (or removed when
// this run created it).
func (w *writer) applyModelChanges(changes []plannedChange, man *manifestWrite) (backups []string, err error) {
	var replaced []replacedFile
	var mst *manifestState
	defer func() {
		if err == nil {
			return
		}
		leftovers := w.rollbackReplacements(replaced)
		if mst != nil {
			if mst.existed {
				if rerr := replaceFileAtomic(mst.path, mst.original, mst.mode, w.stamp); rerr != nil {
					leftovers = append(leftovers, fmt.Sprintf("%s (rollback could not restore the install manifest)", mst.path))
				}
			} else {
				if rerr := os.Remove(mst.path); rerr != nil && !os.IsNotExist(rerr) {
					leftovers = append(leftovers, mst.path)
				}
			}
		}
		// A .orchestra directory this run created for a fresh manifest
		// is this run's own empty artifact once the manifest file above
		// is gone; rmdir cannot touch anything that appeared inside it.
		for i := len(w.ownDirs) - 1; i >= 0; i-- {
			if rerr := os.Remove(w.ownDirs[i]); rerr != nil && !os.IsNotExist(rerr) {
				leftovers = append(leftovers, w.ownDirs[i])
			}
		}
		if len(leftovers) > 0 {
			err = fmt.Errorf("%w; rollback incomplete, these paths need manual review: %s", err, strings.Join(leftovers, ", "))
		} else {
			err = fmt.Errorf("%w; rolled back: every agent file was restored to its original content and the backups were removed", err)
		}
	}()

	for i := range changes {
		change := changes[i]
		if err = w.hook("update:" + change.id); err != nil {
			return nil, err
		}
		backup, err := w.createUniqueRawBackup(change.path, change.data, change.mode)
		if err != nil {
			return nil, err
		}
		if err := replaceFileAtomic(change.path, []byte(change.content), change.mode, w.stamp); err != nil {
			// The atomic replace failed before its rename, so the
			// original is intact and the just-created backup is
			// redundant; remove it so nothing of this run lingers.
			os.Remove(backup)
			return nil, err
		}
		replaced = append(replaced, replacedFile{path: change.path, data: change.data, mode: change.mode, backup: backup})
		backups = append(backups, backup)
	}

	if man != nil {
		if err = w.hook("manifest:write"); err != nil {
			return nil, err
		}
		if mst, err = w.writeManifestFile(man); err != nil {
			return nil, err
		}
	}

	if err = w.hook("verify"); err != nil {
		return nil, err
	}
	for _, rf := range replaced {
		info, err := os.Lstat(rf.path)
		if err != nil {
			return nil, fmt.Errorf("verification failed: %s: %v", rf.path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("verification failed: %s is not the regular file this run replaced", rf.path)
		}
		if info.Mode().Perm() != rf.mode {
			return nil, fmt.Errorf("verification failed: %s has mode %v, expected the original %v", rf.path, info.Mode().Perm(), rf.mode)
		}
	}
	if man != nil {
		// The manifest must still decode strictly and hold exactly the
		// records this run planned — anything else raced in and fails
		// the whole run, triggering the rollback above.
		m, raw, err := installmanifest.Load(man.root)
		if err != nil {
			return nil, fmt.Errorf("verification failed: %v", err)
		}
		if m == nil || !bytes.Equal(raw, man.data) || !installmanifest.RecordsEqual(m.Agents, man.want) {
			return nil, fmt.Errorf("verification failed: the install manifest at %s does not hold exactly the records this run wrote", man.path)
		}
	}
	return backups, nil
}

// createUniqueRawBackup copies original bytes to a unique O_EXCL backup
// with the original mode, retrying the attempt counter on collisions.
// The backup is deliberately NOT tracked in ownFiles: its lifecycle
// belongs to the restore logic alone — removed after a successful
// restore, preserved (and named in the error) when a restore fails. A
// rollback sweep must never be able to delete the only remaining copy of
// the user's original file.
func (w *writer) createUniqueRawBackup(path string, data []byte, mode os.FileMode) (string, error) {
	var lastErr error
	for attempt := 1; attempt <= 999; attempt++ {
		name := backupName(path, w.stamp, attempt)
		err := writeNewFile(name, data, mode)
		if err == nil {
			return name, nil
		}
		if os.IsExist(err) {
			lastErr = err
			continue
		}
		return "", err
	}
	return "", fmt.Errorf("could not create a unique backup for %s: %v", path, lastErr)
}

// rollbackReplacements restores every replaced file from its in-memory
// original. A file's backup is removed only AFTER its restore succeeds;
// if the restore fails, the backup is PRESERVED and both paths are
// named, because the backup holds the only recoverable copy of the
// original. Leftovers are reported instead of forced.
func (w *writer) rollbackReplacements(replaced []replacedFile) []string {
	var leftovers []string
	note := func(path string, err error) {
		if err != nil && !os.IsNotExist(err) {
			leftovers = append(leftovers, path)
		}
	}
	for i := len(replaced) - 1; i >= 0; i-- {
		rf := replaced[i]
		if err := replaceFileAtomic(rf.path, rf.data, rf.mode, w.stamp); err != nil {
			// Never delete a backup whose restore failed; name
			// both paths so the user can restore by hand.
			leftovers = append(leftovers, fmt.Sprintf("%s (rollback could not restore this file)", rf.path))
			if rf.backup != "" {
				leftovers = append(leftovers, fmt.Sprintf("%s (backup kept: the original is preserved here, restore it by hand)", rf.backup))
			}
		} else {
			// The original is back in place; the backup is
			// redundant now.
			note(rf.backup, os.Remove(rf.backup))
		}
	}
	return leftovers
}

// planModelsManifest decides, read-only, the manifest mutation one
// models update plans. The update has already proven every one of the
// seven agent files byte-identical to what this kit composes under
// each file's own model, so the final record set — all seven agents,
// in install order, carrying each file's FINAL bytes (the new content
// for changed agents, the verified current bytes for unchanged ones) —
// is attested rather than guessed: a manifest that was absent can be
// seeded whole, and a changed agent's record moves to the new hash in
// the same run that writes the file. The existing-manifest rules are
// the installer's: unreadable, wrong-harness, or foreign-record
// manifests refuse the run and are never overwritten, and when the
// final records equal the existing ones nothing is written.
func planModelsManifest(root string, changes []plannedChange) (*manifestWrite, string) {
	m, raw, err := installmanifest.Load(root)
	if err != nil {
		return nil, err.Error()
	}
	var mode os.FileMode
	if m != nil {
		if m.Harness != installmanifest.HarnessOpencode {
			return nil, fmt.Sprintf("the install manifest at %s records the %s harness, not opencode; refusing to overwrite it — inspect or remove it yourself, then rerun", installmanifest.Path(root), m.Harness)
		}
		for _, rec := range m.Agents {
			if !knownFixedAgent(rec.ID) || rec.Path != installmanifest.AgentRelPath(rec.ID) {
				return nil, fmt.Sprintf("the install manifest at %s records the agent %s at %s, which is not a file this installer writes; refusing to overwrite it — inspect or remove it yourself, then rerun", installmanifest.Path(root), rec.ID, rec.Path)
			}
		}
		info, err := os.Lstat(installmanifest.Path(root))
		if err != nil {
			return nil, fmt.Sprintf("checking the install manifest %s: %v", installmanifest.Path(root), err)
		}
		mode = info.Mode().Perm()
	}
	newContent := map[string]string{}
	for _, ch := range changes {
		newContent[ch.id] = ch.content
	}
	var final []installmanifest.AgentRecord
	for _, spec := range fixedRoles {
		path := filepath.Join(root, "agents", spec.id+".md")
		if content, ok := newContent[spec.id]; ok {
			final = append(final, installmanifest.Record(spec.id, installmanifest.AgentRelPath(spec.id), []byte(content)))
			continue
		}
		// An unchanged agent: planning already verified this file is
		// exactly the kit's composition under its own model; record the
		// verified bytes, not a stale prior record.
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Sprintf("reading %s for the install manifest: %v", path, err)
		}
		final = append(final, installmanifest.Record(spec.id, installmanifest.AgentRelPath(spec.id), data))
	}
	if m != nil && installmanifest.RecordsEqual(m.Agents, final) {
		return nil, ""
	}
	mf := &installmanifest.Manifest{Schema: installmanifest.Schema, Harness: installmanifest.HarnessOpencode, Agents: final}
	data, err := mf.Encode()
	if err != nil {
		return nil, fmt.Sprintf("encoding the install manifest: %v", err)
	}
	return &manifestWrite{
		root:     root,
		path:     installmanifest.Path(root),
		data:     data,
		want:     final,
		prevRaw:  raw,
		prevMode: mode,
		existed:  m != nil,
	}, ""
}

// Describe renders the planned or completed model updates.
func (r *UpdateResult) Describe() string {
	out := fmt.Sprintf("agents (%d):\n", len(r.Updates))
	for _, u := range r.Updates {
		if u.Changed {
			out += fmt.Sprintf("  %-11s %s -> %s\n", u.ID, u.OldModel, u.NewModel)
		} else {
			out += fmt.Sprintf("  %-11s unchanged (%s)\n", u.ID, u.OldModel)
		}
	}
	for _, backup := range r.Backups {
		out += fmt.Sprintf("backup kept at %s\n", backup)
	}
	return out
}
