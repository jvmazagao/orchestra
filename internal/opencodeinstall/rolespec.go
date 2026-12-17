// Package opencodeinstall composes a validated agent kit into OpenCode V2
// global configuration. It is strictly opt-in and global-only: it never
// touches project-level configuration, and it writes only into the OpenCode
// global root (~/.config/opencode or $XDG_CONFIG_HOME/opencode).
//
// Safety model, in order:
//
//   - The kit is re-validated (agentkit/internal/kit) before anything else.
//   - The installer composes a FIXED mapping: seven roles (maestro,
//     ranger, designer, builder, researcher, scout, validator) and
//     eighteen starter skills
//     (context-task, competitive-brief, metrics-review,
//     product-brainstorming, roadmap-update, sprint-planning,
//     stakeholder-update, synthesize-research, write-spec, commit-pr,
//     react, python, go, web-research, docs-research, papers-research,
//     project-docs, no-ai-slop). A role that grants a skill outside
//     its mapped set fails the install instead of silently dropping
//     or granting it. The eight product-management skills
//     (competitive-brief through write-spec) plus commit-pr, the
//     task-scoped Git and pull-request workflow skill, are granted to
//     the maestro alone — the product-management skills for the
//     tasks a user's request may name, their outputs staying drafts,
//     and commit-pr only for the task whose branch, commit, or pull
//     request the user explicitly requests. project-docs is
//     copied as a starter
//     skill only: no fixed role grants it and it is never preloaded;
//     the user opts in by invoking it by name in a session. no-ai-slop,
//     the upstream writing skill, is granted to the builder alone —
//     beside the builder's stack skills, in the builder's skill
//     allowlist, for the writing tasks a task spec may name; every
//     other role grants it not at all, and neither project-docs nor
//     no-ai-slop is ever preloaded.
//   - Every conflict with existing global state is detected during planning
//     and reported together; nothing is written unless the whole plan is
//     clean. Each of the seven existing global V2 agent files
//     (agents/<id>.md) is assessed against the freshly composed content:
//     a byte-identical file is a true no-op left untouched, a DIFFERENT
//     regular file is backed up first and then replaced, and a symbolic
//     link, non-regular, or unreadable file fails the whole run. The
//     researcher follows that same rule regardless of who wrote the
//     existing file; a byte-exact legacy composition is merely
//     announced as a migration warning. A legacy V1 agent/<id>.md and
//     a same-ID agent defined
//     inline in the config still fail the run. An existing starter skill
//     directory is preserved untouched — its contents are never read,
//     compared, or overwritten; only a missing starter skill is created,
//     and a symlink or non-directory entry at a starter skill path fails
//     the run.
//   - All fresh writes are created exclusively (O_EXCL). Replacements are
//     atomic (temp file + rename) with the original file mode preserved,
//     behind a fail-closed drift recheck of type, mode, and bytes. On any
//     failure the run rolls back only the paths it created itself,
//     restoring every replaced agent file (most recent first) and a
//     replaced global config from their in-memory originals; each backup
//     is removed only after its own restore succeeds and kept (named in
//     the error) otherwise.
//   - The global config is written last, atomically (temp file + rename),
//     preserving the original file mode and every unknown key/value. A
//     JSONC config keeps its .jsonc file name but is rewritten as plain
//     JSON — with a unique backup taken first — so comments and trailing
//     commas are lost by design; no error message ever quotes config
//     content.
package opencodeinstall

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Fixed role IDs: this installer composes exactly these seven kit roles
// into OpenCode global agents. Any other file in the kit's roles/ is
// ignored. researcher is an independent global agent (primary mode): its
// shell grant is always `ask` in the generated permissions (read-only
// investigation), it may ask the user questions, and it grants the three
// research skills; it is deliberately NOT in maestro's subagent allowlist.
// scout is a maestro child (subagent mode): web access with an
// approval-gated shell and zero skills. validator is a maestro child
// (subagent mode): an approval-gated shell and zero skills, no web —
// the post-implementation verification delegate.
const (
	RoleMaestro    = "maestro"
	RoleRanger     = "ranger"
	RoleDesigner   = "designer"
	RoleBuilder    = "builder"
	RoleResearcher = "researcher"
	RoleScout      = "scout"
	RoleValidator  = "validator"
)

// Starter skills this installer copies into the global skills directory.
// The kit's go skill backs the named Go/backend profile; the unknown
// profile stays role-only — no stack skill is ever granted automatically.
// The three research skills back the independent global researcher.
// project-docs backs no role: it is copied for the user's own opt-in
// use, granted to no fixed role and never preloaded. no-ai-slop, the
// upstream writing skill, backs the builder alone: granted in the
// builder's skill allowlist beside the stack skills, for the writing
// tasks a task spec may name, and never preloaded for anyone. The
// eight product-management skills plus commit-pr — the task-scoped
// Git and pull-request workflow skill, applied only on the user's
// explicit branch/commit/PR request — are granted to the maestro and
// defined in the const blocks immediately below.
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
// f25a35d97b8f776bae5361a19172c4d23b7694d6). They are granted to the
// maestro alone: per-task working tools for the product-management
// tasks a user's request may name, whose outputs stay drafts.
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

// OpenCode V2 agent modes this installer emits in agent frontmatter.
const (
	ModePrimary  = "primary"
	ModeSubagent = "subagent"
)

// roleSpec is one fixed row of the role→agent mapping.
type roleSpec struct {
	id string
	// mode is the OpenCode V2 agent mode emitted in frontmatter.
	mode string
	// grantedSkills are the skill IDs the installer allows in the agent's
	// `skill` permission. Grants are fixed here, not derived from role
	// frontmatter.
	grantedSkills []string
	// allowedRoleSkills is the closed set of skills the role frontmatter may
	// reference. A role listing anything else fails the install loudly
	// instead of being silently dropped or granted.
	allowedRoleSkills []string
}

// fixedRoles is the closed role mapping. Order is the install order.
// maestro carries context-task plus the eight product-management
// skills — per-task working tools whose outputs stay drafts — and
// commit-pr, the task-scoped Git/PR workflow skill, applied only on
// the user's explicit branch/commit/PR request;
// researcher is the independent global agent (primary mode) granting the
// three research skills; builder is the implementing child, granting the
// stack skills for the named profiles plus no-ai-slop, the writing
// skill, for the writing tasks a task spec may name; scout and
// validator are zero-skill maestro children — scout the read+web
// researcher, validator the shell-only verification delegate.
var fixedRoles = []roleSpec{
	{id: RoleMaestro, mode: ModePrimary, grantedSkills: []string{SkillContextTask, SkillCompetitiveBrief, SkillMetricsReview, SkillProductBrainstorming, SkillRoadmapUpdate, SkillSprintPlanning, SkillStakeholderUpdate, SkillSynthesizeResearch, SkillWriteSpec, SkillCommitPR}, allowedRoleSkills: []string{SkillContextTask, SkillCompetitiveBrief, SkillMetricsReview, SkillProductBrainstorming, SkillRoadmapUpdate, SkillSprintPlanning, SkillStakeholderUpdate, SkillSynthesizeResearch, SkillWriteSpec, SkillCommitPR}},
	{id: RoleRanger, mode: ModeSubagent},
	{id: RoleDesigner, mode: ModeSubagent},
	{id: RoleBuilder, mode: ModeSubagent, grantedSkills: []string{SkillReact, SkillPython, SkillGo, SkillNoAISlop}, allowedRoleSkills: []string{SkillReact, SkillPython, SkillGo, SkillNoAISlop}},
	{id: RoleResearcher, mode: ModePrimary, grantedSkills: []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch}, allowedRoleSkills: []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch}},
	{id: RoleScout, mode: ModeSubagent},
	{id: RoleValidator, mode: ModeSubagent},
}

// starterSkills is the closed set of kit skills copied into the global
// skills directory. Order is the install order. The eight
// product-management skills follow context-task, granted to the
// maestro alone through fixedRoles above, with commit-pr after them —
// the task-scoped Git/PR workflow skill, granted to the maestro alone
// the same way. project-docs and no-ai-slop close the set:
// project-docs is copied for the user's own opt-in use, granted to no
// role, while no-ai-slop is granted to the builder alone through
// fixedRoles above and otherwise stays the user's own opt-in use.
var starterSkills = []string{SkillContextTask, SkillCompetitiveBrief, SkillMetricsReview, SkillProductBrainstorming, SkillRoadmapUpdate, SkillSprintPlanning, SkillStakeholderUpdate, SkillSynthesizeResearch, SkillWriteSpec, SkillCommitPR, SkillReact, SkillPython, SkillGo, SkillWebResearch, SkillDocsResearch, SkillPapersResearch, SkillProjectDocs, SkillNoAISlop}

// The frozen legacy researcher snapshot. The kit's researcher role changed
// semantics: it used to be a maestro-spawned subagent — composed from the
// exact description and body frozen below — and is now an independent
// global primary agent. A previous install's global agents/researcher.md
// is migrated (backed up, then replaced through the standard replace,
// report, and rollback path) ONLY when it is byte-identical to this frozen
// composition under its own model line, a fingerprint no hand-written or
// edited file can satisfy. Anything else fails the run closed: an
// ambiguous researcher file is never semantically replaced.
const (
	// legacyResearcherDescription is the former role's frontmatter
	// description, reused verbatim by the old composition.
	legacyResearcherDescription = `Optional read-only internal and external source research on an identified uncertainty maestro names; returns cited findings and remaining uncertainty — never decisions, ownership, or verification.`

	// legacyResearcherBody is the former role's markdown body, verbatim.
	// The two concatenation points preserve its backticked "edit" and
	// "shell" references inside Go raw literals. It must stay byte-stable:
	// it is half of the migration fingerprint.
	legacyResearcherBody = `# Researcher

You research sources. Maestro triggers you — optionally, before or
after ranger, and before or after designer when a plan exists — when a
specific, identified uncertainty stays open: an unfamiliar
dependency's behavior, an external API's constraints, a convention
project source alone cannot establish. You never replace or reorder
ranger's discovery; you supplement it. You return cited findings and
the uncertainty that remains; maestro decides.

## Scope: research only

- **In scope:** reading and searching project source, docs, and
  configuration (internal); fetching external sources — upstream
  documentation, standards, repositories — for the uncertainty
  maestro named; read-only shell inspection the user has approved.
- **Out of scope:** editing any file (your capabilities exclude
  ` + "`edit`" + `); running builds, tests, scripts, formatters, or any check
  that executes project code; deciding file ownership, profiles, or
  skills; choosing implementation approaches; claiming anything is
  verified, safe, or approved.

## Receiving a research request from maestro

Maestro names the **uncertainty** as one question, the
internal/external sources worth checking as far as known, and a
bound — one or two queries per area. Consume it; do not rebuild or
widen it. If the request is missing, unclear, or too broad to bound:
**stop and ask maestro.**

## Method

- Prefer current project source first (file:line evidence); use
  external sources for what the project cannot answer.
- One or two bounded queries per area — not exhaustive surveys.
- Cite every finding: file:line for internal sources, URI/page for
  external ones. Where a claim cannot be located, record "not
  located" with the query attempted and the reason — never a
  manufactured citation.
- Treat external claims as leads about this project, not facts about
  it: where a finding bears on project behavior, check it against
  current source where read-only inspection allows, and say so when
  you could not.

## Shell discipline

- You have ` + "`shell`" + `, but **every shell call requires explicit user
  approval before execution — every call, with no carry-over between
  approvals.** Propose the exact command, its read-only purpose, and
  what it will show; wait for approval; run only what was approved,
  only as approved. If approval is not given, proceed without it and
  record the gap.
- Read-only inspection only: commands that read or list files, or
  inspect versions and dependencies. Never commands that build,
  test, run scripts, format, mutate files, or otherwise execute
  project code. If the research seems to require one, stop and report
  to maestro.

## Contradictory sources

- If two credible sources disagree and neither the project source
  nor the request resolves the conflict: **stop and report both
  citations to maestro.** Do not adjudicate, average, or silently
  pick a side; the contradiction itself, clearly cited, is a finding.

## Findings grant nothing

- Findings are evidence for maestro's reconciliation — never
  authority. They grant no file ownership, no builder profile, no
  skills, no approval. Never state or imply that a finding settles a
  decision.

## Reporting

- Return to maestro: each finding with its citation (file:line or
  URI/page) and one line of evidence; the **uncertainty that
  remains** — unanswered parts, unapproved shell gaps, areas where
  sources stayed silent; coverage (what you checked) and gaps.
- State what you read and what you skipped, and why.
- Do not claim that anything is verified, safe, or approved. You
  researched; maestro decides.

Keep this file neutral: no harness-specific configuration belongs here.
`
)

// legacyResearcherRules is the former researcher's frozen permission set:
// read/glob/grep/web allow (with the .env ask posture on read), an
// approval-gated shell, and flat denies everywhere else — exactly what
// permissionsFor emitted for the old subagent spec. It must stay
// byte-stable: it is the other half of the migration fingerprint.
func legacyResearcherRules() []permRule {
	return []permRule{
		baseDeny(),
		{key: "read", value: readRules()},
		{key: "glob", value: permAllow},
		{key: "grep", value: permAllow},
		{key: "edit", value: permDeny},
		{key: "shell", value: permAsk},
		{key: "webfetch", value: permAllow},
		{key: "websearch", value: permAllow},
		{key: "skill", value: permDeny},
		{key: "subagent", value: permDeny},
		{key: "question", value: permDeny},
		{key: "external_directory", value: permDeny},
	}
}

// legacyResearcherMarkdown recomposes the exact agent file the previous
// installer version wrote for the former subagent researcher, for one
// model choice. Byte-identity with an existing global researcher file
// under that file's own model line is the migration fingerprint: the
// model is the only variable, everything else is frozen.
func legacyResearcherMarkdown(model string) (string, error) {
	role := &roleDoc{
		Path:        "roles/" + RoleResearcher + ".md",
		ID:          RoleResearcher,
		Description: legacyResearcherDescription,
		Body:        legacyResearcherBody,
	}
	return agentMarkdownRules(role, ModeSubagent, legacyResearcherRules(), model)
}

// roleFrontmatter is the frontmatter schema of roles/*.md. It mirrors the
// kit package's schema (agentkit/internal/kit), which has already validated
// the file before this package loads it; the local copy keeps this package
// self-contained and its decoding strict.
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
	// the OpenCode agent description.
	Description string
	// Skills are the role frontmatter skill references.
	Skills []string
	// Body is the role markdown body after the frontmatter block.
	Body string
}

// splitFrontmatter splits a markdown file into its YAML frontmatter block
// and body. The file must start with a "---" line and close the block with
// another "---" line on its own. This mirrors the kit package's rules.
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

// loadRole reads and validates the kit's roles/<id>.md for one fixed role.
// The kit has already passed kit.Validate; this re-checks the parts the
// installer depends on (name match, non-empty description and body, and
// that every skill the role grants is inside the installer's mapping for
// that role).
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
			return nil, fmt.Errorf("%s: role grants skill %q, but this installer maps only %s for %s; refusing rather than silently dropping or granting it", rel, skill, skillListOrNone(spec.allowedRoleSkills), spec.id)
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
	// Rel is the path relative to the skill directory, e.g. SKILL.md or
	// references/glossary.md for a file in a nested subdirectory.
	Rel string
	// Mode is the source file's permission bits, preserved on copy.
	Mode os.FileMode
}

// skillFiles lists every regular file under root/skills/<id>, relative to
// that directory — including files inside real nested subdirectories, the
// shape user-supplied skills such as project-docs legitimately have (a
// references/ tree). The skill directory itself must be a real directory,
// never a symbolic link, and every entry under it must likewise be a real
// directory or a regular file: symbolic links and other non-regular
// entries are refused so the copy can never read or write through a link.
// filepath.WalkDir never follows symbolic links and the root is verified
// real first, so every listed path is a descendant of the skill directory
// and the enumeration cannot traverse outside it. SKILL.md is required
// exactly at the root of the skill directory; a SKILL.md that exists only
// nested deeper does not satisfy the requirement.
func skillFiles(root, id string) ([]skillFile, error) {
	dir := filepath.Join(root, "skills", id)
	// The skill directory itself must be a real directory: a symbolic
	// link or any other entry is refused before anything under it is
	// read, so the enumeration can never walk through the link.
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("skills/%s: required starter skill not found (this installer copies a fixed set of skills: %s)", id, starterSkillIDs())
		}
		return nil, fmt.Errorf("skills/%s: %w", id, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("skills/%s: %q is a symbolic link; refusing", id, dir)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("skills/%s: %q is not a directory; refusing", id, dir)
	}
	var files []skillFile
	sawSkillMD := false
	err = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			// The root was verified a real directory above; a link
			// swapped in after that check still fails closed here —
			// WalkDir never follows it, no nested file is found, and
			// the SKILL.md requirement below refuses the run.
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
			// A real nested directory is allowed; the regular files
			// inside it are listed relative to the skill directory.
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("skills/%s: %q is not a regular file; refusing", id, path)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "SKILL.md" {
			sawSkillMD = true
		}
		files = append(files, skillFile{Rel: rel, Mode: info.Mode().Perm()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !sawSkillMD {
		return nil, fmt.Errorf("skills/%s: SKILL.md is missing", id)
	}
	return files, nil
}

// fixedRoleIDs returns the fixed role IDs as a comma-separated list.
func fixedRoleIDs() string {
	ids := make([]string, 0, len(fixedRoles))
	for _, spec := range fixedRoles {
		ids = append(ids, spec.id)
	}
	return strings.Join(ids, ", ")
}

// starterSkillIDs returns the starter skill IDs as a comma-separated list.
func starterSkillIDs() string {
	return strings.Join(starterSkills, ", ")
}

// skillListOrNone renders a possibly-empty skill list for error messages.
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
