package opencodeinstall

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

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

func flatKeys(rules []permRule) []string {
	keys := make([]string, 0, len(rules))
	for _, rule := range rules {
		keys = append(keys, rule.key)
	}
	return keys
}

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

func asNested(t *testing.T, rule permRule) []permRule {
	t.Helper()
	nested, ok := rule.value.([]permRule)
	if !ok {
		t.Fatalf("rule %q is not nested", rule.key)
	}
	return nested
}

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
		wantBase := permDeny
		if spec.id == RoleMaestro || spec.id == RoleScout || spec.id == RoleResearcher {
			wantBase = permAsk
		}
		if got := asFlat(t, ruleFor(t, rules, "*")); got != wantBase {
			t.Errorf("role %s: base rule is %q, want %q", spec.id, got, wantBase)
		}
	}
}

func TestPermissionsWildcardBaseSplitsAskAndDenyRoles(t *testing.T) {
	askRoles := map[string]bool{RoleMaestro: true, RoleScout: true, RoleResearcher: true}
	for _, spec := range fixedRoles {
		rules := permissionsFor(spec)
		if rules[0].key != "*" {
			t.Fatalf("role %s: first rule is %q, want the broad wildcard base kept first", spec.id, rules[0].key)
		}
		got := asFlat(t, rules[0])
		if askRoles[spec.id] {
			if got != permAsk {
				t.Errorf("role %s: wildcard base = %q, want ask", spec.id, got)
			}
			continue
		}
		if got != permDeny {
			t.Errorf("role %s: wildcard base = %q, want deny", spec.id, got)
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
	shell := asNested(t, ruleFor(t, rules, "shell"))
	if got := asFlat(t, ruleFor(t, shell, "*")); got != permAsk {
		t.Errorf("maestro shell base = %q, want ask (the Git/PR allows are narrow carve-outs on top of it)", got)
	}
	wantShellKeys := append([]string{"*"}, maestroShellAllowedCommands...)
	wantShellKeys = append(wantShellKeys, maestroShellDeniedCommands...)
	if got := flatKeys(shell); !equalStrings(got, wantShellKeys) {
		t.Errorf("maestro shell order = %v, want the base ask, the allows, then the denies last (%v)", got, wantShellKeys)
	}
	for _, cmd := range maestroShellAllowedCommands {
		if got := asFlat(t, ruleFor(t, shell, cmd)); got != permAllow {
			t.Errorf("maestro shell %q = %q, want allow", cmd, got)
		}
	}
	for _, cmd := range maestroShellDeniedCommands {
		if got := asFlat(t, ruleFor(t, shell, cmd)); got != permDeny {
			t.Errorf("maestro shell %q = %q, want deny (the denies follow the allows, and the last match wins)", cmd, got)
		}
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
	if got := flatKeys(skill); !equalStrings(got, []string{"*", SkillContextTask, SkillCommitPR}) {
		t.Errorf("maestro skill rules = %v, want context-task and commit-pr granted", got)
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

// TestMaestroShellListsPinTheNarrowGitPRSet pins the literal command
// lists non-circularly: exactly the eight task-scoped Git/PR commands
// are allowed, exactly their dangerous forms are denied, every deny
// refines an allowed command rather than gating something new, and
// nothing else appears anywhere in the lists — wrappers, workflow
// runners, and unlisted git subcommands stay on the broad ask base.
func TestMaestroShellListsPinTheNarrowGitPRSet(t *testing.T) {
	wantAllowed := []string{
		"git status *",
		"git diff *",
		"git log *",
		"git switch -c *",
		"git add *",
		"git commit *",
		"git push *",
		"gh pr create *",
	}
	if !equalStrings(maestroShellAllowedCommands, wantAllowed) {
		t.Errorf("allowed commands = %v, want exactly %v", maestroShellAllowedCommands, wantAllowed)
	}
	wantDenied := []string{
		"git push --force *",
		"git push --force-with-lease *",
		"git push -f *",
		"git push --mirror *",
		"git push --delete *",
		"git push --no-verify *",
		"git commit --amend *",
		"git commit --no-verify *",
	}
	if !equalStrings(maestroShellDeniedCommands, wantDenied) {
		t.Errorf("denied commands = %v, want exactly %v", maestroShellDeniedCommands, wantDenied)
	}
	allowedBare := map[string]bool{}
	for _, cmd := range maestroShellAllowedCommands {
		allowedBare[strings.TrimSuffix(cmd, " *")] = true
	}
	for _, cmd := range maestroShellDeniedCommands {
		refines := false
		for bare := range allowedBare {
			if strings.HasPrefix(cmd, bare+" ") {
				refines = true
				break
			}
		}
		if !refines {
			t.Errorf("denied %q does not refine an allowed command; the base ask already covers it", cmd)
		}
	}
	allCommands := append(append([]string{}, maestroShellAllowedCommands...), maestroShellDeniedCommands...)
	for _, absent := range []string{
		"git *", "gh *", "*",
		"git checkout *", "git reset *", "git clean *", "git branch -d *", "git branch -D *",
		"gh run *", "gh workflow *", "gh pr merge *", "gh pr edit *",
		"make *", "go *", "git wrapper *",
	} {
		if contains(allCommands, absent) {
			t.Errorf("command lists include %q; it must stay on the broad ask base", absent)
		}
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

		for _, key := range []string{"edit", "shell", "webfetch", "websearch", "subagent", "question", "todowrite"} {
			if got := asFlat(t, ruleFor(t, rules, key)); got != permDeny {
				t.Errorf("%s %s = %q, want deny", id, key, got)
			}
		}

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

	// The builder's edit keeps its broad approval-gated base, adds
	// the narrow temporary-directory allows, and re-states the .env
	// posture AFTER those — the last matching entry wins, and V2's
	// "*" matches "/", so an absolute path under a temporary
	// directory still hits the "*.env" patterns.
	tempKeys := tempDirAllowKeys()
	edit := asNested(t, ruleFor(t, rules, "edit"))
	wantEditKeys := append([]string{"*"}, tempKeys...)
	wantEditKeys = append(wantEditKeys, "*.env", "*.env.*", "*.env.example")
	if got := flatKeys(edit); !equalStrings(got, wantEditKeys) {
		t.Errorf("builder edit rules = %v, want base ask, the temporary-directory allows, then the .env posture last (%v)", got, wantEditKeys)
	}
	if got := asFlat(t, ruleFor(t, edit, "*")); got != permAsk {
		t.Errorf("builder edit.* = %q, want ask", got)
	}
	for _, key := range tempKeys {
		if got := asFlat(t, ruleFor(t, edit, key)); got != permAllow {
			t.Errorf("builder edit %q = %q, want allow (the user-requested temporary output)", key, got)
		}
	}
	if got := asFlat(t, ruleFor(t, edit, "*.env")); got != permAsk {
		t.Errorf("builder edit .env = %q, want ask preserved after the temporary allows", got)
	}
	if got := asFlat(t, ruleFor(t, edit, "*.env.*")); got != permAsk {
		t.Errorf("builder edit .env.* = %q, want ask preserved after the temporary allows", got)
	}
	if got := asFlat(t, ruleFor(t, edit, "*.env.example")); got != permAllow {
		t.Errorf("builder edit .env.example = %q, want allow preserved after the temporary allows", got)
	}

	// The narrow outside-the-project exception: a broad deny first,
	// then allows for exactly the canonical temporary directories.
	// Nothing else outside the working directory opens up.
	external := asNested(t, ruleFor(t, rules, "external_directory"))
	wantExtKeys := append([]string{"*"}, tempKeys...)
	if got := flatKeys(external); !equalStrings(got, wantExtKeys) {
		t.Errorf("builder external_directory rules = %v, want the base deny then the temporary-directory allows (%v)", got, wantExtKeys)
	}
	if got := asFlat(t, ruleFor(t, external, "*")); got != permDeny {
		t.Errorf("builder external_directory base = %q, want deny", got)
	}
	for _, key := range tempKeys {
		if got := asFlat(t, ruleFor(t, external, key)); got != permAllow {
			t.Errorf("builder external_directory %q = %q, want allow", key, got)
		}
	}

	// The temporary exception grants no shell: the builder's shell
	// stays the single broad ask it always was.
	if got := asFlat(t, ruleFor(t, rules, "shell")); got != permAsk {
		t.Errorf("builder shell = %q, want ask (approval-gated, filesystem-only; never verification, and never granted for the temporary directories)", got)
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

// TestBuilderTempDirCandidatesNeverCarryUnexpandedVariables keeps the
// builder's exception host-honest: the runtime expands os.TempDir
// before this package ever sees it, so a candidate must never be the
// literal "$TMPDIR" string, which would match no real path.
func TestBuilderTempDirCandidatesNeverCarryUnexpandedVariables(t *testing.T) {
	candidates := builderTempDirCandidates()
	if len(candidates) == 0 {
		t.Fatal("no temporary-directory candidates; the builder exception would silently vanish")
	}
	if !contains(candidates, os.TempDir()) {
		t.Errorf("candidates = %v, want the runtime's os.TempDir() %q among them", candidates, os.TempDir())
	}
	for _, candidate := range candidates {
		if candidate == "" {
			t.Errorf("empty temporary-directory candidate")
			continue
		}
		if strings.Contains(candidate, "$") {
			t.Errorf("candidate %q carries an unexpanded variable reference; the runtime already expands os.TempDir", candidate)
		}
	}
}

// TestCanonicalTempDirsBestEffort pins the canonicalization contract
// with inputs the test controls, so nothing here assumes a specific
// host: empty and root candidates yield nothing (no "/" fallback), a
// real directory canonicalizes through EvalSymlinks where that
// succeeds and to its cleaned absolute form otherwise, duplicates
// expressed differently collapse to one entry, unresolved candidates
// are kept rather than dropped, and order is first-seen.
func TestCanonicalTempDirsBestEffort(t *testing.T) {
	if got := canonicalTempDirs(""); len(got) != 0 {
		t.Errorf("empty candidate yielded %v, want none", got)
	}
	if got := canonicalTempDirs("/"); len(got) != 0 {
		t.Errorf("the root yielded %v, want none — there is no / fallback", got)
	}

	dir := t.TempDir()
	want := filepath.Clean(dir)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		want = filepath.Clean(resolved)
	}
	if got := canonicalTempDirs(dir); len(got) != 1 || got[0] != want {
		t.Errorf("canonicalTempDirs(%q) = %v, want exactly [%q]: EvalSymlinks where it succeeds, the cleaned absolute form otherwise", dir, got, want)
	}

	messy := filepath.Join(dir, "x", "..")
	if got := canonicalTempDirs(dir, dir+"/.", messy); len(got) != 1 || got[0] != want {
		t.Errorf("differently expressed duplicates did not collapse: %v, want exactly [%q]", got, want)
	}

	a := filepath.Join(dir, "a")
	b := filepath.Join(dir, "b")
	if got := canonicalTempDirs(a, b, a); !equalStrings(got, []string{a, b}) {
		t.Errorf("canonicalTempDirs(%q, %q, %q) = %v, want [%q %q]: unresolved candidates are kept, duplicates collapse, order is first-seen", a, b, a, got, a, b)
	}
}

// TestTempDirAllowKeysEndAtDirectoryBoundaries pins the emitted
// resource patterns against the canonical directories they come
// from — each key ends at the directory boundary with "/*", covers
// only paths under the directory, never the root, never an
// unexpanded variable, and never a duplicate.
func TestTempDirAllowKeysEndAtDirectoryBoundaries(t *testing.T) {
	dirs := canonicalTempDirs(builderTempDirCandidates()...)
	keys := tempDirAllowKeys()
	if len(keys) == 0 {
		t.Fatal("no temporary-directory keys; the builder exception would silently vanish")
	}
	want := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		want = append(want, filepath.ToSlash(dir)+"/*")
	}
	if !equalStrings(keys, want) {
		t.Errorf("tempDirAllowKeys = %v, want the boundary form %v", keys, want)
	}
	seen := map[string]bool{}
	for _, key := range keys {
		if !strings.HasSuffix(key, "/*") {
			t.Errorf("key %q does not end at the directory boundary", key)
		}
		if key == "/*" {
			t.Errorf("key %q is a root fallback; there is no / fallback", key)
		}
		if strings.Contains(key, "$") {
			t.Errorf("key %q carries an unexpanded variable reference", key)
		}
		if seen[key] {
			t.Errorf("duplicate key %q", key)
		}
		seen[key] = true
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
	vshell := asNested(t, ruleFor(t, rules, "shell"))
	if got := asFlat(t, ruleFor(t, vshell, "*")); got != permAllow {
		t.Errorf("validator shell.* = %q, want allow (maestro's request is the approval)", got)
	}
	for _, cmd := range []string{"make migrate-reset *", "make down-local-stack *"} {
		if got := asFlat(t, ruleFor(t, vshell, cmd)); got != permDeny {
			t.Errorf("validator shell %q = %q, want deny", cmd, got)
		}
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

func TestPermissionsResearcherWritesStayScoped(t *testing.T) {
	for _, id := range []string{RoleMaestro, RoleRanger, RoleDesigner, RoleScout, RoleValidator} {
		rules := permissionsFor(specByID(t, id))
		if got := asFlat(t, ruleFor(t, rules, "edit")); got != permDeny {
			t.Errorf("%s edit = %q, want deny (only builder and the researcher write)", id, got)
		}
		if got := asFlat(t, ruleFor(t, rules, "external_directory")); got != permDeny {
			t.Errorf("%s external_directory = %q, want deny (only the researcher's draft and the builder's user-requested temporary output live outside)", id, got)
		}
	}
}

func TestGuardrailsTextStatesExternalDirectoryException(t *testing.T) {
	if !strings.Contains(guardrailsText, `"external_directory" access is denied for every role except the
  researcher and a narrow builder exception`) {
		t.Error("guardrails no longer state the external_directory default with the researcher and builder exceptions")
	}
	if !strings.Contains(guardrailsText, `the researcher's "external_directory" rule is "ask", so
  every access outside the working directory requires explicit
  user approval.`) {
		t.Error("guardrails no longer state the researcher's external_directory ask")
	}
	if !strings.Contains(guardrailsText, `The builder alone carries static allows for the
  machine's global temporary directories`) {
		t.Error("guardrails no longer state the builder temporary-directory exception")
	}
	if !strings.Contains(guardrailsText, `no write-only sandbox`) {
		t.Error("guardrails no longer state the builder exception is not a write-only sandbox")
	}
	if !strings.Contains(guardrailsText, `The runtime applies "ask" rules and every prompt they raise is
  honored, never bypassed or presumed answered.`) {
		t.Error("guardrails no longer state the runtime ask gate every researcher draft access still passes through")
	}
}

// TestGuardrailsDriftIsDeliberateAndLegacyFrozen pins the split
// itself: the live guardrails carry the builder exception while the
// frozen legacy half keeps the pre-exception wording byte-for-byte,
// because the legacy researcher snapshot composes through the frozen
// half and must keep matching researcher files older kits wrote.
func TestGuardrailsDriftIsDeliberateAndLegacyFrozen(t *testing.T) {
	if !strings.Contains(legacyGuardrailsText, `"external_directory" access is denied for every role except the
  researcher, whose research-paper workflow keeps its interim draft
  outside the project`) {
		t.Error("the frozen legacy guardrails no longer hold the pre-exception external_directory wording")
	}
	if strings.Contains(legacyGuardrailsText, "temporary directories") || strings.Contains(legacyGuardrailsText, "write-only sandbox") || strings.Contains(legacyGuardrailsText, `Narrow "allow" entries`) {
		t.Error("the frozen legacy guardrails drifted into the current wording")
	}
	if strings.Contains(guardrailsText, `"external_directory" access is denied for every role except the
  researcher, whose research-paper workflow keeps its interim draft
  outside the project`) {
		t.Error("the live guardrails still carry the pre-exception wording")
	}
	if guardrailsText == legacyGuardrailsText {
		t.Error("the live and legacy guardrails texts are identical; the drift is deliberate or the exception never landed")
	}
}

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

	shell := asNested(t, ruleFor(t, permissionsFor(specByID(t, RoleMaestro)), "shell"))
	if got := asFlat(t, ruleFor(t, shell, "*")); got != permAsk {
		t.Fatalf("maestro shell base = %q, want ask (a broad allow would make the persisted-approval wording above a lie)", got)
	}
	for _, nested := range shell {
		effect, ok := nested.value.(string)
		if !ok {
			t.Fatalf("maestro shell rule %q is not flat", nested.key)
		}
		if effect == permAllow {
			if nested.key == "*" || nested.key == "git *" || nested.key == "gh *" {
				t.Errorf("maestro shell allow %q is a broad wildcard, want narrow literal command patterns", nested.key)
			}
			if !strings.HasPrefix(nested.key, "git ") && !strings.HasPrefix(nested.key, "gh ") {
				t.Errorf("maestro shell allow %q is not a Git/PR command pattern", nested.key)
			}
			if !strings.HasSuffix(nested.key, " *") {
				t.Errorf("maestro shell allow %q does not end in the \" *\" command wildcard", nested.key)
			}
		}
	}
}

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

		for _, banned := range []string{"name:", "model_tier:", "capabilities:", "skills:"} {
			if strings.Contains(front, banned) {
				t.Errorf("role %s: frontmatter leaks neutral kit field %q", spec.id, banned)
			}
		}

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

		perms := decodePermissionList(t, content)
		if len(perms) == 0 {
			t.Fatalf("role %s: permissions list is empty", spec.id)
		}

		wantBase := permDeny
		if spec.id == RoleMaestro || spec.id == RoleScout || spec.id == RoleResearcher {
			wantBase = permAsk
		}
		if a, r, e := perms[0][0], perms[0][1], perms[0][2]; a != "*" || r != "*" || e != wantBase {
			t.Errorf("role %s: first entry = {%s %s %s}, want the broad base %q first", spec.id, a, r, e, wantBase)
		}

		knownActions := map[string]bool{"*": true}
		for _, id := range actionIDs {
			knownActions[id] = true
		}
		for i, entry := range perms {
			if !knownActions[entry[0]] {
				t.Errorf("role %s: permissions entry %d has unknown action %q", spec.id, i, entry[0])
			}
		}

		wantRead := [][3]string{
			{"read", "*", permAllow},
			{"read", "*.env", permAsk},
			{"read", "*.env.*", permAsk},
			{"read", "*.env.example", permAllow},
		}
		if got := entriesForAction(perms, "read"); !equalTriples(got, wantRead) {
			t.Errorf("role %s: read entries = %v, want %v", spec.id, got, wantRead)
		}

		wantExt := [][3]string{{"external_directory", "*", permDeny}}
		if spec.id == RoleResearcher {
			wantExt = [][3]string{{"external_directory", "*", permAsk}}
		}
		if spec.id == RoleBuilder {
			// The narrow exception: broad deny first, then the
			// canonical temporary-directory boundaries in order.
			for _, key := range tempDirAllowKeys() {
				wantExt = append(wantExt, [3]string{"external_directory", key, permAllow})
			}
		}
		if got := entriesForAction(perms, "external_directory"); !equalTriples(got, wantExt) {
			t.Errorf("role %s: external_directory entries = %v, want %v", spec.id, got, wantExt)
		}

		wantEdit := [][3]string{{"edit", "*", permDeny}}
		switch {
		case spec.id == RoleBuilder:
			wantEdit = [][3]string{{"edit", "*", permAsk}}
			for _, key := range tempDirAllowKeys() {
				wantEdit = append(wantEdit, [3]string{"edit", key, permAllow})
			}
			wantEdit = append(wantEdit,
				[3]string{"edit", "*.env", permAsk},
				[3]string{"edit", "*.env.*", permAsk},
				[3]string{"edit", "*.env.example", permAllow},
			)
		case spec.id == RoleResearcher:
			wantEdit = [][3]string{{"edit", "*", permAsk}}
		}
		if got := entriesForAction(perms, "edit"); !equalTriples(got, wantEdit) {
			t.Errorf("role %s: edit entries = %v, want %v", spec.id, got, wantEdit)
		}

		wantShell := [][3]string{{"shell", "*", permDeny}}
		switch {
		case spec.id == RoleMaestro:
			wantShell = [][3]string{{"shell", "*", permAsk}}
			for _, cmd := range maestroShellAllowedCommands {
				wantShell = append(wantShell, [3]string{"shell", cmd, permAllow})
			}
			for _, cmd := range maestroShellDeniedCommands {
				wantShell = append(wantShell, [3]string{"shell", cmd, permDeny})
			}
		case spec.id == RoleValidator:
			wantShell = [][3]string{{"shell", "*", permAllow}}
			for _, cmd := range validatorShellDeniedCommands {
				wantShell = append(wantShell, [3]string{"shell", cmd, permDeny})
			}
		case spec.id == RoleBuilder || spec.id == RoleResearcher || spec.id == RoleScout:
			wantShell = [][3]string{{"shell", "*", permAsk}}
		}
		if got := entriesForAction(perms, "shell"); !equalTriples(got, wantShell) {
			t.Errorf("role %s: shell entries = %v, want %v", spec.id, got, wantShell)
		}

		wantWeb := permDeny
		if spec.id == RoleResearcher || spec.id == RoleScout {
			wantWeb = permAllow
		}
		for _, action := range []string{"webfetch", "websearch"} {
			if got := entriesForAction(perms, action); !equalTriples(got, [][3]string{{action, "*", wantWeb}}) {
				t.Errorf("role %s: %s entries = %v, want a flat %s", spec.id, action, got, wantWeb)
			}
		}

		wantTodo := permDeny
		if spec.id == RoleMaestro {
			wantTodo = permAllow
		}
		if got := entriesForAction(perms, "todowrite"); !equalTriples(got, [][3]string{{"todowrite", "*", wantTodo}}) {
			t.Errorf("role %s: todowrite entries = %v, want a flat %s", spec.id, got, wantTodo)
		}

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

	for _, banned := range []string{"MARKER-SKILL", "MARKER-BASE", "make fmt", "make changed"} {
		if strings.Contains(content, banned) {
			t.Errorf("agent body contains %q, which must never be composed in", banned)
		}
	}
	if !strings.HasSuffix(content, guardrailsText) {
		t.Error("agent body does not end with the exact guardrails text")
	}
}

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
	if !strings.HasSuffix(content, legacyGuardrailsText) {
		t.Error("legacy composition does not end with the frozen legacy guardrails text")
	}
	if strings.HasSuffix(content, guardrailsText) {
		t.Error("legacy composition picked up the live guardrails text; the frozen snapshot must not carry the builder exception")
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
