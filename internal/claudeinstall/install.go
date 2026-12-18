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
//     scout, researcher, validator) and eighteen starter skills
//     (context-task, competitive-brief, metrics-review,
//     product-brainstorming, roadmap-update, sprint-planning,
//     stakeholder-update, synthesize-research, write-spec, commit-pr,
//     react, python, go, web-research, docs-research, papers-research,
//     project-docs, no-ai-slop). A role that references a skill
//     outside its mapped set fails the install instead of being
//     silently dropped or granted. That mapping is a prerequisite,
//     not a best-effort surface: a kit that cannot compose it is
//     refused outright.
//   - Against EXISTING user-level state the install is BEST EFFORT
//     and may be PARTIAL, by explicit user choice ("install, best
//     effort, do not fail"): a safe, cleanly identified collision is
//     backed up and replaced; an unsafe or ambiguous one is skipped
//     and left untouched, with the reason reported per item. The run
//     reports complete only when all seven agents and all eighteen skills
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
//   - Skills: an existing skills/<id> that is a real, fully
//     inspectable directory — every entry inside a real directory or
//     a readable regular file — is backed up WHOLE by renaming it to
//     a unique slot OUTSIDE the skills tree, under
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
//   - maestro's frontmatter preloads ten kit skills through Claude
//     Code's documented skills field — context-task, the eight
//     product-management skills (competitive-brief, metrics-review,
//     product-brainstorming, roadmap-update, sprint-planning,
//     stakeholder-update, synthesize-research, write-spec), and
//     commit-pr, the task-scoped Git/PR workflow skill — making
//     those explicit, actual grants for maestro, whose
//     product-management outputs stay drafts and whose commit-pr
//     use stays scoped to the task whose branch, commit, or pull
//     request the user explicitly requests. The researcher, the
//     only child with a preload besides maestro's, preloads exactly
//     its three mapped research skills (web-research, docs-research,
//     papers-research) the same documented way; no other child
//     preloads anything, and the stack skills (react, python, go)
//     are never preloaded for anyone. maestro can still invoke those
//     installed-but-unpreloaded skills through the skill tool it
//     retains, which stays a matter of maestro's own discipline, not
//     a technical bound this installer enforces.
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
//     every role's Make/Bazel verification instructions — the user
//     owns ALL validation; no installed agent executes Bazel,
//     Gazelle, format, lint, tests, or any wrapper or Make target
//     that invokes them — and the validator's approval-gated
//     verification shell, which this install grants as the Bash tool
//     but only as a coarse availability bound: whether a command can
//     run at all, and whether anyone is asked first, follow the
//     session's existing permission rules, and the operator rule
//     still reserves ALL validation for the user, so the generated
//     validator proposes the exact commands and interprets
//     user-provided results rather than running the user's
//     validation suite itself. Full production parity with the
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

	"gopkg.in/yaml.v3"
)

// Fixed role IDs: this installer composes exactly these seven kit
// roles into Claude Code user-level agents. Any other file in the
// kit's roles/ is ignored. The scout is the kit's old researcher (a
// read-only investigation child of maestro); the researcher is a new,
// independent, user-invocable role; the validator is a new
// post-implementation verification child of maestro whose Bash is a
// conditional, approval-gated availability bound.
const (
	RoleMaestro    = "maestro"
	RoleRanger     = "ranger"
	RoleDesigner   = "designer"
	RoleBuilder    = "builder"
	RoleScout      = "scout"
	RoleResearcher = "researcher"
	RoleValidator  = "validator"
)

// Starter skills this installer copies into the user-level skills
// directory. Installing a skill is not by itself a grant: the stack
// skills (react, python, go) stay behavioral, administered by
// maestro's reconciled task spec, and no generated agent receives a
// preloaded stack skill. context-task, the eight product-management
// skills, and commit-pr (const blocks immediately below) are
// actual preloads for maestro, and the three research skills are
// actual preloads for the researcher — every grant belongs to the
// fixed mapping below.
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

// The eight product-management skills, adapted from the upstream
// anthropics/knowledge-work-plugins product-management plugin
// (Apache-2.0, pinned at commit
// f25a35d97b8f776bae5361a19172c4d23b7694d6). They are actual
// preloads for maestro: per-task working tools for the
// product-management tasks a user's request may name, whose outputs
// stay drafts.
const (
	SkillCompetitiveBrief     = "competitive-brief"
	SkillMetricsReview        = "metrics-review"
	SkillProductBrainstorming = "product-brainstorming"
	SkillRoadmapUpdate        = "roadmap-update"
	SkillSprintPlanning       = "sprint-planning"
	SkillStakeholderUpdate    = "stakeholder-update"
	SkillSynthesizeResearch   = "synthesize-research"
	SkillWriteSpec            = "write-spec"
)

// Claude Code tool allowlists emitted in the children's frontmatter
// tools line. The names are Claude Code's documented tool names and
// the lists are availability bounds only — never a claim of security
// isolation: sub-agents inherit the parent session's permission
// rules.
const (
	// toolsReadOnly leaves the read-only inspection tools.
	toolsReadOnly = "Read, Grep, Glob"
	// toolsBuilder adds file editing, the filesystem shell, and
	// Claude Code's skill-invocation tool. Bash backs the role's
	// approval-gated, filesystem-only shell as a coarse availability
	// bound only — never approval enforcement, never verification:
	// the appended builder note states the per-call approval limit and
	// the operator rule that reserves ALL validation for the user.
	// The skill-invocation tool is likewise an availability bound
	// only, never a grant: nothing is preloaded for the builder, and
	// the generated boundaries state the honest reachability — the
	// tool can invoke any installed skill — bounded behaviorally to
	// the skills maestro's task spec grants, the writing skill
	// no-ai-slop only for the writing tasks the spec names.
	toolsBuilder = "Read, Grep, Glob, Edit, Write, Bash, Skill"
	// toolsScout is the read+web allowlist the former researcher
	// carried — inherited verbatim by the scout when that role
	// became the scout — and still the tools line of every
	// researcher file the previous installer versions generated,
	// which is why researcher recognition accepts it alongside
	// toolsResearcher; when the host environment does not offer
	// the web tools, they are simply not available.
	toolsScout = "Read, Grep, Glob, WebFetch, WebSearch"
	// toolsResearcher is the researcher's read+web+write allowlist:
	// the research-paper workflow writes the interim draft and the
	// final paper with the file-writing tool, so Write joins the
	// list. Edit stays out — Write overwrites whole files, which is
	// all the workflow needs — and Bash stays out with it.
	toolsResearcher = "Read, Grep, Glob, WebFetch, WebSearch, Write"
	// toolsValidator is the validator's read+Bash allowlist: the
	// verification child needs the shell tool to vet and propose the
	// exact commands maestro names, so Bash joins the list. Like every
	// tools line it is an availability bound only — never approval
	// enforcement — and the appended validator note states that
	// conditional posture and the operator rule that reserves ALL
	// validation for the user.
	toolsValidator = "Read, Grep, Glob, Bash"
)

const (
	// modelInherit is Claude Code's documented inherit value: the
	// generated agent runs on the model of the session that invokes
	// it. Every fresh compose carries it, and both generations of
	// this kit's own generated output always have.
	modelInherit = "inherit"
	// maxModelSelectionLen bounds what may be preserved as a model
	// selection: generous for any real Claude Code model identifier,
	// and a refusal for anything blob-sized. It is a sanity bound,
	// not an enumeration — no list of Claude models is pretended
	// here, and no host internals are consulted to validate one.
	maxModelSelectionLen = 128
)

// roleSpec is one fixed row of the role→agent mapping.
type roleSpec struct {
	id string
	// tools is the Claude Code frontmatter tools allowlist for this
	// agent, or empty to omit the line entirely. Per Claude Code's
	// documented frontmatter semantics, an omitted tools line leaves
	// every tool available; an explicit line bounds availability to
	// exactly the listed tools. Both are availability bounds, not a
	// security sandbox — sub-agents inherit the parent session's
	// permission rules.
	tools string
	// allowedRoleSkills is the closed set of kit skills the role
	// frontmatter may reference. The mapping must agree with
	// preloadSkills: a role may only reference what this installer is
	// willing to grant it, and a child referencing any skill outside
	// its mapped set fails the install loudly instead of being
	// silently dropped, granted, or misrepresented.
	allowedRoleSkills []string
	// preloadSkills is the closed set of kit skills written into the
	// generated frontmatter's documented skills field — an explicit,
	// actual per-agent grant under Claude Code. Only maestro preloads
	// context-task, the eight product-management skills, and
	// commit-pr, and only the researcher preloads its three mapped
	// research skills
	// (web-research, docs-research, papers-research); no other child
	// preloads anything, and the stack skills (react, python, go)
	// are never preloaded for anyone.
	preloadSkills []string
}

// fixedRoles is the closed role mapping. Order is the install order.
// maestro maps and preloads context-task, the eight
// product-management skills — per-task working tools whose outputs
// stay drafts — and commit-pr, the task-scoped Git/PR workflow
// skill, applied only on the user's explicit branch/commit/PR
// request. The scout carries the old researcher's read+web allowlist and no
// preload — it is the old researcher, renamed; the researcher is a
// new, independent, user-invocable role with the read+web+write
// allowlist — Write for the research-paper workflow's own file
// writes — and exactly its three mapped research skills as preloads;
// the validator is a new verification child with the read+Bash
// allowlist and no preload; the builder's allowlist adds the
// skill-invocation tool — availability only, never a grant: the
// builder maps and preloads no skill, and its skill use stays
// behavioral per its boundaries bullet.
var fixedRoles = []roleSpec{
	{
		id:                RoleMaestro,
		allowedRoleSkills: []string{SkillContextTask, SkillCompetitiveBrief, SkillMetricsReview, SkillProductBrainstorming, SkillRoadmapUpdate, SkillSprintPlanning, SkillStakeholderUpdate, SkillSynthesizeResearch, SkillWriteSpec, SkillCommitPR},
		preloadSkills:     []string{SkillContextTask, SkillCompetitiveBrief, SkillMetricsReview, SkillProductBrainstorming, SkillRoadmapUpdate, SkillSprintPlanning, SkillStakeholderUpdate, SkillSynthesizeResearch, SkillWriteSpec, SkillCommitPR},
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

// starterSkills is the closed set of kit skills copied into the
// user-level skills directory. Order is the install order: maestro's
// context-task, the eight product-management skills, and commit-pr
// open the set — the maestro preloads — followed by the stack,
// research, and opt-in skills.
var starterSkills = []string{SkillContextTask, SkillCompetitiveBrief, SkillMetricsReview, SkillProductBrainstorming, SkillRoadmapUpdate, SkillSprintPlanning, SkillStakeholderUpdate, SkillSynthesizeResearch, SkillWriteSpec, SkillCommitPR, SkillReact, SkillPython, SkillGo, SkillWebResearch, SkillDocsResearch, SkillPapersResearch, SkillProjectDocs, SkillNoAISlop}

// GlobalRoot resolves the Claude Code user-level configuration root:
// ~/.claude, the documented location of user agents
// (~/.claude/agents/*.md) and personal skills (~/.claude/skills/<id>/).
// No environment override is honored: no documented equivalent of
// OpenCode's XDG_CONFIG_HOME relocation exists for this root.
func GlobalRoot(home string) (string, error) {
	if home == "" {
		return "", errors.New("cannot resolve the user home directory")
	}
	return filepath.Join(home, ".claude"), nil
}

// itemAction is what the run does with one planned item.
type itemAction int

const (
	// itemCreate writes the item's target fresh; nothing pre-existing
	// collides with it.
	itemCreate itemAction = iota
	// itemReplace backs up pre-existing state (renamed to unique
	// backup paths) and then writes the item's target.
	itemReplace
	// itemSkip leaves pre-existing state untouched; Reason says why.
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
	// Original is the pre-existing path.
	Original string
	// Backup is the unique path the original is renamed to: a
	// non-.md sibling for an agent file, a slot under
	// .agentsync-backups/skills/ for a whole skill tree.
	Backup string
}

// AgentPlan is one Claude Code agent this install creates.
type AgentPlan struct {
	ID string
	// Description is the role frontmatter description, reused verbatim.
	Description string
	// Tools is the frontmatter tools allowlist; empty means the tools
	// line is omitted and every tool stays available per Claude Code's
	// documented frontmatter semantics.
	Tools string
	// BehavioralSkills are the role frontmatter skill references,
	// preserved from the kit role. For maestro the mapped references
	// (context-task, the eight product-management skills, and
	// commit-pr) and for
	// the researcher its three mapped research skills are
	// additionally actual preloads (see PreloadSkills); for every
	// other child the mapping allows none at all.
	BehavioralSkills []string
	// PreloadSkills are written into the generated frontmatter's
	// documented skills field — an explicit, actual per-agent grant
	// under Claude Code. Only maestro preloads context-task, the
	// eight product-management skills, and commit-pr, and only the
	// researcher preloads its three mapped research skills (web-research,
	// docs-research, papers-research); no other child preloads
	// anything, and the stack skills (react, python, go) are never
	// preloaded for anyone.
	PreloadSkills []string
	// Model is the frontmatter model value the composed Content
	// carries: Claude Code's documented "inherit" for a fresh
	// install or an unclassified slot file, or — when planning found
	// an existing same-name file at the managed target with a valid
	// selection — that file's preserved model, the only kit field a
	// reinstall ever preserves (every other field is composed fresh
	// from the kit). Describe reports it per agent.
	Model string
	// Source is the kit role file, e.g. roles/maestro.md.
	Source string
	// Target is the user-level agent file path.
	Target string
	// Content is the fully composed agent markdown.
	Content string
	// Action is what this run does with the agent: create its target
	// fresh, replace pre-existing state after backing it up, or skip
	// it and leave that state untouched.
	Action itemAction
	// Reason explains a skip (Action == itemSkip); empty otherwise.
	Reason string
	// Backups are the pre-existing regular files this run renames to
	// unique non-.md sibling paths before writing Target — the exact
	// managed target when it exists, plus any same-name definition
	// located elsewhere in the agents tree — so exactly one
	// definition of the agent's name survives the replacement.
	Backups []Backup
}

// Skipped reports whether this agent is planned to be left untouched.
func (a *AgentPlan) Skipped() bool { return a.Action == itemSkip }

// SkillPlan is one starter skill this install copies from the kit.
type SkillPlan struct {
	ID     string
	Source string
	Target string
	Files  []skillFile
	// Action is what this run does with the skill: create its target
	// directory fresh, replace the existing directory after renaming
	// it whole to a unique backup slot outside the skills tree, or
	// skip it and leave the existing state untouched.
	Action itemAction
	// Reason explains a skip (Action == itemSkip); empty otherwise.
	Reason string
	// BackupOriginal, when Action == itemReplace, is the pre-existing
	// skills/<id> directory that gets renamed whole to BackupPath.
	BackupOriginal string
	// BackupPath, when Action == itemReplace, is the unique slot under
	// <root>/.agentsync-backups/skills/ that the existing skill tree is
	// preserved as — outside the skills tree, so Claude Code's skill
	// discovery never sees the backup's SKILL.md; extras included;
	// never merged, never deleted.
	BackupPath string
}

// Skipped reports whether this skill is planned to be left untouched.
func (s *SkillPlan) Skipped() bool { return s.Action == itemSkip }

// Plan is the complete, checked install: everything the run will write
// and every warning it will print. It is computed before any write
// happens. Each agent and skill carries its own action — create,
// replace-with-backup, or skip-with-reason.
type Plan struct {
	KitRoot    string
	GlobalRoot string
	Agents     []*AgentPlan
	Skills     []*SkillPlan
	Warnings   []string
}

// Complete reports whether the plan installs every fixed agent and
// starter skill with nothing skipped. A real Run that returns without
// error and a Complete plan wrote and verified all seven agents and
// all eighteen skills; anything else is explicitly PARTIAL / INCOMPLETE.
func (p *Plan) Complete() bool {
	for _, a := range p.Agents {
		if a.Action == itemSkip {
			return false
		}
	}
	for _, s := range p.Skills {
		if s.Action == itemSkip {
			return false
		}
	}
	return true
}

// Result reports what a Run did.
type Result struct {
	DryRun  bool
	Plan    *Plan
	Written []string
	// Backups are the unique backup paths kept after a successful run
	// — agent files renamed to non-.md siblings and whole skill trees
	// renamed to unique siblings; every pre-existing byte survives in
	// them. On a failed run nothing is listed here: every backup
	// taken was restored (or kept and named in the error for manual
	// recovery).
	Backups []string
}

// Options configures one Run.
type Options struct {
	// KitRoot is the kit directory to compose from. It is re-validated
	// with agentkit/internal/kit before anything is planned or written.
	KitRoot string
	// GlobalRoot is the Claude Code user-level root (see GlobalRoot).
	GlobalRoot string
	// ProjectDir, when non-empty, is checked read-only for
	// project-level .claude configuration that would take precedence
	// over this user-level install; findings are reported as warnings
	// only. The project is never written.
	ProjectDir string
	// DryRun plans and checks everything but writes nothing.
	DryRun bool
	// Now is the clock for backup naming; nil uses time.Now. Backup
	// names embed the timestamp so repeated runs never collide.
	Now func() time.Time
	// Hook, when non-nil, is invoked before each write stage with
	// names "agent:<id>", "skill:<id>", "manifest:write", and "verify"
	// — only for items that are not skipped. The "manifest:write"
	// stage fires only when the run plans a manifest mutation (a fresh
	// manifest or at least one written agent). A non-nil error aborts
	// the run and triggers rollback and restore. It exists so tests
	// can exercise rollback deterministically.
	Hook func(stage string) error
}

// KitInvalidError reports that the kit failed validation; no planning
// or writing happened.
type KitInvalidError struct{ Problems []error }

func (e *KitInvalidError) Error() string {
	return fmt.Sprintf("invalid kit: %d problem%s", len(e.Problems), pluralS(len(e.Problems)))
}

// RefusedError reports why the run refused to install at all: the
// fixed kit mapping could not compose (a missing or invalid role or
// starter skill, a symlinked or malformed skill source, or a role
// granting a skill outside its mapped set). Nothing was written.
// Conflicts with EXISTING user-level state are not refusals under
// this installer's best-effort policy: they are planned per item as
// replace-with-backup or skip-with-reason.
type RefusedError struct{ Reasons []string }

func (e *RefusedError) Error() string {
	return fmt.Sprintf("refusing to install: %d reason%s", len(e.Reasons), pluralS(len(e.Reasons)))
}

// composeSource pairs one fixed role's loaded kit document with its
// mapping row, aligned one-to-one with the agent plans Run composes
// from them (both are appended together, and any refusal aborts
// before the pairing is used), so a replace whose model selection was
// preserved can re-compose the same agent's content after planning.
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

	// 1. The kit must validate before anything else happens.
	if problems := kit.Validate(opts.KitRoot); len(problems) > 0 {
		return nil, &KitInvalidError{Problems: problems}
	}

	// 2. Load the fixed roles and compose the agent files.
	var refused []string
	agents := make([]*AgentPlan, 0, len(fixedRoles))
	composed := make([]composeSource, 0, len(fixedRoles))
	for _, spec := range fixedRoles {
		role, err := loadRole(opts.KitRoot, spec)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		content, err := agentMarkdown(role, spec, modelInherit)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		agents = append(agents, &AgentPlan{
			ID:               spec.id,
			Description:      role.Description,
			Tools:            spec.tools,
			BehavioralSkills: role.Skills,
			PreloadSkills:    spec.preloadSkills,
			Model:            modelInherit,
			Source:           role.Path,
			Target:           filepath.Join(opts.GlobalRoot, "agents", spec.id+".md"),
			Content:          content,
		})
		composed = append(composed, composeSource{role: role, spec: spec})
	}

	// 3. Enumerate the starter skills from the kit.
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
	// The fixed mapping is a prerequisite, not a best-effort surface:
	// a kit that cannot compose the whole mapping is refused outright
	// rather than partially installed.
	if len(refused) > 0 {
		return nil, &RefusedError{Reasons: refused}
	}

	// 4. Decide, per item, what to do with existing user-level state:
	// replace-with-backup, create, or skip. Nothing here fails the
	// run; unsafe or ambiguous items are skipped and their reasons
	// are reported per item.
	warnings := planGlobalState(opts.GlobalRoot, stamp, agents, skills)

	// Planning may have preserved an existing agent's model selection:
	// an existing same-name file at a managed target with a valid model
	// (see planAgentsCategory) leaves that selection recorded on the
	// plan, and every other kit field must be refreshed around it.
	// Re-compose exactly those agents — the initial compose above
	// already proved these inputs compose, and a preserved "inherit"
	// needs no second pass — so the plan's content, dry-run and real
	// run alike, is exactly what the writer would write.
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

	// 5. Project overrides are warnings, never failures or writes.
	warnings = append(warnings, projectOverrideWarnings(opts.ProjectDir)...)

	plan := &Plan{
		KitRoot:    opts.KitRoot,
		GlobalRoot: opts.GlobalRoot,
		Agents:     agents,
		Skills:     skills,
		Warnings:   warnings,
	}
	if opts.DryRun {
		return &Result{DryRun: true, Plan: plan}, nil
	}

	// A plan where EVERY item is skipped — an unsafe anchor, most
	// commonly — has nothing to write, so the writer is never invoked:
	// a run that writes nothing over an unsafe anchor is the requested
	// best-effort skip, not a failure, and its reasons already say so.
	anyWrite := false
	for _, a := range plan.Agents {
		if !a.Skipped() {
			anyWrite = true
			break
		}
	}
	if !anyWrite {
		for _, s := range plan.Skills {
			if !s.Skipped() {
				anyWrite = true
				break
			}
		}
	}
	if !anyWrite {
		return &Result{Plan: plan}, nil
	}

	// 6. Write: agents, then skills, then the manifest, then verify.
	w := &writer{opts: opts, stamp: stamp}
	written, backups, err := w.writeAll(plan, man)
	if err != nil {
		return nil, err
	}
	return &Result{Plan: plan, Written: written, Backups: backups}, nil
}

// planGlobalState decides, per planned item, what the run does with
// existing user-level state: replace-with-backup, create, or
// skip-with-reason. All of it is read-only; nothing here fails the
// run. The decisions are written straight into the agent and skill
// plans, and the returned warnings cover existing state that may
// override or extend the install's behavior — none of it is ever
// modified.
//
// The anchor comes first and is absolute: when the root or its parent
// is a symlink, a non-directory, or uninspectable, EVERY item is
// skipped and nothing below the anchor is probed — resolving any path
// below a symlinked ancestor would follow the symlink and read
// whatever tree sits behind it, so the skip reasons name only the
// anchor itself. A symlinked or non-directory agents/ or skills/
// directory likewise skips its whole category (the other may proceed)
// without anything below it being read.
func planGlobalState(root, stamp string, agents []*AgentPlan, skills []*SkillPlan) (warnings []string) {
	if reason := anchorReason(root); reason != "" {
		skipAllAgents(agents, reason)
		skipAllSkills(skills, reason)
		return nil
	}

	// The agents category.
	agentsDir := filepath.Join(root, "agents")
	if reason := categoryReason(agentsDir, "user agents"); reason != "" {
		skipAllAgents(agents, reason)
	} else {
		planAgentsCategory(agentsDir, stamp, agents)
	}

	// The skills category.
	skillsDir := filepath.Join(root, "skills")
	if reason := categoryReason(skillsDir, "user skills"); reason != "" {
		skipAllSkills(skills, reason)
	} else {
		planSkillsCategory(root, skillsDir, stamp, skills)
	}

	// Existing state that may override or extend this install. None of
	// it is ever read for content or modified; only its existence is
	// reported so the user can review it.
	settingsPath := filepath.Join(root, "settings.json")
	if pathExists(settingsPath) {
		warnings = append(warnings, fmt.Sprintf("an existing %s is never read and never modified by this installer; its permission rules, hooks, and MCP servers apply to Claude Code sessions and sub-agents and may override or extend this install — review it before relying on this install", settingsPath))
	}
	if pluginsDir := filepath.Join(root, "plugins"); pathExists(pluginsDir) {
		warnings = append(warnings, fmt.Sprintf("a plugins directory exists at %s; plugin-provided agents, skills, and MCP servers may add to or override this install's behavior — it is never modified by this installer; review it before relying on this install", pluginsDir))
	}
	return warnings
}

// anchorReason reports why the user-level root — or its parent, the
// home directory in a real install — makes every write below it
// unsafe, or "" when the anchor is safe (a missing root is safe: the
// writer creates it after verifying its parent). It probes nothing
// below the anchor, so an unrelated tree behind a symlinked anchor is
// never read and its file names never reach the skip reasons.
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

// categoryReason reports why a category directory — agents or skills —
// makes its whole category unsafe to plan writes for, or "" when it is
// safe (missing is safe: the writer creates it under the verified
// root). A symlinked or non-directory category is skipped without
// anything below it being read.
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
			// The slot file that defines this very agent's name is
			// the one whose model selection must survive the replace.
			// The researcher's classifier already proved its model is
			// a safe selection; for the other six roles this is the
			// first and only model read. A file defining a DIFFERENT
			// name is not this agent's definition and never reaches
			// this gate.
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
			// The migration gate refused the existing file: the
			// researcher is skipped, the file stays live and
			// untouched, and no duplicate of the name is written.
			a.Action, a.Reason = itemSkip, reason
			continue
		}
		var backups []Backup
		if willReplace[a.ID] {
			backups = append(backups, Backup{Original: exact[a.ID], Backup: uniqueBackupPath(exact[a.ID], stamp)})
		} else if info, err := os.Lstat(exact[a.ID]); err == nil && !info.Mode().IsRegular() {
			// The scan is clean, so this is a real directory or
			// similar entry named like the target file: not a
			// regular agent file, so it is left untouched.
			a.Action, a.Reason = itemSkip, fmt.Sprintf("%s exists and is not a regular file; it is left untouched and this agent is not written over it", exact[a.ID])
			continue
		}
		if nested, ok := scan.byName[a.ID]; ok && nested != exact[a.ID] {
			if other, cross := owner[nested]; cross && other != a.ID {
				if !willReplace[other] {
					a.Action, a.Reason = itemSkip, fmt.Sprintf("%s defines name %q but is the managed target file of %q, which this run leaves untouched; writing this agent would leave two live definitions of the name, so it is left untouched too", nested, a.ID, other)
					continue
				}
				// The old definition of this agent's name sits at
				// another agent's managed target, and that agent's
				// own replace backs the file up exactly once: the
				// claim is dropped, never duplicated.
			} else if a.ID == RoleResearcher && classifyResearcherFile(nested) != researcherKitGenerated {
				// A same-name researcher definition anywhere else
				// in the tree gets the same certainty requirement:
				// a kit-generated one is migrated (renamed away with
				// its backup, exactly once, by this claim), and
				// anything else stays live and untouched — which
				// means the researcher cannot be written either,
				// because writing it would leave two live
				// definitions of the name.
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

// planSkillsCategory decides each skill against the skills directory.
// A missing skills/<id> is created fresh. An existing skills/<id> that
// is a real, fully inspectable directory is backed up WHOLE — renamed
// to a unique slot under <root>/.agentsync-backups/skills/, OUTSIDE
// the skills tree, so Claude Code's skill discovery never reads the
// backup's SKILL.md as a duplicate skill — and replaced with a fresh
// directory; content is never merged. A symlinked, non-directory, or
// not-fully-inspectable skills/<id> is left untouched, and only that
// skill is skipped. A replaceable skills/<id> is ALSO skipped and
// left untouched when the backup tree's own anchor — an existing
// .agentsync-backups, or its skills subdirectory, being a symlink,
// non-directory, or uninspectable — makes preserving it unsafe:
// nothing is ever renamed or created through an unsafe anchor, while
// creates, which need no backup, still proceed.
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

// readableFile reports whether path can be opened for reading. No
// content is read.
func readableFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return f.Close()
}

// uniqueBackupPath plans where a pre-existing path will be renamed: a
// sibling of path carrying the unique ".agentsync.backup.<stamp>.
// <attempt>" suffix, matching the OpenCode installer's backup naming.
// For an agent file the suffix guarantees the backup is never a ".md"
// file, so Claude Code's recursive agent scan never reads it as a
// duplicate definition. Existing names bump the attempt counter, so a
// backup slot is never planned twice; the gap between this check and
// the writer's rename is the irreducible TOCTOU residual, which the
// writer narrows again immediately before renaming.
func uniqueBackupPath(path, stamp string) string {
	for attempt := 1; attempt <= 999; attempt++ {
		candidate := backupName(path, stamp, attempt)
		if !pathExists(candidate) {
			return candidate
		}
	}
	// 999 backups of one path in a single second is pathological;
	// fall back to the last candidate rather than ever reusing a
	// taken name.
	return backupName(path, stamp, 999)
}

// backupName builds the unique backup sibling name for a pre-existing
// path about to be replaced: <original>.agentsync.backup.<stamp>.
// <attempt>.
func backupName(path, stamp string, attempt int) string {
	return fmt.Sprintf("%s.agentsync.backup.%s.%d", path, stamp, attempt)
}

// projectOverrideWarnings reports — without ever failing — project-level
// .claude configuration that takes precedence over the user-level
// agents this installer writes, for sessions started in that project.
// Under a project .claude verified to be a real directory, the
// project's agents directory is scanned recursively, read-only,
// never following symlinks, matching how Claude Code resolves
// project agents (by frontmatter name, wherever the file sits).
// When the project's .claude is itself a symlink or a non-directory,
// resolving any path below it would follow the symlink and read an
// unrelated tree, so nothing below it is inspected and one warning
// says so. Anything that cannot be scanned safely, and anything
// beyond this one directory, is surfaced as a warning instead;
// nothing found here is ever written.
func projectOverrideWarnings(projectDir string) []string {
	if projectDir == "" {
		return nil
	}
	var warnings []string
	// The project's .claude is the anchor for everything inspected
	// below it; only a real directory is safe to resolve paths
	// through.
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
	// The honest boundary of the check itself: only this directory was
	// inspected, read-only. Project .claude configuration elsewhere —
	// parent directories, other projects — plus the --agents flag and
	// managed policy are not detectable from here, and all of them can
	// override this install.
	warnings = append(warnings, fmt.Sprintf("only %s was checked, read-only: project .claude configuration elsewhere (parent directories, other projects), the --agents flag, and managed policy can define same-name agents or settings that take precedence over this install and are not detectable from here; none of it is ever modified by this installer", projectDir))
	return warnings
}

// agentsScanResult is what a recursive scan of an agents directory
// found.
type agentsScanResult struct {
	// byName maps each cleanly identified agent name to the path of
	// the file that defines it. Claude Code identifies agents by their
	// frontmatter name, not by filename, so this — not the file names —
	// is what collisions are checked against.
	byName map[string]string
	// dups maps every name defined at more than one path to all of its
	// paths. A duplicated name is an ambiguous identity: the caller
	// skips the agent that would claim it — or ignores it, when no
	// mapped agent claims that name — instead of guessing which
	// definition is authoritative.
	dups map[string][]string
	// problems are entries whose identity could not be determined
	// safely: unreadable files, malformed or nameless frontmatter, or
	// symbolic links (files or directories) that were not followed.
	// Every message quotes no file content, only paths and reasons.
	problems []string
}

// scanAgentsDir walks an agents directory recursively, read-only,
// never following symbolic links, and identifies every .md agent
// definition by its frontmatter name. Non-.md files are not agent
// definitions and are ignored. An entry that cannot be identified
// safely is reported as a problem rather than guessed past. Not
// following symbolic links covers the directory's own entries, not
// the path to it: resolving a path still follows intermediate
// symlinks, so callers must only invoke this under an anchor already
// verified to be real directories — planGlobalState and
// projectOverrideWarnings both gate on that before calling.
func scanAgentsDir(dir string) *agentsScanResult {
	res := &agentsScanResult{byName: make(map[string]string)}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == dir {
				// Nothing installed yet: a missing tree is a clean tree.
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
			// Never follow a symlink: whatever defines an agent behind
			// one cannot be inspected safely, so its identity is
			// unknown and the caller must skip every agent (user root)
			// or warn (project root).
			res.problems = append(res.problems, fmt.Sprintf("%s is a symbolic link; not followed, so any agent defined through it is unknown", path))
			return nil
		}
		if info.IsDir() {
			return nil // WalkDir descends into real directories on its own.
		}
		if !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil // only .md files are agent definitions
		}
		name, nerr := agentName(path)
		if nerr != nil {
			res.problems = append(res.problems, nerr.Error())
			return nil
		}
		if prev, ok := res.byName[name]; ok {
			// A second definition of the same name: the identity is
			// ambiguous, so record every path instead of guessing
			// which one is authoritative. The caller decides — skip
			// the agent that would claim this name, or ignore the
			// ambiguity entirely when no mapped agent claims it.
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

// agentModel reads one existing agent file's frontmatter model
// selection. It mirrors agentName's discipline: parsing is lenient
// about unknown fields but strict about the one field it reads, every
// failure mode is reported as a problem phrase rather than guessed
// past, and no problem ever quotes the file's content. The caller
// invokes this only under the already-verified agents anchor, on a
// regular file the preflight scan already read cleanly; a read or
// parse that fails anyway is the same fail-closed answer.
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

// frontmatterModelSelection extracts the model value from parsed
// frontmatter text and reports whether it is a safe, unambiguous
// Claude Code model selection. It reads the decoded mapping directly,
// the same way agentName reads the name: no key is a missing
// selection, a duplicated key is ambiguous, only a plain string
// scalar is a selection (a merge key or alias never resolves to one),
// and the value itself must pass modelSelectionProblem. The value is
// validated for safety, never for membership: Claude Code documents
// "inherit" and concrete model identifiers, and this kit pretends no
// enumeration of them.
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

// modelSelectionProblem reports why value is not a safe, unambiguous
// Claude Code model selection, or "" when it is one. Safety here is
// structural, not enumerative: a selection is a single-line identifier
// — non-empty, free of whitespace and control characters, and short
// enough to be an identifier rather than a blob. Nothing about the
// value's membership in Claude's model set is claimed or checked; the
// preserved value is re-emitted through the YAML composer, which
// quotes whatever needs quoting, so a safe value can never corrupt
// the composed file.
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
	// stamp names this run's backup slots.
	stamp string
	// ownFiles are created files in creation order.
	ownFiles []string
	// ownDirs are created directories in parent-first order. An entry
	// leaves the list only when a rollback restore has renamed the
	// pre-existing tree back over that slot: the path is then
	// pre-existing again, restored via takenBackups, never removed as
	// this run's.
	ownDirs []string
	// reservedSlots are FILE backup slots this run has claimed
	// exclusively (an empty placeholder file, owned by this run) but
	// not renamed onto yet. The moment a slot's rename succeeds it
	// leaves this list — the path then holds pre-existing content and
	// is restored via takenBackups, never removed as this run's own.
	// On failure every remaining entry is an empty placeholder file
	// this run created, so the unwind removes it. Directory backup
	// slots are never pre-created and never appear here: a directory
	// rename cannot overwrite content (it fails unless the slot is
	// free or an empty directory), so no placeholder is needed.
	reservedSlots []string
	// takenBackups are the pre-existing paths renamed away this run,
	// in take order; on failure they are restored most recent first.
	takenBackups []Backup
}

// writeAll performs the planned writes in order — agents, then skills,
// then the install manifest — skipping every item planned as a skip,
// and verifies every created path. On error the deferred unwind removes
// only this run's new paths, restores every pre-existing path renamed
// to a backup (most recent first), and restores or removes the
// manifest this run wrote; a restore that cannot complete keeps the
// backup and names both paths for manual recovery.
func (w *writer) writeAll(plan *Plan, man *manifestWrite) (written []string, backups []string, err error) {
	var mst *manifestState
	defer func() {
		if err == nil {
			return
		}
		err = w.rollbackAndRestore(err, mst)
	}()

	// Close the plan-to-write window for the most dangerous swaps:
	// the root — or its parent, the home directory — turning into a
	// symlink or non-directory between planning and writing. Every
	// mutation re-runs the same check.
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
		if skill.Action == itemSkip {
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
	// The manifest is written after every harness-facing asset, so a
	// failure in any of those never leaves a manifest claiming files
	// that do not exist; its own failure rolls the whole run back.
	if man != nil {
		if err = w.hook("manifest:write"); err != nil {
			return nil, nil, err
		}
		if mst, err = w.writeManifestFile(man); err != nil {
			return nil, nil, err
		}
	}
	if err = w.hook("verify"); err != nil {
		return nil, nil, err
	}
	if err = w.verifyAll(man); err != nil {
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

// backupFiles renames each pre-existing agent file to its unique
// non-.md backup sibling. Each rename is re-verified against what
// planning saw immediately before it happens, and its slot is claimed
// exclusively first, so a slot that was taken since planning gets a
// fresh unique name instead of ever being overwritten.
func (w *writer) backupFiles(backups []Backup) error {
	for _, b := range backups {
		// Agent backups are siblings of the original, so the retry
		// candidates come from the original path itself.
		if err := w.renameToBackup(b.Original, b.Backup, b.Original, false); err != nil {
			return err
		}
	}
	return nil
}

// backupDir renames an existing skill directory WHOLE to its unique
// slot under <root>/.agentsync-backups/skills/ — OUTSIDE the skills
// tree, so Claude Code's skill discovery never reads the backup's
// SKILL.md — every file inside, extras included, preserved by the
// rename. The slot's parent chain is created with the same
// one-level-at-a-time, never-through-a-symlink checks as every other
// directory this run creates. The slot itself needs no placeholder —
// a directory rename can never overwrite content — so the rename
// itself is the atomic claim (see renameDirToBackup).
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
	// The slot now holds pre-existing content: it is the backup, not
	// this run's own placeholder, so it leaves the reserved list and
	// is recorded for restore instead.
	w.untrackReserved(slot)
	w.takenBackups = append(w.takenBackups, Backup{Original: original, Backup: slot})
	return nil
}

// renameDirToBackup renames a real directory to its planned unique
// backup slot with NO placeholder: rename(2) onto an existing path
// fails unless the path is an empty directory, so a directory rename
// can never overwrite content — the rename itself is the atomic
// claim. planned is tried first, so a real run matches its dry-run;
// a slot taken since planning, or by a concurrent writer in the
// verify-to-rename gap — where a platform that replaces empty
// directories could clobber only the empty directory itself, never
// content — costs the next numbered candidate instead.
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
			continue // taken since planning: never overwrite it.
		}
		if err := os.Rename(original, slot); err != nil {
			if pathExists(slot) {
				continue // taken in the verify-to-rename gap.
			}
			return fmt.Errorf("backing up %s up to %s: %v", original, slot, err)
		}
		w.takenBackups = append(w.takenBackups, Backup{Original: original, Backup: slot})
		return nil
	}
}

// claimFileSlot exclusively claims the slot a pre-existing file will
// be renamed onto: planned is tried first (a real run matches its
// dry-run), then the base's numbered candidates. The claim is an
// empty file created with O_CREATE|O_EXCL — atomic and no-clobber —
// because rename(2) silently replaces an existing file: the
// placeholder makes the following rename able to replace only this
// run's own known-empty file, never something pre-existing. The
// placeholder is owned by this run; a rename that never happens
// leaves it to the unwind, which removes it as this run's own.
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
		// Taken since planning, or by a concurrent writer: never
		// overwrite it — try the next candidate.
	}
}

// untrackReserved drops a claimed slot from the reserved list without
// touching the filesystem: used when the slot's rename succeeded and
// the path stopped being this run's empty placeholder.
func (w *writer) untrackReserved(slot string) {
	for i, s := range w.reservedSlots {
		if s == slot {
			w.reservedSlots = append(w.reservedSlots[:i], w.reservedSlots[i+1:]...)
			return
		}
	}
}

// unreserve removes a claimed placeholder after a failed rename: it is
// this run's own empty slot, so removing it can never lose anything.
// A removal that itself fails keeps it tracked, and the unwind reports
// it as a leftover.
func (w *writer) unreserve(slot string) {
	if err := os.Remove(slot); err != nil && !os.IsNotExist(err) {
		return
	}
	w.untrackReserved(slot)
}

// checkAnchorAt verifies that the parent of path is a real directory
// and re-verifies the user-level root and its parent — the same
// checks createFile makes — immediately before a rename mutation at
// path. Unlike ensureParent it never creates anything: the parent of
// a pre-existing path must already exist.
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

// ensureParent refuses to write through an existing symlink or
// non-directory, and creates the missing directory chain one level at
// a time, bounded by the user-level root: nothing outside it is ever
// created, every created level is re-checked, and a symlinked or
// non-directory ancestor (including the home directory itself) fails
// closed. On the existing-directory path a real final directory is
// not enough: Lstat checks only the last path component, so the root
// and its parent are re-verified per write — an ancestor swapped to a
// symlink between writes, with a decoy tree behind it, is caught here
// rather than written through, to the extent path checks allow. The
// gap between this re-check and the file creation is the irreducible
// residual; no race-free guarantee is claimed.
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

// checkRoot re-verifies the user-level root — and, just as important,
// its parent (the home directory in a real install) — because a
// symlinked parent would silently redirect every write through it
// even when a path below it lstats as a real directory. A missing
// root is fine — ensureDir creates it with the parent verified as a
// real directory too. This is re-run before every write: each check
// narrows the mid-run swap window to the gap between the check and
// the file creation, which is the best path checks can promise — no
// race-free or atomic guarantee is claimed.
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

// ensureDir creates the missing directory chain from the user-level
// root down to dir, one level at a time. Unlike os.MkdirAll it never
// follows a symbolic link and never creates anything above the root
// (the root itself it may create, after verifying that the root's
// parent — the home directory in a real install — is a real
// directory), and it re-checks every parent immediately before
// creating under it and every new directory immediately after: a
// symlink or non-directory anywhere in the chain — the home directory
// itself included — fails closed, and a mid-run swap fails closed to
// the extent path checks allow.
func (w *writer) ensureDir(dir string) error {
	root := w.opts.GlobalRoot
	if dir != root && !strings.HasPrefix(dir, root+string(filepath.Separator)) {
		return fmt.Errorf("refusing to create %s: it is outside the user-level root %s", dir, root)
	}

	// Collect the missing chain, child first, stopping at the root.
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
			// The root itself is missing, so its parent — the home
			// directory — is the anchor the root would be created in.
			// It must be a real directory: a symlinked or non-directory
			// anchor fails closed rather than letting the root be
			// created through or beside it.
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

	// Create the chain one level at a time, top down. os.MkdirAll
	// would follow a symlinked ancestor swapped in mid-run; these
	// per-level checks refuse that to the extent path checks allow.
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
				// Created concurrently between the check and the Mkdir:
				// accept only a real directory this run did not create;
				// anything else is ambiguous and fails closed.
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

// rollbackAndRestore unwinds a failed run in four phases: (1) the
// files this run created are removed first — never forced; removal
// failures are reported as leftovers — which frees the original slots
// this run wrote over; (2) every pre-existing path renamed to a backup
// is renamed back, most recent first, including out of the run-created
// backup tree, so a slot this run's own fresh directory still occupies
// is freed first (that directory is this run's — its files are already
// gone) — and a restore that succeeds drops that slot from the
// run-created list, so the pre-existing tree it put back there is
// never removed as this run's; (3) backup FILE slots this run claimed
// but never renamed onto
// are removed — they are this run's own empty placeholder files; a
// directory slot is never pre-created, so there is nothing to remove;
// (4) the
// directories this run created are removed last, in reverse order — by
// then a run-created backup parent (.agentsync-backups/skills) is
// empty unless a restore failed, which is reported, never forced. A
// restore that cannot complete — the original slot is occupied by
// something this run did not create, or the rename fails — never
// clobbers anything: the backup is kept and both paths are named in
// the error for manual recovery.
func (w *writer) rollbackAndRestore(err error, mst *manifestState) error {
	// The manifest was written after every other asset, so it unwinds
	// first: a manifest this run created is removed, and one it
	// replaced is restored byte-identically from the planning-time
	// original. A restore that cannot complete is named, never forced.
	// The .orchestra directory this run may have created is tracked in
	// ownDirs and removed by the directory sweep below once it is
	// empty.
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
			// This run's own fresh directory sits over the original
			// slot (created after the old tree was renamed away);
			// its files were removed in phase 1, so what remains is
			// this run's own empty directory. Removing it is safe —
			// it is this run's — and frees the slot for the
			// pre-existing tree.
			if rerr := os.Remove(b.Original); rerr != nil && !os.IsNotExist(rerr) {
				manual = append(manual, fmt.Sprintf("%s kept at %s — this run's directory over the original slot could not be removed, restore it by hand", b.Original, b.Backup))
				continue
			}
		}
		if rerr := os.Rename(b.Backup, b.Original); rerr != nil {
			manual = append(manual, fmt.Sprintf("%s kept at %s: restoring it failed: %v", b.Original, b.Backup, rerr))
			continue
		}
		// The restore put the pre-existing tree back over the
		// original slot, so that path is no longer the replacement
		// directory this run created over it: drop it from the
		// run-created list, or phase 4 would remove the restored
		// pre-existing directory (or report it as a leftover). The
		// failure paths above keep it tracked, staying fail-closed.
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

// ownsDir reports whether path is a directory this run created and
// tracked as its own.
func (w *writer) ownsDir(path string) bool {
	for _, d := range w.ownDirs {
		if d == path {
			return true
		}
	}
	return false
}

// untrackOwnDir drops path from the run-created directory list
// without touching the filesystem: a rollback restore has just
// renamed the pre-existing tree back over that slot, so the path is
// pre-existing again and must never be removed as this run's. A path
// that was never tracked — a restored file, or a directory this run
// did not create — changes nothing.
func (w *writer) untrackOwnDir(path string) {
	for i, d := range w.ownDirs {
		if d == path {
			w.ownDirs = append(w.ownDirs[:i], w.ownDirs[i+1:]...)
			return
		}
	}
}

// rollbackFiles removes only the files this run created, newest
// first. Removal failures (permissions, a file made undeletable by
// someone else) are reported as leftovers instead of being forced.
// It runs before any backup restore, so an original slot occupied by
// one of this run's files is free again before the pre-existing file
// is renamed back into it.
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

// rollbackDirs removes only the directories this run created, child
// first. It runs AFTER the backup restores, so a run-created backup
// parent (.agentsync-backups/skills) is empty by then unless a
// restore failed — which rollbackAndRestore reports, never forces.
// A directory made non-empty by someone else is reported as a
// leftover instead of being forced.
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

// verifyAll re-checks every path this run created: each must exist, be
// the kind of file this run wrote, and not be a symlink. When the run
// wrote the install manifest, the file is re-read and strictly
// re-decoded and its records must equal exactly what the run planned
// to record. This catches a pathological race between planning and
// verification; a failure triggers full rollback.
func (w *writer) verifyAll(man *manifestWrite) error {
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
		// The manifest must still decode strictly and hold exactly the
		// records this run planned — anything else raced in and fails
		// the whole run, triggering the rollback above.
		m, raw, err := installmanifest.Load(w.opts.GlobalRoot)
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

// renameFileAtomic writes data to a unique O_EXCL temp file next to
// path and renames it into place, preserving mode — the same
// write-temp-then-rename shape the OpenCode installer uses for
// replacements. Nothing observes a half-written file; the original
// survives any failure before the rename. No atomicity beyond the
// rename itself is claimed.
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
	// root is the user-level root the manifest lives under.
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
// for the rollback.
type manifestState struct {
	path     string
	existed  bool
	original []byte
	mode     os.FileMode
}

// knownFixedAgent reports whether id is one of this installer's fixed
// role IDs — the only agent IDs a manifest under a Claude Code root may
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
//     installer's fixed roles, or a path other than agents/<id>.md is
//     foreign state and refuses the run the same way.
//   - Claude records ONLY the agents this run actually writes —
//     itemCreate and itemReplace. There is no no-op seeding here: a
//     skipped agent's prior record is preserved verbatim, and a run
//     whose every item is skipped plans no manifest write at all.
//   - The final record set is emitted in the fixed roles' install
//     order. When that set equals what the existing manifest already
//     holds, the run stores nothing.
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

// roleFrontmatter is the frontmatter schema of roles/*.md. It mirrors
// the kit package's schema (agentkit/internal/kit), which has already
// validated the file before this package loads it; the local copy keeps
// this package self-contained and its decoding strict.
type roleFrontmatter struct {
	Name         string   `yaml:"name"`
	Description  string   `yaml:"description"`
	ModelTier    string   `yaml:"model_tier"`
	Capabilities []string `yaml:"capabilities"`
	Skills       []string `yaml:"skills"`
}

// roleDoc is one of the fixed roles with everything the installer needs
// from its kit file.
type roleDoc struct {
	// Path is the file path relative to the kit root, e.g. roles/maestro.md.
	Path string
	// ID is the fixed role ID the file must declare.
	ID string
	// Description is the role frontmatter description, reused verbatim as
	// the Claude Code agent description.
	Description string
	// Skills are the role frontmatter skill references, preserved as
	// behavioral commitments only.
	Skills []string
	// Body is the role markdown body after the frontmatter block.
	Body string
}

// splitFrontmatter splits a markdown file into its YAML frontmatter
// block and body. The file must start with a "---" line and close the
// block with another "---" line on its own. This mirrors the kit
// package's rules.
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

// decodeStrict decodes YAML into out, rejecting unknown fields so a role
// file that has grown fields this installer does not know about fails
// loudly instead of being half-read.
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

// loadRole reads and validates the kit's roles/<id>.md for one fixed
// role. The kit has already passed kit.Validate; this re-checks the
// parts the installer depends on (name match, non-empty description and
// body, and that every skill the role references is inside the
// installer's mapping for that role).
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
			return nil, fmt.Errorf("%s: role grants skill %q, but this installer maps %s for %s and preloads skills only per that mapping (maestro preloads only context-task, the eight product-management skills, and commit-pr; the researcher preloads only web-research, docs-research, papers-research; every other child preloads nothing), so the install refuses rather than silently dropping or granting it — keep any other grant behavioral, administered by maestro's reconciled task spec", rel, skill, skillListOrNone(spec.allowedRoleSkills), spec.id)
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

// skillFile is one file of a starter skill directory.
type skillFile struct {
	// Rel is the path relative to the skill directory, e.g. SKILL.md.
	Rel string
	// Mode is the source file's permission bits, preserved on copy.
	Mode os.FileMode
}

// skillFiles lists every regular file under root/skills/<id>, relative
// to that directory, descending into real subdirectories so nested
// skill assets are copied too. The skill directory itself must be a
// real directory, never a symbolic link; symbolic links and other
// non-regular entries anywhere inside are refused so the copy can
// never write through or outside the user-level root; and SKILL.md
// must sit at the skill directory's root — a nested SKILL.md does not
// satisfy that requirement.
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
			// A real subdirectory: WalkDir descends into it, and its
			// nested assets are copied like any other skill file.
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

// boundariesSection is appended to every generated agent body. It
// states the honest relationship between the generated frontmatter and
// the role text — for Claude Code that is an availability bound, the
// opposite of a hard sandbox claim — with a skills bullet that matches
// what this specific agent's frontmatter actually leaves available:
// the no-preload children bullet, maestro's all-tools bullet, the
// researcher's preload bullet, or the builder's skill-tool bullet —
// availability with no preload, its use behavioral. The kit's
// AGENTS.base.md is deliberately NOT composed into the body, mirroring
// the OpenCode installer: its verification section conflicts with the
// role and operator validation ownership despite the builder and
// validator now carrying Bash.
func boundariesSection(spec roleSpec) string {
	skills := `- This frontmatter does not include Claude Code's
  skill-invocation tool and preloads nothing, so skills installed
  beside this agent are neither granted nor invocable as skills from
  this agent. They remain readable as plain files through Read.`
	if spec.tools == "" {
		// Only maestro omits the tools line, and only maestro leaves
		// every tool available; the bullet states both exactly.
		skills = fmt.Sprintf(`- This frontmatter leaves every tool available, including
  Claude Code's skill-invocation tool, and it preloads
  %q through the documented skills field — an actual, explicit grant
  for this agent. Skills installed beside this agent but not
  preloaded remain invocable from this agent; treating them as
  grant-only is this role's discipline, not a technical restriction
  this file enforces.`, strings.Join(spec.preloadSkills, ", "))
	} else if spec.id == RoleBuilder {
		// Only the builder reaches this branch: a bounded tools line
		// that INCLUDES the skill-invocation tool and preloads
		// nothing. The bullet states that combination honestly —
		// broad technical reachability, zero grants, behavioral use
		// bounded to what maestro's task spec grants.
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

// maestroValidationNote is appended only to the generated maestro. The
// neutral role text preserved above contains verification
// instructions — running Make verification targets and similar — but
// the operator rule for this integration is absolute: the user owns
// ALL validation, and no agent ever executes Bazel, Gazelle,
// formatting, linting, tests, or anything that invokes them. This
// harness-specific note supersedes those instructions explicitly, in
// the artifact itself. It is a prompt-level override of preserved role
// text, and it says so.
const maestroValidationNote = `
---

## Harness-specific override: validation belongs to the user

The role text above includes verification instructions — running
Make verification targets, go vet, go test, or any wrapper or command
that invokes Bazel, Gazelle, formatting, or linting. For this Claude
Code install those instructions are superseded: the user owns ALL
validation. No agent — this one included, and not via a delegated
sub-agent either — executes Bazel, Gazelle, format, lint, tests, or
any wrapper or Make target that invokes them. This agent's
verification duty is to review work products read-only and to hand
the user the exact commands to run itself. Where the role text above
says to run verification, this section wins for this harness.
`

// scoutShellNote is appended only to the generated scout. The
// neutral role text preserved above promises read-only shell
// investigation, but this install's guardrail grants the scout no
// shell tool; the operator rule additionally reserves ALL
// validation for the user. Both gaps are stated here, in the
// artifact itself, with the redirection for maestro — instead of
// letting the role text silently promise capabilities this
// harness-specific install does not provide. The text is the
// previous researcher note, transferred VERBATIM: the scout
// inherits the old researcher's exact role in maestro's crew, and
// the previous install generated this note at the researcher's
// target — which is why it is also half of the legacy migration
// fingerprint (see legacyResearcherTail).
const scoutShellNote = `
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

// validatorShellNote is appended only to the generated validator.
// The neutral role text preserved above promises one approval of
// the whole check list, then conditional execution of only the
// approved checks; this install
// grants the Bash tool, but as a coarse availability bound only —
// never per-command or approval enforcement — and the operator rule
// still reserves ALL validation for the user: no agent — this one
// included, and not via a delegated sub-agent either — executes
// Bazel, Gazelle, format, lint, tests, or any wrapper or Make
// target that invokes them. In this harness the validator vets and
// proposes the exact commands, interprets user-provided results, and
// never runs the user's validation suite itself. No previous
// installer version generated a validator file, so nothing is
// pinned against these bytes: unlike the scout's and researcher's
// notes it is part of no migration fingerprint.
const validatorShellNote = `
---

## Harness-specific caveats: Bash is conditional, and validation belongs to the user

The role text above describes one approval of the whole check
list, then conditional execution of only the approved checks.
Under this install the "Bash" in the tools line
above is a coarse availability bound only: whether a command
can run at all, and whether anyone is asked first, follow the
session's existing permission rules — this file never modifies
them — so no particular prompting or execution behavior is
guaranteed, and the list's one approval never overrides them.
And by the operator rule for this integration, no agent — this
one included, and not via a delegated sub-agent either —
executes Bazel, Gazelle, format, lint, tests, or any wrapper or
Make target that invokes them: the user owns ALL validation. Do
the verification duty read-only instead: derive the exact check
list, propose the whole list for the user's one approval, and
when the user supplies results, interpret them and report the
per-check verdicts as user-provided evidence. Where the role
text above says to run a check, this section bounds how it may
run for this harness.
`

// builderShellNote is appended only to the generated builder. The
// neutral role text above describes the builder's approval-gated,
// filesystem-only shell; this install grants the Bash tool, but as
// a coarse availability bound only — never per-command or approval
// enforcement — so the note states what the tools line cannot: every
// filesystem command still needs the user's explicit approval, one
// call at a time with no carryover, with every touched path inside
// the ownership maestro confirmed, and a halt and report whenever
// that approval or that containment cannot be ensured. The operator
// rule still reserves ALL validation for the user: no agent — this
// one included, and not via a delegated sub-agent either — executes
// Bazel, Gazelle, format, lint, tests, or any wrapper or Make target
// that invokes them. No previous installer version wrote a builder
// note, so nothing is pinned against these bytes: like the
// validator's note it is part of no migration fingerprint.
const builderShellNote = `
---

## Harness-specific caveats: Bash is per-call approval, and validation belongs to the user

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
the operation through another tool. And by the operator rule for
this integration, no agent — this one included, and not via a delegated
sub-agent either — executes Bazel, Gazelle, format, lint, tests, or any
wrapper or Make target that invokes them: the user owns ALL validation,
and this agent hands the exact commands to the user instead of running
them. Where the role text above bounds its shell, this section bounds
how it may run for this harness.
`

// priorResearcherTail is the FROZEN, byte-exact tail — everything
// the PREVIOUS version of this installer composed after the role
// body of the current-shape researcher: the availability-boundaries
// section with the researcher's preload bullet, followed by the
// researcher's former paper-workflow caveat — the exact text
// researcherShellNote carried while the role still demanded an
// explicit approval for every draft access, before the draft
// workflow became pre-approved by the user's standing instruction.
// It exists for the same reason legacyResearcherTail and
// formerResearcherTail do: edits to the live composition must never
// silently alter what recognition matches, so a researcher file the
// preceding version generated stays kit-generated and migrates
// through the ordinary replace-with-backup path instead of failing
// closed as ambiguous. No live composition writes these bytes
// anymore, so like the former tail it cannot be pinned against
// one; the classifier test exercises it as the byte-exact stand-in
// for that generation, and its boundaries half is pinned against
// the live researcher boundaries, which the draft-workflow change
// left untouched.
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

// formerResearcherTail is the FROZEN, byte-exact tail — everything
// the PREVIOUS version of this installer composed after the role
// body of the current-shape researcher (the generation with the
// skills key, before the paper workflow extended the note): the
// availability-boundaries section with the researcher's preload
// bullet, followed by the researcher's former no-shell caveat — the
// exact text researcherShellNote carried before the paper-workflow
// paragraphs were added. It exists for the same reason
// legacyResearcherTail does: edits to the live composition must
// never silently alter what recognition matches, so a researcher
// file the previous version generated stays kit-generated and
// migrates through the ordinary replace-with-backup path instead of
// failing closed as ambiguous. No live composition writes these
// bytes anymore, so unlike the legacy tail it cannot be pinned
// against one; the classifier test exercises it as the byte-exact
// stand-in for that generation, and its boundaries half is pinned
// against the live researcher boundaries, which the paper-workflow
// change left untouched.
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

// legacyResearcherTail is the FROZEN, byte-exact tail — everything
// this installer composes after the role body — of the researcher
// file the PREVIOUS installer version generated: the
// availability-boundaries section as the no-preload children bullet
// rendered it, followed by the old researcher no-shell caveat, the
// text now transferred verbatim to the scout. It is the robust half
// of the migration fingerprint: the previous install wrote it at
// agents/researcher.md, its bytes never change, and edits to the
// live composition must never silently alter what this constant
// matches. It is pinned against the live scout composition by test
// (the scout's boundaries and note are the old researcher's), so a
// divergence is a deliberate, test-flagged act rather than drift.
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

// generatedResearcherFrontmatter is the closed frontmatter shape of a
// researcher file this kit's installer generated — any previous
// version's or this one's. Strict decoding turns any field the
// composer never writes, and any user addition, into a failed match;
// the skills field splits the generations: the legacy researcher
// preloaded nothing, so the composer wrote no skills key, while the
// current-shape researcher — every version's from the former
// generation onward, this one's included — preloads exactly its
// three mapped research skills, with
// the tools line and the composed tail naming which version wrote
// the file. The model field is required to be PRESENT so the
// strict decode accepts the composed shape at all, but its VALUE is
// deliberately not pinned here: it is the one field a user may edit
// in generated output — a reinstall preserves it — so it is validated
// separately as a safe selection (frontmatterModelSelection), never
// checked against a list.
type generatedResearcherFrontmatter struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Tools       string   `yaml:"tools"`
	Skills      []string `yaml:"skills"`
	Model       string   `yaml:"model"`
}

// researcherFileKind is what one existing agent file is, measured
// against the researcher shapes this kit's installer generates.
type researcherFileKind int

const (
	// researcherForeign does not define the name "researcher"; the
	// researcher migration gate does not apply to it, and the file
	// stays under the plain best-effort replace policy for its slot.
	researcherForeign researcherFileKind = iota
	// researcherKitGenerated is identified with certainty as a
	// researcher this kit's installer generated — a researcher file
	// any generation of this composer wrote, from the previous
	// install's legacy researcher through the preceding versions'
	// current shapes to this installer's own current output.
	// Replacing it is the migration, through the ordinary
	// replace-with-backup path.
	researcherKitGenerated
	// researcherCustom defines the name "researcher" but is not
	// identified with certainty as kit-generated — hand-written,
	// customized, or ambiguous. It is never silently replaced.
	researcherCustom
)

// classifyResearcherFile reads one existing agent file and reports
// which researcher shape it is. Recognition is byte-level on every
// part the installer composes: the frontmatter must strictly decode
// to exactly the generated shape — name "researcher", a non-empty
// description, a model value that is a safe selection (the ONE
// field recognition does not pin: a reinstall preserves it, so
// "inherit" and a concrete model identifier are both recognized),
// and a skills key only where the composer writes one — and the
// file must end with the exact composed tail of its generation,
// carrying the tools line that generation's composer wrote: the
// frozen legacy fingerprint with the former read+web line for the
// previous install's subagent researcher, the frozen former tail
// with the same line for the paper-workflow predecessor's current
// shape, the frozen prior tail with the read+web+write line for
// the version whose note still demanded an approval per draft
// access, and the live composition with the same line for this
// installer's own. The description and the role body are
// kit-sourced, and the old kit version cannot be known from
// here, so they are deliberately not fingerprinted: a file matching
// every installer-composed byte — differing, if at all, only in
// its validated model value — is, to the limit any fingerprint can
// prove, the installer's own output, and anything else — a moved
// note, an edited tools line, an added frontmatter field, a
// truncated tail, a tail or tools line from the wrong generation,
// a missing, malformed, or unsafe model value — fails closed as
// researcherCustom, never guessed past. The caller invokes this only
// under the already-verified agents anchor, on a regular file the
// preflight scan already read cleanly; a read that fails anyway is
// the same fail-closed answer.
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
	// The model value is the one byte recognition does not pin: every
	// composer generation always wrote a model, and the kit preserves
	// the user's selection on reinstall, so any SAFE selection —
	// "inherit" or a concrete identifier — keeps the file
	// kit-generated. A missing, malformed, or unsafe value is not
	// anything any composer ever wrote, so it fails closed.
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
		// The legacy generation: the former subagent researcher, with
		// the former read+web tools line and the frozen legacy tail.
		// That line is now the scout's — the old researcher became
		// the scout — which is why the check reads toolsScout.
		if fm.Tools == toolsScout && strings.HasSuffix(content, legacyResearcherTail) {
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
	if fm.Tools == toolsResearcher && strings.HasSuffix(content, currentResearcherTail()) {
		return researcherKitGenerated
	}
	return researcherCustom
}

// currentResearcherTail is the exact tail this installer composes
// after the role body of the global researcher: the availability
// boundaries with the researcher's preload bullet, then the
// researcher's no-shell and paper-workflow caveat. It is derived
// from the live composition, not frozen, so recognition of this
// installer's own current output always follows the code that
// actually writes it; the immediately preceding version's tail is
// frozen in priorResearcherTail, and the pre-paper-workflow
// generation's in formerResearcherTail.
func currentResearcherTail() string {
	return boundariesSection(specForID(RoleResearcher)) + researcherShellNote
}

// specForID returns the fixed mapping row for one role ID; the
// classifier uses it to re-derive the exact preload list this
// installer writes for the researcher.
func specForID(id string) roleSpec {
	for _, spec := range fixedRoles {
		if spec.id == id {
			return spec
		}
	}
	return roleSpec{id: id}
}

// sameSkillList reports whether two skill lists are equal in order
// and content.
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

// quotedList renders each value as a quoted scalar, comma-separated,
// matching how the composed notes name preloaded skills.
func quotedList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, v := range values {
		quoted = append(quoted, fmt.Sprintf("%q", v))
	}
	return strings.Join(quoted, ", ")
}

// agentMarkdown composes one Claude Code agent markdown file: YAML
// frontmatter with the fields name, description, tools (only when the
// role maps to an explicit allowlist), skills (only when the role maps
// to a preload — maestro's context-task, eight product-management
// skills, and commit-pr, and the researcher's three research
// skills, actual per-agent grants), model — in that order —
// followed by the role body, the availability boundaries note, and
// the role's harness-specific notes: the maestro validation override,
// the scout's transferred no-shell caveat, the researcher's no-shell
// caveat, which names no maestro and no child relation, the builder's
// per-call filesystem-shell caveat, and the validator's
// conditional-Bash caveat. No
// neutral kit role fields (model_tier, capabilities) and no OpenCode
// permission list are ever written. The model argument is Claude
// Code's documented "inherit" for a fresh compose, or the preserved
// selection of an existing same-name file for a reinstall's
// re-compose (see planAgentsCategory); it must already be a
// validated selection — this function composes, it never validates,
// enumerates, or invents a model.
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

// strSeq builds a YAML sequence node of string scalars.
func strSeq(values []string) *yaml.Node {
	seq := &yaml.Node{Kind: yaml.SequenceNode}
	for _, v := range values {
		seq.Content = append(seq.Content, strScalar(v))
	}
	return seq
}

// strScalar builds a YAML string scalar node.
func strScalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

// appendPair appends a key/value pair to a YAML mapping node. Node-based
// emission preserves this exact order; Go maps would sort it away.
func appendPair(m *yaml.Node, key string, val *yaml.Node) {
	m.Content = append(m.Content, strScalar(key), val)
}

// normalizeBody trims leading blank lines from a role body and
// guarantees a single trailing newline.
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

// Describe renders the plan deterministically: the validated kit, the
// user-level root, every agent with its action (create, replace with
// its backups, or skip with its reason), its tools bound, its model
// (the documented "inherit" for a fresh compose, or the preserved
// selection of the file being replaced), and its skills preloaded,
// every skill with its action and target path, the settings and
// invocation facts, and every warning.
func (p *Plan) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "kit:      %s (validated)\n", p.KitRoot)
	fmt.Fprintf(&b, "global:   %s\n", p.GlobalRoot)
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
	fmt.Fprintf(&b, "verify:   the user owns ALL validation — no installed agent executes Bazel, Gazelle, format, lint, tests, or wrappers; generated notes supersede the neutral roles' Make-verification text\n")
	fmt.Fprintf(&b, "invoke:   claude --agent maestro — and claude --agent researcher for the independent, user-invocable researcher (Claude Code documents no default_agent equivalent; every session starts with an explicit agent)\n")
	for _, warning := range p.Warnings {
		fmt.Fprintf(&b, "warning:  %s\n", warning)
	}
	return b.String()
}

// relToGlobal renders a path under the user-level root relative to it,
// for readable plan output; anything outside stays absolute.
func relToGlobal(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return path
	}
	return rel
}

// pathExists reports whether any entry (of any type) exists at path.
func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// fixedRoleIDs returns the fixed role IDs as a comma-separated list.
func fixedRoleIDs() string {
	ids := make([]string, 0, len(fixedRoles))
	for _, spec := range fixedRoles {
		ids = append(ids, spec.id)
	}
	return strings.Join(ids, ", ")
}

// starterSkillIDs returns the starter skill IDs as a comma-separated
// list.
func starterSkillIDs() string {
	return strings.Join(starterSkills, ", ")
}

// skillListOrNone renders a possibly-empty skill list for error
// messages.
func skillListOrNone(skills []string) string {
	if len(skills) == 0 {
		return "no skills"
	}
	return strings.Join(skills, ", ")
}

// contains reports whether list holds s.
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
