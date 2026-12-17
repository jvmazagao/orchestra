package opencodeinstall

import (
	"errors"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// specByID returns the fixed role spec for an ID.
func specByID(t *testing.T, id string) roleSpec {
	t.Helper()
	for _, spec := range fixedRoles {
		if spec.id == id {
			return spec
		}
	}
	t.Fatalf("no fixed role spec for %q", id)
	return roleSpec{}
}

// flatKeys returns the ordered keys of a rule list.
func flatKeys(rules []permRule) []string {
	keys := make([]string, 0, len(rules))
	for _, rule := range rules {
		keys = append(keys, rule.key)
	}
	return keys
}

// ruleFor returns the rule with the given key.
func ruleFor(t *testing.T, rules []permRule, key string) permRule {
	t.Helper()
	for _, rule := range rules {
		if rule.key == key {
			return rule
		}
	}
	t.Fatalf("no rule for key %q", key)
	return permRule{}
}

// asNested returns a rule's value as nested rules, failing for flat values.
func asNested(t *testing.T, rule permRule) []permRule {
	t.Helper()
	nested, ok := rule.value.([]permRule)
	if !ok {
		t.Fatalf("rule %q is not nested", rule.key)
	}
	return nested
}

// asFlat returns a rule's value as a flat permission string.
func asFlat(t *testing.T, rule permRule) string {
	t.Helper()
	flat, ok := rule.value.(string)
	if !ok {
		t.Fatalf("rule %q is not flat", rule.key)
	}
	return flat
}

func TestPermissionsActionSetIsClosed(t *testing.T) {
	allowed := map[string]bool{"*": true}
	for _, id := range actionIDs {
		allowed[id] = true
	}
	for _, spec := range fixedRoles {
		for _, rule := range permissionsFor(spec) {
			if !allowed[rule.key] {
				t.Errorf("role %s: unknown action key %q", spec.id, rule.key)
			}
		}
	}
}

func TestPermissionsCoverEveryAction(t *testing.T) {
	for _, spec := range fixedRoles {
		rules := permissionsFor(spec)
		if len(rules) != len(actionIDs)+1 {
			t.Errorf("role %s: got %d rules, want the base rule plus all %d actions", spec.id, len(rules), len(actionIDs))
		}
		for _, id := range actionIDs {
			ruleFor(t, rules, id)
		}
		if got := asFlat(t, ruleFor(t, rules, "*")); got != permDeny {
			t.Errorf("role %s: base rule is %q, want broad deny", spec.id, got)
		}
	}
}

func TestPermissionsMaestro(t *testing.T) {
	spec := specByID(t, RoleMaestro)
	rules := permissionsFor(spec)

	wantOrder := append([]string{"*"}, actionIDs...)
	if got := flatKeys(rules); !equalStrings(got, wantOrder) {
		t.Fatalf("maestro rule order = %v, want %v", got, wantOrder)
	}

	read := asNested(t, ruleFor(t, rules, "read"))
	if got := flatKeys(read); !equalStrings(got, []string{"*", "*.env", "*.env.*", "*.env.example"}) {
		t.Errorf("maestro read order = %v", got)
	}
	if got := asFlat(t, ruleFor(t, read, "*")); got != permAllow {
		t.Errorf("maestro read.* = %q, want allow", got)
	}
	if got := asFlat(t, ruleFor(t, read, "*.env")); got != permAsk {
		t.Errorf("maestro read .env = %q, want ask", got)
	}
	if got := asFlat(t, ruleFor(t, read, "*.env.*")); got != permAsk {
		t.Errorf("maestro read .env.* = %q, want ask", got)
	}
	if got := asFlat(t, ruleFor(t, read, "*.env.example")); got != permAllow {
		t.Errorf("maestro read .env.example = %q, want allow", got)
	}

	for _, key := range []string{"glob", "grep"} {
		if got := asFlat(t, ruleFor(t, rules, key)); got != permAllow {
			t.Errorf("maestro %s = %q, want allow", key, got)
		}
	}
	if got := asFlat(t, ruleFor(t, rules, "edit")); got != permDeny {
		t.Errorf("maestro edit = %q, want deny (maestro delegates, never edits)", got)
	}
	if got := asFlat(t, ruleFor(t, rules, "shell")); got != permAsk {
		t.Errorf("maestro shell = %q, want ask", got)
	}
	if got := asFlat(t, ruleFor(t, rules, "question")); got != permAllow {
		t.Errorf("maestro question = %q, want allow", got)
	}
	if got := asFlat(t, ruleFor(t, rules, "todowrite")); got != permAllow {
		t.Errorf("maestro todowrite = %q, want allow (the only role granted it)", got)
	}
	for _, key := range []string{"webfetch", "websearch"} {
		if got := asFlat(t, ruleFor(t, rules, key)); got != permDeny {
			t.Errorf("maestro %s = %q, want deny", key, got)
		}
	}

	skill := asNested(t, ruleFor(t, rules, "skill"))
	if got := flatKeys(skill); !equalStrings(got, []string{"*", SkillContextTask, SkillCompetitiveBrief, SkillMetricsReview, SkillProductBrainstorming, SkillRoadmapUpdate, SkillSprintPlanning, SkillStakeholderUpdate, SkillSynthesizeResearch, SkillWriteSpec, SkillCommitPR}) {
		t.Errorf("maestro skill rules = %v, want context-task, the eight product-management skills, and commit-pr granted", got)
	}
	if got := asFlat(t, ruleFor(t, skill, "*")); got != permDeny {
		t.Errorf("maestro skill base = %q, want deny (no accidental skill grants)", got)
	}

	sub := asNested(t, ruleFor(t, rules, "subagent"))
	if got := flatKeys(sub); !equalStrings(got, []string{"*", RoleRanger, RoleDesigner, RoleBuilder, RoleScout, RoleValidator}) {
		t.Errorf("maestro subagent rules = %v, want only ranger/designer/builder/scout/validator", got)
	}
	for _, id := range []string{RoleRanger, RoleDesigner, RoleBuilder, RoleScout, RoleValidator} {
		if got := asFlat(t, ruleFor(t, sub, id)); got != permAllow {
			t.Errorf("maestro subagent %s = %q, want allow", id, got)
		}
	}
	if contains(flatKeys(sub), RoleResearcher) {
		t.Error("maestro subagent rules include the researcher; want it absent (an independent global agent, not a maestro child)")
	}
	if got := asFlat(t, ruleFor(t, rules, "external_directory")); got != permDeny {
		t.Errorf("maestro external_directory = %q, want deny", got)
	}
}

func TestPermissionsRangerDesignerIdenticalAndBare(t *testing.T) {
	for _, id := range []string{RoleRanger, RoleDesigner} {
		spec := specByID(t, id)
		rules := permissionsFor(spec)

		for _, key := range []string{"glob", "grep"} {
			if got := asFlat(t, ruleFor(t, rules, key)); got != permAllow {
				t.Errorf("%s %s = %q, want allow", id, key, got)
			}
		}
		read := asNested(t, ruleFor(t, rules, "read"))
		if got := asFlat(t, ruleFor(t, read, "*.env")); got != permAsk {
			t.Errorf("%s read .env = %q, want ask preserved", id, got)
		}
		// fixtureAgentsyncYAML now lists fast among shell's tiers —
		// the fast builder's claim — but the tier map is
		// validate-only and grants nothing by itself: the generated
		// permissions still deny these two fast-tier roles shell
		// outright.
		for _, key := range []string{"edit", "shell", "webfetch", "websearch", "subagent", "question", "todowrite"} {
			if got := asFlat(t, ruleFor(t, rules, key)); got != permDeny {
				t.Errorf("%s %s = %q, want deny", id, key, got)
			}
		}
		// Designer must never receive the react or go skills: react is a
		// stack skill, not the design-system skill its role references.
		skillRule := ruleFor(t, rules, "skill")
		if _, isNested := skillRule.value.([]permRule); isNested {
			t.Errorf("%s skill rules are nested; want a flat deny with no grants", id)
		} else if got := asFlat(t, skillRule); got != permDeny {
			t.Errorf("%s skill = %q, want deny", id, got)
		}
		if got := asFlat(t, ruleFor(t, rules, "external_directory")); got != permDeny {
			t.Errorf("%s external_directory = %q, want deny", id, got)
		}
	}
}

func TestPermissionsBuilder(t *testing.T) {
	spec := specByID(t, RoleBuilder)
	rules := permissionsFor(spec)

	edit := asNested(t, ruleFor(t, rules, "edit"))
	if got := flatKeys(edit); !equalStrings(got, []string{"*"}) {
		t.Errorf("builder edit rules = %v, want only a base ask", got)
	}
	if got := asFlat(t, ruleFor(t, edit, "*")); got != permAsk {
		t.Errorf("builder edit.* = %q, want ask", got)
	}
	if got := asFlat(t, ruleFor(t, rules, "shell")); got != permAsk {
		t.Errorf("builder shell = %q, want ask (approval-gated, filesystem-only; never verification)", got)
	}
	skill := asNested(t, ruleFor(t, rules, "skill"))
	if got := flatKeys(skill); !equalStrings(got, []string{"*", SkillReact, SkillPython, SkillGo, SkillNoAISlop}) {
		t.Errorf("builder skill rules = %v, want react, python, go, and the writing skill no-ai-slop granted", got)
	}
	if got := asFlat(t, ruleFor(t, skill, SkillGo)); got != permAllow {
		t.Errorf("builder skill go = %q, want allow (named Go/backend profile)", got)
	}
	if got := asFlat(t, ruleFor(t, skill, SkillNoAISlop)); got != permAllow {
		t.Errorf("builder skill no-ai-slop = %q, want allow (the writing skill, for the writing tasks a spec names)", got)
	}
	for _, key := range []string{"webfetch", "websearch", "subagent", "question", "todowrite"} {
		if got := asFlat(t, ruleFor(t, rules, key)); got != permDeny {
			t.Errorf("builder %s = %q, want deny", key, got)
		}
	}
}

func TestPermissionsResearcher(t *testing.T) {
	spec := specByID(t, RoleResearcher)
	rules := permissionsFor(spec)

	// The independent global researcher: web access is a flat allow,
	// reading stays a nested group that preserves the .env posture,
	// the shell stays approval-gated for read-only investigation, it
	// may ask the user questions, and its skills are exactly the
	// three research skills — the closed set this installer maps for
	// it. The research-paper workflow adds two carve-outs that stay
	// runtime ask gates, unchanged by the role's draft-workflow
	// pre-approval: edit ask for its own file writes (the interim
	// draft and the final paper) and external_directory ask for the
	// draft's temporary location outside the working directory. The
	// role text pre-approves the draft workflow itself — create the
	// draft before researching, update it after every pass, no
	// additional conversational question per draft access — and that
	// pre-approval removes only the extra question, never these
	// gates: every access still passes through the ask prompts
	// normally.
	for _, key := range []string{"glob", "grep", "webfetch", "websearch"} {
		if got := asFlat(t, ruleFor(t, rules, key)); got != permAllow {
			t.Errorf("researcher %s = %q, want allow", key, got)
		}
	}
	read := asNested(t, ruleFor(t, rules, "read"))
	if got := asFlat(t, ruleFor(t, read, "*")); got != permAllow {
		t.Errorf("researcher read.* = %q, want allow", got)
	}
	if got := asFlat(t, ruleFor(t, read, "*.env")); got != permAsk {
		t.Errorf("researcher read .env = %q, want ask preserved", got)
	}
	if got := asFlat(t, ruleFor(t, rules, "shell")); got != permAsk {
		t.Errorf("researcher shell = %q, want ask (read-only investigation, approval-gated; the paper workflow's writes never use the shell)", got)
	}
	if got := asFlat(t, ruleFor(t, rules, "question")); got != permAllow {
		t.Errorf("researcher question = %q, want allow (an interactive principal)", got)
	}
	skill := asNested(t, ruleFor(t, rules, "skill"))
	if got := flatKeys(skill); !equalStrings(got, []string{"*", SkillWebResearch, SkillDocsResearch, SkillPapersResearch}) {
		t.Errorf("researcher skill rules = %v, want exactly the three research skills", got)
	}
	for _, id := range []string{SkillWebResearch, SkillDocsResearch, SkillPapersResearch} {
		if got := asFlat(t, ruleFor(t, skill, id)); got != permAllow {
			t.Errorf("researcher skill %s = %q, want allow", id, got)
		}
	}
	// edit is a runtime ask gate — the paper workflow's own file
	// writes, never a source-code edit. The role text carries that
	// restriction and pre-approves the draft workflow itself (no
	// additional conversational question per draft access); this
	// permission keeps the gate every write still passes through.
	edit := asNested(t, ruleFor(t, rules, "edit"))
	if got := flatKeys(edit); !equalStrings(got, []string{"*"}) {
		t.Errorf("researcher edit rules = %v, want only a base ask", got)
	}
	if got := asFlat(t, ruleFor(t, edit, "*")); got != permAsk {
		t.Errorf("researcher edit.* = %q, want ask (its own research artifacts, approval-gated)", got)
	}
	for _, key := range []string{"subagent", "todowrite"} {
		if got := asFlat(t, ruleFor(t, rules, key)); got != permDeny {
			t.Errorf("researcher %s = %q, want deny", key, got)
		}
	}
	if got := asFlat(t, ruleFor(t, rules, "external_directory")); got != permAsk {
		t.Errorf("researcher external_directory = %q, want ask (the interim draft lives outside the working directory, a runtime gate the pre-approved draft workflow still passes through)", got)
	}
}

func TestPermissionsScout(t *testing.T) {
	spec := specByID(t, RoleScout)
	rules := permissionsFor(spec)

	// The zero-skill maestro child: web access with an
	// approval-gated shell, reading with the .env posture, and no
	// grants anywhere else.
	for _, key := range []string{"glob", "grep", "webfetch", "websearch"} {
		if got := asFlat(t, ruleFor(t, rules, key)); got != permAllow {
			t.Errorf("scout %s = %q, want allow", key, got)
		}
	}
	read := asNested(t, ruleFor(t, rules, "read"))
	if got := asFlat(t, ruleFor(t, read, "*")); got != permAllow {
		t.Errorf("scout read.* = %q, want allow", got)
	}
	if got := asFlat(t, ruleFor(t, read, "*.env")); got != permAsk {
		t.Errorf("scout read .env = %q, want ask preserved", got)
	}
	if got := asFlat(t, ruleFor(t, rules, "shell")); got != permAsk {
		t.Errorf("scout shell = %q, want ask (read-only investigation, approval-gated)", got)
	}
	for _, key := range []string{"edit", "skill", "subagent", "question", "todowrite"} {
		if got := asFlat(t, ruleFor(t, rules, key)); got != permDeny {
			t.Errorf("scout %s = %q, want deny", key, got)
		}
	}
	if got := asFlat(t, ruleFor(t, rules, "external_directory")); got != permDeny {
		t.Errorf("scout external_directory = %q, want deny", got)
	}
}

func TestPermissionsValidator(t *testing.T) {
	spec := specByID(t, RoleValidator)
	rules := permissionsFor(spec)

	// The zero-skill verification child: an approval-gated shell,
	// reading with the .env posture, and no grants anywhere else —
	// no web, no edit, no delegation, no question.
	for _, key := range []string{"glob", "grep"} {
		if got := asFlat(t, ruleFor(t, rules, key)); got != permAllow {
			t.Errorf("validator %s = %q, want allow", key, got)
		}
	}
	read := asNested(t, ruleFor(t, rules, "read"))
	if got := asFlat(t, ruleFor(t, read, "*")); got != permAllow {
		t.Errorf("validator read.* = %q, want allow", got)
	}
	if got := asFlat(t, ruleFor(t, read, "*.env")); got != permAsk {
		t.Errorf("validator read .env = %q, want ask preserved", got)
	}
	if got := asFlat(t, ruleFor(t, rules, "shell")); got != permAsk {
		t.Errorf("validator shell = %q, want ask (verification commands, approval-gated)", got)
	}
	for _, key := range []string{"edit", "webfetch", "websearch", "skill", "subagent", "question", "todowrite"} {
		if got := asFlat(t, ruleFor(t, rules, key)); got != permDeny {
			t.Errorf("validator %s = %q, want deny", key, got)
		}
	}
	if got := asFlat(t, ruleFor(t, rules, "external_directory")); got != permDeny {
		t.Errorf("validator external_directory = %q, want deny", got)
	}
}

// TestPermissionsResearcherWritesStayScoped pins the paper workflow's
// carve-outs against every other role: only the researcher gains
// edit ask and external_directory ask. The scout — the read-only
// investigation child — the validator — the verification child — and
// every other role keep both denied, so the workflow's writes never
// leak into maestro's delegation tree or any other agent's posture.
// The asks are runtime gates and stay asks: the role's draft-workflow
// pre-approval removes only the extra conversational question, never
// the gate itself.
func TestPermissionsResearcherWritesStayScoped(t *testing.T) {
	for _, id := range []string{RoleMaestro, RoleRanger, RoleDesigner, RoleScout, RoleValidator} {
		rules := permissionsFor(specByID(t, id))
		if got := asFlat(t, ruleFor(t, rules, "edit")); got != permDeny {
			t.Errorf("%s edit = %q, want deny (only builder and the researcher write)", id, got)
		}
		if got := asFlat(t, ruleFor(t, rules, "external_directory")); got != permDeny {
			t.Errorf("%s external_directory = %q, want deny (only the researcher's draft lives outside)", id, got)
		}
	}
}

// TestGuardrailsTextStatesExternalDirectoryException pins the shared
// guardrails wording to the permission policy it describes: the
// default is a deny for every role, and the researcher's ask
// exception — the interim draft outside the working directory, every
// access passing through the runtime ask gate — is stated rather
// than contradicted. The "ask" rules bullet now states the runtime
// gate itself — the runtime applies ask and every prompt it raises
// is honored — which is the gate every researcher draft access
// still passes through, even though the role text pre-approves the
// draft workflow itself and adds no conversational question of its
// own. The guardrails bytes are shared with the frozen legacy
// migration fingerprint (recomposed from the same const), so a
// wording change here moves that fingerprint: this change is
// deliberate, and this test pins the wording as it now stands.
func TestGuardrailsTextStatesExternalDirectoryException(t *testing.T) {
	if !strings.Contains(guardrailsText, `"external_directory" access is denied for every role except the
  researcher`) {
		t.Error("guardrails no longer state the external_directory default with the researcher exception")
	}
	if !strings.Contains(guardrailsText, `the researcher's "external_directory" rule is
  "ask"`) {
		t.Error("guardrails no longer state the researcher's external_directory ask")
	}
	if !strings.Contains(guardrailsText, `The runtime applies "ask" rules and every prompt they raise is
  honored, never bypassed or presumed answered.`) {
		t.Error("guardrails no longer state the runtime ask gate every researcher draft access still passes through")
	}
}

// TestGuardrailsTextStatesPersistedApprovalLimit pins the replaced
// "ask" bullet's own limits: a persisted approval the host
// recognizes ("Allow always") for a call the role's own text
// authorizes adds no redundant conversational question, a stricter
// effective rule still requiring approval for each use keeps
// asking, and a task's authorization never converts an "ask" rule
// into "allow". The maestro shell rule stays a flat ask with no
// command-level allows: no Git/PR allowlist is generated.
func TestGuardrailsTextStatesPersistedApprovalLimit(t *testing.T) {
	if !strings.Contains(guardrailsText, `Where the host
  recognizes a persisted approval (an "Allow always" choice) for a
  call the role's own text authorizes, no redundant conversational
  question is added on top`) {
		t.Error("guardrails no longer state the persisted-approval recognition without a redundant conversational ask")
	}
	if !strings.Contains(guardrailsText, `a stricter effective rule still
  requiring explicit approval for each use keeps asking for each
  use`) {
		t.Error("guardrails no longer keep per-use approval where a stricter effective rule requires it")
	}
	if !strings.Contains(guardrailsText, `a task's authorization never converts an "ask" rule
  into "allow"`) {
		t.Error("guardrails no longer state that a task's authorization never converts ask into allow")
	}
	if strings.Contains(guardrailsText, `"ask" rules require explicit user approval for each use.`) {
		t.Error("guardrails still carry the unconditional per-use ask wording")
	}

	// The maestro shell rule stays a flat ask — no command-level
	// carve-outs are generated for Git/PR or anything else.
	shell := ruleFor(t, permissionsFor(specByID(t, RoleMaestro)), "shell")
	if _, isNested := shell.value.([]permRule); isNested {
		t.Fatalf("maestro shell rule is nested with command allows, want a flat ask")
	}
	if got := asFlat(t, shell); got != permAsk {
		t.Errorf("maestro shell = %q, want a flat ask with no command allows", got)
	}
}

// testRole builds a minimal roleDoc for composition tests.
func testRole(id, body string) *roleDoc {
	return &roleDoc{
		Path:        "roles/" + id + ".md",
		ID:          id,
		Description: "Test description for " + id + " — planning, with a colon: and commas.",
		Body:        body,
	}
}

func TestAgentMarkdownFrontmatterOrderAndFields(t *testing.T) {
	for _, spec := range fixedRoles {
		model := "provider/m-" + spec.id
		content, err := agentMarkdown(testRole(spec.id, "# "+spec.id+"\n\nRole body MARKER-"+spec.id+".\n"), spec, model)
		if err != nil {
			t.Fatalf("role %s: agentMarkdown: %v", spec.id, err)
		}
		front, err := frontmatterBlock(content)
		if err != nil {
			t.Fatalf("role %s: %v", spec.id, err)
		}
		// Ordered: description, then mode, then model, then permissions.
		di := strings.Index(front, "description:")
		mi := strings.Index(front, "mode:")
		moi := strings.Index(front, "model:")
		pi := strings.Index(front, "permissions:")
		if di < 0 || mi < 0 || moi < 0 || pi < 0 || !(di < mi && mi < moi && moi < pi) {
			t.Errorf("role %s: frontmatter keys not in description→mode→model→permissions order", spec.id)
		}
		if !strings.Contains(front, "model: "+model) {
			t.Errorf("role %s: explicit model choice %q missing from frontmatter", spec.id, model)
		}
		// No neutral kit role fields leak into the agent frontmatter.
		for _, banned := range []string{"name:", "model_tier:", "capabilities:", "skills:"} {
			if strings.Contains(front, banned) {
				t.Errorf("role %s: frontmatter leaks neutral kit field %q", spec.id, banned)
			}
		}
		// The emitted YAML must round-trip with the intended values.
		var decoded map[string]any
		if err := yaml.Unmarshal([]byte(front), &decoded); err != nil {
			t.Fatalf("role %s: frontmatter does not parse: %v", spec.id, err)
		}
		if got := decoded["mode"]; got != spec.mode {
			t.Errorf("role %s: decoded mode = %v, want %q", spec.id, got, spec.mode)
		}
		if got := decoded["model"]; got != model {
			t.Errorf("role %s: decoded model = %v, want %q", spec.id, got, model)
		}
		// OpenCode V2 permissions are an ORDERED LIST of
		// {action, resource, effect} entries; a nested action mapping
		// is not valid V2.
		perms := decodePermissionList(t, content)
		if len(perms) == 0 {
			t.Fatalf("role %s: permissions list is empty", spec.id)
		}
		// The broad base deny is the FIRST entry: with ordered rules
		// the last match wins, so the default comes first and every
		// carve-out follows it.
		if a, r, e := perms[0][0], perms[0][1], perms[0][2]; a != "*" || r != "*" || e != permDeny {
			t.Errorf("role %s: first entry = {%s %s %s}, want the broad base deny first", spec.id, a, r, e)
		}
		// Every action stays inside the closed set; nothing can smuggle
		// a capability in through an unknown action ID.
		knownActions := map[string]bool{"*": true}
		for _, id := range actionIDs {
			knownActions[id] = true
		}
		for i, entry := range perms {
			if !knownActions[entry[0]] {
				t.Errorf("role %s: permissions entry %d has unknown action %q", spec.id, i, entry[0])
			}
		}
		// The read group flattens in child order: broad allow first,
		// then the .env ask posture, then the .env.example allow.
		wantRead := [][3]string{
			{"read", "*", permAllow},
			{"read", "*.env", permAsk},
			{"read", "*.env.*", permAsk},
			{"read", "*.env.example", permAllow},
		}
		if got := entriesForAction(perms, "read"); !equalTriples(got, wantRead) {
			t.Errorf("role %s: read entries = %v, want %v", spec.id, got, wantRead)
		}
		// external_directory is flatly denied for every role except the
		// researcher, whose research-paper workflow keeps its interim
		// draft outside the working directory; the researcher's is a
		// flat ask.
		wantExt := [][3]string{{"external_directory", "*", permDeny}}
		if spec.id == RoleResearcher {
			wantExt = [][3]string{{"external_directory", "*", permAsk}}
		}
		if got := entriesForAction(perms, "external_directory"); !equalTriples(got, wantExt) {
			t.Errorf("role %s: external_directory entries = %v, want %v", spec.id, got, wantExt)
		}
		// edit is a flat deny everywhere except the two writing roles:
		// builder for its task's files, researcher for its research
		// artifacts — both an approval-gated ask, never an allow.
		wantEdit := [][3]string{{"edit", "*", permDeny}}
		if spec.id == RoleBuilder || spec.id == RoleResearcher {
			wantEdit = [][3]string{{"edit", "*", permAsk}}
		}
		if got := entriesForAction(perms, "edit"); !equalTriples(got, wantEdit) {
			t.Errorf("role %s: edit entries = %v, want %v", spec.id, got, wantEdit)
		}
		// Web access is researcher-and-scout-only.
		wantWeb := permDeny
		if spec.id == RoleResearcher || spec.id == RoleScout {
			wantWeb = permAllow
		}
		for _, action := range []string{"webfetch", "websearch"} {
			if got := entriesForAction(perms, action); !equalTriples(got, [][3]string{{action, "*", wantWeb}}) {
				t.Errorf("role %s: %s entries = %v, want a flat %s", spec.id, action, got, wantWeb)
			}
		}
		// todowrite is maestro-only: exactly one broad entry, an
		// allow for maestro and an explicit deny for every other role.
		wantTodo := permDeny
		if spec.id == RoleMaestro {
			wantTodo = permAllow
		}
		if got := entriesForAction(perms, "todowrite"); !equalTriples(got, [][3]string{{"todowrite", "*", wantTodo}}) {
			t.Errorf("role %s: todowrite entries = %v, want a flat %s", spec.id, got, wantTodo)
		}
		// Subagents are maestro-only, as an allowlist group that
		// covers ranger/designer/builder/scout/validator — never the
		// independent global researcher.
		wantSubagent := [][3]string{{"subagent", "*", permDeny}}
		if spec.id == RoleMaestro {
			wantSubagent = [][3]string{
				{"subagent", "*", permDeny},
				{"subagent", RoleRanger, permAllow},
				{"subagent", RoleDesigner, permAllow},
				{"subagent", RoleBuilder, permAllow},
				{"subagent", RoleScout, permAllow},
				{"subagent", RoleValidator, permAllow},
			}
		}
		if got := entriesForAction(perms, "subagent"); !equalTriples(got, wantSubagent) {
			t.Errorf("role %s: subagent entries = %v, want %v", spec.id, got, wantSubagent)
		}
	}
}

func TestAgentMarkdownBodyComposition(t *testing.T) {
	spec := specByID(t, RoleBuilder)
	content, err := agentMarkdown(testRole(RoleBuilder, "# Builder\n\nRole body MARKER-BODY.\n"), spec, "provider/m-builder")
	if err != nil {
		t.Fatalf("agentMarkdown: %v", err)
	}
	if !strings.Contains(content, "MARKER-BODY") {
		t.Error("agent body does not contain the role body")
	}
	if !strings.Contains(content, "## Boundaries enforced by this agent file") {
		t.Error("agent body does not contain the guardrails section")
	}
	// Skills are copied as assets, never injected into agent bodies, and
	// AGENTS.base.md is not composed into the body (its verification
	// section conflicts with the roles that run no verification: the
	// no-shell subagents and the builder's filesystem-only shell).
	for _, banned := range []string{"MARKER-SKILL", "MARKER-BASE", "make fmt", "make changed"} {
		if strings.Contains(content, banned) {
			t.Errorf("agent body contains %q, which must never be composed in", banned)
		}
	}
	if !strings.HasSuffix(content, guardrailsText) {
		t.Error("agent body does not end with the exact guardrails text")
	}
}

// TestLegacyResearcherMarkdownMatchesFrozenSubagentComposition locks
// the migration fingerprint's shape: the frozen composition is a
// subagent researcher with the former permission set — web allow,
// approval-gated shell, no skills, no question — under a variable
// model line, in the same file shape every generated agent uses.
func TestLegacyResearcherMarkdownMatchesFrozenSubagentComposition(t *testing.T) {
	const model = "provider/m-legacyresearcher"
	content, err := legacyResearcherMarkdown(model)
	if err != nil {
		t.Fatalf("legacyResearcherMarkdown: %v", err)
	}
	front, err := frontmatterBlock(content)
	if err != nil {
		t.Fatalf("legacy composition: %v", err)
	}
	di := strings.Index(front, "description:")
	mi := strings.Index(front, "mode:")
	moi := strings.Index(front, "model:")
	pi := strings.Index(front, "permissions:")
	if di < 0 || mi < 0 || moi < 0 || pi < 0 || !(di < mi && mi < moi && moi < pi) {
		t.Errorf("legacy frontmatter keys not in description→mode→model→permissions order")
	}
	var decoded map[string]any
	if err := yaml.Unmarshal([]byte(front), &decoded); err != nil {
		t.Fatalf("legacy frontmatter does not parse: %v", err)
	}
	if got := decoded["mode"]; got != ModeSubagent {
		t.Errorf("legacy mode = %v, want %q (the former maestro-spawned subagent)", got, ModeSubagent)
	}
	if got := decoded["model"]; got != model {
		t.Errorf("legacy model = %v, want %q", got, model)
	}
	perms := decodePermissionList(t, content)
	if len(perms) == 0 || perms[0] != [3]string{"*", "*", permDeny} {
		t.Errorf("legacy permissions do not open with the broad base deny: %v", perms)
	}
	if got := entriesForAction(perms, "read"); !equalTriples(got, [][3]string{
		{"read", "*", permAllow},
		{"read", "*.env", permAsk},
		{"read", "*.env.*", permAsk},
		{"read", "*.env.example", permAllow},
	}) {
		t.Errorf("legacy read rules = %v, want the .env posture preserved", got)
	}
	for _, action := range []string{"glob", "grep", "webfetch", "websearch"} {
		if got := entriesForAction(perms, action); !equalTriples(got, [][3]string{{action, "*", permAllow}}) {
			t.Errorf("legacy %s rules = %v, want a flat allow", action, got)
		}
	}
	if got := entriesForAction(perms, "shell"); !equalTriples(got, [][3]string{{"shell", "*", permAsk}}) {
		t.Errorf("legacy shell rules = %v, want a flat ask", got)
	}
	for _, action := range []string{"edit", "skill", "subagent", "question", "external_directory"} {
		if got := entriesForAction(perms, action); !equalTriples(got, [][3]string{{action, "*", permDeny}}) {
			t.Errorf("legacy %s rules = %v, want a flat deny", action, got)
		}
	}
	if !strings.Contains(content, "You research sources. Maestro triggers you") {
		t.Error("legacy composition does not carry the frozen former role body")
	}
	if !strings.HasSuffix(content, guardrailsText) {
		t.Error("legacy composition does not end with the exact guardrails text")
	}
}

func TestNormalizeBody(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"\n\n# Title\n\ntext\n", "# Title\n\ntext\n"},
		{"# Title", "# Title\n"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := normalizeBody(tc.in); got != tc.want {
			t.Errorf("normalizeBody(%q) = %q, want %q", tc.in, got, tc.want)
		}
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

// decodePermissionList decodes a composed agent file into the ordered
// {action, resource, effect} triples of its frontmatter permissions
// list — the only form OpenCode V2 supports. It fails the test when the
// frontmatter does not parse, when permissions is not a list, or when any
// entry is not exactly the three non-empty string fields.
func decodePermissionList(t *testing.T, content string) [][3]string {
	t.Helper()
	front, err := frontmatterBlock(content)
	if err != nil {
		t.Fatalf("frontmatter: %v", err)
	}
	var decoded map[string]any
	if err := yaml.Unmarshal([]byte(front), &decoded); err != nil {
		t.Fatalf("frontmatter does not parse: %v", err)
	}
	perms, ok := decoded["permissions"].([]any)
	if !ok {
		t.Fatalf("permissions did not decode to a list: %#v", decoded["permissions"])
	}
	triples := make([][3]string, 0, len(perms))
	for i, raw := range perms {
		entry, ok := raw.(map[string]any)
		if !ok || len(entry) != 3 {
			t.Fatalf("permissions entry %d is not exactly {action, resource, effect}: %#v", i, raw)
		}
		action, aok := entry["action"].(string)
		resource, rok := entry["resource"].(string)
		effect, eok := entry["effect"].(string)
		if !aok || !rok || !eok || action == "" || resource == "" || effect == "" {
			t.Fatalf("permissions entry %d has a missing or non-string field: %#v", i, entry)
		}
		triples = append(triples, [3]string{action, resource, effect})
	}
	return triples
}

// entriesForAction returns the ordered entries of one action from a
// decoded permissions list, so tests can assert exact rules instead of
// weak substring matches.
func entriesForAction(perms [][3]string, action string) [][3]string {
	var out [][3]string
	for _, entry := range perms {
		if entry[0] == action {
			out = append(out, entry)
		}
	}
	return out
}

func equalStrings(a, b []string) bool {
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

// equalTriples compares two ordered lists of {action, resource, effect}
// triples.
func equalTriples(a, b [][3]string) bool {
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
