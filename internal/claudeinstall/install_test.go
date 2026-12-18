package claudeinstall

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"agentkit/internal/installmanifest"
)

const fixtureAgentsyncYAML = `version: 1

tools:
  read:
    tiers: [maestro, fast, strong]
  search:
    tiers: [maestro, fast, strong]
  shell:
    tiers: [maestro, fast, strong]
  edit:
    tiers: [fast, strong]
  web:
    tiers: [maestro, strong]
`

const fixtureBase = `# AGENTS.base.md

Base instructions MARKER-BASE. Verification: run "make changed" and report.
`

// fixtureRoleBody is the role markdown body used for every fixture role.
func fixtureRoleBody(id string) string {
	return "# " + strings.ToUpper(id[:1]) + id[1:] + "\n\nRole body MARKER-ROLE-" + id + ".\n"
}

// fixtureRoles describes the fixed fixture roles: model tier and
// capabilities per role file. The scout carries the old researcher's
// tier and capabilities — it IS that role, renamed — and the
// researcher keeps them plus edit: the new role investigates the
// same way, independently and with its three research skills, and
// its paper workflow writes its own research artifacts. The builder
// claims shell at the fast tier per the fixture yaml's widened
// shell list; that neutral tier map is validate-only, never a
// direct grant, and the composed tools lines still leave the other
// fast-tier roles, ranger and designer, with no Bash.
var fixtureRoles = []struct {
	id           string
	modelTier    string
	capabilities string
}{
	{RoleMaestro, "maestro", "[read, search, shell, web]"},
	{RoleRanger, "fast", "[read, search]"},
	{RoleDesigner, "fast", "[read, search]"},
	{RoleBuilder, "fast", "[read, search, edit, shell]"},
	{RoleScout, "strong", "[read, search, web, shell]"},
	{RoleResearcher, "strong", "[read, search, web, shell, edit]"},
	{RoleValidator, "strong", "[read, search, shell]"},
}

// writeKitFixture writes a complete, kit.Validate-clean fixture kit into
// dir. roleSkills overrides the frontmatter skills of one or more roles
// (nil entries default to a subset of the fixed mapping's grants:
// maestro defaults to context-task — of its ten mapped skills — and
// the researcher to its three research skills).
func writeKitFixture(t *testing.T, dir string, roleSkills map[string][]string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFileT(t, filepath.Join(dir, "agentsync.yaml"), fixtureAgentsyncYAML, 0o644)
	writeFileT(t, filepath.Join(dir, "AGENTS.base.md"), fixtureBase, 0o644)

	for _, role := range fixtureRoles {
		skills := roleSkills[role.id]
		if len(skills) == 0 && role.id == RoleMaestro {
			skills = []string{SkillContextTask}
		}
		if len(skills) == 0 && role.id == RoleResearcher {
			skills = []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch}
		}
		rendered := "[]"
		if len(skills) > 0 {
			rendered = "[" + strings.Join(skills, ", ") + "]"
		}
		content := fmt.Sprintf("---\nname: %s\ndescription: Fixture role %s — plans, reviews, or implements, with structure.\nmodel_tier: %s\ncapabilities: %s\nskills: %s\n---\n\n%s",
			role.id, role.id, role.modelTier, role.capabilities, rendered, fixtureRoleBody(role.id))
		writeFileT(t, filepath.Join(dir, "roles", role.id+".md"), content, 0o644)
	}

	for _, id := range starterSkills {
		content := fmt.Sprintf("---\nname: %s\ndescription: Fixture skill %s — assembles bounded guidance when actually granted.\n---\n\nSkill body MARKER-SKILL-%s.\n", id, id, id)
		writeFileT(t, filepath.Join(dir, "skills", id, "SKILL.md"), content, 0o644)
	}
	return dir
}

// writeSettingsFixture writes a stand-in settings.json whose survival
// the tests assert: the installer must never read or modify it.
func writeSettingsFixture(t *testing.T, global string) string {
	t.Helper()
	path := filepath.Join(global, "settings.json")
	writeFileT(t, path, `{"keep": true, "permissions": {"allow": [], "deny": []}}`, 0o600)
	return path
}

func runInstall(t *testing.T, kitRoot, globalRoot string, dryRun bool, hook func(string) error) (*Result, error) {
	t.Helper()
	return Run(Options{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		DryRun:     dryRun,
		Now:        func() time.Time { return fixtureNow },
		Hook:       hook,
	})
}

// fixtureNow is the fixed clock injected into every Run so backup
// names are deterministic in tests.
var fixtureNow = time.Date(2026, 12, 10, 15, 30, 0, 0, time.UTC)

// fixtureStamp is fixtureNow rendered in the installer's stamp format.
const fixtureStamp = "20261210-153000"

// backupNameFor renders the expected backup sibling name for attempt
// n of a pre-existing path.
func backupNameFor(path string, attempt int) string {
	return fmt.Sprintf("%s.agentsync.backup.%s.%d", path, fixtureStamp, attempt)
}

// failedAt returns a hook that fails once the named stage is reached.
func failedAt(stage string) func(string) error {
	return func(s string) error {
		if s == stage {
			return fmt.Errorf("injected failure at %s", s)
		}
		return nil
	}
}

// describeInstallErr renders an installer error with its full details, so
// a failed *RefusedError assertion fails loudly with the real
// diagnostics instead of panicking: an invalid kit lists its problems,
// a refusal its reasons.
func describeInstallErr(err error) string {
	switch e := err.(type) {
	case *KitInvalidError:
		problems := make([]string, 0, len(e.Problems))
		for _, p := range e.Problems {
			problems = append(problems, p.Error())
		}
		return fmt.Sprintf("invalid kit, %d problem(s):\n  - %s", len(e.Problems), strings.Join(problems, "\n  - "))
	case *RefusedError:
		return fmt.Sprintf("refused:\n  - %s", strings.Join(e.Reasons, "\n  - "))
	default:
		return fmt.Sprintf("%T: %v", err, err)
	}
}

// frontmatterBlock returns the YAML text between the opening and closing
// --- lines of a composed agent file.
func frontmatterBlock(content string) (string, error) {
	if !strings.HasPrefix(content, "---\n") {
		return "", errors.New("missing leading --- line")
	}
	rest := content[len("---\n"):]
	i := strings.Index(rest, "\n---\n")
	if i < 0 {
		return "", errors.New("missing closing --- line")
	}
	return rest[:i+1], nil
}

// orderedIn reports whether every key appears in front, in the given
// order, each as a "key:" line start.
func orderedIn(front string, keys ...string) bool {
	last := -1
	for _, key := range keys {
		i := strings.Index(front, key+":")
		if i < 0 || i < last {
			return false
		}
		last = i
	}
	return true
}

// writeFileT writes content at path with an exact mode.
func writeFileT(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// allPaths lists every path under root, relative to root.
func allPaths(t *testing.T, root string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return paths
}

func hasString(haystack []string, needle string) bool {
	for _, s := range haystack {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

func TestGlobalRootResolution(t *testing.T) {
	root, err := GlobalRoot("/home/example")
	if err != nil {
		t.Fatalf("GlobalRoot: %v", err)
	}
	if want := filepath.Join("/home/example", ".claude"); root != want {
		t.Errorf("GlobalRoot = %q, want %q", root, want)
	}
	if _, err := GlobalRoot(""); err == nil {
		t.Error("empty home directory accepted; want refusal")
	}
}

func TestDryRunPlansWithoutWriting(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	res, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if !res.DryRun {
		t.Error("result is not marked as dry-run")
	}
	if len(res.Plan.Agents) != len(fixedRoles) {
		t.Errorf("plan agents = %d, want %d", len(res.Plan.Agents), len(fixedRoles))
	}
	if len(res.Plan.Skills) != len(starterSkills) {
		t.Errorf("plan skills = %d, want %d", len(res.Plan.Skills), len(starterSkills))
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("dry-run wrote paths: %v", got)
	}
	// A clean state plans pure creates, and the plan is complete.
	for _, a := range res.Plan.Agents {
		if a.Action != itemCreate {
			t.Errorf("clean-state agent %s planned as %d, want itemCreate", a.ID, a.Action)
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Action != itemCreate {
			t.Errorf("clean-state skill %s planned as %d, want itemCreate", s.ID, s.Action)
		}
	}
	if !res.Plan.Complete() {
		t.Error("clean-state plan is not Complete")
	}
}

func TestDryRunAnnouncesReplaceAndSkip(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	// A safe pre-existing agent at the managed maestro target (under
	// a different identity), a safe NESTED same-name ranger, and an
	// existing inspectable go skill directory: the dry-run must
	// announce the replaces with their exact backup names, and must
	// take no backup and write nothing.
	maestroPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeAgentFileT(t, maestroPath, "someone-else")
	nestedRanger := filepath.Join(global, "agents", "team", RoleRanger+".md")
	writeAgentFileT(t, nestedRanger, RoleRanger)
	writeFileT(t, filepath.Join(global, "skills", SkillGo, "SKILL.md"), "---\nname: go\ndescription: existing\n---\n\nold go body\n", 0o644)
	before := allPaths(t, global)

	res, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run: %v", describeInstallErr(err))
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("dry-run mutated the global state:\nbefore=%v\nafter=%v", before, got)
	}
	if !res.Plan.Complete() {
		t.Error("a fully replaceable state should plan Complete")
	}
	desc := res.Plan.Describe()
	for _, want := range []string{
		"replace: back up " + filepath.ToSlash(filepath.Join("agents", RoleMaestro+".md")) + " as " + filepath.ToSlash(filepath.Join("agents", RoleMaestro+".md.agentsync.backup."+fixtureStamp+".1")),
		"replace: back up " + filepath.ToSlash(filepath.Join("agents", "team", RoleRanger+".md")) + " as " + filepath.ToSlash(filepath.Join("agents", "team", RoleRanger+".md.agentsync.backup."+fixtureStamp+".1")),
		"replace: existing directory preserved whole as " + filepath.ToSlash(filepath.Join(".agentsync-backups", "skills", SkillGo+".agentsync.backup."+fixtureStamp+".1")),
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("Describe missing %q:\n%s", want, desc)
		}
	}
	if strings.Contains(desc, "SKIPPED") {
		t.Errorf("no item should be skipped in this state:\n%s", desc)
	}
	// No backup exists: a dry-run never renames anything.
	if _, err := os.Lstat(backupNameFor(maestroPath, 1)); err == nil {
		t.Error("dry-run took an agent backup")
	}
	if _, err := os.Lstat(backupNameFor(nestedRanger, 1)); err == nil {
		t.Error("dry-run took a nested-agent backup")
	}
	if _, err := os.Lstat(backupNameFor(filepath.Join(global, ".agentsync-backups", "skills", SkillGo), 1)); err == nil {
		t.Error("dry-run took a skill backup")
	}
}

func TestInstallHappyPath(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	settings := writeSettingsFixture(t, global)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install: %v", err)
	}

	// Seven agent files, in the fixed order, each with standard Claude
	// Code frontmatter, the role body, and the boundaries note.
	for i, spec := range fixedRoles {
		if res.Plan.Agents[i].ID != spec.id {
			t.Errorf("agent %d = %q, want %q", i, res.Plan.Agents[i].ID, spec.id)
		}
		path := filepath.Join(global, "agents", spec.id+".md")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("agent file %s: %v", path, err)
		}
		content := string(data)
		front, err := frontmatterBlock(content)
		if err != nil {
			t.Fatalf("agent %s: %v", spec.id, err)
		}
		ni := strings.Index(front, "name:")
		di := strings.Index(front, "description:")
		mi := strings.Index(front, "model:")
		if !(ni < di && di < mi) {
			t.Errorf("agent %s: frontmatter order wrong", spec.id)
		}
		if !strings.Contains(front, "model: inherit") {
			t.Errorf("agent %s: documented model \"inherit\" missing from frontmatter", spec.id)
		}
		for _, banned := range []string{"model_tier:", "capabilities:", "permissions:", "mode:"} {
			if strings.Contains(front, banned) {
				t.Errorf("agent %s: kit or OpenCode field %q leaked into frontmatter", spec.id, banned)
			}
		}
		// The skills line exists ONLY as a documented preload per the
		// fixed mapping — maestro's context-task, eight
		// product-management skills, and commit-pr, and the
		// researcher's three research skills, actual per-agent
		// grants; every other child preloads nothing, and the stack
		// skills are preloaded for no one.
		if spec.id == RoleMaestro {
			if !strings.Contains(front, "skills:") || !strings.Contains(front, "- context-task") {
				t.Errorf("maestro frontmatter missing the documented context-task preload:\n%s", front)
			}
			for _, skill := range []string{SkillCompetitiveBrief, SkillMetricsReview, SkillProductBrainstorming, SkillRoadmapUpdate, SkillSprintPlanning, SkillStakeholderUpdate, SkillSynthesizeResearch, SkillWriteSpec, SkillCommitPR} {
				if !strings.Contains(front, "- "+skill) {
					t.Errorf("maestro frontmatter missing the %s preload:\n%s", skill, front)
				}
			}
			if !orderedIn(front, "name", "description", "skills", "model") {
				t.Errorf("maestro frontmatter keys are out of order:\n%s", front)
			}
		} else if spec.id == RoleResearcher {
			if !strings.Contains(front, "skills:") {
				t.Errorf("researcher frontmatter missing the documented research preloads:\n%s", front)
			}
			for _, skill := range []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch} {
				if !strings.Contains(front, "- "+skill) {
					t.Errorf("researcher frontmatter missing the %s preload:\n%s", skill, front)
				}
			}
			if !orderedIn(front, "name", "description", "tools", "skills", "model") {
				t.Errorf("researcher frontmatter keys are out of order:\n%s", front)
			}
		} else if strings.Contains(front, "skills:") {
			t.Errorf("agent %s: unexpected skills preload in frontmatter:\n%s", spec.id, front)
		}
		if !strings.Contains(content, "MARKER-ROLE-"+spec.id) {
			t.Errorf("agent %s: role body missing", spec.id)
		}
		if !strings.Contains(content, "Availability boundaries noted by this generated file") {
			t.Errorf("agent %s: boundaries note missing", spec.id)
		}
		for _, banned := range []string{"MARKER-BASE", "MARKER-SKILL", "make changed"} {
			if strings.Contains(content, banned) {
				t.Errorf("agent %s: body composes %q in", spec.id, banned)
			}
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm() != 0o644 {
			t.Errorf("agent %s: mode = %v err=%v, want 0644", spec.id, info, err)
		}
	}

	// The approved guardrail mapping, asserted per role: maestro has no
	// tools line (all tools available per Claude Code's documented
	// frontmatter), the children carry exact allowlists, and the
	// builder's list adds Bash — the approval-gated, filesystem-only
	// shell, never verification — plus the skill-invocation tool,
	// availability only: nothing is preloaded for the builder and its
	// skill use stays behavioral, while every other child excludes the
	// skill-invocation tool entirely.
	frontOf := func(id string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(global, "agents", id+".md"))
		if err != nil {
			t.Fatalf("agent %s: %v", id, err)
		}
		front, err := frontmatterBlock(string(data))
		if err != nil {
			t.Fatalf("agent %s: %v", id, err)
		}
		return front
	}
	maestro := frontOf(RoleMaestro)
	if strings.Contains(maestro, "tools:") {
		t.Error("maestro carries a tools line; the approved policy omits it so all tools stay available")
	}
	if !orderedIn(maestro, "name", "description", "skills", "model") {
		t.Error("maestro frontmatter keys are out of order")
	}
	// The fixture yaml's neutral tier map now lists fast among
	// shell's tiers — the fast builder's claim — but it grants
	// nothing by itself: ranger and designer, also fast-tier roles,
	// still compose a read-only tools line with no Bash anywhere in
	// the frontmatter.
	for _, id := range []string{RoleRanger, RoleDesigner} {
		front := frontOf(id)
		if !strings.Contains(front, "tools: Read, Grep, Glob\n") {
			t.Errorf("%s tools line = %q, want the read-only allowlist", id, front)
		}
		if strings.Contains(front, "Bash") {
			t.Errorf("%s frontmatter leaked Bash; the widened tier map grants no shell to ranger/designer:\n%s", id, front)
		}
		if strings.Contains(front, "Skill") {
			t.Errorf("%s frontmatter leaked the skill-invocation tool; among the children it belongs to the builder alone:\n%s", id, front)
		}
		if !orderedIn(front, "name", "description", "tools", "model") {
			t.Errorf("%s frontmatter keys are out of order", id)
		}
	}
	builder := frontOf(RoleBuilder)
	if !strings.Contains(builder, "tools: Read, Grep, Glob, Edit, Write, Bash, Skill") {
		t.Errorf("builder tools line missing the read+edit+Bash+Skill allowlist:\n%s", builder)
	}
	if !orderedIn(builder, "name", "description", "tools", "model") {
		t.Error("builder frontmatter keys are out of order")
	}
	// The scout is the old researcher: the same read+web allowlist and
	// no preload — the previous generation's shape at a new name — and
	// NOT the researcher's new Write.
	scout := frontOf(RoleScout)
	if !strings.Contains(scout, "tools: Read, Grep, Glob, WebFetch, WebSearch") {
		t.Errorf("scout tools line missing the read+web allowlist:\n%s", scout)
	}
	if strings.Contains(scout, "Write") {
		t.Errorf("scout tools line leaked the researcher's Write:\n%s", scout)
	}
	if strings.Contains(scout, "Skill") {
		t.Errorf("scout tools line leaked the skill-invocation tool; among the children it belongs to the builder alone:\n%s", scout)
	}
	if !orderedIn(scout, "name", "description", "tools", "model") {
		t.Errorf("scout frontmatter keys are out of order:\n%s", scout)
	}
	// The researcher adds Write to the read+web allowlist for the
	// research-paper workflow's own file writes — and only Write: no
	// Edit (Write overwrites whole files, which is all the workflow
	// needs), no Bash, and no skill-invocation tool.
	researcher := frontOf(RoleResearcher)
	if !strings.Contains(researcher, "tools: Read, Grep, Glob, WebFetch, WebSearch, Write") {
		t.Errorf("researcher tools line missing the read+web+write allowlist:\n%s", researcher)
	}
	if strings.Contains(researcher, "Edit") || strings.Contains(researcher, "Bash") || strings.Contains(researcher, "Skill") {
		t.Errorf("researcher tools line leaks Edit, Bash, or the skill-invocation tool:\n%s", researcher)
	}
	// The validator verifies post-implementation: a read+Bash allowlist
	// — Bash present but conditional, per its appended note — and no
	// Write, Edit, web, or skill-invocation tool.
	validator := frontOf(RoleValidator)
	if !strings.Contains(validator, "tools: Read, Grep, Glob, Bash") {
		t.Errorf("validator tools line missing the read+Bash allowlist:\n%s", validator)
	}
	if strings.Contains(validator, "Write") || strings.Contains(validator, "Edit") || strings.Contains(validator, "Web") {
		t.Errorf("validator tools line leaks Write, Edit, or web:\n%s", validator)
	}
	if strings.Contains(validator, "Skill") {
		t.Errorf("validator tools line leaked the skill-invocation tool; among the children it belongs to the builder alone:\n%s", validator)
	}
	if !orderedIn(validator, "name", "description", "tools", "model") {
		t.Errorf("validator frontmatter keys are out of order:\n%s", validator)
	}

	// Harness-specific generated notes: maestro's validation override,
	// the scout's transferred no-shell caveat, the researcher's own
	// no-shell caveat, and the validator's conditional-Bash caveat exist
	// only on those agents, the boundaries text states the prompts
	// nuance honestly everywhere, and the role-aware skills bullet
	// matches what each frontmatter actually leaves available.
	bodyOf := func(id string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(global, "agents", id+".md"))
		if err != nil {
			t.Fatalf("agent %s: %v", id, err)
		}
		return string(data)
	}
	maestroBody := bodyOf(RoleMaestro)
	if !strings.Contains(maestroBody, "Harness-specific override: validation belongs to the user") ||
		!strings.Contains(maestroBody, "the user owns ALL") ||
		!strings.Contains(maestroBody, "an actual, explicit grant") {
		t.Errorf("maestro missing its validation-override note or the preload-grant wording:\n%s", maestroBody)
	}
	// The scout's note is the old researcher's, transferred VERBATIM:
	// it keeps the maestro-addressed redirection, because the scout is
	// the old researcher and stays a maestro child. The note's own line
	// wrapping ends the addressee's line at "Maestro", so the maestro
	// link and the expectation are asserted as separate contiguous
	// substrings rather than one phrase that would straddle the wrap.
	scoutBody := bodyOf(RoleScout)
	if !strings.Contains(scoutBody, "Harness-specific caveats: no shell, and validation belongs to the user") ||
		!strings.Contains(scoutBody, "cannot run commands") ||
		!strings.Contains(scoutBody, "Maestro") ||
		!strings.Contains(scoutBody, "should not expect shell output or validation results") ||
		!strings.Contains(scoutBody, "the user owns ALL validation") {
		t.Errorf("scout missing its transferred no-shell and validation note:\n%s", scoutBody)
	}
	if !strings.Contains(scoutBody, "neither granted nor invocable as skills") {
		t.Errorf("scout missing the honest no-preload children skills bullet:\n%s", scoutBody)
	}
	// The researcher's note states the same caveats WITHOUT referring
	// to maestro or to being anyone's child: the researcher is
	// independent and user-invocable, so the caveat is addressed to
	// whoever reads the artifact, and its bullet states the actual
	// preloads. It also carries the paper-workflow caveat: no shell
	// for any paper write, the Write in the tools line as an
	// availability bound only, the draft workflow pre-approved by
	// the user's standing instruction (this agent asks no
	// additional conversational question for draft accesses),
	// approval before the final write still requested, runtime
	// permission prompts obeyed normally and never promised absent,
	// and a halt when the rules cannot be ensured. Every asserted
	// phrase is contiguous inside one line of the note: bodyOf
	// returns the file's raw bytes, so a phrase that straddles the
	// note's wraps would silently never match.
	researcherBody := bodyOf(RoleResearcher)
	if !strings.Contains(researcherBody, "Harness-specific caveats: no shell, and validation belongs to the user") ||
		!strings.Contains(researcherBody, "cannot run commands") ||
		!strings.Contains(researcherBody, "expect shell output or validation results from this agent") ||
		!strings.Contains(researcherBody, "the user owns ALL validation") {
		t.Errorf("researcher missing its no-shell and validation note:\n%s", researcherBody)
	}
	if !strings.Contains(researcherBody, "also describes the research-paper workflow") ||
		!strings.Contains(researcherBody, "through the shell either: no command writes, reads back, updates,") ||
		!strings.Contains(researcherBody, "a coarse availability bound, not enforcement of the workflow's own") ||
		!strings.Contains(researcherBody, "no additional conversational question") ||
		!strings.Contains(researcherBody, "Approval before the final write") ||
		!strings.Contains(researcherBody, "raise a runtime prompt") ||
		!strings.Contains(researcherBody, "obeys it normally") ||
		!strings.Contains(researcherBody, "never promising the user that none will appear") ||
		!strings.Contains(researcherBody, "halt and report when it cannot ensure them") {
		t.Errorf("researcher missing its paper-workflow caveat:\n%s", researcherBody)
	}
	if strings.Contains(researcherBody, "explicit user approval for every draft access") {
		t.Errorf("researcher note still demands the former per-access conversational approval; the draft workflow is pre-approved:\n%s", researcherBody)
	}
	if strings.Contains(researcherBody, "Maestro") {
		t.Errorf("researcher note still addresses maestro; the researcher is not a child:\n%s", researcherBody)
	}
	if !strings.Contains(researcherBody, "actual, explicit grants") ||
		!strings.Contains(researcherBody, `"web-research", "docs-research", "papers-research"`) {
		t.Errorf("researcher skills bullet does not state its actual preloads:\n%s", researcherBody)
	}
	// The validator's note states its conditional Bash and the
	// operator rule directly: the tools line is a coarse
	// availability bound, the session's permission rules decide
	// prompting and the list's one approval never overrides them,
	// ALL validation belongs to the user, and no agent — this one
	// included, not via a delegated sub-agent either — runs the
	// validation suite; it proposes the whole list for one approval
	// and interprets user-provided results instead.
	validatorBody := bodyOf(RoleValidator)
	if !strings.Contains(validatorBody, "Harness-specific caveats: Bash is conditional, and validation belongs to the user") ||
		!strings.Contains(validatorBody, "a coarse availability bound only") ||
		!strings.Contains(validatorBody, "never overrides them") ||
		!strings.Contains(validatorBody, "the user owns ALL validation") ||
		!strings.Contains(validatorBody, "propose the whole list for the user's one approval") ||
		!strings.Contains(validatorBody, "not via a delegated sub-agent either") {
		t.Errorf("validator missing its conditional-Bash and validation note:\n%s", validatorBody)
	}
	if !strings.Contains(validatorBody, "neither granted nor invocable as skills") {
		t.Errorf("validator missing the honest no-preload children skills bullet:\n%s", validatorBody)
	}
	// The builder's note states its filesystem-shell caveat: the Bash in
	// the tools line is a coarse availability bound, every filesystem
	// command needs the user's explicit approval with no carryover and
	// stays inside maestro-confirmed ownership, a halt when approval or
	// exact paths cannot be ensured, no rerouting through another tool,
	// and ALL validation still belongs to the user. Every asserted
	// phrase is contiguous inside one line of the note: bodyOf returns
	// the file's raw bytes, so a phrase that straddles the note's wraps
	// would silently never match.
	builderBody := bodyOf(RoleBuilder)
	if !strings.Contains(builderBody, "Harness-specific caveats: Bash is per-call approval, and validation belongs to the user") ||
		!strings.Contains(builderBody, "an approval-gated, filesystem-only") ||
		!strings.Contains(builderBody, "coarse availability bound only") ||
		!strings.Contains(builderBody, "prompting behavior is guaranteed, and no approval ever carries over") ||
		!strings.Contains(builderBody, "asks the user explicitly for EACH filesystem command before") ||
		!strings.Contains(builderBody, "every recursively covered descendant — inside the ownership maestro") ||
		!strings.Contains(builderBody, "halts and reports when no explicit approval is possible") ||
		!strings.Contains(builderBody, "cannot be determined exactly, and never routes") ||
		!strings.Contains(builderBody, "the operation through another tool") ||
		!strings.Contains(builderBody, "not via a delegated") ||
		!strings.Contains(builderBody, "sub-agent either — executes Bazel, Gazelle, format, lint, tests, or any") ||
		!strings.Contains(builderBody, "the user owns ALL validation") ||
		!strings.Contains(builderBody, "hands the exact commands to the user instead of running") {
		t.Errorf("builder missing its filesystem-shell and validation note:\n%s", builderBody)
	}
	// The builder's boundaries bullet states its own skills posture, no
	// longer the generic children bullet: the skill-invocation tool is
	// available and can invoke ANY installed skill, nothing is
	// preloaded, and use is behavioral — the writing skill no-ai-slop
	// only for the writing tasks maestro's task spec names. Every
	// asserted phrase is contiguous inside one line of the bullet:
	// bodyOf returns the file's raw bytes, so a phrase that straddles
	// the bullet's wraps would silently never match.
	if !strings.Contains(builderBody, "skill-invocation tool and preloads nothing") ||
		!strings.Contains(builderBody, "The tool can invoke") ||
		!strings.Contains(builderBody, "ANY skill installed beside this agent") ||
		!strings.Contains(builderBody, "grants it for the task at hand") ||
		!strings.Contains(builderBody, "no-ai-slop only when that spec calls the task") {
		t.Errorf("builder missing its honest skill-tool reachability bullet:\n%s", builderBody)
	}
	if strings.Contains(builderBody, "neither granted nor invocable as skills") {
		t.Errorf("builder carries the generic no-preload children bullet; its tools line includes the skill-invocation tool:\n%s", builderBody)
	}
	for _, id := range []string{RoleRanger, RoleDesigner} {
		body := bodyOf(id)
		if strings.Contains(body, "Harness-specific override") || strings.Contains(body, "Harness-specific caveats") {
			t.Errorf("agent %s carries a harness-specific note reserved for maestro/scout/researcher/builder/validator", id)
		}
		if !strings.Contains(body, "neither granted nor invocable as skills") {
			t.Errorf("agent %s missing the honest children skills bullet", id)
		}
	}
	for _, spec := range fixedRoles {
		if !strings.Contains(bodyOf(spec.id), "prompts happen only where") {
			t.Errorf("agent %s missing the prompts-only-where-permitted wording", spec.id)
		}
	}

	// Seventeen starter skills copied verbatim from the kit.
	for _, id := range starterSkills {
		data, err := os.ReadFile(filepath.Join(global, "skills", id, "SKILL.md"))
		if err != nil {
			t.Fatalf("skill %s: %v", id, err)
		}
		if !strings.Contains(string(data), "MARKER-SKILL-"+id) {
			t.Errorf("skill %s: copied content mismatch", id)
		}
	}

	// settings.json is untouched: byte-identical, mode preserved, and
	// only warned about.
	after, err := os.ReadFile(settings)
	if err != nil || string(after) != `{"keep": true, "permissions": {"allow": [], "deny": []}}` {
		t.Errorf("settings.json was modified: err=%v", err)
	}
	info, err := os.Lstat(settings)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("settings.json mode = %v err=%v, want 0600 preserved", info, err)
	}
	if !hasString(res.Plan.Warnings, "settings.json") || !hasString(res.Plan.Warnings, "never read and never modified") {
		t.Errorf("warnings = %v, want the settings.json caution", res.Plan.Warnings)
	}

	if want := len(fixedRoles) + len(starterSkills); len(res.Written) != want {
		t.Errorf("written = %d paths, want %d (no config is written)", len(res.Written), want)
	}
	if !res.Plan.Complete() {
		t.Error("clean install plan is not Complete")
	}
	if len(res.Backups) != 0 {
		t.Errorf("clean install kept backups: %v", res.Backups)
	}
}

func TestSecondInstallReplacesWithBackup(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("first install: %v", describeInstallErr(err))
	}
	// The first run's exact bytes, per item, before anything replaces
	// them.
	firstAgent := make(map[string]string, len(fixedRoles))
	for _, spec := range fixedRoles {
		data, err := os.ReadFile(filepath.Join(global, "agents", spec.id+".md"))
		if err != nil {
			t.Fatal(err)
		}
		firstAgent[spec.id] = string(data)
	}
	firstSkill := make(map[string]string, len(starterSkills))
	for _, id := range starterSkills {
		data, err := os.ReadFile(filepath.Join(global, "skills", id, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		firstSkill[id] = string(data)
	}

	// The user's chosen policy is best effort: a second run over a
	// completed install replaces every item after a unique backup
	// instead of failing. The first run kept no backups, so this run's
	// planned slots are the first attempt of the stamp.
	second, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("second install: %v — best effort replaces this run's own output, never fails on it", describeInstallErr(err))
	}
	if !second.Plan.Complete() {
		t.Error("second install is not Complete")
	}
	if want := len(fixedRoles) + len(starterSkills); len(second.Backups) != want {
		t.Errorf("second install kept %d backups, want %d", len(second.Backups), want)
	}
	for _, spec := range fixedRoles {
		target := filepath.Join(global, "agents", spec.id+".md")
		data, err := os.ReadFile(target)
		if err != nil || !strings.Contains(string(data), "MARKER-ROLE-"+spec.id) {
			t.Errorf("agent %s was not reinstalled: err=%v", spec.id, err)
		}
		// The replaced files were this kit's own output — new
		// Claude agents carrying the documented "inherit" — and the
		// reinstall preserves exactly that: the fresh compose still
		// says inherit.
		if !strings.Contains(string(data), "model: inherit") {
			t.Errorf("agent %s lost the documented inherit its kit-generated file carried", spec.id)
		}
		// The first run's bytes survive in a unique sibling whose name
		// is never a .md file Claude Code would scan as a duplicate
		// agent definition.
		backup := backupNameFor(target, 1)
		bdata, berr := os.ReadFile(backup)
		if berr != nil {
			t.Fatalf("agent %s backup %s: %v", spec.id, backup, berr)
		}
		if string(bdata) != firstAgent[spec.id] {
			t.Errorf("agent %s backup does not preserve the first run's bytes", spec.id)
		}
		if strings.HasSuffix(backup, ".md") || filepath.Ext(backup) == ".md" {
			t.Errorf("agent %s backup %s is a .md agent definition", spec.id, backup)
		}
	}
	for _, id := range starterSkills {
		target := filepath.Join(global, "skills", id)
		data, err := os.ReadFile(filepath.Join(target, "SKILL.md"))
		if err != nil || !strings.Contains(string(data), "MARKER-SKILL-"+id) {
			t.Errorf("skill %s was not reinstalled: err=%v", id, err)
		}
		// The first run's whole directory was renamed to a unique
		// slot under .agentsync-backups/skills/, outside the skills
		// tree, extras included; the new directory never merged.
		backup := backupNameFor(filepath.Join(global, ".agentsync-backups", "skills", id), 1)
		bdata, berr := os.ReadFile(filepath.Join(backup, "SKILL.md"))
		if berr != nil {
			t.Fatalf("skill %s backup %s: %v", id, backup, berr)
		}
		if string(bdata) != firstSkill[id] {
			t.Errorf("skill %s backup does not preserve the first run's tree", id)
		}
	}
}

// TestReinstallPreservesModelSelection pins the reinstall policy at
// the run level: the model is the ONLY field an existing agent file
// contributes to its own replacement. Over a completed install whose
// model lines carry the user's selections, the second install
// preserves each selection verbatim, refreshes every other kit field,
// replaces with a backup of the old bytes, and reports Complete —
// while a file whose selection was left at "inherit" is re-composed
// byte-identical to the fresh compose.
func TestReinstallPreservesModelSelection(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("first install: %v", describeInstallErr(err))
	}

	// The user's selections, edited into the installed files: a
	// concrete model ID on ranger, "inherit" untouched on the rest.
	rangerPath := filepath.Join(global, "agents", RoleRanger+".md")
	editModelLineT(t, rangerPath, "claude-sonnet-4-5")
	beforeRanger, err := os.ReadFile(rangerPath)
	if err != nil {
		t.Fatal(err)
	}

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("reinstall over selected models: %v — a valid selection is preserved, never a failure", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a fully replaceable state with valid model selections should install Complete:\n%s", res.Plan.Describe())
	}
	for _, a := range res.Plan.Agents {
		if a.ID == RoleRanger && (a.Action != itemReplace || a.Model != "claude-sonnet-4-5") {
			t.Errorf("ranger = %d model %q, want a replace preserving the concrete selection", a.Action, a.Model)
		}
		if a.ID != RoleRanger && a.Model != modelInherit {
			t.Errorf("agent %s model = %q, want the documented inherit its untouched file carried", a.ID, a.Model)
		}
	}

	// The preserved model is IN the written replacement, and every
	// other kit field is refreshed around it.
	fresh, err := os.ReadFile(rangerPath)
	if err != nil {
		t.Fatal(err)
	}
	front, err := frontmatterBlock(string(fresh))
	if err != nil {
		t.Fatalf("fresh ranger: %v", err)
	}
	if !strings.Contains(front, "model: claude-sonnet-4-5") {
		t.Errorf("fresh ranger frontmatter lost the preserved selection:\n%s", front)
	}
	if !strings.Contains(string(fresh), "MARKER-ROLE-"+RoleRanger) {
		t.Errorf("fresh ranger lost its refreshed kit body")
	}
	// The old bytes — including the user's edited model line —
	// survive whole in the unique non-.md backup.
	bdata, berr := os.ReadFile(backupNameFor(rangerPath, 1))
	if berr != nil {
		t.Fatalf("ranger backup: %v", berr)
	}
	if string(bdata) != string(beforeRanger) {
		t.Error("the ranger backup does not preserve the pre-reinstall bytes")
	}
	// The plan reports the preserved model honestly.
	if desc := res.Plan.Describe(); !strings.Contains(desc, "model: claude-sonnet-4-5") {
		t.Errorf("Describe does not report the preserved model:\n%s", desc)
	}
}

// TestReinstallRefusesUnreadableModelSelection pins the fail-closed
// side of the model policy: an existing same-name file at a managed
// target whose model selection cannot be read safely — missing,
// duplicated, a non-string scalar, or an unsafe value — is never
// silently replaced. That agent alone is skipped with a reason naming
// the file and the exact model problem, the file stays byte-identical
// with no backup taken, and the rest of the run — skills included —
// still installs best-effort.
func TestReinstallRefusesUnreadableModelSelection(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	for _, tc := range []struct {
		name       string
		modelLines string
		wantReason string
	}{
		{"no model field", "", "defines no model field"},
		{"duplicated model", "model: inherit\nmodel: sonnet\n", "more than once"},
		{"non-string model", "model: 5\n", "not a plain string scalar"},
		{"unsafe model", "model: \"son net\"\n", "not a single-line identifier"},
	} {
		global := t.TempDir()
		designerPath := filepath.Join(global, "agents", RoleDesigner+".md")
		writeFileT(t, designerPath, "---\nname: "+RoleDesigner+"\ndescription: pre-existing designer\n"+tc.modelLines+"---\n\nExisting agent body.\n", 0o644)
		before, err := os.ReadFile(designerPath)
		if err != nil {
			t.Fatal(err)
		}

		res, err := runInstall(t, kit, global, false, nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, describeInstallErr(err))
		}
		if res.Plan.Complete() {
			t.Errorf("%s: a run that skips an agent reports Complete", tc.name)
		}
		var designer *AgentPlan
		for _, a := range res.Plan.Agents {
			if a.ID == RoleDesigner {
				designer = a
			} else if a.Action != itemCreate {
				t.Errorf("%s: agent %s = %d, want itemCreate: the refusal must skip only the unreadable-model agent", tc.name, a.ID, a.Action)
			}
		}
		if designer == nil || designer.Action != itemSkip {
			t.Fatalf("%s: designer not skipped", tc.name)
		}
		for _, want := range []string{designerPath, tc.wantReason} {
			if !strings.Contains(designer.Reason, want) {
				t.Errorf("%s: designer reason %q misses %q", tc.name, designer.Reason, want)
			}
		}
		// Never silently replaced: the file is byte-identical and no
		// backup was taken for it.
		after, err := os.ReadFile(designerPath)
		if err != nil || string(after) != string(before) {
			t.Errorf("%s: the unreadable-model file was touched: err=%v", tc.name, err)
		}
		if _, err := os.Lstat(backupNameFor(designerPath, 1)); err == nil {
			t.Errorf("%s: a backup was taken for a file the run refused to touch", tc.name)
		}
		for _, id := range starterSkills {
			if _, err := os.Stat(filepath.Join(global, "skills", id, "SKILL.md")); err != nil {
				t.Errorf("%s: skill %s not installed: %v", tc.name, id, err)
			}
		}
	}
}

// TestForeignTargetModelNotPreserved pins the gate's scope: a target
// file defining a DIFFERENT name is not the agent's definition, so it
// keeps the plain replace-whatever-identity policy — replaced with a
// backup and a fresh "inherit" compose — and its model value never
// leaks into the slot owner's frontmatter.
func TestForeignTargetModelNotPreserved(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	builderPath := filepath.Join(global, "agents", RoleBuilder+".md")
	writeFileT(t, builderPath, "---\nname: someone-else\ndescription: someone else's agent\nmodel: opus\n---\n\nExisting agent body.\n", 0o644)
	before, err := os.ReadFile(builderPath)
	if err != nil {
		t.Fatal(err)
	}

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a foreign-named target: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a fully replaceable state should install Complete:\n%s", res.Plan.Describe())
	}
	fresh, err := os.ReadFile(builderPath)
	if err != nil {
		t.Fatal(err)
	}
	front, err := frontmatterBlock(string(fresh))
	if err != nil {
		t.Fatalf("fresh builder: %v", err)
	}
	if !strings.Contains(front, "model: inherit") {
		t.Errorf("fresh builder did not get the documented inherit compose:\n%s", front)
	}
	if strings.Contains(front, "opus") {
		t.Errorf("the foreign file's model value leaked into the fresh compose:\n%s", front)
	}
	if !strings.Contains(string(fresh), "MARKER-ROLE-"+RoleBuilder) {
		t.Errorf("kit builder not installed at the managed target")
	}
	bdata, berr := os.ReadFile(backupNameFor(builderPath, 1))
	if berr != nil || string(bdata) != string(before) {
		t.Errorf("the foreign-named original was not preserved: err=%v", berr)
	}
}

func TestUnsafeExistingEntriesPartialInstall(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	// A malformed existing agent .md leaves its identity unknown: no
	// agent name is claimed, every agent is skipped, and the entry is
	// left untouched. A safe existing context-task directory is still
	// replaced whole, and the other skills are created.
	rangerPath := filepath.Join(global, "agents", RoleRanger+".md")
	writeFileT(t, rangerPath, "---\n---\n", 0o644)
	oldSkill := filepath.Join(global, "skills", SkillContextTask, "SKILL.md")
	writeFileT(t, oldSkill, "---\nname: context-task\ndescription: existing\ndraft: true\n---\n\nold skill body\n", 0o644)
	writeSettingsFixture(t, global)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over unknown-identity state: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("partial install reports Complete")
	}
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip || !strings.Contains(a.Reason, "cannot be inspected safely") {
			t.Errorf("agent %s = %d reason %q, want a skip with the unsafe-entry reason", a.ID, a.Action, a.Reason)
		}
	}
	// The malformed entry is byte-identical and no agent was written.
	data, err := os.ReadFile(rangerPath)
	if err != nil || string(data) != "---\n---\n" {
		t.Errorf("the malformed entry was touched: err=%v", err)
	}
	for _, spec := range fixedRoles {
		if spec.id == RoleRanger {
			continue
		}
		if _, err := os.Lstat(filepath.Join(global, "agents", spec.id+".md")); err == nil {
			t.Errorf("agent %s was written despite the unknown identity", spec.id)
		}
	}
	// Every skill still installed: context-task replaced (old tree
	// whole in a unique slot under .agentsync-backups/skills/,
	// outside the skills tree), the rest created.
	for _, id := range starterSkills {
		if _, err := os.Stat(filepath.Join(global, "skills", id, "SKILL.md")); err != nil {
			t.Errorf("skill %s not installed: %v", id, err)
		}
	}
	fresh, err := os.ReadFile(filepath.Join(global, "skills", SkillContextTask, "SKILL.md"))
	if err != nil || !strings.Contains(string(fresh), "MARKER-SKILL-"+SkillContextTask) {
		t.Errorf("context-task not replaced with the kit copy: err=%v", err)
	}
	kept, err := os.ReadFile(filepath.Join(global, ".agentsync-backups", "skills", SkillContextTask+".agentsync.backup."+fixtureStamp+".1", "SKILL.md"))
	if err != nil || !strings.Contains(string(kept), "old skill body") {
		t.Errorf("the old context-task tree was not preserved whole: err=%v", err)
	}
	if len(res.Backups) != 1 {
		t.Errorf("kept backups = %v, want exactly the context-task backup slot", res.Backups)
	}
}

func TestSymlinkedRootAndCategoryDirsPartial(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// A symlinked user root skips the WHOLE install: zero writes, no
	// traversal below the anchor, every item skipped with the anchor
	// reason — the requested best-effort policy skips instead of
	// failing.
	global := filepath.Join(t.TempDir(), "claude")
	if err := os.Symlink(t.TempDir(), global); err != nil {
		t.Skip("symlinks unavailable")
	}
	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("symlinked global root: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a symlinked root reports Complete")
	}
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip || !strings.Contains(a.Reason, "symbolic link") {
			t.Errorf("agent %s = %d reason %q, want the anchor skip", a.ID, a.Action, a.Reason)
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Action != itemSkip || !strings.Contains(s.Reason, "symbolic link") {
			t.Errorf("skill %s = %d reason %q, want the anchor skip", s.ID, s.Action, s.Reason)
		}
	}
	if len(res.Written) != 0 || len(res.Backups) != 0 {
		t.Errorf("symlinked root wrote or kept paths: %v %v", res.Written, res.Backups)
	}

	// A symlinked agents directory skips only the agents category; the
	// skills still install.
	global = t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(global, "agents")); err != nil {
		t.Skip("symlinks unavailable")
	}
	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("symlinked agents dir: %v", describeInstallErr(err))
	}
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip || !strings.Contains(a.Reason, "symbolic link") {
			t.Errorf("agents not skipped for the symlinked category: %+v", a)
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Action == itemSkip {
			t.Errorf("skill %s skipped for an agents-dir symlink", s.ID)
		}
		if _, err := os.Stat(filepath.Join(global, "skills", s.ID, "SKILL.md")); err != nil {
			t.Errorf("skill %s not installed: %v", s.ID, err)
		}
	}
	if res.Plan.Complete() {
		t.Error("a partially skipped run reports Complete")
	}

	// A symlinked skills directory skips only the skills category.
	global = t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(global, "skills")); err != nil {
		t.Skip("symlinks unavailable")
	}
	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("symlinked skills dir: %v", describeInstallErr(err))
	}
	for _, s := range res.Plan.Skills {
		if s.Action != itemSkip || !strings.Contains(s.Reason, "symbolic link") {
			t.Errorf("skills not skipped for the symlinked category: %+v", s)
		}
	}
	for _, a := range res.Plan.Agents {
		if a.Action == itemSkip {
			t.Errorf("agent %s skipped for a skills-dir symlink", a.ID)
		}
		if _, err := os.Stat(filepath.Join(global, "agents", a.ID+".md")); err != nil {
			t.Errorf("agent %s not installed: %v", a.ID, err)
		}
	}
	if res.Plan.Complete() {
		t.Error("a partially skipped run reports Complete")
	}
}

func TestAgentTargetSymlinkSkipsAllAgents(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if err := os.MkdirAll(filepath.Join(global, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(global, "agents", RoleRanger+".md")
	if err := os.Symlink("nowhere", target); err != nil {
		t.Skip("symlinks unavailable")
	}

	// A symlinked entry's identity is unknown — it could define any of
	// the seven names — so every agent is skipped and the symlink is
	// left untouched; the skills may still install.
	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a symlinked target: %v", describeInstallErr(err))
	}
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip || !strings.Contains(a.Reason, "cannot be inspected safely") {
			t.Errorf("agent %s = %d reason %q, want the unknown-identity skip", a.ID, a.Action, a.Reason)
		}
	}
	info, err := os.Lstat(target)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the pre-existing symlink was touched: err=%v", err)
	}
	for _, id := range starterSkills {
		if _, err := os.Stat(filepath.Join(global, "skills", id, "SKILL.md")); err != nil {
			t.Errorf("skill %s not installed: %v", id, err)
		}
	}
}

func TestRootNonDirectorySkipsWholeInstall(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// A regular file where the user root should be skips the whole
	// install — zero writes, no traversal below the anchor — without
	// failing, per the best-effort policy.
	rootFile := filepath.Join(t.TempDir(), "claude")
	writeFileT(t, rootFile, "not a directory", 0o644)
	res, err := runInstall(t, kit, rootFile, false, nil)
	if err != nil {
		t.Fatalf("regular file at the user root: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a non-directory root reports Complete")
	}
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip || !strings.Contains(a.Reason, "not a directory") {
			t.Errorf("agent %s = %d reason %q, want the anchor skip", a.ID, a.Action, a.Reason)
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Action != itemSkip || !strings.Contains(s.Reason, "not a directory") {
			t.Errorf("skill %s = %d reason %q, want the anchor skip", s.ID, s.Action, s.Reason)
		}
	}

	// A regular file where the agents or skills directory should be
	// skips that category only; the other still installs.
	for _, name := range []string{"agents", "skills"} {
		global := t.TempDir()
		writeFileT(t, filepath.Join(global, name), "not a directory", 0o644)
		res, err := runInstall(t, kit, global, false, nil)
		if err != nil {
			t.Fatalf("regular file at %q: %v", name, describeInstallErr(err))
		}
		if res.Plan.Complete() {
			t.Errorf("the %q category skip reports Complete", name)
		}
		if name == "agents" {
			for _, a := range res.Plan.Agents {
				if a.Action != itemSkip || !strings.Contains(a.Reason, "not a directory") {
					t.Errorf("agents not skipped: %+v", a)
				}
			}
			for _, s := range res.Plan.Skills {
				if _, err := os.Stat(filepath.Join(global, "skills", s.ID, "SKILL.md")); err != nil {
					t.Errorf("skill %s not installed: %v", s.ID, err)
				}
			}
		} else {
			for _, s := range res.Plan.Skills {
				if s.Action != itemSkip || !strings.Contains(s.Reason, "not a directory") {
					t.Errorf("skills not skipped: %+v", s)
				}
			}
			for _, a := range res.Plan.Agents {
				if _, err := os.Stat(filepath.Join(global, "agents", a.ID+".md")); err != nil {
					t.Errorf("agent %s not installed: %v", a.ID, err)
				}
			}
		}
	}
}

func TestUnsafeAnchorDryRunSkipsWithoutReadingBelow(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// A regular file where the user root belongs: the manifest slot
	// below it cannot even be probed (ENOTDIR), and dry-run planning
	// must stay the best-effort all-skipped result, never a refusal.
	rootFile := filepath.Join(t.TempDir(), "claude")
	writeFileT(t, rootFile, "not a directory", 0o644)
	res, err := runInstall(t, kit, rootFile, true, nil)
	if err != nil {
		t.Fatalf("dry run over a non-directory root: %v", describeInstallErr(err))
	}
	if !res.DryRun {
		t.Error("a dry run must report itself as one")
	}
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip || !strings.Contains(a.Reason, "not a directory") {
			t.Errorf("agent %s = %d reason %q, want the anchor skip", a.ID, a.Action, a.Reason)
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Action != itemSkip || !strings.Contains(s.Reason, "not a directory") {
			t.Errorf("skill %s = %d reason %q, want the anchor skip", s.ID, s.Action, s.Reason)
		}
	}

	// A symlinked user root whose behind-tree holds an undecodable
	// manifest: reading it would follow the anchor, so no run may
	// read it — it can neither refuse this one nor leak into any
	// reason.
	behind := t.TempDir()
	writeFileT(t, installmanifest.Path(behind), "{undecodable", 0o644)
	home := t.TempDir()
	root := filepath.Join(home, ".claude")
	if err := os.Symlink(behind, root); err != nil {
		t.Skip("symlinks unavailable")
	}
	res, err = runInstall(t, kit, root, true, nil)
	if err != nil {
		t.Fatalf("dry run over a symlinked root: %v", describeInstallErr(err))
	}
	if !res.DryRun {
		t.Error("a dry run must report itself as one")
	}
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip || !strings.Contains(a.Reason, "symbolic link") {
			t.Errorf("agent %s = %d reason %q, want the anchor skip", a.ID, a.Action, a.Reason)
		}
		if strings.Contains(a.Reason, installmanifest.Dir(behind)) {
			t.Errorf("skip reason leaks behind-tree state: %s", a.Reason)
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Action != itemSkip || !strings.Contains(s.Reason, "symbolic link") {
			t.Errorf("skill %s = %d reason %q, want the anchor skip", s.ID, s.Action, s.Reason)
		}
		if strings.Contains(s.Reason, installmanifest.Dir(behind)) {
			t.Errorf("skip reason leaks behind-tree state: %s", s.Reason)
		}
	}
	if len(res.Written) != 0 || len(res.Backups) != 0 {
		t.Errorf("the dry run wrote or kept paths: %v %v", res.Written, res.Backups)
	}
}

func TestInvalidKitRefused(t *testing.T) {
	empty := t.TempDir()
	global := t.TempDir()
	_, err := runInstall(t, empty, global, false, nil)
	if err == nil {
		t.Fatal("empty kit: want refusal")
	}
	invalid, ok := err.(*KitInvalidError)
	if !ok {
		t.Fatalf("error type = %T, want *KitInvalidError", err)
	}
	if len(invalid.Problems) == 0 {
		t.Error("KitInvalidError carries no problems")
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("invalid kit still wrote: %v", got)
	}
}

func TestChildRoleSkillReferenceRefused(t *testing.T) {
	// Skill grants follow the fixed mapping exactly: the scout
	// preloads nothing, so any skill it references is out of bounds —
	// even one the researcher may carry; the researcher preloads only
	// its three mapped research skills, so anything else it references
	// is out of bounds; every other child preloads nothing at all —
	// the builder included, whose tools line carries the
	// skill-invocation tool as availability only: a kit role that
	// references no-ai-slop still fails, because the installer grants
	// no skill through the builder's frontmatter and the skill's use
	// stays behavioral, administered by maestro's reconciled task
	// spec; and maestro preloads only context-task, the eight
	// product-management skills, and commit-pr. Each violation
	// fails loudly instead of being silently dropped, granted, or
	// misrepresented.
	for _, tc := range []struct {
		role  string
		skill string
	}{
		{RoleDesigner, SkillReact},
		{RoleBuilder, SkillGo},
		{RoleBuilder, SkillNoAISlop},
		{RoleRanger, SkillPython},
		{RoleRanger, SkillSprintPlanning},
		{RoleScout, SkillGo},
		{RoleScout, SkillWebResearch},
		{RoleScout, SkillNoAISlop},
		{RoleValidator, SkillGo},
		{RoleResearcher, SkillContextTask},
		{RoleResearcher, SkillReact},
		{RoleMaestro, SkillReact},
	} {
		kit := writeKitFixture(t, t.TempDir(), map[string][]string{tc.role: {tc.skill}})
		global := t.TempDir()
		_, err := runInstall(t, kit, global, false, nil)
		if err == nil {
			t.Fatalf("%s granting %s: want refusal", tc.role, tc.skill)
		}
		refused, ok := err.(*RefusedError)
		if !ok {
			t.Fatalf("%s granting %s: want refusal, got %s", tc.role, tc.skill, describeInstallErr(err))
		}
		if !hasString(refused.Reasons, fmt.Sprintf("role grants skill %q", tc.skill)) || !hasString(refused.Reasons, tc.role) {
			t.Errorf("refusal does not identify the grant (%s → %s): %v", tc.role, tc.skill, refused.Reasons)
		}
		if got := allPaths(t, global); len(got) != 0 {
			t.Errorf("refused install still wrote: %v", got)
		}
	}
}

func TestMissingStarterSkillRefused(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	if err := os.RemoveAll(filepath.Join(kit, "skills", SkillGo)); err != nil {
		t.Fatal(err)
	}
	global := t.TempDir()

	_, err := runInstall(t, kit, global, false, nil)
	if err == nil {
		t.Fatal("kit without the go starter skill: want refusal")
	}
	reasons := strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, SkillGo) || !strings.Contains(reasons, "required starter skill not found") {
		t.Errorf("refusal does not name the missing skill: %s", reasons)
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("refused install still wrote: %v", got)
	}
}

func TestMissingRequiredRoleRefused(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	if err := os.Remove(filepath.Join(kit, "roles", RoleResearcher+".md")); err != nil {
		t.Fatal(err)
	}

	_, err := runInstall(t, kit, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("kit without roles/researcher.md: want refusal")
	}
	reasons := strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, RoleResearcher) || !strings.Contains(reasons, "required role file not found") {
		t.Errorf("refusal does not name the missing role: %s", reasons)
	}

	// The scout is equally required: the fixed mapping composes seven
	// roles, and a kit missing any one of them is refused outright.
	kit = writeKitFixture(t, t.TempDir(), nil)
	if err := os.Remove(filepath.Join(kit, "roles", RoleScout+".md")); err != nil {
		t.Fatal(err)
	}
	_, err = runInstall(t, kit, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("kit without roles/scout.md: want refusal")
	}
	reasons = strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, RoleScout) || !strings.Contains(reasons, "required role file not found") {
		t.Errorf("refusal does not name the missing scout role: %s", reasons)
	}
}

func TestSkillSourceSymlinkRefused(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	writeFileT(t, filepath.Join(kit, "outside.md"), "outside the skill directory", 0o644)
	if err := os.Symlink(filepath.Join(kit, "outside.md"), filepath.Join(kit, "skills", SkillReact, "linked.md")); err != nil {
		t.Skip("symlinks unavailable")
	}
	global := t.TempDir()

	_, err := runInstall(t, kit, global, false, nil)
	if err == nil {
		t.Fatal("symlink inside a kit skill directory: want refusal")
	}
	reasons := strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, "symbolic link") || !strings.Contains(reasons, SkillReact) {
		t.Errorf("refusal does not name the symlinked skill source: %s", reasons)
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("refused install still wrote: %v", got)
	}

	// A symlinked subdirectory inside a kit skill is never followed
	// either, even though real subdirectories are copied recursively.
	kit = writeKitFixture(t, t.TempDir(), nil)
	outside := t.TempDir()
	writeFileT(t, filepath.Join(outside, "leak.md"), "behind the symlink", 0o644)
	if err := os.Symlink(outside, filepath.Join(kit, "skills", SkillPython, "linked-dir")); err != nil {
		t.Skip("symlinks unavailable")
	}
	_, err = runInstall(t, kit, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("symlinked skill subdirectory: want refusal")
	}
	reasons = strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, "symbolic link") || !strings.Contains(reasons, SkillPython) {
		t.Errorf("refusal does not name the symlinked subdirectory: %s", reasons)
	}

	// A symlinked skill directory itself is refused, never followed.
	kit = writeKitFixture(t, t.TempDir(), nil)
	if err := os.RemoveAll(filepath.Join(kit, "skills", SkillReact)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(kit, "skills", SkillReact)); err != nil {
		t.Skip("symlinks unavailable")
	}
	_, err = runInstall(t, kit, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("symlinked skill directory root: want refusal")
	}
	reasons = strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, "symbolic link") || !strings.Contains(reasons, SkillReact) {
		t.Errorf("refusal does not name the symlinked skill root: %s", reasons)
	}
}

func TestRollbackOnSkillFailure(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	_, err := runInstall(t, kit, global, false, failedAt("skill:"+SkillReact))
	if err == nil {
		t.Fatal("injected skill failure: want error")
	}
	if !strings.Contains(err.Error(), "rolled back") {
		t.Errorf("error does not mention rollback: %v", err)
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("rollback left paths behind: %v", got)
	}
}

func TestRollbackOnVerifyFailure(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	_, err := runInstall(t, kit, global, false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	if !strings.Contains(err.Error(), "rolled back") {
		t.Errorf("error does not mention rollback: %v", err)
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("rollback left paths behind: %v", got)
	}
}

func TestRollbackRestoresPreexistingOnFailure(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	// A safe pre-existing agent at the managed ranger target (under a
	// different identity) and a safe pre-existing go skill tree with
	// an extra file: both are planned as replaces, so a later
	// injected failure must roll the new files back AND restore these
	// from their backups, byte-identical, with no backup left behind.
	rangerPath := filepath.Join(global, "agents", RoleRanger+".md")
	writeAgentFileT(t, rangerPath, "someone-else")
	goDir := filepath.Join(global, "skills", SkillGo)
	writeFileT(t, filepath.Join(goDir, "SKILL.md"), "---\nname: go\ndescription: existing\n---\n\nold go body\n", 0o644)
	writeFileT(t, filepath.Join(goDir, "extra.md"), "extra pre-existing file\n", 0o644)
	before := allPaths(t, global)
	beforeRanger, err := os.ReadFile(rangerPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeExtra, err := os.ReadFile(filepath.Join(goDir, "extra.md"))
	if err != nil {
		t.Fatal(err)
	}

	_, err = runInstall(t, kit, global, false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	if !strings.Contains(err.Error(), "restored from its backup") {
		t.Errorf("error does not mention the restore: %v", err)
	}
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Errorf("failed run did not restore the pre-existing state:\nbefore=%v\nafter=%v", before, after)
	}
	afterRanger, err := os.ReadFile(rangerPath)
	if err != nil || string(afterRanger) != string(beforeRanger) {
		t.Errorf("pre-existing agent not restored byte-identical: err=%v", err)
	}
	afterExtra, err := os.ReadFile(filepath.Join(goDir, "extra.md"))
	if err != nil || string(afterExtra) != string(beforeExtra) {
		t.Errorf("pre-existing skill tree not restored whole: err=%v", err)
	}
	if got := allPaths(t, global); hasString(got, ".agentsync.backup.") {
		t.Errorf("backups left behind after a fully restored rollback: %v", got)
	}
}

// TestRollbackKeepsRestoredDirectoryOnVerifyFailure is the focused
// companion to TestRollbackRestoresPreexistingOnFailure: that test
// proves the restored tree's bytes and the whole path set, and this one
// pins the one shape it cannot — a restored pre-existing skill
// directory that the rollback could silently delete if its
// own-directory bookkeeping ever dropped the restore. An EMPTY tree
// is replaceable like any other, and os.Remove succeeds on an empty
// directory, so a bookkeeping bug would remove the user's restored
// directory in the run-created cleanup phase and still report a clean
// rollback; the restored directory must instead survive as the real
// directory it always was, with the run's backup tree gone — in this
// shape the only observable proof that the tree was moved back rather
// than left as the run's own emptied replacement.
func TestRollbackKeepsRestoredDirectoryOnVerifyFailure(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	goDir := filepath.Join(global, "skills", SkillGo)
	if err := os.MkdirAll(goDir, 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := runInstall(t, kit, global, false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	info, err := os.Lstat(goDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Errorf("the restored pre-existing skill directory did not survive the rollback as a real directory: err=%v info=%v", err, info)
	}
	if _, err := os.Lstat(filepath.Join(global, ".agentsync-backups")); !os.IsNotExist(err) {
		t.Errorf("the run's backup tree survived a fully restored rollback: err=%v", err)
	}
}

func TestRollbackKeepsBackupWhenRestoreCannotComplete(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions are not enforced when tests run as root")
	}
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	rangerPath := filepath.Join(global, "agents", RoleRanger+".md")
	writeAgentFileT(t, rangerPath, "someone-else")
	agentsDir := filepath.Join(global, "agents")

	// After every write the agents directory goes read-only, then the
	// run fails: rollback cannot remove this run's files, so the
	// original slot stays occupied and the backup must be kept and
	// named for manual recovery — the occupied slot is never clobbered
	// to force a restore.
	lock := func(stage string) error {
		if stage != "verify" {
			return nil
		}
		if err := os.Chmod(agentsDir, 0o555); err != nil {
			return err
		}
		return errors.New("injected failure with a read-only agents directory")
	}
	_, err := runInstall(t, kit, global, false, lock)
	if err == nil {
		t.Fatal("injected failure: want error")
	}
	if !strings.Contains(err.Error(), "manual recovery") {
		t.Errorf("error does not point at manual recovery: %v", err)
	}
	if !strings.Contains(err.Error(), "rollback incomplete") {
		t.Errorf("error does not report the leftover paths: %v", err)
	}
	backup := backupNameFor(rangerPath, 1)
	bdata, berr := os.ReadFile(backup)
	if berr != nil {
		t.Fatalf("backup kept for manual recovery: %v", berr)
	}
	if !strings.Contains(string(bdata), "someone-else") {
		t.Error("backup does not hold the pre-existing original")
	}
	// The occupied slot was not clobbered: this run's file is still
	// there, and the original survives in the kept backup.
	data, err := os.ReadFile(rangerPath)
	if err != nil || !strings.Contains(string(data), "MARKER-ROLE-"+RoleRanger) {
		t.Errorf("the occupied original slot was clobbered: err=%v", err)
	}
	if err := os.Chmod(agentsDir, 0o755); err != nil {
		t.Fatalf("restoring the directory mode for cleanup: %v", err)
	}
}

func TestSettingsJSONNeverModified(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	settings := writeSettingsFixture(t, global)

	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install beside settings.json: %v", err)
	}
	data, err := os.ReadFile(settings)
	if err != nil || string(data) != `{"keep": true, "permissions": {"allow": [], "deny": []}}` {
		t.Errorf("settings.json content changed: err=%v", err)
	}
	info, err := os.Lstat(settings)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("settings.json mode = %v err=%v, want 0600 preserved", info, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Error("settings.json became a symlink")
	}
}

func TestProjectOverrideWarningsSurfaceInPlan(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	project := t.TempDir()
	// A NESTED project agent, identified by frontmatter name — the way
	// Claude Code resolves project agents — plus project settings.
	writeAgentFileT(t, filepath.Join(project, ".claude", "agents", "team", RoleMaestro+".md"), RoleMaestro)
	writeFileT(t, filepath.Join(project, ".claude", "settings.json"), "{}", 0o644)
	before := allPaths(t, project)

	res, err := Run(Options{
		KitRoot:    kit,
		GlobalRoot: global,
		ProjectDir: project,
		DryRun:     true,
	})
	if err != nil {
		t.Fatalf("dry-run with project overrides: %v", err)
	}
	if !hasString(res.Plan.Warnings, "project agent") || !hasString(res.Plan.Warnings, RoleMaestro) {
		t.Errorf("warnings = %v, want the nested project agent override warning", res.Plan.Warnings)
	}
	if !hasString(res.Plan.Warnings, "project settings") {
		t.Errorf("warnings = %v, want the project settings warning", res.Plan.Warnings)
	}
	if !hasString(res.Plan.Warnings, "not detectable from here") {
		t.Errorf("warnings = %v, want the beyond-cwd standing warning", res.Plan.Warnings)
	}
	if !strings.Contains(res.Plan.Describe(), "warning:") {
		t.Error("Describe does not render warnings")
	}
	if after := allPaths(t, project); !reflect.DeepEqual(before, after) {
		t.Errorf("project state changed:\nbefore=%v\nafter=%v", before, after)
	}
}

func TestPlanDescribe(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	res, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	text := res.Plan.Describe()
	for _, want := range []string{
		"validated",
		filepath.ToSlash(filepath.Join("agents", RoleMaestro+".md")),
		filepath.ToSlash(filepath.Join("skills", SkillGo)),
		"settings.json is never read or modified",
		"claude --agent maestro",
		"claude --agent researcher",
		"model: inherit",
		"preloaded: context-task, competitive-brief, metrics-review, product-brainstorming, roadmap-update, sprint-planning, stakeholder-update, synthesize-research, write-spec, commit-pr",
		"preloaded: web-research, docs-research, papers-research",
		"identified by frontmatter name",
		"the user owns ALL validation",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Describe missing %q:\n%s", want, text)
		}
	}
	for _, spec := range fixedRoles {
		if !strings.Contains(text, spec.id) {
			t.Errorf("Describe missing role %q:\n%s", spec.id, text)
		}
	}
}

// writeAgentFileT writes a pre-existing Claude Code agent definition
// with the given frontmatter name.
func writeAgentFileT(t *testing.T, path, name string) {
	t.Helper()
	writeFileT(t, path, fmt.Sprintf("---\nname: %s\ndescription: pre-existing agent %s\n---\n\nExisting agent body.\n", name, name), 0o644)
}

// TestAgentNameStrictScalarIdentity pins the identity parser directly.
// A valid string scalar name — plain or quoted — is extracted verbatim
// (the regression this guards: the previous *yaml.Node field decode
// made yaml.v3 error out even for these, so every readable,
// well-formed agent file read as ambiguous), unknown fields are
// allowed, and everything that is not a clean usable string name —
// malformed YAML, a duplicated name field, a non-string or blank
// name, or frontmatter that is not a mapping — is refused with a
// message that names the file but never quotes its content. No
// fixture here touches a real home directory: everything lives under
// t.TempDir().
func TestAgentNameStrictScalarIdentity(t *testing.T) {
	dir := t.TempDir()
	const marker = "MARKER-REFUSAL-CONTENT"

	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		writeFileT(t, path, content, 0o644)
		return path
	}

	for _, tc := range []struct {
		file, content, want string
	}{
		{"plain.md", "---\nname: maestro\n---\n\nbody\n", "maestro"},
		{"quoted.md", "---\nname: \"the-ranger\"\n---\n\nbody\n", "the-ranger"},
		{"spelled.md", "---\nname: some multi word name\n---\n\nbody\n", "some multi word name"},
		{"unknown-fields.md", "---\nname: builder\ndescription: d\nunknown_future_field: [a, b]\n---\n\nbody\n", "builder"},
		{"dup-unknown-field.md", "---\nname: researcher\ndescription: one\ndescription: two\n---\n\nbody\n", "researcher"},
		{"body-after.md", "---\nname: designer\n---\n\nname: not-frontmatter\n", "designer"},
	} {
		got, err := agentName(write(tc.file, tc.content))
		if err != nil || got != tc.want {
			t.Errorf("agentName(%s) = %q, %v; want %q, no error", tc.file, got, err, tc.want)
		}
	}

	for _, tc := range []struct{ file, content string }{
		{"no-frontmatter.md", "no frontmatter here " + marker + "\n"},
		{"unterminated.md", "---\nname: " + marker + "\n"},
		{"empty-block.md", "---\n---\n"},
		{"nameless.md", "---\ndescription: no name field " + marker + "\n---\n\nbody\n"},
		{"null-name.md", "---\nname:\n---\n\nbody " + marker + "\n"},
		{"blank-name.md", "---\nname: \"   \"\n---\n\nbody " + marker + "\n"},
		{"int-name.md", "---\nname: 42\n---\n\nbody " + marker + "\n"},
		{"bool-name.md", "---\nname: true\n---\n\nbody " + marker + "\n"},
		{"seq-name.md", "---\nname: [" + marker + ", b]\n---\n\nbody\n"},
		{"map-name.md", "---\nname: {first: " + marker + "}\n---\n\nbody\n"},
		{"dup-name.md", "---\nname: alpha-" + marker + "\nname: beta-" + marker + "\n---\n\nbody\n"},
		{"malformed.md", "---\nname: \"" + marker + "-unterminated\n---\n\nbody\n"},
		{"scalar-doc.md", "---\n" + marker + " as a scalar document\n---\n\nbody\n"},
		{"comment-only.md", "---\n# only a comment " + marker + "\n---\n\nbody\n"},
	} {
		path := write(tc.file, tc.content)
		got, err := agentName(path)
		if err == nil {
			t.Errorf("agentName(%s) = %q, want a refusal", tc.file, got)
			continue
		}
		if !strings.Contains(err.Error(), path) {
			t.Errorf("agentName(%s) refusal does not name the file: %v", tc.file, err)
		}
		if strings.Contains(err.Error(), marker) {
			t.Errorf("agentName(%s) refusal quotes file content: %v", tc.file, err)
		}
	}
}

func TestNestedSameNameAgentReplacedWithBackup(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	nested := filepath.Join(global, "agents", "team", RoleMaestro+".md")
	writeAgentFileT(t, nested, RoleMaestro)
	beforeNested, err := os.ReadFile(nested)
	if err != nil {
		t.Fatal(err)
	}

	// Claude Code resolves agents by frontmatter name and scans
	// recursively, so a same-name definition nested anywhere collides
	// with the flat target: the best-effort policy backs the nested
	// original up IN PLACE (renamed to a unique non-.md sibling) and
	// installs the kit's agent, leaving exactly one definition of the
	// name.
	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("nested same-name user agent: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Error("a replaceable nested collision should install Complete")
	}
	data, err := os.ReadFile(filepath.Join(global, "agents", RoleMaestro+".md"))
	if err != nil || !strings.Contains(string(data), "MARKER-ROLE-"+RoleMaestro) {
		t.Errorf("kit maestro not installed at the managed target: err=%v", err)
	}
	backup := backupNameFor(nested, 1)
	bdata, berr := os.ReadFile(backup)
	if berr != nil {
		t.Fatalf("nested original not preserved: %v", berr)
	}
	if string(bdata) != string(beforeNested) {
		t.Error("nested original not preserved byte-identical in its backup")
	}
	if strings.HasSuffix(backup, ".md") || filepath.Ext(backup) == ".md" {
		t.Errorf("nested backup %s is a .md agent definition", backup)
	}
	if len(res.Backups) != 1 {
		t.Errorf("kept backups = %v, want exactly the nested sibling", res.Backups)
	}
}

func TestSameNameAgentUnderDifferentFileNameReplaced(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	custom := filepath.Join(global, "agents", "custom.md")
	writeAgentFileT(t, custom, RoleRanger)
	beforeCustom, err := os.ReadFile(custom)
	if err != nil {
		t.Fatal(err)
	}

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("same-name agent under a different file name: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Error("a replaceable different-file-name collision should install Complete")
	}
	data, err := os.ReadFile(filepath.Join(global, "agents", RoleRanger+".md"))
	if err != nil || !strings.Contains(string(data), "MARKER-ROLE-"+RoleRanger) {
		t.Errorf("kit ranger not installed at the managed target: err=%v", err)
	}
	bdata, berr := os.ReadFile(backupNameFor(custom, 1))
	if berr != nil || string(bdata) != string(beforeCustom) {
		t.Errorf("the differently-named original was not preserved: err=%v", berr)
	}
}

func TestFlatTargetWithDifferentNameReplaced(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	maestroPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeAgentFileT(t, maestroPath, "someone-else")
	before, err := os.ReadFile(maestroPath)
	if err != nil {
		t.Fatal(err)
	}

	// A safe regular file at the managed exact target is replaced
	// whatever identity it declares: the user asked for override, and
	// the original survives whole in a non-.md backup sibling.
	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("pre-existing file at a write target: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Error("a replaceable flat target should install Complete")
	}
	data, err := os.ReadFile(maestroPath)
	if err != nil || !strings.Contains(string(data), "MARKER-ROLE-"+RoleMaestro) {
		t.Errorf("kit maestro not installed at the managed target: err=%v", err)
	}
	bdata, berr := os.ReadFile(backupNameFor(maestroPath, 1))
	if berr != nil || string(bdata) != string(before) {
		t.Errorf("the pre-existing original was not preserved: err=%v", berr)
	}
}

func TestOtherNameNestedAgentLeavesInstallClean(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	nested := filepath.Join(global, "agents", "team", "other.md")
	writeAgentFileT(t, nested, "other")
	writeFileT(t, filepath.Join(global, "agents", "notes.txt"), "not an agent definition", 0o644)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install beside unrelated nested agents: %v", describeInstallErr(err))
	}
	data, err := os.ReadFile(nested)
	if err != nil || !strings.Contains(string(data), "Existing agent body.") {
		t.Errorf("unrelated nested agent was disturbed: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(global, "agents", "notes.txt")); err != nil {
		t.Errorf("non-agent file was disturbed: %v", err)
	}
	if want := len(fixedRoles) + len(starterSkills); len(res.Written) != want {
		t.Errorf("written = %d, want %d", len(res.Written), want)
	}
	if !res.Plan.Complete() {
		t.Error("an install beside unrelated agents should be Complete")
	}
}

func TestAmbiguousExistingAgentEntriesSkipAgents(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// caseFor builds one subtest body: the agents are all skipped
	// (identity unknown or ambiguous), the entries are left
	// untouched, and the skills still install.
	caseFor := func(t *testing.T, global string, seed func()) {
		t.Helper()
		seed()
		before := allPaths(t, global)
		res, err := runInstall(t, kit, global, false, nil)
		if err != nil {
			t.Fatalf("best-effort install: %v", describeInstallErr(err))
		}
		if res.Plan.Complete() {
			t.Error("an agents-skipped run reports Complete")
		}
		for _, a := range res.Plan.Agents {
			if a.Action != itemSkip || !strings.Contains(a.Reason, "cannot be inspected safely") {
				t.Errorf("agent %s = %d reason %q, want the unknown-identity skip", a.ID, a.Action, a.Reason)
			}
		}
		if changed := changedOutside(before, allPaths(t, global), "skills"); len(changed) > 0 {
			t.Errorf("state outside skills changed:\nchanged=%v\nbefore=%v", changed, before)
		}
		for _, id := range starterSkills {
			if _, err := os.Stat(filepath.Join(global, "skills", id, "SKILL.md")); err != nil {
				t.Errorf("skill %s not installed: %v", id, err)
			}
		}
	}

	// A malformed .md (no frontmatter at all) has an undeterminable
	// identity: every agent is skipped.
	t.Run("malformed", func(t *testing.T) {
		global := t.TempDir()
		writeFileT(t, filepath.Join(global, "agents", "draft.md"), "no frontmatter here\n", 0o644)
		caseFor(t, global, func() {})
		if data, err := os.ReadFile(filepath.Join(global, "agents", "draft.md")); err != nil || string(data) != "no frontmatter here\n" {
			t.Errorf("the malformed entry was touched: err=%v", err)
		}
	})

	// A nameless frontmatter is equally ambiguous.
	t.Run("nameless", func(t *testing.T) {
		global := t.TempDir()
		caseFor(t, global, func() {
			writeFileT(t, filepath.Join(global, "agents", "nameless.md"), "---\ndescription: no name field\n---\n\nbody\n", 0o644)
		})
	})

	// A non-string name (a YAML integer) is not a usable identity.
	t.Run("integer-name", func(t *testing.T) {
		global := t.TempDir()
		caseFor(t, global, func() {
			writeFileT(t, filepath.Join(global, "agents", "numbered.md"), "---\nname: 7\n---\n\nbody\n", 0o644)
		})
	})

	// A duplicated name FIELD inside one file is an ambiguous identity.
	t.Run("duplicated-name-field", func(t *testing.T) {
		global := t.TempDir()
		caseFor(t, global, func() {
			writeFileT(t, filepath.Join(global, "agents", "twice-named.md"), "---\nname: spy\nname: shadow\n---\n\nbody\n", 0o644)
		})
	})

	// An unreadable .md cannot be identified (not meaningful when
	// tests run as root, which reads through modes).
	if os.Geteuid() != 0 {
		t.Run("unreadable", func(t *testing.T) {
			global := t.TempDir()
			unreadable := filepath.Join(global, "agents", "secret.md")
			writeFileT(t, unreadable, "---\nname: hidden\n---\n\nbody\n", 0o644)
			if err := os.Chmod(unreadable, 0o000); err != nil {
				t.Skipf("chmod unavailable: %v", err)
			}
			caseFor(t, global, func() {})
			if info, err := os.Lstat(unreadable); err != nil || info.Mode().Perm() != 0 {
				t.Errorf("the unreadable entry was touched: err=%v", err)
			}
			os.Chmod(unreadable, 0o644)
		})
	}

	// A symlinked .md in the tree is never followed, so its identity is
	// unknown: every agent is skipped.
	t.Run("symlinked-file", func(t *testing.T) {
		global := t.TempDir()
		if err := os.MkdirAll(filepath.Join(global, "agents"), 0o755); err != nil {
			t.Fatal(err)
		}
		target := t.TempDir()
		writeAgentFileT(t, filepath.Join(target, RoleBuilder+".md"), RoleBuilder)
		if err := os.Symlink(filepath.Join(target, RoleBuilder+".md"), filepath.Join(global, "agents", "linked.md")); err != nil {
			t.Skip("symlinks unavailable")
		}
		caseFor(t, global, func() {})
		if info, err := os.Lstat(filepath.Join(global, "agents", "linked.md")); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("the symlinked entry was touched: err=%v", err)
		}
	})

	// A symlinked subdirectory cannot be scanned safely: whatever it
	// defines is unknown, so every agent is skipped.
	t.Run("symlinked-subdir", func(t *testing.T) {
		global := t.TempDir()
		if err := os.MkdirAll(filepath.Join(global, "agents"), 0o755); err != nil {
			t.Fatal(err)
		}
		target := t.TempDir()
		writeAgentFileT(t, filepath.Join(target, RoleBuilder+".md"), RoleBuilder)
		if err := os.Symlink(target, filepath.Join(global, "agents", "subdir")); err != nil {
			t.Skip("symlinks unavailable")
		}
		caseFor(t, global, func() {})
	})
}

// changedOutside returns every path that differs between before and
// after and is neither prefix itself nor lives under it (a
// slash-relative path, matching allPaths): the caller excludes a whole
// freshly created category — the skills tree — while every other path
// must be unchanged.
func changedOutside(before, after []string, prefix string) []string {
	inBefore := make(map[string]bool, len(before))
	for _, p := range before {
		inBefore[p] = true
	}
	inAfter := make(map[string]bool, len(after))
	for _, p := range after {
		inAfter[p] = true
	}
	var changed []string
	for _, p := range after {
		if !inBefore[p] && p != prefix && !strings.HasPrefix(p, prefix+"/") {
			changed = append(changed, p)
		}
	}
	for _, p := range before {
		if !inAfter[p] && p != prefix && !strings.HasPrefix(p, prefix+"/") {
			changed = append(changed, p)
		}
	}
	return changed
}

// TestDuplicateAgentNameSkipsOnlyThatAgent pins the two duplicate-name
// cases: a MAPPED name defined at multiple paths is a knowable but
// ambiguous identity, so only that agent is skipped while every other
// agent still installs; a duplicate name no mapped agent claims is
// irrelevant to this install and leaves the plan Complete.
func TestDuplicateAgentNameSkipsOnlyThatAgent(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// The kit's ranger name defined at two different paths: only
	// ranger is skipped, its reason names the ambiguity, and both
	// files are left untouched. Everything else installs.
	global := t.TempDir()
	first := filepath.Join(global, "agents", RoleRanger+".md")
	second := filepath.Join(global, "agents", "team", "other.md")
	writeAgentFileT(t, first, RoleRanger)
	writeAgentFileT(t, second, RoleRanger)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a duplicated mapped name: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a run with a skipped agent reports Complete")
	}
	for _, a := range res.Plan.Agents {
		if a.ID == RoleRanger {
			if a.Action != itemSkip || !strings.Contains(a.Reason, "defined at multiple paths") {
				t.Errorf("ranger = %d reason %q, want the ambiguity skip", a.Action, a.Reason)
			}
			continue
		}
		if a.Action != itemCreate {
			t.Errorf("agent %s = %d, want itemCreate: the ranger ambiguity must not skip it", a.ID, a.Action)
		}
		if _, err := os.Stat(filepath.Join(global, "agents", a.ID+".md")); err != nil {
			t.Errorf("agent %s not installed: %v", a.ID, err)
		}
	}
	for _, p := range []string{first, second} {
		if data, err := os.ReadFile(p); err != nil || !strings.Contains(string(data), "pre-existing agent") {
			t.Errorf("the duplicated definition %s was touched: err=%v", p, err)
		}
	}

	// A duplicate name no mapped agent claims stays irrelevant: the
	// plan is Complete and nothing pre-existing is touched.
	global = t.TempDir()
	writeAgentFileT(t, filepath.Join(global, "agents", "one.md"), "outsider")
	writeAgentFileT(t, filepath.Join(global, "agents", "nested", "two.md"), "outsider")

	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a duplicated foreign name: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Error("a duplicate name no mapped agent claims must not skip anything")
	}
	for _, p := range []string{
		filepath.Join(global, "agents", "one.md"),
		filepath.Join(global, "agents", "nested", "two.md"),
	} {
		if data, err := os.ReadFile(p); err != nil || !strings.Contains(string(data), "pre-existing agent") {
			t.Errorf("the foreign duplicate %s was touched: err=%v", p, err)
		}
	}
}

// TestCrossIdentityManagedTarget pins the planner's deterministic
// ownership when one existing file matters to two agents at once:
// the file at X's managed target may carry a DIFFERENT mapped name.
// The path owner replaces it exactly once, and the name claimant
// installs fresh — in either write order — but when the path owner
// is itself skipped, the file stays live and the name claimant is
// skipped too, so the run never renames one original twice and
// never leaves two live definitions of a name.
func TestCrossIdentityManagedTarget(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// ranger's managed target file defines the name maestro: ranger
	// owns the single backup rename, maestro installs fresh, and
	// the old definition survives exactly once.
	global := t.TempDir()
	rangerPath := filepath.Join(global, "agents", RoleRanger+".md")
	writeAgentFileT(t, rangerPath, RoleMaestro)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a cross-identity target: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a safe cross-identity target should install Complete:\n%s", res.Plan.Describe())
	}
	for _, a := range res.Plan.Agents {
		switch a.ID {
		case RoleMaestro:
			if a.Action != itemCreate {
				t.Errorf("maestro = %d, want itemCreate: its claim on ranger.md was dropped", a.Action)
			}
		case RoleRanger:
			if a.Action != itemReplace || len(a.Backups) != 1 || a.Backups[0].Original != rangerPath {
				t.Errorf("ranger = %d backups %v, want exactly one backup of its own target", a.Action, a.Backups)
			}
		default:
			if a.Action != itemCreate {
				t.Errorf("agent %s = %d, want itemCreate", a.ID, a.Action)
			}
		}
	}
	if len(res.Backups) != 1 {
		t.Errorf("kept backups = %v, want exactly the ranger target", res.Backups)
	}
	fresh, err := os.ReadFile(filepath.Join(global, "agents", RoleMaestro+".md"))
	if err != nil || !strings.Contains(string(fresh), "MARKER-ROLE-"+RoleMaestro) {
		t.Errorf("maestro not installed: err=%v", err)
	}
	kept, err := os.ReadFile(backupNameFor(rangerPath, 1))
	if err != nil || !strings.Contains(string(kept), "pre-existing agent") {
		t.Errorf("the cross-identity file was not preserved exactly once: err=%v", err)
	}

	// The mirrored order — designer's target file defines the name
	// ranger, and the name claimant writes FIRST — must behave the
	// same: designer owns the single rename, ranger installs fresh.
	global = t.TempDir()
	designerPath := filepath.Join(global, "agents", RoleDesigner+".md")
	writeAgentFileT(t, designerPath, RoleRanger)

	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a mirrored cross-identity target: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a safe cross-identity target should install Complete:\n%s", res.Plan.Describe())
	}
	for _, a := range res.Plan.Agents {
		switch a.ID {
		case RoleRanger:
			if a.Action != itemCreate {
				t.Errorf("ranger = %d, want itemCreate: its claim on designer.md was dropped", a.Action)
			}
		case RoleDesigner:
			if a.Action != itemReplace || len(a.Backups) != 1 || a.Backups[0].Original != designerPath {
				t.Errorf("designer = %d backups %v, want exactly one backup of its own target", a.Action, a.Backups)
			}
		default:
			if a.Action != itemCreate {
				t.Errorf("agent %s = %d, want itemCreate", a.ID, a.Action)
			}
		}
	}
	if len(res.Backups) != 1 {
		t.Errorf("kept backups = %v, want exactly the designer target", res.Backups)
	}

	// When the path owner is itself skipped — ranger's name is
	// duplicated elsewhere — the cross-identity file stays live, so
	// maestro is skipped too, with a reason naming the file: no
	// second live definition of the name is ever created, and no
	// backup is taken.
	global = t.TempDir()
	rangerPath = filepath.Join(global, "agents", RoleRanger+".md")
	writeAgentFileT(t, rangerPath, RoleMaestro)
	writeAgentFileT(t, filepath.Join(global, "agents", "team", "one.md"), RoleRanger)
	writeAgentFileT(t, filepath.Join(global, "agents", "team", "two.md"), RoleRanger)

	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a cross-identity target with a skipped owner: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a run with skipped agents reports Complete")
	}
	for _, a := range res.Plan.Agents {
		switch a.ID {
		case RoleMaestro:
			if a.Action != itemSkip || !strings.Contains(a.Reason, "managed target") {
				t.Errorf("maestro = %d reason %q, want the cross-identity skip", a.Action, a.Reason)
			}
		case RoleRanger:
			if a.Action != itemSkip || !strings.Contains(a.Reason, "defined at multiple paths") {
				t.Errorf("ranger = %d reason %q, want the duplicate-name skip", a.Action, a.Reason)
			}
		default:
			if a.Action != itemCreate {
				t.Errorf("agent %s = %d, want itemCreate", a.ID, a.Action)
			}
		}
	}
	if data, err := os.ReadFile(rangerPath); err != nil || !strings.Contains(string(data), "pre-existing agent") {
		t.Errorf("the cross-identity file was touched: err=%v", err)
	}
	if len(res.Backups) != 0 {
		t.Errorf("kept backups = %v, want none: nothing was replaced", res.Backups)
	}
	if _, err := os.Stat(filepath.Join(global, "agents", RoleMaestro+".md")); err == nil {
		t.Error("maestro was written despite the skipped path owner")
	}
}

// legacyResearcherFileT writes the researcher file exactly as the
// PREVIOUS installer version generated it at a managed target: the
// same frontmatter emission (name, description, tools, model — in
// that order, no skills key), the former read+web tools line — now
// the scout's const, since the old researcher became the scout —
// a kit-sourced description and role body, and the frozen legacy
// tail (the no-preload children boundaries bullet plus the old
// researcher no-shell caveat, now the scout's). It is the
// byte-exact stand-in for a real previous install, so the migration
// tests exercise the classifier against genuine old output rather
// than an approximation.
func legacyResearcherFileT(t *testing.T, path, description, body string) string {
	t.Helper()
	content := "---\nname: " + RoleResearcher + "\ndescription: " + description + "\ntools: " + toolsScout + "\nmodel: inherit\n---\n\n" + body + legacyResearcherTail
	writeFileT(t, path, content, 0o644)
	return path
}

// editModelLineT rewrites one existing agent file's frontmatter model
// line to model, standing in for the user's own selection edit: the
// one field this kit's reinstall preserves. The edit must apply, so
// a fixture change that drops the model line fails the test instead
// of silently testing the wrong thing.
func editModelLineT(t *testing.T, path, model string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "model: inherit\n", "model: "+model+"\n", 1)
	if edited == string(data) {
		t.Fatalf("the model line edit did not apply to %s", path)
	}
	writeFileT(t, path, edited, 0o644)
}

// TestLegacyResearcherTailPinnedToScoutComposition guards the frozen
// migration fingerprint: the previous installer's composed researcher
// tail must stay byte-identical to what the live composition now
// writes for the scout, because the scout inherited the old
// researcher's exact boundaries bullet and no-shell note. A failure
// here means the boundaries or note text drifted and recognition of
// real previous-install files is broken: re-pin the legacy constant
// deliberately, never silently.
func TestLegacyResearcherTailPinnedToScoutComposition(t *testing.T) {
	live := boundariesSection(roleSpec{id: RoleScout, tools: toolsScout}) + scoutShellNote
	if legacyResearcherTail != live {
		t.Errorf("the frozen legacy researcher fingerprint diverged from the live scout composition:\nlegacy tail = %q\nlive scout tail = %q", legacyResearcherTail, live)
	}
}

// TestFormerResearcherTailPinnedToLiveBoundaries guards the frozen
// former-tail fingerprint's boundaries half: the paper-workflow
// change extended only the researcher's note, so the frozen former
// tail's boundaries section must stay byte-identical to the live
// researcher boundaries. The note half is deliberately NOT
// live-pinned — no live composition writes the former note anymore —
// but the former tail must not end with the LIVE note either: that
// would mean the note was never actually extended and the frozen
// constant is silently matching current output it must not.
func TestFormerResearcherTailPinnedToLiveBoundaries(t *testing.T) {
	if !strings.HasPrefix(formerResearcherTail, boundariesSection(specForID(RoleResearcher))) {
		t.Error("the frozen former researcher tail's boundaries half diverged from the live researcher boundaries")
	}
	if strings.HasSuffix(formerResearcherTail, researcherShellNote) {
		t.Error("the frozen former tail still ends with the live researcher note; the note was extended for the paper workflow and the frozen tail must keep the former note")
	}
}

// TestPriorResearcherTailPinnedToLiveBoundaries guards the frozen
// prior-tail fingerprint's boundaries half: the draft-workflow
// pre-approval change extended only the researcher's note, so the
// frozen prior tail's boundaries section must stay byte-identical to
// the live researcher boundaries. The note half is deliberately NOT
// live-pinned — no live composition writes the per-access-approval
// note anymore — but the prior tail must not end with the LIVE note
// either: that would mean the note was never actually changed and
// the frozen constant is silently matching current output it must
// not. The prior note must still carry what it froze: the
// per-access approval wording the live note replaced.
func TestPriorResearcherTailPinnedToLiveBoundaries(t *testing.T) {
	if !strings.HasPrefix(priorResearcherTail, boundariesSection(specForID(RoleResearcher))) {
		t.Error("the frozen prior researcher tail's boundaries half diverged from the live researcher boundaries")
	}
	if strings.HasSuffix(priorResearcherTail, researcherShellNote) {
		t.Error("the frozen prior tail still ends with the live researcher note; the note was changed for the draft-workflow pre-approval and the frozen tail must keep the per-access-approval note")
	}
	if !strings.Contains(priorResearcherTail, "explicit user approval for every draft access") {
		t.Error("the frozen prior tail lost the per-access-approval wording it must freeze byte-exact")
	}
}

// TestClassifyResearcherFile pins the migration fingerprint directly,
// at the classifier: byte-exact files of every composer generation —
// the legacy subagent researcher, the paper-workflow predecessor's
// current shape, the preceding version's per-access-approval
// output, and this installer's own current output — are all
// identified WITH CERTAINTY as kit-generated, and so is any
// generation whose ONLY user edit is a valid model value, the one
// field a reinstall preserves, while everything else — a one-word
// edit, an appended note, a truncated tail, an added frontmatter
// field, a skills key the composer never wrote there, a wrong tools
// line, a tools line and tail from different generations, a
// hand-written researcher, or a missing, non-string, or unsafe model
// value — fails closed as customized, while a file that does not
// define the name is foreign and none of the migration gate's
// business.
func TestClassifyResearcherFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		writeFileT(t, path, content, 0o644)
		return path
	}

	// This installer's own current output, composed exactly as Run
	// composes it.
	current, err := agentMarkdown(&roleDoc{
		Path:        "roles/researcher.md",
		ID:          RoleResearcher,
		Description: "Fixture researcher — investigates independently.",
		Skills:      []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch},
		Body:        fixtureRoleBody(RoleResearcher),
	}, specForID(RoleResearcher), modelInherit)
	if err != nil {
		t.Fatalf("composing the current researcher: %v", err)
	}

	// The paper-workflow predecessor's output: the former version's
	// current shape — the same frontmatter emission and body with the
	// former read+web tools line and the frozen former tail. Both
	// edits must apply, or the fixture silently tests the wrong
	// generation.
	former := strings.Replace(current, "tools: "+toolsResearcher+"\n", "tools: "+toolsScout+"\n", 1)
	former = strings.Replace(former, currentResearcherTail(), formerResearcherTail, 1)
	if !strings.Contains(former, "tools: "+toolsScout+"\n") || !strings.HasSuffix(former, formerResearcherTail) {
		t.Fatal("the former-generation fixture edits did not apply")
	}

	// The immediately preceding version's output: the same
	// frontmatter emission and tools line as the current shape, with
	// the frozen prior tail — the note that still demanded an
	// explicit approval for every draft access, before the draft
	// workflow became pre-approved. The edit must apply, or the
	// fixture silently tests the wrong generation.
	prior := strings.Replace(current, currentResearcherTail(), priorResearcherTail, 1)
	if !strings.HasSuffix(prior, priorResearcherTail) || prior == current {
		t.Fatal("the prior-generation fixture edit did not apply")
	}

	legacyPath := legacyResearcherFileT(t, filepath.Join(dir, "legacy.md"), "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))
	legacyContent, err := os.ReadFile(legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	legacy := string(legacyContent)

	// One-word edit inside the preserved tail — the addressee word
	// "Maestro", which sits alone at its line's end, so the
	// replacement genuinely applies rather than straddling the tail's
	// line wrap: customized output fails closed.
	edited := strings.Replace(legacy, "Maestro", "The user", 1)
	if edited == legacy {
		t.Fatal("the edit fixture did not apply")
	}
	// An appended user note: the old file plus user content.
	appended := legacy + "\n# My own notes on this agent.\n"
	// A truncated tail: the file no longer ends with the composed
	// bytes.
	truncated := legacy[:len(legacy)-40]
	// An added frontmatter field: the composer never wrote it, and
	// strict decoding refuses it.
	addedField := strings.Replace(legacy, "model: inherit\n", "model: inherit\ncolor: blue\n", 1)
	// A skills key on the legacy shape: neither generation's
	// frontmatter.
	addedSkills := strings.Replace(legacy, "model: inherit\n", "skills: [context-task]\nmodel: inherit\n", 1)
	// The current shape's skills list grafted onto the legacy tail:
	// the frontmatter says one generation, the tail says the other.
	mixed := strings.Replace(legacy, "model: inherit\n", "skills: [web-research, docs-research, papers-research]\nmodel: inherit\n", 1)
	// A wrong tools line.
	otherTools := strings.Replace(legacy, "tools: "+toolsScout+"\n", "tools: Read, Grep, Glob\n", 1)
	if otherTools == legacy {
		t.Fatal("the other-tools fixture edit did not apply")
	}
	// A valid model edit — the one field the kit preserves on
	// reinstall — on any generation: recognized as kit-generated.
	otherModel := strings.Replace(legacy, "model: inherit\n", "model: sonnet\n", 1)
	currentOtherModel := strings.Replace(current, "model: inherit\n", "model: claude-sonnet-4-5\n", 1)
	formerOtherModel := strings.Replace(former, "model: inherit\n", "model: sonnet\n", 1)
	priorOtherModel := strings.Replace(prior, "model: inherit\n", "model: sonnet\n", 1)
	// A cross-generation mix: the former tail under the NEW tools
	// line — a combination no composer ever wrote — fails closed.
	crossGeneration := strings.Replace(former, "tools: "+toolsScout+"\n", "tools: "+toolsResearcher+"\n", 1)
	if crossGeneration == former {
		t.Fatal("the cross-generation fixture edit did not apply")
	}
	// A cross-generation mix the other way: the prior tail under the
	// former read+web tools line — a combination no composer ever
	// wrote either — fails closed.
	priorCrossGeneration := strings.Replace(prior, "tools: "+toolsResearcher+"\n", "tools: "+toolsScout+"\n", 1)
	if priorCrossGeneration == prior {
		t.Fatal("the prior cross-generation fixture edit did not apply")
	}
	// Model values no composer generation ever wrote: a non-string
	// scalar, an unsafe value with whitespace, and no model field at
	// all — all fail closed.
	intModel := strings.Replace(legacy, "model: inherit\n", "model: 5\n", 1)
	unsafeModel := strings.Replace(legacy, "model: inherit\n", "model: \"son net\"\n", 1)
	noModel := strings.Replace(legacy, "model: inherit\n", "", 1)
	// A hand-written researcher: a valid identity, nothing like the
	// composed shape.
	handWritten := "---\nname: researcher\ndescription: mine\ntools: Read\n---\n\nMy agent.\n"
	// A file that does not define the researcher name at all.
	foreign := "---\nname: scout\ndescription: someone\n---\n\nbody\n"

	for _, tc := range []struct {
		name    string
		content string
		want    researcherFileKind
	}{
		{"legacy.md", legacy, researcherKitGenerated},
		{"former.md", former, researcherKitGenerated},
		{"prior.md", prior, researcherKitGenerated},
		{"current.md", current, researcherKitGenerated},
		{"edited.md", edited, researcherCustom},
		{"appended.md", appended, researcherCustom},
		{"truncated.md", truncated, researcherCustom},
		{"added-field.md", addedField, researcherCustom},
		{"added-skills.md", addedSkills, researcherCustom},
		{"mixed.md", mixed, researcherCustom},
		{"other-tools.md", otherTools, researcherCustom},
		{"other-model.md", otherModel, researcherKitGenerated},
		{"former-other-model.md", formerOtherModel, researcherKitGenerated},
		{"prior-other-model.md", priorOtherModel, researcherKitGenerated},
		{"current-other-model.md", currentOtherModel, researcherKitGenerated},
		{"cross-generation.md", crossGeneration, researcherCustom},
		{"prior-cross-generation.md", priorCrossGeneration, researcherCustom},
		{"int-model.md", intModel, researcherCustom},
		{"unsafe-model.md", unsafeModel, researcherCustom},
		{"no-model.md", noModel, researcherCustom},
		{"hand-written.md", handWritten, researcherCustom},
		{"foreign.md", foreign, researcherForeign},
	} {
		if got := classifyResearcherFile(write(tc.name, tc.content)); got != tc.want {
			t.Errorf("classifyResearcherFile(%s) = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestPreviousInstallResearcherMigratedInSameRun pins the recognized
// migration: a pre-existing agents/researcher.md that is the previous
// installer's exact output is migrated in the SAME run as everything
// else, through the ordinary replace-with-backup machinery — the scout
// and the new, independent researcher land together, exactly one
// backup is taken (the old file's), the old bytes survive in it, and
// the plan reports Complete with nothing skipped.
func TestPreviousInstallResearcherMigratedInSameRun(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentsDir := filepath.Join(global, "agents")
	legacy := legacyResearcherFileT(t, filepath.Join(agentsDir, RoleResearcher+".md"), "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))
	before, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("migrating a recognized previous-install researcher: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a recognized legacy researcher should migrate Complete:\n%s", res.Plan.Describe())
	}
	for _, a := range res.Plan.Agents {
		switch a.ID {
		case RoleResearcher:
			if a.Action != itemReplace || len(a.Backups) != 1 || a.Backups[0].Original != legacy {
				t.Errorf("researcher = %d backups %v, want exactly one replace backup of the legacy file", a.Action, a.Backups)
			}
		case RoleScout:
			if a.Action != itemCreate {
				t.Errorf("scout = %d, want itemCreate: the scout lands beside the migrated researcher in the same run", a.Action)
			}
		default:
			if a.Action != itemCreate {
				t.Errorf("agent %s = %d, want itemCreate", a.ID, a.Action)
			}
		}
	}
	if len(res.Backups) != 1 {
		t.Errorf("kept backups = %v, want exactly the legacy researcher file", res.Backups)
	}
	// The scout carries the old note verbatim; the researcher carries
	// its own, maestro-free one. Each note's phrasing is asserted as a
	// contiguous substring that does not straddle the note's own line
	// wraps.
	scout, err := os.ReadFile(filepath.Join(agentsDir, RoleScout+".md"))
	if err != nil || !strings.Contains(string(scout), "MARKER-ROLE-"+RoleScout) || !strings.Contains(string(scout), "should not expect shell output or validation results") {
		t.Errorf("scout not installed with its transferred note: err=%v", err)
	}
	researcher, err := os.ReadFile(filepath.Join(agentsDir, RoleResearcher+".md"))
	if err != nil || !strings.Contains(string(researcher), "MARKER-ROLE-"+RoleResearcher) || !strings.Contains(string(researcher), "expect shell output or validation results from this agent") {
		t.Errorf("new global researcher not installed: err=%v", err)
	}
	// The previous install's bytes survive whole in the unique
	// non-.md backup sibling.
	bdata, berr := os.ReadFile(backupNameFor(legacy, 1))
	if berr != nil || string(bdata) != string(before) {
		t.Errorf("the legacy researcher was not preserved byte-identical in its backup: err=%v", berr)
	}
}

// TestResearcherMigrationPreservesModelSelection pins the migration
// gate's model rule end to end: a researcher file identified with
// certainty as kit-generated keeps that status when its ONLY user
// edit is a valid model value — on the previous install's legacy
// shape, on the preceding version's current shape, and on this
// installer's own current output alike — and the
// migration preserves that selection into the new independent
// researcher while refreshing every other kit field.
func TestResearcherMigrationPreservesModelSelection(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// The previous install's legacy researcher with the user's
	// selection edited in: recognized, migrated, selection preserved.
	global := t.TempDir()
	legacy := legacyResearcherFileT(t, filepath.Join(global, "agents", RoleResearcher+".md"), "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))
	editModelLineT(t, legacy, "opus")
	before, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("migrating a legacy researcher with a selected model: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a recognized legacy researcher with a valid model edit should migrate Complete:\n%s", res.Plan.Describe())
	}
	fresh, err := os.ReadFile(filepath.Join(global, "agents", RoleResearcher+".md"))
	if err != nil {
		t.Fatal(err)
	}
	front, err := frontmatterBlock(string(fresh))
	if err != nil {
		t.Fatalf("fresh researcher: %v", err)
	}
	if !strings.Contains(front, "model: opus") {
		t.Errorf("the migrated researcher lost the preserved selection:\n%s", front)
	}
	for _, skill := range []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch} {
		if !strings.Contains(front, "- "+skill) {
			t.Errorf("the migrated researcher missing the %s preload:\n%s", skill, front)
		}
	}
	if !strings.Contains(string(fresh), "MARKER-ROLE-"+RoleResearcher) {
		t.Errorf("the migrated researcher lost its refreshed kit body")
	}
	if bdata, berr := os.ReadFile(backupNameFor(legacy, 1)); berr != nil || string(bdata) != string(before) {
		t.Errorf("the legacy file with the user's selection was not preserved in its backup: err=%v", berr)
	}
	if _, err := os.Stat(filepath.Join(global, "agents", RoleScout+".md")); err != nil {
		t.Errorf("the scout did not land beside the migrated researcher: %v", err)
	}

	// This installer's own current output with the user's selection
	// edited in: recognized as current-generation kit output and
	// reinstalled with the selection preserved.
	global = t.TempDir()
	current, err := agentMarkdown(&roleDoc{
		Path:        "roles/researcher.md",
		ID:          RoleResearcher,
		Description: "Fixture researcher — investigates independently.",
		Skills:      []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch},
		Body:        fixtureRoleBody(RoleResearcher),
	}, specForID(RoleResearcher), modelInherit)
	if err != nil {
		t.Fatalf("composing the current researcher: %v", err)
	}
	currentPath := filepath.Join(global, "agents", RoleResearcher+".md")
	current = strings.Replace(current, "model: inherit\n", "model: sonnet\n", 1)
	if !strings.Contains(current, "model: sonnet\n") {
		t.Fatal("the current-generation model edit did not apply")
	}
	writeFileT(t, currentPath, current, 0o644)

	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("reinstall over current output with a selected model: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("recognized current output with a valid model edit should reinstall Complete:\n%s", res.Plan.Describe())
	}
	fresh, err = os.ReadFile(currentPath)
	if err != nil {
		t.Fatal(err)
	}
	if front, err = frontmatterBlock(string(fresh)); err != nil {
		t.Fatalf("fresh researcher: %v", err)
	}
	if !strings.Contains(front, "model: sonnet") {
		t.Errorf("the reinstalled researcher lost the preserved selection:\n%s", front)
	}
	if !strings.Contains(string(fresh), "MARKER-ROLE-"+RoleResearcher) {
		t.Errorf("the reinstalled researcher lost its refreshed kit body")
	}

	// The preceding version's current-shape output with the user's
	// selection edited in: still recognized as kit-generated — the
	// live note changed, the frozen prior tail did not — and
	// migrated with the selection preserved and every other kit
	// field refreshed, the new note included.
	global = t.TempDir()
	prior, err := agentMarkdown(&roleDoc{
		Path:        "roles/researcher.md",
		ID:          RoleResearcher,
		Description: "Fixture researcher — investigates independently.",
		Skills:      []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch},
		Body:        fixtureRoleBody(RoleResearcher),
	}, specForID(RoleResearcher), modelInherit)
	if err != nil {
		t.Fatalf("composing the prior researcher: %v", err)
	}
	prior = strings.Replace(prior, currentResearcherTail(), priorResearcherTail, 1)
	prior = strings.Replace(prior, "model: inherit\n", "model: opus\n", 1)
	if !strings.HasSuffix(prior, priorResearcherTail) || !strings.Contains(prior, "model: opus\n") {
		t.Fatal("the prior-generation fixture edits did not apply")
	}
	priorPath := filepath.Join(global, "agents", RoleResearcher+".md")
	writeFileT(t, priorPath, prior, 0o644)

	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("migrating a prior-generation researcher with a selected model: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a recognized prior-generation researcher with a valid model edit should migrate Complete:\n%s", res.Plan.Describe())
	}
	fresh, err = os.ReadFile(priorPath)
	if err != nil {
		t.Fatal(err)
	}
	if front, err = frontmatterBlock(string(fresh)); err != nil {
		t.Fatalf("fresh researcher: %v", err)
	}
	if !strings.Contains(front, "model: opus") {
		t.Errorf("the migrated prior-generation researcher lost the preserved selection:\n%s", front)
	}
	if strings.HasSuffix(string(fresh), priorResearcherTail) {
		t.Error("the migrated prior-generation researcher kept its frozen prior tail instead of the refreshed current one")
	}
	if !strings.Contains(string(fresh), "no additional conversational question") {
		t.Errorf("the migrated prior-generation researcher lost the refreshed note's draft-workflow pre-approval wording")
	}
}

// TestNestedPreviousInstallResearcherMigratedInSameRun: the same
// certainty requirement — and the same migration — apply to a
// same-name researcher definition nested anywhere in the agents tree.
// The previous install's file is renamed away with its backup,
// exactly once by this claim, and the new researcher lands at the
// managed target: still exactly one live definition of the name.
func TestNestedPreviousInstallResearcherMigratedInSameRun(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	nested := legacyResearcherFileT(t, filepath.Join(global, "agents", "old", RoleResearcher+".md"), "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))
	before, err := os.ReadFile(nested)
	if err != nil {
		t.Fatal(err)
	}

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("migrating a nested legacy researcher: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a recognized nested legacy researcher should migrate Complete:\n%s", res.Plan.Describe())
	}
	for _, a := range res.Plan.Agents {
		if a.ID == RoleResearcher {
			if a.Action != itemReplace || len(a.Backups) != 1 || a.Backups[0].Original != nested {
				t.Errorf("researcher = %d backups %v, want exactly one backup claim on the nested legacy file", a.Action, a.Backups)
			}
			continue
		}
		if a.Action != itemCreate {
			t.Errorf("agent %s = %d, want itemCreate", a.ID, a.Action)
		}
	}
	if len(res.Backups) != 1 {
		t.Errorf("kept backups = %v, want exactly the nested legacy file", res.Backups)
	}
	if bdata, berr := os.ReadFile(backupNameFor(nested, 1)); berr != nil || string(bdata) != string(before) {
		t.Errorf("the nested legacy researcher was not preserved byte-identical: err=%v", berr)
	}
	if _, err := os.Stat(nested); err == nil {
		t.Error("the nested legacy researcher stayed live beside the new one: two live definitions of the name")
	}
}

// TestCustomizedResearcherSkippedNotMigrated pins the fail-closed
// side: a researcher-named file that is NOT identified with certainty
// as kit-generated — here, the previous install's file with one edited
// word, and a hand-written definition nested elsewhere — is never
// silently replaced and never renamed away. The researcher alone is
// skipped with a reason naming the file, the file stays live and
// byte-identical with no backup taken, and everything else — the
// scout included — still installs best-effort.
func TestCustomizedResearcherSkippedNotMigrated(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// One word of customization inside the previous install's
	// preserved note — the addressee word "Maestro", which sits alone
	// at its line's end, so the replacement genuinely applies rather
	// than straddling the tail's line wrap: the fingerprint fails
	// closed.
	global := t.TempDir()
	legacy := legacyResearcherFileT(t, filepath.Join(global, "agents", RoleResearcher+".md"), "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))
	data, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	customized := strings.Replace(string(data), "Maestro", "My team", 1)
	if customized == string(data) {
		t.Fatal("the customization fixture did not apply")
	}
	writeFileT(t, legacy, customized, 0o644)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a customized researcher: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a run that skips the researcher reports Complete")
	}
	for _, a := range res.Plan.Agents {
		if a.ID == RoleResearcher {
			if a.Action != itemSkip || !strings.Contains(a.Reason, "not identified with certainty") || !strings.Contains(a.Reason, legacy) {
				t.Errorf("researcher = %d reason %q, want the certainty skip naming the file", a.Action, a.Reason)
			}
			continue
		}
		if a.Action != itemCreate {
			t.Errorf("agent %s = %d, want itemCreate: the customized researcher skips only the researcher", a.ID, a.Action)
		}
	}
	if after, err := os.ReadFile(legacy); err != nil || string(after) != customized {
		t.Errorf("the customized researcher was touched: err=%v", err)
	}
	if _, err := os.Stat(backupNameFor(legacy, 1)); err == nil {
		t.Error("a backup was taken for a researcher the run refused to touch")
	}
	if len(res.Backups) != 0 {
		t.Errorf("kept backups = %v, want none", res.Backups)
	}
	if _, err := os.Stat(filepath.Join(global, "agents", RoleScout+".md")); err != nil {
		t.Errorf("the scout did not install beside the skipped researcher: %v", err)
	}

	// The same certainty requirement, one level deeper: a hand-written
	// researcher definition nested elsewhere stays live, so the
	// researcher is not written — writing it would leave two live
	// definitions of the name.
	global = t.TempDir()
	nested := filepath.Join(global, "agents", "team", RoleResearcher+".md")
	writeAgentFileT(t, nested, RoleResearcher)

	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a nested hand-written researcher: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a run that skips the researcher reports Complete")
	}
	for _, a := range res.Plan.Agents {
		if a.ID == RoleResearcher {
			if a.Action != itemSkip || !strings.Contains(a.Reason, "not identified with certainty") || !strings.Contains(a.Reason, nested) {
				t.Errorf("researcher = %d reason %q, want the nested certainty skip naming the file", a.Action, a.Reason)
			}
			continue
		}
		if a.Action != itemCreate {
			t.Errorf("agent %s = %d, want itemCreate", a.ID, a.Action)
		}
	}
	if data, err := os.ReadFile(nested); err != nil || !strings.Contains(string(data), "pre-existing agent") {
		t.Errorf("the nested hand-written researcher was touched: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(global, "agents", RoleResearcher+".md")); err == nil {
		t.Error("the researcher was written beside a live unrecognized definition of its name")
	}
}

// TestDryRunOverPreviousInstallResearcherAnnouncesMigration: over a
// recognized previous install, the dry-run announces the migration as
// the ordinary replace with its exact backup name — and writes
// nothing: no backup exists and the legacy file stays byte-identical.
func TestDryRunOverPreviousInstallResearcherAnnouncesMigration(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	legacy := legacyResearcherFileT(t, filepath.Join(global, "agents", RoleResearcher+".md"), "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))
	before := allPaths(t, global)

	res, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run over a legacy researcher: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a fully migratable state should plan Complete:\n%s", res.Plan.Describe())
	}
	desc := res.Plan.Describe()
	want := "replace: back up " + filepath.ToSlash(filepath.Join("agents", RoleResearcher+".md")) + " as " + filepath.ToSlash(filepath.Join("agents", RoleResearcher+".md.agentsync.backup."+fixtureStamp+".1"))
	if !strings.Contains(desc, want) {
		t.Errorf("Describe missing the migration replace announcement:\n%s", desc)
	}
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Errorf("dry-run mutated the global state:\nbefore=%v\nafter=%v", before, after)
	}
	if _, err := os.Stat(backupNameFor(legacy, 1)); err == nil {
		t.Error("dry-run took the migration backup")
	}
}

// TestRollbackRestoresPreviousInstallResearcherOnFailure: the
// migration rides the writer's ordinary replace machinery, so an
// injected failure after the researcher was migrated rolls the run
// back AND restores the previous install's file byte-identical, with
// no backup left behind and none of this run's new files — the scout
// included — left in place.
func TestRollbackRestoresPreviousInstallResearcherOnFailure(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	legacy := legacyResearcherFileT(t, filepath.Join(global, "agents", RoleResearcher+".md"), "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))
	before, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	beforePaths := allPaths(t, global)

	_, err = runInstall(t, kit, global, false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	if !strings.Contains(err.Error(), "restored from its backup") {
		t.Errorf("error does not mention the restore: %v", err)
	}
	if after := allPaths(t, global); !reflect.DeepEqual(beforePaths, after) {
		t.Errorf("failed migration did not restore the previous install:\nbefore=%v\nafter=%v", beforePaths, after)
	}
	if after, err := os.ReadFile(legacy); err != nil || string(after) != string(before) {
		t.Errorf("the legacy researcher was not restored byte-identical: err=%v", err)
	}
	if got := allPaths(t, global); hasString(got, ".agentsync.backup.") {
		t.Errorf("backups left behind after a fully restored rollback: %v", got)
	}
}

// TestMigrationCollisions pins the migration's interaction with the
// planner's other guarantees: the previous install's researcher plus
// a pre-existing file at the scout's target both replace independently
// with one backup each; a researcher-named file at ANOTHER agent's
// managed target — the previous install's or a hand-written one — is
// that agent's ordinary replace, with the researcher installing fresh
// because the old definition disappears into the path owner's own
// backup; and the researcher name defined at multiple paths stays the
// knowable-but-ambiguous identity it always was, skipped before any
// migration classification runs.
func TestMigrationCollisions(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// The previous install's researcher at its target AND an
	// unrelated file already at the scout's: both are replaced with
	// one backup each, and the run is Complete.
	global := t.TempDir()
	legacy := legacyResearcherFileT(t, filepath.Join(global, "agents", RoleResearcher+".md"), "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))
	scoutPath := filepath.Join(global, "agents", RoleScout+".md")
	writeAgentFileT(t, scoutPath, "someone-else")

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("migration with an occupied scout target: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a fully replaceable migration state should install Complete:\n%s", res.Plan.Describe())
	}
	if len(res.Backups) != 2 {
		t.Errorf("kept backups = %v, want exactly the researcher and scout targets", res.Backups)
	}
	if _, err := os.ReadFile(backupNameFor(legacy, 1)); err != nil {
		t.Errorf("the legacy researcher was not preserved: %v", err)
	}
	if _, err := os.ReadFile(backupNameFor(scoutPath, 1)); err != nil {
		t.Errorf("the pre-existing scout target file was not preserved: %v", err)
	}

	// The previous install's researcher file sitting at ranger's
	// managed target: ranger owns the single rename — the old
	// definition of the name disappears into ranger's own backup —
	// and the researcher installs fresh at its own target.
	global = t.TempDir()
	rangerPath := filepath.Join(global, "agents", RoleRanger+".md")
	legacyResearcherFileT(t, rangerPath, "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))
	beforeRanger, err := os.ReadFile(rangerPath)
	if err != nil {
		t.Fatal(err)
	}

	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("migration over a cross-target legacy researcher: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a safe cross-target legacy researcher should install Complete:\n%s", res.Plan.Describe())
	}
	for _, a := range res.Plan.Agents {
		switch a.ID {
		case RoleRanger:
			if a.Action != itemReplace || len(a.Backups) != 1 || a.Backups[0].Original != rangerPath {
				t.Errorf("ranger = %d backups %v, want exactly one backup of its own target", a.Action, a.Backups)
			}
		case RoleResearcher:
			if a.Action != itemCreate {
				t.Errorf("researcher = %d, want itemCreate: its claim on ranger.md was dropped", a.Action)
			}
		default:
			if a.Action != itemCreate {
				t.Errorf("agent %s = %d, want itemCreate", a.ID, a.Action)
			}
		}
	}
	if len(res.Backups) != 1 {
		t.Errorf("kept backups = %v, want exactly the ranger target", res.Backups)
	}
	if kept, err := os.ReadFile(backupNameFor(rangerPath, 1)); err != nil || string(kept) != string(beforeRanger) {
		t.Errorf("the cross-target legacy researcher was not preserved exactly once: err=%v", err)
	}

	// A CUSTOMIZED researcher-named file at another agent's managed
	// target is still that agent's ordinary replace — the file is
	// cleanly identified and the user chose replace-with-backup — and
	// the researcher still installs fresh beside it.
	global = t.TempDir()
	rangerPath = filepath.Join(global, "agents", RoleRanger+".md")
	writeAgentFileT(t, rangerPath, RoleResearcher)

	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a customized cross-target researcher: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a safe cross-target customized researcher should install Complete:\n%s", res.Plan.Describe())
	}
	for _, a := range res.Plan.Agents {
		if a.ID == RoleResearcher && a.Action != itemCreate {
			t.Errorf("researcher = %d, want itemCreate: the path owner's own replace handles the old definition", a.Action)
		}
	}

	// The researcher name defined at multiple paths — one of them the
	// legacy file itself — is ambiguous before any migration
	// classification: the researcher alone is skipped, both files
	// stay untouched, and everything else still installs.
	global = t.TempDir()
	legacy = legacyResearcherFileT(t, filepath.Join(global, "agents", RoleResearcher+".md"), "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))
	legacyNested := legacyResearcherFileT(t, filepath.Join(global, "agents", "old", RoleResearcher+".md"), "Old kit researcher, preloaded nothing.", fixtureRoleBody(RoleResearcher))

	res, err = runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a duplicated researcher name: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a run that skips the researcher reports Complete")
	}
	for _, a := range res.Plan.Agents {
		if a.ID == RoleResearcher {
			if a.Action != itemSkip || !strings.Contains(a.Reason, "defined at multiple paths") {
				t.Errorf("researcher = %d reason %q, want the ambiguity skip before any migration classification", a.Action, a.Reason)
			}
			continue
		}
		if a.Action != itemCreate {
			t.Errorf("agent %s = %d, want itemCreate", a.ID, a.Action)
		}
	}
	for _, p := range []string{legacy, legacyNested} {
		if data, err := os.ReadFile(p); err != nil || !strings.Contains(string(data), "MARKER-ROLE-"+RoleResearcher) {
			t.Errorf("the duplicated legacy definition %s was touched: err=%v", p, err)
		}
	}
	if len(res.Backups) != 0 {
		t.Errorf("kept backups = %v, want none: nothing was replaced", res.Backups)
	}
}

func TestInstallCreatesRootOneLevelAtATime(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	parent := t.TempDir()
	global := filepath.Join(parent, "claude") // missing entirely

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install with a missing user root: %v", describeInstallErr(err))
	}
	// Everything landed under the root, and nothing was created beside
	// it: the parent holds exactly the one new root directory.
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 1 || entries[0].Name() != "claude" {
		t.Errorf("parent of the user root was touched: err=%v entries=%d", err, len(entries))
	}
	if want := len(fixedRoles) + len(starterSkills); len(res.Written) != want {
		t.Errorf("written = %d, want %d", len(res.Written), want)
	}
}

func TestSymlinkedHomeParentSkipsWholeInstall(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	home := t.TempDir()
	real := t.TempDir()
	if err := os.Symlink(real, filepath.Join(home, "me")); err != nil {
		t.Skip("symlinks unavailable")
	}
	root := filepath.Join(home, "me", ".claude")

	// A symlinked home above a missing user root skips the whole
	// install — every item, with the anchor reason — instead of
	// failing, per the best-effort policy. The skip is decided in
	// planning, before any write is attempted, and nothing anywhere
	// is written: not behind the symlink, not beside it.
	res, err := runInstall(t, kit, root, false, nil)
	if err != nil {
		t.Fatalf("symlinked home above a missing user root: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a symlinked-home run reports Complete")
	}
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip || !strings.Contains(a.Reason, "symbolic link") {
			t.Errorf("agent %s = %d reason %q, want the anchor skip", a.ID, a.Action, a.Reason)
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Action != itemSkip || !strings.Contains(s.Reason, "symbolic link") {
			t.Errorf("skill %s = %d reason %q, want the anchor skip", s.ID, s.Action, s.Reason)
		}
	}
	if len(res.Written) != 0 || len(res.Backups) != 0 {
		t.Errorf("symlinked home wrote or kept paths: %v %v", res.Written, res.Backups)
	}
	if got := allPaths(t, real); len(got) != 0 {
		t.Errorf("install wrote behind the symlinked anchor: %v", got)
	}
	if got := allPaths(t, home); len(got) != 1 {
		t.Errorf("install wrote more than the symlink itself: %v", got)
	}
}

func TestSkillNestedResourcesCopied(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	writeFileT(t, filepath.Join(kit, "skills", SkillGo, "resources", "top.md"), "nested asset at depth one\n", 0o600)
	writeFileT(t, filepath.Join(kit, "skills", SkillGo, "resources", "refs", "patterns.md"), "nested asset at depth two\n", 0o644)
	global := t.TempDir()

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install with nested skill assets: %v", describeInstallErr(err))
	}
	for _, tc := range []struct {
		rel     string
		content string
		mode    os.FileMode
	}{
		{"resources/top.md", "nested asset at depth one\n", 0o600},
		{"resources/refs/patterns.md", "nested asset at depth two\n", 0o644},
	} {
		path := filepath.Join(global, "skills", SkillGo, filepath.FromSlash(tc.rel))
		data, rerr := os.ReadFile(path)
		if rerr != nil || string(data) != tc.content {
			t.Errorf("nested asset %s not copied verbatim: err=%v", tc.rel, rerr)
		}
		info, ierr := os.Lstat(path)
		if ierr != nil || info.Mode().Perm() != tc.mode {
			t.Errorf("nested asset %s mode = %v err=%v, want %v", tc.rel, info, ierr, tc.mode)
		}
	}
	if _, err := os.Stat(filepath.Join(global, "skills", SkillGo, "SKILL.md")); err != nil {
		t.Errorf("skill doc not copied alongside the nested assets: %v", err)
	}
	if want := len(fixedRoles) + len(starterSkills) + 2; len(res.Written) != want {
		t.Errorf("written = %d, want %d (nested assets included)", len(res.Written), want)
	}
}

func TestSkillDirReplacePreservesExtras(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	// An existing inspectable go skill tree with an extra file and a
	// nested directory: the replace renames the WHOLE tree to a unique
	// slot under .agentsync-backups/skills/ — outside the skills tree,
	// so skill discovery never reads the backup — extras included —
	// and creates a fresh directory with only the kit's files; nothing
	// is ever merged.
	goDir := filepath.Join(global, "skills", SkillGo)
	writeFileT(t, filepath.Join(goDir, "SKILL.md"), "---\nname: go\ndescription: existing\ndraft: true\n---\n\nold go body\n", 0o644)
	writeFileT(t, filepath.Join(goDir, "extra.md"), "extra pre-existing file\n", 0o644)
	writeFileT(t, filepath.Join(goDir, "notes", "deep.md"), "nested pre-existing file\n", 0o644)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over an existing skill tree: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Error("a replaceable skill tree should install Complete")
	}
	// The fresh directory holds exactly the kit's go skill.
	fresh, err := os.ReadFile(filepath.Join(goDir, "SKILL.md"))
	if err != nil || !strings.Contains(string(fresh), "MARKER-SKILL-"+SkillGo) {
		t.Errorf("go skill not replaced with the kit copy: err=%v", err)
	}
	if _, err := os.Lstat(filepath.Join(goDir, "extra.md")); err == nil {
		t.Error("the fresh skill directory merged the pre-existing extra file")
	}
	if _, err := os.Lstat(filepath.Join(goDir, "notes")); err == nil {
		t.Error("the fresh skill directory merged the pre-existing nested directory")
	}
	// The whole pre-existing tree survives in the unique backup slot
	// under .agentsync-backups/skills/.
	backup := backupNameFor(filepath.Join(global, ".agentsync-backups", "skills", SkillGo), 1)
	kept, err := os.ReadFile(filepath.Join(backup, "SKILL.md"))
	if err != nil || !strings.Contains(string(kept), "old go body") {
		t.Errorf("the old SKILL.md was not preserved whole: err=%v", err)
	}
	if kept2, err := os.ReadFile(filepath.Join(backup, "extra.md")); err != nil || string(kept2) != "extra pre-existing file\n" {
		t.Errorf("the extra file was not preserved whole: err=%v", err)
	}
	if kept3, err := os.ReadFile(filepath.Join(backup, "notes", "deep.md")); err != nil || string(kept3) != "nested pre-existing file\n" {
		t.Errorf("the nested file was not preserved whole: err=%v", err)
	}
	if want := 1; len(res.Backups) != want {
		t.Errorf("kept backups = %v, want exactly the go backup slot", res.Backups)
	}
}

func TestSkillDirWithUnsafeEntrySkipped(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// A symlink inside an existing skill directory makes the tree not
	// fully inspectable: that skill is skipped and left untouched,
	// while every other item still installs.
	global := t.TempDir()
	goDir := filepath.Join(global, "skills", SkillGo)
	writeFileT(t, filepath.Join(goDir, "SKILL.md"), "---\nname: go\ndescription: existing\n---\n\nold go body\n", 0o644)
	if err := os.Symlink(filepath.Join(t.TempDir(), "elsewhere.md"), filepath.Join(goDir, "link.md")); err != nil {
		t.Skip("symlinks unavailable")
	}
	beforeGo := allPaths(t, goDir)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a skill tree with a symlink: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a run with a skipped skill reports Complete")
	}
	for _, s := range res.Plan.Skills {
		if s.ID == SkillGo {
			if s.Action != itemSkip || !strings.Contains(s.Reason, "symbolic link") {
				t.Errorf("go = %d reason %q, want the unsafe-tree skip", s.Action, s.Reason)
			}
			continue
		}
		if _, err := os.Stat(filepath.Join(global, "skills", s.ID, "SKILL.md")); err != nil {
			t.Errorf("skill %s not installed: %v", s.ID, err)
		}
	}
	if after := allPaths(t, goDir); !reflect.DeepEqual(beforeGo, after) {
		t.Errorf("the unsafe skill tree changed:\nbefore=%v\nafter=%v", beforeGo, after)
	}
	if data, err := os.ReadFile(filepath.Join(goDir, "SKILL.md")); err != nil || !strings.Contains(string(data), "old go body") {
		t.Errorf("the unsafe skill tree was touched: err=%v", err)
	}
	if info, err := os.Lstat(filepath.Join(goDir, "link.md")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symlink inside the skill tree was touched: err=%v", err)
	}

	// An unreadable file inside an existing skill directory is equally
	// not fully inspectable (not meaningful when tests run as root,
	// which reads through modes).
	if os.Geteuid() != 0 {
		global = t.TempDir()
		goDir = filepath.Join(global, "skills", SkillGo)
		writeFileT(t, filepath.Join(goDir, "SKILL.md"), "---\nname: go\ndescription: existing\n---\n\nold go body\n", 0o644)
		secret := filepath.Join(goDir, "secret.md")
		writeFileT(t, secret, "unreadable\n", 0o644)
		if err := os.Chmod(secret, 0o000); err != nil {
			t.Skipf("chmod unavailable: %v", err)
		}

		res, err = runInstall(t, kit, global, false, nil)
		if err != nil {
			t.Fatalf("best-effort install over a skill tree with an unreadable file: %v", describeInstallErr(err))
		}
		for _, s := range res.Plan.Skills {
			if s.ID == SkillGo {
				if s.Action != itemSkip || !strings.Contains(s.Reason, "unreadable") {
					t.Errorf("go = %d reason %q, want the unreadable-entry skip", s.Action, s.Reason)
				}
			}
		}
		if data, rerr := os.ReadFile(filepath.Join(goDir, "SKILL.md")); rerr != nil || !strings.Contains(string(data), "old go body") {
			t.Errorf("the uninspectable skill tree was touched: err=%v", rerr)
		}
		os.Chmod(secret, 0o644)
	}
}

func TestSkillTargetNonDirSkipped(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	// A regular file where skills/<id> should be is left untouched;
	// only that skill is skipped.
	notDir := filepath.Join(global, "skills", SkillGo)
	writeFileT(t, notDir, "not a directory\n", 0o644)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over a non-directory skill target: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a run with a skipped skill reports Complete")
	}
	for _, s := range res.Plan.Skills {
		if s.ID == SkillGo {
			if s.Action != itemSkip || !strings.Contains(s.Reason, "not a directory") {
				t.Errorf("go = %d reason %q, want the non-directory skip", s.Action, s.Reason)
			}
			continue
		}
		if _, err := os.Stat(filepath.Join(global, "skills", s.ID, "SKILL.md")); err != nil {
			t.Errorf("skill %s not installed: %v", s.ID, err)
		}
	}
	if data, err := os.ReadFile(notDir); err != nil || string(data) != "not a directory\n" {
		t.Errorf("the non-directory target was touched: err=%v", err)
	}
}

func TestSkillNestedOnlySkillMDRefused(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	// SKILL.md exists only NESTED; the skill directory root has none.
	if err := os.Remove(filepath.Join(kit, "skills", SkillGo, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	writeFileT(t, filepath.Join(kit, "skills", SkillGo, "guide", "SKILL.md"), "---\nname: nested-doc\ndescription: a nested doc that must not satisfy the root requirement\n---\n\nnested doc body\n", 0o644)

	_, err := runInstall(t, kit, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("skill with only a nested SKILL.md: want refusal")
	}
	reasons := strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, SkillGo) || !strings.Contains(reasons, "skill directory root") {
		t.Errorf("refusal does not require the root SKILL.md: %s", reasons)
	}
}

func TestSymlinkedHomeWithExistingRootSkipsWholeInstall(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	// A REAL user root already exists behind the symlinked home: the
	// planning anchor check must skip the whole install — without
	// reading or writing anything through the symlink — instead of
	// writing into the existing root.
	real := t.TempDir()
	if err := os.MkdirAll(filepath.Join(real, ".claude", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	beforeReal := allPaths(t, real)
	home := t.TempDir()
	if err := os.Symlink(real, filepath.Join(home, "me")); err != nil {
		t.Skip("symlinks unavailable")
	}
	beforeHome := allPaths(t, home)

	res, err := runInstall(t, kit, filepath.Join(home, "me", ".claude"), false, nil)
	if err != nil {
		t.Fatalf("existing user root behind a symlinked home: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a symlinked-home run reports Complete")
	}
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip || !strings.Contains(a.Reason, "symbolic link") {
			t.Errorf("agent %s = %d reason %q, want the anchor skip", a.ID, a.Action, a.Reason)
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Action != itemSkip || !strings.Contains(s.Reason, "symbolic link") {
			t.Errorf("skill %s = %d reason %q, want the anchor skip", s.ID, s.Action, s.Reason)
		}
	}
	if len(res.Written) != 0 || len(res.Backups) != 0 {
		t.Errorf("symlinked home wrote or kept paths: %v %v", res.Written, res.Backups)
	}
	if after := allPaths(t, real); !reflect.DeepEqual(beforeReal, after) {
		t.Errorf("existing state behind the symlink was modified:\nbefore=%v\nafter=%v", beforeReal, after)
	}
	if after := allPaths(t, home); !reflect.DeepEqual(beforeHome, after) {
		t.Errorf("home state changed:\nbefore=%v\nafter=%v", beforeHome, after)
	}
}

func TestMidWriteHomeSwapRefused(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	if err := os.Symlink(t.TempDir(), filepath.Join(t.TempDir(), "probe")); err != nil {
		t.Skip("symlinks unavailable")
	}
	home := t.TempDir()
	me := filepath.Join(home, "me")
	if err := os.MkdirAll(me, 0o755); err != nil {
		t.Fatal(err)
	}
	// A decoy tree pre-built behind the symlink the hook swaps in:
	// without the per-write re-verification of the root and its
	// parent, the next agent write would land here, through the
	// swapped home.
	decoy := t.TempDir()
	if err := os.MkdirAll(filepath.Join(decoy, ".claude", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	beforeDecoy := allPaths(t, decoy)
	root := filepath.Join(me, ".claude")

	swap := func(stage string) error {
		if stage != "agent:"+RoleMaestro {
			return nil
		}
		if err := os.Remove(me); err != nil {
			return err
		}
		return os.Symlink(decoy, me)
	}
	_, err := runInstall(t, kit, root, false, swap)
	if err == nil {
		t.Fatal("mid-write home swap: want a hard failure — write-stage errors are never best-effort")
	}
	// The writer — not planning — refuses here, and its error names
	// the swapped symlink.
	if !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("error does not name the swapped home symlink: %v", err)
	}
	if after := allPaths(t, decoy); !reflect.DeepEqual(beforeDecoy, after) {
		t.Errorf("the decoy behind the swapped symlink was written:\nbefore=%v\nafter=%v", beforeDecoy, after)
	}
	if got := allPaths(t, home); len(got) != 1 {
		t.Errorf("home holds more than the symlink itself: %v", got)
	}
}

func TestSymlinkedRootSkipsScanBehindTree(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	// A behind-tree a naive planner would read straight through the
	// symlinked root: a same-name agent definition (its name is only
	// discoverable by reading the file) and a frontmatter-less .md
	// (only discoverable by attempting to parse it). If anything below
	// the anchor were probed, both file names and the identity problem
	// would surface in the skip reasons.
	behind := t.TempDir()
	writeAgentFileT(t, filepath.Join(behind, "agents", "rogue.md"), RoleMaestro)
	writeFileT(t, filepath.Join(behind, "agents", "junk-notes.md"), "no frontmatter at all\n", 0o644)
	beforeBehind := allPaths(t, behind)
	home := t.TempDir()
	root := filepath.Join(home, ".claude")
	if err := os.Symlink(behind, root); err != nil {
		t.Skip("symlinks unavailable")
	}
	beforeHome := allPaths(t, home)

	res, err := runInstall(t, kit, root, false, nil)
	if err != nil {
		t.Fatalf("symlinked user root: %v", describeInstallErr(err))
	}
	if res.Plan.Complete() {
		t.Error("a symlinked-root run reports Complete")
	}
	// Nothing that could only be known by reading through the symlink
	// may appear in any skip reason: no behind-tree file names, no
	// identity problem, no scan wording at all — only the anchor.
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip || !strings.Contains(a.Reason, "symbolic link") {
			t.Errorf("agent %s = %d reason %q, want the anchor skip", a.ID, a.Action, a.Reason)
		}
		for _, leak := range []string{"rogue", "junk-notes", "defined at", "not followed", "cannot be scanned"} {
			if strings.Contains(a.Reason, leak) {
				t.Errorf("skip reason leaks behind-tree evidence %q: %s", leak, a.Reason)
			}
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Action != itemSkip || !strings.Contains(s.Reason, "symbolic link") {
			t.Errorf("skill %s = %d reason %q, want the anchor skip", s.ID, s.Action, s.Reason)
		}
	}
	if len(res.Written) != 0 || len(res.Backups) != 0 {
		t.Errorf("symlinked root wrote or kept paths: %v %v", res.Written, res.Backups)
	}
	if after := allPaths(t, behind); !reflect.DeepEqual(beforeBehind, after) {
		t.Errorf("the tree behind the symlink was modified:\nbefore=%v\nafter=%v", beforeBehind, after)
	}
	if after := allPaths(t, home); !reflect.DeepEqual(beforeHome, after) {
		t.Errorf("home state changed:\nbefore=%v\nafter=%v", beforeHome, after)
	}
}

func TestProjectClaudeSymlinkNotScanned(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	// The project .claude is a symlink to an unrelated tree holding a
	// same-name agent and project settings: resolving paths below it
	// would read that tree during preflight, so nothing below it may
	// be probed — the warnings must say the symlink was not
	// inspected, not what sits behind it.
	behind := t.TempDir()
	writeAgentFileT(t, filepath.Join(behind, "agents", "rogue.md"), RoleMaestro)
	writeFileT(t, filepath.Join(behind, "settings.json"), "{}", 0o644)
	project := t.TempDir()
	if err := os.Symlink(behind, filepath.Join(project, ".claude")); err != nil {
		t.Skip("symlinks unavailable")
	}

	res, err := Run(Options{
		KitRoot:    kit,
		GlobalRoot: global,
		ProjectDir: project,
		DryRun:     true,
	})
	if err != nil {
		t.Fatalf("dry-run with a symlinked project .claude: %v", describeInstallErr(err))
	}
	for _, warning := range res.Plan.Warnings {
		for _, leak := range []string{"rogue", "maestro", "project settings"} {
			if strings.Contains(warning, leak) {
				t.Errorf("warning leaks behind-tree evidence %q: %s", leak, warning)
			}
		}
	}
	if !hasString(res.Plan.Warnings, "was not inspected") {
		t.Errorf("warnings = %v, want the not-inspected project .claude warning", res.Plan.Warnings)
	}
	if !hasString(res.Plan.Warnings, "not detectable from here") {
		t.Errorf("warnings = %v, want the standing boundary warning", res.Plan.Warnings)
	}
}

// TestProjectDocsCopiedWithoutAnyGrant pins the user-supplied
// project-docs starter skill's contract: the user-supplied
// project-docs skill is copied into the
// user-level skills directory and included in the plan like any starter
// skill — references included — but NO agent receives it: no fixed
// role allows it in its frontmatter, no agent preloads it, no
// installed agent file mentions it, and a kit role that references it
// fails the install loudly instead of being silently granted. The
// fixture mirrors the real skill's shape — SKILL.md at the root (the
// starter fixture wrote it) plus a references/ subtree named like the
// real skill's reference files — so the copy is exercised against a
// realistic source; the user-supplied skills/project-docs files
// themselves are never read or modified here.
func TestProjectDocsCopiedWithoutAnyGrant(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	refs := []struct {
		rel     string
		content string
		mode    os.FileMode
	}{
		{"readme.md", "reference asset MARKER-REF-README.\n", 0o644},
		{"architecture.md", "reference asset MARKER-REF-ARCHITECTURE.\n", 0o644},
		{"data-model.md", "reference asset MARKER-REF-DATA-MODEL.\n", 0o644},
		{"convention.md", "reference asset MARKER-REF-CONVENTION.\n", 0o644},
		{"glossary.md", "reference asset MARKER-REF-GLOSSARY.\n", 0o644},
		{"evals.md", "reference asset MARKER-REF-EVALS.\n", 0o600},
		{"adr.md", "reference asset MARKER-REF-ADR.\n", 0o644},
		{"spec.md", "reference asset MARKER-REF-SPEC.\n", 0o644},
	}
	for _, r := range refs {
		writeFileT(t, filepath.Join(kit, "skills", SkillProjectDocs, "references", r.rel), r.content, r.mode)
	}
	global := t.TempDir()

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a clean install should plan Complete:\n%s", res.Plan.Describe())
	}

	// The plan includes project-docs as a starter skill row: a
	// plain create on a fresh install, targeting the user-level skills
	// directory, listing SKILL.md plus every reference.
	var skillPlan *SkillPlan
	for _, s := range res.Plan.Skills {
		if s.ID == SkillProjectDocs {
			skillPlan = s
		}
	}
	if skillPlan == nil {
		ids := make([]string, 0, len(res.Plan.Skills))
		for _, s := range res.Plan.Skills {
			ids = append(ids, s.ID)
		}
		t.Fatalf("plan skills = %v, want a %s row", ids, SkillProjectDocs)
	}
	if skillPlan.Action != itemCreate {
		t.Errorf("project-docs = %d, want itemCreate on a fresh install", skillPlan.Action)
	}
	if skillPlan.Target != filepath.Join(global, "skills", SkillProjectDocs) {
		t.Errorf("project-docs target = %q, want %q", skillPlan.Target, filepath.Join(global, "skills", SkillProjectDocs))
	}
	listed := make(map[string]bool, len(skillPlan.Files))
	for _, f := range skillPlan.Files {
		listed[f.Rel] = true
	}
	if !listed["SKILL.md"] {
		t.Error("project-docs plan row is missing SKILL.md")
	}
	for _, r := range refs {
		if !listed["references/"+r.rel] {
			t.Errorf("project-docs plan row is missing the reference %q", "references/"+r.rel)
		}
	}
	if len(listed) != 1+len(refs) {
		t.Errorf("project-docs plan row lists %d files, want %d (SKILL.md plus the references)", len(listed), 1+len(refs))
	}
	if !strings.Contains(res.Plan.Describe(), filepath.ToSlash(filepath.Join("skills", SkillProjectDocs))) {
		t.Errorf("plan does not show project-docs:\n%s", res.Plan.Describe())
	}

	// The whole source tree lands in the user-level skills directory:
	// SKILL.md plus every reference, byte-identical, modes preserved.
	data, err := os.ReadFile(filepath.Join(global, "skills", SkillProjectDocs, "SKILL.md"))
	if err != nil {
		t.Fatalf("project-docs not copied: %v", err)
	}
	if !strings.Contains(string(data), "MARKER-SKILL-"+SkillProjectDocs) {
		t.Errorf("project-docs copied content mismatch:\n%s", data)
	}
	for _, r := range refs {
		path := filepath.Join(global, "skills", SkillProjectDocs, "references", r.rel)
		rdata, rerr := os.ReadFile(path)
		if rerr != nil || string(rdata) != r.content {
			t.Errorf("reference asset %s not copied verbatim: err=%v", r.rel, rerr)
		}
		info, ierr := os.Lstat(path)
		if ierr != nil || info.Mode().Perm() != r.mode {
			t.Errorf("reference asset %s mode = %v err=%v, want %v", r.rel, info, ierr, r.mode)
		}
	}
	if want := len(fixedRoles) + len(starterSkills) + len(refs); len(res.Written) != want {
		t.Errorf("written = %d paths, want %d (references included)", len(res.Written), want)
	}

	// No preload and no role allow anywhere: the closed mapping, the
	// plan rows, and every installed agent file all leave project-docs
	// ungranted — the user opts in by invoking the installed skill by
	// name in a session.
	for _, spec := range fixedRoles {
		if contains(spec.allowedRoleSkills, SkillProjectDocs) {
			t.Errorf("fixed role %s allows project-docs in its frontmatter", spec.id)
		}
		if contains(spec.preloadSkills, SkillProjectDocs) {
			t.Errorf("fixed role %s preloads project-docs", spec.id)
		}
	}
	for _, a := range res.Plan.Agents {
		if contains(a.PreloadSkills, SkillProjectDocs) {
			t.Errorf("plan agent %s preloads project-docs", a.ID)
		}
		agent, aerr := os.ReadFile(filepath.Join(global, "agents", a.ID+".md"))
		if aerr != nil {
			t.Fatalf("agent %s: %v", a.ID, aerr)
		}
		if strings.Contains(string(agent), SkillProjectDocs) {
			t.Errorf("agent %s carries a preload or skill reference for project-docs:\n%s", a.ID, agent)
		}
	}

	// A kit role that references project-docs fails the install loudly:
	// the closed mapping refuses instead of granting it.
	kit2 := writeKitFixture(t, t.TempDir(), map[string][]string{
		RoleBuilder: {SkillProjectDocs},
	})
	_, err = runInstall(t, kit2, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("builder referencing project-docs: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("builder referencing project-docs: want refusal, got %s", describeInstallErr(err))
	}
	if !hasString(refused.Reasons, `role grants skill "project-docs"`) || !hasString(refused.Reasons, RoleBuilder) {
		t.Errorf("refusal does not identify the project-docs reference: %v", refused.Reasons)
	}
}

// TestNoAISlopCopiedWithoutAnyPreload pins the upstream writing skill's
// contract: the upstream no-ai-slop writing skill is copied into the
// user-level skills directory and included in the plan like any starter
// skill — SKILL.md plus its auxiliary eval.md and LICENSE bytes — and
// NO agent receives it as a grant: no fixed role allows it in its
// frontmatter, no agent preloads it, and no generated file grants it
// through a skills field. The builder's generated file names it
// exactly as its boundaries bullet bounds it: the skill-invocation
// tool in the builder's tools line can invoke any installed skill —
// availability, never a grant — so the writing skill's use stays
// behavioral, on demand, only for the writing tasks maestro's task
// spec names. A kit role that references no-ai-slop still fails the
// install loudly instead of being silently granted. The fixture
// mirrors the real skill's shape — SKILL.md at the root (the starter
// fixture wrote it) plus small distinct stand-in bytes for the real
// skill's auxiliary eval.md and LICENSE — so the copy is exercised
// against a realistic source; the user-supplied skills/no-ai-slop
// files themselves are never read or modified here. An existing
// user-level no-ai-slop tree is replaced whole, never merged, with
// the old tree kept in a unique backup slot.
func TestNoAISlopCopiedWithoutAnyPreload(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	auxFiles := []struct {
		rel     string
		content string
		mode    os.FileMode
	}{
		{"eval.md", "Eval checklist MARKER-NOAI-EVAL.\n", 0o644},
		{"LICENSE", "License text MARKER-NOAI-LICENSE.\n", 0o600},
	}
	for _, f := range auxFiles {
		writeFileT(t, filepath.Join(kit, "skills", SkillNoAISlop, f.rel), f.content, f.mode)
	}
	global := t.TempDir()

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install: %v", describeInstallErr(err))
	}
	if !res.Plan.Complete() {
		t.Errorf("a clean install should plan Complete:\n%s", res.Plan.Describe())
	}

	// The plan includes no-ai-slop as a starter skill row: a
	// plain create on a fresh install, targeting the user-level skills
	// directory, listing SKILL.md plus both auxiliary files.
	var skillPlan *SkillPlan
	for _, s := range res.Plan.Skills {
		if s.ID == SkillNoAISlop {
			skillPlan = s
		}
	}
	if skillPlan == nil {
		ids := make([]string, 0, len(res.Plan.Skills))
		for _, s := range res.Plan.Skills {
			ids = append(ids, s.ID)
		}
		t.Fatalf("plan skills = %v, want a %s row", ids, SkillNoAISlop)
	}
	if skillPlan.Action != itemCreate {
		t.Errorf("no-ai-slop = %d, want itemCreate on a fresh install", skillPlan.Action)
	}
	if skillPlan.Target != filepath.Join(global, "skills", SkillNoAISlop) {
		t.Errorf("no-ai-slop target = %q, want %q", skillPlan.Target, filepath.Join(global, "skills", SkillNoAISlop))
	}
	listed := make(map[string]bool, len(skillPlan.Files))
	for _, f := range skillPlan.Files {
		listed[f.Rel] = true
	}
	if !listed["SKILL.md"] {
		t.Error("no-ai-slop plan row is missing SKILL.md")
	}
	for _, f := range auxFiles {
		if !listed[f.rel] {
			t.Errorf("no-ai-slop plan row is missing the auxiliary file %q", f.rel)
		}
	}
	if len(listed) != 1+len(auxFiles) {
		t.Errorf("no-ai-slop plan row lists %d files, want %d (SKILL.md plus the auxiliary files)", len(listed), 1+len(auxFiles))
	}
	if !strings.Contains(res.Plan.Describe(), filepath.ToSlash(filepath.Join("skills", SkillNoAISlop))) {
		t.Errorf("plan does not show no-ai-slop:\n%s", res.Plan.Describe())
	}

	// The whole source tree lands in the user-level skills directory:
	// SKILL.md plus both auxiliary files, byte-identical, modes
	// preserved.
	data, err := os.ReadFile(filepath.Join(global, "skills", SkillNoAISlop, "SKILL.md"))
	if err != nil {
		t.Fatalf("no-ai-slop not copied: %v", err)
	}
	if !strings.Contains(string(data), "MARKER-SKILL-"+SkillNoAISlop) {
		t.Errorf("no-ai-slop copied content mismatch:\n%s", data)
	}
	for _, f := range auxFiles {
		path := filepath.Join(global, "skills", SkillNoAISlop, f.rel)
		fData, fErr := os.ReadFile(path)
		if fErr != nil || string(fData) != f.content {
			t.Errorf("auxiliary file %s not copied verbatim: err=%v", f.rel, fErr)
		}
		info, iErr := os.Lstat(path)
		if iErr != nil || info.Mode().Perm() != f.mode {
			t.Errorf("auxiliary file %s mode = %v err=%v, want %v", f.rel, info, iErr, f.mode)
		}
	}
	if want := len(fixedRoles) + len(starterSkills) + len(auxFiles); len(res.Written) != want {
		t.Errorf("written = %d paths, want %d (auxiliary files included)", len(res.Written), want)
	}

	// No preload and no role allow anywhere: the closed mapping, the
	// plan rows, and every installed agent file all leave no-ai-slop
	// ungranted — the user opts in by invoking the installed skill by
	// name in a session. The builder's file is the one exception in
	// wording only: its boundaries bullet names the skill as the
	// behavioral writing-task instruction, while its frontmatter still
	// grants nothing — no skills field, no preload.
	for _, spec := range fixedRoles {
		if contains(spec.allowedRoleSkills, SkillNoAISlop) {
			t.Errorf("fixed role %s allows no-ai-slop in its frontmatter", spec.id)
		}
		if contains(spec.preloadSkills, SkillNoAISlop) {
			t.Errorf("fixed role %s preloads no-ai-slop", spec.id)
		}
	}
	for _, a := range res.Plan.Agents {
		if contains(a.PreloadSkills, SkillNoAISlop) {
			t.Errorf("plan agent %s preloads no-ai-slop", a.ID)
		}
		agent, aerr := os.ReadFile(filepath.Join(global, "agents", a.ID+".md"))
		if aerr != nil {
			t.Fatalf("agent %s: %v", a.ID, aerr)
		}
		if a.ID == RoleBuilder {
			if !strings.Contains(string(agent), "no-ai-slop only when that spec calls the task") {
				t.Errorf("builder file missing the behavioral no-ai-slop writing-task instruction:\n%s", agent)
			}
			front, ferr := frontmatterBlock(string(agent))
			if ferr != nil {
				t.Fatalf("builder file: %v", ferr)
			}
			if strings.Contains(front, "skills:") {
				t.Errorf("builder frontmatter carries a skills preload; it must grant nothing:\n%s", front)
			}
			continue
		}
		if strings.Contains(string(agent), SkillNoAISlop) {
			t.Errorf("agent %s carries a preload or skill reference for no-ai-slop:\n%s", a.ID, agent)
		}
	}

	// An existing user-level no-ai-slop tree is replaced whole, never
	// merged: the old tree is renamed to a unique slot under
	// .agentsync-backups/skills/ outside the skills tree, and the
	// fresh directory holds exactly the kit's files, auxiliary files
	// included.
	global2 := t.TempDir()
	oldDir := filepath.Join(global2, "skills", SkillNoAISlop)
	writeFileT(t, filepath.Join(oldDir, "SKILL.md"), "---\nname: no-ai-slop\ndescription: existing\ndraft: true\n---\n\nold no-ai-slop body\n", 0o644)
	writeFileT(t, filepath.Join(oldDir, "extra.md"), "extra pre-existing file\n", 0o644)

	res2, err := runInstall(t, kit, global2, false, nil)
	if err != nil {
		t.Fatalf("best-effort install over an existing no-ai-slop tree: %v", describeInstallErr(err))
	}
	if !res2.Plan.Complete() {
		t.Error("a replaceable no-ai-slop tree should install Complete")
	}
	var replacePlan *SkillPlan
	for _, s := range res2.Plan.Skills {
		if s.ID == SkillNoAISlop {
			replacePlan = s
		}
	}
	if replacePlan == nil || replacePlan.Action != itemReplace {
		t.Errorf("an existing no-ai-slop tree is not planned as replace: %+v", replacePlan)
	}
	fresh, err := os.ReadFile(filepath.Join(oldDir, "SKILL.md"))
	if err != nil || !strings.Contains(string(fresh), "MARKER-SKILL-"+SkillNoAISlop) {
		t.Errorf("no-ai-slop not replaced with the kit copy: err=%v", err)
	}
	for _, f := range auxFiles {
		if _, ferr := os.Stat(filepath.Join(oldDir, f.rel)); ferr != nil {
			t.Errorf("the fresh no-ai-slop tree is missing the kit's %s: %v", f.rel, ferr)
		}
	}
	if _, err := os.Lstat(filepath.Join(oldDir, "extra.md")); err == nil {
		t.Error("the fresh no-ai-slop directory merged the pre-existing extra file")
	}
	backup := backupNameFor(filepath.Join(global2, ".agentsync-backups", "skills", SkillNoAISlop), 1)
	if kept, kerr := os.ReadFile(filepath.Join(backup, "SKILL.md")); kerr != nil || !strings.Contains(string(kept), "old no-ai-slop body") {
		t.Errorf("the old SKILL.md was not preserved whole: err=%v", kerr)
	}
	if kept2, kerr := os.ReadFile(filepath.Join(backup, "extra.md")); kerr != nil || string(kept2) != "extra pre-existing file\n" {
		t.Errorf("the extra file was not preserved whole: err=%v", kerr)
	}
	if want := 1; len(res2.Backups) != want {
		t.Errorf("kept backups = %v, want exactly the no-ai-slop backup slot", res2.Backups)
	}

	// A kit role that references no-ai-slop still fails the install
	// loudly: the skill-invocation tool in the builder's tools line is
	// availability, never a skills-field grant, so a frontmatter
	// reference would misrepresent one — the mapping refuses, and the
	// skill's use stays behavioral, administered by maestro's
	// reconciled task spec.
	kit2 := writeKitFixture(t, t.TempDir(), map[string][]string{
		RoleBuilder: {SkillNoAISlop},
	})
	_, err = runInstall(t, kit2, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("builder referencing no-ai-slop: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("builder referencing no-ai-slop: want refusal, got %s", describeInstallErr(err))
	}
	if !hasString(refused.Reasons, `role grants skill "no-ai-slop"`) || !hasString(refused.Reasons, RoleBuilder) {
		t.Errorf("refusal does not identify the no-ai-slop reference: %v", refused.Reasons)
	}
}

// --- install manifest participation ----------------------------------
//
// The Claude Code installer records only the agent files it actually
// writes in this run: there is no seeding, a skipped agent's prior
// record is preserved verbatim, a run whose every item is skipped
// writes no manifest at all, and an unknown or foreign manifest is a
// hard refusal — the tool's own corrupted bookkeeping is never
// overwritten.

// recordHook returns a hook that records every stage it sees, so tests
// can assert a stage fired or never did.
func recordHook(stages *[]string) func(string) error {
	return func(s string) error {
		*stages = append(*stages, s)
		return nil
	}
}

// loadManifestT strictly loads the install manifest under root, failing
// the test when it is missing or invalid.
func loadManifestT(t *testing.T, root string) *installmanifest.Manifest {
	t.Helper()
	m, _, err := installmanifest.Load(root)
	if err != nil {
		t.Fatalf("loading the install manifest under %s: %v", root, err)
	}
	if m == nil {
		t.Fatalf("no install manifest exists under %s", root)
	}
	return m
}

// wantAgentRecords asserts that the manifest records exactly the seven
// fixed agents in this installer's order, each record carrying the
// current bytes of its agent file.
func wantAgentRecords(t *testing.T, m *installmanifest.Manifest, root string) {
	t.Helper()
	if len(m.Agents) != len(fixedRoles) {
		t.Fatalf("manifest records %d agents, want %d", len(m.Agents), len(fixedRoles))
	}
	for i, spec := range fixedRoles {
		rec := m.Agents[i]
		if rec.ID != spec.id || rec.Path != installmanifest.AgentRelPath(spec.id) {
			t.Errorf("record %d = %+v, want %s at %s", i, rec, spec.id, installmanifest.AgentRelPath(spec.id))
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, "agents", spec.id+".md"))
		if err != nil {
			t.Fatal(err)
		}
		if rec.SHA256 != installmanifest.Sum(data) || rec.Bytes != int64(len(data)) {
			t.Errorf("agent %s's record does not match its file's current bytes", spec.id)
		}
	}
}

func TestFreshInstallRecordsManifest(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	var stages []string
	res, err := runInstall(t, kit, global, false, recordHook(&stages))
	if err != nil {
		t.Fatalf("install: %v", describeInstallErr(err))
	}
	m := loadManifestT(t, global)
	if m.Schema != installmanifest.Schema || m.Harness != installmanifest.HarnessClaude {
		t.Errorf("manifest schema/harness = %d/%s", m.Schema, m.Harness)
	}
	wantAgentRecords(t, m, global)
	if !hasString(stages, "manifest:write") {
		t.Errorf("the manifest write never fired its stage: %v", stages)
	}
	// The manifest is bookkeeping, never a reported harness write.
	for _, path := range res.Written {
		if strings.Contains(path, installmanifest.Dir(global)) {
			t.Errorf("the manifest directory leaked into Written: %s", path)
		}
	}
	// The bookkeeping directory holds exactly the manifest.
	entries, err := os.ReadDir(installmanifest.Dir(global))
	if err != nil || len(entries) != 1 || entries[0].Name() != "install-manifest.json" {
		t.Errorf("the bookkeeping directory holds more than the manifest: err=%v entries=%v", err, entries)
	}
}

func TestAllAgentsSkippedWritesNoManifest(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(global, "agents")); err != nil {
		t.Skip("symlinks unavailable")
	}

	// Every agent skips behind the unsafe category anchor while the
	// skills still install: nothing this run wrote is an agent file,
	// so no manifest is written and no bookkeeping directory appears.
	var stages []string
	res, err := runInstall(t, kit, global, false, recordHook(&stages))
	if err != nil {
		t.Fatalf("best-effort install over a symlinked agents dir: %v", describeInstallErr(err))
	}
	for _, a := range res.Plan.Agents {
		if a.Action != itemSkip {
			t.Errorf("agent %s = %d, want the category skip", a.ID, a.Action)
		}
	}
	if hasString(stages, "manifest:write") {
		t.Errorf("an all-skipped run fired the manifest stage: %v", stages)
	}
	if _, err := os.Lstat(installmanifest.Path(global)); !os.IsNotExist(err) {
		t.Errorf("an all-skipped run wrote a manifest (lstat: %v)", err)
	}
	if _, err := os.Lstat(installmanifest.Dir(global)); !os.IsNotExist(err) {
		t.Errorf("an all-skipped run created the bookkeeping directory (lstat: %v)", err)
	}
	// The skills really did install, so the no-manifest result is a
	// fact about bookkeeping, not a run that never wrote.
	for _, id := range starterSkills {
		if _, err := os.Stat(filepath.Join(global, "skills", id, "SKILL.md")); err != nil {
			t.Errorf("skill %s not installed: %v", id, err)
		}
	}
}

func TestSkippedAgentKeepsPriorRecord(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", describeInstallErr(err))
	}
	prior := loadManifestT(t, global)

	// An uninstall-shaped hole — maestro's file and record removed —
	// plus an ambiguous ranger name that forces ranger to skip.
	if err := os.Remove(filepath.Join(global, "agents", RoleMaestro+".md")); err != nil {
		t.Fatal(err)
	}
	trimmed := installmanifest.RemoveIDs(prior, []string{RoleMaestro})
	data, err := trimmed.Encode()
	if err != nil {
		t.Fatal(err)
	}
	writeFileT(t, installmanifest.Path(global), string(data), 0o644)
	writeAgentFileT(t, filepath.Join(global, "agents", "team", "other.md"), RoleRanger)

	var stages []string
	res, err := runInstall(t, kit, global, false, recordHook(&stages))
	if err != nil {
		t.Fatalf("reinstall: %v", describeInstallErr(err))
	}
	for _, a := range res.Plan.Agents {
		if a.ID == RoleRanger && a.Action != itemSkip {
			t.Errorf("ranger = %d, want the duplicate-name skip", a.Action)
		}
		if a.ID == RoleMaestro && a.Action != itemCreate {
			t.Errorf("maestro = %d, want itemCreate over the removed file", a.Action)
		}
	}

	// The manifest holds all seven agents again: maestro's record is
	// new, the replaced five carry the recomposed (identical) bytes,
	// and the SKIPPED ranger's record survives verbatim.
	m := loadManifestT(t, global)
	wantAgentRecords(t, m, global)
	var priorRanger installmanifest.AgentRecord
	for _, rec := range prior.Agents {
		if rec.ID == RoleRanger {
			priorRanger = rec
		}
	}
	for _, rec := range m.Agents {
		if rec.ID == RoleRanger && rec != priorRanger {
			t.Errorf("the skipped ranger's record was rewritten: got %+v want %+v", rec, priorRanger)
		}
	}
	if !hasString(stages, "manifest:write") {
		t.Errorf("a run whose records change must fire the manifest stage: %v", stages)
	}
}

func TestRerunWithoutRecordChangeWritesNoManifest(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", describeInstallErr(err))
	}
	before, err := os.ReadFile(installmanifest.Path(global))
	if err != nil {
		t.Fatal(err)
	}

	// A plain rerun replaces every agent with byte-identical content,
	// so the records would not change and no manifest write happens.
	var stages []string
	if _, err := runInstall(t, kit, global, false, recordHook(&stages)); err != nil {
		t.Fatalf("rerun: %v", describeInstallErr(err))
	}
	if hasString(stages, "manifest:write") {
		t.Errorf("an unchanged rerun fired the manifest stage: %v", stages)
	}
	after, err := os.ReadFile(installmanifest.Path(global))
	if err != nil || string(after) != string(before) {
		t.Errorf("the unchanged rerun rewrote the manifest: err=%v", err)
	}
}

func TestForeignManifestRefusesInstall(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	cases := []struct {
		name     string
		manifest string
	}{
		{"not-json", "this is not a manifest\n"},
		{"wrong-harness", `{"schema": 1, "harness": "opencode", "agents": []}` + "\n"},
		{"foreign-record", `{"schema": 1, "harness": "claude", "agents": [{"id": "intruder", "path": "agents/intruder.md", "sha256": "` + strings.Repeat("0", 64) + `", "bytes": 1}]}` + "\n"},
		{"traversal-path", `{"schema": 1, "harness": "claude", "agents": [{"id": "builder", "path": "agents/../settings.json", "sha256": "` + strings.Repeat("0", 64) + `", "bytes": 1}]}` + "\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			global := t.TempDir()
			writeFileT(t, installmanifest.Path(global), tc.manifest, 0o644)
			before := allPaths(t, global)

			// Corrupted bookkeeping is a hard failure, never a
			// best-effort skip — even a dry run refuses, and the
			// unknown manifest is never overwritten.
			_, err := runInstall(t, kit, global, true, nil)
			if err == nil {
				t.Fatal("a foreign manifest must refuse even a dry run")
			}
			refused, ok := err.(*RefusedError)
			if !ok {
				t.Fatalf("error type = %T, want *RefusedError:\n%s", err, describeInstallErr(err))
			}
			if !hasString(refused.Reasons, installmanifest.Path(global)) {
				t.Errorf("refusal does not name the manifest: %v", refused.Reasons)
			}
			if _, err := runInstall(t, kit, global, false, nil); err == nil {
				t.Fatal("a foreign manifest must refuse a real run")
			}
			if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
				t.Errorf("the refused run changed the tree: %v", after)
			}
		})
	}
}

func TestVerifyFailureRestoresReplacedManifest(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", describeInstallErr(err))
	}
	before, err := os.ReadFile(installmanifest.Path(global))
	if err != nil {
		t.Fatal(err)
	}

	// A hand-edited model selection forces maestro's replacement —
	// and with it a manifest rewrite; the injected verify failure
	// must restore the exact prior manifest bytes.
	maestroPath := filepath.Join(global, "agents", RoleMaestro+".md")
	editModelLineT(t, maestroPath, "claude-sonnet-4-5")

	_, err = runInstall(t, kit, global, false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	after, err := os.ReadFile(installmanifest.Path(global))
	if err != nil || string(after) != string(before) {
		t.Errorf("the manifest was not restored byte-exactly: err=%v", err)
	}
	// The hand-edited maestro itself was restored whole from its
	// backup.
	data, err := os.ReadFile(maestroPath)
	if err != nil || !strings.Contains(string(data), "model: claude-sonnet-4-5") {
		t.Errorf("the hand-edited maestro was not restored: err=%v", err)
	}
	if got := allPaths(t, global); hasString(got, ".agentsync.backup.") {
		t.Errorf("rollback left a backup behind: %v", got)
	}
}
