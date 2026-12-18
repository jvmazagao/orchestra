package opencodeinstall

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"agentkit/internal/installmanifest"
)

// fixedClock makes backup and temp names deterministic in tests.
func fixedClock() time.Time {
	return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
}

const fixtureStamp = "20261207-120000"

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
// capabilities per role file, in fixedRoles order. The tiers must
// satisfy every tier list of the capability in fixtureAgentsyncYAML:
// web requires maestro or strong, while shell lists every tier so
// the fast builder may claim its approval-gated, filesystem-only
// shell. The tier map is validate-only and grants nothing by
// itself: the per-role permissions still deny ranger/designer shell
// outright, as TestPermissionsRangerDesignerIdenticalAndBare pins.
var fixtureRoles = []struct {
	id           string
	modelTier    string
	capabilities string
}{
	{RoleMaestro, "maestro", "[read, search, shell, web]"},
	{RoleRanger, "fast", "[read, search]"},
	{RoleDesigner, "fast", "[read, search]"},
	{RoleBuilder, "fast", "[read, search, edit, shell]"},
	{RoleResearcher, "strong", "[read, search, web, shell]"},
	{RoleScout, "strong", "[read, search, web, shell]"},
	{RoleValidator, "strong", "[read, search, shell]"},
}

// fixtureSkills are the starter skill IDs written into the fixture kit.
var fixtureSkills = starterSkills

// writeKitFixture writes a complete, kit.Validate-clean fixture kit into
// dir. roleSkills overrides the frontmatter skills of one or more roles
// (nil entries default to none; maestro defaults to context-task).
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
		rendered := "[]"
		if len(skills) > 0 {
			rendered = "[" + strings.Join(skills, ", ") + "]"
		}
		content := fmt.Sprintf("---\nname: %s\ndescription: Fixture role %s — plans, reviews, or implements, with structure.\nmodel_tier: %s\ncapabilities: %s\nskills: %s\n---\n\n%s",
			role.id, role.id, role.modelTier, role.capabilities, rendered, fixtureRoleBody(role.id))
		writeFileT(t, filepath.Join(dir, "roles", role.id+".md"), content, 0o644)
	}

	for _, id := range fixtureSkills {
		content := fmt.Sprintf("---\nname: %s\ndescription: Fixture skill %s — assembles bounded guidance when actually granted.\n---\n\nSkill body MARKER-SKILL-%s.\n", id, id, id)
		writeFileT(t, filepath.Join(dir, "skills", id, "SKILL.md"), content, 0o644)
	}
	return dir
}

// writeExtraSkill adds a valid kit skill outside the starter set, for
// unknown-grant tests.
func writeExtraSkill(t *testing.T, kitRoot string) {
	t.Helper()
	content := "---\nname: extra\ndescription: A kit skill this installer does not map.\n---\n\nSkill body MARKER-SKILL-extra.\n"
	writeFileT(t, filepath.Join(kitRoot, "skills", "extra", "SKILL.md"), content, 0o644)
}

// writeNestedProjectDocs adds the shape a real user-supplied project-docs
// skill has — nested reference directories holding regular files, at two
// depths and with distinct modes — to the kit fixture's project-docs
// skill, so copy tests can observe that bytes, modes, and relative paths
// survive the install.
func writeNestedProjectDocs(t *testing.T, kitRoot string) {
	t.Helper()
	base := filepath.Join(kitRoot, "skills", SkillProjectDocs)
	writeFileT(t, filepath.Join(base, "references", "glossary.md"), "Nested reference MARKER-NEST-GLOSSARY.\n", 0o644)
	writeFileT(t, filepath.Join(base, "references", "architecture.md"), "Nested reference MARKER-NEST-ARCHITECTURE.\n", 0o600)
	writeFileT(t, filepath.Join(base, "references", "agents", "roles.md"), "Deep nested reference MARKER-NEST-ROLES.\n", 0o640)
}

// validModels returns a complete, distinct model choice for every fixed
// agent so tests can assert the right model lands in the right file.
func validModels() map[string]string {
	models := map[string]string{}
	for _, spec := range fixedRoles {
		models[spec.id] = "provider/m-" + spec.id
	}
	return models
}

func runInstall(t *testing.T, kitRoot, globalRoot string, dryRun bool, hook func(string) error) (*Result, error) {
	t.Helper()
	return Run(Options{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		DryRun:     dryRun,
		Models:     validModels(),
		Now:        fixedClock,
		Hook:       hook,
	})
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
// a failed *RefusedError assertion fails loudly with the real diagnostics
// instead of panicking: an invalid kit lists its problems, a refusal its
// reasons.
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

// maestroPlan returns the maestro row of a result's plan.
func maestroPlan(t *testing.T, res *Result) *AgentPlan {
	t.Helper()
	for _, a := range res.Plan.Agents {
		if a.ID == RoleMaestro {
			return a
		}
	}
	t.Fatal("no maestro agent in plan")
	return nil
}

// oldMaestro is a stand-in for a pre-existing, hand-written global
// maestro file: valid frontmatter shape including a valid model line
// (the one field an install preserves), different content and mode
// from anything the installer generates.
const oldMaestro = "---\ndescription: An old hand-written maestro.\nmode: primary\nmodel: provider/m-old-maestro\n---\n\nOld body MARKER-OLD-MAESTRO.\n"

// oldAgentFile is a stand-in for a pre-existing, hand-written global
// agent file for any fixed role: valid frontmatter shape including a
// valid model line (the one field an install preserves), different
// content from anything the installer generates for that role. Every
// fixed role, the researcher included, plans such a file as the
// standard backup-first replacement.
func oldAgentFile(id string) string {
	mode := ModeSubagent
	if id == RoleMaestro {
		mode = ModePrimary
	}
	return fmt.Sprintf("---\ndescription: An old hand-written %s.\nmode: %s\nmodel: provider/m-old-%s\n---\n\nOld body MARKER-OLD-%s.\n", id, mode, id, id)
}

// legacyResearcherFile composes the frozen pre-migration researcher
// composition under one model choice — the exact bytes an earlier
// installer version wrote for the former subagent researcher — for
// migration tests.
func legacyResearcherFile(t *testing.T, model string) string {
	t.Helper()
	content, err := legacyResearcherMarkdown(model)
	if err != nil {
		t.Fatalf("frozen legacy researcher composition: %v", err)
	}
	return content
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
	if res.Plan.Config == nil || res.Plan.Config.Action != ConfigCreate {
		t.Errorf("plan config = %+v, want create", res.Plan.Config)
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("dry-run wrote paths: %v", got)
	}
}

func TestInstallHappyPath(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install: %v", err)
	}

	// Seven agent files, in the fixed order, each with ordered
	// frontmatter, the role body, and the guardrails.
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
		di := strings.Index(front, "description:")
		mi := strings.Index(front, "mode:")
		pi := strings.Index(front, "permissions:")
		if !(di < mi && mi < pi) {
			t.Errorf("agent %s: frontmatter order wrong", spec.id)
		}
		if !strings.Contains(content, "MARKER-ROLE-"+spec.id) {
			t.Errorf("agent %s: role body missing", spec.id)
		}
		if strings.Contains(front, "model_tier:") || strings.Contains(front, "capabilities:") {
			t.Errorf("agent %s: neutral kit fields leaked into frontmatter", spec.id)
		}
		if !strings.Contains(front, "model: provider/m-"+spec.id) {
			t.Errorf("agent %s: explicit model choice missing from frontmatter", spec.id)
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

	// The researcher carries its independent-global allowances,
	// asserted as exact OpenCode V2 list entries decoded from the
	// installed file: broad base deny first, the nested .env read
	// posture, flat allows for glob/grep/web, an approval-gated
	// shell, question allow, exactly the three research skills, the
	// paper workflow's approval-gated edit and external_directory
	// carve-outs, and subagent still flatly denied.
	researcher, err := os.ReadFile(filepath.Join(global, "agents", RoleResearcher+".md"))
	if err != nil {
		t.Fatal(err)
	}
	perms := decodePermissionList(t, string(researcher))
	if len(perms) == 0 || perms[0] != [3]string{"*", "*", permDeny} {
		t.Errorf("researcher permissions do not open with the broad base deny: %v", perms)
	}
	if got := entriesForAction(perms, "read"); !equalTriples(got, [][3]string{
		{"read", "*", permAllow},
		{"read", "*.env", permAsk},
		{"read", "*.env.*", permAsk},
		{"read", "*.env.example", permAllow},
	}) {
		t.Errorf("researcher read rules = %v, want the .env posture preserved", got)
	}
	for _, action := range []string{"glob", "grep", "webfetch", "websearch"} {
		if got := entriesForAction(perms, action); !equalTriples(got, [][3]string{{action, "*", permAllow}}) {
			t.Errorf("researcher %s rules = %v, want a flat allow", action, got)
		}
	}
	if got := entriesForAction(perms, "shell"); !equalTriples(got, [][3]string{{"shell", "*", permAsk}}) {
		t.Errorf("researcher shell rules = %v, want a flat ask", got)
	}
	if got := entriesForAction(perms, "question"); !equalTriples(got, [][3]string{{"question", "*", permAllow}}) {
		t.Errorf("researcher question rules = %v, want a flat allow", got)
	}
	if got := entriesForAction(perms, "skill"); !equalTriples(got, [][3]string{
		{"skill", "*", permDeny},
		{"skill", SkillWebResearch, permAllow},
		{"skill", SkillDocsResearch, permAllow},
		{"skill", SkillPapersResearch, permAllow},
	}) {
		t.Errorf("researcher skill rules = %v, want exactly the three research skills after the base deny", got)
	}
	// The paper workflow's carve-outs, asserted as the exact emitted
	// entries: edit is the nested base-ask group — emitted as its
	// single broad entry — covering the researcher's own file writes,
	// and external_directory is a flat ask for the interim draft's
	// temporary location outside the working directory. Neither is
	// ever an allow; subagent stays a flat deny, keeping the
	// researcher out of maestro's delegation tree.
	if got := entriesForAction(perms, "edit"); !equalTriples(got, [][3]string{{"edit", "*", permAsk}}) {
		t.Errorf("researcher edit rules = %v, want the approval-gated ask", got)
	}
	if got := entriesForAction(perms, "subagent"); !equalTriples(got, [][3]string{{"subagent", "*", permDeny}}) {
		t.Errorf("researcher subagent rules = %v, want a flat deny", got)
	}
	if got := entriesForAction(perms, "external_directory"); !equalTriples(got, [][3]string{{"external_directory", "*", permAsk}}) {
		t.Errorf("researcher external_directory rules = %v, want the approval-gated ask", got)
	}
	// The researcher is a primary agent, not part of maestro's
	// delegation tree.
	if front, err := frontmatterBlock(string(researcher)); err != nil || !strings.Contains(front, "mode: "+ModePrimary) {
		t.Errorf("researcher frontmatter is not mode %s: err=%v", ModePrimary, err)
	}

	// The scout carries its own zero-skill allowances: web allow,
	// approval-gated shell, question deny, and no grants anywhere
	// else.
	scout, err := os.ReadFile(filepath.Join(global, "agents", RoleScout+".md"))
	if err != nil {
		t.Fatal(err)
	}
	perms = decodePermissionList(t, string(scout))
	if len(perms) == 0 || perms[0] != [3]string{"*", "*", permDeny} {
		t.Errorf("scout permissions do not open with the broad base deny: %v", perms)
	}
	for _, action := range []string{"glob", "grep", "webfetch", "websearch"} {
		if got := entriesForAction(perms, action); !equalTriples(got, [][3]string{{action, "*", permAllow}}) {
			t.Errorf("scout %s rules = %v, want a flat allow", action, got)
		}
	}
	if got := entriesForAction(perms, "shell"); !equalTriples(got, [][3]string{{"shell", "*", permAsk}}) {
		t.Errorf("scout shell rules = %v, want a flat ask", got)
	}
	for _, action := range []string{"edit", "skill", "subagent", "question", "external_directory"} {
		if got := entriesForAction(perms, action); !equalTriples(got, [][3]string{{action, "*", permDeny}}) {
			t.Errorf("scout %s rules = %v, want a flat deny", action, got)
		}
	}
	if front, err := frontmatterBlock(string(scout)); err != nil || !strings.Contains(front, "mode: "+ModeSubagent) {
		t.Errorf("scout frontmatter is not mode %s: err=%v", ModeSubagent, err)
	}

	// The validator carries its own allowances: an approval-gated
	// shell and nothing else — no web, no edit, no grants anywhere.
	validator, err := os.ReadFile(filepath.Join(global, "agents", RoleValidator+".md"))
	if err != nil {
		t.Fatal(err)
	}
	perms = decodePermissionList(t, string(validator))
	if len(perms) == 0 || perms[0] != [3]string{"*", "*", permDeny} {
		t.Errorf("validator permissions do not open with the broad base deny: %v", perms)
	}
	for _, action := range []string{"glob", "grep"} {
		if got := entriesForAction(perms, action); !equalTriples(got, [][3]string{{action, "*", permAllow}}) {
			t.Errorf("validator %s rules = %v, want a flat allow", action, got)
		}
	}
	if got := entriesForAction(perms, "shell"); !equalTriples(got, [][3]string{{"shell", "*", permAsk}}) {
		t.Errorf("validator shell rules = %v, want a flat ask", got)
	}
	for _, action := range []string{"edit", "webfetch", "websearch", "skill", "subagent", "question", "external_directory"} {
		if got := entriesForAction(perms, action); !equalTriples(got, [][3]string{{action, "*", permDeny}}) {
			t.Errorf("validator %s rules = %v, want a flat deny", action, got)
		}
	}
	if front, err := frontmatterBlock(string(validator)); err != nil || !strings.Contains(front, "mode: "+ModeSubagent) {
		t.Errorf("validator frontmatter is not mode %s: err=%v", ModeSubagent, err)
	}

	// Eighteen starter skills copied verbatim from the kit.
	for _, id := range starterSkills {
		data, err := os.ReadFile(filepath.Join(global, "skills", id, "SKILL.md"))
		if err != nil {
			t.Fatalf("skill %s: %v", id, err)
		}
		if !strings.Contains(string(data), "MARKER-SKILL-"+id) {
			t.Errorf("skill %s: copied content mismatch", id)
		}
	}

	// A fresh global config with default_agent maestro.
	cfgData, err := os.ReadFile(filepath.Join(global, "opencode.json"))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(cfgData, &cfg); err != nil {
		t.Fatalf("config not valid JSON: %v", err)
	}
	if cfg["default_agent"] != RoleMaestro {
		t.Errorf("default_agent = %v, want %q", cfg["default_agent"], RoleMaestro)
	}

	if want := len(fixedRoles) + len(starterSkills) + 1; len(res.Written) != want {
		t.Errorf("written = %d paths, want %d", len(res.Written), want)
	}
	if res.BackupPath != "" {
		t.Errorf("fresh install reported a backup: %q", res.BackupPath)
	}
}

func TestPreflightFailsCleanlyOnExistingSetup(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	// A pre-existing omo-slim style setup. The refusable parts still
	// fail the whole run: a global config that defines agents inline
	// (including our maestro ID) and enables a plugin, and a legacy V1
	// agent file. An existing V2 agent file (ranger) and an existing
	// starter skill directory are no longer conflicts — they plan a
	// backup-first replace and a preserve — but the run is still
	// refused as a whole and writes nothing.
	writeFileT(t, filepath.Join(global, "opencode.json"),
		`{"plugin": {"oh-my-opencode-slim": true}, "agents": {"maestro": {"model": "m"}, "fast": {"model": "f"}}}`, 0o644)
	writeFileT(t, filepath.Join(global, "agents", RoleRanger+".md"), oldAgentFile(RoleRanger), 0o644)
	writeFileT(t, filepath.Join(global, "agent", RoleBuilder+".md"), "---\n---\n", 0o644)
	writeFileT(t, filepath.Join(global, "skills", SkillContextTask, "SKILL.md"), "---\n---\n", 0o644)

	before := allPaths(t, global)
	_, err := runInstall(t, kit, global, false, nil)
	if err == nil {
		t.Fatal("install into a conflicting global state: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("error type = %T, want *RefusedError", err)
	}
	reasons := strings.Join(refused.Reasons, "\n")
	for _, want := range []string{
		"global config opencode.json already defines an agent with the same ID: \"maestro\"",
		"legacy OpenCode V1 global agent file already exists",
	} {
		if !strings.Contains(reasons, want) {
			t.Errorf("refusal missing %q:\n%s", want, reasons)
		}
	}
	// The replaceable V2 agent file and the preservable skill must
	// not be reported as conflicts. The legacy V1 message legitimately
	// contains the words "global agent file already exists", so the
	// check is on the specific paths and on stale overwrite wording.
	rangerPath := filepath.Join(global, "agents", RoleRanger+".md")
	skillDir := filepath.Join(global, "skills", SkillContextTask)
	if strings.Contains(reasons, rangerPath) {
		t.Errorf("refusal reports the replaceable V2 agent as a conflict (%s):\n%s", rangerPath, reasons)
	}
	if strings.Contains(reasons, skillDir) {
		t.Errorf("refusal reports the preservable skill as a conflict (%s):\n%s", skillDir, reasons)
	}
	if strings.Contains(reasons, "never overwritten") {
		t.Errorf("refusal uses stale overwrite wording:\n%s", reasons)
	}
	for _, want := range []string{"rerun", "delete or move it"} {
		if !strings.Contains(reasons, want) {
			t.Errorf("refusal is not actionable (missing %q):\n%s", want, reasons)
		}
	}
	// Nothing was written or modified: the global state is byte-identical.
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Errorf("global state changed:\nbefore=%v\nafter=%v", before, after)
	}
}

func TestSecondInstallOverIdenticalStateIsFullNoOp(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("first install: %v", err)
	}
	before := allPaths(t, global)
	type snap struct {
		data string
		mode os.FileMode
	}
	snapshot := map[string]snap{}
	for _, rel := range before {
		path := filepath.Join(global, rel)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		snapshot[rel] = snap{data: string(data), mode: info.Mode().Perm()}
	}

	// The same kit with the same seven model choices regenerates
	// byte-identical agent files, so a second install is a true no-op
	// everywhere: seven AgentNone agents, eighteen preserved skills, and an
	// already-maestro config left untouched.
	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("second install: %v", err)
	}
	if len(res.Written) != 0 || len(res.Replaced) != 0 || len(res.AgentBackupPaths) != 0 || res.BackupPath != "" {
		t.Errorf("second install was not a no-op: written=%v replaced=%v agentBackups=%v configBackup=%q",
			res.Written, res.Replaced, res.AgentBackupPaths, res.BackupPath)
	}
	for _, a := range res.Plan.Agents {
		if a.Action != AgentNone {
			t.Errorf("agent %s action = %v, want AgentNone on reinstall", a.ID, a.Action)
		}
	}
	for _, s := range res.Plan.Skills {
		if !s.Preserve {
			t.Errorf("skill %s not planned as preserved on reinstall", s.ID)
		}
	}
	if res.Plan.Config == nil || res.Plan.Config.Action != ConfigNone {
		t.Errorf("config plan = %+v, want ConfigNone on reinstall", res.Plan.Config)
	}
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Errorf("second install changed the global state:\nbefore=%v\nafter=%v", before, after)
	}
	for rel, want := range snapshot {
		path := filepath.Join(global, rel)
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want.data {
			t.Errorf("second install rewrote %s: err=%v", rel, err)
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm() != want.mode {
			t.Errorf("second install changed the mode of %s: err=%v", rel, err)
		}
	}
}

func TestExistingMaestroIdenticalIsNoOp(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	// Compose once (dry-run) to learn the exact generated maestro
	// content, then pre-install exactly that as the existing global
	// file, with a mode a fresh install would never write.
	dry, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeFileT(t, agentPath, maestroPlan(t, dry).Content, 0o600)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install over an identical maestro: %v", err)
	}
	if got := maestroPlan(t, res).Action; got != AgentNone {
		t.Errorf("maestro action = %v, want AgentNone", got)
	}
	// The existing file is untouched: same bytes, same mode.
	data, err := os.ReadFile(agentPath)
	if err != nil || string(data) != maestroPlan(t, res).Content {
		t.Errorf("identical maestro was rewritten: err=%v", err)
	}
	info, err := os.Lstat(agentPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("identical maestro mode = %v err=%v, want the untouched original 0600", info, err)
	}
	// A no-op takes no backup and reports neither a write nor a
	// replacement for maestro.
	if len(res.AgentBackupPaths) != 0 || len(res.Replaced) != 0 {
		t.Errorf("no-op took backups or reported a replacement: %v %v", res.AgentBackupPaths, res.Replaced)
	}
	if hasString(res.Written, agentPath) {
		t.Error("no-op maestro is listed in Written")
	}
	if got := allPaths(t, global); hasString(got, ".agentsync.backup.") {
		t.Errorf("no-op left a backup behind: %v", got)
	}
	if !strings.Contains(res.Plan.Describe(), "no-op") {
		t.Error("plan does not mark the identical maestro as a no-op")
	}
	// The other six agents and everything else installed normally.
	for _, spec := range fixedRoles {
		if spec.id == RoleMaestro {
			continue
		}
		if _, err := os.Stat(filepath.Join(global, "agents", spec.id+".md")); err != nil {
			t.Errorf("agent %s not installed: %v", spec.id, err)
		}
	}
}

func TestExistingDifferentMaestroReplacedWithExactBackup(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeFileT(t, agentPath, oldMaestro, 0o600)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install over a different maestro: %v\n%s", err, describeInstallErr(err))
	}
	if got := maestroPlan(t, res).Action; got != AgentReplace {
		t.Errorf("maestro action = %v, want AgentReplace", got)
	}
	// The target now holds the generated content, keeping the original
	// mode, and no longer the old body.
	data, err := os.ReadFile(agentPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != maestroPlan(t, res).Content {
		t.Error("replaced maestro does not hold the generated content")
	}
	if strings.Contains(string(data), "MARKER-OLD-MAESTRO") {
		t.Error("replaced maestro still holds the old body")
	}
	info, err := os.Lstat(agentPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("replaced maestro mode = %v err=%v, want the original 0600", info, err)
	}
	// A unique backup holds the exact original bytes with the original
	// mode.
	wantBackup := agentPath + ".agentsync.backup." + fixtureStamp + ".1"
	if len(res.AgentBackupPaths) != 1 || res.AgentBackupPaths[0] != wantBackup {
		t.Errorf("AgentBackupPaths = %v, want [%s]", res.AgentBackupPaths, wantBackup)
	}
	backup, err := os.ReadFile(wantBackup)
	if err != nil || string(backup) != oldMaestro {
		t.Errorf("backup does not hold the exact original bytes: err=%v", err)
	}
	bInfo, err := os.Lstat(wantBackup)
	if err != nil || bInfo.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %v err=%v, want the original 0600", bInfo, err)
	}
	// The replacement is reported distinctly from created files.
	if len(res.Replaced) != 1 || res.Replaced[0] != agentPath {
		t.Errorf("Replaced = %v, want [%s]", res.Replaced, agentPath)
	}
	if hasString(res.Written, agentPath) {
		t.Error("replaced maestro is listed in Written")
	}
	// The other six agents installed normally.
	for _, spec := range fixedRoles {
		if spec.id == RoleMaestro {
			continue
		}
		if _, err := os.Stat(filepath.Join(global, "agents", spec.id+".md")); err != nil {
			t.Errorf("agent %s not installed: %v", spec.id, err)
		}
	}
	// The plan announced the replacement and its backup.
	desc := res.Plan.Describe()
	if !strings.Contains(desc, "replace") || !strings.Contains(desc, filepath.ToSlash(filepath.Join("agents", RoleMaestro+".md"))+".agentsync.backup."+fixtureStamp+".1") {
		t.Errorf("plan does not show the maestro replacement and backup:\n%s", desc)
	}
}

func TestExistingHandwrittenAgentsAllReplacedWithExactBackups(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	// A hand-written file for every role the blanket replace policy
	// covers, each with its own distinct body and mode — the
	// researcher included: a hand-written researcher file is replaced
	// like any other different, valid-model file.
	modes := map[string]os.FileMode{
		RoleMaestro:    0o600,
		RoleRanger:     0o644,
		RoleDesigner:   0o604,
		RoleBuilder:    0o640,
		RoleResearcher: 0o664,
		RoleScout:      0o666,
		RoleValidator:  0o646,
	}
	handwritten := []string{RoleMaestro, RoleRanger, RoleDesigner, RoleBuilder, RoleResearcher, RoleScout, RoleValidator}
	for _, id := range handwritten {
		writeFileT(t, filepath.Join(global, "agents", id+".md"), oldAgentFile(id), modes[id])
	}

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install over hand-written agents: %v\n%s", err, describeInstallErr(err))
	}
	// Every hand-written agent was planned and reported as a
	// replacement, in the fixed order, each with its own unique backup
	// kept.
	for _, a := range res.Plan.Agents {
		if a.Action != AgentReplace {
			t.Errorf("agent %s action = %v, want AgentReplace", a.ID, a.Action)
		}
	}
	if len(res.Replaced) != len(handwritten) || len(res.AgentBackupPaths) != len(handwritten) {
		t.Fatalf("Replaced = %v, AgentBackupPaths = %v, want all %d hand-written agent files each",
			res.Replaced, res.AgentBackupPaths, len(handwritten))
	}
	for i, id := range handwritten {
		path := filepath.Join(global, "agents", id+".md")
		if res.Replaced[i] != path {
			t.Errorf("Replaced[%d] = %q, want %q", i, res.Replaced[i], path)
		}
		wantBackup := path + ".agentsync.backup." + fixtureStamp + ".1"
		if res.AgentBackupPaths[i] != wantBackup {
			t.Errorf("AgentBackupPaths[%d] = %q, want %q", i, res.AgentBackupPaths[i], wantBackup)
		}
		if hasString(res.Written, path) {
			t.Errorf("replaced agent %s is listed in Written", id)
		}
		// The target holds the generated content with the original
		// mode; the backup holds the exact original bytes and mode.
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), "MARKER-ROLE-"+id) || strings.Contains(string(data), "MARKER-OLD-") {
			t.Errorf("agent %s not replaced with the generated content: err=%v", id, err)
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm() != modes[id] {
			t.Errorf("agent %s mode = %v err=%v, want the original %v", id, info, err, modes[id])
		}
		backup, err := os.ReadFile(wantBackup)
		if err != nil || string(backup) != oldAgentFile(id) {
			t.Errorf("backup of %s does not hold the exact original bytes: err=%v", id, err)
		}
		bInfo, err := os.Lstat(wantBackup)
		if err != nil || bInfo.Mode().Perm() != modes[id] {
			t.Errorf("backup of %s mode = %v err=%v, want the original %v", id, bInfo, err, modes[id])
		}
	}
	// The plan announced every replacement and its backup.
	desc := res.Plan.Describe()
	for _, id := range handwritten {
		want := filepath.ToSlash(filepath.Join("agents", id+".md")) + ".agentsync.backup." + fixtureStamp + ".1"
		if !strings.Contains(desc, want) {
			t.Errorf("plan does not show the %s replacement and backup:\n%s", id, desc)
		}
	}
}

// planFor returns one agent's row of a result's plan.
func planFor(t *testing.T, res *Result, id string) *AgentPlan {
	t.Helper()
	for _, a := range res.Plan.Agents {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no %s agent in plan", id)
	return nil
}

// TestResearcherLegacyCompositionMigratedWithBackupAndWarning covers
// the automatic migration of a prior install: a global researcher file
// holding exactly the kit's frozen former subagent composition — under
// whatever model the old install chose — rides the standard
// backup-first replace, is announced as a migration, keeps the model
// line already in the file (the one field an install preserves; the
// run's explicit choice for new agents is never consulted), and leaves
// a second install as a full no-op.
func TestResearcherLegacyCompositionMigratedWithBackupAndWarning(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	researcherPath := filepath.Join(global, "agents", RoleResearcher+".md")
	legacy := legacyResearcherFile(t, "provider/m-legacyresearcher")
	writeFileT(t, researcherPath, legacy, 0o640)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install over the kit's own legacy researcher: %v\n%s", err, describeInstallErr(err))
	}
	plan := planFor(t, res, RoleResearcher)
	if plan.Action != AgentReplace {
		t.Fatalf("researcher action = %v, want AgentReplace", plan.Action)
	}
	// The migration is the standing replace: one replacement, one
	// unique backup holding the exact legacy bytes and mode, the
	// original mode preserved on the new file.
	if len(res.Replaced) != 1 || res.Replaced[0] != researcherPath {
		t.Fatalf("Replaced = %v, want exactly the researcher", res.Replaced)
	}
	wantBackup := researcherPath + ".agentsync.backup." + fixtureStamp + ".1"
	if len(res.AgentBackupPaths) != 1 || res.AgentBackupPaths[0] != wantBackup {
		t.Fatalf("AgentBackupPaths = %v, want [%s]", res.AgentBackupPaths, wantBackup)
	}
	backup, err := os.ReadFile(wantBackup)
	if err != nil || string(backup) != legacy {
		t.Errorf("backup does not hold the exact legacy bytes: err=%v", err)
	}
	bInfo, err := os.Lstat(wantBackup)
	if err != nil || bInfo.Mode().Perm() != 0o640 {
		t.Errorf("backup mode = %v err=%v, want the original 0640", bInfo, err)
	}
	// The new file is the independent global researcher composed under
	// the model line already in the legacy file — the one field an
	// install preserves; the run's explicit choice for new agents is
	// never consulted — with the migration announced as a warning.
	data, err := os.ReadFile(researcherPath)
	if err != nil || string(data) != plan.Content {
		t.Fatalf("migrated researcher does not hold the new composition: err=%v", err)
	}
	if !strings.Contains(string(data), "model: provider/m-legacyresearcher") {
		t.Error("migrated researcher does not keep the legacy file's own model line")
	}
	if strings.Contains(string(data), "model: provider/m-researcher") {
		t.Error("migrated researcher took the run's explicit model choice instead of the file's")
	}
	if strings.Contains(string(data), "Maestro triggers you") {
		t.Error("migrated researcher still holds the legacy role body")
	}
	front, err := frontmatterBlock(string(data))
	if err != nil || !strings.Contains(front, "mode: "+ModePrimary) {
		t.Errorf("migrated researcher is not mode %s: err=%v", ModePrimary, err)
	}
	info, err := os.Lstat(researcherPath)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("migrated researcher mode = %v err=%v, want the preserved 0640", info, err)
	}
	if !hasString(res.Plan.Warnings, "former subagent researcher") || !hasString(res.Plan.Warnings, researcherPath) {
		t.Errorf("warnings = %v, want the migration notice naming the file", res.Plan.Warnings)
	}
	// Every other agent installed normally.
	for _, spec := range fixedRoles {
		if spec.id == RoleResearcher {
			continue
		}
		if _, err := os.Stat(filepath.Join(global, "agents", spec.id+".md")); err != nil {
			t.Errorf("agent %s not installed: %v", spec.id, err)
		}
	}
	// Idempotence: with the migration done, a second install is a
	// full no-op — no writes, no replacements, no backups.
	res2, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("second install after migration: %v", err)
	}
	if len(res2.Written) != 0 || len(res2.Replaced) != 0 || len(res2.AgentBackupPaths) != 0 || res2.BackupPath != "" {
		t.Errorf("second install after migration was not a no-op: written=%v replaced=%v agentBackups=%v configBackup=%q",
			res2.Written, res2.Replaced, res2.AgentBackupPaths, res2.BackupPath)
	}
	if got := planFor(t, res2, RoleResearcher).Action; got != AgentNone {
		t.Errorf("researcher action on second install = %v, want AgentNone", got)
	}
}

// TestResearcherWithoutValidModelRefusesFailClosed covers the
// fail-closed side that still stands for the researcher: a differing
// researcher file whose frontmatter cannot yield a valid model line —
// a legacy shape with a missing or bogus one — refuses the run at the
// read-only inspection, rather than let an install overwrite an
// existing agent's model. A differing researcher file WITH a valid
// model line is never refused on provenance; see
// TestHandwrittenResearcherReplacedWithExactBackup below.
func TestResearcherWithoutValidModelRefusesFailClosed(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	legacy := legacyResearcherFile(t, "provider/m-legacyresearcher")

	cases := []struct {
		name    string
		content string
		reason  string
	}{
		{"missing model line", strings.Replace(legacy, "model: provider/m-legacyresearcher\n", "", 1), "refusing rather than silently overwriting an existing agent's model"},
		{"bogus model line", strings.Replace(legacy, "model: provider/m-legacyresearcher", "model: REPLACE_WITH_MODEL", 1), "refusing rather than silently overwriting an existing agent's model"},
	}
	for _, tc := range cases {
		global := t.TempDir()
		researcherPath := filepath.Join(global, "agents", RoleResearcher+".md")
		writeFileT(t, researcherPath, tc.content, 0o644)
		before := allPaths(t, global)

		_, err := runInstall(t, kit, global, false, nil)
		if err == nil {
			t.Fatalf("%s: want refusal", tc.name)
		}
		refused, ok := err.(*RefusedError)
		if !ok {
			t.Fatalf("%s: error type = %T, want *RefusedError:\n%s", tc.name, err, describeInstallErr(err))
		}
		if !hasString(refused.Reasons, researcherPath) || !hasString(refused.Reasons, tc.reason) {
			t.Errorf("%s: refusal does not fail closed on the model line:\n%s", tc.name, describeInstallErr(err))
		}
		if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
			t.Errorf("%s: refused install changed the global state:\nbefore=%v\nafter=%v", tc.name, before, got)
		}
		data, err := os.ReadFile(researcherPath)
		if err != nil || string(data) != tc.content {
			t.Errorf("%s: the existing researcher file was touched: err=%v", tc.name, err)
		}
	}
}

// TestHandwrittenResearcherReplacedWithExactBackup pins the
// user-confirmed rule the provenance gate used to block: a readable,
// regular researcher file with a valid model line and different bytes
// is planned as the standard backup-first replace regardless of who
// wrote it — hand-written, or a hand-edited legacy composition. The
// dry-run plans the replace and writes nothing; the real install
// replaces the file with an exact backup kept, the file's own model
// line preserved, and the researcher composed as a primary agent.
func TestHandwrittenResearcherReplacedWithExactBackup(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	legacy := legacyResearcherFile(t, "provider/m-legacyresearcher")

	cases := []struct {
		name   string
		model  string
		before string
	}{
		{"hand-written", "provider/m-old-researcher", oldAgentFile(RoleResearcher)},
		{"hand-edited legacy", "provider/m-legacyresearcher", legacy + "a hand edit\n"},
	}
	for _, tc := range cases {
		global := t.TempDir()
		researcherPath := filepath.Join(global, "agents", RoleResearcher+".md")
		writeFileT(t, researcherPath, tc.before, 0o600)
		before := allPaths(t, global)

		// The dry-run plans the backup-first replace and writes
		// nothing.
		res, err := runInstall(t, kit, global, true, nil)
		if err != nil {
			t.Fatalf("%s: dry-run: %v\n%s", tc.name, err, describeInstallErr(err))
		}
		if got := planFor(t, res, RoleResearcher).Action; got != AgentReplace {
			t.Errorf("%s: dry-run researcher action = %v, want AgentReplace", tc.name, got)
		}
		if !strings.Contains(res.Plan.Describe(), "replace") {
			t.Errorf("%s: dry-run plan does not show the replacement:\n%s", tc.name, res.Plan.Describe())
		}
		if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
			t.Errorf("%s: dry-run changed the global state:\nbefore=%v\nafter=%v", tc.name, before, got)
		}
		data, err := os.ReadFile(researcherPath)
		if err != nil || string(data) != tc.before {
			t.Errorf("%s: dry-run touched the researcher file: err=%v", tc.name, err)
		}

		// The real install replaces it: an exact backup of the
		// original bytes and mode, the file's own model line
		// preserved, and the researcher composed as a primary agent.
		res, err = runInstall(t, kit, global, false, nil)
		if err != nil {
			t.Fatalf("%s: install: %v\n%s", tc.name, err, describeInstallErr(err))
		}
		plan := planFor(t, res, RoleResearcher)
		if plan.Action != AgentReplace {
			t.Fatalf("%s: researcher action = %v, want AgentReplace", tc.name, plan.Action)
		}
		if len(res.Replaced) != 1 || res.Replaced[0] != researcherPath {
			t.Fatalf("%s: Replaced = %v, want exactly the researcher path", tc.name, res.Replaced)
		}
		wantBackup := researcherPath + ".agentsync.backup." + fixtureStamp + ".1"
		if len(res.AgentBackupPaths) != 1 || res.AgentBackupPaths[0] != wantBackup {
			t.Fatalf("%s: AgentBackupPaths = %v, want [%s]", tc.name, res.AgentBackupPaths, wantBackup)
		}
		backup, err := os.ReadFile(wantBackup)
		if err != nil || string(backup) != tc.before {
			t.Errorf("%s: backup does not hold the exact original bytes: err=%v", tc.name, err)
		}
		bInfo, err := os.Lstat(wantBackup)
		if err != nil || bInfo.Mode().Perm() != 0o600 {
			t.Errorf("%s: backup mode = %v err=%v, want the original 0600", tc.name, bInfo, err)
		}
		data, err = os.ReadFile(researcherPath)
		if err != nil || string(data) != plan.Content {
			t.Fatalf("%s: replaced researcher does not hold the generated content: err=%v", tc.name, err)
		}
		if !strings.Contains(string(data), "model: "+tc.model) {
			t.Errorf("%s: replaced researcher does not keep the file's own model line", tc.name)
		}
		if strings.Contains(string(data), "model: provider/m-researcher") {
			t.Errorf("%s: replaced researcher took the run's model choice instead of the file's", tc.name)
		}
		if strings.Contains(string(data), "MARKER-OLD-") {
			t.Errorf("%s: replaced researcher still holds the old body", tc.name)
		}
		front, err := frontmatterBlock(string(data))
		if err != nil || !strings.Contains(front, "mode: "+ModePrimary) {
			t.Errorf("%s: replaced researcher is not mode %s: err=%v", tc.name, ModePrimary, err)
		}
		info, err := os.Lstat(researcherPath)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: replaced researcher mode = %v err=%v, want the preserved 0600", tc.name, info, err)
		}
		if hasString(res.Plan.Warnings, "former subagent researcher") {
			t.Errorf("%s: warnings = %v, a hand-written or hand-edited researcher must not emit the migration notice", tc.name, res.Plan.Warnings)
		}
		// The other six agents installed normally.
		for _, spec := range fixedRoles {
			if spec.id == RoleResearcher {
				continue
			}
			if _, err := os.Stat(filepath.Join(global, "agents", spec.id+".md")); err != nil {
				t.Errorf("%s: agent %s not installed: %v", tc.name, spec.id, err)
			}
		}
	}
}

// TestResearcherCurrentTemplateDifferentModelIsTrueNoOp pins the
// model-preservation policy for a researcher file holding this kit's
// current composition under a different model line.
// The run composes under the file's own model, so the file is
// byte-identical to the composition — a true no-op, no backup, no
// migration notice — and the run's explicit choice for new agents is
// never consulted for it.
func TestResearcherCurrentTemplateDifferentModelIsTrueNoOp(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	researcherPath := filepath.Join(global, "agents", RoleResearcher+".md")

	dry, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	current := planFor(t, dry, RoleResearcher).Content
	differentModel := strings.Replace(current, "model: provider/m-researcher", "model: provider2/m2-researcher", 1)
	writeFileT(t, researcherPath, differentModel, 0o600)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install over a current-template researcher with a different model: %v\n%s", err, describeInstallErr(err))
	}
	if plan := planFor(t, res, RoleResearcher); plan.Action != AgentNone {
		t.Fatalf("researcher action = %v, want AgentNone (composed under the file's own model)", plan.Action)
	}
	if hasString(res.Plan.Warnings, "former subagent researcher") {
		t.Errorf("warnings = %v, a current-template researcher must not emit the migration notice", res.Plan.Warnings)
	}
	if len(res.Replaced) != 0 || len(res.AgentBackupPaths) != 0 {
		t.Errorf("a byte-identical researcher was touched: replaced=%v agentBackups=%v", res.Replaced, res.AgentBackupPaths)
	}
	data, err := os.ReadFile(researcherPath)
	if err != nil || string(data) != differentModel {
		t.Errorf("the researcher file was rewritten: err=%v", err)
	}
	if !strings.Contains(string(data), "model: provider2/m2-researcher") {
		t.Error("the researcher file no longer holds its own model line")
	}
	info, err := os.Lstat(researcherPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("researcher mode = %v err=%v, want the untouched 0600", info, err)
	}
	// The other six agents are new and install normally under the
	// run's explicit choices.
	for _, spec := range fixedRoles {
		if spec.id == RoleResearcher {
			continue
		}
		if _, err := os.Stat(filepath.Join(global, "agents", spec.id+".md")); err != nil {
			t.Errorf("agent %s not installed: %v", spec.id, err)
		}
	}
}

// TestDryRunPlansResearcherMigrationWithoutWriting pins the dry-run
// side of the migration: the legacy file is recognized and planned as
// the standard replace with its migration warning, and nothing is
// written or backed up.
func TestDryRunPlansResearcherMigrationWithoutWriting(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	researcherPath := filepath.Join(global, "agents", RoleResearcher+".md")
	legacy := legacyResearcherFile(t, "provider/m-legacyresearcher")
	writeFileT(t, researcherPath, legacy, 0o640)
	before := allPaths(t, global)

	res, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run over a legacy researcher: %v\n%s", err, describeInstallErr(err))
	}
	if !res.DryRun {
		t.Error("result is not marked as dry-run")
	}
	if got := planFor(t, res, RoleResearcher).Action; got != AgentReplace {
		t.Errorf("researcher action = %v, want AgentReplace", got)
	}
	if !hasString(res.Plan.Warnings, "former subagent researcher") {
		t.Errorf("warnings = %v, want the migration notice", res.Plan.Warnings)
	}
	if !strings.Contains(res.Plan.Describe(), "replace") {
		t.Errorf("plan does not show the planned migration:\n%s", res.Plan.Describe())
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("dry-run changed the global state:\nbefore=%v\nafter=%v", before, got)
	}
	data, err := os.ReadFile(researcherPath)
	if err != nil || string(data) != legacy {
		t.Errorf("dry-run touched the legacy researcher: err=%v", err)
	}
}

// TestResearcherMigrationRollbackRestoresLegacyFile pins the rollback
// side of the migration: when a later write fails, the migrated
// researcher is restored to its exact legacy bytes and mode, and the
// backup is removed.
func TestResearcherMigrationRollbackRestoresLegacyFile(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	researcherPath := filepath.Join(global, "agents", RoleResearcher+".md")
	legacy := legacyResearcherFile(t, "provider/m-legacyresearcher")
	writeFileT(t, researcherPath, legacy, 0o640)
	before := allPaths(t, global)

	_, err := runInstall(t, kit, global, false, failedAt("skill:"+SkillContextTask))
	if err == nil {
		t.Fatal("injected skill failure: want error")
	}
	// Only the legacy researcher pre-existed — the migration's one
	// replacement; the other six agents were fresh creates of this
	// run, which the rollback removes as this run's own files. The
	// rollback therefore restored exactly the one replaced agent, the
	// legacy researcher, and removed its backup.
	if !strings.Contains(err.Error(), "rolled back") || !strings.Contains(err.Error(), "the replaced global agent file "+researcherPath+" was restored to its original content and the backup was removed") {
		t.Errorf("error does not summarize the researcher restore: %v", err)
	}
	researcherRel := filepath.ToSlash(filepath.Join("agents", RoleResearcher+".md"))
	if !strings.Contains(err.Error(), researcherRel) {
		t.Errorf("error does not name the restored researcher: %v", err)
	}
	data, err := os.ReadFile(researcherPath)
	if err != nil || string(data) != legacy {
		t.Errorf("migrated researcher was not restored to its legacy bytes: err=%v", err)
	}
	info, err := os.Lstat(researcherPath)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("restored researcher mode = %v err=%v, want 0640", info, err)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("rollback left paths behind:\nbefore=%v\nafter=%v", before, got)
	}
}

// TestResearcherMayReferenceGrantedSkills mirrors the builder variant:
// the researcher's closed skill set is exactly the three research
// skills, and referencing them in the kit is fine.
func TestResearcherMayReferenceGrantedSkills(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), map[string][]string{
		RoleResearcher: {SkillWebResearch, SkillDocsResearch, SkillPapersResearch},
	})
	global := t.TempDir()

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("researcher referencing its research skills: %v\n%s", err, describeInstallErr(err))
	}
	if res.Plan == nil || len(res.Plan.Agents) != len(fixedRoles) {
		t.Fatal("plan shape wrong after researcher variant")
	}
	researcher, err := os.ReadFile(filepath.Join(global, "agents", RoleResearcher+".md"))
	if err != nil {
		t.Fatal(err)
	}
	perms := decodePermissionList(t, string(researcher))
	if got := entriesForAction(perms, "skill"); !equalTriples(got, [][3]string{
		{"skill", "*", permDeny},
		{"skill", SkillWebResearch, permAllow},
		{"skill", SkillDocsResearch, permAllow},
		{"skill", SkillPapersResearch, permAllow},
	}) {
		t.Errorf("researcher skill rules = %v, want the three research skills granted after the base deny", got)
	}
	if got := entriesForAction(perms, "question"); !equalTriples(got, [][3]string{{"question", "*", permAllow}}) {
		t.Errorf("researcher question rules = %v, want a flat allow", got)
	}
	if got := entriesForAction(perms, "subagent"); !equalTriples(got, [][3]string{{"subagent", "*", permDeny}}) {
		t.Errorf("researcher subagent rules = %v, want a flat deny", got)
	}
}

func TestMixedChangedAndUnchangedAgentsReplaceOnlyChanged(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	// Pre-install exactly what this run would generate for every
	// agent, then change only ranger: a hand-written file (blanket
	// replace). The researcher instead keeps this kit's current
	// composition under a DIFFERENT model line — the run composes
	// under the file's own model, so that file is byte-identical to
	// the composition and stays a no-op even though the run chose a
	// different model for new agents.
	dry, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	generated := map[string]string{}
	for _, a := range dry.Plan.Agents {
		generated[a.ID] = a.Content
		writeFileT(t, filepath.Join(global, "agents", a.ID+".md"), a.Content, 0o600)
	}
	rangerPath := filepath.Join(global, "agents", RoleRanger+".md")
	researcherPath := filepath.Join(global, "agents", RoleResearcher+".md")
	originals := map[string]string{
		RoleRanger:     oldAgentFile(RoleRanger),
		RoleResearcher: strings.Replace(generated[RoleResearcher], "model: provider/m-researcher", "model: provider2/m2-researcher", 1),
	}
	writeFileT(t, rangerPath, originals[RoleRanger], 0o604)
	writeFileT(t, researcherPath, originals[RoleResearcher], 0o640)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install over a mixed agent state: %v\n%s", err, describeInstallErr(err))
	}
	byAction := map[string]AgentAction{}
	for _, a := range res.Plan.Agents {
		byAction[a.ID] = a.Action
	}
	for _, id := range []string{RoleMaestro, RoleDesigner, RoleBuilder, RoleScout, RoleResearcher, RoleValidator} {
		if byAction[id] != AgentNone {
			t.Errorf("identical agent %s action = %v, want AgentNone", id, byAction[id])
		}
	}
	if byAction[RoleRanger] != AgentReplace {
		t.Errorf("changed agent %s action = %v, want AgentReplace", RoleRanger, byAction[RoleRanger])
	}
	// Only the changed file was replaced, with its own backup; the
	// identical six stay untouched in bytes and mode.
	if len(res.Replaced) != 1 || res.Replaced[0] != rangerPath {
		t.Errorf("Replaced = %v, want exactly [%s]", res.Replaced, rangerPath)
	}
	if len(res.AgentBackupPaths) != 1 {
		t.Errorf("AgentBackupPaths = %v, want one", res.AgentBackupPaths)
	}
	untouched := map[string]struct {
		content string
		mode    os.FileMode
	}{
		RoleMaestro:    {generated[RoleMaestro], 0o600},
		RoleDesigner:   {generated[RoleDesigner], 0o600},
		RoleBuilder:    {generated[RoleBuilder], 0o600},
		RoleScout:      {generated[RoleScout], 0o600},
		RoleResearcher: {originals[RoleResearcher], 0o640},
		RoleValidator:  {generated[RoleValidator], 0o600},
	}
	for id, want := range untouched {
		path := filepath.Join(global, "agents", id+".md")
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want.content {
			t.Errorf("identical agent %s was rewritten: err=%v", id, err)
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm() != want.mode {
			t.Errorf("identical agent %s mode = %v err=%v, want the untouched %v", id, info, err, want.mode)
		}
	}
	// The researcher keeps its own model line even though the run
	// chose a different one for new agents.
	if data, err := os.ReadFile(researcherPath); err != nil || !strings.Contains(string(data), "model: provider2/m2-researcher") {
		t.Errorf("the researcher's own model line was not preserved: err=%v", err)
	}
	// The replaced ranger holds the generated content composed under
	// the ranger file's own model — the one field an install
	// preserves.
	data, err := os.ReadFile(rangerPath)
	if err != nil || !strings.Contains(string(data), "MARKER-ROLE-"+RoleRanger) || strings.Contains(string(data), "MARKER-OLD-"+RoleRanger) {
		t.Errorf("changed agent %s not replaced with the generated content: err=%v", RoleRanger, err)
	}
	if !strings.Contains(string(data), "model: provider/m-old-ranger") {
		t.Error("the replaced ranger does not keep its own file's model")
	}
	// The replaced ranger has its own backup holding its original.
	wantBackup := rangerPath + ".agentsync.backup." + fixtureStamp + ".1"
	backup, err := os.ReadFile(wantBackup)
	if err != nil || string(backup) != originals[RoleRanger] {
		t.Errorf("backup of %s does not hold the exact original bytes: err=%v", RoleRanger, err)
	}
	bInfo, err := os.Lstat(wantBackup)
	if err != nil || bInfo.Mode().Perm() != 0o604 {
		t.Errorf("backup of %s mode = %v err=%v, want the original 0604", RoleRanger, bInfo, err)
	}
}

// TestExistingAgentModelIsTheOnlyPreservedField pins the core
// model-preservation rule on a blanket-replace agent: a hand-edited
// maestro file keeps its own model line through the replacement,
// while every other field is freshly composed. The run's explicit
// choice for maestro is never consulted for the existing file.
func TestExistingAgentModelIsTheOnlyPreservedField(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")

	dry, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	current := maestroPlan(t, dry).Content
	seeded := strings.Replace(current, "model: provider/m-maestro", "model: provider/m-old-maestro", 1) + "a hand edit\n"
	writeFileT(t, agentPath, seeded, 0o600)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install over a hand-edited maestro: %v\n%s", err, describeInstallErr(err))
	}
	plan := maestroPlan(t, res)
	if plan.Action != AgentReplace {
		t.Fatalf("maestro action = %v, want AgentReplace", plan.Action)
	}
	if plan.Model != "provider/m-old-maestro" {
		t.Errorf("plan model = %q, want the file's own provider/m-old-maestro", plan.Model)
	}
	data, err := os.ReadFile(agentPath)
	if err != nil || string(data) != plan.Content {
		t.Fatalf("replaced maestro does not hold the composed content: err=%v", err)
	}
	// The replaced file keeps the file's own model and gains the
	// fresh role body; the run's choice never lands in it.
	if !strings.Contains(string(data), "model: provider/m-old-maestro") {
		t.Error("replaced maestro does not keep its own file's model")
	}
	if strings.Contains(string(data), "model: provider/m-maestro") {
		t.Error("replaced maestro took the run's model choice instead of the file's")
	}
	if strings.Contains(string(data), "a hand edit") {
		t.Error("replaced maestro still holds the hand edit")
	}
	if !strings.Contains(string(data), "MARKER-ROLE-"+RoleMaestro) {
		t.Error("replaced maestro does not hold the fresh role body")
	}
	// The backup holds the exact seeded bytes.
	wantBackup := agentPath + ".agentsync.backup." + fixtureStamp + ".1"
	backup, err := os.ReadFile(wantBackup)
	if err != nil || string(backup) != seeded {
		t.Errorf("backup does not hold the exact original bytes: err=%v", err)
	}
}

// TestNewAgentsRequireExplicitModelChoices covers the explicit-choice
// rule for exactly the agents a run creates fresh: a fresh install
// with no choices refuses once per fixed agent, an invalid choice
// refuses naming just that agent, an installed tree needs no choices
// at all (the non-interactive rerun), and one removed agent refuses
// for exactly its own missing choice.
func TestNewAgentsRequireExplicitModelChoices(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// Fresh root, no choices at all: every fixed agent is new, so
	// every one refuses.
	global := t.TempDir()
	_, err := Run(Options{KitRoot: kit, GlobalRoot: global, Models: nil, Now: fixedClock})
	if err == nil {
		t.Fatal("fresh install without model choices: want refusal")
	}
	refused := err.(*RefusedError)
	if len(refused.Reasons) != len(fixedRoles) {
		t.Errorf("refusal reasons = %d, want one per fixed agent:\n%s", len(refused.Reasons), describeInstallErr(err))
	}
	for _, spec := range fixedRoles {
		if !hasString(refused.Reasons, "agent "+spec.id+": a model choice is required") {
			t.Errorf("refusal does not require a choice for %s:\n%s", spec.id, describeInstallErr(err))
		}
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("refused install wrote: %v", got)
	}

	// One invalid choice: exactly that agent refuses.
	global = t.TempDir()
	models := validModels()
	models[RoleRanger] = "not-a-model-id"
	_, err = Run(Options{KitRoot: kit, GlobalRoot: global, Models: models, Now: fixedClock})
	if err == nil {
		t.Fatal("fresh install with an invalid model choice: want refusal")
	}
	refused = err.(*RefusedError)
	if len(refused.Reasons) != 1 || !hasString(refused.Reasons, "agent "+RoleRanger+": invalid model choice") {
		t.Errorf("refusal does not name exactly the invalid choice:\n%s", describeInstallErr(err))
	}

	// An installed tree needs no choices at all: a Run with NO
	// Models entries is a full no-op — what makes non-interactive
	// reruns safe.
	global = t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("first install: %v", err)
	}
	before := allPaths(t, global)
	res, err := Run(Options{KitRoot: kit, GlobalRoot: global, Models: nil, Now: fixedClock})
	if err != nil {
		t.Fatalf("rerun over installed agents with no Models entries: %v\n%s", err, describeInstallErr(err))
	}
	if len(res.Written) != 0 || len(res.Replaced) != 0 || len(res.AgentBackupPaths) != 0 || res.BackupPath != "" {
		t.Errorf("rerun with no choices was not a no-op: written=%v replaced=%v agentBackups=%v configBackup=%q",
			res.Written, res.Replaced, res.AgentBackupPaths, res.BackupPath)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("no-op rerun changed the global state:\nbefore=%v\nafter=%v", before, got)
	}

	// One agent removed: exactly that new agent refuses for its own
	// missing choice; the six existing ones never do.
	if err := os.Remove(filepath.Join(global, "agents", RoleScout+".md")); err != nil {
		t.Fatal(err)
	}
	_, err = Run(Options{KitRoot: kit, GlobalRoot: global, Models: nil, Now: fixedClock})
	if err == nil {
		t.Fatal("rerun with one new agent and no choice: want refusal")
	}
	refused = err.(*RefusedError)
	if len(refused.Reasons) != 1 || !hasString(refused.Reasons, "agent "+RoleScout+": a model choice is required") {
		t.Errorf("refusal does not name exactly the missing scout choice:\n%s", describeInstallErr(err))
	}
}

// TestExistingAgentWithoutValidModelRefusesFailClosed pins the
// fail-closed rule for blanket-replace agents too: an existing
// agents/<id>.md whose frontmatter cannot yield a valid model line —
// no frontmatter, frontmatter that does not parse, a missing model
// line, or an invalid one — refuses the run naming the file, rather
// than silently overwriting the existing agent's model with a choice
// of the run's own. Nothing is written and the file is untouched.
func TestExistingAgentWithoutValidModelRefusesFailClosed(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	cases := []struct {
		name    string
		content string
	}{
		{"no frontmatter", "Just a body, no frontmatter at all.\n"},
		{"frontmatter does not parse", "---\ndescription: [unclosed\n---\n\nBody.\n"},
		{"no model line", "---\ndescription: An old hand-written maestro.\nmode: primary\n---\n\nOld body MARKER-OLD-MAESTRO.\n"},
		{"invalid model line", "---\ndescription: An old hand-written maestro.\nmode: primary\nmodel: not-a-model-id\n---\n\nOld body MARKER-OLD-MAESTRO.\n"},
	}
	for _, tc := range cases {
		global := t.TempDir()
		agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
		writeFileT(t, agentPath, tc.content, 0o600)
		before := allPaths(t, global)

		_, err := runInstall(t, kit, global, false, nil)
		if err == nil {
			t.Fatalf("%s: want refusal", tc.name)
		}
		refused, ok := err.(*RefusedError)
		if !ok {
			t.Fatalf("%s: error type = %T, want *RefusedError:\n%s", tc.name, err, describeInstallErr(err))
		}
		if !hasString(refused.Reasons, agentPath) || !hasString(refused.Reasons, "refusing rather than silently overwriting an existing agent's model") {
			t.Errorf("%s: refusal does not fail closed on the model line:\n%s", tc.name, describeInstallErr(err))
		}
		if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
			t.Errorf("%s: refused install changed the global state:\nbefore=%v\nafter=%v", tc.name, before, got)
		}
		data, err := os.ReadFile(agentPath)
		if err != nil || string(data) != tc.content {
			t.Errorf("%s: the existing maestro file was touched: err=%v", tc.name, err)
		}
	}
}

func TestDryRunShowsMaestroReplacementAndWritesNothing(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeFileT(t, agentPath, oldMaestro, 0o600)
	before := allPaths(t, global)

	res, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run over a different maestro: %v", err)
	}
	if !res.DryRun {
		t.Error("result is not marked as dry-run")
	}
	if got := maestroPlan(t, res).Action; got != AgentReplace {
		t.Errorf("maestro action = %v, want AgentReplace", got)
	}
	desc := res.Plan.Describe()
	if !strings.Contains(desc, "replace") || !strings.Contains(desc, ".agentsync.backup.") {
		t.Errorf("dry-run does not show the replacement and backup:\n%s", desc)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("dry-run changed the global state:\nbefore=%v\nafter=%v", before, got)
	}
	data, err := os.ReadFile(agentPath)
	if err != nil || string(data) != oldMaestro {
		t.Errorf("dry-run touched the existing maestro: err=%v", err)
	}

	// A byte-identical existing maestro shows as a no-op instead.
	writeFileT(t, agentPath, maestroPlan(t, res).Content, 0o600)
	res, err = runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run over an identical maestro: %v", err)
	}
	if got := maestroPlan(t, res).Action; got != AgentNone {
		t.Errorf("identical maestro action = %v, want AgentNone", got)
	}
	desc = res.Plan.Describe()
	if !strings.Contains(desc, "no-op") || strings.Contains(desc, "replace:") {
		t.Errorf("dry-run does not distinguish the no-op from a replacement:\n%s", desc)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("dry-run changed the global state:\nbefore=%v\nafter=%v", before, got)
	}
}

func TestDryRunOverReplacedAgentsAndPreservedSkillWritesNothing(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	existing := map[string]string{}
	for _, spec := range fixedRoles {
		// Every fixed role — the researcher included — is planned as
		// the standard backup-first replace over a hand-written file.
		content := oldAgentFile(spec.id)
		existing[spec.id] = content
		writeFileT(t, filepath.Join(global, "agents", spec.id+".md"), content, 0o600)
	}
	writeFileT(t, filepath.Join(global, "skills", SkillContextTask, "SKILL.md"), "hand-written skill body MARKER-HAND-SKILL.\n", 0o600)
	before := allPaths(t, global)

	res, err := runInstall(t, kit, global, true, nil)
	if err != nil {
		t.Fatalf("dry-run over replaceable agents and a preserved skill: %v\n%s", err, describeInstallErr(err))
	}
	if !res.DryRun {
		t.Error("result is not marked as dry-run")
	}
	for _, a := range res.Plan.Agents {
		if a.Action != AgentReplace {
			t.Errorf("agent %s action = %v, want AgentReplace", a.ID, a.Action)
		}
	}
	for _, s := range res.Plan.Skills {
		if (s.ID == SkillContextTask) != s.Preserve {
			t.Errorf("skill %s Preserve = %v, want %v", s.ID, s.Preserve, s.ID == SkillContextTask)
		}
	}
	if !hasString(res.Plan.Warnings, "preserved untouched") {
		t.Errorf("warnings = %v, want the preserved-skill notice", res.Plan.Warnings)
	}
	desc := res.Plan.Describe()
	if !strings.Contains(desc, "replace") || !strings.Contains(desc, "preserve") {
		t.Errorf("plan does not show the replacements and the preserved skill:\n%s", desc)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("dry-run changed the global state:\nbefore=%v\nafter=%v", before, got)
	}
	for _, spec := range fixedRoles {
		data, err := os.ReadFile(filepath.Join(global, "agents", spec.id+".md"))
		if err != nil || string(data) != existing[spec.id] {
			t.Errorf("dry-run touched the existing agent %s: err=%v", spec.id, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(global, "skills", SkillContextTask, "SKILL.md"))
	if err != nil || string(data) != "hand-written skill body MARKER-HAND-SKILL.\n" {
		t.Errorf("dry-run touched the preserved skill: err=%v", err)
	}
}

func TestExistingAgentsAndSkillsUnsafeTypesRefused(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// A symbolic link at any of the seven agent targets refuses without
	// following it.
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleResearcher+".md")
	if err := os.MkdirAll(filepath.Dir(agentPath), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, agentPath); err != nil {
		t.Skip("symlinks unavailable")
	}
	before := allPaths(t, global)
	_, err := runInstall(t, kit, global, false, nil)
	if err == nil {
		t.Fatal("symlinked agent target: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("error type = %T, want *RefusedError: %s", err, describeInstallErr(err))
	}
	if !hasString(refused.Reasons, "symbolic link") || !hasString(refused.Reasons, agentPath) {
		t.Errorf("refusal does not name the symlinked agent: %v", refused.Reasons)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("refused symlink install changed state:\nbefore=%v\nafter=%v", before, got)
	}

	// A directory at any agent target refuses the same way.
	global2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(global2, "agents", RoleMaestro+".md"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = runInstall(t, kit, global2, false, nil)
	if err == nil {
		t.Fatal("directory at an agent target: want refusal")
	}
	reasons := strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, "not a regular file") {
		t.Errorf("refusal does not name the non-regular agent:\n%s", reasons)
	}

	// A symbolic link at a starter skill path refuses too.
	global3 := t.TempDir()
	skillPath := filepath.Join(global3, "skills", SkillGo)
	if err := os.MkdirAll(filepath.Dir(skillPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, skillPath); err != nil {
		t.Skip("symlinks unavailable")
	}
	_, err = runInstall(t, kit, global3, false, nil)
	if err == nil {
		t.Fatal("symlinked starter skill: want refusal")
	}
	reasons = strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, "symbolic link") || !strings.Contains(reasons, skillPath) {
		t.Errorf("refusal does not name the symlinked skill:\n%s", reasons)
	}

	// A regular file where a skill directory belongs refuses as an
	// ambiguous state.
	global4 := t.TempDir()
	writeFileT(t, filepath.Join(global4, "skills", SkillReact), "not a directory", 0o644)
	_, err = runInstall(t, kit, global4, false, nil)
	if err == nil {
		t.Fatal("regular file at a skill path: want refusal")
	}
	reasons = strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, "not a directory") {
		t.Errorf("refusal does not name the non-directory skill:\n%s", reasons)
	}
}

func TestLegacyV1StillRefusesWithReplaceableAgents(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	// Existing, different V2 agent files (maestro and ranger) would
	// be planned as backup-first replacements on their own, but a
	// legacy V1 agent/maestro.md keeps the whole run refused: nothing
	// is written, replaced, or backed up.
	maestroPath := filepath.Join(global, "agents", RoleMaestro+".md")
	rangerPath := filepath.Join(global, "agents", RoleRanger+".md")
	writeFileT(t, maestroPath, oldAgentFile(RoleMaestro), 0o600)
	writeFileT(t, rangerPath, oldAgentFile(RoleRanger), 0o644)
	writeFileT(t, filepath.Join(global, "agent", RoleMaestro+".md"), "---\n---\n", 0o644)
	before := allPaths(t, global)

	_, err := runInstall(t, kit, global, false, nil)
	if err == nil {
		t.Fatal("install with a legacy V1 collision: want refusal")
	}
	reasons := strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, "legacy OpenCode V1 global agent file already exists") {
		t.Errorf("refusal missing the legacy V1 conflict:\n%s", reasons)
	}
	if strings.Contains(reasons, maestroPath) || strings.Contains(reasons, rangerPath) {
		t.Errorf("refusal reports the replaceable V2 agents as conflicts:\n%s", reasons)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("refused install changed the global state:\nbefore=%v\nafter=%v", before, got)
	}
	data, err := os.ReadFile(maestroPath)
	if err != nil || string(data) != oldAgentFile(RoleMaestro) {
		t.Errorf("the existing different maestro was touched: err=%v", err)
	}
}

func TestConfigInlineMaestroIDStillRefuses(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeFileT(t, agentPath, oldMaestro, 0o644)
	writeFileT(t, filepath.Join(global, "opencode.json"), `{"agents": {"maestro": {"model": "m"}}}`, 0o644)
	before := allPaths(t, global)

	_, err := runInstall(t, kit, global, false, nil)
	if err == nil {
		t.Fatal("config-inline maestro ID: want refusal")
	}
	reasons := strings.Join(err.(*RefusedError).Reasons, "\n")
	if !strings.Contains(reasons, `already defines an agent with the same ID: "maestro"`) {
		t.Errorf("refusal missing the config-inline maestro conflict:\n%s", reasons)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("refused install changed the global state:\nbefore=%v\nafter=%v", before, got)
	}
	data, err := os.ReadFile(agentPath)
	if err != nil || string(data) != oldMaestro {
		t.Errorf("the existing different maestro was touched: err=%v", err)
	}
}

func TestMaestroDriftBeforeWriteFailsClosed(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeFileT(t, agentPath, oldMaestro, 0o600)

	// Simulate a concurrent edit between planning and writing: the
	// hook fires after the plan read the file but before the replace,
	// and the recheck must fail closed before any backup is taken.
	drifted := "---\ndescription: Edited meanwhile.\nmode: primary\n---\n\nEdited body.\n"
	hook := func(stage string) error {
		if stage == "agent:"+RoleMaestro {
			writeFileT(t, agentPath, drifted, 0o600)
		}
		return nil
	}
	_, err := runInstall(t, kit, global, false, hook)
	if err == nil {
		t.Fatal("concurrent edit between plan and write: want error")
	}
	if !strings.Contains(err.Error(), "changed since it was read") {
		t.Errorf("error does not fail closed on drift: %v", err)
	}
	// The drifted file is untouched, no backup was taken, and nothing
	// else was written. The explicit snapshot includes the pre-existing
	// agents directory, so a leftover backup or any partial write would
	// show up as an extra entry.
	data, err := os.ReadFile(agentPath)
	if err != nil || string(data) != drifted {
		t.Errorf("the drifted file was modified: err=%v", err)
	}
	want := []string{"agents", filepath.ToSlash(filepath.Join("agents", RoleMaestro+".md"))}
	if got := allPaths(t, global); !reflect.DeepEqual(got, want) {
		t.Errorf("drift failure left paths behind: want %v, got %v", want, got)
	}
}

func TestAgentsDirSwappedForSymlinkAfterPlanningFailsClosed(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeFileT(t, agentPath, oldMaestro, 0o600)

	// An outside tree the swapped symlink points at: a run that wrote
	// through the symlink would land here, and the test would see it.
	outside := t.TempDir()
	victim := filepath.Join(outside, RoleMaestro+".md")
	writeFileT(t, victim, "outside sentinel MARKER-OUTSIDE-VICTIM.\n", 0o644)

	// After planning read the real file, swap the agents directory for
	// a symlink to the outside tree; the replace must fail closed
	// before backing up or renaming anything.
	hook := func(stage string) error {
		if stage == "agent:"+RoleMaestro {
			if err := os.RemoveAll(filepath.Join(global, "agents")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(global, "agents")); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
		}
		return nil
	}
	_, err := runInstall(t, kit, global, false, hook)
	if err == nil {
		t.Fatal("agents dir swapped for a symlink after planning: want fail-closed error")
	}
	if !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("error does not fail closed on the symlinked agents dir: %v", err)
	}
	// The outside tree is untouched: no backup, no rewrite through the
	// symlink, and the sentinel still holds its own bytes.
	victimData, err := os.ReadFile(victim)
	if err != nil || !strings.Contains(string(victimData), "MARKER-OUTSIDE-VICTIM") {
		t.Errorf("the run wrote through the symlinked agents dir: err=%v", err)
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != RoleMaestro+".md" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the outside tree changed through the symlink: %v", names)
	}
	// Nothing of the run remains under the global root either: only
	// the sabotaged symlink this test itself created (WalkDir lists it
	// without following it).
	if got := allPaths(t, global); !reflect.DeepEqual(got, []string{"agents"}) {
		t.Errorf("the run wrote into the global root despite the sabotage: %v", got)
	}
}

func TestRollbackRestoresReplacedMaestro(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeFileT(t, agentPath, oldMaestro, 0o600)

	// Failure at a later skill write: the replaced maestro must be
	// restored byte- and mode-exactly, and the backup removed.
	_, err := runInstall(t, kit, global, false, failedAt("skill:"+SkillReact))
	if err == nil {
		t.Fatal("injected skill failure: want error")
	}
	if !strings.Contains(err.Error(), "was restored to its original content") {
		t.Errorf("error does not mention the maestro restore: %v", err)
	}
	data, err := os.ReadFile(agentPath)
	if err != nil || string(data) != oldMaestro {
		t.Errorf("replaced maestro was not restored: err=%v", err)
	}
	info, err := os.Lstat(agentPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("restored maestro mode = %v err=%v, want 0600", info, err)
	}
	// The explicit snapshot includes the pre-existing agents directory,
	// so a leftover maestro backup or any unrolled-back path shows.
	if got := allPaths(t, global); !reflect.DeepEqual(got, []string{
		"agents",
		filepath.ToSlash(filepath.Join("agents", RoleMaestro+".md")),
	}) {
		t.Errorf("rollback left paths behind: %v", got)
	}

	// Failure at final verification with a config replace in flight
	// too: both the maestro agent and the config restore, each with its
	// backup removed.
	configPath := filepath.Join(global, "opencode.json")
	writeFileT(t, configPath, `{"default_agent": "other", "keep": 1}`, 0o644)
	_, err = runInstall(t, kit, global, false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	if !strings.Contains(err.Error(), "agent") || !strings.Contains(err.Error(), "config") {
		t.Errorf("error does not describe both restores: %v", err)
	}
	data, err = os.ReadFile(agentPath)
	if err != nil || string(data) != oldMaestro {
		t.Errorf("maestro not restored after verify failure: err=%v", err)
	}
	info, err = os.Lstat(agentPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("restored maestro mode = %v err=%v, want 0600", info, err)
	}
	cfgData, err := os.ReadFile(configPath)
	if err != nil || !strings.Contains(string(cfgData), `"other"`) {
		t.Errorf("config not restored after verify failure: err=%v", err)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(got, []string{
		"agents",
		filepath.ToSlash(filepath.Join("agents", RoleMaestro+".md")),
		"opencode.json",
	}) {
		t.Errorf("rollback left paths behind: %v", got)
	}
}

func TestRollbackRestoresAllReplacedAgentsOnLaterFailure(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	// Seven different pre-existing agent files, each with its own body
	// and mode. The researcher holds the kit's frozen former
	// composition — under the blanket replace policy just another
	// different, valid-model file — so the rollback also proves a
	// legacy-composition researcher restores to its exact bytes.
	originals := map[string]string{}
	modes := map[string]os.FileMode{
		RoleMaestro:    0o600,
		RoleRanger:     0o644,
		RoleDesigner:   0o604,
		RoleBuilder:    0o640,
		RoleResearcher: 0o664,
		RoleScout:      0o666,
		RoleValidator:  0o646,
	}
	for _, spec := range fixedRoles {
		content := oldAgentFile(spec.id)
		if spec.id == RoleResearcher {
			content = legacyResearcherFile(t, "provider/m-legacyresearcher")
		}
		originals[spec.id] = content
		writeFileT(t, filepath.Join(global, "agents", spec.id+".md"), content, modes[spec.id])
	}

	// Fail at the first skill write: all seven agents were replaced by
	// then, so the rollback must restore every one of them and remove
	// every backup.
	_, err := runInstall(t, kit, global, false, failedAt("skill:"+SkillContextTask))
	if err == nil {
		t.Fatal("injected skill failure: want error")
	}
	if !strings.Contains(err.Error(), "rolled back") || !strings.Contains(err.Error(), "7 replaced global agent files") {
		t.Errorf("error does not summarize the seven restores: %v", err)
	}
	for _, spec := range fixedRoles {
		path := filepath.Join(global, "agents", spec.id+".md")
		data, err := os.ReadFile(path)
		if err != nil || string(data) != originals[spec.id] {
			t.Errorf("replaced agent %s was not restored: err=%v", spec.id, err)
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm() != modes[spec.id] {
			t.Errorf("restored agent %s mode = %v err=%v, want %v", spec.id, info, err, modes[spec.id])
		}
	}
	want := []string{"agents"}
	for _, spec := range fixedRoles {
		want = append(want, filepath.ToSlash(filepath.Join("agents", spec.id+".md")))
	}
	sort.Strings(want)
	if got := allPaths(t, global); !reflect.DeepEqual(got, want) {
		t.Errorf("rollback left paths behind: want %v, got %v", want, got)
	}

	// A failure partway through the agents restores only the ones
	// already replaced; the rest were never touched.
	global2 := t.TempDir()
	originals2 := map[string]string{}
	for _, spec := range fixedRoles {
		content := oldAgentFile(spec.id)
		if spec.id == RoleResearcher {
			content = legacyResearcherFile(t, "provider/m-legacyresearcher")
		}
		originals2[spec.id] = content
		writeFileT(t, filepath.Join(global2, "agents", spec.id+".md"), content, 0o600)
	}
	_, err = runInstall(t, kit, global2, false, failedAt("agent:"+RoleDesigner))
	if err == nil {
		t.Fatal("injected mid-agent failure: want error")
	}
	// maestro and ranger were replaced and restored; designer,
	// builder, researcher, scout, and validator were never written at
	// all.
	if !strings.Contains(err.Error(), "2 replaced global agent files") {
		t.Errorf("error does not summarize the two restores: %v", err)
	}
	maestroRel := filepath.ToSlash(filepath.Join("agents", RoleMaestro+".md"))
	rangerRel := filepath.ToSlash(filepath.Join("agents", RoleRanger+".md"))
	if !strings.Contains(err.Error(), maestroRel) || !strings.Contains(err.Error(), rangerRel) {
		t.Errorf("error does not name both restored agent files: %v", err)
	}
	for _, spec := range fixedRoles {
		path := filepath.Join(global2, "agents", spec.id+".md")
		data, err := os.ReadFile(path)
		if err != nil || string(data) != originals2[spec.id] {
			t.Errorf("agent %s not back to its original after rollback: err=%v", spec.id, err)
		}
	}
	want2 := []string{"agents"}
	for _, spec := range fixedRoles {
		want2 = append(want2, filepath.ToSlash(filepath.Join("agents", spec.id+".md")))
	}
	sort.Strings(want2)
	if got := allPaths(t, global2); !reflect.DeepEqual(got, want2) {
		t.Errorf("mid-agent rollback left paths behind: want %v, got %v", want2, got)
	}
}

func TestRollbackFailedRestoreOfOneAgentKeepsItsBackupOnly(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	maestroPath := filepath.Join(global, "agents", RoleMaestro+".md")
	rangerPath := filepath.Join(global, "agents", RoleRanger+".md")
	writeFileT(t, maestroPath, oldAgentFile(RoleMaestro), 0o600)
	writeFileT(t, rangerPath, oldAgentFile(RoleRanger), 0o600)

	// Sabotage: after both replacements, block only the ranger
	// restore by turning its path into a directory; a rename onto a
	// directory fails, so the rollback restores maestro (and removes
	// its backup) but must keep and name the ranger backup.
	hook := func(stage string) error {
		if stage == "verify" {
			if err := os.Remove(rangerPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(rangerPath, 0o755); err != nil {
				t.Fatal(err)
			}
			return fmt.Errorf("injected failure at %s", stage)
		}
		return nil
	}
	_, err := runInstall(t, kit, global, false, hook)
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	// The error names the unrestorable ranger and its preserved
	// backup; maestro restored cleanly, so its backup is gone.
	if !strings.Contains(err.Error(), "rollback incomplete") {
		t.Errorf("error does not report the incomplete rollback: %v", err)
	}
	wantRangerBackup := rangerPath + ".agentsync.backup." + fixtureStamp + ".1"
	if !strings.Contains(err.Error(), wantRangerBackup) {
		t.Errorf("error does not name the preserved ranger backup %s: %v", wantRangerBackup, err)
	}
	if !strings.Contains(err.Error(), "backup kept") {
		t.Errorf("error does not explain the backup was kept: %v", err)
	}
	backup, err := os.ReadFile(wantRangerBackup)
	if err != nil || string(backup) != oldAgentFile(RoleRanger) {
		t.Errorf("the ranger backup holding the original was lost: err=%v", err)
	}
	maestroBackup := maestroPath + ".agentsync.backup." + fixtureStamp + ".1"
	if _, err := os.Lstat(maestroBackup); !os.IsNotExist(err) {
		t.Errorf("the maestro backup survived its successful restore: err=%v", err)
	}
	data, err := os.ReadFile(maestroPath)
	if err != nil || string(data) != oldAgentFile(RoleMaestro) {
		t.Errorf("maestro was not restored: err=%v", err)
	}
	info, err := os.Lstat(maestroPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("restored maestro mode = %v err=%v, want 0600", info, err)
	}
	// The created agents and skills still rolled back.
	for _, spec := range fixedRoles {
		if spec.id == RoleMaestro || spec.id == RoleRanger {
			continue
		}
		if _, err := os.Lstat(filepath.Join(global, "agents", spec.id+".md")); !os.IsNotExist(err) {
			t.Errorf("agent %s was not rolled back", spec.id)
		}
	}
}

func TestRollbackFailedMaestroRestorePreservesBackup(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeFileT(t, agentPath, oldMaestro, 0o600)

	// Sabotage: after the replace, block the restore by turning the
	// maestro path into a directory; a rename onto a directory fails,
	// so the rollback cannot restore the file and must keep the backup.
	hook := func(stage string) error {
		if stage == "verify" {
			if err := os.Remove(agentPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(agentPath, 0o755); err != nil {
				t.Fatal(err)
			}
			return fmt.Errorf("injected failure at %s", stage)
		}
		return nil
	}
	_, err := runInstall(t, kit, global, false, hook)
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	// The error names both the unrestorable file and the preserved
	// backup — a failed restore never deletes the backup.
	wantBackup := agentPath + ".agentsync.backup." + fixtureStamp + ".1"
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
	if err != nil || string(backup) != oldMaestro {
		t.Errorf("the backup holding the original was lost: err=%v", err)
	}
	// The other agents and skills still rolled back.
	for _, spec := range fixedRoles {
		if spec.id == RoleMaestro {
			continue
		}
		if _, err := os.Lstat(filepath.Join(global, "agents", spec.id+".md")); !os.IsNotExist(err) {
			t.Errorf("agent %s was not rolled back", spec.id)
		}
	}
}

func TestBothAgentAndConfigBackupsKeptDistinct(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	configPath := filepath.Join(global, "opencode.json")
	writeFileT(t, agentPath, oldMaestro, 0o600)
	writeFileT(t, configPath, `{"default_agent": "other"}`, 0o600)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install with both replacements: %v", err)
	}
	if len(res.AgentBackupPaths) != 1 || res.AgentBackupPaths[0] == "" || res.BackupPath == "" {
		t.Fatalf("backups = %v / %q, want both kept", res.AgentBackupPaths, res.BackupPath)
	}
	if res.AgentBackupPaths[0] == res.BackupPath {
		t.Errorf("agent and config backups are not distinct: %q", res.AgentBackupPaths[0])
	}
	for _, path := range append(res.AgentBackupPaths, res.BackupPath) {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("backup %s missing: %v", path, err)
		}
	}
	// The installed state is consistent: maestro rewritten with its
	// generated body, config default_agent set to maestro.
	data, err := os.ReadFile(agentPath)
	if err != nil || !strings.Contains(string(data), "MARKER-ROLE-maestro") {
		t.Errorf("maestro not rewritten: err=%v", err)
	}
	cfg, err := os.ReadFile(configPath)
	if err != nil || !strings.Contains(string(cfg), RoleMaestro) {
		t.Errorf("config default_agent not set: err=%v", err)
	}
}

func TestUnknownRoleGrantRefused(t *testing.T) {
	// designer granting a real kit skill the installer never maps for it
	// (react is a stack skill, not the design-system skill) must fail
	// loudly, not be silently dropped or granted.
	kit := writeKitFixture(t, t.TempDir(), map[string][]string{RoleDesigner: {SkillReact}})
	global := t.TempDir()

	_, err := runInstall(t, kit, global, false, nil)
	if err == nil {
		t.Fatal("designer granting react: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("designer granting react: want refusal, got %s", describeInstallErr(err))
	}
	if !hasString(refused.Reasons, `role grants skill "react"`) || !hasString(refused.Reasons, RoleDesigner) {
		t.Errorf("refusal does not identify the unknown grant: %v", refused.Reasons)
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("refused install still wrote: %v", got)
	}

	// A skill entirely outside the starter set fails the same way.
	kit2 := writeKitFixture(t, t.TempDir(), map[string][]string{RoleMaestro: {SkillContextTask, "extra"}})
	writeExtraSkill(t, kit2)
	_, err = runInstall(t, kit2, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("unknown skill grant: want refusal naming extra")
	}
	refused, ok = err.(*RefusedError)
	if !ok {
		t.Fatalf("unknown skill grant: want refusal naming extra, got %s", describeInstallErr(err))
	}
	if !hasString(refused.Reasons, `"extra"`) {
		t.Errorf("unknown skill grant: refusal does not name extra: %v", refused.Reasons)
	}

	// The researcher's closed skill set: granting a stack skill the
	// installer never maps for it fails the same way.
	kit3 := writeKitFixture(t, t.TempDir(), map[string][]string{RoleResearcher: {SkillGo}})
	_, err = runInstall(t, kit3, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("researcher granting go: want refusal")
	}
	refused, ok = err.(*RefusedError)
	if !ok {
		t.Fatalf("researcher granting go: want refusal, got %s", describeInstallErr(err))
	}
	if !hasString(refused.Reasons, `role grants skill "go"`) || !hasString(refused.Reasons, RoleResearcher) {
		t.Errorf("refusal does not identify the researcher's unknown grant: %v", refused.Reasons)
	}
}

func TestBuilderMayReferenceGrantedSkills(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), map[string][]string{
		RoleBuilder: {SkillReact, SkillPython, SkillGo, SkillNoAISlop},
	})
	global := t.TempDir()

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("builder referencing react, python, go, no-ai-slop: %v", err)
	}
	builder, err := os.ReadFile(filepath.Join(global, "agents", RoleBuilder+".md"))
	if err != nil {
		t.Fatal(err)
	}
	perms := decodePermissionList(t, string(builder))
	if got := entriesForAction(perms, "skill"); !equalTriples(got, [][3]string{
		{"skill", "*", permDeny},
		{"skill", SkillReact, permAllow},
		{"skill", SkillPython, permAllow},
		{"skill", SkillGo, permAllow},
		{"skill", SkillNoAISlop, permAllow},
	}) {
		t.Errorf("builder skill rules = %v, want react, python, go, and no-ai-slop granted after the base deny", got)
	}
	if res.Plan == nil || len(res.Plan.Agents) != len(fixedRoles) {
		t.Error("plan shape wrong after builder variant")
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

func TestExistingSkillsPreservedAndMissingSkillsCreated(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	// Two starter skills already exist as real, hand-written
	// directories — with contents the kit never ships, so any read,
	// comparison, or overwrite would show; the other seven are missing.
	handContext := "---\nname: context-task\ndescription: A hand-written skill the installer must never read or compare.\n---\n\nHand-written MARKER-HAND-CONTEXT.\n"
	writeFileT(t, filepath.Join(global, "skills", SkillContextTask, "SKILL.md"), handContext, 0o600)
	handGo := "not even valid frontmatter MARKER-HAND-GO.\n"
	writeFileT(t, filepath.Join(global, "skills", SkillGo, "SKILL.md"), handGo, 0o640)
	writeFileT(t, filepath.Join(global, "skills", SkillGo, "extra.md"), "a hand file the kit does not ship", 0o644)

	var stages []string
	hook := func(stage string) error {
		stages = append(stages, stage)
		return nil
	}
	res, err := runInstall(t, kit, global, false, hook)
	if err != nil {
		t.Fatalf("install with mixed present/missing skills: %v\n%s", err, describeInstallErr(err))
	}
	// The existing skills are preserved byte- and mode-exactly: the
	// installer never reads, compares, or overwrites their contents,
	// valid or not.
	for _, tc := range []struct {
		path, want string
		mode       os.FileMode
	}{
		{filepath.Join(global, "skills", SkillContextTask, "SKILL.md"), handContext, 0o600},
		{filepath.Join(global, "skills", SkillGo, "SKILL.md"), handGo, 0o640},
	} {
		data, err := os.ReadFile(tc.path)
		if err != nil || string(data) != tc.want {
			t.Errorf("existing skill was overwritten: %s err=%v", tc.path, err)
		}
		info, err := os.Lstat(tc.path)
		if err != nil || info.Mode().Perm() != tc.mode {
			t.Errorf("existing skill mode changed: %s = %v err=%v", tc.path, info, err)
		}
		if hasString(res.Written, tc.path) {
			t.Errorf("preserved skill is listed in Written: %s", tc.path)
		}
	}
	extra, err := os.ReadFile(filepath.Join(global, "skills", SkillGo, "extra.md"))
	if err != nil || string(extra) != "a hand file the kit does not ship" {
		t.Errorf("a file the kit does not ship was touched inside a preserved skill: err=%v", err)
	}
	// The missing skills were created from the kit.
	for _, id := range []string{SkillReact, SkillPython} {
		data, err := os.ReadFile(filepath.Join(global, "skills", id, "SKILL.md"))
		if err != nil || !strings.Contains(string(data), "MARKER-SKILL-"+id) {
			t.Errorf("missing skill %s not created: err=%v", id, err)
		}
	}
	// Preserved skills fire no stage at all; created ones do.
	for _, id := range []string{SkillContextTask, SkillGo} {
		if hasString(stages, "skill:"+id) {
			t.Errorf("preserved skill %s fired a write stage", id)
		}
	}
	for _, id := range []string{SkillReact, SkillPython} {
		if !hasString(stages, "skill:"+id) {
			t.Errorf("created skill %s never fired a write stage", id)
		}
	}
	// The plan and warnings say so for each preserved skill.
	for _, s := range res.Plan.Skills {
		wantPreserve := s.ID == SkillContextTask || s.ID == SkillGo
		if s.Preserve != wantPreserve {
			t.Errorf("skill %s Preserve = %v, want %v", s.ID, s.Preserve, wantPreserve)
		}
	}
	desc := res.Plan.Describe()
	if strings.Count(desc, "preserve:") != 2 {
		t.Errorf("plan does not mark both preserved skills:\n%s", desc)
	}
	if !hasString(res.Plan.Warnings, SkillContextTask) || !hasString(res.Plan.Warnings, SkillGo) {
		t.Errorf("warnings = %v, want a preserved-skill notice for each", res.Plan.Warnings)
	}
}

// TestProjectDocsCopiedWithoutAnyRoleGrant pins the user-supplied
// project-docs starter skill's contract: the user-supplied
// project-docs skill is copied into the global skills directory and
// included in the plan like any starter
// skill, but no role grants it at runtime — no fixed role spec maps it,
// no plan row grants it, no installed agent file allows it — and a kit
// role that references it fails the install loudly instead of being
// silently granted.
func TestProjectDocsCopiedWithoutAnyRoleGrant(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install: %v\n%s", err, describeInstallErr(err))
	}

	// The plan includes project-docs as a starter skill row,
	// a plain create on a fresh install.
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
	if skillPlan.Preserve {
		t.Error("project-docs is planned as preserved on a fresh install")
	}
	if skillPlan.Target != filepath.Join(global, "skills", SkillProjectDocs) {
		t.Errorf("project-docs target = %q, want %q", skillPlan.Target, filepath.Join(global, "skills", SkillProjectDocs))
	}
	if !strings.Contains(res.Plan.Describe(), filepath.ToSlash(filepath.Join("skills", SkillProjectDocs))) {
		t.Errorf("plan does not show project-docs:\n%s", res.Plan.Describe())
	}

	// The kit's skill bytes land in the global skills directory.
	data, err := os.ReadFile(filepath.Join(global, "skills", SkillProjectDocs, "SKILL.md"))
	if err != nil {
		t.Fatalf("project-docs not copied: %v", err)
	}
	if !strings.Contains(string(data), "MARKER-SKILL-"+SkillProjectDocs) {
		t.Errorf("project-docs copied content mismatch:\n%s", data)
	}

	// No runtime grant: the closed role mapping, the plan rows, and
	// every installed agent file all leave project-docs ungranted.
	for _, spec := range fixedRoles {
		if contains(spec.grantedSkills, SkillProjectDocs) {
			t.Errorf("fixed role %s grants project-docs", spec.id)
		}
		if contains(spec.allowedRoleSkills, SkillProjectDocs) {
			t.Errorf("fixed role %s allows project-docs in its frontmatter", spec.id)
		}
	}
	for _, a := range res.Plan.Agents {
		if contains(a.GrantedSkills, SkillProjectDocs) {
			t.Errorf("plan agent %s grants project-docs", a.ID)
		}
		agent, err := os.ReadFile(filepath.Join(global, "agents", a.ID+".md"))
		if err != nil {
			t.Fatalf("agent %s: %v", a.ID, err)
		}
		for _, entry := range decodePermissionList(t, string(agent)) {
			if entry[0] == "skill" && entry[1] == SkillProjectDocs {
				t.Errorf("agent %s carries a skill entry for project-docs: %v", a.ID, entry)
			}
		}
	}

	// A kit role that references project-docs fails the install
	// loudly: the closed mapping refuses instead of granting it.
	kit2 := writeKitFixture(t, t.TempDir(), map[string][]string{
		RoleBuilder: {SkillReact, SkillPython, SkillGo, SkillProjectDocs},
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

// TestNoAISlopCopiedGrantedOnlyToBuilder pins the upstream writing
// skill's contract: the upstream no-ai-slop writing skill is copied
// into the global skills directory and included in the plan like any starter
// skill — SKILL.md plus its auxiliary eval.md and LICENSE bytes — and
// granted at runtime to the builder alone: the one fixed role that
// maps it, in its skill allowlist beside the stack skills, for the
// writing tasks a task spec may name. Every other fixed role, plan
// row, and installed agent file leaves it ungranted, and a kit role
// other than the builder that references it fails the install loudly
// instead of being silently granted. A pre-existing global no-ai-slop
// directory gets the same safe existing-skill behavior as any starter
// skill — preserved untouched, never read, compared, or overwritten.
func TestNoAISlopCopiedGrantedOnlyToBuilder(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	// The real skill ships an eval.md its SKILL.md workflow points back
	// to, plus a LICENSE; the fixture writes small distinct stand-in
	// bytes for both so the copy is pinned verbatim, modes included.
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
		t.Fatalf("install: %v\n%s", err, describeInstallErr(err))
	}

	// The plan includes no-ai-slop as a starter skill row, a
	// plain create on a fresh install, listing SKILL.md plus both
	// auxiliary files with their modes.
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
	if skillPlan.Preserve {
		t.Error("no-ai-slop is planned as preserved on a fresh install")
	}
	if skillPlan.Target != filepath.Join(global, "skills", SkillNoAISlop) {
		t.Errorf("no-ai-slop target = %q, want %q", skillPlan.Target, filepath.Join(global, "skills", SkillNoAISlop))
	}
	gotModes := map[string]os.FileMode{}
	for _, f := range skillPlan.Files {
		gotModes[f.Rel] = f.Mode
	}
	if mode, ok := gotModes["SKILL.md"]; !ok || mode != 0o644 {
		t.Errorf("no-ai-slop plan row is missing SKILL.md at 0644 (have %v)", gotModes)
	}
	for _, f := range auxFiles {
		if mode, ok := gotModes[f.rel]; !ok || mode != f.mode {
			t.Errorf("no-ai-slop plan row is missing %q at mode %v (have %v)", f.rel, f.mode, gotModes)
		}
	}
	if len(gotModes) != 1+len(auxFiles) {
		t.Errorf("no-ai-slop plan row lists %d files, want %d (SKILL.md plus the auxiliary files)", len(gotModes), 1+len(auxFiles))
	}
	if !strings.Contains(res.Plan.Describe(), filepath.ToSlash(filepath.Join("skills", SkillNoAISlop))) {
		t.Errorf("plan does not show no-ai-slop:\n%s", res.Plan.Describe())
	}

	// The skill's bytes land in the global skills directory verbatim:
	// the fixture's SKILL.md plus both auxiliary files, byte- and
	// mode-exactly, each reported among the run's written paths.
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
		if !hasString(res.Written, path) {
			t.Errorf("auxiliary file %s is not listed in Written", f.rel)
		}
	}

	// The builder alone grants it at runtime: the fixed mapping grants
	// no-ai-slop to the builder and to no other role, the plan rows
	// match, and every installed agent file matches — the builder's
	// permission list carries its allow entry, every other agent's
	// carries none.
	for _, spec := range fixedRoles {
		if spec.id == RoleBuilder {
			if !contains(spec.grantedSkills, SkillNoAISlop) || !contains(spec.allowedRoleSkills, SkillNoAISlop) {
				t.Errorf("builder does not grant/allow no-ai-slop: %+v", spec)
			}
			continue
		}
		if contains(spec.grantedSkills, SkillNoAISlop) {
			t.Errorf("fixed role %s grants no-ai-slop", spec.id)
		}
		if contains(spec.allowedRoleSkills, SkillNoAISlop) {
			t.Errorf("fixed role %s allows no-ai-slop in its frontmatter", spec.id)
		}
	}
	for _, a := range res.Plan.Agents {
		agent, err := os.ReadFile(filepath.Join(global, "agents", a.ID+".md"))
		if err != nil {
			t.Fatalf("agent %s: %v", a.ID, err)
		}
		entries := entriesForAction(decodePermissionList(t, string(agent)), "skill")
		if a.ID == RoleBuilder {
			if !contains(a.GrantedSkills, SkillNoAISlop) {
				t.Errorf("plan agent builder does not grant no-ai-slop: %v", a.GrantedSkills)
			}
			var allowed bool
			for _, entry := range entries {
				if entry == [3]string{"skill", SkillNoAISlop, permAllow} {
					allowed = true
				}
			}
			if !allowed {
				t.Errorf("builder agent file carries no allow entry for no-ai-slop: %v", entries)
			}
			continue
		}
		if contains(a.GrantedSkills, SkillNoAISlop) {
			t.Errorf("plan agent %s grants no-ai-slop", a.ID)
		}
		for _, entry := range entries {
			if entry[0] == "skill" && entry[1] == SkillNoAISlop {
				t.Errorf("agent %s carries a skill entry for no-ai-slop: %v", a.ID, entry)
			}
		}
	}

	// A pre-existing global no-ai-slop directory gets the safe
	// existing-skill behavior: preserved untouched, never read,
	// compared, or overwritten, while the other starter skills still
	// install.
	global2 := t.TempDir()
	hand := "hand-written no-ai-slop MARKER-HAND-NOAI.\n"
	writeFileT(t, filepath.Join(global2, "skills", SkillNoAISlop, "SKILL.md"), hand, 0o600)
	writeFileT(t, filepath.Join(global2, "skills", SkillNoAISlop, "extra.md"), "a hand file the kit does not ship", 0o644)
	var stages []string
	res2, err := runInstall(t, kit, global2, false, func(stage string) error {
		stages = append(stages, stage)
		return nil
	})
	if err != nil {
		t.Fatalf("install over an existing no-ai-slop: %v\n%s", err, describeInstallErr(err))
	}
	var preservePlan *SkillPlan
	for _, s := range res2.Plan.Skills {
		if s.ID == SkillNoAISlop {
			preservePlan = s
		}
	}
	if preservePlan == nil || !preservePlan.Preserve {
		t.Errorf("an existing no-ai-slop directory is not planned as preserved: %+v", preservePlan)
	}
	handData, err := os.ReadFile(filepath.Join(global2, "skills", SkillNoAISlop, "SKILL.md"))
	if err != nil || string(handData) != hand {
		t.Errorf("existing no-ai-slop was overwritten: err=%v", err)
	}
	if info, err := os.Lstat(filepath.Join(global2, "skills", SkillNoAISlop, "SKILL.md")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("existing no-ai-slop mode changed: err=%v", err)
	}
	if extra, err := os.ReadFile(filepath.Join(global2, "skills", SkillNoAISlop, "extra.md")); err != nil || string(extra) != "a hand file the kit does not ship" {
		t.Errorf("a file the kit does not ship was touched inside the preserved no-ai-slop: err=%v", err)
	}
	if hasString(res2.Written, filepath.Join(global2, "skills", SkillNoAISlop, "SKILL.md")) {
		t.Error("the preserved no-ai-slop is listed in Written")
	}
	if hasString(stages, "skill:"+SkillNoAISlop) {
		t.Error("the preserved no-ai-slop fired a write stage")
	}
	if got := strings.Count(res2.Plan.Describe(), "preserve:"); got != 1 {
		t.Errorf("plan marks %d preserved skills, want exactly no-ai-slop:\n%s", got, res2.Plan.Describe())
	}
	if !hasString(res2.Plan.Warnings, SkillNoAISlop) || !hasString(res2.Plan.Warnings, "preserved untouched") {
		t.Errorf("warnings = %v, want the preserved-skill notice for no-ai-slop", res2.Plan.Warnings)
	}
	for _, id := range starterSkills {
		if id == SkillNoAISlop {
			continue
		}
		if _, err := os.Stat(filepath.Join(global2, "skills", id, "SKILL.md")); err != nil {
			t.Errorf("skill %s not installed beside the preserved no-ai-slop: %v", id, err)
		}
	}

	// A kit builder role that references no-ai-slop installs cleanly —
	// the reference now matches the builder's own grant — while any
	// other role that references it fails the install loudly: the
	// closed mapping refuses instead of granting it outside the
	// builder.
	kit2 := writeKitFixture(t, t.TempDir(), map[string][]string{
		RoleBuilder: {SkillReact, SkillPython, SkillGo, SkillNoAISlop},
	})
	global3 := t.TempDir()
	res3, err := runInstall(t, kit2, global3, false, nil)
	if err != nil {
		t.Fatalf("builder referencing react, python, go, no-ai-slop: %v", err)
	}
	builder3, err := os.ReadFile(filepath.Join(global3, "agents", RoleBuilder+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if got := entriesForAction(decodePermissionList(t, string(builder3)), "skill"); !equalTriples(got, [][3]string{
		{"skill", "*", permDeny},
		{"skill", SkillReact, permAllow},
		{"skill", SkillPython, permAllow},
		{"skill", SkillGo, permAllow},
		{"skill", SkillNoAISlop, permAllow},
	}) {
		t.Errorf("builder skill rules = %v, want react, python, go, and no-ai-slop granted after the base deny", got)
	}
	if res3.Plan == nil || len(res3.Plan.Agents) != len(fixedRoles) {
		t.Error("plan shape wrong after the builder no-ai-slop variant")
	}
	kit3 := writeKitFixture(t, t.TempDir(), map[string][]string{
		RoleScout: {SkillNoAISlop},
	})
	_, err = runInstall(t, kit3, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("scout referencing no-ai-slop: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("scout referencing no-ai-slop: want refusal, got %s", describeInstallErr(err))
	}
	if !hasString(refused.Reasons, `role grants skill "no-ai-slop"`) || !hasString(refused.Reasons, RoleScout) {
		t.Errorf("refusal does not identify the no-ai-slop reference: %v", refused.Reasons)
	}
}

// TestProjectDocsNestedReferencesCopied pins the nested-directory
// integration: a user-supplied starter skill that ships real nested
// reference directories enumerates and copies every nested file —
// preserving bytes, modes, and slash-separated relative paths — instead
// of refusing the directory entries, and a later injected failure rolls
// the whole nested tree back cleanly.
func TestProjectDocsNestedReferencesCopied(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	writeNestedProjectDocs(t, kit)
	global := t.TempDir()

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install over a nested project-docs skill: %v\n%s", err, describeInstallErr(err))
	}

	// The plan enumerated the nested files relative to the skill
	// directory, with each source file's mode.
	var plan *SkillPlan
	for _, s := range res.Plan.Skills {
		if s.ID == SkillProjectDocs {
			plan = s
		}
	}
	if plan == nil {
		t.Fatal("no project-docs row in the plan")
	}
	gotModes := map[string]os.FileMode{}
	for _, f := range plan.Files {
		gotModes[f.Rel] = f.Mode
	}
	for _, want := range []struct {
		rel  string
		mode os.FileMode
	}{
		{"SKILL.md", 0o644},
		{"references/glossary.md", 0o644},
		{"references/architecture.md", 0o600},
		{"references/agents/roles.md", 0o640},
	} {
		mode, ok := gotModes[want.rel]
		if !ok {
			t.Errorf("plan files lack %q (have %v)", want.rel, gotModes)
			continue
		}
		if mode != want.mode {
			t.Errorf("plan file %q mode = %v, want %v", want.rel, mode, want.mode)
		}
	}

	// Every nested file landed under the global skills directory with
	// its exact bytes and mode, preserving its relative path, and is
	// reported among the run's written paths.
	for _, want := range []struct {
		rel, marker string
		mode        os.FileMode
	}{
		{"references/glossary.md", "MARKER-NEST-GLOSSARY", 0o644},
		{"references/architecture.md", "MARKER-NEST-ARCHITECTURE", 0o600},
		{"references/agents/roles.md", "MARKER-NEST-ROLES", 0o640},
	} {
		path := filepath.Join(global, "skills", SkillProjectDocs, filepath.FromSlash(want.rel))
		data, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("nested file %s was not copied: %v", want.rel, err)
			continue
		}
		if !strings.Contains(string(data), want.marker) {
			t.Errorf("nested file %s copied wrong bytes:\n%s", want.rel, data)
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm() != want.mode {
			t.Errorf("nested file %s mode = %v err=%v, want %v", want.rel, info, err, want.mode)
		}
		if !hasString(res.Written, path) {
			t.Errorf("nested file %s is not listed in Written", want.rel)
		}
	}

	// An injected failure after the copies rolls the whole nested tree
	// back: no nested file or directory this run created remains.
	global2 := t.TempDir()
	_, err = runInstall(t, kit, global2, false, failedAt("config:write"))
	if err == nil {
		t.Fatal("injected config failure: want error")
	}
	if got := allPaths(t, global2); len(got) != 0 {
		t.Errorf("rollback left the nested tree behind: %v", got)
	}
}

// TestKitSkillUnsafeNestedEntriesRefused pins the fail-closed side of the
// nested enumeration: a symbolic link anywhere in a kit starter skill — a
// linked file inside a real nested directory, a nested directory that is
// itself a link, or the skill directory replaced by a link — refuses the
// whole run, naming the link, without writing anything.
func TestKitSkillUnsafeNestedEntriesRefused(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	writeNestedProjectDocs(t, kit)
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.md")
	writeFileT(t, victim, "outside sentinel MARKER-OUTSIDE-VICTIM.\n", 0o644)

	// A symbolic link to an outside file inside the nested references
	// directory: refused by name, nothing written.
	linkedFile := filepath.Join(kit, "skills", SkillProjectDocs, "references", "linked.md")
	if err := os.Symlink(victim, linkedFile); err != nil {
		t.Skip("symlinks unavailable")
	}
	global := t.TempDir()
	before := allPaths(t, global)
	_, err := runInstall(t, kit, global, false, nil)
	if err == nil {
		t.Fatal("nested symlinked file in a kit skill: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("error type = %T, want *RefusedError: %s", err, describeInstallErr(err))
	}
	if !hasString(refused.Reasons, "symbolic link") || !hasString(refused.Reasons, linkedFile) {
		t.Errorf("refusal does not name the nested symlink: %v", refused.Reasons)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("refused install changed the global state:\nbefore=%v\nafter=%v", before, got)
	}

	// A nested directory that is itself a symbolic link to an outside
	// tree: the enumeration refuses the link instead of descending.
	kit2 := writeKitFixture(t, t.TempDir(), nil)
	linkDir := filepath.Join(kit2, "skills", SkillProjectDocs, "references")
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Skip("symlinks unavailable")
	}
	_, err = runInstall(t, kit2, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("symlinked nested directory in a kit skill: want refusal")
	}
	refused, ok = err.(*RefusedError)
	if !ok {
		t.Fatalf("symlinked nested directory: error type = %T, want *RefusedError: %s", err, describeInstallErr(err))
	}
	if !hasString(refused.Reasons, "symbolic link") || !hasString(refused.Reasons, linkDir) {
		t.Errorf("refusal does not name the symlinked nested directory: %v", refused.Reasons)
	}

	// The kit's skill directory itself replaced by a symbolic link
	// refuses the same way, before anything under it is read.
	kit3 := writeKitFixture(t, t.TempDir(), nil)
	skillDir := filepath.Join(kit3, "skills", SkillGo)
	if err := os.RemoveAll(skillDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, skillDir); err != nil {
		t.Skip("symlinks unavailable")
	}
	_, err = runInstall(t, kit3, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("symlinked kit skill directory: want refusal")
	}
	refused, ok = err.(*RefusedError)
	if !ok {
		t.Fatalf("symlinked kit skill directory: error type = %T, want *RefusedError: %s", err, describeInstallErr(err))
	}
	if !hasString(refused.Reasons, "symbolic link") || !hasString(refused.Reasons, skillDir) {
		t.Errorf("refusal does not name the symlinked skill directory: %v", refused.Reasons)
	}
}

// TestKitSkillMDRequiredAtSkillRoot pins the SKILL.md placement contract:
// the required SKILL.md must sit exactly at the root of the kit's starter
// skill directory. Kit validation only reads skills/*/SKILL.md, so a
// skill whose SKILL.md exists only nested deeper stays invisible to it —
// the installer's own enumeration must refuse.
func TestKitSkillMDRequiredAtSkillRoot(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	root := filepath.Join(kit, "skills", SkillProjectDocs)
	if err := os.Remove(filepath.Join(root, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	writeFileT(t, filepath.Join(root, "references", "SKILL.md"),
		"---\nname: project-docs\ndescription: Misplaced SKILL.md.\n---\n\nMisplaced body MARKER-MISPLACED.\n", 0o644)

	global := t.TempDir()
	before := allPaths(t, global)
	_, err := runInstall(t, kit, global, false, nil)
	if err == nil {
		t.Fatal("kit whose project-docs SKILL.md is only nested: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("error type = %T, want *RefusedError: %s", err, describeInstallErr(err))
	}
	if !hasString(refused.Reasons, "SKILL.md is missing") || !hasString(refused.Reasons, SkillProjectDocs) {
		t.Errorf("refusal does not demand the root SKILL.md: %v", refused.Reasons)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("refused install changed the global state:\nbefore=%v\nafter=%v", before, got)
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
}

func TestConfigJSONCReplacePreservesAndBacksUp(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	configPath := filepath.Join(global, "opencode.jsonc")
	writeFileT(t, configPath, jsoncFixture, 0o600)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install with JSONC config: %v", err)
	}

	// The file keeps its .jsonc name but holds strict JSON now.
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("rewritten config is not valid JSON: %v\n%s", err, data)
	}
	if strings.Contains(string(data), "//") {
		t.Error("comments survived a JSONC rewrite")
	}
	if cfg["default_agent"] != RoleMaestro {
		t.Errorf("default_agent = %v, want maestro", cfg["default_agent"])
	}
	theme, ok := cfg["theme"].(map[string]any)
	if !ok || theme["primary"] != "cyan" || theme["radius"] != float64(8) {
		t.Errorf("theme = %v, want preserved", cfg["theme"])
	}
	mcp, ok := cfg["mcp"].([]any)
	if !ok || len(mcp) != 1 {
		t.Errorf("mcp = %v, want preserved array", cfg["mcp"])
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	var withNumbers map[string]any
	if err := dec.Decode(&withNumbers); err != nil {
		t.Fatal(err)
	}
	if num, ok := withNumbers["existing_number"].(json.Number); !ok || num.String() != "1.050" {
		t.Errorf("existing_number = %v, want the exact token 1.050", withNumbers["existing_number"])
	}
	if withNumbers["autoupdate"] != true {
		t.Errorf("autoupdate = %v, want true", withNumbers["autoupdate"])
	}

	// The original mode is preserved.
	info, err := os.Lstat(configPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("config mode = %v err=%v, want 0600 preserved", info, err)
	}

	// A unique backup holds the original bytes, comments and all.
	wantBackup := configPath + ".agentsync.backup." + fixtureStamp + ".1"
	if res.BackupPath != wantBackup {
		t.Errorf("BackupPath = %q, want %q", res.BackupPath, wantBackup)
	}
	backup, err := os.ReadFile(wantBackup)
	if err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	if string(backup) != jsoncFixture {
		t.Error("backup does not hold the original file bytes")
	}
	bInfo, err := os.Lstat(wantBackup)
	if err != nil || bInfo.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %v err=%v, want 0600", bInfo, err)
	}
}

func TestConfigExistingDefaultReplacedWithBackup(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	configPath := filepath.Join(global, "opencode.json")
	original := `{"default_agent": "other", "keep": 1}`
	writeFileT(t, configPath, original, 0o600)

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install with existing default_agent: %v", err)
	}
	// User choice "replace with backup": a different existing default is
	// replaced with maestro after a unique backup, never silently kept.
	if res.Plan.Config.Action != ConfigReplace {
		t.Fatalf("config action = %v, want replace", res.Plan.Config.Action)
	}
	if !hasString(res.Plan.Warnings, "replaced with \"maestro\"") {
		t.Errorf("warnings = %v, want the replacement notice", res.Plan.Warnings)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("rewritten config is not valid JSON: %v\n%s", err, data)
	}
	if cfg["default_agent"] != RoleMaestro {
		t.Errorf("default_agent = %v, want replaced with %q", cfg["default_agent"], RoleMaestro)
	}
	if cfg["keep"] != float64(1) {
		t.Errorf("keep = %v, want the unknown key preserved", cfg["keep"])
	}
	// The unique backup holds the original bytes with the original mode,
	// and the replaced file keeps its mode.
	wantBackup := configPath + ".agentsync.backup." + fixtureStamp + ".1"
	if res.BackupPath != wantBackup {
		t.Errorf("BackupPath = %q, want %q", res.BackupPath, wantBackup)
	}
	backup, err := os.ReadFile(wantBackup)
	if err != nil || string(backup) != original {
		t.Errorf("backup does not hold the original bytes: err=%v", err)
	}
	bInfo, err := os.Lstat(wantBackup)
	if err != nil || bInfo.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %v err=%v, want 0600 preserved", bInfo, err)
	}
	info, err := os.Lstat(configPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("config mode = %v err=%v, want 0600 preserved", info, err)
	}

	// Each variant below needs a fresh global root: the roots above now
	// hold installed agents, and a second install there would be a
	// byte-identical no-op for the agents instead of the fresh create
	// these variants exercise.

	// A non-string default_agent is replaced the same way.
	global2 := t.TempDir()
	configPath2 := filepath.Join(global2, "opencode.json")
	original2 := `{"default_agent": {"weird": true}, "keep": 2}`
	writeFileT(t, configPath2, original2, 0o644)
	res, err = runInstall(t, writeKitFixture(t, t.TempDir(), nil), global2, false, nil)
	if err != nil {
		t.Fatalf("non-string default_agent variant: %v", err)
	}
	if res.Plan.Config.Action != ConfigReplace {
		t.Errorf("config action = %v, want replace for a non-string default", res.Plan.Config.Action)
	}
	if !hasString(res.Plan.Warnings, "not a string") {
		t.Errorf("warnings = %v, want the non-string notice", res.Plan.Warnings)
	}
	data, err = os.ReadFile(configPath2)
	if err != nil {
		t.Fatal(err)
	}
	cfg = nil
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("rewritten config is not valid JSON: %v\n%s", err, data)
	}
	if cfg["default_agent"] != RoleMaestro {
		t.Errorf("default_agent = %v, want replaced with %q", cfg["default_agent"], RoleMaestro)
	}
	if cfg["keep"] != float64(2) {
		t.Errorf("keep = %v, want the unknown key preserved", cfg["keep"])
	}

	// default_agent already maestro: a true no-op — no rewrite, no backup.
	global3 := t.TempDir()
	configPath3 := filepath.Join(global3, "opencode.json")
	already := `{"default_agent": "maestro"}`
	writeFileT(t, configPath3, already, 0o644)
	res, err = runInstall(t, writeKitFixture(t, t.TempDir(), nil), global3, false, nil)
	if err != nil {
		t.Fatalf("already-maestro variant: %v", err)
	}
	if res.Plan.Config.Action != ConfigNone {
		t.Errorf("config action = %v, want none for an already-maestro default", res.Plan.Config.Action)
	}
	data, _ = os.ReadFile(configPath3)
	if string(data) != already {
		t.Errorf("already-maestro config was rewritten: %q", data)
	}
	if res.BackupPath != "" {
		t.Errorf("a backup was taken for an already-maestro default: %q", res.BackupPath)
	}
}

func TestRollbackRestoresReplacedDefault(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	configPath := filepath.Join(global, "opencode.json")
	original := `{"default_agent": "other", "keep": 1}`
	writeFileT(t, configPath, original, 0o600)

	_, err := runInstall(t, kit, global, false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	if !strings.Contains(err.Error(), "global config was restored") {
		t.Errorf("error does not mention the config restore: %v", err)
	}
	// The user's original default_agent survives a crashed replace.
	data, err := os.ReadFile(configPath)
	if err != nil || string(data) != original {
		t.Errorf("the replaced default_agent was not restored: err=%v", err)
	}
	if got := allPaths(t, global); hasString(got, ".agentsync.backup.") {
		t.Errorf("rollback left a backup behind: %v", got)
	}
}

func TestRollbackFailedRestorePreservesBackup(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	configPath := filepath.Join(global, "opencode.json")
	original := `{"default_agent": "other", "keep": 1}`
	writeFileT(t, configPath, original, 0o600)

	// Sabotage: after the replace, block the restore by turning the
	// config path into a directory; a rename onto a directory fails,
	// so the rollback cannot restore the file.
	hook := func(stage string) error {
		if stage == "verify" {
			if err := os.Remove(configPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(configPath, 0o755); err != nil {
				t.Fatal(err)
			}
			return fmt.Errorf("injected failure at %s", stage)
		}
		return nil
	}
	_, err := runInstall(t, kit, global, false, hook)
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	// The error names both the unrestorable config and the preserved
	// backup — a failed restore never deletes the backup.
	wantBackup := configPath + ".agentsync.backup." + fixtureStamp + ".1"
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
	if err != nil || string(backup) != original {
		t.Errorf("the backup holding the original was lost: err=%v", err)
	}
	// Agents and skills still rolled back.
	for _, spec := range fixedRoles {
		if _, err := os.Lstat(filepath.Join(global, "agents", spec.id+".md")); !os.IsNotExist(err) {
			t.Errorf("agent %s was not rolled back", spec.id)
		}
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

func TestRollbackBeforeConfigWrite(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	configPath := filepath.Join(global, "opencode.jsonc")
	writeFileT(t, configPath, jsoncFixture, 0o600)

	_, err := runInstall(t, kit, global, false, failedAt("config:write"))
	if err == nil {
		t.Fatal("injected config failure: want error")
	}
	// The original config is intact and the backup is gone.
	data, err := os.ReadFile(configPath)
	if err != nil || string(data) != jsoncFixture {
		t.Errorf("original config damaged: err=%v", err)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(got, []string{"opencode.jsonc"}) {
		t.Errorf("rollback left paths behind: %v", got)
	}
}

func TestRollbackRestoresConfigAfterReplace(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	configPath := filepath.Join(global, "opencode.jsonc")
	writeFileT(t, configPath, jsoncFixture, 0o600)

	_, err := runInstall(t, kit, global, false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	if !strings.Contains(err.Error(), "global config was restored") {
		t.Errorf("error does not mention the config restore: %v", err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil || string(data) != jsoncFixture {
		t.Errorf("config was not restored to its original bytes: err=%v", err)
	}
	info, err := os.Lstat(configPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("restored config mode = %v err=%v, want 0600", info, err)
	}
	if got := allPaths(t, global); !reflect.DeepEqual(got, []string{"opencode.jsonc"}) {
		t.Errorf("rollback left paths behind: %v", got)
	}
}

func TestGlobalRootSymlinkRefused(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	real := t.TempDir()
	global := filepath.Join(t.TempDir(), "opencode")
	if err := os.Symlink(real, global); err != nil {
		t.Skip("symlinks unavailable")
	}

	_, err := runInstall(t, kit, global, false, nil)
	if err == nil {
		t.Fatal("symlinked global root: want refusal")
	}
	if !hasString(err.(*RefusedError).Reasons, "symbolic link") {
		t.Errorf("refusal does not name the symlink: %v", err.(*RefusedError).Reasons)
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

func TestProjectOverrideWarningsSurfaceInPlan(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	project := t.TempDir()
	writeFileT(t, filepath.Join(project, ".opencode", "agents", RoleMaestro+".md"), "---\n---\n", 0o644)

	res, err := Run(Options{
		KitRoot:    kit,
		GlobalRoot: global,
		ProjectDir: project,
		DryRun:     true,
		Models:     validModels(),
		Now:        fixedClock,
	})
	if err != nil {
		t.Fatalf("dry-run with project overrides: %v", err)
	}
	if !hasString(res.Plan.Warnings, "project agent") || !hasString(res.Plan.Warnings, RoleMaestro) {
		t.Errorf("warnings = %v, want the project override warning", res.Plan.Warnings)
	}
	if !strings.Contains(res.Plan.Describe(), "warning:") {
		t.Error("Describe does not render warnings")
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
		filepath.ToSlash(filepath.Join("skills", SkillProjectDocs)),
		"create opencode.json",
		"default_agent",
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

// TestInspectInstalledModelsClassifiesReadOnly covers the exported
// read-only classification the CLI prompts from: a fresh root reports
// every fixed agent missing with nothing preserved; an installed tree
// reports every agent preserved under its own file's model and
// nothing missing; a partially installed tree splits the two sets; a
// file without a valid model line refuses the inspection fail-closed;
// and the same unsafe states Run refuses — a symlinked root, agents
// directory, or agent file — refuse the inspection itself, with
// nothing below an unsafe parent ever read.
func TestInspectInstalledModelsClassifiesReadOnly(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	// A fresh root: every agent missing, nothing preserved, nothing
	// written.
	fresh := t.TempDir()
	inspected, err := InspectInstalledModels(fresh)
	if err != nil {
		t.Fatalf("inspect a fresh root: %v", err)
	}
	if len(inspected.Preserved) != 0 {
		t.Errorf("Preserved = %v, want empty on a fresh root", inspected.Preserved)
	}
	if want := FixedRoleIDs(); !reflect.DeepEqual(inspected.Missing, want) {
		t.Errorf("Missing = %v, want %v in fixed order", inspected.Missing, want)
	}
	if got := allPaths(t, fresh); len(got) != 0 {
		t.Errorf("inspection wrote: %v", got)
	}

	// An installed tree: every agent preserved under its own file's
	// model, nothing missing, and the tree is unchanged.
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	before := allPaths(t, global)
	inspected, err = InspectInstalledModels(global)
	if err != nil {
		t.Fatalf("inspect an installed tree: %v", err)
	}
	if len(inspected.Missing) != 0 {
		t.Errorf("Missing = %v, want empty", inspected.Missing)
	}
	for _, spec := range fixedRoles {
		if got := inspected.Preserved[spec.id]; got != "provider/m-"+spec.id {
			t.Errorf("Preserved[%s] = %q, want provider/m-%s", spec.id, got, spec.id)
		}
	}
	if got := allPaths(t, global); !reflect.DeepEqual(before, got) {
		t.Errorf("inspection changed the installed tree:\nbefore=%v\nafter=%v", before, got)
	}

	// One agent removed: exactly it is missing, the other six stay
	// preserved under their own models.
	if err := os.Remove(filepath.Join(global, "agents", RoleScout+".md")); err != nil {
		t.Fatal(err)
	}
	inspected, err = InspectInstalledModels(global)
	if err != nil {
		t.Fatalf("inspect a partial tree: %v", err)
	}
	if !reflect.DeepEqual(inspected.Missing, []string{RoleScout}) {
		t.Errorf("Missing = %v, want exactly [%s]", inspected.Missing, RoleScout)
	}
	if len(inspected.Preserved) != len(fixedRoles)-1 {
		t.Errorf("Preserved = %v, want the other six", inspected.Preserved)
	}

	// An existing file without a valid model line refuses the
	// inspection fail-closed, naming the file.
	broken := t.TempDir()
	writeFileT(t, filepath.Join(broken, "agents", RoleMaestro+".md"), "---\ndescription: Old.\nmode: primary\n---\n\nOld body.\n", 0o644)
	_, err = InspectInstalledModels(broken)
	if err == nil {
		t.Fatal("inspect a file without a model line: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("error type = %T, want *RefusedError", err)
	}
	if !hasString(refused.Reasons, filepath.Join(broken, "agents", RoleMaestro+".md")) || !hasString(refused.Reasons, "refusing rather than silently overwriting an existing agent's model") {
		t.Errorf("refusal does not fail closed on the model line:\n%s", describeInstallErr(err))
	}

	// A symlinked root refuses without reading through it.
	outside := t.TempDir()
	linkedRoot := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(outside, linkedRoot); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := InspectInstalledModels(linkedRoot); err == nil {
		t.Error("symlinked global root: want refusal")
	} else if !hasString(err.(*RefusedError).Reasons, "symbolic link") {
		t.Errorf("refusal does not name the symlinked root:\n%s", describeInstallErr(err))
	}

	// A symlinked agents directory refuses without reading through it.
	freshRoot := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(freshRoot, "agents")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := InspectInstalledModels(freshRoot); err == nil {
		t.Error("symlinked agents directory: want refusal")
	} else if !hasString(err.(*RefusedError).Reasons, "symbolic link") {
		t.Errorf("refusal does not name the symlinked agents directory:\n%s", describeInstallErr(err))
	}

	// A symlinked agent file refuses without reading through it.
	fileLinked := t.TempDir()
	if err := os.MkdirAll(filepath.Join(fileLinked, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(fileLinked, "agents", RoleRanger+".md")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := InspectInstalledModels(fileLinked); err == nil {
		t.Error("symlinked agent file: want refusal")
	} else if !hasString(err.(*RefusedError).Reasons, "symbolic link") {
		t.Errorf("refusal does not name the symlinked agent file:\n%s", describeInstallErr(err))
	}
}

// --- install manifest participation ----------------------------------
//
// The manifest under .orchestra/ is installer bookkeeping: written
// after every harness-facing asset, rolled back with everything else,
// never counted in Written, and never written over an unknown or
// foreign document.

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
		t.Fatalf("install: %v", err)
	}
	m := loadManifestT(t, global)
	if m.Schema != installmanifest.Schema || m.Harness != installmanifest.HarnessOpencode {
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

func TestNoOpRerunWritesNoManifest(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	before, err := os.ReadFile(installmanifest.Path(global))
	if err != nil {
		t.Fatal(err)
	}

	// The rerun is byte-identical everywhere, so the seeded records
	// would equal what is already stored: no manifest write is planned
	// and the stage never fires.
	var stages []string
	if _, err := runInstall(t, kit, global, false, recordHook(&stages)); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if hasString(stages, "manifest:write") {
		t.Errorf("an unchanged rerun fired the manifest stage: %v", stages)
	}
	after, err := os.ReadFile(installmanifest.Path(global))
	if err != nil || string(after) != string(before) {
		t.Errorf("the unchanged rerun rewrote the manifest: err=%v", err)
	}
}

func TestVerifyFailureRemovesFreshManifest(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	// The manifest is written after every harness-facing asset, so a
	// verify failure unwinds it first; a fresh run leaves neither the
	// manifest nor the .orchestra directory behind.
	if _, err := runInstall(t, kit, global, false, failedAt("verify")); err == nil {
		t.Fatal("injected verification failure: want error")
	}
	if _, err := os.Lstat(installmanifest.Path(global)); !os.IsNotExist(err) {
		t.Errorf("the rolled-back run left the manifest behind (lstat: %v)", err)
	}
	if _, err := os.Lstat(installmanifest.Dir(global)); !os.IsNotExist(err) {
		t.Errorf("the rolled-back run left the bookkeeping directory behind (lstat: %v)", err)
	}
}

func TestVerifyFailureRestoresReplacedManifest(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	before, err := os.ReadFile(installmanifest.Path(global))
	if err != nil {
		t.Fatal(err)
	}

	// A hand-edited maestro forces a replace, and with it a manifest
	// rewrite: the verify failure must restore the exact prior bytes.
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeFileT(t, agentPath, oldMaestro, 0o600)

	_, err = runInstall(t, kit, global, false, failedAt("verify"))
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	after, err := os.ReadFile(installmanifest.Path(global))
	if err != nil || string(after) != string(before) {
		t.Errorf("the manifest was not restored byte-exactly: err=%v", err)
	}
	// The hand-edited maestro itself was restored, mode included.
	data, err := os.ReadFile(agentPath)
	if err != nil || string(data) != oldMaestro {
		t.Errorf("the replaced maestro was not restored: err=%v", err)
	}
	if info, err := os.Lstat(agentPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("restored maestro mode = %v err=%v, want 0600", info, err)
	}
	if got := allPaths(t, global); hasString(got, ".agentsync.backup.") {
		t.Errorf("rollback left the replaced maestro's backup behind: %v", got)
	}
}

func TestReinstallPreservesPriorRecordsForUnwrittenAgents(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	prior := loadManifestT(t, global)

	// An uninstall-shaped state: scout's file is gone and its record
	// with it, while every other record survives in the manifest.
	if err := os.Remove(filepath.Join(global, "agents", RoleScout+".md")); err != nil {
		t.Fatal(err)
	}
	trimmed := installmanifest.RemoveIDs(prior, []string{RoleScout})
	data, err := trimmed.Encode()
	if err != nil {
		t.Fatal(err)
	}
	writeFileT(t, installmanifest.Path(global), string(data), 0o644)

	if _, err := runInstall(t, kit, global, false, nil); err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	m := loadManifestT(t, global)
	wantAgentRecords(t, m, global)

	// The six agents this run did not write keep their prior records
	// verbatim; only scout's record is new.
	priorByID := map[string]installmanifest.AgentRecord{}
	for _, rec := range prior.Agents {
		if rec.ID != RoleScout {
			priorByID[rec.ID] = rec
		}
	}
	for _, rec := range m.Agents {
		if rec.ID == RoleScout {
			continue
		}
		if want := priorByID[rec.ID]; rec != want {
			t.Errorf("agent %s's record was rewritten: got %+v want %+v", rec.ID, rec, want)
		}
	}
}

func TestHostileManifestRefusesInstall(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	cases := []struct {
		name     string
		manifest string
	}{
		{"not-json", "this is not a manifest\n"},
		{"unknown-field", `{"schema": 1, "harness": "opencode", "agents": [], "extra": 1}` + "\n"},
		{"wrong-harness", `{"schema": 1, "harness": "claude", "agents": []}` + "\n"},
		{"foreign-record", `{"schema": 1, "harness": "opencode", "agents": [{"id": "intruder", "path": "agents/intruder.md", "sha256": "` + strings.Repeat("0", 64) + `", "bytes": 1}]}` + "\n"},
		{"traversal-path", `{"schema": 1, "harness": "opencode", "agents": [{"id": "builder", "path": "agents/../opencode.json", "sha256": "` + strings.Repeat("0", 64) + `", "bytes": 1}]}` + "\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			global := t.TempDir()
			writeFileT(t, installmanifest.Path(global), tc.manifest, 0o644)
			before := allPaths(t, global)

			// The refusal fires during planning, so even a dry run
			// refuses, and an unknown manifest is never overwritten.
			_, err := runInstall(t, kit, global, true, nil)
			if err == nil {
				t.Fatal("a hostile manifest must refuse even a dry run")
			}
			refused, ok := err.(*RefusedError)
			if !ok {
				t.Fatalf("error type = %T, want *RefusedError:\n%s", err, describeInstallErr(err))
			}
			if !hasString(refused.Reasons, installmanifest.Path(global)) {
				t.Errorf("refusal does not name the manifest: %v", refused.Reasons)
			}
			if _, err := runInstall(t, kit, global, false, nil); err == nil {
				t.Fatal("a hostile manifest must refuse a real run")
			}
			if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
				t.Errorf("the refused run changed the tree: %v", after)
			}
		})
	}
}
