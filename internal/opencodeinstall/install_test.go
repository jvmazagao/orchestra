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
	"agentkit/internal/metadata"
	"agentkit/internal/skillselection"
)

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
	{RoleSentinel, "strong", "[read, search]"},
}

var fixtureSkills = starterSkills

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

func writeExtraSkill(t *testing.T, kitRoot string) {
	t.Helper()
	content := "---\nname: extra\ndescription: A kit skill this installer does not map.\n---\n\nSkill body MARKER-SKILL-extra.\n"
	writeFileT(t, filepath.Join(kitRoot, "skills", "extra", "SKILL.md"), content, 0o644)
}

func writeNestedProjectDocs(t *testing.T, kitRoot string) {
	t.Helper()
	base := filepath.Join(kitRoot, "skills", SkillProjectDocs)
	writeFileT(t, filepath.Join(base, "references", "glossary.md"), "Nested reference MARKER-NEST-GLOSSARY.\n", 0o644)
	writeFileT(t, filepath.Join(base, "references", "architecture.md"), "Nested reference MARKER-NEST-ARCHITECTURE.\n", 0o600)
	writeFileT(t, filepath.Join(base, "references", "agents", "roles.md"), "Deep nested reference MARKER-NEST-ROLES.\n", 0o640)
}

func validModels() map[string]string {
	models := map[string]string{}
	for _, spec := range fixedRoles {
		models[spec.id] = "provider/m-" + spec.id
	}
	return models
}

func runInstall(t *testing.T, kitRoot, globalRoot string, dryRun bool, hook func(string) error, sel ...*skillselection.Selection) (*Result, error) {
	t.Helper()
	opts := Options{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		DryRun:     dryRun,
		Models:     validModels(),
		Now:        fixedClock,
		Hook:       hook,
	}
	if len(sel) > 0 {
		opts.Skills = sel[0]
	}
	return Run(opts)
}

func failedAt(stage string) func(string) error {
	return func(s string) error {
		if s == stage {
			return fmt.Errorf("injected failure at %s", s)
		}
		return nil
	}
}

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

const oldMaestro = "---\ndescription: An old hand-written maestro.\nmode: primary\nmodel: provider/m-old-maestro\n---\n\nOld body MARKER-OLD-MAESTRO.\n"

func oldAgentFile(id string) string {
	mode := ModeSubagent
	if id == RoleMaestro {
		mode = ModePrimary
	}
	return fmt.Sprintf("---\ndescription: An old hand-written %s.\nmode: %s\nmodel: provider/m-old-%s\n---\n\nOld body MARKER-OLD-%s.\n", id, mode, id, id)
}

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

	if front, err := frontmatterBlock(string(researcher)); err != nil || !strings.Contains(front, "mode: "+ModePrimary) {
		t.Errorf("researcher frontmatter is not mode %s: err=%v", ModePrimary, err)
	}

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
	shell := entriesForAction(perms, "shell")
	if len(shell) == 0 || shell[0] != [3]string{"shell", "*", permAllow} {
		t.Errorf("validator shell rules = %v, want allow base", shell)
	}
	for _, e := range shell[1:] {
		if e[2] != permDeny {
			t.Errorf("validator shell rule %v after the base must be a deny", e)
		}
	}
	for _, action := range []string{"edit", "webfetch", "websearch", "skill", "subagent", "question", "external_directory"} {
		if got := entriesForAction(perms, action); !equalTriples(got, [][3]string{{action, "*", permDeny}}) {
			t.Errorf("validator %s rules = %v, want a flat deny", action, got)
		}
	}
	if front, err := frontmatterBlock(string(validator)); err != nil || !strings.Contains(front, "mode: "+ModeSubagent) {
		t.Errorf("validator frontmatter is not mode %s: err=%v", ModeSubagent, err)
	}

	for _, id := range starterSkills {
		data, err := os.ReadFile(filepath.Join(global, "skills", id, "SKILL.md"))
		if err != nil {
			t.Fatalf("skill %s: %v", id, err)
		}
		if !strings.Contains(string(data), "MARKER-SKILL-"+id) {
			t.Errorf("skill %s: copied content mismatch", id)
		}
	}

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
	// everywhere: seven AgentNone agents, ten preserved skills, and an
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

	data, err := os.ReadFile(agentPath)
	if err != nil || string(data) != maestroPlan(t, res).Content {
		t.Errorf("identical maestro was rewritten: err=%v", err)
	}
	info, err := os.Lstat(agentPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("identical maestro mode = %v err=%v, want the untouched original 0600", info, err)
	}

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

	if len(res.Replaced) != 1 || res.Replaced[0] != agentPath {
		t.Errorf("Replaced = %v, want [%s]", res.Replaced, agentPath)
	}
	if hasString(res.Written, agentPath) {
		t.Error("replaced maestro is listed in Written")
	}

	for _, spec := range fixedRoles {
		if spec.id == RoleMaestro {
			continue
		}
		if _, err := os.Stat(filepath.Join(global, "agents", spec.id+".md")); err != nil {
			t.Errorf("agent %s not installed: %v", spec.id, err)
		}
	}

	desc := res.Plan.Describe()
	if !strings.Contains(desc, "replace") || !strings.Contains(desc, filepath.ToSlash(filepath.Join("agents", RoleMaestro+".md"))+".agentsync.backup."+fixtureStamp+".1") {
		t.Errorf("plan does not show the maestro replacement and backup:\n%s", desc)
	}
}

func TestExistingHandwrittenAgentsAllReplacedWithExactBackups(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	modes := map[string]os.FileMode{
		RoleMaestro:    0o600,
		RoleRanger:     0o644,
		RoleDesigner:   0o604,
		RoleBuilder:    0o640,
		RoleResearcher: 0o664,
		RoleScout:      0o666,
		RoleValidator:  0o646,
		RoleSentinel:   0o644,
	}
	handwritten := []string{RoleMaestro, RoleRanger, RoleDesigner, RoleBuilder, RoleResearcher, RoleScout, RoleValidator, RoleSentinel}
	for _, id := range handwritten {
		writeFileT(t, filepath.Join(global, "agents", id+".md"), oldAgentFile(id), modes[id])
	}

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install over hand-written agents: %v\n%s", err, describeInstallErr(err))
	}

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

	desc := res.Plan.Describe()
	for _, id := range handwritten {
		want := filepath.ToSlash(filepath.Join("agents", id+".md")) + ".agentsync.backup." + fixtureStamp + ".1"
		if !strings.Contains(desc, want) {
			t.Errorf("plan does not show the %s replacement and backup:\n%s", id, desc)
		}
	}
}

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

	for _, spec := range fixedRoles {
		if spec.id == RoleResearcher {
			continue
		}
		if _, err := os.Stat(filepath.Join(global, "agents", spec.id+".md")); err != nil {
			t.Errorf("agent %s not installed: %v", spec.id, err)
		}
	}
}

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

	if data, err := os.ReadFile(researcherPath); err != nil || !strings.Contains(string(data), "model: provider2/m2-researcher") {
		t.Errorf("the researcher's own model line was not preserved: err=%v", err)
	}

	data, err := os.ReadFile(rangerPath)
	if err != nil || !strings.Contains(string(data), "MARKER-ROLE-"+RoleRanger) || strings.Contains(string(data), "MARKER-OLD-"+RoleRanger) {
		t.Errorf("changed agent %s not replaced with the generated content: err=%v", RoleRanger, err)
	}
	if !strings.Contains(string(data), "model: provider/m-old-ranger") {
		t.Error("the replaced ranger does not keep its own file's model")
	}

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

	wantBackup := agentPath + ".agentsync.backup." + fixtureStamp + ".1"
	backup, err := os.ReadFile(wantBackup)
	if err != nil || string(backup) != seeded {
		t.Errorf("backup does not hold the exact original bytes: err=%v", err)
	}
}

func TestNewAgentsRequireExplicitModelChoices(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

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

	outside := t.TempDir()
	victim := filepath.Join(outside, RoleMaestro+".md")
	writeFileT(t, victim, "outside sentinel MARKER-OUTSIDE-VICTIM.\n", 0o644)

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

	if got := allPaths(t, global); !reflect.DeepEqual(got, []string{"agents"}) {
		t.Errorf("the run wrote into the global root despite the sabotage: %v", got)
	}
}

func TestRollbackRestoresReplacedMaestro(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	agentPath := filepath.Join(global, "agents", RoleMaestro+".md")
	writeFileT(t, agentPath, oldMaestro, 0o600)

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

	originals := map[string]string{}
	modes := map[string]os.FileMode{
		RoleMaestro:    0o600,
		RoleRanger:     0o644,
		RoleDesigner:   0o604,
		RoleBuilder:    0o640,
		RoleResearcher: 0o664,
		RoleScout:      0o666,
		RoleValidator:  0o646,
		RoleSentinel:   0o644,
	}
	for _, spec := range fixedRoles {
		content := oldAgentFile(spec.id)
		if spec.id == RoleResearcher {
			content = legacyResearcherFile(t, "provider/m-legacyresearcher")
		}
		originals[spec.id] = content
		writeFileT(t, filepath.Join(global, "agents", spec.id+".md"), content, modes[spec.id])
	}

	_, err := runInstall(t, kit, global, false, failedAt("skill:"+SkillContextTask))
	if err == nil {
		t.Fatal("injected skill failure: want error")
	}
	if !strings.Contains(err.Error(), "rolled back") || !strings.Contains(err.Error(), "8 replaced global agent files") {
		t.Errorf("error does not summarize the eight restores: %v", err)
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
		{"skill", SkillSecurityAPI, permAllow},
		{"skill", SkillSecurityWeb, permAllow},
		{"skill", SkillSecurityMCP, permAllow},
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

	for _, id := range []string{SkillReact, SkillPython} {
		data, err := os.ReadFile(filepath.Join(global, "skills", id, "SKILL.md"))
		if err != nil || !strings.Contains(string(data), "MARKER-SKILL-"+id) {
			t.Errorf("missing skill %s not created: err=%v", id, err)
		}
	}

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

func TestProjectDocsCopiedWithoutAnyRoleGrant(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install: %v\n%s", err, describeInstallErr(err))
	}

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

	data, err := os.ReadFile(filepath.Join(global, "skills", SkillProjectDocs, "SKILL.md"))
	if err != nil {
		t.Fatalf("project-docs not copied: %v", err)
	}
	if !strings.Contains(string(data), "MARKER-SKILL-"+SkillProjectDocs) {
		t.Errorf("project-docs copied content mismatch:\n%s", data)
	}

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

func TestProjectInitCopiedGrantedOnlyToMaestro(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	res, err := runInstall(t, kit, global, false, nil)
	if err != nil {
		t.Fatalf("install: %v\n%s", err, describeInstallErr(err))
	}

	var skillPlan *SkillPlan
	for _, s := range res.Plan.Skills {
		if s.ID == SkillProjectInit {
			skillPlan = s
		}
	}
	if skillPlan == nil {
		ids := make([]string, 0, len(res.Plan.Skills))
		for _, s := range res.Plan.Skills {
			ids = append(ids, s.ID)
		}
		t.Fatalf("plan skills = %v, want a %s row", ids, SkillProjectInit)
	}
	if skillPlan.Preserve {
		t.Error("project-init is planned as preserved on a fresh install")
	}
	if skillPlan.Target != filepath.Join(global, "skills", SkillProjectInit) {
		t.Errorf("project-init target = %q, want %q", skillPlan.Target, filepath.Join(global, "skills", SkillProjectInit))
	}

	data, err := os.ReadFile(filepath.Join(global, "skills", SkillProjectInit, "SKILL.md"))
	if err != nil {
		t.Fatalf("project-init not copied: %v", err)
	}
	if !strings.Contains(string(data), "MARKER-SKILL-"+SkillProjectInit) {
		t.Errorf("project-init copied content mismatch:\n%s", data)
	}

	for _, spec := range fixedRoles {
		if spec.id == RoleMaestro {
			if !contains(spec.grantedSkills, SkillProjectInit) {
				t.Errorf("maestro does not grant project-init: %+v", spec)
			}
		} else if contains(spec.grantedSkills, SkillProjectInit) {
			t.Errorf("fixed role %s grants project-init", spec.id)
		}
		if contains(spec.allowedRoleSkills, SkillProjectInit) {
			t.Errorf("fixed role %s allows project-init in its frontmatter", spec.id)
		}
	}
	for _, a := range res.Plan.Agents {
		agent, err := os.ReadFile(filepath.Join(global, "agents", a.ID+".md"))
		if err != nil {
			t.Fatalf("agent %s: %v", a.ID, err)
		}
		entries := entriesForAction(decodePermissionList(t, string(agent)), "skill")
		if a.ID == RoleMaestro {
			if !contains(a.GrantedSkills, SkillProjectInit) {
				t.Errorf("plan agent maestro does not grant project-init: %v", a.GrantedSkills)
			}
			var allowed bool
			for _, entry := range entries {
				if entry == [3]string{"skill", SkillProjectInit, permAllow} {
					allowed = true
				}
			}
			if !allowed {
				t.Errorf("maestro agent file carries no allow entry for project-init: %v", entries)
			}
			continue
		}
		if contains(a.GrantedSkills, SkillProjectInit) {
			t.Errorf("plan agent %s grants project-init", a.ID)
		}
		for _, entry := range entries {
			if entry[0] == "skill" && entry[1] == SkillProjectInit {
				t.Errorf("agent %s carries a skill entry for project-init: %v", a.ID, entry)
			}
		}
	}

	kit2 := writeKitFixture(t, t.TempDir(), map[string][]string{
		RoleMaestro: {SkillContextTask, SkillCommitPR, SkillProjectInit},
	})
	_, err = runInstall(t, kit2, t.TempDir(), false, nil)
	if err == nil {
		t.Fatal("maestro referencing project-init: want refusal")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("maestro referencing project-init: want refusal, got %s", describeInstallErr(err))
	}
	if !hasString(refused.Reasons, `role grants skill "project-init"`) || !hasString(refused.Reasons, RoleMaestro) {
		t.Errorf("refusal does not identify the project-init reference: %v", refused.Reasons)
	}
}

func TestProjectInitSelectsIndependentlyOfProjectDocs(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	initOnly, err := skillselection.FromIDs([]string{SkillProjectInit})
	if err != nil {
		t.Fatal(err)
	}
	global := t.TempDir()
	res, err := runInstall(t, kit, global, false, nil, &initOnly)
	if err != nil {
		t.Fatalf("project-init-only selection: %v", describeInstallErr(err))
	}
	if _, err := os.Stat(filepath.Join(global, "skills", SkillProjectInit, "SKILL.md")); err != nil {
		t.Errorf("project-init not copied under its own selection: %v", err)
	}
	if _, err := os.Stat(filepath.Join(global, "skills", SkillProjectDocs, "SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("project-docs was copied without being selected (err=%v)", err)
	}
	if resolved := res.Plan.SkillsSelection; resolved == nil || !resolved.Has(SkillProjectInit) || resolved.Has(SkillProjectDocs) {
		t.Errorf("resolved selection = %v, want project-init without project-docs", resolved)
	}
	if got := planFor(t, res, RoleMaestro).GrantedSkills; !reflect.DeepEqual(got, []string{SkillContextTask, SkillProjectInit}) {
		t.Errorf("maestro grants = %v, want context-task and project-init under its own selection", got)
	}
	initMaestro, err := os.ReadFile(filepath.Join(global, "agents", RoleMaestro+".md"))
	if err != nil {
		t.Fatal(err)
	}
	var initAllowed bool
	for _, entry := range entriesForAction(decodePermissionList(t, string(initMaestro)), "skill") {
		if entry == [3]string{"skill", SkillProjectInit, permAllow} {
			initAllowed = true
		}
	}
	if !initAllowed {
		t.Error("the project-init selection did not reach maestro's allowlist")
	}

	docsOnly, err := skillselection.FromIDs([]string{SkillProjectDocs})
	if err != nil {
		t.Fatal(err)
	}
	global2 := t.TempDir()
	res2, err := runInstall(t, kit, global2, false, nil, &docsOnly)
	if err != nil {
		t.Fatalf("project-docs-only selection: %v", describeInstallErr(err))
	}
	if _, err := os.Stat(filepath.Join(global2, "skills", SkillProjectDocs, "SKILL.md")); err != nil {
		t.Errorf("project-docs not copied under its own selection: %v", err)
	}
	if _, err := os.Stat(filepath.Join(global2, "skills", SkillProjectInit, "SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("project-init was copied without being selected (err=%v)", err)
	}
	if resolved := res2.Plan.SkillsSelection; resolved == nil || !resolved.Has(SkillProjectDocs) || resolved.Has(SkillProjectInit) {
		t.Errorf("resolved selection = %v, want project-docs without project-init", resolved)
	}
	if got := planFor(t, res2, RoleMaestro).GrantedSkills; contains(got, SkillProjectInit) {
		t.Errorf("maestro grants = %v, want no project-init under a project-docs-only selection", got)
	}
	docsMaestro, err := os.ReadFile(filepath.Join(global2, "agents", RoleMaestro+".md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entriesForAction(decodePermissionList(t, string(docsMaestro)), "skill") {
		if entry[0] == "skill" && entry[1] == SkillProjectInit {
			t.Errorf("the docs-only maestro carries a skill entry for project-init: %v", entry)
		}
	}

	stateDerived, err := runInstall(t, kit, global2, false, nil)
	if err != nil {
		t.Fatalf("state-derived rerun: %v", describeInstallErr(err))
	}
	if resolved := stateDerived.Plan.SkillsSelection; resolved == nil || !resolved.Has(SkillProjectDocs) || resolved.Has(SkillProjectInit) {
		t.Errorf("state-derived selection = %v, want the saved project-docs choice without project-init", resolved)
	}
	if _, err := os.Stat(filepath.Join(global2, "skills", SkillProjectInit, "SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("the state-derived rerun auto-selected project-init (err=%v)", err)
	}
	if got := planFor(t, stateDerived, RoleMaestro).GrantedSkills; contains(got, SkillProjectInit) {
		t.Errorf("state-derived maestro grants = %v, want no project-init under the saved project-docs choice", got)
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
		{"skill", SkillSecurityAPI, permAllow},
		{"skill", SkillSecurityWeb, permAllow},
		{"skill", SkillSecurityMCP, permAllow},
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

	info, err := os.Lstat(configPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("config mode = %v err=%v, want 0600 preserved", info, err)
	}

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

func TestInspectInstalledModelsClassifiesReadOnly(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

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

	freshRoot := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(freshRoot, "agents")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := InspectInstalledModels(freshRoot); err == nil {
		t.Error("symlinked agents directory: want refusal")
	} else if !hasString(err.(*RefusedError).Reasons, "symbolic link") {
		t.Errorf("refusal does not name the symlinked agents directory:\n%s", describeInstallErr(err))
	}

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

func recordHook(stages *[]string) func(string) error {
	return func(s string) error {
		*stages = append(*stages, s)
		return nil
	}
}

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

	for _, path := range res.Written {
		if strings.Contains(path, installmanifest.Dir(global)) {
			t.Errorf("the manifest directory leaked into Written: %s", path)
		}
	}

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

func TestStarterSkillsMatchTheKitCatalog(t *testing.T) {
	if len(starterSkills) != len(skillselection.IDs) {
		t.Fatalf("starterSkills has %d entries, want the catalog's %d", len(starterSkills), len(skillselection.IDs))
	}
	for i := range starterSkills {
		if starterSkills[i] != skillselection.IDs[i] {
			t.Errorf("starterSkills[%d] = %q, want the catalog's %q", i, starterSkills[i], skillselection.IDs[i])
		}
	}
}

func TestExplicitCoreSelectionMinimalInstall(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	core := skillselection.Core()

	res, err := runInstall(t, kit, global, false, nil, &core)
	if err != nil {
		t.Fatalf("core-only install: %v", describeInstallErr(err))
	}
	if resolved := res.Plan.SkillsSelection; resolved == nil || resolved.Len() != 1 || !resolved.Has(skillselection.Mandatory) {
		t.Fatalf("plan selection = %v, want the mandatory skill alone", resolved)
	}

	entries, err := os.ReadDir(filepath.Join(global, "skills"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != skillselection.Mandatory {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("skills = %v, want exactly [%s]", names, skillselection.Mandatory)
	}

	if got := planFor(t, res, RoleMaestro).GrantedSkills; !reflect.DeepEqual(got, []string{skillselection.Mandatory}) {
		t.Errorf("maestro grants = %v, want [%s]", got, skillselection.Mandatory)
	}
	for _, id := range []string{RoleBuilder, RoleResearcher} {
		if got := planFor(t, res, id).GrantedSkills; len(got) != 0 {
			t.Errorf("%s grants = %v, want none under a core selection", id, got)
		}
	}
	maestro, err := os.ReadFile(filepath.Join(global, "agents", RoleMaestro+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(maestro), skillselection.Mandatory) {
		t.Error("the core maestro file lost the mandatory skill's allowlist entry")
	}
	for _, banned := range []string{SkillReact, SkillCommitPR} {
		if strings.Contains(string(maestro), banned) {
			t.Errorf("the core maestro file still grants %s", banned)
		}
	}

	saved, err := skillselection.LoadSelection(global, skillselection.HarnessOpencode)
	if err != nil {
		t.Fatalf("loading the selection state: %v", err)
	}
	if saved == nil || saved.Len() != 1 || !saved.Has(skillselection.Mandatory) {
		t.Fatalf("saved selection = %v, want the mandatory skill alone", saved)
	}
}

// TestExplicitSelectionWritesStateOnceAndRerunsReuseIt pins the state
// lifecycle: the first explicit run records the choice, an identical
// rerun plans no state write at all, and a later run with no explicit
// choice composes under the saved state — never rewriting it — and
// produces byte-identical agents.
func TestExplicitSelectionWritesStateOnceAndRerunsReuseIt(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	sel, err := skillselection.FromIDs([]string{SkillCommitPR})
	if err != nil {
		t.Fatal(err)
	}

	var stages []string
	if _, err := runInstall(t, kit, global, false, recordHook(&stages), &sel); err != nil {
		t.Fatalf("explicit-selection install: %v", describeInstallErr(err))
	}
	if !hasString(stages, "selection:write") {
		t.Errorf("an explicit selection never fired its write stage: %v", stages)
	}
	stateBefore, err := os.ReadFile(skillselection.StatePath(global))
	if err != nil {
		t.Fatalf("reading the selection state: %v", err)
	}
	maestroBefore, err := os.ReadFile(filepath.Join(global, "agents", RoleMaestro+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(maestroBefore), SkillCommitPR) {
		t.Fatal("the commit-pr selection did not reach maestro's allowlist")
	}

	stages = nil
	if _, err := runInstall(t, kit, global, false, recordHook(&stages), &sel); err != nil {
		t.Fatalf("identical explicit rerun: %v", describeInstallErr(err))
	}
	if hasString(stages, "selection:write") {
		t.Errorf("a byte-identical state fired the write stage: %v", stages)
	}

	stages = nil
	res, err := runInstall(t, kit, global, false, recordHook(&stages))
	if err != nil {
		t.Fatalf("state-derived rerun: %v", describeInstallErr(err))
	}
	if hasString(stages, "selection:write") {
		t.Errorf("a state-derived run fired the selection stage: %v", stages)
	}
	if resolved := res.Plan.SkillsSelection; resolved == nil || !resolved.Has(SkillCommitPR) || resolved.Has(SkillGo) {
		t.Errorf("state-derived selection = %v, want the saved commit-pr choice", resolved)
	}
	maestroAfter, err := os.ReadFile(filepath.Join(global, "agents", RoleMaestro+".md"))
	if err != nil || string(maestroAfter) != string(maestroBefore) {
		t.Errorf("the state-derived rerun recomposed maestro differently: err=%v", err)
	}
	stateAfter, err := os.ReadFile(skillselection.StatePath(global))
	if err != nil || string(stateAfter) != string(stateBefore) {
		t.Errorf("a state-derived run rewrote the selection state: err=%v", err)
	}
}

// TestCorruptSelectionStateRefusesEvenDryRun pins the fail-closed
// rule: a state that exists but cannot be validated refuses the run
// before anything is planned — even a dry run — and is never silently
// replaced by a fresh default.
func TestCorruptSelectionStateRefusesEvenDryRun(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	writeFileT(t, skillselection.StatePath(global), "not a selection state\n", 0o644)
	before := allPaths(t, global)

	_, err := runInstall(t, kit, global, true, nil)
	if err == nil {
		t.Fatal("a corrupt selection state must refuse even a dry run")
	}
	refused, ok := err.(*RefusedError)
	if !ok {
		t.Fatalf("error type = %T, want *RefusedError:\n%s", err, describeInstallErr(err))
	}
	if !hasString(refused.Reasons, skillselection.StatePath(global)) {
		t.Errorf("refusal does not name the state file: %v", refused.Reasons)
	}
	if _, err := runInstall(t, kit, global, false, nil); err == nil {
		t.Fatal("a corrupt selection state must refuse a real run")
	}
	if after := allPaths(t, global); !reflect.DeepEqual(before, after) {
		t.Errorf("the refused runs changed the tree: %v", after)
	}
}

func TestSelectionStateUnwindsOnLaterFailure(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)

	global := t.TempDir()
	core := skillselection.Core()
	_, err := runInstall(t, kit, global, false, failedAt("verify"), &core)
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	if _, err := os.Lstat(skillselection.StatePath(global)); !os.IsNotExist(err) {
		t.Errorf("the rolled-back run left the selection state behind (lstat: %v)", err)
	}
	if _, err := os.Lstat(filepath.Join(global, "agents", RoleMaestro+".md")); !os.IsNotExist(err) {
		t.Errorf("the rolled-back run left an agent behind (lstat: %v)", err)
	}
	if _, err := os.Lstat(filepath.Join(global, "skills", skillselection.Mandatory, "SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("the rolled-back run left the mandatory skill behind (lstat: %v)", err)
	}

	global = t.TempDir()
	prior, err := skillselection.FromIDs([]string{SkillGo})
	if err != nil {
		t.Fatal(err)
	}
	priorBytes, err := skillselection.EncodeSelection(prior, skillselection.HarnessOpencode)
	if err != nil {
		t.Fatal(err)
	}
	writeFileT(t, skillselection.StatePath(global), string(priorBytes), 0o600)

	_, err = runInstall(t, kit, global, false, failedAt("verify"), &core)
	if err == nil {
		t.Fatal("injected verification failure: want error")
	}
	restored, err := os.ReadFile(skillselection.StatePath(global))
	if err != nil || string(restored) != string(priorBytes) {
		t.Errorf("the prior selection state was not restored byte-identically: err=%v", err)
	}
	if info, err := os.Lstat(skillselection.StatePath(global)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("restored state mode = %v err=%v, want 0600", info, err)
	}
}

// TestUnselectedExistingSkillDirKeptNotEnabled pins the rule for a
// skill the selection excludes while a directory already stands at its
// target: nothing is copied, overwritten, backed up, or removed — the
// warning names the kept-but-not-enabled state instead.
func TestUnselectedExistingSkillDirKeptNotEnabled(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	goDir := filepath.Join(global, "skills", SkillGo)
	writeFileT(t, filepath.Join(goDir, "SKILL.md"), "---\nname: go\ndescription: existing\n---\n\nold go body\n", 0o644)
	before := allPaths(t, goDir)

	core := skillselection.Core()
	res, err := runInstall(t, kit, global, false, nil, &core)
	if err != nil {
		t.Fatalf("core-only install over an existing unselected skill: %v", describeInstallErr(err))
	}
	for _, s := range res.Plan.Skills {
		if s.ID == SkillGo && s.Selected {
			t.Errorf("go is marked selected under a core selection")
		}
	}
	if !hasString(res.Plan.Warnings, "kept but not enabled") || !hasString(res.Plan.Warnings, goDir) {
		t.Errorf("warnings = %v, want the kept-but-not-enabled warning naming %s", res.Plan.Warnings, goDir)
	}
	if after := allPaths(t, goDir); !reflect.DeepEqual(before, after) {
		t.Errorf("the unselected skill tree changed:\nbefore=%v\nafter=%v", before, after)
	}
	if data, err := os.ReadFile(filepath.Join(goDir, "SKILL.md")); err != nil || !strings.Contains(string(data), "old go body") {
		t.Errorf("the unselected skill tree was touched: err=%v", err)
	}
	if got := allPaths(t, global); hasString(got, ".agentsync.backup.") {
		t.Errorf("a backup was taken for an unselected skill: %v", got)
	}
}

func TestMarkerBlocksComposeUnderTheRunSelection(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	rolePath := filepath.Join(kit, "roles", RoleMaestro+".md")
	data, err := os.ReadFile(rolePath)
	if err != nil {
		t.Fatal(err)
	}
	marked := strings.Replace(string(data), fixtureRoleBody(RoleMaestro), markedMaestroBody(), 1)
	if marked == string(data) {
		t.Fatal("the marked-body fixture did not apply")
	}
	writeFileT(t, rolePath, marked, 0o644)

	global := t.TempDir()
	sel, err := skillselection.FromIDs([]string{SkillCommitPR})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runInstall(t, kit, global, false, nil, &sel); err != nil {
		t.Fatalf("install with the optional block selected: %v", describeInstallErr(err))
	}
	maestro, err := os.ReadFile(filepath.Join(global, "agents", RoleMaestro+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(maestro), "MARKER-OPTIONAL-BLOCK") {
		t.Error("the selected block's content did not survive composition")
	}
	if strings.Contains(string(maestro), "orchestra:") {
		t.Error("a marker line survived into the composed agent file")
	}

	global = t.TempDir()
	core := skillselection.Core()
	if _, err := runInstall(t, kit, global, false, nil, &core); err != nil {
		t.Fatalf("core-only install: %v", describeInstallErr(err))
	}
	maestro, err = os.ReadFile(filepath.Join(global, "agents", RoleMaestro+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(maestro), "MARKER-OPTIONAL-BLOCK") {
		t.Error("the unselected block survived into the composed agent file")
	}
	if !strings.Contains(string(maestro), "Tail after the optional block") {
		t.Error("the content after a dropped block did not survive")
	}
	if strings.Contains(string(maestro), "orchestra:") {
		t.Error("a marker line survived into the composed agent file")
	}
}

func markedMaestroBody() string {
	return "# Maestro\n\nRole body MARKER-ROLE-maestro.\n\n<!-- orchestra:skills require=\"commit-pr\" -->\nOptional block MARKER-OPTIONAL-BLOCK.\n<!-- orchestra:end -->\n\nTail after the optional block.\n"
}

type recordingMetadata struct {
	metadata.YAMLProcessor
	roleCalls  int
	skillCalls int
}

func (r *recordingMetadata) ProcessRole(data []byte) (metadata.RoleDocument, error) {
	r.roleCalls++
	doc, err := r.YAMLProcessor.ProcessRole(data)
	if err != nil {
		return metadata.RoleDocument{}, err
	}
	doc.Frontmatter.Description = "INJECTED-ROLE-DESC"
	doc.Body += "INJECTED-ROLE-BODY-MARKER\n"
	return doc, nil
}

func (r *recordingMetadata) ProcessSkill(data []byte) (metadata.SkillDocument, error) {
	r.skillCalls++
	return r.YAMLProcessor.ProcessSkill(data)
}

type countingMetadata struct {
	metadata.YAMLProcessor
	roleCalls  int
	skillCalls int
}

func (c *countingMetadata) ProcessRole(data []byte) (metadata.RoleDocument, error) {
	c.roleCalls++
	return c.YAMLProcessor.ProcessRole(data)
}

func (c *countingMetadata) ProcessSkill(data []byte) (metadata.SkillDocument, error) {
	c.skillCalls++
	return c.YAMLProcessor.ProcessSkill(data)
}

type failingSkillMetadata struct {
	metadata.YAMLProcessor
}

func (failingSkillMetadata) ProcessSkill(data []byte) (metadata.SkillDocument, error) {
	return metadata.SkillDocument{}, fmt.Errorf("injected skill metadata failure")
}

func TestRunUsesInjectedMetadataSource(t *testing.T) {
	kitRoot := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()
	src := &recordingMetadata{}
	if _, err := Run(Options{
		KitRoot:    kitRoot,
		GlobalRoot: global,
		Models:     validModels(),
		Now:        fixedClock,
		Metadata:   src,
	}); err != nil {
		t.Fatalf("install with an injected metadata source: %v", describeInstallErr(err))
	}
	if src.roleCalls != 2*len(fixedRoles) {
		t.Errorf("ProcessRole called %d times, want %d (validation plus per-role loading)", src.roleCalls, 2*len(fixedRoles))
	}
	if src.skillCalls != len(starterSkills) {
		t.Errorf("ProcessSkill called %d times, want %d (validation)", src.skillCalls, len(starterSkills))
	}
	maestro, err := os.ReadFile(filepath.Join(global, "agents", RoleMaestro+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(maestro), "INJECTED-ROLE-BODY-MARKER") {
		t.Error("the composed agent did not carry the injected role body")
	}
	if !strings.Contains(string(maestro), "INJECTED-ROLE-DESC") {
		t.Error("the composed agent did not carry the injected role description")
	}
}

func TestRunValidationUsesInjectedMetadataSource(t *testing.T) {
	kitRoot := writeKitFixture(t, t.TempDir(), nil)
	_, err := Run(Options{
		KitRoot:    kitRoot,
		GlobalRoot: t.TempDir(),
		Models:     validModels(),
		Now:        fixedClock,
		Metadata:   failingSkillMetadata{},
	})
	if err == nil {
		t.Fatal("an injected skill metadata failure must fail the install")
	}
	if _, ok := err.(*KitInvalidError); !ok {
		t.Fatalf("error type = %T, want *KitInvalidError:\n%s", err, describeInstallErr(err))
	}
	if got := describeInstallErr(err); !strings.Contains(got, "injected skill metadata failure") {
		t.Errorf("validation problems do not carry the injected failure: %s", got)
	}
}
