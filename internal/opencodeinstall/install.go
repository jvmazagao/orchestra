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
)

// ConfigAction is what the installer plans to do with the global config.
type ConfigAction int

const (
	// ConfigNone leaves the global config untouched.
	ConfigNone ConfigAction = iota
	// ConfigCreate creates a new global config.
	ConfigCreate
	// ConfigReplace rewrites an existing global config (unique backup
	// first, unknown keys and values preserved, original file mode kept).
	ConfigReplace
)

// AgentAction is what the installer plans to do with one global agent
// file.
type AgentAction int

const (
	// AgentCreate creates a new global agent file.
	AgentCreate AgentAction = iota
	// AgentReplace rewrites an existing, DIFFERENT global agent file: a
	// unique backup of the original bytes and mode is written first
	// (O_EXCL, kept on success as the user's safety net), then the
	// generated content is renamed into place atomically, keeping the
	// original mode.
	AgentReplace
	// AgentNone leaves the global agent file untouched: the existing
	// file is byte-identical to what this run would write.
	AgentNone
)

// ConfigPlan describes the planned global config change. The config is
// always written last, after every agent and skill asset.
type ConfigPlan struct {
	Action       ConfigAction
	Path         string
	DefaultAgent string
	// BackupName is the backup file the replace path would create first.
	// It is the attempt-1 name; a name collision bumps the attempt number.
	BackupName string
	// Stamp is the timestamp used for backup and temp file naming.
	Stamp string
	// Reason explains the chosen action in the plan output.
	Reason string
}

// AgentPlan is one OpenCode agent this install creates.
type AgentPlan struct {
	ID            string
	Mode          string
	Model         string
	Description   string
	GrantedSkills []string
	// Source is the kit role file, e.g. roles/maestro.md.
	Source string
	// Target is the global agent file path.
	Target string
	// Content is the fully composed agent markdown.
	Content string
	// Action is what this run does with Target. The zero value
	// (AgentCreate) is a fresh install; planning an existing global
	// agent file sets AgentNone (byte-identical) or AgentReplace
	// (different content, backup first).
	Action AgentAction
	// BackupName is the backup file the replace path would create
	// first. It is the attempt-1 name; a name collision bumps the
	// attempt number.
	BackupName string
	// OriginalData and OriginalMode snapshot the existing file for the
	// pre-write drift check, the backup, and the rollback. The mode is
	// only ever preserved, never changed.
	OriginalData []byte
	OriginalMode os.FileMode
}

// SkillPlan is one starter skill this install copies from the kit.
type SkillPlan struct {
	ID     string
	Source string
	Target string
	Files  []skillFile
	// Preserve marks an existing, real (non-symlink) skill directory
	// at Target: the run leaves it completely untouched — nothing is
	// written through it, its contents are never read or compared,
	// and verification skips it. Only a missing starter skill is
	// created.
	Preserve bool
}

// Plan is the complete, checked install: everything the run will write and
// every warning it will print. It is computed before any write happens.
type Plan struct {
	KitRoot    string
	GlobalRoot string
	Agents     []*AgentPlan
	Skills     []*SkillPlan
	Config     *ConfigPlan
	Warnings   []string
}

// Result reports what a Run did.
type Result struct {
	DryRun  bool
	Plan    *Plan
	Written []string
	// Replaced are the existing global agent files this run rewrote
	// after a backup (existing, different agents/<id>.md files), in
	// replacement order. They are not in Written, which lists only
	// files this run created.
	Replaced []string
	// BackupPath is the unique config backup created by a replace, kept
	// on success as the user's safety net.
	BackupPath string
	// AgentBackupPaths are the unique backups of the replaced global
	// agent files, in the same order as Replaced, kept on success as
	// the user's safety net. They are always distinct from BackupPath.
	AgentBackupPaths []string
}

// Options configures one Run.
type Options struct {
	// KitRoot is the kit directory to compose from. It is re-validated
	// with agentkit/internal/kit before anything is planned or written.
	KitRoot string
	// GlobalRoot is the OpenCode global root (see GlobalRoot).
	GlobalRoot string
	// ProjectDir, when non-empty, is checked read-only for project
	// agents/config that would override the global install; mismatches
	// are reported as warnings only. The project is never written.
	ProjectDir string
	// DryRun plans and checks everything but writes nothing.
	DryRun bool
	// Models maps agent ID to the user's explicit model choice for a
	// NEW agent — one whose global agent file does not exist. Every
	// new agent requires a valid choice (see ValidateModelID); a
	// missing, placeholder, or malformed choice refuses the run
	// before anything is written, and no default or inherited model
	// is ever generated. An agent whose global file already exists
	// is instead composed under that file's own valid model line —
	// the only thing an install ever preserves — so an entry here for
	// such an agent is not consulted, and an existing file without a
	// valid model line refuses the run (see InspectInstalledModels).
	Models map[string]string
	// Now is the clock for backup/temp naming; nil uses time.Now.
	Now func() time.Time
	// Hook, when non-nil, is invoked before each write stage with names
	// "agent:<id>", "skill:<id>", "config:backup", "config:write",
	// "manifest:write", and "verify". For an agent planned as AgentReplace,
	// the "agent:<id>" hook fires before its whole replace — the
	// parent-directory and drift rechecks, the backup, and the atomic
	// rename happen inside that one stage; no separate agent backup/write
	// stage exists. A skill planned as preserved fires no "skill:<id>"
	// stage at all: nothing is written for it. The "manifest:write" stage
	// fires only when the run plans a manifest mutation — a fresh
	// manifest, new or replaced agents, or the no-op seed. A non-nil
	// error aborts the run and triggers rollback. It exists so tests
	// can exercise rollback deterministically.
	Hook func(stage string) error
}

// KitInvalidError reports that the kit failed validation; no planning or
// writing happened.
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
// global agents/<id>.md for any of the seven fixed roles may be
// replaced: a byte-identical file is a true no-op, and a different
// regular file is rewritten after a
// unique backup of its original bytes and mode — the researcher
// included, regardless of who wrote the existing file; a researcher
// file byte-identical to the kit's frozen former subagent composition
// merely adds a migration warning. An existing starter skill
// directory is preserved untouched — only missing skills are created. On
// any write failure it rolls back only the paths it created itself,
// restoring every replaced agent file (most recent first) and a replaced
// config from their in-memory originals.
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
	stamp := opts.Now().Format("20060102-150405")

	// 1. The kit must validate before anything else happens.
	if problems := kit.Validate(opts.KitRoot); len(problems) > 0 {
		return nil, &KitInvalidError{Problems: problems}
	}

	// 2. Resolve every agent's model, read-only and fail-closed, from
	// the existing global state: an existing global agents/<id>.md is
	// the authority for that agent's model (its own valid model line
	// is preserved and opts.Models is never consulted for it), a
	// missing file means a new agent that requires an explicit valid
	// choice from opts.Models, and an existing file that is a
	// symlink, non-regular, or unreadable, or without a valid model
	// line, refuses the run closed — an install never silently
	// overwrites an existing agent's model.
	preserved, missing, problems := inspectExistingAgents(opts.GlobalRoot)

	// Every new agent needs its explicit model choice before anything
	// is composed or written.
	refused := append(problems, validateNewAgentModels(missing, opts.Models)...)

	// 3. Load the fixed roles and compose the agent files: each
	// existing agent under its own preserved model, each new agent
	// under its explicit choice.
	agents := make([]*AgentPlan, 0, len(fixedRoles))
	for _, spec := range fixedRoles {
		role, err := loadRole(opts.KitRoot, spec)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		model, existing := preserved[spec.id]
		if !existing {
			model = opts.Models[spec.id]
		}
		content, err := agentMarkdown(role, spec, model)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		agent := &AgentPlan{
			ID:            spec.id,
			Mode:          spec.mode,
			Model:         model,
			Description:   role.Description,
			GrantedSkills: spec.grantedSkills,
			Source:        role.Path,
			Target:        filepath.Join(opts.GlobalRoot, "agents", spec.id+".md"),
			Content:       content,
		}
		agents = append(agents, agent)
	}

	// 4. Enumerate the starter skills from the kit.
	skills := make([]*SkillPlan, 0, len(starterSkills))
	for _, id := range starterSkills {
		files, err := skillFiles(opts.KitRoot, id)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		skills = append(skills, &SkillPlan{
			ID:     id,
			Source: filepath.Join(opts.KitRoot, "skills", id),
			Target: filepath.Join(opts.GlobalRoot, "skills", id),
			Files:  files,
		})
	}
	if len(refused) > 0 {
		return nil, &RefusedError{Reasons: refused}
	}

	// 5. Check the global state and plan the config change. Each of
	// the seven V2 global agent files is assessed against its freshly
	// composed content: a byte-identical file plans a true no-op, a
	// different regular file plans a backup-first replacement — the
	// researcher included, regardless of who wrote the existing
	// file — and a symlinked, non-regular, or unreadable file
	// refuses the run. An existing starter skill directory plans a
	// preserve (create missing only). Every other existing asset
	// stays a refusal.
	conflicts, cfgPlan, cfg, warnings := planGlobalState(opts.GlobalRoot, stamp, agents, skills)
	if len(conflicts) > 0 {
		return nil, &RefusedError{Reasons: conflicts}
	}

	// 5.5 The install manifest under .orchestra/ records exactly the
	// agent files this run writes — never skills, never the config —
	// so a later uninstall can attribute and back them up. A manifest
	// that exists but cannot be read, or records anything this
	// installer does not write, refuses the run: an unknown manifest
	// is never overwritten. A run whose whole plan is byte-identical
	// no-ops — the exact current composition — seeds the records for
	// all seven agents, proven by that byte-identity; any other run
	// records only its own new and replaced agents and preserves
	// every prior record untouched. When the records would not
	// change, nothing is written at all.
	man, manReason := planInstallManifest(opts.GlobalRoot, agents)
	if manReason != "" {
		return nil, &RefusedError{Reasons: []string{manReason}}
	}

	// 6. Project overrides are warnings, never failures or writes.
	warnings = append(warnings, projectOverrideWarnings(opts.ProjectDir)...)

	plan := &Plan{
		KitRoot:    opts.KitRoot,
		GlobalRoot: opts.GlobalRoot,
		Agents:     agents,
		Skills:     skills,
		Config:     cfgPlan,
		Warnings:   warnings,
	}
	if opts.DryRun {
		return &Result{DryRun: true, Plan: plan}, nil
	}

	// 7. Write: agents, skills, config, then the manifest, then verify.
	w := &writer{opts: opts, stamp: stamp}
	written, replaced, agentBackups, backupPath, err := w.writeAll(plan, cfg, man)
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

// InstalledModels is the read-only classification of the seven fixed
// roles' existing global agent files for one install run: which agents
// keep their installed models, and which are new and still need an
// explicit model choice. The CLI uses it to prompt for exactly the new
// agents; Run itself performs the same inspection.
type InstalledModels struct {
	// Preserved maps each fixed agent ID whose global agent file
	// exists to the valid model line read from that file. The run
	// composes that agent under this model — the only thing an
	// install ever preserves — and updates every other field.
	Preserved map[string]string
	// Missing lists, in fixed-role order, the fixed agent IDs whose
	// global agent file does not exist: each is newly created and
	// requires an explicit model choice.
	Missing []string
}

// InspectInstalledModels safely classifies, read-only, the seven fixed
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

// inspectExistingAgents reads the seven fixed roles' global agent files
// to resolve each agent's model for an install run, read-only and
// fail-closed. It returns preserved, mapping each existing file's
// agent ID to the valid model line read from that file, and missing,
// the fixed-role-ordered IDs whose global agent file does not exist.
// problems collects every refusal: an unsafe global root or agents
// directory (a symbolic link or an existing non-directory), an
// existing agents/<id>.md that is a symbolic link, a non-regular
// entry, or unreadable, or one whose frontmatter has no valid
// explicit model line. Nothing below an unsafe parent is ever read, no
// file's content is ever quoted into a problem, and a missing global
// root or agents directory is simply a fresh install.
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
			// The unsafe parent already refuses the run; nothing
			// below it is ever read for the model resolution.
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

// validateNewAgentModels enforces the explicit-choice rule for exactly
// the agents a run will freshly create: each one requires a present,
// valid model choice (see ValidateModelID). The install flow never
// generates, defaults, or inherits a model for a new agent; an
// existing agent's model comes from its own file instead (see
// inspectExistingAgents).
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

// planGlobalState collects every conflict with the existing global state
// and decides the config action. All of it is read-only; nothing here
// fails the run on its own — conflicts and refusals are returned together
// so the caller can report them before any write happens. agents and
// skills are the already-composed plans; each existing global agent file
// is assessed against its composed content so an identical file is a
// no-op and a different regular one is planned as a backup-first
// replacement, and each existing, real skill directory is marked
// preserved (create missing only).
func planGlobalState(root, stamp string, agents []*AgentPlan, skills []*SkillPlan) (conflicts []string, cfgPlan *ConfigPlan, cfg *loadedConfig, warnings []string) {
	// The global root itself must be a real directory, never a symlink.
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

	// The agents directory.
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

	// Existing agent files: each of the seven fixed V2 global agents is
	// assessed against its freshly composed content — never
	// blanket-overwritten, in either the V2 plural directory or the
	// legacy V1 singular one. A byte-identical file is a true no-op
	// and a DIFFERENT regular file is planned as a backup-first
	// replacement (the user's explicit choice: when an agent file
	// already exists, replace it) — the researcher included,
	// regardless of who wrote the existing file; a researcher file
	// byte-matching the kit's frozen legacy composition only adds a
	// migration warning (see planExistingAgent). A symbolic link, a
	// non-regular entry, or an unreadable file refuses the run. The
	// assessment is skipped
	// entirely through a symlinked or non-directory root or agents
	// directory — that state already refused the run, and nothing
	// below an unsafe parent is ever read for it. The legacy V1
	// layout stays a blanket refusal.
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

	// The skills directory and each starter skill. An existing starter
	// skill that is a real directory is PRESERVED untouched: its
	// contents are never read, compared, or overwritten — only a
	// missing skill is created. A symbolic link, a regular file, or
	// any other non-directory entry at a starter skill path refuses
	// the run, as does a symlinked or non-directory skills directory
	// itself; the per-skill checks are skipped entirely below such
	// an unsafe parent because that state already refused the run.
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
				continue // a fresh create; nothing to assess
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
		if plan := skillByID[id]; plan != nil {
			plan.Preserve = true
		}
		warnings = append(warnings, fmt.Sprintf("global skill directory already exists: %s — preserved untouched; existing skill contents are never read, compared, or overwritten (only missing starter skills are created)", target))
	}

	// The global config.
	path, exists, dual := findGlobalConfig(root)
	if dual {
		conflicts = append(conflicts, fmt.Sprintf("both %s and %s exist; refusing to guess which one OpenCode reads — keep exactly one (delete the other) and rerun",
			filepath.Join(root, "opencode.json"), filepath.Join(root, "opencode.jsonc")))
		return conflicts, nil, nil, warnings
	}
	if !exists {
		// Plugins and other shadowing state are warned about even when
		// no config file exists; they are never modified here.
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
		// User choice "replace with backup": an existing default_agent —
		// a different agent or a non-string value — is replaced with
		// "maestro", but only after a unique timestamped backup, with
		// every other key and value preserved. Replacing maestro with
		// itself is a true no-op and stays in the ConfigNone case above.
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

// planExistingAgent assesses an existing global V2 agents/<id>.md
// against the freshly composed content for that agent. It never follows
// a symlink and never quotes the file's content: a symbolic link, a
// non-regular entry, or an unreadable file refuses the run (the caller
// has already refused a symlinked or non-directory parent and skips this
// entirely); a byte-identical file marks the agent AgentNone (no
// write, no backup, the existing mode untouched); a DIFFERENT regular
// file marks it AgentReplace with the original raw bytes, mode, and a
// backup-name hint snapshotted for the writer — for every fixed role,
// the researcher included, regardless of who wrote the existing file.
// The one researcher-specific behavior left is informational: a file
// byte-identical to the kit's frozen former subagent composition, under
// the file's own model line, has its migration to the independent
// global primary announced as a warning; recognition never gates the
// replacement. The legacy V1 singular agent/<id>.md layout never reaches
// this assessment — it stays a blanket refusal in the caller.
func planExistingAgent(agent *AgentPlan, target, stamp string, conflicts, warnings []string) ([]string, []string) {
	if agent == nil {
		// The role itself failed to compose; that refusal is already
		// collected and aborts the run before any write.
		return conflicts, warnings
	}
	info, err := os.Lstat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return conflicts, warnings // a fresh create; nothing to assess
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
		// Informational recognition only — it never gates the
		// replacement below. A researcher file byte-identical to the
		// kit's frozen former subagent composition, under the file's
		// own model line, is this kit's own legacy output; its
		// migration to the independent global primary is announced as
		// a warning so the semantic change is never silent. Any other
		// different readable regular file — hand-written, edited, or
		// third-party — rides the same backup-first replace with no
		// notice.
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

// writer tracks every path it creates so a failed run can roll back to a
// pristine global state, removing only what this run itself wrote.
type writer struct {
	opts  Options
	stamp string
	// ownFiles are created files in creation order.
	ownFiles []string
	// ownDirs are created directories in parent-first order.
	ownDirs []string
}

// configWriteState tracks how far the config stage got so rollback can
// restore exactly what was touched.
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

// writeAll performs the planned writes in order — agents, skills,
// config, then the install manifest — and verifies every created or
// replaced path. On error the deferred rollback removes only this
// run's created paths, restoring every replaced agent file (most
// recent first), the config, and the manifest from their in-memory
// originals; each backup is removed only after its own restore
// succeeds and preserved (named in the error) otherwise.
func (w *writer) writeAll(plan *Plan, cfg *loadedConfig, man *manifestWrite) (written, replaced []string, agentBackups []string, configBackup string, err error) {
	var cs *configWriteState
	var ars []*agentWriteState
	var ms *manifestState
	defer func() {
		if err == nil {
			return
		}
		leftovers := w.rollback(ars, cs, ms)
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
	}()

	for _, agent := range plan.Agents {
		if err = w.hook("agent:" + agent.ID); err != nil {
			return nil, nil, nil, "", err
		}
		switch agent.Action {
		case AgentNone:
			// Byte-identical to what this run would write: a true
			// no-op — no write, no backup.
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
			// An existing, real skill directory: left completely
			// untouched — no writes through it, no content ever
			// read or compared, nothing of this run to verify, and
			// no stage to fail.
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

	// The manifest is written after every harness-facing asset, so a
	// failure in any of those never leaves a manifest claiming files
	// that do not exist; its own failure rolls the whole run back.
	if man != nil {
		if err = w.hook("manifest:write"); err != nil {
			return nil, nil, nil, "", err
		}
		if ms, err = w.writeManifestFile(man); err != nil {
			return nil, nil, nil, "", err
		}
	}

	if err = w.hook("verify"); err != nil {
		return nil, nil, nil, "", err
	}
	if err = w.verifyAll(ars, cs, man); err != nil {
		return nil, nil, nil, "", err
	}

	// Backups are not tracked in ownFiles — they are the user's
	// safety net and survive on success — so every tracked path is a
	// file this run created; replaced targets are reported separately.
	written = make([]string, 0, len(w.ownFiles))
	written = append(written, w.ownFiles...)
	return written, replaced, agentBackups, configBackup, nil
}

// replacedTargets lists the targets whose replacement completed — and
// which rollback must therefore restore — in replacement order.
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

// createFile writes a brand-new file (O_EXCL — never clobbers) after
// making sure its parent directory chain is real.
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

// checkRealDir fails closed unless path is a real directory, never a
// symbolic link: a missing, symlinked, or non-directory parent means
// nothing may be read through or written through where it stood.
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

// replaceAgentFile executes one planned AgentReplace: it re-checks the
// existing file against the planning snapshot (fail closed on any drift
// in type, mode, or raw bytes — never writing through the drift), takes
// the unique O_EXCL backup of the original bytes and mode, then renames
// the new content into place atomically, keeping the original mode.
func (w *writer) replaceAgentFile(agent *AgentPlan) (*agentWriteState, error) {
	st := &agentWriteState{target: agent.Target, original: agent}
	// The global root and the agents directory must still be real
	// directories, never symlinks: if either was swapped for a symlink
	// after planning, the backup and the replace could read or write
	// outside the global root, so the run fails closed before the
	// target is touched at all.
	agentsDir := filepath.Dir(agent.Target)
	if err := checkRealDir(filepath.Dir(agentsDir)); err != nil {
		return st, err
	}
	if err := checkRealDir(agentsDir); err != nil {
		return st, err
	}
	// The file must still be the regular, byte-identical file planning
	// read, with the same mode: a concurrent edit, another tool, or a
	// type or mode change refuses the run before the backup or the
	// replace touches anything.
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
		// The atomic replace failed before its rename, so the original
		// is intact and the just-created backup is redundant; remove it
		// so nothing of this run lingers.
		os.Remove(backup)
		return st, err
	}
	st.replaced = true
	return st, nil
}

// ensureParent refuses to write through an existing symlink or non-
// directory, and creates the missing directory chain, recording every
// directory it creates for rollback.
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

// writeConfig executes the planned config action. The unique backup is
// created with O_EXCL before anything is replaced; the new content is
// written to a temp file and renamed into place, keeping the original
// file mode.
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

// createUniqueBackup copies the original config bytes to a unique
// O_EXCL-created backup file with the original mode. Existing names bump
// the attempt counter, so a backup is never overwritten. The backup is
// deliberately NOT tracked in ownFiles: its lifecycle belongs to the
// config restore logic alone — removed after a successful restore,
// preserved (and named in the error) when a restore fails, and kept on
// success as the user's safety net. A rollback sweep must never be able
// to delete the only remaining copy of the user's original config.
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

// rollback removes only the paths this run created. Every replaced
// agent file is restored from its in-memory original — most recent
// first, so a mid-run failure unwinds in reverse order — and the
// config from its original; each backup is removed only AFTER its own
// restore succeeds — if a restore fails, that backup is PRESERVED and
// both paths are named in the error, because the backup holds the only
// recoverable copy of the original. Removal failures (a directory made
// non-empty by someone else) are reported as leftovers instead of being
// forced.
func (w *writer) rollback(ars []*agentWriteState, cs *configWriteState, ms *manifestState) []string {
	var leftovers []string
	note := func(path string, err error) {
		if err != nil && !os.IsNotExist(err) {
			leftovers = append(leftovers, path)
		}
	}
	// The manifest was written after every other asset, so it unwinds
	// first: a manifest this run created is removed, and one it
	// replaced is restored byte-identically from the planning-time
	// original. A restore that cannot complete is named, never forced.
	// The .orchestra directory this run may have created is tracked in
	// ownDirs and removed by that sweep once it is empty.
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
				// The restore failed: never delete the backup —
				// it holds the original; name both paths so the
				// user can restore by hand.
				leftovers = append(leftovers, fmt.Sprintf("%s (rollback could not restore this file)", cs.target))
				if cs.backupPath != "" {
					leftovers = append(leftovers, fmt.Sprintf("%s (backup kept: the original is preserved here, restore it by hand)", cs.backupPath))
				}
			} else {
				// The original is back in place; the backup is
				// redundant now.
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
				// Never delete a backup whose restore failed; name
				// both paths so the user can restore by hand.
				leftovers = append(leftovers, fmt.Sprintf("%s (rollback could not restore this file)", ar.target))
				if ar.backupPath != "" {
					leftovers = append(leftovers, fmt.Sprintf("%s (backup kept: the original is preserved here, restore it by hand)", ar.backupPath))
				}
			} else {
				// The original is back in place; the backup is
				// redundant now.
				note(ar.backupPath, os.Remove(ar.backupPath))
			}
		} else if ar.backupPath != "" {
			// The replace never completed: the original never moved,
			// and the just-created backup is redundant.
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

// verifyAll re-checks every path this run created plus every replaced
// agent and config target: each must exist, be the kind of file this
// run wrote, and not be a symlink; a replaced target must also still
// hold exactly the content and mode this run wrote. When the run
// wrote the install manifest, the file is re-read and strictly
// re-decoded and its records must equal exactly what the run planned
// to record. This catches a pathological race between planning and
// verification; a failure triggers full rollback. Preserved skills are
// skipped by design — nothing was written for them, so nothing of
// this run exists there to verify.
func (w *writer) verifyAll(ars []*agentWriteState, cs *configWriteState, man *manifestWrite) error {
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
		// The manifest must still decode strictly and hold exactly the
		// records this run planned — anything else raced in and fails
		// the whole run, triggering the rollback above.
		m, raw, err := installmanifest.Load(man.root)
		if err != nil {
			return fmt.Errorf("verification failed: %v", err)
		}
		if m == nil || !bytes.Equal(raw, man.data) || !installmanifest.RecordsEqual(m.Agents, man.want) {
			return fmt.Errorf("verification failed: the install manifest at %s does not hold exactly the records this run wrote", man.path)
		}
	}
	return nil
}

// writeNewFile creates a file exclusively (O_EXCL), writes data, and sets
// the exact mode (chmod, so umask cannot weaken or mask it). On failure
// the partial file is removed.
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

// replaceFileAtomic writes data to a unique temp file next to path and
// renames it into place, preserving mode. Nothing observes a half-written
// config; the original survives any failure before the rename.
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

// manifestWrite is the one manifest mutation an install run plans: the
// exact bytes to store, the exact original bytes and mode for a
// byte-identical rollback, and the parsed records verification
// re-reads and compares. A nil manifestWrite means the run plans no
// manifest change at all.
type manifestWrite struct {
	// root is the harness root the manifest lives under.
	root string
	// path is the manifest file's absolute location.
	path string
	// data is the exact encoded manifest this run stores.
	data []byte
	// want is the record set the stored manifest must decode back to.
	want []installmanifest.AgentRecord
	// prevRaw and prevMode snapshot the existing manifest for the
	// write-time drift recheck and the rollback. existed reports
	// whether planning saw a manifest at all.
	prevRaw  []byte
	prevMode os.FileMode
	existed  bool
}

// manifestState is the write-time state of one executed manifestWrite,
// for rollback.
type manifestState struct {
	path     string
	existed  bool
	original []byte
	mode     os.FileMode
}

// knownFixedAgent reports whether id is one of this installer's fixed
// role IDs — the only agent IDs a manifest under an OpenCode root may
// record.
func knownFixedAgent(id string) bool {
	for _, spec := range fixedRoles {
		if spec.id == id {
			return true
		}
	}
	return false
}

// planInstallManifest decides, read-only, whether the run mutates the
// install manifest under root and what exactly it stores. The rules:
//
//   - A manifest that exists but cannot be read or strictly decoded
//     refuses the run; an unknown manifest is never overwritten.
//   - A manifest recording the wrong harness, an ID outside this
//     installer's fixed roles, or a path other than agents/<id>.md
//     is foreign state and refuses the run the same way.
//   - Records are written for exactly the agents this run writes —
//     AgentCreate and AgentReplace — plus, when the ENTIRE plan is
//     byte-identical no-ops (the exact current composition, proven
//     file by file during planning), a seed record for every agent:
//     each file's bytes are exactly what this kit composes, so the
//     records are attested, not guessed.
//   - Every prior record for an agent this run did not write is
//     preserved verbatim, and the final record set is emitted in the
//     fixed roles' install order. When that set equals what the
//     existing manifest already holds, the run stores nothing.
//
// The returned reason, when non-empty, is a refusal; the returned
// manifestWrite is nil when no manifest write is planned.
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

// writeManifestFile executes one planned manifest write after
// re-checking the slot against what planning saw: a manifest that
// appeared, disappeared, changed bytes, or turned into anything but a
// regular file since planning refuses the run without touching it.
// A fresh manifest is created exclusively; an existing one is replaced
// atomically, keeping its original mode. The manifest is deliberately
// NOT tracked in ownFiles: its lifecycle belongs to the manifest
// rollback state alone, and the run's Written report stays a report of
// harness-facing assets.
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

// Describe renders the plan deterministically: the validated kit, the
// global root, every agent and skill with its target path, the config
// action, and every warning.
func (p *Plan) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "kit:      %s (validated)\n", p.KitRoot)
	fmt.Fprintf(&b, "global:   %s\n", p.GlobalRoot)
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

// relToGlobal renders a path under the global root relative to it, for
// readable plan output; anything outside stays absolute.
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
