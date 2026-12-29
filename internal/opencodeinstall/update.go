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
	"agentkit/internal/metadata"
	"agentkit/internal/skillselection"

	"gopkg.in/yaml.v3"
)

// UpdateOptions configures one RunModelsUpdate: changing only the model
// line of the globally installed, agentsync-managed agents.
type UpdateOptions struct {
	KitRoot string

	GlobalRoot string

	DryRun bool

	NewModels map[string]string

	Metadata kit.Metadata

	Now func() time.Time
	// Hook, when non-nil, is invoked before each write stage with names
	// "update:<id>", "manifest:write", and "verify". The
	// "manifest:write" stage fires only when the run plans a manifest
	// mutation (a changed model, or a legacy install whose manifest is
	// absent and can now be seeded). It exists so tests can exercise
	// rollback deterministically.
	Hook func(stage string) error
}

type AgentModelUpdate struct {
	ID       string
	Path     string
	OldModel string
	NewModel string

	Changed bool
}

type UpdateResult struct {
	DryRun   bool
	Updates  []*AgentModelUpdate
	Backups  []string
	Warnings []string
}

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
	if opts.Metadata == nil {
		opts.Metadata = metadata.YAMLProcessor{}
	}
	stamp := opts.Now().Format("20060102-150405")

	if problems := kit.ValidateWithMetadata(opts.KitRoot, opts.Metadata); len(problems) > 0 {
		return nil, &KitInvalidError{Problems: problems}
	}
	refused := validateModelChoices(opts.NewModels)

	sel, selErr := resolveSelection(opts.GlobalRoot, nil)
	if selErr != nil {
		return nil, &RefusedError{Reasons: []string{selErr.Error()}}
	}

	if info, err := os.Lstat(opts.GlobalRoot); err == nil && info.Mode()&os.ModeSymlink != 0 {
		refused = append(refused, fmt.Sprintf("global root %s is a symbolic link; refusing to update through it", opts.GlobalRoot))
	}
	agentsDir := filepath.Join(opts.GlobalRoot, "agents")
	if info, err := os.Lstat(agentsDir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		refused = append(refused, fmt.Sprintf("%s is a symbolic link; refusing to update through it", agentsDir))
	}

	var changes []plannedChange
	updates := make([]*AgentModelUpdate, 0, len(fixedRoles))
	for _, spec := range fixedRoles {
		role, err := loadRole(opts.KitRoot, spec, opts.Metadata)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		if role.Body, err = skillselection.ComposeBody(role.Body, sel); err != nil {
			refused = append(refused, fmt.Sprintf("%s: %v", role.Path, err))
			continue
		}
		effective := effectiveSpec(spec, sel)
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

		regenerated, err := agentMarkdown(role, effective, oldModel)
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
			content, err := agentMarkdown(role, effective, newModel)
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

type plannedChange struct {
	id      string
	path    string
	content string
	data    []byte
	mode    os.FileMode
}

type replacedFile struct {
	path   string
	data   []byte
	mode   os.FileMode
	backup string
}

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

			leftovers = append(leftovers, fmt.Sprintf("%s (rollback could not restore this file)", rf.path))
			if rf.backup != "" {
				leftovers = append(leftovers, fmt.Sprintf("%s (backup kept: the original is preserved here, restore it by hand)", rf.backup))
			}
		} else {

			note(rf.backup, os.Remove(rf.backup))
		}
	}
	return leftovers
}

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
