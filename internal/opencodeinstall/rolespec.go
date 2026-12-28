// Package opencodeinstall composes a validated agent kit into OpenCode V2
// global configuration. It is strictly opt-in and global-only: it never
// touches project-level configuration, and it writes only into the OpenCode
// global root (~/.config/opencode or $XDG_CONFIG_HOME/opencode).
//
// Safety model, in order:
//
//   - The kit is re-validated (agentkit/internal/kit) before anything else.
//   - The installer composes a FIXED mapping: eight roles (maestro,
//     ranger, designer, builder, researcher, scout, validator, sentinel) and
//     fourteen starter skills
//     (context-task, commit-pr,
//     react, python, go, web-research, docs-research, papers-research,
//     project-docs, project-init, no-ai-slop, security-api, security-web,
//     security-mcp). A role that grants a skill outside
//     its mapped set fails the install instead of silently dropping
//     or granting it. commit-pr, the
//     task-scoped Git and pull-request workflow skill, is granted to
//     the maestro alone — applied only for the task whose branch,
//     commit, or pull request the user explicitly requests.
//     project-docs is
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
//     clean. Each of the eight existing global V2 agent files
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

const (
	RoleMaestro    = "maestro"
	RoleRanger     = "ranger"
	RoleDesigner   = "designer"
	RoleBuilder    = "builder"
	RoleResearcher = "researcher"
	RoleScout      = "scout"
	RoleValidator  = "validator"
	RoleSentinel   = "sentinel"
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
	SkillProjectInit    = "project-init"
	SkillNoAISlop       = "no-ai-slop"
	SkillSecurityAPI    = "security-api"
	SkillSecurityWeb    = "security-web"
	SkillSecurityMCP    = "security-mcp"
)

const (
	ModePrimary  = "primary"
	ModeSubagent = "subagent"
)

type roleSpec struct {
	id string

	mode string

	grantedSkills []string

	allowedRoleSkills []string
}

var fixedRoles = []roleSpec{
	{id: RoleMaestro, mode: ModePrimary, grantedSkills: []string{SkillContextTask, SkillCommitPR, SkillProjectInit}, allowedRoleSkills: []string{SkillContextTask, SkillCommitPR}},
	{id: RoleRanger, mode: ModeSubagent},
	{id: RoleDesigner, mode: ModeSubagent},
	{id: RoleBuilder, mode: ModeSubagent, grantedSkills: []string{SkillReact, SkillPython, SkillGo, SkillNoAISlop, SkillSecurityAPI, SkillSecurityWeb, SkillSecurityMCP}, allowedRoleSkills: []string{SkillReact, SkillPython, SkillGo, SkillNoAISlop, SkillSecurityAPI, SkillSecurityWeb, SkillSecurityMCP}},
	{id: RoleResearcher, mode: ModePrimary, grantedSkills: []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch}, allowedRoleSkills: []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch}},
	{id: RoleScout, mode: ModeSubagent},
	{id: RoleValidator, mode: ModeSubagent},
	{id: RoleSentinel, mode: ModeSubagent, grantedSkills: []string{SkillSecurityAPI, SkillSecurityWeb, SkillSecurityMCP}},
}

var starterSkills = []string{SkillContextTask, SkillCommitPR, SkillReact, SkillPython, SkillGo, SkillWebResearch, SkillDocsResearch, SkillPapersResearch, SkillProjectDocs, SkillProjectInit, SkillNoAISlop, SkillSecurityAPI, SkillSecurityWeb, SkillSecurityMCP}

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
	legacyResearcherDescription = `Optional read-only internal and external source research on an identified uncertainty maestro names; returns cited findings and remaining uncertainty — never decisions, ownership, or verification.`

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

func legacyResearcherMarkdown(model string) (string, error) {
	role := &roleDoc{
		Path:        "roles/" + RoleResearcher + ".md",
		ID:          RoleResearcher,
		Description: legacyResearcherDescription,
		Body:        legacyResearcherBody,
	}
	return agentMarkdownRules(role, ModeSubagent, legacyResearcherRules(), model)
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
