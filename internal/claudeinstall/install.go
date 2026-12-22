// Package claudeinstall composes a validated agent kit into Claude
// Code's user-level (global) configuration. It is strictly opt-in and
// user-level-only: it never touches project-level .claude/
// configuration, and it writes only into the Claude Code user root
// (~/.claude) — agents to ~/.claude/agents/<id>.md and skills to
// ~/.claude/skills/<id>/.
//
// Safety model, in order:
//
//   - The kit is re-validated (agentkit/internal/kit) before anything
//     else; an invalid kit installs nothing. The installer composes a
//     FIXED mapping: seven roles (maestro, ranger, designer, builder,
//     scout, researcher, validator) and ten starter skills
//     (context-task, commit-pr, react, python, go, web-research,
//     docs-research, papers-research, project-docs, no-ai-slop). A
//     role that references a skill outside its mapped set fails the
//     install instead of being silently dropped or granted. That
//     mapping is a prerequisite, not a best-effort surface: a kit
//     that cannot compose it is refused outright.
//   - Against EXISTING user-level state the install is BEST EFFORT
//     and may be PARTIAL, by explicit user choice ("install, best
//     effort, do not fail"): a safe, cleanly identified collision is
//     backed up and replaced; an unsafe or ambiguous one is skipped
//     and left untouched, with the reason reported per item. The run
//     reports complete only when all seven agents and all ten skills
//     were written and verified; otherwise it reports PARTIAL /
//     INCOMPLETE with the installed and skipped lists — and still
//     exits 0, per that same user choice.
//   - Agents: Claude Code identifies agents by their frontmatter name
//     and scans ~/.claude/agents recursively, so a same-name
//     definition anywhere in that tree collides with the install
//     exactly like the flat agents/<id>.md target does. A colliding
//     entry that is a regular, readable, cleanly identified file is
//     backed up IN PLACE — renamed to a unique sibling whose suffix is
//     never ".md", so Claude Code's recursive scan never parses the
//     backup as a duplicate definition — and the kit's agent is then
//     written, leaving exactly one definition of the name. An entry
//     whose identity cannot be determined safely (unreadable,
//     malformed, nameless, or a symlink) skips EVERY agent: which of
//     the seven names such an entry defines is unknowable without
//     following or reading it, so no agent name is claimed while any
//     identity is unknown. A mapped name defined at multiple paths is
//     an ambiguous identity, and only that agent is skipped. Skills
//     are unaffected and may still install.
//   - Migration of a previous install: the kit's old researcher (a
//     maestro child) is now the scout, and "researcher" is a new,
//     independent, user-invocable role. A pre-existing
//     agents/researcher.md — or a same-name definition nested
//     anywhere in the agents tree — that is identified WITH
//     CERTAINTY as a researcher file this kit's installer generated
//     (any previous version's or this one's; see the fingerprint
//     commentary at classifyResearcherFile) is migrated in the same
//     run as everything else, through the same replace-with-backup,
//     rollback, and one-live-definition-per-name guarantees: the
//     scout and the global researcher land together, one backup,
//     exactly one live definition of each name. A file that defines
//     the researcher name but is NOT identified with certainty —
//     customized, hand-written, or ambiguous — is never silently
//     replaced and never renamed away: the researcher alone is
//     skipped with a reason naming the file, and the rest of the run
//     proceeds best-effort. The description and role body are
//     kit-sourced and the old kit version is not knowable from here,
//     so recognition pins every installer-composed byte — except the
//     model value, the one field a user may edit in generated output
//     (a reinstall preserves it; it is validated as a safe selection
//     rather than pinned) — and fails closed on anything else,
//     including a missing, malformed, or unsafe model value.
//   - Skills: the starter skills are user-selectable at install time
//     — context-task is mandatory and always selected; see the
//     selection bullet below for how a run resolves its selection.
//     A skill the selection excludes is never copied, overwritten,
//     backed up, or removed: a missing one is simply not created,
//     and an existing skills/<id> it excludes is kept but not
//     enabled until the user selects it. A selected skill's
//     existing directory that is a real, fully inspectable one —
//     every entry inside a real directory or a readable regular
//     file — is backed up WHOLE by renaming it to a unique slot
//     OUTSIDE the skills tree, under
//     ~/.claude/.agentsync-backups/skills/ (a name no Claude Code
//     discovery surface reads: skill discovery scans skills/, agent
//     discovery parses .md files under agents/), extra files
//     included, and a fresh directory is then created; existing
//     skill content is never merged into and never recursively
//     deleted. A symlinked, non-directory, or not-fully-inspectable
//     skills/<id> is skipped and left untouched, and so is a
//     replaceable one when the backup tree's own anchor
//     (~/.claude/.agentsync-backups, or its skills subdirectory) is
//     a symlink or non-directory: nothing is written through it.
//   - Anchors: a symlinked or non-directory Claude Code root
//     (~/.claude) or home directory skips the WHOLE install — zero
//     writes, and nothing below the unsafe anchor is read or
//     traversed, so an unrelated tree behind a symlink is never
//     probed and its file names never reach the output. A symlinked
//     or non-directory agents/ or skills/ directory skips that one
//     category only; the safe category may proceed. These are
//     planning decisions reported as skip reasons, not failures.
//   - ~/.claude/settings.json is never read and never modified, no
//     permission mode is ever configured, and no default agent is ever
//     written (Claude Code documents no default_agent equivalent);
//     agents are invoked explicitly, for example
//     "claude --agent maestro".
//   - Generated agents carry Claude Code's documented frontmatter with
//     model "inherit" — a fresh install never selects a model for the
//     user, and no Claude model is ever enumerated here. The model is
//     also the ONE field a reinstall preserves: an existing agent
//     file at a managed target that defines that same agent's name
//     contributes its valid model selection — "inherit" or a
//     concrete Claude Code model identifier — verbatim to the freshly
//     composed replacement, and every other kit field is refreshed.
//     A file whose model selection is missing, malformed, or unsafe
//     is never guessed past: that agent alone is skipped and the file
//     left untouched, because a fresh compose would silently impose a
//     model configuration on a file whose own selection cannot be
//     read safely. The six children (ranger, designer, builder, scout,
//     researcher, validator) get explicit tools allowlists — availability
//     bounds, not security isolation: sub-agents inherit the parent
//     session's permission rules — and maestro is generated without a
//     tools line, which leaves every tool available; its non-editing
//     discipline stays behavioral, per the approved guardrail policy.
//   - maestro's frontmatter preloads two kit skills through Claude
//     Code's documented skills field — context-task and commit-pr,
//     the task-scoped Git/PR workflow skill — making those
//     explicit, actual grants for maestro, whose commit-pr
//     use stays scoped to the task whose branch, commit, or pull
//     request the user explicitly requests. The researcher, the
//     only child with a preload besides maestro's, preloads exactly
//     its three mapped research skills (web-research, docs-research,
//     papers-research) the same documented way; no other child
//     preloads anything, and the stack skills (react, python, go)
//     are never preloaded for anyone. maestro can still invoke those
//     installed-but-unpreloaded skills through the skill tool it
//     retains, which stays a matter of maestro's own discipline, not
//     a technical bound this installer enforces. Preloads are
//     bounded by the run's resolved starter-skill selection: a
//     preloaded skill the selection excludes is neither preloaded
//     nor granted, and a role whose entire preload list is
//     unselected omits the skills field entirely — a researcher
//     under a selection without the research group preloads nothing.
//   - Starter-skill selection: one selection governs a whole run.
//     Grants and preloads narrow to it, each role body drops the
//     marker blocks its unselected skills own, and skills on disk
//     are copied for selected skills only. An explicit selection
//     (the --skills flag or the interactive prompt) always wins and
//     is recorded under .orchestra/skills-selection.json — a state
//     file separate from the install manifest — inside the same
//     transaction as every other write; without one a previously
//     saved selection applies; with neither, the legacy default
//     selects every starter skill, writes no state, and reproduces
//     the pre-selection output byte for byte. A selection state
//     that exists but cannot be read or validated refuses the run,
//     never silently replaced — and so does an explicit selection
//     under an unsafe anchor (a symlinked or non-directory root or
//     home directory), because nothing below an unsafe anchor is
//     read or written, the selection state included. context-task
//     is mandatory and never deselectable, and the three research
//     skills are one indivisible group — all three or none.
//   - The builder is the one child whose tools line carries Claude
//     Code's skill-invocation tool: an availability bound only, never
//     a grant — no skills field is written for it and nothing is
//     preloaded. The generated boundaries state the honest
//     reachability (any installed skill is invocable through that
//     tool) and bound it behaviorally: the builder invokes a skill
//     only as maestro's reconciled task spec grants it for the task,
//     the writing skill no-ai-slop only when that spec calls the task
//     a writing task and the skill is actually accessible. Every
//     other child keeps no skill-invocation tool at all.
//   - No permission mode is ever configured and "bypassPermissions"
//     is never written. Permission handling follows the session's
//     existing settings: prompts happen only where those settings
//     permit them — no particular prompting behavior is guaranteed,
//     and pre-existing tool restrictions (including ones that can
//     bypass prompts) may change what the generated agents can do.
//   - The neutral role texts are preserved verbatim, and their
//     promises are bounded by this mapping where it cannot honor
//     them; each affected generated file says so in an appended,
//     harness-specific note that explicitly supersedes the role text
//     for this harness: the scout's and the researcher's read-only
//     shell investigation (neither generated agent has a shell tool),
//     every role's Make/Bazel verification instructions — validation
//     runs only through the validator on maestro's request; maestro
//     and builder never run it — and the validator's verification
//     shell, which this install grants as the Bash tool but only as
//     a coarse availability bound: whether a command can run at
//     all, and whether anyone is asked first, follow the session's
//     existing permission rules. The validator states its check
//     list once and runs it without asking, never edits, and never
//     runs destructive or project-listed commands or touches .env.
//     Full production parity with the
//     neutral kit is not claimed. The scout's note is the old
//     researcher's, transferred verbatim; the researcher's note
//     states the same caveats without referring to maestro or to
//     being anyone's child, because the researcher is independent
//     and user-invocable, and adds the paper workflow's own caveat:
//     the Write in its tools line is a coarse availability bound —
//     never per-path or approval enforcement — so the workflow's
//     rules stay behavioral: the draft workflow is pre-approved by
//     the user's standing instruction and the agent asks no
//     additional conversational question for draft accesses,
//     approval before the final write is still requested, and the
//     runtime permission prompts the session's rules raise are
//     obeyed normally — never bypassed, never promised absent —
//     with the agent halting and reporting when it cannot ensure
//     them. The validator's note states its
//     conditional Bash and the validation-reserved-for-the-user
//     rule in the artifact itself.
//   - Existing user agents are scanned recursively (read-only, never
//     following symbolic links) and identified by their frontmatter
//     name, because that is how Claude Code resolves them. Skip
//     messages quote no file content. The scan is conditional on a
//     safe anchor: when the root or its parent is a symlink or
//     non-directory, the scan and every other probe below that
//     anchor are skipped entirely, so an unrelated tree behind a
//     symlink is never read during preflight and its file names
//     never reach the skip reasons.
//   - All files are created exclusively (O_EXCL), and directories are
//     created one level at a time under the user-level root only: a
//     symlinked or non-directory ancestor — the home directory
//     itself included — fails closed whether the root already exists
//     or is created by this run, the root and its parent are
//     re-verified before every mutation, and nothing outside the
//     root is ever created. Backups are renames to unique paths,
//     re-verified against what planning saw immediately before the
//     rename. These are path checks, not an atomic sandbox: the gap
//     between one mutation's check and the next is the irreducible
//     residual, and no race-free guarantee is claimed. On any
//     failure the run returns a nonzero error, rolls back the paths
//     it created itself, AND restores every pre-existing path it
//     renamed away — most recent first; a restore that cannot
//     complete leaves the backup in place and names both paths for
//     manual recovery. Pre-existing content is never recursively
//     deleted: the only mutation it ever suffers is being renamed to
//     a unique backup sibling.
package claudeinstall

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"agentkit/internal/installmanifest"
	"agentkit/internal/kit"
	"agentkit/internal/skillselection"

	"gopkg.in/yaml.v3"
)

const (
	RoleMaestro    = "maestro"
	RoleRanger     = "ranger"
	RoleDesigner   = "designer"
	RoleBuilder    = "builder"
	RoleScout      = "scout"
	RoleResearcher = "researcher"
	RoleValidator  = "validator"
)

const (
	SkillContextTask    = "context-task"
	SkillCommitPR       = "commit-pr"
	SkillReact          = "react"
	SkillPython         = "python"
	SkillGo             = "go"
	SkillWebResearch    = "web-research"
	SkillDocsResearch   = "docs-research"
	SkillPapersResearch = "papers-research"
	SkillProjectDocs    = "project-docs"
	SkillNoAISlop       = "no-ai-slop"
)

// Claude Code tool allowlists emitted in the children's frontmatter
// tools line. The names are Claude Code's documented tool names and
// the lists are availability bounds only — never a claim of security
// isolation: sub-agents inherit the parent session's permission
// rules.
const (
	toolsReadOnly = "Read, Grep, Glob"

	toolsBuilder = "Read, Grep, Glob, Edit, Write, Bash, Skill"

	toolsScout = "Read, Grep, Glob, WebFetch, WebSearch"

	toolsResearcher = "Read, Grep, Glob, WebFetch, WebSearch, Write"

	toolsValidator = "Read, Grep, Glob, Bash"
)

const (
	modelInherit = "inherit"
	// maxModelSelectionLen bounds what may be preserved as a model
	// selection: generous for any real Claude Code model identifier,
	// and a refusal for anything blob-sized. It is a sanity bound,
	// not an enumeration — no list of Claude models is pretended
	// here, and no host internals are consulted to validate one.
	maxModelSelectionLen = 128
)

type roleSpec struct {
	id string

	tools string
	// allowedRoleSkills is the closed set of kit skills the role
	// frontmatter may reference. The mapping must agree with
	// preloadSkills: a role may only reference what this installer is
	// willing to grant it, and a child referencing any skill outside
	// its mapped set fails the install loudly instead of being
	// silently dropped, granted, or misrepresented.
	allowedRoleSkills []string

	preloadSkills []string
}

var fixedRoles = []roleSpec{
	{
		id:                RoleMaestro,
		allowedRoleSkills: []string{SkillContextTask, SkillCommitPR},
		preloadSkills:     []string{SkillContextTask, SkillCommitPR},
	},
	{id: RoleRanger, tools: toolsReadOnly},
	{id: RoleDesigner, tools: toolsReadOnly},
	{id: RoleBuilder, tools: toolsBuilder},
	{id: RoleScout, tools: toolsScout},
	{
		id:                RoleResearcher,
		tools:             toolsResearcher,
		allowedRoleSkills: []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch},
		preloadSkills:     []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch},
	},
	{id: RoleValidator, tools: toolsValidator},
}

var starterSkills = []string{SkillContextTask, SkillCommitPR, SkillReact, SkillPython, SkillGo, SkillWebResearch, SkillDocsResearch, SkillPapersResearch, SkillProjectDocs, SkillNoAISlop}

func GlobalRoot(home string) (string, error) {
	if home == "" {
		return "", errors.New("cannot resolve the user home directory")
	}
	return filepath.Join(home, ".claude"), nil
}

type itemAction int

const (
	itemCreate itemAction = iota

	itemReplace

	itemSkip
)

// Backup is one pre-existing path this run preserves by renaming it to
// a unique backup path before writing over its slot. The rename is
// the backup: original bytes, mode, and (for whole skill trees) extra
// files all survive, and nothing is copied or deleted. Where each kind
// lands is chosen so no Claude Code discovery surface ever reads a
// backup: agent files are renamed to unique SIBLINGS whose names never
// end in ".md" (the recursive agent scan only parses .md files), and
// whole skill trees are renamed OUT of the skills tree, to unique
// slots under the user-level root's .agentsync-backups/skills/
// directory — skill discovery scans skills/ and never sees them.
type Backup struct {
	Original string

	Backup string
}

type AgentPlan struct {
	ID string

	Description string
	// Tools is the frontmatter tools allowlist; empty means the tools
	// line is omitted and every tool stays available per Claude Code's
	// documented frontmatter semantics.
	Tools string

	BehavioralSkills []string

	PreloadSkills []string
	// Model is the frontmatter model value the composed Content
	// carries: Claude Code's documented "inherit" for a fresh
	// install or an unclassified slot file, or — when planning found
	// an existing same-name file at the managed target with a valid
	// selection — that file's preserved model, the only kit field a
	// reinstall ever preserves (every other field is composed fresh
	// from the kit). Describe reports it per agent.
	Model string

	Source string

	Target string

	Content string

	Action itemAction

	Reason string

	Backups []Backup
}

func (a *AgentPlan) Skipped() bool { return a.Action == itemSkip }

type SkillPlan struct {
	ID     string
	Source string
	Target string
	Files  []skillFile

	Selected bool

	Action itemAction

	Reason string

	BackupOriginal string

	BackupPath string
}

func (s *SkillPlan) Skipped() bool { return s.Action == itemSkip }

type Plan struct {
	KitRoot    string
	GlobalRoot string
	Agents     []*AgentPlan
	Skills     []*SkillPlan
	Warnings   []string

	SkillsSelection *skillselection.Selection
}

// Complete reports whether the plan installs every fixed agent and
// every SELECTED starter skill with nothing skipped. A real Run that
// returns without error and a Complete plan wrote and verified all
// seven agents and every selected skill; anything else is explicitly
// PARTIAL / INCOMPLETE. A skill the selection excludes is never an
// incompleteness: it was never going to be written, and an existing
// directory it leaves behind is kept but not enabled, reported per
// item.
func (p *Plan) Complete() bool {
	for _, a := range p.Agents {
		if a.Action == itemSkip {
			return false
		}
	}
	for _, s := range p.Skills {
		if !s.Selected {
			continue
		}
		if s.Action == itemSkip {
			return false
		}
	}
	return true
}

type Result struct {
	DryRun  bool
	Plan    *Plan
	Written []string

	Backups []string
}

type Options struct {
	KitRoot string

	GlobalRoot string

	ProjectDir string

	DryRun bool

	Skills *skillselection.Selection

	Now func() time.Time
	// Hook, when non-nil, is invoked before each write stage with
	// names "agent:<id>", "skill:<id>", "manifest:write",
	// "selection:write", and "verify" — only for items that are not
	// skipped; a skill the selection excludes fires no "skill:<id>"
	// stage at all, because nothing is written for it. The
	// "manifest:write" stage fires only when the run plans a
	// manifest mutation (a fresh manifest or at least one written
	// agent), and "selection:write" only when an explicit selection
	// plans a selection-state change. A non-nil error aborts the run
	// and triggers rollback and restore. It exists so tests can
	// exercise rollback deterministically.
	Hook func(stage string) error
}

type KitInvalidError struct{ Problems []error }

func (e *KitInvalidError) Error() string {
	return fmt.Sprintf("invalid kit: %d problem%s", len(e.Problems), pluralS(len(e.Problems)))
}

type RefusedError struct{ Reasons []string }

func (e *RefusedError) Error() string {
	return fmt.Sprintf("refusing to install: %d reason%s", len(e.Reasons), pluralS(len(e.Reasons)))
}

type composeSource struct {
	role *roleDoc
	spec roleSpec
}

// Run validates the kit, composes the fixed roles and starter skills,
// decides per item what to do with existing user-level Claude Code
// state, and — unless DryRun is set — writes the agents and then the
// skills. The decision per item is best-effort, per the user's chosen
// policy: a safe collision is backed up and replaced; an unsafe or
// ambiguous one is skipped and left untouched with its reason; a
// symlinked or non-directory root or home directory skips the whole
// install without reading anything below the anchor; a symlinked or
// non-directory agents/ or skills/ directory skips that category
// alone. The researcher's slot carries one extra best-effort
// decision, the migration of a previous install: a pre-existing
// researcher file identified with certainty as kit-generated is
// migrated in the same run — backed up and rewritten as the new,
// independent researcher, with the scout created beside it — while
// one that is customized or ambiguous skips the researcher alone,
// with its reason naming the file. One field of existing state is
// preserved through a replace: an existing same-name agent file at a
// managed target with a valid model selection contributes that
// selection verbatim to its freshly composed replacement (the ONLY
// field a reinstall ever preserves), and one whose model selection
// is missing, malformed, or unsafe is skipped, never guessed past.
//
//	The run resolves its starter-skill selection once, read-only
//	and fail-closed: an explicit choice wins and is recorded under
//	.orchestra/skills-selection.json inside the same transaction;
//	without one a saved state applies; with neither, the legacy
//	default selects every starter skill and writes no state,
//	reproducing the pre-selection output byte for byte. Preloads
//	narrow to the selection, each role body drops the marker
//	blocks its unselected skills own, and a skill the selection
//	excludes is never copied — an existing one is kept but not
//	enabled. A selection state that exists but cannot be read or
//	validated refuses the run, and an explicit selection under an
//	unsafe anchor is refused outright, because nothing below an
//	unsafe anchor is read or written, the selection state included.
//
// The fixed mapping itself is not
// best-effort: an invalid kit
// or a kit that cannot compose is refused outright, and so is any
// failure during the writes — which rolls back this run's new paths
// and restores every pre-existing path from its backup. Run never
// reads or writes ~/.claude/settings.json, never configures a
// permission mode, and never writes a default agent.
func Run(opts Options) (*Result, error) {
	if opts.KitRoot == "" {
		return nil, errors.New("claudeinstall: kit root is required")
	}
	if opts.GlobalRoot == "" {
		return nil, errors.New("claudeinstall: global root is required")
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

	// 1.5 Resolve the starter-skill selection, read-only and
	// fail-closed: an explicit choice wins and its write is planned
	// inside the transaction below; without one a saved state
	// applies; with neither, the legacy default selects every
	// starter skill and writes no state, keeping a stateless
	// install byte-identical. Under an unsafe anchor nothing below
	// it may be read, so no saved state can apply there — and an
	// explicit selection, which the run would have to record below
	// that same anchor, is refused outright instead of silently
	// dropped. A state that exists but cannot be read or validated
	// refuses the run, even a dry run.
	sel, selReason := resolveSelection(opts.GlobalRoot, opts.Skills)
	if selReason != "" {
		return nil, &RefusedError{Reasons: []string{selReason}}
	}

	var refused []string
	agents := make([]*AgentPlan, 0, len(fixedRoles))
	composed := make([]composeSource, 0, len(fixedRoles))
	for _, spec := range fixedRoles {
		role, err := loadRole(opts.KitRoot, spec)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		if role.Body, err = skillselection.ComposeBody(role.Body, sel); err != nil {
			refused = append(refused, fmt.Sprintf("%s: %v", role.Path, err))
			continue
		}
		effective := effectiveSpec(spec, sel)
		content, err := agentMarkdown(role, effective, modelInherit)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		agents = append(agents, &AgentPlan{
			ID:               spec.id,
			Description:      role.Description,
			Tools:            spec.tools,
			BehavioralSkills: role.Skills,
			PreloadSkills:    effective.preloadSkills,
			Model:            modelInherit,
			Source:           role.Path,
			Target:           filepath.Join(opts.GlobalRoot, "agents", spec.id+".md"),
			Content:          content,
		})
		composed = append(composed, composeSource{role: role, spec: effective})
	}

	skills := make([]*SkillPlan, 0, len(starterSkills))
	for _, id := range starterSkills {
		files, err := skillFiles(opts.KitRoot, id)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		plan := &SkillPlan{
			ID:     id,
			Source: filepath.Join(opts.KitRoot, "skills", id),
			Target: filepath.Join(opts.GlobalRoot, "skills", id),
			Files:  files,
		}
		if plan.Selected = sel.Has(id); !plan.Selected {
			plan.Action, plan.Reason = itemSkip, "not in this run's selection — nothing is copied; an existing directory is kept but not enabled until selected (agentsync install claude --skills)"
		}
		skills = append(skills, plan)
	}

	if len(refused) > 0 {
		return nil, &RefusedError{Reasons: refused}
	}

	warnings := planGlobalState(opts.GlobalRoot, stamp, agents, skills)

	for i, a := range agents {
		if a.Action != itemReplace || a.Model == modelInherit {
			continue
		}
		content, err := agentMarkdown(composed[i].role, composed[i].spec, a.Model)
		if err != nil {
			return nil, fmt.Errorf("recomposing agent %s around its preserved model: %w", a.ID, err)
		}
		a.Content = content
	}

	// 4.5 The install manifest under .orchestra/ records exactly the
	// agent files this run writes — never skills, never configuration.
	// Claude never records a file it did not actually write in this
	// run: there is no no-op seeding here, a skipped agent's prior
	// record is preserved verbatim, and a run whose every item is
	// skipped writes no manifest at all. A manifest that exists but
	// cannot be read, or records anything this installer does not
	// write, refuses the run outright — the tool's own corrupted
	// bookkeeping is a hard failure, not a best-effort skip — and an
	// unknown manifest is never overwritten. When the records would
	// not change, nothing is written. All of that governs a SAFE
	// anchor only: an unsafe root or parent has already skipped
	// every item without reading anything below the anchor, and the
	// manifest slot is below the anchor — so no manifest is planned
	// there at all, and state behind an unsafe anchor can neither
	// be read nor refuse the run.
	var man *manifestWrite
	var manReason string
	if anchorReason(opts.GlobalRoot) == "" {
		man, manReason = planInstallManifest(opts.GlobalRoot, agents)
	}
	if manReason != "" {
		return nil, &RefusedError{Reasons: []string{manReason}}
	}

	var selw *selectionWrite
	if opts.Skills != nil && anchorReason(opts.GlobalRoot) == "" {
		var selReason string
		if selw, selReason = planSelectionState(opts.GlobalRoot, sel); selReason != "" {
			return nil, &RefusedError{Reasons: []string{selReason}}
		}
	}

	warnings = append(warnings, projectOverrideWarnings(opts.ProjectDir)...)

	plan := &Plan{
		KitRoot:         opts.KitRoot,
		GlobalRoot:      opts.GlobalRoot,
		Agents:          agents,
		Skills:          skills,
		Warnings:        warnings,
		SkillsSelection: &sel,
	}
	if opts.DryRun {
		return &Result{DryRun: true, Plan: plan}, nil
	}

	anyWrite := false
	for _, a := range plan.Agents {
		if !a.Skipped() {
			anyWrite = true
			break
		}
	}
	if !anyWrite {
		for _, s := range plan.Skills {
			if s.Selected && !s.Skipped() {
				anyWrite = true
				break
			}
		}
	}
	if !anyWrite {
		return &Result{Plan: plan}, nil
	}

	w := &writer{opts: opts, stamp: stamp}
	written, backups, err := w.writeAll(plan, man, selw)
	if err != nil {
		return nil, err
	}
	return &Result{Plan: plan, Written: written, Backups: backups}, nil
}

func planGlobalState(root, stamp string, agents []*AgentPlan, skills []*SkillPlan) (warnings []string) {
	if reason := anchorReason(root); reason != "" {
		skipAllAgents(agents, reason)
		skipAllSkills(skills, reason)
		return nil
	}

	agentsDir := filepath.Join(root, "agents")
	if reason := categoryReason(agentsDir, "user agents"); reason != "" {
		skipAllAgents(agents, reason)
	} else {
		planAgentsCategory(agentsDir, stamp, agents)
	}

	skillsDir := filepath.Join(root, "skills")
	if reason := categoryReason(skillsDir, "user skills"); reason != "" {
		skipAllSkills(skills, reason)
	} else {
		planSkillsCategory(root, skillsDir, stamp, skills)
	}

	settingsPath := filepath.Join(root, "settings.json")
	if pathExists(settingsPath) {
		warnings = append(warnings, fmt.Sprintf("an existing %s is never read and never modified by this installer; its permission rules, hooks, and MCP servers apply to Claude Code sessions and sub-agents and may override or extend this install — review it before relying on this install", settingsPath))
	}
	if pluginsDir := filepath.Join(root, "plugins"); pathExists(pluginsDir) {
		warnings = append(warnings, fmt.Sprintf("a plugins directory exists at %s; plugin-provided agents, skills, and MCP servers may add to or override this install's behavior — it is never modified by this installer; review it before relying on this install", pluginsDir))
	}
	return warnings
}

func anchorReason(root string) string {
	if info, err := os.Lstat(root); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Sprintf("Claude Code user configuration root %s is a symbolic link; the whole install is skipped — nothing below it was read or written; resolve it to the real directory and rerun", root)
		}
		if !info.IsDir() {
			return fmt.Sprintf("Claude Code user configuration root %s exists and is not a directory; the whole install is skipped — nothing below it was read or written", root)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Sprintf("Claude Code user configuration root %s cannot be inspected: %v; the whole install is skipped", root, err)
	}
	parent := filepath.Dir(root)
	if pinfo, perr := os.Lstat(parent); perr == nil {
		if pinfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Sprintf("the parent of the Claude Code user configuration root, %s, is a symbolic link; the whole install is skipped — nothing below it was read or written; resolve it to the real directory and rerun", parent)
		}
		if !pinfo.IsDir() {
			return fmt.Sprintf("the parent of the Claude Code user configuration root, %s, exists and is not a directory; the whole install is skipped — nothing below it was read or written", parent)
		}
	} else if os.IsNotExist(perr) {
		return fmt.Sprintf("the parent of the Claude Code user configuration root, %s, does not exist; the whole install is skipped", parent)
	} else {
		return fmt.Sprintf("the parent of the Claude Code user configuration root, %s, cannot be inspected: %v; the whole install is skipped", parent, perr)
	}
	return ""
}

func categoryReason(dir, label string) string {
	if info, err := os.Lstat(dir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Sprintf("%s directory %s is a symbolic link; this category is skipped — nothing through it was read or written; resolve it to the real directory and rerun", label, dir)
		}
		if !info.IsDir() {
			return fmt.Sprintf("%s directory %s exists and is not a directory; this category is skipped — it is left untouched", label, dir)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Sprintf("%s directory %s cannot be inspected: %v; this category is skipped — it is left untouched", label, dir, err)
	}
	return ""
}

func skipAllAgents(agents []*AgentPlan, reason string) {
	for _, a := range agents {
		a.Action, a.Reason = itemSkip, reason
	}
}

func skipAllSkills(skills []*SkillPlan, reason string) {
	for _, s := range skills {
		if !s.Selected {
			continue
		}
		s.Action, s.Reason = itemSkip, reason
	}
}

// planAgentsCategory decides each agent against the recursively
// scanned agents directory. Claude Code identifies agents by their
// frontmatter name and scans ~/.claude/agents recursively, so the
// scan — read-only, never following symlinks — is the collision
// authority: with no problems, every .md under the directory is a
// readable, regular, cleanly identified file with a unique name, which
// makes both the flat managed target and any nested same-name
// definition safe to back up and replace. Any problem (an unreadable,
// malformed, nameless, or symlinked entry, or an unscannable path)
// leaves that entry's identity unknowable, and an unknowable entry
// could define any of the seven mapped names — so every agent is
// skipped and none of the tree is touched. A mapped name defined at
// multiple paths is knowable but ambiguous, and only that agent is
// skipped.
//
// The researcher is the one name whose semantics changed between
// installs of this kit: a previous install generated the OLD
// researcher — now the scout — at the same target, so a pre-existing
// file defining the researcher name is classified before any claim is
// made. One identified WITH CERTAINTY as kit-generated — a legacy
// researcher, an earlier version's current shape, or this
// installer's own current output (see classifyResearcherFile) —
// stays on the ordinary replace path:
// the migration IS a replace with backup, its rollback is the
// writer's, and the scout and the global researcher land in the same
// run. One that defines the name but is NOT identified with certainty
// — customized, hand-written, or ambiguous — is never silently
// replaced and never renamed away: the researcher alone is skipped
// with a reason naming the file, the file stays live and untouched,
// and the rest of the run proceeds best-effort. The same certainty
// requirement applies to a same-name researcher definition nested
// anywhere else in the tree: writing the new researcher beside an
// unrecognized one would leave two live definitions of the name.
//
// The file at an agent's own managed target that defines that same
// agent's name is also the one file whose MODEL selection survives
// the replace: a valid selection — Claude Code's documented
// "inherit" or a concrete model identifier — is recorded on the plan
// and preserved verbatim into the freshly composed replacement, the
// only kit field a reinstall ever preserves, while every other field
// is refreshed from the kit. A missing, malformed, or unsafe model
// value is never guessed past — that agent alone is skipped and the
// file left untouched, because a fresh compose would silently impose
// a model configuration on a file whose own selection cannot be read
// safely. A target file defining a DIFFERENT name is not that
// agent's definition and keeps the plain replace-whatever-identity
// policy.
//
// One existing file can matter to two agents at once: the file at
// one agent's managed target may carry a DIFFERENT mapped name — a
// definition of maestro sitting at agents/ranger.md. Such a file is
// renamed exactly once, by the agent whose target it occupies, and
// the name-claiming agent's backup claim on it is dropped: the old
// definition of its name disappears into the path owner's own
// backup, so the run still leaves exactly one live definition of
// each name. When the path owner is itself skipped, the file stays
// live, so the name-claiming agent is skipped too — writing it
// would leave two live definitions of the name — with a reason
// naming the file and the path owner. A gated-out researcher or a
// model-refused agent is a skipped path owner like any other.
func planAgentsCategory(agentsDir, stamp string, agents []*AgentPlan) {
	scan := scanAgentsDir(agentsDir)
	if len(scan.problems) > 0 {
		reason := fmt.Sprintf("the existing user agents cannot be inspected safely, so no agent name is claimed and every agent is skipped; the entries are left untouched (skills may still install): %s", strings.Join(scan.problems, "; "))
		skipAllAgents(agents, reason)
		return
	}
	// Pre-pass, before any claim is made: each agent's managed
	// target, the agent that owns each target path, and whether that
	// agent is still free to replace what sits there. willReplace is
	// the ownership rule — only the agent whose target a file
	// occupies ever renames it — and it must be settled up front,
	// because one file can be the replaceable target of one agent
	// and the nested same-name definition of another. Two decisions
	// gate this pass. The researcher's slot is the one a previous
	// install of this kit wrote with different semantics: a
	// pre-existing regular file there that defines the researcher
	// name is classified before any claim is made — kit-generated
	// output stays replaceable (that recognition IS the migration),
	// and a file not identified with certainty blocks the agent
	// instead of being silently replaced (gateReason; willReplace
	// stays false, so no other agent claims that file either). And
	// the file at any agent's own target that defines that same
	// agent's name is the one whose model selection must survive the
	// replace: a valid selection is recorded on the plan for the
	// re-compose (the ONLY kit field a reinstall preserves), and a
	// missing, malformed, or unsafe one blocks the agent — its model
	// is never guessed, so the file is never silently replaced.
	exact := make(map[string]string, len(agents))
	owner := make(map[string]string, len(agents))
	willReplace := make(map[string]bool, len(agents))
	gateReason := make(map[string]string, len(agents))
	for _, a := range agents {
		path := filepath.Join(agentsDir, a.ID+".md")
		exact[a.ID] = path
		owner[path] = a.ID
		if _, dup := scan.dups[a.ID]; dup {
			continue
		}
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			if a.ID == RoleResearcher && classifyResearcherFile(path) == researcherCustom {
				gateReason[a.ID] = fmt.Sprintf("%s defines the name %q but is not identified with certainty as a researcher file this kit's installer generated — it matches neither the previous install's composed researcher nor this installer's own output, so it is left untouched instead of being silently replaced: rename or remove it and rerun to install the global researcher; every other item still installs best-effort", path, RoleResearcher)
				continue
			}

			if scan.byName[a.ID] == path {
				model, problem := agentModel(path)
				if problem != "" {
					gateReason[a.ID] = fmt.Sprintf("%s defines the name %q, but %s; its model selection cannot be determined safely, so it is left untouched instead of being silently replaced — the model is never guessed, and a fresh compose would impose a model the file never carried. Set the documented model field (\"inherit\" or a concrete Claude Code model identifier) and rerun, or rename or remove the file and rerun to install this agent fresh with model \"inherit\"; every other item still installs best-effort", path, a.ID, problem)
					continue
				}
				a.Model = model
			}
			willReplace[a.ID] = true
		}
	}
	for _, a := range agents {
		if paths, dup := scan.dups[a.ID]; dup {
			a.Action, a.Reason = itemSkip, fmt.Sprintf("agent name %q is defined at multiple paths under the agents directory (%s); the identity is ambiguous, so this agent is not claimed and those files are left untouched", a.ID, strings.Join(paths, ", "))
			continue
		}
		if reason := gateReason[a.ID]; reason != "" {

			a.Action, a.Reason = itemSkip, reason
			continue
		}
		var backups []Backup
		if willReplace[a.ID] {
			backups = append(backups, Backup{Original: exact[a.ID], Backup: uniqueBackupPath(exact[a.ID], stamp)})
		} else if info, err := os.Lstat(exact[a.ID]); err == nil && !info.Mode().IsRegular() {

			a.Action, a.Reason = itemSkip, fmt.Sprintf("%s exists and is not a regular file; it is left untouched and this agent is not written over it", exact[a.ID])
			continue
		}
		if nested, ok := scan.byName[a.ID]; ok && nested != exact[a.ID] {
			if other, cross := owner[nested]; cross && other != a.ID {
				if !willReplace[other] {
					a.Action, a.Reason = itemSkip, fmt.Sprintf("%s defines name %q but is the managed target file of %q, which this run leaves untouched; writing this agent would leave two live definitions of the name, so it is left untouched too", nested, a.ID, other)
					continue
				}

			} else if a.ID == RoleResearcher && classifyResearcherFile(nested) != researcherKitGenerated {

				a.Action, a.Reason = itemSkip, fmt.Sprintf("%s defines the name %q but is not identified with certainty as a researcher file this kit's installer generated, so it is left untouched and the researcher is not written — writing it would leave two live definitions of the name; rename or remove that file and rerun to install the global researcher", nested, RoleResearcher)
				continue
			} else {
				backups = append(backups, Backup{Original: nested, Backup: uniqueBackupPath(nested, stamp)})
			}
		}
		if len(backups) > 0 {
			a.Action, a.Backups = itemReplace, backups
		} else {
			a.Action = itemCreate
		}
	}
}

func planSkillsCategory(root, skillsDir, stamp string, skills []*SkillPlan) {
	backupSkillsDir := filepath.Join(root, ".agentsync-backups", "skills")
	backupUnsafe := ""
	for _, anchor := range []string{filepath.Join(root, ".agentsync-backups"), backupSkillsDir} {
		if info, err := os.Lstat(anchor); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				backupUnsafe = fmt.Sprintf("%s is a symbolic link; the existing skill tree cannot be preserved through it, so it is left untouched — resolve it to the real directory, or remove it, and rerun", anchor)
				break
			}
			if !info.IsDir() {
				backupUnsafe = fmt.Sprintf("%s exists and is not a directory; the existing skill tree cannot be preserved under it, so it is left untouched", anchor)
				break
			}
		} else if !os.IsNotExist(err) {
			backupUnsafe = fmt.Sprintf("%s cannot be inspected: %v; the existing skill tree is left untouched", anchor, err)
			break
		}
	}
	for _, s := range skills {
		target := filepath.Join(skillsDir, s.ID)
		if !s.Selected {

			if pathExists(target) {
				s.Reason = fmt.Sprintf("%s exists but is not in this run's selection — it is kept but not enabled: nothing is copied, overwritten, backed up, or removed; select it to enable it (agentsync install claude --skills)", target)
			}
			continue
		}
		if !pathExists(target) {
			s.Action = itemCreate
			continue
		}
		info, err := os.Lstat(target)
		if err != nil {
			s.Action, s.Reason = itemSkip, fmt.Sprintf("%s cannot be inspected: %v; it is left untouched", target, err)
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			s.Action, s.Reason = itemSkip, fmt.Sprintf("%s is a symbolic link; it is left untouched and this skill is not written through it", target)
			continue
		}
		if !info.IsDir() {
			s.Action, s.Reason = itemSkip, fmt.Sprintf("%s exists and is not a directory; it is left untouched", target)
			continue
		}
		if problem := inspectSkillTree(target); problem != "" {
			s.Action, s.Reason = itemSkip, fmt.Sprintf("%s %s; the whole existing directory is left untouched", target, problem)
			continue
		}
		if backupUnsafe != "" {
			s.Action, s.Reason = itemSkip, fmt.Sprintf("%s is a real inspectable directory, but %s", target, backupUnsafe)
			continue
		}
		s.Action = itemReplace
		s.BackupOriginal = target
		s.BackupPath = uniqueBackupPath(filepath.Join(backupSkillsDir, s.ID), stamp)
	}
}

// inspectSkillTree walks an existing skill directory read-only and
// reports "" only when every entry is a real directory or a readable
// regular file — the condition for renaming the whole tree to a
// backup: nothing inside is a symlink (nothing could be written
// through or lost behind one), nothing is non-regular, and nothing is
// unreadable. Any problem is reported as a path and a reason, never as
// file content.
func inspectSkillTree(dir string) string {
	var problem string
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			problem = fmt.Sprintf("cannot be inspected: %v", err)
			return filepath.SkipAll
		}
		if path == dir {
			return nil
		}
		info, ierr := entry.Info()
		if ierr != nil {
			problem = fmt.Sprintf("cannot be inspected: %v", ierr)
			return filepath.SkipAll
		}
		if info.Mode()&os.ModeSymlink != 0 {
			problem = fmt.Sprintf("contains the symbolic link %s", path)
			return filepath.SkipAll
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			problem = fmt.Sprintf("contains the non-regular entry %s", path)
			return filepath.SkipAll
		}
		if rerr := readableFile(path); rerr != nil {
			problem = fmt.Sprintf("contains the unreadable file %s", path)
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil && problem == "" {
		problem = fmt.Sprintf("cannot be scanned: %v", err)
	}
	return problem
}

func readableFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return f.Close()
}

func uniqueBackupPath(path, stamp string) string {
	for attempt := 1; attempt <= 999; attempt++ {
		candidate := backupName(path, stamp, attempt)
		if !pathExists(candidate) {
			return candidate
		}
	}

	return backupName(path, stamp, 999)
}

func backupName(path, stamp string, attempt int) string {
	return fmt.Sprintf("%s.agentsync.backup.%s.%d", path, stamp, attempt)
}

func projectOverrideWarnings(projectDir string) []string {
	if projectDir == "" {
		return nil
	}
	var warnings []string

	claudeDir := filepath.Join(projectDir, ".claude")
	if cinfo, cerr := os.Lstat(claudeDir); cerr == nil {
		if cinfo.Mode()&os.ModeSymlink != 0 || !cinfo.IsDir() {
			warnings = append(warnings, fmt.Sprintf("project .claude directory %s is a symbolic link or not a directory and was not inspected — reading below it would resolve it and read an unrelated tree; any project agents or settings behind it still take precedence for sessions in that project and are never modified by this installer", claudeDir))
		} else {
			agentsDir := filepath.Join(claudeDir, "agents")
			if info, err := os.Lstat(agentsDir); err == nil {
				if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
					warnings = append(warnings, fmt.Sprintf("project agents directory %s is a symbolic link or not a directory and was not scanned; a same-name project agent may exist undetected behind it and would take precedence — it is never modified by this installer", agentsDir))
				} else {
					scan := scanAgentsDir(agentsDir)
					for _, spec := range fixedRoles {
						if path, ok := scan.byName[spec.id]; ok {
							warnings = append(warnings, fmt.Sprintf("project agent %q exists at %s and takes precedence over the user-level %q agent for sessions started in that project (Claude Code resolves project agents above user agents, scanning recursively by frontmatter name) — it is never modified by this installer", spec.id, path, spec.id))
						}
						if paths, dup := scan.dups[spec.id]; dup {
							warnings = append(warnings, fmt.Sprintf("project agent %q is defined at multiple paths under %s (%s), an ambiguous identity that still takes precedence over the user-level %q agent for sessions started in that project — none of those files are ever modified by this installer", spec.id, agentsDir, strings.Join(paths, ", "), spec.id))
						}
					}
					for _, problem := range scan.problems {
						warnings = append(warnings, fmt.Sprintf("%s — this entry could not be inspected safely, so a same-name project agent may exist undetected and would take precedence; it is never modified by this installer", problem))
					}
				}
			}
			for _, name := range []string{"settings.json", "settings.local.json"} {
				path := filepath.Join(claudeDir, name)
				if pathExists(path) {
					warnings = append(warnings, fmt.Sprintf("project settings %s exist and apply to sessions in that project; they take precedence over user-level configuration and are never modified by this installer", path))
				}
			}
		}
	}

	warnings = append(warnings, fmt.Sprintf("only %s was checked, read-only: project .claude configuration elsewhere (parent directories, other projects), the --agents flag, and managed policy can define same-name agents or settings that take precedence over this install and are not detectable from here; none of it is ever modified by this installer", projectDir))
	return warnings
}

type agentsScanResult struct {
	byName map[string]string

	dups map[string][]string
	// problems are entries whose identity could not be determined
	// safely: unreadable files, malformed or nameless frontmatter, or
	// symbolic links (files or directories) that were not followed.
	// Every message quotes no file content, only paths and reasons.
	problems []string
}

func scanAgentsDir(dir string) *agentsScanResult {
	res := &agentsScanResult{byName: make(map[string]string)}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == dir {

				return nil
			}
			res.problems = append(res.problems, fmt.Sprintf("%s: cannot be scanned: %v", path, err))
			return nil
		}
		if path == dir {
			return nil
		}
		info, ierr := entry.Info()
		if ierr != nil {
			res.problems = append(res.problems, fmt.Sprintf("%s: cannot be inspected: %v", path, ierr))
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {

			res.problems = append(res.problems, fmt.Sprintf("%s is a symbolic link; not followed, so any agent defined through it is unknown", path))
			return nil
		}
		if info.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil
		}
		name, nerr := agentName(path)
		if nerr != nil {
			res.problems = append(res.problems, nerr.Error())
			return nil
		}
		if prev, ok := res.byName[name]; ok {

			if res.dups == nil {
				res.dups = make(map[string][]string)
			}
			if _, known := res.dups[name]; !known {
				res.dups[name] = []string{prev}
			}
			res.dups[name] = append(res.dups[name], path)
			return nil
		}
		res.byName[name] = path
		return nil
	})
	if err != nil {
		res.problems = append(res.problems, fmt.Sprintf("scanning %s: %v", dir, err))
	}
	return res
}

// agentName extracts the identity of an existing Claude Code agent
// definition: the name field of its YAML frontmatter. Parsing is
// lenient about unknown fields (identity does not depend on them) but
// strict about the essentials, and every failure mode is reported as
// an ambiguity rather than guessed past. Error text deliberately
// carries no document content: YAML failures can quote the file in
// their messages, and a refusal must never quote an existing
// configuration file.
//
// The frontmatter is decoded into a document node and the mapping is
// read directly. The previous shape — a struct with a *yaml.Node
// name field — never worked: yaml.v3 cannot populate a Node-typed
// field from a scalar, so Unmarshal returned a type error even for a
// valid string name and every readable, well-formed agent file read
// as ambiguous. Reading the parsed mapping directly keeps the
// intended strictness — a plain or quoted string scalar, nothing
// else — and adds a check the struct decode never had: a duplicated
// name field is refused here as an ambiguous identity. Unknown fields
// stay ignored, duplicated or not, and a name defined only through a
// merge key or an alias is not resolved, so it reads as no usable
// name and fails closed rather than guessed past.
func agentName(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%s: unreadable: %v", path, err)
	}
	front, _, err := splitFrontmatter(string(data))
	if err != nil {
		return "", fmt.Errorf("%s: %v", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(front), &doc); err != nil {
		return "", fmt.Errorf("%s: invalid frontmatter YAML; the entry's identity cannot be determined safely", path)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return "", fmt.Errorf("%s: invalid frontmatter YAML; the entry's identity cannot be determined safely", path)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return "", fmt.Errorf("%s: frontmatter has no usable string name; agent identity is ambiguous", path)
	}
	var name *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if key := root.Content[i]; key.Kind == yaml.ScalarNode && key.Value == "name" {
			if name != nil {
				return "", fmt.Errorf("%s: frontmatter defines the name field more than once; agent identity is ambiguous", path)
			}
			name = root.Content[i+1]
		}
	}
	if name == nil || name.Kind != yaml.ScalarNode || name.ShortTag() != "!!str" || strings.TrimSpace(name.Value) == "" {
		return "", fmt.Errorf("%s: frontmatter has no usable string name; agent identity is ambiguous", path)
	}
	return name.Value, nil
}

func agentModel(path string) (model, problem string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Sprintf("it cannot be read: %v", err)
	}
	front, _, err := splitFrontmatter(string(data))
	if err != nil {
		return "", fmt.Sprintf("its frontmatter cannot be parsed: %v", err)
	}
	return frontmatterModelSelection(front)
}

func frontmatterModelSelection(front string) (model, problem string) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(front), &doc); err != nil {
		return "", "its frontmatter does not parse as YAML"
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return "", "its frontmatter does not parse as YAML"
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return "", "its frontmatter is not a mapping"
	}
	var modelNode *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if key := root.Content[i]; key.Kind == yaml.ScalarNode && key.Value == "model" {
			if modelNode != nil {
				return "", "its frontmatter defines the model field more than once"
			}
			modelNode = root.Content[i+1]
		}
	}
	if modelNode == nil {
		return "", "its frontmatter defines no model field"
	}
	if modelNode.Kind != yaml.ScalarNode || modelNode.ShortTag() != "!!str" {
		return "", "its frontmatter model field is not a plain string scalar"
	}
	if problem := modelSelectionProblem(modelNode.Value); problem != "" {
		return "", problem
	}
	return modelNode.Value, ""
}

func modelSelectionProblem(value string) string {
	if value == "" {
		return "its frontmatter model value is empty"
	}
	if len(value) > maxModelSelectionLen {
		return "its frontmatter model value is too long to be a model identifier"
	}
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "its frontmatter model value is not a single-line identifier (it contains whitespace or a control character)"
		}
	}
	return ""
}

// writer tracks every path it creates and every pre-existing path it
// renames to a backup, so a failed run can unwind to the state it
// found: its own new paths are removed, and every renamed original is
// restored from its backup.
type writer struct {
	opts Options

	stamp string

	ownFiles []string

	ownDirs []string

	reservedSlots []string

	takenBackups []Backup
}

func (w *writer) writeAll(plan *Plan, man *manifestWrite, selw *selectionWrite) (written []string, backups []string, err error) {
	var mst *manifestState
	var sst *selectionState
	defer func() {
		if err == nil {
			return
		}
		err = w.rollbackAndRestore(err, mst, sst)
	}()

	if err = w.checkRoot(); err != nil {
		return nil, nil, err
	}

	for _, agent := range plan.Agents {
		if agent.Action == itemSkip {
			continue
		}
		if err = w.hook("agent:" + agent.ID); err != nil {
			return nil, nil, err
		}
		if err = w.backupFiles(agent.Backups); err != nil {
			return nil, nil, err
		}
		if err = w.createFile(agent.Target, []byte(agent.Content), 0o644); err != nil {
			return nil, nil, err
		}
	}
	for _, skill := range plan.Skills {
		if skill.Action == itemSkip || !skill.Selected {

			continue
		}
		if err = w.hook("skill:" + skill.ID); err != nil {
			return nil, nil, err
		}
		if skill.Action == itemReplace {
			if err = w.backupDir(skill); err != nil {
				return nil, nil, err
			}
		}
		for _, file := range skill.Files {
			if err = w.copySkillFile(skill, file); err != nil {
				return nil, nil, err
			}
		}
	}

	if man != nil {
		if err = w.hook("manifest:write"); err != nil {
			return nil, nil, err
		}
		if mst, err = w.writeManifestFile(man); err != nil {
			return nil, nil, err
		}
	}
	// The selection state follows the manifest inside the same
	// transaction: an explicit selection is recorded only after every
	// harness-facing asset exists, and its own failure rolls the
	// whole run back with it.
	if selw != nil {
		if err = w.hook("selection:write"); err != nil {
			return nil, nil, err
		}
		if sst, err = w.writeSelectionFile(selw); err != nil {
			return nil, nil, err
		}
	}
	if err = w.hook("verify"); err != nil {
		return nil, nil, err
	}
	if err = w.verifyAll(man, selw); err != nil {
		return nil, nil, err
	}
	written = make([]string, 0, len(w.ownFiles))
	written = append(written, w.ownFiles...)
	backups = make([]string, 0, len(w.takenBackups))
	for _, b := range w.takenBackups {
		backups = append(backups, b.Backup)
	}
	return written, backups, nil
}

func (w *writer) backupFiles(backups []Backup) error {
	for _, b := range backups {

		if err := w.renameToBackup(b.Original, b.Backup, b.Original, false); err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) backupDir(skill *SkillPlan) error {
	base := filepath.Join(w.opts.GlobalRoot, ".agentsync-backups", "skills", skill.ID)
	return w.renameToBackup(skill.BackupOriginal, skill.BackupPath, base, true)
}

// renameToBackup renames one pre-existing path (a regular file for
// agents, a real directory for skills) to its planned unique backup
// slot, re-verified against what planning saw. The two kinds claim
// their slot differently, each the no-overwrite strategy its rename
// semantics allow:
//
//   - A FILE rename silently replaces an existing file, so the slot
//     is claimed first with an exclusively-created empty placeholder
//     (O_CREATE|O_EXCL) and the rename then replaces only this run's
//     own known-empty file — never something that appeared since
//     planning. A placeholder the rename never reached is removed by
//     the unwind as this run's own.
//   - A DIRECTORY rename can never overwrite content — rename(2)
//     onto an existing path fails unless it is an empty directory —
//     so no placeholder is needed or used: each candidate is verified
//     free immediately before the rename, and the rename itself is
//     the atomic claim.
//
// In both cases a slot taken since planning, or by a concurrent
// writer in the check-to-rename gap, costs the next numbered
// candidate instead of ever being overwritten — in the directory
// gap, a platform that replaces empty directories could clobber
// only the empty directory itself, never content. The rename
// preserves bytes, mode, and name. No race-free guarantee is
// claimed: the gap is the same irreducible TOCTOU residual as
// everywhere else in this installer.
func (w *writer) renameToBackup(original, planned, base string, wantDir bool) error {
	if err := w.checkAnchorAt(original); err != nil {
		return err
	}
	info, err := os.Lstat(original)
	if err != nil {
		return fmt.Errorf("backing up %s: %v — it changed or vanished since planning; refusing and rolling back", original, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("backing up %s: it changed since planning into a symbolic link; refusing to touch it and rolling back", original)
	}
	if wantDir {
		if !info.IsDir() {
			return fmt.Errorf("backing up %s: it changed since planning into a non-directory; refusing to touch it and rolling back", original)
		}
		if err := w.ensureDir(filepath.Dir(planned)); err != nil {
			return fmt.Errorf("preparing the backup tree for %s: %v", original, err)
		}
		return w.renameDirToBackup(original, planned, base)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("backing up %s: it changed since planning into a non-regular entry; refusing to touch it and rolling back", original)
	}
	slot, cerr := w.claimFileSlot(planned, base)
	if cerr != nil {
		return cerr
	}
	if err := os.Rename(original, slot); err != nil {
		w.unreserve(slot)
		return fmt.Errorf("backing up %s up to %s: %v", original, slot, err)
	}

	w.untrackReserved(slot)
	w.takenBackups = append(w.takenBackups, Backup{Original: original, Backup: slot})
	return nil
}

func (w *writer) renameDirToBackup(original, planned, base string) error {
	for n := 1; ; n++ {
		if n > 999 {
			return fmt.Errorf("backing up %s: no free backup slot under %s after 999 attempts; refusing and rolling back", original, filepath.Dir(base))
		}
		slot := planned
		if n > 1 {
			slot = backupName(base, w.stamp, n)
		}
		if pathExists(slot) {
			continue
		}
		if err := os.Rename(original, slot); err != nil {
			if pathExists(slot) {
				continue
			}
			return fmt.Errorf("backing up %s up to %s: %v", original, slot, err)
		}
		w.takenBackups = append(w.takenBackups, Backup{Original: original, Backup: slot})
		return nil
	}
}

func (w *writer) claimFileSlot(planned, base string) (string, error) {
	for n := 1; ; n++ {
		if n > 999 {
			return "", fmt.Errorf("backing up %s: no free backup slot under %s after 999 attempts; refusing and rolling back", base, filepath.Dir(base))
		}
		slot := planned
		if n > 1 {
			slot = backupName(base, w.stamp, n)
		}
		f, err := os.OpenFile(slot, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			err = f.Close()
		}
		if err == nil {
			w.reservedSlots = append(w.reservedSlots, slot)
			return slot, nil
		}
		if !os.IsExist(err) {
			return "", fmt.Errorf("claiming the backup slot %s: %v", slot, err)
		}

	}
}

func (w *writer) untrackReserved(slot string) {
	for i, s := range w.reservedSlots {
		if s == slot {
			w.reservedSlots = append(w.reservedSlots[:i], w.reservedSlots[i+1:]...)
			return
		}
	}
}

func (w *writer) unreserve(slot string) {
	if err := os.Remove(slot); err != nil && !os.IsNotExist(err) {
		return
	}
	w.untrackReserved(slot)
}

func (w *writer) checkAnchorAt(path string) error {
	dir := filepath.Dir(path)
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("cannot inspect %s: %v", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link; refusing to touch %s through it", dir, path)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s exists and is not a directory; refusing to touch %s under it", dir, path)
	}
	return w.checkRoot()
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

func (w *writer) ensureParent(path string) error {
	dir := filepath.Dir(path)
	info, err := os.Lstat(dir)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link; refusing to write through it", dir)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s exists and is not a directory", dir)
		}
		// The immediate parent is real, but planning happened
		// earlier: re-verify the root and its parent before writing
		// through them.
		return w.checkRoot()
	}
	if !os.IsNotExist(err) {
		return err
	}
	return w.ensureDir(dir)
}

func (w *writer) checkRoot() error {
	parent := filepath.Dir(w.opts.GlobalRoot)
	pinfo, perr := os.Lstat(parent)
	if perr != nil {
		return fmt.Errorf("cannot inspect %s: %v", parent, perr)
	}
	if pinfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link; refusing to write through it", parent)
	}
	if !pinfo.IsDir() {
		return fmt.Errorf("%s exists and is not a directory; refusing to write under it", parent)
	}
	info, err := os.Lstat(w.opts.GlobalRoot)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link; refusing to write through it", w.opts.GlobalRoot)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s exists and is not a directory", w.opts.GlobalRoot)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (w *writer) ensureDir(dir string) error {
	root := w.opts.GlobalRoot
	if dir != root && !strings.HasPrefix(dir, root+string(filepath.Separator)) {
		return fmt.Errorf("refusing to create %s: it is outside the user-level root %s", dir, root)
	}

	var missing []string
	cur := dir
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s is a symbolic link; refusing to write through it", cur)
			}
			if !info.IsDir() {
				return fmt.Errorf("%s exists and is not a directory", cur)
			}
			break
		}
		if !os.IsNotExist(err) {
			return err
		}
		missing = append(missing, cur)
		if cur == root {

			anchor := filepath.Dir(cur)
			ainfo, aerr := os.Lstat(anchor)
			if aerr != nil {
				return fmt.Errorf("cannot inspect %s: %v", anchor, aerr)
			}
			if ainfo.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s is a symbolic link; refusing to create %s under it", anchor, cur)
			}
			if !ainfo.IsDir() {
				return fmt.Errorf("%s exists and is not a directory; refusing to create %s under it", anchor, cur)
			}
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return fmt.Errorf("resolving %s: reached the filesystem root outside the user-level root", dir)
		}
		cur = parent
	}

	for i := len(missing) - 1; i >= 0; i-- {
		d := missing[i]
		parent := filepath.Dir(d)
		pinfo, perr := os.Lstat(parent)
		if perr != nil {
			return fmt.Errorf("cannot inspect %s: %v", parent, perr)
		}
		if pinfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link; refusing to create %s through it", parent, d)
		}
		if !pinfo.IsDir() {
			return fmt.Errorf("%s exists and is not a directory; refusing to create %s under it", parent, d)
		}
		if err := os.Mkdir(d, 0o755); err != nil {
			if os.IsExist(err) {

				cinfo, cerr := os.Lstat(d)
				if cerr == nil && cinfo.IsDir() && cinfo.Mode()&os.ModeSymlink == 0 {
					continue
				}
				return fmt.Errorf("%s appeared concurrently as a symlink or non-directory; refusing", d)
			}
			return err
		}
		cinfo, cerr := os.Lstat(d)
		if cerr != nil || !cinfo.IsDir() || cinfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("created %s but it is not the real directory this run made: %v", d, cerr)
		}
		w.ownDirs = append(w.ownDirs, d)
	}
	return nil
}

func (w *writer) rollbackAndRestore(err error, mst *manifestState, sst *selectionState) error {

	if sst != nil {
		if sst.existed {
			if rerr := renameFileAtomic(sst.path, sst.original, sst.mode, w.stamp); rerr != nil {
				err = fmt.Errorf("%v; the skills selection state %s could not be restored (rollback incomplete) — restore it by hand", err, sst.path)
			}
		} else if rerr := os.Remove(sst.path); rerr != nil && !os.IsNotExist(rerr) {
			err = fmt.Errorf("%v; the skills selection state %s could not be removed (rollback incomplete) — remove it by hand", err, sst.path)
		}
	}

	if mst != nil {
		if mst.existed {
			if rerr := renameFileAtomic(mst.path, mst.original, mst.mode, w.stamp); rerr != nil {
				err = fmt.Errorf("%v; the install manifest %s could not be restored (rollback incomplete) — restore it by hand", err, mst.path)
			}
		} else if rerr := os.Remove(mst.path); rerr != nil && !os.IsNotExist(rerr) {
			err = fmt.Errorf("%v; the install manifest %s could not be removed (rollback incomplete) — remove it by hand", err, mst.path)
		}
	}
	leftovers := w.rollbackFiles()
	var manual []string
	for i := len(w.takenBackups) - 1; i >= 0; i-- {
		b := w.takenBackups[i]
		if pathExists(b.Original) {
			if !w.ownsDir(b.Original) {
				manual = append(manual, fmt.Sprintf("%s kept at %s — the original slot is occupied, restore it by hand", b.Original, b.Backup))
				continue
			}

			if rerr := os.Remove(b.Original); rerr != nil && !os.IsNotExist(rerr) {
				manual = append(manual, fmt.Sprintf("%s kept at %s — this run's directory over the original slot could not be removed, restore it by hand", b.Original, b.Backup))
				continue
			}
		}
		if rerr := os.Rename(b.Backup, b.Original); rerr != nil {
			manual = append(manual, fmt.Sprintf("%s kept at %s: restoring it failed: %v", b.Original, b.Backup, rerr))
			continue
		}

		w.untrackOwnDir(b.Original)
	}
	for i := len(w.reservedSlots) - 1; i >= 0; i-- {
		if rerr := os.Remove(w.reservedSlots[i]); rerr != nil && !os.IsNotExist(rerr) {
			leftovers = append(leftovers, w.reservedSlots[i])
		}
	}
	leftovers = append(leftovers, w.rollbackDirs()...)
	switch {
	case len(leftovers) > 0 && len(manual) > 0:
		return fmt.Errorf("%w; rollback incomplete, these paths need manual review: %s; manual recovery needed: %s", err, strings.Join(leftovers, ", "), strings.Join(manual, "; "))
	case len(leftovers) > 0:
		return fmt.Errorf("%w; rollback incomplete, these paths need manual review: %s; every backup this run took was restored", err, strings.Join(leftovers, ", "))
	case len(manual) > 0:
		return fmt.Errorf("%w; the paths this run created were rolled back; manual recovery needed: %s", err, strings.Join(manual, "; "))
	case len(w.takenBackups) > 0:
		return fmt.Errorf("%w; rolled back: no paths created by this run remain and every pre-existing file was restored from its backup", err)
	default:
		return fmt.Errorf("%w; rolled back: no paths created by this run remain", err)
	}
}

func (w *writer) ownsDir(path string) bool {
	for _, d := range w.ownDirs {
		if d == path {
			return true
		}
	}
	return false
}

func (w *writer) untrackOwnDir(path string) {
	for i, d := range w.ownDirs {
		if d == path {
			w.ownDirs = append(w.ownDirs[:i], w.ownDirs[i+1:]...)
			return
		}
	}
}

func (w *writer) rollbackFiles() []string {
	var leftovers []string
	note := func(path string, err error) {
		if err != nil && !os.IsNotExist(err) {
			leftovers = append(leftovers, path)
		}
	}
	for i := len(w.ownFiles) - 1; i >= 0; i-- {
		note(w.ownFiles[i], os.Remove(w.ownFiles[i]))
	}
	return leftovers
}

func (w *writer) rollbackDirs() []string {
	var leftovers []string
	note := func(path string, err error) {
		if err != nil && !os.IsNotExist(err) {
			leftovers = append(leftovers, path)
		}
	}
	for i := len(w.ownDirs) - 1; i >= 0; i-- {
		note(w.ownDirs[i], os.Remove(w.ownDirs[i]))
	}
	return leftovers
}

func (w *writer) verifyAll(man *manifestWrite, selw *selectionWrite) error {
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
	if man != nil {

		m, raw, err := installmanifest.Load(w.opts.GlobalRoot)
		if err != nil {
			return fmt.Errorf("verification failed: %v", err)
		}
		if m == nil || !bytes.Equal(raw, man.data) || !installmanifest.RecordsEqual(m.Agents, man.want) {
			return fmt.Errorf("verification failed: the install manifest at %s does not hold exactly the records this run wrote", man.path)
		}
	}
	if selw != nil {

		saved, err := skillselection.LoadSelection(w.opts.GlobalRoot, skillselection.HarnessClaude)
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

func renameFileAtomic(path string, data []byte, mode os.FileMode, stamp string) error {
	var lastErr error
	for attempt := 1; attempt <= 999; attempt++ {
		tmp := filepath.Join(filepath.Dir(path), fmt.Sprintf(".%s.orchestra-tmp.%s.%d", filepath.Base(path), stamp, attempt))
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

// manifestWrite is the one manifest mutation a Claude install run
// plans: the exact bytes to store, the exact original bytes and mode
// for a byte-identical rollback, and the parsed records verification
// re-reads and compares. A nil manifestWrite means the run plans no
// manifest change at all.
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
		if m.Harness != installmanifest.HarnessClaude {
			return nil, fmt.Sprintf("the install manifest at %s records the %s harness, not claude; refusing to overwrite it — inspect or remove it yourself, then rerun", installmanifest.Path(root), m.Harness)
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
	prior := map[string]installmanifest.AgentRecord{}
	if m != nil {
		for _, rec := range m.Agents {
			prior[rec.ID] = rec
		}
	}
	var final []installmanifest.AgentRecord
	for _, a := range agents {
		switch a.Action {
		case itemCreate, itemReplace:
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
	mf := &installmanifest.Manifest{Schema: installmanifest.Schema, Harness: installmanifest.HarnessClaude, Agents: final}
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
// A fresh manifest is created exclusively through the writer's own
// parent-chain checks (so a .orchestra this run creates is tracked for
// the rollback sweep); an existing one is replaced atomically, keeping
// its original mode. The manifest is deliberately NOT tracked in
// ownFiles: its lifecycle belongs to the manifest rollback state alone,
// and the run's Written report stays a report of Claude-facing assets.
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
		if err := renameFileAtomic(man.path, man.data, man.prevMode, w.stamp); err != nil {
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

func resolveSelection(root string, explicit *skillselection.Selection) (skillselection.Selection, string) {
	if reason := anchorReason(root); reason != "" {
		if explicit != nil {
			return skillselection.Selection{}, fmt.Sprintf("an explicit starter-skill selection was given, but it can never be recorded: %s — resolve the anchor and rerun with the same selection", reason)
		}
		return skillselection.All(), ""
	}
	if explicit != nil {
		return *explicit, ""
	}
	saved, err := skillselection.LoadSelection(root, skillselection.HarnessClaude)
	if err != nil {
		return skillselection.Selection{}, err.Error()
	}
	if saved != nil {
		return *saved, ""
	}
	return skillselection.All(), ""
}

func effectiveSpec(spec roleSpec, sel skillselection.Selection) roleSpec {
	out := spec
	out.preloadSkills = nil
	for _, id := range spec.preloadSkills {
		if sel.Has(id) {
			out.preloadSkills = append(out.preloadSkills, id)
		}
	}
	return out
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
	data, err := skillselection.EncodeSelection(sel, skillselection.HarnessClaude)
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
		if err := renameFileAtomic(sw.path, sw.data, sw.prevMode, w.stamp); err != nil {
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

type roleFrontmatter struct {
	Name         string   `yaml:"name"`
	Description  string   `yaml:"description"`
	ModelTier    string   `yaml:"model_tier"`
	Capabilities []string `yaml:"capabilities"`
	Skills       []string `yaml:"skills"`
}

type roleDoc struct {
	Path string

	ID string

	Description string

	Skills []string

	Body string
}

func splitFrontmatter(content string) (front string, body string, err error) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", "", errors.New("missing YAML frontmatter: file must start with a --- line")
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "---" {
			continue
		}
		front = strings.Join(lines[1:i], "\n")
		if strings.TrimSpace(front) == "" {
			return "", "", errors.New("frontmatter block is empty")
		}
		return front, strings.Join(lines[i+1:], "\n"), nil
	}
	return "", "", errors.New("unterminated frontmatter: missing closing --- line")
}

func decodeStrict(data []byte, out any) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return errors.New("empty YAML document")
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("empty YAML document")
		}
		return err
	}
	return nil
}

func loadRole(root string, spec roleSpec) (*roleDoc, error) {
	rel := "roles/" + spec.id + ".md"
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s: required role file not found (this installer composes a fixed set of roles: %s)", rel, fixedRoleIDs())
		}
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	front, body, err := splitFrontmatter(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	var fm roleFrontmatter
	if err := decodeStrict([]byte(front), &fm); err != nil {
		return nil, fmt.Errorf("%s: invalid frontmatter YAML: %w", rel, err)
	}
	if fm.Name != spec.id {
		return nil, fmt.Errorf("%s: role name %q does not match the file name", rel, fm.Name)
	}
	if strings.TrimSpace(fm.Description) == "" {
		return nil, fmt.Errorf("%s: description is required", rel)
	}
	if strings.TrimSpace(body) == "" {
		return nil, fmt.Errorf("%s: role body is empty", rel)
	}
	for _, skill := range fm.Skills {
		if !contains(spec.allowedRoleSkills, skill) {
			return nil, fmt.Errorf("%s: role grants skill %q, but this installer maps %s for %s and preloads skills only per that mapping (maestro preloads only context-task and commit-pr; the researcher preloads only web-research, docs-research, papers-research; every other child preloads nothing), so the install refuses rather than silently dropping or granting it — keep any other grant behavioral, administered by maestro's reconciled task spec", rel, skill, skillListOrNone(spec.allowedRoleSkills), spec.id)
		}
	}
	return &roleDoc{
		Path:        rel,
		ID:          spec.id,
		Description: fm.Description,
		Skills:      fm.Skills,
		Body:        body,
	}, nil
}

type skillFile struct {
	Rel string

	Mode os.FileMode
}

func skillFiles(root, id string) ([]skillFile, error) {
	dir := filepath.Join(root, "skills", id)
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("skills/%s: required starter skill not found (this installer copies a fixed set of skills: %s)", id, starterSkillIDs())
		}
		return nil, fmt.Errorf("skills/%s: %v", id, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("skills/%s: the skill directory is a symbolic link; refusing to follow it", id)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("skills/%s: exists and is not a directory", id)
	}
	var files []skillFile
	sawRootSkillMD := false
	err = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == dir {
				return fmt.Errorf("skills/%s: required starter skill not found (this installer copies a fixed set of skills: %s)", id, starterSkillIDs())
			}
			return err
		}
		if path == dir {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("skills/%s: %q is a symbolic link; refusing", id, path)
		}
		if info.IsDir() {

			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("skills/%s: %q is not a regular file; refusing", id, path)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == "SKILL.md" {
			sawRootSkillMD = true
		}
		files = append(files, skillFile{Rel: filepath.ToSlash(rel), Mode: info.Mode().Perm()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !sawRootSkillMD {
		return nil, fmt.Errorf("skills/%s: SKILL.md is missing from the skill directory root (a nested SKILL.md does not satisfy it)", id)
	}
	return files, nil
}

func boundariesSection(spec roleSpec) string {
	skills := `- This frontmatter does not include Claude Code's
  skill-invocation tool and preloads nothing, so skills installed
  beside this agent are neither granted nor invocable as skills from
  this agent. They remain readable as plain files through Read.`
	if spec.tools == "" {

		skills = fmt.Sprintf(`- This frontmatter leaves every tool available, including
  Claude Code's skill-invocation tool, and it preloads
  %q through the documented skills field — an actual, explicit grant
  for this agent. Skills installed beside this agent but not
  preloaded remain invocable from this agent; treating them as
  grant-only is this role's discipline, not a technical restriction
  this file enforces.`, strings.Join(spec.preloadSkills, ", "))
	} else if spec.id == RoleBuilder {

		skills = `- This frontmatter includes Claude Code's
  skill-invocation tool and preloads nothing: it carries no skills
  field, so no skill is granted by frontmatter. The tool can invoke
  ANY skill installed beside this agent — that reachability is
  stated, not claimed away — so which skills this agent may
  actually use is behavioral, not technical: a skill is invoked only
  as maestro's task spec grants it for the task at hand, and the
  writing skill no-ai-slop only when that spec calls the task a
  writing task and the skill is actually accessible to the run.`
	} else if len(spec.preloadSkills) > 0 {
		// Only the researcher reaches this branch: a bounded tools
		// line without the skill-invocation tool AND a preload. The
		// bullet states exactly that combination.
		skills = fmt.Sprintf(`- This frontmatter does not include Claude Code's
  skill-invocation tool, and it preloads exactly
  %s
  through the documented skills field — actual, explicit grants
  for this agent. Skills installed beside this agent but not
  preloaded remain readable as plain files through Read and are
  not invocable as skills from this agent.`, quotedList(spec.preloadSkills))
	}
	return `
---

## Availability boundaries noted by this generated file

The frontmatter above is Claude Code's documented agent frontmatter.
Treat every line as follows:

- The "tools" line, when present, bounds which tools Claude Code makes
  available to this agent; omitting it leaves every tool available.
  These are availability bounds, not a security sandbox: this agent
  still runs under the session's permission rules, which this file
  never modifies.
- No permission mode is set here and "bypassPermissions" is never
  written by this kit's installer. Permission handling follows the
  session's existing rules: prompts happen only where those rules
  permit them, and no particular prompting behavior is guaranteed.
  Pre-existing tool restrictions — including ones that can bypass
  prompts — may change what this agent can do.
` + skills + `
- The role text above is this agent's behavioral commitment; the
  frontmatter bounds technical availability only. Where the two
  differ, follow the role text as discipline and read the frontmatter
  as the availability bound.
`
}

const maestroValidationNote = `
---

## Harness-specific override: validation runs through the validator

The role text above delegates post-implementation validation
assessment to the validator and runs no checks itself; what it keeps
at kit level are read-only duties — reviewing work products and
deciding next actions from per-check findings. For this Claude Code
install, you never run validation yourself — not directly, not via a
wrapper or Make target. When validation is needed, ask the validator
to "run all necessary validations" and interpret the per-check
verdicts it returns. No conversational approval list stands between
your dispatch and the run: the validator states its check list once
for the record and runs it without asking permission —
your request is the authorization. Destructive or project-listed
commands, and any read or change of .env, stay blocked;
every prompt the runtime raises is honored, and where the
operator's effective rules reserve execution for the user, the
validator hands the user the exact commands and interprets the
results the user supplies.
`

const scoutShellNote = `
---

## Harness-specific caveats: no shell, and validation runs through the validator

The role text above describes read-only shell investigation. Under
this install that is unsupported: the frontmatter of this generated
file grants no shell tool ("Bash"), so this agent cannot run commands
at all. And by the operator rule for this integration,
validation runs only through the validator — no other agent executes
Bazel, Gazelle, format, lint, tests, or any wrapper or Make target
that invokes them. Maestro should not expect shell output or validation results
from this agent: use other means (maestro's own session, another
role, or the user) for anything that needs running commands,
and route the task's checks to the validator, which states its list
once for the record and runs it without a conversational approval gate.
Where the role text above says to run commands or checks, this
section wins for this harness.
`

// researcherShellNote is appended only to the generated global
// researcher. Like the scout, the neutral role text preserved above
// promises read-only shell investigation, but this install's
// guardrail grants the researcher no shell tool, and the operator
// rule reserves ALL validation for the user. Unlike the scout's note,
// this one never refers to maestro or to being anyone's child: the
// global researcher is independent and user-invocable, so the caveat
// is addressed to whoever reads the artifact — the user included —
// and to nothing else. It also states the paper workflow's own
// caveat: the Write in the tools line is a coarse availability
// bound, so the workflow's rules stay behavioral — the draft
// workflow pre-approved by the user's standing instruction (this
// agent asks no additional conversational question for draft
// accesses), approval before the final write still requested —
// and the runtime permission prompts the session's rules raise are
// obeyed normally, never bypassed, never promised absent, with a
// halt and report when the rules cannot be ensured. The former text
// of this note — the version that demanded an explicit approval for
// every draft access — is frozen verbatim in priorResearcherTail,
// the immediately preceding version's migration fingerprint; the
// pre-paper-workflow text before that is frozen verbatim in
// formerResearcherTail.
const researcherShellNote = `
---

## Harness-specific caveats: no shell, and validation runs through the validator

The role text above describes read-only shell investigation. Under
this install that is unsupported: the frontmatter of this generated
file grants no shell tool ("Bash"), so this agent cannot run commands
at all. And by the operator rule for this integration,
validation runs only through the validator — no other agent executes
Bazel, Gazelle, format, lint, tests, or any wrapper or Make target
that invokes them. Do not
expect shell output or validation results from this agent: use other
means (the session that invoked this agent, or the user) for anything
that needs running commands, and route any checks to the
validator, which states its list once for the record and runs it
without a conversational approval gate. Where the role text above
says to run commands or checks, this section wins for this harness.

The role text above also describes the research-paper workflow. Its
file writes — the interim draft kept outside the project, and the
final research paper at the destination the user chose — never go
through the shell either: no command writes, reads back, updates,
formats, or validates them. The "Write" in the tools line above is
a coarse availability bound, not enforcement of the workflow's own
rules: it cannot pin the path a write lands on, and it does not
itself ask anyone's approval. Those rules stay with the role text
and are behavioral. The draft workflow — creating the uniquely
named interim draft outside the project before the research
starts, and updating it after every research pass — is
pre-approved by the user's standing instruction: this agent asks
no additional conversational question for those draft accesses.
Approval before the final write, which never overwrites an
existing file, is still requested each time. Neither rule removes
the run's own permission machinery: wherever the session's
existing permission rules raise a runtime prompt, this agent
obeys it normally — answering the prompt, never bypassing it,
never promising the user that none will appear. This agent must
halt and report when it cannot ensure them; where the role text
above states those rules, they bind exactly as written.
`

const validatorShellNote = `
---

## Harness-specific caveats: Bash is conditional, and validation runs on maestro's request

The role text above states the whole check list once for the record
and runs the checks it bounds without a conversational approval gate.
Under this install the "Bash" in the tools line
above is a coarse availability bound only: whether a command
can run at all, and whether anyone is asked first, follow the
session's existing permission rules — this file never modifies
them — so no particular prompting or execution behavior is
guaranteed, and the stated list never overrides them.
When maestro asks you to run all necessary validations, you are
the one agent that runs them: derive the check list from the
project's declared checks (Makefile, CI, docs/architecture/evals/
runbooks, scripts), state it ONCE for the record, and run it
without asking permission — maestro's request is the authorization —
returning pass, fail, or not-checked per check with command, exit
status, and evidence. You stay read-only on the code:
no edits, no fixes, no "ready". Destructive commands and any the
project's rules list (plinky: make migrate-reset, make
down-local-stack) stay blocked, as does reading or changing .env;
note in the list any command that writes to a file. Where the
role text above says to run a check, this section bounds how it
may run for this harness.
`

const builderShellNote = `
---

## Harness-specific caveats: Bash is per-call approval, and validation runs through the validator

The role text above describes an approval-gated, filesystem-only
shell. Under this install the "Bash" in the tools line above is a
coarse availability bound only: whether a command can run at all,
and whether anyone is asked first, follow the session's existing
permission rules — this file never modifies them — so no particular
prompting behavior is guaranteed, and no approval ever carries over
to a later call. The role's own rules bind exactly as written: this
agent asks the user explicitly for EACH filesystem command before
running it, keeps every path it touches — source, destination, and
every recursively covered descendant — inside the ownership maestro
confirmed, halts and reports when no explicit approval is possible
or a touched path cannot be determined exactly, and never routes
the operation through another tool. And this agent never runs
validation — no tests, lint, format, or Make target, directly or via
a sub-agent: it delivers the change and states the exact commands,
and validation runs through the validator at maestro's request. Where the role text above bounds its
shell, this section bounds how it may run for this harness.
`

const userOwnedValidationResearcherTail = `
---

## Availability boundaries noted by this generated file

The frontmatter above is Claude Code's documented agent frontmatter.
Treat every line as follows:

- The "tools" line, when present, bounds which tools Claude Code makes
  available to this agent; omitting it leaves every tool available.
  These are availability bounds, not a security sandbox: this agent
  still runs under the session's permission rules, which this file
  never modifies.
- No permission mode is set here and "bypassPermissions" is never
  written by this kit's installer. Permission handling follows the
  session's existing rules: prompts happen only where those rules
  permit them, and no particular prompting behavior is guaranteed.
  Pre-existing tool restrictions — including ones that can bypass
  prompts — may change what this agent can do.
- This frontmatter does not include Claude Code's
  skill-invocation tool, and it preloads exactly
  "web-research", "docs-research", "papers-research"
  through the documented skills field — actual, explicit grants
  for this agent. Skills installed beside this agent but not
  preloaded remain readable as plain files through Read and are
  not invocable as skills from this agent.
- The role text above is this agent's behavioral commitment; the
  frontmatter bounds technical availability only. Where the two
  differ, follow the role text as discipline and read the frontmatter
  as the availability bound.

---

## Harness-specific caveats: no shell, and validation belongs to the user

The role text above describes read-only shell investigation. Under
this install that is unsupported: the frontmatter of this generated
file grants no shell tool ("Bash"), so this agent cannot run commands
at all. And by the operator rule for this integration, no agent
executes Bazel, Gazelle, format, lint, tests, or any wrapper or Make
target that invokes them — the user owns ALL validation. Do not
expect shell output or validation results from this agent: use other
means (the session that invoked this agent, or the user) for anything
that needs running commands, and hand the user the exact commands to
run instead. Where the role text above says to run commands or
checks, this section wins for this harness.

The role text above also describes the research-paper workflow. Its
file writes — the interim draft kept outside the project, and the
final research paper at the destination the user chose — never go
through the shell either: no command writes, reads back, updates,
formats, or validates them. The "Write" in the tools line above is a
coarse availability bound, not enforcement of the workflow's own
rules: it cannot pin the path a write lands on, and it does not
itself ask anyone's approval. Those rules stay with the role text
and are behavioral. The draft workflow — creating the uniquely
named interim draft outside the project before the research
starts, and updating it after every research pass — is
pre-approved by the user's standing instruction: this agent asks
no additional conversational question for those draft accesses.
Approval before the final write, which never overwrites an
existing file, is still requested each time. Neither rule removes
the run's own permission machinery: wherever the session's
existing permission rules raise a runtime prompt, this agent
obeys it normally — answering the prompt, never bypassing it,
never promising the user that none will appear. This agent must
halt and report when it cannot ensure them; where the role text
above states those rules, they bind exactly as written.
`

const priorResearcherTail = `
---

## Availability boundaries noted by this generated file

The frontmatter above is Claude Code's documented agent frontmatter.
Treat every line as follows:

- The "tools" line, when present, bounds which tools Claude Code makes
  available to this agent; omitting it leaves every tool available.
  These are availability bounds, not a security sandbox: this agent
  still runs under the session's permission rules, which this file
  never modifies.
- No permission mode is set here and "bypassPermissions" is never
  written by this kit's installer. Permission handling follows the
  session's existing rules: prompts happen only where those rules
  permit them, and no particular prompting behavior is guaranteed.
  Pre-existing tool restrictions — including ones that can bypass
  prompts — may change what this agent can do.
- This frontmatter does not include Claude Code's
  skill-invocation tool, and it preloads exactly
  "web-research", "docs-research", "papers-research"
  through the documented skills field — actual, explicit grants
  for this agent. Skills installed beside this agent but not
  preloaded remain readable as plain files through Read and are
  not invocable as skills from this agent.
- The role text above is this agent's behavioral commitment; the
  frontmatter bounds technical availability only. Where the two
  differ, follow the role text as discipline and read the frontmatter
  as the availability bound.

---

## Harness-specific caveats: no shell, and validation belongs to the user

The role text above describes read-only shell investigation. Under
this install that is unsupported: the frontmatter of this generated
file grants no shell tool ("Bash"), so this agent cannot run commands
at all. And by the operator rule for this integration, no agent
executes Bazel, Gazelle, format, lint, tests, or any wrapper or Make
target that invokes them — the user owns ALL validation. Do not
expect shell output or validation results from this agent: use other
means (the session that invoked this agent, or the user) for anything
that needs running commands, and hand the user the exact commands to
run instead. Where the role text above says to run commands or
checks, this section wins for this harness.

The role text above also describes the research-paper workflow. Its
file writes — the interim draft kept outside the project, and the
final research paper at the destination the user chose — never go
through the shell either: no command writes, reads back, updates,
formats, or validates them. The "Write" in the tools line above is
a coarse availability bound, not enforcement of the workflow's own
rules: it cannot pin the path a write lands on, and it does not
itself ask anyone's approval. Those rules stay with the role text
and are behavioral: explicit user approval for every draft access —
each read, write, and update, with no carry-over — and approval
before the final write, which never overwrites an existing file.
This agent must request each approval itself, explicitly, and halt
and report when it cannot ensure them; where the role text above
states those rules, they bind exactly as written.
`

const formerResearcherTail = `
---

## Availability boundaries noted by this generated file

The frontmatter above is Claude Code's documented agent frontmatter.
Treat every line as follows:

- The "tools" line, when present, bounds which tools Claude Code makes
  available to this agent; omitting it leaves every tool available.
  These are availability bounds, not a security sandbox: this agent
  still runs under the session's permission rules, which this file
  never modifies.
- No permission mode is set here and "bypassPermissions" is never
  written by this kit's installer. Permission handling follows the
  session's existing rules: prompts happen only where those rules
  permit them, and no particular prompting behavior is guaranteed.
  Pre-existing tool restrictions — including ones that can bypass
  prompts — may change what this agent can do.
- This frontmatter does not include Claude Code's
  skill-invocation tool, and it preloads exactly
  "web-research", "docs-research", "papers-research"
  through the documented skills field — actual, explicit grants
  for this agent. Skills installed beside this agent but not
  preloaded remain readable as plain files through Read and are
  not invocable as skills from this agent.
- The role text above is this agent's behavioral commitment; the
  frontmatter bounds technical availability only. Where the two
  differ, follow the role text as discipline and read the frontmatter
  as the availability bound.

---

## Harness-specific caveats: no shell, and validation belongs to the user

The role text above describes read-only shell investigation. Under
this install that is unsupported: the frontmatter of this generated
file grants no shell tool ("Bash"), so this agent cannot run commands
at all. And by the operator rule for this integration, no agent
executes Bazel, Gazelle, format, lint, tests, or any wrapper or Make
target that invokes them — the user owns ALL validation. Do not
expect shell output or validation results from this agent: use other
means (the session that invoked this agent, or the user) for anything
that needs running commands, and hand the user the exact commands to
run instead. Where the role text above says to run commands or
checks, this section wins for this harness.
`

const legacyResearcherTail = `
---

## Availability boundaries noted by this generated file

The frontmatter above is Claude Code's documented agent frontmatter.
Treat every line as follows:

- The "tools" line, when present, bounds which tools Claude Code makes
  available to this agent; omitting it leaves every tool available.
  These are availability bounds, not a security sandbox: this agent
  still runs under the session's permission rules, which this file
  never modifies.
- No permission mode is set here and "bypassPermissions" is never
  written by this kit's installer. Permission handling follows the
  session's existing rules: prompts happen only where those rules
  permit them, and no particular prompting behavior is guaranteed.
  Pre-existing tool restrictions — including ones that can bypass
  prompts — may change what this agent can do.
- This frontmatter does not include Claude Code's
  skill-invocation tool and preloads nothing, so skills installed
  beside this agent are neither granted nor invocable as skills from
  this agent. They remain readable as plain files through Read.
- The role text above is this agent's behavioral commitment; the
  frontmatter bounds technical availability only. Where the two
  differ, follow the role text as discipline and read the frontmatter
  as the availability bound.

---

## Harness-specific caveats: no shell, and validation belongs to the user

The role text above describes read-only shell investigation. Under
this install that is unsupported: the frontmatter of this generated
file grants no shell tool ("Bash"), so this agent cannot run commands
at all. And by the operator rule for this integration, no agent
executes Bazel, Gazelle, format, lint, tests, or any wrapper or Make
target that invokes them — the user owns ALL validation. Maestro
should not expect shell output or validation results from this
agent: use other means (maestro's own session, another role, or the
user) for anything that needs running commands, and hand the user
the exact commands to run instead. Where the role text above says to
run commands or checks, this section wins for this harness.
`

type generatedResearcherFrontmatter struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Tools       string   `yaml:"tools"`
	Skills      []string `yaml:"skills"`
	Model       string   `yaml:"model"`
}

type researcherFileKind int

const (
	researcherForeign researcherFileKind = iota

	researcherKitGenerated

	researcherCustom
)

func classifyResearcherFile(path string) researcherFileKind {
	data, err := os.ReadFile(path)
	if err != nil {
		return researcherCustom
	}
	content := string(data)
	front, _, err := splitFrontmatter(content)
	if err != nil {
		return researcherCustom
	}
	var fm generatedResearcherFrontmatter
	if err := decodeStrict([]byte(front), &fm); err != nil {
		return researcherCustom
	}
	if fm.Name != RoleResearcher {
		return researcherForeign
	}
	if strings.TrimSpace(fm.Description) == "" {
		return researcherCustom
	}

	if _, problem := frontmatterModelSelection(front); problem != "" {
		return researcherCustom
	}
	hasSkillsKey := false
	for _, line := range strings.Split(front, "\n") {
		if strings.HasPrefix(line, "skills:") {
			hasSkillsKey = true
			break
		}
	}
	if !hasSkillsKey {
		// Two shapes ever wrote a researcher file without a skills
		// key: the legacy generation — the former subagent
		// researcher, with the former read+web tools line (now the
		// scout's — the old researcher became the scout, which is
		// why the check reads toolsScout) and the frozen legacy
		// tail — and this installer's own reduced shape, composed
		// under a selection without the research group: the
		// read+web+write line with the no-preload boundaries bullet
		// and the live researcher note.
		if fm.Tools == toolsScout && strings.HasSuffix(content, legacyResearcherTail) {
			return researcherKitGenerated
		}
		if fm.Tools == toolsResearcher && strings.HasSuffix(content, reducedResearcherTail()) {
			return researcherKitGenerated
		}
		return researcherCustom
	}
	if !sameSkillList(fm.Skills, specForID(RoleResearcher).preloadSkills) {
		return researcherCustom
	}
	// The current shape carries the skills key; the tools line and
	// the tail name the version that composed the file: the former
	// read+web line with the frozen former tail for the version
	// before the paper workflow, the read+web+write line with the
	// frozen prior tail for the version whose note still demanded
	// an approval per draft access, and the same line with the
	// live tail for this one. A mix across generations — a tools
	// line from one with a tail from another — never came from
	// any composer and fails closed.
	if fm.Tools == toolsScout && strings.HasSuffix(content, formerResearcherTail) {
		return researcherKitGenerated
	}
	if fm.Tools == toolsResearcher && strings.HasSuffix(content, priorResearcherTail) {
		return researcherKitGenerated
	}
	if fm.Tools == toolsResearcher && strings.HasSuffix(content, userOwnedValidationResearcherTail) {
		return researcherKitGenerated
	}
	if fm.Tools == toolsResearcher && strings.HasSuffix(content, currentResearcherTail()) {
		return researcherKitGenerated
	}
	return researcherCustom
}

func currentResearcherTail() string {
	return boundariesSection(specForID(RoleResearcher)) + researcherShellNote
}

func reducedResearcherTail() string {
	spec := specForID(RoleResearcher)
	spec.preloadSkills = nil
	return boundariesSection(spec) + researcherShellNote
}

func specForID(id string) roleSpec {
	for _, spec := range fixedRoles {
		if spec.id == id {
			return spec
		}
	}
	return roleSpec{id: id}
}

func sameSkillList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func quotedList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, v := range values {
		quoted = append(quoted, fmt.Sprintf("%q", v))
	}
	return strings.Join(quoted, ", ")
}

func agentMarkdown(role *roleDoc, spec roleSpec, model string) (string, error) {
	front := &yaml.Node{Kind: yaml.MappingNode}
	appendPair(front, "name", strScalar(role.ID))
	appendPair(front, "description", strScalar(role.Description))
	if spec.tools != "" {
		appendPair(front, "tools", strScalar(spec.tools))
	}
	if len(spec.preloadSkills) > 0 {
		appendPair(front, "skills", strSeq(spec.preloadSkills))
	}
	appendPair(front, "model", strScalar(model))
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{front}}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", fmt.Errorf("composing %s: %w", role.ID, err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("composing %s: %w", role.ID, err)
	}

	body := normalizeBody(role.Body)
	out := "---\n" + buf.String() + "---\n\n" + body + boundariesSection(spec)
	switch spec.id {
	case RoleMaestro:
		out += maestroValidationNote
	case RoleScout:
		out += scoutShellNote
	case RoleResearcher:
		out += researcherShellNote
	case RoleBuilder:
		out += builderShellNote
	case RoleValidator:
		out += validatorShellNote
	}
	return out, nil
}

func strSeq(values []string) *yaml.Node {
	seq := &yaml.Node{Kind: yaml.SequenceNode}
	for _, v := range values {
		seq.Content = append(seq.Content, strScalar(v))
	}
	return seq
}

func strScalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func appendPair(m *yaml.Node, key string, val *yaml.Node) {
	m.Content = append(m.Content, strScalar(key), val)
}

func normalizeBody(body string) string {
	b := strings.TrimLeft(body, "\n")
	if b == "" {
		return ""
	}
	if !strings.HasSuffix(b, "\n") {
		b += "\n"
	}
	return b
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
		if a.Action == itemSkip {
			fmt.Fprintf(&b, "  %-11s SKIPPED: %s\n", a.ID, a.Reason)
			continue
		}
		line := fmt.Sprintf("  %-11s -> %s", a.ID, relToGlobal(p.GlobalRoot, a.Target))
		if a.Action == itemReplace {
			for _, bk := range a.Backups {
				line += fmt.Sprintf("  replace: back up %s as %s", relToGlobal(p.GlobalRoot, bk.Original), relToGlobal(p.GlobalRoot, bk.Backup))
			}
		} else {
			line += "  create"
		}
		if a.Tools == "" {
			line += "  tools: omitted (all tools available per Claude Code frontmatter)"
		} else {
			line += fmt.Sprintf("  tools: %s", a.Tools)
		}
		line += fmt.Sprintf("  model: %s", a.Model)
		if len(a.BehavioralSkills) > 0 {
			line += fmt.Sprintf("  behavioral skills: %s", strings.Join(a.BehavioralSkills, ", "))
		}
		if len(a.PreloadSkills) > 0 {
			line += fmt.Sprintf("  preloaded: %s", strings.Join(a.PreloadSkills, ", "))
		}
		b.WriteString(line + "\n")
	}
	fmt.Fprintf(&b, "skills (%d):\n", len(p.Skills))
	for _, s := range p.Skills {
		if !s.Selected {
			fmt.Fprintf(&b, "  %-13s NOT SELECTED: %s\n", s.ID, s.Reason)
			continue
		}
		if s.Action == itemSkip {
			fmt.Fprintf(&b, "  %-13s SKIPPED: %s\n", s.ID, s.Reason)
			continue
		}
		line := fmt.Sprintf("  %-13s -> %s (%d file%s)", s.ID, relToGlobal(p.GlobalRoot, s.Target), len(s.Files), pluralS(len(s.Files)))
		if s.Action == itemReplace {
			line += fmt.Sprintf("  replace: existing directory preserved whole as %s (never merged)", relToGlobal(p.GlobalRoot, s.BackupPath))
		} else {
			line += "  create"
		}
		b.WriteString(line + "\n")
	}
	fmt.Fprintf(&b, "identity:  existing user agents are scanned recursively and identified by frontmatter name; a same-name definition anywhere is backed up (renamed to a unique non-.md sibling) and replaced, or skipped untouched when its identity is unknown or its name ambiguous\n")
	fmt.Fprintf(&b, "settings: %s is never read or modified\n", filepath.Join(p.GlobalRoot, "settings.json"))
	fmt.Fprintf(&b, "verify:   validation runs only through the validator on maestro's request — maestro and builder never run it; the validator states its check list once for the record, runs it without a conversational approval gate where the session's rules allow — every prompt the runtime raises is honored — never edits, and never runs destructive or project-listed commands or touches .env\n")
	fmt.Fprintf(&b, "invoke:   claude --agent maestro — and claude --agent researcher for the independent, user-invocable researcher (Claude Code documents no default_agent equivalent; every session starts with an explicit agent)\n")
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

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func fixedRoleIDs() string {
	ids := make([]string, 0, len(fixedRoles))
	for _, spec := range fixedRoles {
		ids = append(ids, spec.id)
	}
	return strings.Join(ids, ", ")
}

func starterSkillIDs() string {
	return strings.Join(starterSkills, ", ")
}

func skillListOrNone(skills []string) string {
	if len(skills) == 0 {
		return "no skills"
	}
	return strings.Join(skills, ", ")
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
