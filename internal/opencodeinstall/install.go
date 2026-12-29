package opencodeinstall

import (
	"bytes"
	"encoding/json"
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
)

type ConfigAction int

const (
	ConfigNone ConfigAction = iota

	ConfigCreate

	ConfigReplace
)

type AgentAction int

const (
	AgentCreate AgentAction = iota

	AgentReplace

	AgentNone
)

type ConfigPlan struct {
	Action       ConfigAction
	Path         string
	DefaultAgent string

	BackupName string

	Stamp string

	Reason string
}

type AgentPlan struct {
	ID            string
	Mode          string
	Model         string
	Description   string
	GrantedSkills []string

	Source string

	Target string

	Content string

	Action AgentAction

	BackupName string

	OriginalData []byte
	OriginalMode os.FileMode
}

type SkillPlan struct {
	ID     string
	Source string
	Target string
	Files  []skillFile

	Preserve bool

	Selected bool
}

type Plan struct {
	KitRoot    string
	GlobalRoot string
	Agents     []*AgentPlan
	Skills     []*SkillPlan
	Config     *ConfigPlan
	Warnings   []string

	SkillsSelection *skillselection.Selection
}

type Result struct {
	DryRun  bool
	Plan    *Plan
	Written []string

	Replaced []string

	BackupPath string

	AgentBackupPaths []string
}

type Options struct {
	KitRoot string

	GlobalRoot string

	ProjectDir string

	DryRun bool

	Models map[string]string

	Skills *skillselection.Selection

	Metadata kit.Metadata

	Now func() time.Time
	// Hook, when non-nil, is invoked before each write stage with names
	// "agent:<id>", "skill:<id>", "config:backup", "config:write",
	// "manifest:write", "selection:write", and "verify". For an agent planned as AgentReplace,
	// the "agent:<id>" hook fires before its whole replace — the
	// parent-directory and drift rechecks, the backup, and the atomic
	// rename happen inside that one stage; no separate agent backup/write
	// stage exists. A skill planned as preserved fires no "skill:<id>"
	// stage at all: nothing is written for it, and an unselected skill
	// fires none either. The "manifest:write" stage
	// fires only when the run plans a manifest mutation — a fresh
	// manifest, new or replaced agents, or the no-op seed — and
	// "selection:write" only when an explicit selection plans a
	// selection-state change. A non-nil
	// error aborts the run and triggers rollback. It exists so tests
	// can exercise rollback deterministically.
	Hook func(stage string) error
}

type KitInvalidError struct{ Problems []error }

func (e *KitInvalidError) Error() string {
	return fmt.Sprintf("invalid kit: %d problem%s", len(e.Problems), pluralS(len(e.Problems)))
}

// RefusedError reports every reason the run refused to touch the global
// state: kit mapping problems, conflicts with existing assets, and unsafe
// environment conditions. Nothing was written.
type RefusedError struct{ Reasons []string }

func (e *RefusedError) Error() string {
	return fmt.Sprintf("refusing to install: %d reason%s", len(e.Reasons), pluralS(len(e.Reasons)))
}

// Run validates the kit, resolves every agent's model from the
// existing global state, composes the fixed roles and starter skills,
// checks the global state, and — unless DryRun is set — writes the
// agents, skills, and finally the global config. The model resolution
// is read-only and fail-closed: an existing global agents/<id>.md is
// the authority for that agent's model — the run composes under the
// file's own valid model line, preserving it and updating every other
// field — a missing file means a new agent that requires an explicit
// valid choice in opts.Models, and an existing file that cannot be
// safely read, or without a valid model line, refuses the run rather
// than silently overwriting an existing agent's model. An existing
// global agents/<id>.md for any of the eight fixed roles may be
// replaced: a byte-identical file is a true no-op, and a different
// regular file is rewritten after a
// unique backup of its original bytes and mode — the researcher
// included, regardless of who wrote the existing file; a researcher
// file byte-identical to the kit's frozen former subagent composition
// merely adds a migration warning. An existing starter skill
// directory is preserved untouched — only missing skills are created,
// and a skill the selection excludes is never copied, overwritten, or
// removed; an existing directory it leaves behind is kept but not
// enabled. On
// any write failure it rolls back only the paths it created itself,
// restoring every replaced agent file (most recent first) and a replaced
// config from their in-memory originals.
//
// The run resolves its starter-skill selection once: an explicit
// choice in opts.Skills wins and is persisted to the selection state
// under .orchestra inside the same transaction; without one a saved
// selection state applies; with neither, the legacy default selects
// every starter skill and writes no state, reproducing the
// pre-selection output byte for byte. Grants narrow to the selection —
// an agent's skill allowlist carries only selected skills — and each
// role body drops the marker blocks its unselected skills own. A
// selection state that exists but cannot be read or validated refuses
// the run, even a dry run.
func Run(opts Options) (*Result, error) {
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

	// 1.5 Resolve the starter-skill selection, read-only and
	// fail-closed: an explicit choice wins, a saved state applies
	// otherwise, and the legacy default keeps a stateless install
	// byte-identical. A corrupt state refuses even a dry run.
	sel, selErr := resolveSelection(opts.GlobalRoot, opts.Skills)
	if selErr != nil {
		return nil, &RefusedError{Reasons: []string{selErr.Error()}}
	}

	preserved, missing, problems := inspectExistingAgents(opts.GlobalRoot)

	refused := append(problems, validateNewAgentModels(missing, opts.Models)...)

	agents := make([]*AgentPlan, 0, len(fixedRoles))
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
		model, existing := preserved[spec.id]
		if !existing {
			model = opts.Models[spec.id]
		}
		content, err := agentMarkdown(role, effective, model)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		agent := &AgentPlan{
			ID:            spec.id,
			Mode:          spec.mode,
			Model:         model,
			Description:   role.Description,
			GrantedSkills: effective.grantedSkills,
			Source:        role.Path,
			Target:        filepath.Join(opts.GlobalRoot, "agents", spec.id+".md"),
			Content:       content,
		}
		agents = append(agents, agent)
	}

	skills := make([]*SkillPlan, 0, len(starterSkills))
	for _, id := range starterSkills {
		files, err := skillFiles(opts.KitRoot, id)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		skills = append(skills, &SkillPlan{
			ID:       id,
			Source:   filepath.Join(opts.KitRoot, "skills", id),
			Target:   filepath.Join(opts.GlobalRoot, "skills", id),
			Files:    files,
			Selected: sel.Has(id),
		})
	}
	if len(refused) > 0 {
		return nil, &RefusedError{Reasons: refused}
	}

	conflicts, cfgPlan, cfg, warnings := planGlobalState(opts.GlobalRoot, stamp, agents, skills)
	if len(conflicts) > 0 {
		return nil, &RefusedError{Reasons: conflicts}
	}

	man, manReason := planInstallManifest(opts.GlobalRoot, agents)
	if manReason != "" {
		return nil, &RefusedError{Reasons: []string{manReason}}
	}

	var selWrite *selectionWrite
	if opts.Skills != nil {
		var selReason string
		if selWrite, selReason = planSelectionState(opts.GlobalRoot, sel); selReason != "" {
			return nil, &RefusedError{Reasons: []string{selReason}}
		}
	}

	warnings = append(warnings, projectOverrideWarnings(opts.ProjectDir)...)

	plan := &Plan{
		KitRoot:         opts.KitRoot,
		GlobalRoot:      opts.GlobalRoot,
		Agents:          agents,
		Skills:          skills,
		Config:          cfgPlan,
		Warnings:        warnings,
		SkillsSelection: &sel,
	}
	if opts.DryRun {
		return &Result{DryRun: true, Plan: plan}, nil
	}

	w := &writer{opts: opts, stamp: stamp}
	written, replaced, agentBackups, backupPath, err := w.writeAll(plan, cfg, man, selWrite)
	if err != nil {
		return nil, err
	}
	return &Result{
		Plan:             plan,
		Written:          written,
		Replaced:         replaced,
		AgentBackupPaths: agentBackups,
		BackupPath:       backupPath,
	}, nil
}

func resolveSelection(globalRoot string, explicit *skillselection.Selection) (skillselection.Selection, error) {
	if explicit != nil {
		return *explicit, nil
	}
	saved, err := skillselection.LoadSelection(globalRoot, skillselection.HarnessOpencode)
	if err != nil {
		return skillselection.Selection{}, err
	}
	if saved != nil {
		return *saved, nil
	}
	return skillselection.All(), nil
}

func effectiveSpec(spec roleSpec, sel skillselection.Selection) roleSpec {
	out := spec
	out.grantedSkills = nil
	for _, id := range spec.grantedSkills {
		if sel.Has(id) {
			out.grantedSkills = append(out.grantedSkills, id)
		}
	}
	return out
}

type InstalledModels struct {
	Preserved map[string]string

	Missing []string
}

// InspectInstalledModels safely classifies, read-only, the eight fixed
// roles' existing global agent files for an install run, so a caller
// can prompt for exactly the new agents before anything is written.
// It is the same fail-closed inspection Run performs: the global root
// and its agents directory must be real directories when they exist
// at all (a missing root or agents directory is a fresh install with
// every agent missing), and each existing agents/<id>.md must be a
// regular, readable file — never a symbolic link — whose frontmatter
// holds a valid explicit model line. An existing file that is a
// symbolic link, a non-regular entry, or unreadable, or whose model
// line is missing, malformed, or invalid, fails closed with a
// *RefusedError naming it: the install never silently overwrites an
// existing agent's model with a choice of its own. Nothing is
// written, no file's content is ever quoted, and the caller is
// expected to pass the same root it will pass to Run.
func InspectInstalledModels(globalRoot string) (*InstalledModels, error) {
	preserved, missing, problems := inspectExistingAgents(globalRoot)
	if len(problems) > 0 {
		return nil, &RefusedError{Reasons: problems}
	}
	return &InstalledModels{Preserved: preserved, Missing: missing}, nil
}

func inspectExistingAgents(root string) (preserved map[string]string, missing []string, problems []string) {
	preserved = map[string]string{}
	rootUnsafe := false
	if info, err := os.Lstat(root); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			problems = append(problems, fmt.Sprintf("global config root %s is a symbolic link; refusing", root))
			rootUnsafe = true
		} else if !info.IsDir() {
			problems = append(problems, fmt.Sprintf("global config root %s exists and is not a directory", root))
			rootUnsafe = true
		}
	} else if !os.IsNotExist(err) {
		problems = append(problems, fmt.Sprintf("global config root %s: %v", root, err))
		rootUnsafe = true
	}
	agentsDir := filepath.Join(root, "agents")
	agentsDirUnsafe := rootUnsafe
	if !agentsDirUnsafe {
		if info, err := os.Lstat(agentsDir); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				problems = append(problems, fmt.Sprintf("%s is a symbolic link; refusing to install through it", agentsDir))
				agentsDirUnsafe = true
			} else if !info.IsDir() {
				problems = append(problems, fmt.Sprintf("%s exists and is not a directory", agentsDir))
				agentsDirUnsafe = true
			}
		} else if !os.IsNotExist(err) {
			problems = append(problems, fmt.Sprintf("%s: %v", agentsDir, err))
			agentsDirUnsafe = true
		}
	}
	for _, spec := range fixedRoles {
		if agentsDirUnsafe {

			continue
		}
		target := filepath.Join(agentsDir, spec.id+".md")
		info, err := os.Lstat(target)
		if err != nil {
			if os.IsNotExist(err) {
				missing = append(missing, spec.id)
				continue
			}
			problems = append(problems, fmt.Sprintf("global agent file %s: %v", target, err))
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			problems = append(problems, fmt.Sprintf("%s is a symbolic link; refusing to install through it", target))
			continue
		}
		if !info.Mode().IsRegular() {
			problems = append(problems, fmt.Sprintf("%s exists and is not a regular file; refusing", target))
			continue
		}
		data, err := os.ReadFile(target)
		if err != nil {
			problems = append(problems, fmt.Sprintf("global agent file %s could not be read; refusing (content withheld): %v", target, err))
			continue
		}
		model, err := managedModel(string(data))
		if err != nil {
			problems = append(problems, fmt.Sprintf(
				"global agent file %s: %v; refusing rather than silently overwriting an existing agent's model — fix the file's model line by hand, or delete or move the file and rerun",
				target, err))
			continue
		}
		preserved[spec.id] = model
	}
	return preserved, missing, problems
}

func validateNewAgentModels(missing []string, models map[string]string) []string {
	var reasons []string
	for _, id := range missing {
		model, ok := models[id]
		if !ok || model == "" {
			reasons = append(reasons, fmt.Sprintf("agent %s: a model choice is required (no default or inherited model is written)", id))
			continue
		}
		if err := ValidateModelID(model); err != nil {
			reasons = append(reasons, fmt.Sprintf("agent %s: invalid model choice: %v", id, err))
		}
	}
	return reasons
}

func planGlobalState(root, stamp string, agents []*AgentPlan, skills []*SkillPlan) (conflicts []string, cfgPlan *ConfigPlan, cfg *loadedConfig, warnings []string) {

	rootUnsafe := false
	if info, err := os.Lstat(root); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			conflicts = append(conflicts, fmt.Sprintf("global config root %s is a symbolic link; refusing", root))
			rootUnsafe = true
		} else if !info.IsDir() {
			conflicts = append(conflicts, fmt.Sprintf("global config root %s exists and is not a directory", root))
			rootUnsafe = true
		}
	}

	agentsDir := filepath.Join(root, "agents")
	agentsDirUnsafe := rootUnsafe
	if !agentsDirUnsafe {
		if info, err := os.Lstat(agentsDir); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				conflicts = append(conflicts, fmt.Sprintf("%s is a symbolic link; refusing to install through it", agentsDir))
				agentsDirUnsafe = true
			} else if !info.IsDir() {
				conflicts = append(conflicts, fmt.Sprintf("%s exists and is not a directory", agentsDir))
				agentsDirUnsafe = true
			}
		}
	}

	byID := make(map[string]*AgentPlan, len(agents))
	for _, a := range agents {
		byID[a.ID] = a
	}
	for _, spec := range fixedRoles {
		if !agentsDirUnsafe {
			conflicts, warnings = planExistingAgent(byID[spec.id], filepath.Join(agentsDir, spec.id+".md"), stamp, conflicts, warnings)
		}
		legacy := filepath.Join(root, "agent", spec.id+".md")
		if pathExists(legacy) {
			conflicts = append(conflicts, fmt.Sprintf("legacy OpenCode V1 global agent file already exists: %s — delete or move it (same agent ID) and rerun", legacy))
		}
	}

	skillsDir := filepath.Join(root, "skills")
	skillsDirUnsafe := rootUnsafe
	if !skillsDirUnsafe {
		if info, err := os.Lstat(skillsDir); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				conflicts = append(conflicts, fmt.Sprintf("%s is a symbolic link; refusing to install through it", skillsDir))
				skillsDirUnsafe = true
			} else if !info.IsDir() {
				conflicts = append(conflicts, fmt.Sprintf("%s exists and is not a directory", skillsDir))
				skillsDirUnsafe = true
			}
		}
	}
	skillByID := make(map[string]*SkillPlan, len(skills))
	for _, s := range skills {
		skillByID[s.ID] = s
	}
	for _, id := range starterSkills {
		if skillsDirUnsafe {
			continue
		}
		target := filepath.Join(skillsDir, id)
		info, err := os.Lstat(target)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			conflicts = append(conflicts, fmt.Sprintf("global skill %s: %v", target, err))
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			conflicts = append(conflicts, fmt.Sprintf("%s is a symbolic link; refusing to install through it", target))
			continue
		}
		if !info.IsDir() {
			conflicts = append(conflicts, fmt.Sprintf("global skill path %s exists and is not a directory; refusing", target))
			continue
		}
		plan := skillByID[id]
		if plan == nil {
			continue
		}
		if !plan.Selected {

			warnings = append(warnings, fmt.Sprintf("global skill directory exists but the current selection does not include it: %s — kept but not enabled; nothing is copied, overwritten, or removed; select it to enable it (agentsync install opencode --skills)", target))
			continue
		}
		plan.Preserve = true
		warnings = append(warnings, fmt.Sprintf("global skill directory already exists: %s — preserved untouched; existing skill contents are never read, compared, or overwritten (only missing starter skills are created)", target))
	}

	path, exists, dual := findGlobalConfig(root)
	if dual {
		conflicts = append(conflicts, fmt.Sprintf("both %s and %s exist; refusing to guess which one OpenCode reads — keep exactly one (delete the other) and rerun",
			filepath.Join(root, "opencode.json"), filepath.Join(root, "opencode.jsonc")))
		return conflicts, nil, nil, warnings
	}
	if !exists {

		warnings = append(warnings, overrideWarnings(root, nil)...)
		return conflicts, &ConfigPlan{
			Action:       ConfigCreate,
			Path:         filepath.Join(root, "opencode.json"),
			DefaultAgent: RoleMaestro,
			Stamp:        stamp,
			Reason:       "no global config exists; creating one with default_agent \"maestro\"",
		}, nil, warnings
	}
	cfg, err := loadGlobalConfig(path)
	if err != nil {
		conflicts = append(conflicts, err.Error())
		return conflicts, nil, nil, warnings
	}
	warnings = append(warnings, overrideWarnings(root, cfg)...)
	for _, spec := range fixedRoles {
		if cfg.ConfigAgents[spec.id] {
			conflicts = append(conflicts, fmt.Sprintf("global config %s already defines an agent with the same ID: %q — remove it from the config (for example, wipe the old setup) and rerun; the config's inline agent definitions are never modified", filepath.Base(path), spec.id))
		}
		if cfg.LegacyConfigAgents[spec.id] {
			conflicts = append(conflicts, fmt.Sprintf("global config %s defines an agent with the same ID under the legacy \"agent\" object: %q — remove it (for example, wipe the old setup) and rerun; the config's inline agent definitions are never modified", filepath.Base(path), spec.id))
		}
	}
	if len(conflicts) > 0 {
		return conflicts, nil, cfg, warnings
	}

	switch {
	case cfg.DefaultIsString && cfg.DefaultAgent == RoleMaestro:
		cfgPlan = &ConfigPlan{Action: ConfigNone, Path: path, Reason: "default_agent is already \"maestro\"; leaving the config untouched"}
	default:

		cfgPlan = &ConfigPlan{
			Action:       ConfigReplace,
			Path:         path,
			DefaultAgent: RoleMaestro,
			BackupName:   backupName(path, stamp, 1),
			Stamp:        stamp,
		}
		if !cfg.HasDefault {
			cfgPlan.Reason = "no default_agent existed; adding default_agent \"maestro\"; a unique timestamped backup is written first, unknown keys and values are preserved, comments and trailing commas are lost (the file keeps its name)"
		} else {
			cfgPlan.Reason = "replacing the existing default_agent with \"maestro\" (user choice: replace with backup); a unique timestamped backup is written first, unknown keys and values are preserved, comments and trailing commas are lost (the file keeps its name)"
			if cfg.DefaultIsString {
				warnings = append(warnings, "existing default_agent is a different agent; it is replaced with \"maestro\" after a unique timestamped backup (user choice: replace with backup)")
			} else {
				warnings = append(warnings, "existing default_agent is not a string; it is replaced with \"maestro\" after a unique timestamped backup (user choice: replace with backup)")
			}
		}
	}
	return conflicts, cfgPlan, cfg, warnings
}

func planExistingAgent(agent *AgentPlan, target, stamp string, conflicts, warnings []string) ([]string, []string) {
	if agent == nil {

		return conflicts, warnings
	}
	info, err := os.Lstat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return conflicts, warnings
		}
		return append(conflicts, fmt.Sprintf("global agent file %s: %v", target, err)), warnings
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return append(conflicts, fmt.Sprintf("%s is a symbolic link; refusing to install through it", target)), warnings
	}
	if !info.Mode().IsRegular() {
		return append(conflicts, fmt.Sprintf("%s exists and is not a regular file; refusing", target)), warnings
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return append(conflicts, fmt.Sprintf("global agent file %s could not be read; refusing (content withheld): %v", target, err)), warnings
	}
	if string(data) == agent.Content {
		agent.Action = AgentNone
		return conflicts, warnings
	}
	if agent.ID == RoleResearcher {

		if model, err := managedModel(string(data)); err == nil {
			if legacy, err := legacyResearcherMarkdown(model); err == nil && string(data) == legacy {
				warnings = append(warnings, fmt.Sprintf(
					"the global researcher agent file %s holds the kit's former subagent researcher; it is migrated to the independent global researcher (mode primary) after a unique timestamped backup — every other field is freshly composed and the researcher's model stays the one already in the file",
					target))
			}
		}
	}
	agent.Action = AgentReplace
	agent.OriginalData = data
	agent.OriginalMode = info.Mode().Perm()
	agent.BackupName = backupName(target, stamp, 1)
	return conflicts, warnings
}

type writer struct {
	opts  Options
	stamp string

	ownFiles []string

	ownDirs []string
}

type configWriteState struct {
	replaced   bool
	created    bool
	target     string
	backupPath string
	original   *loadedConfig
}

// agentWriteState tracks how far one replaced-agent stage got so rollback
// can restore exactly what was touched. It is deliberately separate from
// ownFiles: rollback may only remove files this run created, while a
// replaced agent file must be restored from its snapshot instead.
type agentWriteState struct {
	replaced   bool
	target     string
	backupPath string
	original   *AgentPlan
}

func (w *writer) writeAll(plan *Plan, cfg *loadedConfig, man *manifestWrite, selw *selectionWrite) (written, replaced []string, agentBackups []string, configBackup string, err error) {
	var cs *configWriteState
	var ars []*agentWriteState
	var ms *manifestState
	var ss *selectionState
	defer func() {
		if err == nil {
			return
		}
		leftovers := w.rollback(ars, cs, ms, ss)
		restored := replacedTargets(ars)
		configRestored := cs != nil && cs.replaced
		switch {
		case len(leftovers) > 0:
			err = fmt.Errorf("%w; rollback incomplete, these paths need manual review: %s", err, strings.Join(leftovers, ", "))
		case len(restored) > 0 && configRestored:
			err = fmt.Errorf("%w; rolled back: %s and the global config were restored to their original content and the backups were removed", err, agentRestoreClause(restored))
		case configRestored:
			err = fmt.Errorf("%w; rolled back: the global config was restored to its original content and the backup was removed", err)
		case len(restored) == 1:
			err = fmt.Errorf("%w; rolled back: %s was restored to its original content and the backup was removed", err, agentRestoreClause(restored))
		case len(restored) > 1:
			err = fmt.Errorf("%w; rolled back: %s were restored to their original content and their backups were removed", err, agentRestoreClause(restored))
		default:
			err = fmt.Errorf("%w; rolled back: no paths created by this run remain", err)
		}
		if ss != nil && ss.existed && len(leftovers) == 0 {
			err = fmt.Errorf("%w; the skills selection state was restored to its previous content", err)
		}
	}()

	for _, agent := range plan.Agents {
		if err = w.hook("agent:" + agent.ID); err != nil {
			return nil, nil, nil, "", err
		}
		switch agent.Action {
		case AgentNone:

		case AgentReplace:
			var st *agentWriteState
			if st, err = w.replaceAgentFile(agent); err != nil {
				return nil, nil, nil, "", err
			}
			ars = append(ars, st)
			replaced = append(replaced, agent.Target)
			agentBackups = append(agentBackups, st.backupPath)
		default:
			if err = w.createFile(agent.Target, []byte(agent.Content), 0o644); err != nil {
				return nil, nil, nil, "", err
			}
		}
	}
	for _, skill := range plan.Skills {
		if skill.Preserve {

			continue
		}
		if !skill.Selected {

			continue
		}
		if err = w.hook("skill:" + skill.ID); err != nil {
			return nil, nil, nil, "", err
		}
		for _, file := range skill.Files {
			if err = w.copySkillFile(skill, file); err != nil {
				return nil, nil, nil, "", err
			}
		}
	}
	if plan.Config != nil && plan.Config.Action != ConfigNone {
		if cs, err = w.writeConfig(plan.Config, cfg); err != nil {
			return nil, nil, nil, "", err
		}
		configBackup = cs.backupPath
	}

	if man != nil {
		if err = w.hook("manifest:write"); err != nil {
			return nil, nil, nil, "", err
		}
		if ms, err = w.writeManifestFile(man); err != nil {
			return nil, nil, nil, "", err
		}
	}

	// The selection state follows the manifest inside the same
	// transaction: an explicit selection is recorded only after every
	// harness-facing asset exists, and its own failure rolls the
	// whole run back with it.
	if selw != nil {
		if err = w.hook("selection:write"); err != nil {
			return nil, nil, nil, "", err
		}
		if ss, err = w.writeSelectionFile(selw); err != nil {
			return nil, nil, nil, "", err
		}
	}

	if err = w.hook("verify"); err != nil {
		return nil, nil, nil, "", err
	}
	if err = w.verifyAll(ars, cs, man, selw); err != nil {
		return nil, nil, nil, "", err
	}

	written = make([]string, 0, len(w.ownFiles))
	written = append(written, w.ownFiles...)
	return written, replaced, agentBackups, configBackup, nil
}

func replacedTargets(ars []*agentWriteState) []string {
	var targets []string
	for _, ar := range ars {
		if ar.replaced {
			targets = append(targets, ar.target)
		}
	}
	return targets
}

// agentRestoreClause renders the replaced-agent half of a rollback
// summary: a single restore names its one file, several name the count
// and every target.
func agentRestoreClause(targets []string) string {
	if len(targets) == 1 {
		return fmt.Sprintf("the replaced global agent file %s", targets[0])
	}
	return fmt.Sprintf("the %d replaced global agent files (%s)", len(targets), strings.Join(targets, ", "))
}

func (w *writer) hook(stage string) error {
	if w.opts.Hook == nil {
		return nil
	}
	return w.opts.Hook(stage)
}

func (w *writer) createFile(path string, data []byte, mode os.FileMode) error {
	if err := w.ensureParent(path); err != nil {
		return err
	}
	if err := writeNewFile(path, data, mode); err != nil {
		return err
	}
	w.ownFiles = append(w.ownFiles, path)
	return nil
}

func (w *writer) copySkillFile(skill *SkillPlan, file skillFile) error {
	data, err := os.ReadFile(filepath.Join(skill.Source, filepath.FromSlash(file.Rel)))
	if err != nil {
		return err
	}
	return w.createFile(filepath.Join(skill.Target, filepath.FromSlash(file.Rel)), data, file.Mode)
}

func checkRealDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%s no longer exists; refusing to write through where it stood — rerun the command", path)
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link; refusing to write through it", path)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s exists and is not a directory", path)
	}
	return nil
}

func (w *writer) replaceAgentFile(agent *AgentPlan) (*agentWriteState, error) {
	st := &agentWriteState{target: agent.Target, original: agent}

	agentsDir := filepath.Dir(agent.Target)
	if err := checkRealDir(filepath.Dir(agentsDir)); err != nil {
		return st, err
	}
	if err := checkRealDir(agentsDir); err != nil {
		return st, err
	}

	info, err := os.Lstat(agent.Target)
	if err != nil {
		return st, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return st, fmt.Errorf("%s is no longer the regular file it was planned as; refusing to touch it — rerun the command", agent.Target)
	}
	if info.Mode().Perm() != agent.OriginalMode {
		return st, fmt.Errorf("%s has mode %v, expected the planned %v; refusing to touch it — rerun the command", agent.Target, info.Mode().Perm(), agent.OriginalMode)
	}
	current, err := os.ReadFile(agent.Target)
	if err != nil {
		return st, err
	}
	if !bytes.Equal(current, agent.OriginalData) {
		return st, fmt.Errorf("%s changed since it was read; refusing to touch it — rerun the command", agent.Target)
	}
	backup, err := w.createUniqueRawBackup(agent.Target, agent.OriginalData, agent.OriginalMode)
	if err != nil {
		return st, err
	}
	st.backupPath = backup
	if err := replaceFileAtomic(agent.Target, []byte(agent.Content), agent.OriginalMode, w.stamp); err != nil {

		os.Remove(backup)
		return st, err
	}
	st.replaced = true
	return st, nil
}

func (w *writer) ensureParent(path string) error {
	dir := filepath.Dir(path)
	if info, err := os.Lstat(dir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link; refusing to write through it", dir)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s exists and is not a directory", dir)
		}
		return nil
	}
	return w.ensureDir(dir)
}

func (w *writer) ensureDir(dir string) error {
	var missing []string
	cur := dir
	for {
		_, err := os.Lstat(cur)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return err
		}
		missing = append(missing, cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for i := len(missing) - 1; i >= 0; i-- {
		w.ownDirs = append(w.ownDirs, missing[i])
	}
	return nil
}

func (w *writer) writeConfig(cp *ConfigPlan, cfg *loadedConfig) (*configWriteState, error) {
	switch cp.Action {
	case ConfigCreate:
		if err := w.hook("config:write"); err != nil {
			return nil, err
		}
		data, err := encodeConfig(map[string]json.RawMessage{}, cp.DefaultAgent)
		if err != nil {
			return nil, err
		}
		st := &configWriteState{created: true, target: cp.Path}
		if err := w.createFile(cp.Path, data, 0o644); err != nil {
			return nil, err
		}
		return st, nil

	case ConfigReplace:
		if err := w.hook("config:backup"); err != nil {
			return nil, err
		}
		st := &configWriteState{target: cp.Path, original: cfg}
		// The config must still be byte-identical to what planning
		// read: a concurrent edit or another tool refuses the run
		// before the backup or the replace touches anything.
		current, err := os.ReadFile(cp.Path)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(current, cfg.Raw) {
			return nil, fmt.Errorf("%s changed since it was read; refusing to touch it — rerun the command", cp.Path)
		}
		backup, err := w.createUniqueBackup(cp, cfg)
		if err != nil {
			return nil, err
		}
		st.backupPath = backup
		if err := w.hook("config:write"); err != nil {
			return st, err
		}
		data, err := encodeConfig(cfg.Fields, cp.DefaultAgent)
		if err != nil {
			return st, err
		}
		if err := replaceFileAtomic(cp.Path, data, cfg.Mode, w.stamp); err != nil {
			return st, err
		}
		st.replaced = true
		return st, nil

	default:
		return nil, nil
	}
}

func (w *writer) createUniqueBackup(cp *ConfigPlan, cfg *loadedConfig) (string, error) {
	var lastErr error
	for attempt := 1; attempt <= 999; attempt++ {
		name := backupName(cp.Path, w.stamp, attempt)
		err := writeNewFile(name, cfg.Raw, cfg.Mode)
		if err == nil {
			return name, nil
		}
		if os.IsExist(err) {
			lastErr = err
			continue
		}
		return "", err
	}
	return "", fmt.Errorf("could not create a unique backup for %s: %v", cp.Path, lastErr)
}

func (w *writer) rollback(ars []*agentWriteState, cs *configWriteState, ms *manifestState, ss *selectionState) []string {
	var leftovers []string
	note := func(path string, err error) {
		if err != nil && !os.IsNotExist(err) {
			leftovers = append(leftovers, path)
		}
	}

	if ss != nil {
		if ss.existed {
			if err := replaceFileAtomic(ss.path, ss.original, ss.mode, w.stamp); err != nil {
				leftovers = append(leftovers, fmt.Sprintf("%s (rollback could not restore the skills selection state)", ss.path))
			}
		} else {
			note(ss.path, os.Remove(ss.path))
		}
	}

	if ms != nil {
		if ms.existed {
			if err := replaceFileAtomic(ms.path, ms.original, ms.mode, w.stamp); err != nil {
				leftovers = append(leftovers, fmt.Sprintf("%s (rollback could not restore the install manifest)", ms.path))
			}
		} else {
			note(ms.path, os.Remove(ms.path))
		}
	}
	if cs != nil {
		if cs.replaced && cs.original != nil {
			if err := replaceFileAtomic(cs.target, cs.original.Raw, cs.original.Mode, w.stamp); err != nil {

				leftovers = append(leftovers, fmt.Sprintf("%s (rollback could not restore this file)", cs.target))
				if cs.backupPath != "" {
					leftovers = append(leftovers, fmt.Sprintf("%s (backup kept: the original is preserved here, restore it by hand)", cs.backupPath))
				}
			} else {

				note(cs.backupPath, os.Remove(cs.backupPath))
			}
		} else {
			if cs.backupPath != "" {
				note(cs.backupPath, os.Remove(cs.backupPath))
			}
			if cs.created {
				note(cs.target, os.Remove(cs.target))
			}
		}
	}
	for i := len(ars) - 1; i >= 0; i-- {
		ar := ars[i]
		if ar.replaced && ar.original != nil {
			if err := replaceFileAtomic(ar.target, ar.original.OriginalData, ar.original.OriginalMode, w.stamp); err != nil {

				leftovers = append(leftovers, fmt.Sprintf("%s (rollback could not restore this file)", ar.target))
				if ar.backupPath != "" {
					leftovers = append(leftovers, fmt.Sprintf("%s (backup kept: the original is preserved here, restore it by hand)", ar.backupPath))
				}
			} else {

				note(ar.backupPath, os.Remove(ar.backupPath))
			}
		} else if ar.backupPath != "" {

			note(ar.backupPath, os.Remove(ar.backupPath))
		}
	}
	for i := len(w.ownFiles) - 1; i >= 0; i-- {
		note(w.ownFiles[i], os.Remove(w.ownFiles[i]))
	}
	for i := len(w.ownDirs) - 1; i >= 0; i-- {
		note(w.ownDirs[i], os.Remove(w.ownDirs[i]))
	}
	return leftovers
}

func (w *writer) verifyAll(ars []*agentWriteState, cs *configWriteState, man *manifestWrite, selw *selectionWrite) error {
	for _, path := range w.ownFiles {
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("verification failed: %s: %v", path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("verification failed: %s is not the regular file this run created", path)
		}
	}
	for _, path := range w.ownDirs {
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("verification failed: %s: %v", path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("verification failed: %s is not the directory this run created", path)
		}
	}
	for _, ar := range ars {
		if !ar.replaced {
			continue
		}
		info, err := os.Lstat(ar.target)
		if err != nil {
			return fmt.Errorf("verification failed: %s: %v", ar.target, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("verification failed: %s is not the regular file this run replaced", ar.target)
		}
		if info.Mode().Perm() != ar.original.OriginalMode {
			return fmt.Errorf("verification failed: %s has mode %v, expected the original %v", ar.target, info.Mode().Perm(), ar.original.OriginalMode)
		}
		data, err := os.ReadFile(ar.target)
		if err != nil {
			return fmt.Errorf("verification failed: %s: %v", ar.target, err)
		}
		if !bytes.Equal(data, []byte(ar.original.Content)) {
			return fmt.Errorf("verification failed: %s does not hold the content this run wrote", ar.target)
		}
	}
	if cs != nil && cs.replaced {
		info, err := os.Lstat(cs.target)
		if err != nil {
			return fmt.Errorf("verification failed: %s: %v", cs.target, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("verification failed: %s is not the regular file this run created", cs.target)
		}
		if info.Mode().Perm() != cs.original.Mode {
			return fmt.Errorf("verification failed: %s has mode %v, expected the original %v", cs.target, info.Mode().Perm(), cs.original.Mode)
		}
	}
	if man != nil {

		m, raw, err := installmanifest.Load(man.root)
		if err != nil {
			return fmt.Errorf("verification failed: %v", err)
		}
		if m == nil || !bytes.Equal(raw, man.data) || !installmanifest.RecordsEqual(m.Agents, man.want) {
			return fmt.Errorf("verification failed: the install manifest at %s does not hold exactly the records this run wrote", man.path)
		}
	}
	if selw != nil {

		saved, err := skillselection.LoadSelection(selw.root, skillselection.HarnessOpencode)
		if err != nil {
			return fmt.Errorf("verification failed: %v", err)
		}
		if saved == nil {
			return fmt.Errorf("verification failed: the skills selection state at %s is missing", selw.path)
		}
		raw, err := os.ReadFile(selw.path)
		if err != nil {
			return fmt.Errorf("verification failed: %s: %v", selw.path, err)
		}
		if !bytes.Equal(raw, selw.data) {
			return fmt.Errorf("verification failed: the skills selection state at %s does not hold exactly the selection this run wrote", selw.path)
		}
	}
	return nil
}

func writeNewFile(path string, data []byte, mode os.FileMode) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(mode); err != nil {
		return err
	}
	return nil
}

func replaceFileAtomic(path string, data []byte, mode os.FileMode, stamp string) error {
	var lastErr error
	for attempt := 1; attempt <= 999; attempt++ {
		tmp := tempName(path, stamp, attempt)
		if err := writeNewFile(tmp, data, mode); err != nil {
			if os.IsExist(err) {
				lastErr = err
				continue
			}
			return err
		}
		if err := os.Rename(tmp, path); err != nil {
			os.Remove(tmp)
			return err
		}
		return nil
	}
	return fmt.Errorf("could not create a unique temp file next to %s: %v", path, lastErr)
}

type manifestWrite struct {
	root string

	path string

	data []byte

	want []installmanifest.AgentRecord

	prevRaw  []byte
	prevMode os.FileMode
	existed  bool
}

type manifestState struct {
	path     string
	existed  bool
	original []byte
	mode     os.FileMode
}

func knownFixedAgent(id string) bool {
	for _, spec := range fixedRoles {
		if spec.id == id {
			return true
		}
	}
	return false
}

func planInstallManifest(root string, agents []*AgentPlan) (*manifestWrite, string) {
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
	seed := true
	for _, a := range agents {
		if a.Action != AgentNone {
			seed = false
			break
		}
	}
	prior := map[string]installmanifest.AgentRecord{}
	if m != nil {
		for _, rec := range m.Agents {
			prior[rec.ID] = rec
		}
	}
	var final []installmanifest.AgentRecord
	for _, a := range agents {
		switch {
		case a.Action == AgentCreate || a.Action == AgentReplace || seed:
			final = append(final, installmanifest.Record(a.ID, installmanifest.AgentRelPath(a.ID), []byte(a.Content)))
		default:
			if rec, ok := prior[a.ID]; ok {
				final = append(final, rec)
			}
		}
	}
	if m != nil && installmanifest.RecordsEqual(m.Agents, final) {
		return nil, ""
	}
	if len(final) == 0 {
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

func (w *writer) writeManifestFile(man *manifestWrite) (*manifestState, error) {
	info, err := os.Lstat(man.path)
	switch {
	case err == nil:
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("refusing to write the install manifest: %s is not a regular file — it was not touched", man.path)
		}
		if !man.existed {
			return nil, fmt.Errorf("refusing to write the install manifest: %s appeared during this run — it was not touched; rerun the command", man.path)
		}
		current, err := os.ReadFile(man.path)
		if err != nil {
			return nil, fmt.Errorf("re-reading the install manifest %s: %v", man.path, err)
		}
		if !bytes.Equal(current, man.prevRaw) {
			return nil, fmt.Errorf("the install manifest %s changed during this run — it was not overwritten; rerun the command", man.path)
		}
		if err := replaceFileAtomic(man.path, man.data, man.prevMode, w.stamp); err != nil {
			return nil, err
		}
		return &manifestState{path: man.path, existed: true, original: man.prevRaw, mode: man.prevMode}, nil
	case os.IsNotExist(err):
		if man.existed {
			return nil, fmt.Errorf("the install manifest %s disappeared during this run — refusing to continue; rerun the command", man.path)
		}
		if err := w.ensureParent(man.path); err != nil {
			return nil, err
		}
		if err := writeNewFile(man.path, man.data, 0o644); err != nil {
			return nil, fmt.Errorf("creating the install manifest %s: %v", man.path, err)
		}
		return &manifestState{path: man.path}, nil
	default:
		return nil, fmt.Errorf("checking the install manifest %s: %v", man.path, err)
	}
}

// selectionWrite is the one selection-state mutation an install run
// plans: the exact bytes to store, the exact original bytes and mode
// for a byte-identical rollback, and the harness root verification
// re-reads from. A nil selectionWrite means the run plans no
// selection-state change at all — every run without an explicit
// selection, and an explicit one whose bytes already match the state
// on disk.
type selectionWrite struct {
	root string

	path string

	data []byte

	prevRaw  []byte
	prevMode os.FileMode
	existed  bool
}

type selectionState struct {
	path     string
	existed  bool
	original []byte
	mode     os.FileMode
}

func planSelectionState(root string, sel skillselection.Selection) (*selectionWrite, string) {
	data, err := skillselection.EncodeSelection(sel, skillselection.HarnessOpencode)
	if err != nil {
		return nil, fmt.Sprintf("encoding the skills selection state: %v", err)
	}
	path := skillselection.StatePath(root)
	info, err := os.Lstat(path)
	switch {
	case os.IsNotExist(err):
		return &selectionWrite{root: root, path: path, data: data}, ""
	case err != nil:
		return nil, fmt.Sprintf("checking the skills selection state %s: %v", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Sprintf("refusing to write the skills selection state: %s is not a regular file — it was not touched", path)
	}
	dir := skillselection.StateDir(root)
	dinfo, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Sprintf("checking the skills selection directory %s: %v", dir, err)
	}
	if dinfo.Mode()&os.ModeSymlink != 0 || !dinfo.IsDir() {
		return nil, fmt.Sprintf("refusing to write the skills selection state: %s is not a real directory; inspect or resolve it yourself, then rerun", dir)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Sprintf("reading the skills selection state %s: %v", path, err)
	}
	if bytes.Equal(raw, data) {
		return nil, ""
	}
	return &selectionWrite{
		root:     root,
		path:     path,
		data:     data,
		prevRaw:  raw,
		prevMode: info.Mode().Perm(),
		existed:  true,
	}, ""
}

func (w *writer) writeSelectionFile(sw *selectionWrite) (*selectionState, error) {
	info, err := os.Lstat(sw.path)
	switch {
	case err == nil:
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("refusing to write the skills selection state: %s is not a regular file — it was not touched", sw.path)
		}
		if !sw.existed {
			return nil, fmt.Errorf("refusing to write the skills selection state: %s appeared during this run — it was not touched; rerun the command", sw.path)
		}
		current, err := os.ReadFile(sw.path)
		if err != nil {
			return nil, fmt.Errorf("re-reading the skills selection state %s: %v", sw.path, err)
		}
		if !bytes.Equal(current, sw.prevRaw) {
			return nil, fmt.Errorf("the skills selection state %s changed during this run — it was not overwritten; rerun the command", sw.path)
		}
		if err := replaceFileAtomic(sw.path, sw.data, sw.prevMode, w.stamp); err != nil {
			return nil, err
		}
		return &selectionState{path: sw.path, existed: true, original: sw.prevRaw, mode: sw.prevMode}, nil
	case os.IsNotExist(err):
		if sw.existed {
			return nil, fmt.Errorf("the skills selection state %s disappeared during this run — refusing to continue; rerun the command", sw.path)
		}
		if err := w.ensureParent(sw.path); err != nil {
			return nil, err
		}
		if err := writeNewFile(sw.path, sw.data, 0o644); err != nil {
			return nil, fmt.Errorf("creating the skills selection state %s: %v", sw.path, err)
		}
		return &selectionState{path: sw.path}, nil
	default:
		return nil, fmt.Errorf("checking the skills selection state %s: %v", sw.path, err)
	}
}

func (p *Plan) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "kit:      %s (validated)\n", p.KitRoot)
	fmt.Fprintf(&b, "global:   %s\n", p.GlobalRoot)
	if p.SkillsSelection != nil {
		fmt.Fprintf(&b, "skills:   %s\n", skillselection.SelectionSummary(*p.SkillsSelection))
	}
	fmt.Fprintf(&b, "agents (%d):\n", len(p.Agents))
	for _, a := range p.Agents {
		line := fmt.Sprintf("  %-11s %-9s -> %s", a.ID, a.Mode, relToGlobal(p.GlobalRoot, a.Target))
		if a.Model != "" {
			line += fmt.Sprintf("  model: %s", a.Model)
		}
		if len(a.GrantedSkills) > 0 {
			line += fmt.Sprintf("  skills: %s", strings.Join(a.GrantedSkills, ", "))
		}
		b.WriteString(line + "\n")
		switch a.Action {
		case AgentReplace:
			fmt.Fprintf(&b, "    replace: an existing, different file is backed up first (%s), then rewritten atomically with its original mode preserved\n", relToGlobal(p.GlobalRoot, a.BackupName))
		case AgentNone:
			b.WriteString("    no-op: the existing file is byte-identical to the generated content; it is left untouched (no backup)\n")
		}
	}
	fmt.Fprintf(&b, "skills (%d):\n", len(p.Skills))
	for _, s := range p.Skills {
		if !s.Selected {
			fmt.Fprintf(&b, "  %-13s -> %s (not selected: never copied; an existing directory is kept but not enabled)\n", s.ID, relToGlobal(p.GlobalRoot, s.Target))
			continue
		}
		if s.Preserve {
			fmt.Fprintf(&b, "  %-13s -> %s (preserve: the existing skill directory is left untouched; its contents are never read, compared, or overwritten)\n", s.ID, relToGlobal(p.GlobalRoot, s.Target))
			continue
		}
		fmt.Fprintf(&b, "  %-13s -> %s (%d file%s)\n", s.ID, relToGlobal(p.GlobalRoot, s.Target), len(s.Files), pluralS(len(s.Files)))
	}
	if p.Config != nil {
		switch p.Config.Action {
		case ConfigCreate:
			fmt.Fprintf(&b, "config:   create %s with default_agent %q\n", relToGlobal(p.GlobalRoot, p.Config.Path), p.Config.DefaultAgent)
		case ConfigReplace:
			fmt.Fprintf(&b, "config:   rewrite %s and set default_agent %q (backup first: %s; unknown keys and values preserved; comments and trailing commas lost)\n",
				relToGlobal(p.GlobalRoot, p.Config.Path), p.Config.DefaultAgent, filepath.Base(p.Config.BackupName))
		default:
			fmt.Fprintf(&b, "config:   no change to %s (%s)\n", relToGlobal(p.GlobalRoot, p.Config.Path), p.Config.Reason)
		}
	}
	for _, warning := range p.Warnings {
		fmt.Fprintf(&b, "warning:  %s\n", warning)
	}
	return b.String()
}

func relToGlobal(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return path
	}
	return rel
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
