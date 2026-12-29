package skillselection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentkit/internal/metadata"
)

func writeSkillFile(t *testing.T, kitRoot, id, name, description string) string {
	t.Helper()
	dir := filepath.Join(kitRoot, "skills", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "SKILL.md")
	body := "---\nname: " + name + "\ndescription: " + description + "\n---\n\n# " + name + "\n\nBody.\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeStubKit(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, id := range IDs {
		writeSkillFile(t, dir, id, id, id+" description.")
	}
	return dir
}

func wantIDs(t *testing.T, sel Selection, ids ...string) {
	t.Helper()
	got := sel.IDs()
	if len(got) != len(ids) {
		t.Fatalf("selection has ids %v, want %v", got, ids)
	}
	for i, id := range got {
		if id != ids[i] {
			t.Fatalf("selection has ids %v, want %v", got, ids)
		}
	}
}

func TestAllCoversEveryStarterSkill(t *testing.T) {
	sel := All()
	if sel.Len() != len(IDs) {
		t.Fatalf("All selects %d skills, want %d", sel.Len(), len(IDs))
	}
	for _, id := range IDs {
		if !sel.Has(id) {
			t.Fatalf("All does not select %s", id)
		}
	}
}

func TestCoreIsMandatoryOnly(t *testing.T) {
	sel := Core()
	wantIDs(t, sel, Mandatory)
}

func TestSelectionIDsAreCanonicalRegardlessOfInputOrder(t *testing.T) {
	// Both opposite input orders must resolve to the same canonical
	// order: IDs order (context-task, react, python, go, ...) with the
	// mandatory skill first — never the order the ids were given in.
	for _, in := range [][]string{{"react", "go"}, {"go", "react"}} {
		sel, err := FromIDs(in)
		if err != nil {
			t.Fatalf("FromIDs(%q): %v", in, err)
		}
		wantIDs(t, sel, "context-task", "react", "go")
	}
}

func TestFromIDsIncludesMandatoryAutomatically(t *testing.T) {
	sel, err := FromIDs([]string{"react"})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, sel, "context-task", "react")

	empty, err := FromIDs(nil)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, empty, Mandatory)
}

func TestFromIDsRejectsUnknownID(t *testing.T) {
	_, err := FromIDs([]string{"react", "bogus"})
	if err == nil {
		t.Fatal("an unknown skill id must be an error")
	}
	for _, want := range []string{"bogus", "starter skills"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q must mention %q", err.Error(), want)
		}
	}
}

func TestFromIDsRejectsRepeatedID(t *testing.T) {
	_, err := FromIDs([]string{"react", "react"})
	if err == nil {
		t.Fatal("a repeated skill id must be an error")
	}
	if !strings.Contains(err.Error(), `"react" is repeated`) {
		t.Fatalf("error %q must name the repeated id", err.Error())
	}
}

func TestFromIDsRejectsPartialResearchGroup(t *testing.T) {
	_, err := FromIDs([]string{"web-research"})
	if err == nil {
		t.Fatal("a partial research group must be an error")
	}
	for _, want := range []string{"indivisible", "docs-research", "papers-research"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q must mention %q", err.Error(), want)
		}
	}

	two, err := FromIDs([]string{"web-research", "papers-research"})
	if err == nil {
		t.Fatalf("two of three research skills must still be an error, got %v", two.IDs())
	}

	full, err := FromIDs([]string{"web-research", "docs-research", "papers-research"})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, full, "context-task", "web-research", "docs-research", "papers-research")
}

func TestGroupsCoverSelectableSkillsExactlyOnce(t *testing.T) {
	seen := make(map[string]int)
	for _, g := range Groups {
		if g.Key == "" || g.Label == "" {
			t.Fatalf("group %+v must carry a key and a label", g)
		}
		if idSet()[g.Key] {
			t.Fatalf("group key %q collides with a starter skill id", g.Key)
		}
		for _, id := range g.IDs {
			if !idSet()[id] {
				t.Fatalf("group %s lists %q, which is not a starter skill", g.Key, id)
			}
			if id == Mandatory {
				t.Fatalf("the mandatory skill %s must belong to no group", id)
			}
			seen[id]++
		}
	}
	missing := 0
	for _, id := range IDs {
		if id == Mandatory {
			continue
		}
		if seen[id] == 0 {
			t.Errorf("selectable skill %s belongs to no group", id)
			missing++
		}
		if seen[id] > 1 {
			t.Errorf("selectable skill %s belongs to %d groups", id, seen[id])
		}
	}
	if missing > 0 {
		t.Fatal("every selectable skill must be grouped exactly once")
	}
	atomic := 0
	for _, g := range Groups {
		if g.Atomic {
			atomic++
		}
	}
	if atomic != 1 {
		t.Fatalf("exactly one group must be atomic, found %d", atomic)
	}
}

func TestParseArgNoneAllAndLists(t *testing.T) {
	none, err := ParseArg("none")
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, none, Mandatory)

	all, err := ParseArg("all")
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, all, IDs...)

	list, err := ParseArg("react,python")
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, list, "context-task", "react", "python")

	spaced, err := ParseArg(" react , go ")
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, spaced, "context-task", "react", "go")

	explicit, err := ParseArg("context-task,commit-pr")
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, explicit, "context-task", "commit-pr")
}

func TestParseArgRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		value string
		want  string
	}{
		{"", "the value is empty"},
		{"react,,python", "empty skill id"},
		{"react,bogus", `"bogus" is not one of the starter skills`},
		{"NONE", `"NONE" is not one of the starter skills`},
		{"web-research", "indivisible"},
	}
	for _, tc := range cases {
		_, err := ParseArg(tc.value)
		if err == nil {
			t.Fatalf("ParseArg(%q) must fail", tc.value)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("ParseArg(%q) error %q must mention %q", tc.value, err.Error(), tc.want)
		}
	}
}

func TestLoadCatalogReadsAllStarterSkills(t *testing.T) {
	cat, err := LoadCatalog(writeStubKit(t))
	if err != nil {
		t.Fatal(err)
	}
	entries := cat.Entries()
	if len(entries) != len(IDs) {
		t.Fatalf("catalog has %d entries, want %d", len(entries), len(IDs))
	}
	for i, e := range entries {
		if e.ID != IDs[i] {
			t.Fatalf("entry %d is %s, want %s (canonical order)", i, e.ID, IDs[i])
		}
		if e.Name != e.ID {
			t.Fatalf("entry %s has name %q", e.ID, e.Name)
		}
		if e.Description == "" {
			t.Fatalf("entry %s has no description", e.ID)
		}
	}
	if got := cat.MandatoryEntry(); got.ID != Mandatory {
		t.Fatalf("mandatory entry is %s, want %s", got.ID, Mandatory)
	}
}

func TestLoadCatalogMissingSkillFailsClear(t *testing.T) {
	dir := writeStubKit(t)
	if err := os.RemoveAll(filepath.Join(dir, "skills", "go")); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCatalog(dir)
	if err == nil {
		t.Fatal("a missing starter skill must fail the catalog load")
	}
	for _, want := range []string{"skills/go/SKILL.md", "required starter skill not found"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q must mention %q", err.Error(), want)
		}
	}
}

func TestLoadCatalogInvalidFrontmatterFailsClear(t *testing.T) {
	dir := writeStubKit(t)
	p := filepath.Join(dir, "skills", "react", "SKILL.md")
	if err := os.WriteFile(p, []byte("no frontmatter here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCatalog(dir)
	if err == nil {
		t.Fatal("a SKILL.md without frontmatter must fail the catalog load")
	}
	if !strings.Contains(err.Error(), "skills/react/SKILL.md") || !strings.Contains(err.Error(), "missing YAML frontmatter") {
		t.Fatalf("error %q must name the file and the rule", err.Error())
	}

	if err := os.WriteFile(p, []byte("---\nname: react\ndescription: x\nunknown: y\n---\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = LoadCatalog(dir)
	if err == nil {
		t.Fatal("an unknown frontmatter field must fail the catalog load")
	}
	if !strings.Contains(err.Error(), "invalid frontmatter YAML") {
		t.Fatalf("error %q must name the strict decode failure", err.Error())
	}
}

func TestLoadCatalogNameAndDescriptionValidated(t *testing.T) {
	dir := writeStubKit(t)
	writeSkillFile(t, dir, "python", "not-python", "description.")
	_, err := LoadCatalog(dir)
	if err == nil {
		t.Fatal("a name that does not match the directory must fail the catalog load")
	}
	if !strings.Contains(err.Error(), `name "not-python" does not match the skill directory`) {
		t.Fatalf("error %q must name the mismatch", err.Error())
	}

	writeSkillFile(t, dir, "python", "python", "  ")
	_, err = LoadCatalog(dir)
	if err == nil {
		t.Fatal("an empty description must fail the catalog load")
	}
	if !strings.Contains(err.Error(), "skills/python/SKILL.md: description is required") {
		t.Fatalf("error %q must name the missing description", err.Error())
	}
}

func TestLoadCatalogRefusesSymlinkedSkillFile(t *testing.T) {
	dir := writeStubKit(t)
	real := filepath.Join(dir, "skills", "react", "SKILL.md")
	hidden := filepath.Join(dir, "skills", "react", "SKILL.real.md")
	if err := os.Rename(real, hidden); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(hidden, real); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCatalog(dir)
	if err == nil {
		t.Fatal("a symlinked SKILL.md must be refused")
	}
	if !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("error %q must name the symlink refusal", err.Error())
	}
}

func TestTogglesCoverEverySelectableSkill(t *testing.T) {
	cat, err := LoadCatalog(writeStubKit(t))
	if err != nil {
		t.Fatal(err)
	}
	toggles := cat.Toggles()

	if len(toggles) != len(IDs)-1-2 {
		t.Fatalf("the prompt has %d toggles, want %d", len(toggles), len(IDs)-1-2)
	}

	wantValues := []string{
		"commit-pr",
		"react", "python", "go",
		"research",
		"project-docs", "project-init",
		"no-ai-slop",
		"security-api", "security-web", "security-mcp",
	}
	for i, want := range wantValues {
		if toggles[i].Value != want {
			t.Fatalf("toggle %d has value %s, want %s", i, toggles[i].Value, want)
		}
	}

	first := toggles[0]
	if !strings.HasPrefix(first.Label, "Workflow — commit-pr: ") {
		t.Fatalf("first toggle label %q must lead with the group and the skill name", first.Label)
	}
	if first.IDs[0] != "commit-pr" || len(first.IDs) != 1 {
		t.Fatalf("first toggle must select exactly commit-pr, got %v", first.IDs)
	}

	var research *Toggle
	for i := range toggles {
		if toggles[i].Value == "research" {
			research = &toggles[i]
		}
	}
	if research == nil {
		t.Fatal("the research toggle is missing")
	}
	if research.Label != "Research — web-research, docs-research, papers-research" {
		t.Fatalf("research toggle label %q must list the whole group", research.Label)
	}
	got, err := ResolveToggles([]string{"research"})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, got, "context-task", "web-research", "docs-research", "papers-research")
}

func TestToggleLabelsTruncateLongDescriptions(t *testing.T) {
	dir := writeStubKit(t)
	long := strings.Repeat("long ", 40)
	writeSkillFile(t, dir, "react", "react", long)
	cat, err := LoadCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	toggles := cat.Toggles()
	var react *Toggle
	for i := range toggles {
		if toggles[i].Value == "react" {
			react = &toggles[i]
		}
	}
	if react == nil {
		t.Fatal("the react toggle is missing")
	}
	runes := []rune(react.Label)
	if len(runes) > len("Stack — react: ")+maxToggleDescription {
		t.Fatalf("toggle label %q exceeds the capped description length", react.Label)
	}
	if !strings.HasSuffix(react.Label, "…") {
		t.Fatalf("a truncated toggle label must end with an ellipsis, got %q", react.Label)
	}
}

func TestResolveTogglesExpandsGroupsAndIndividuals(t *testing.T) {
	cat, err := LoadCatalog(writeStubKit(t))
	if err != nil {
		t.Fatal(err)
	}
	_ = cat

	got, err := ResolveToggles([]string{"research", "react", "commit-pr"})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, got, "context-task", "commit-pr", "react", "web-research", "docs-research", "papers-research")

	none, err := ResolveToggles(nil)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, none, Mandatory)
}

func TestDocsSkillsSelectIndependently(t *testing.T) {
	cat, err := LoadCatalog(writeStubKit(t))
	if err != nil {
		t.Fatal(err)
	}
	toggles := cat.Toggles()
	var docsToggles []Toggle
	for _, tg := range toggles {
		if tg.Value == "project-docs" || tg.Value == "project-init" {
			docsToggles = append(docsToggles, tg)
		}
	}
	if len(docsToggles) != 2 {
		t.Fatalf("the Docs group must expose one toggle per skill, got %d", len(docsToggles))
	}
	for _, tg := range docsToggles {
		if !strings.HasPrefix(tg.Label, "Docs — ") {
			t.Fatalf("toggle %q must lead with the Docs group label", tg.Label)
		}
		if len(tg.IDs) != 1 {
			t.Fatalf("toggle %q must select exactly one skill, got %v", tg.Value, tg.IDs)
		}
	}

	initOnly, err := ResolveToggles([]string{"project-init"})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, initOnly, "context-task", "project-init")

	docsOnly, err := ResolveToggles([]string{"project-docs"})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, docsOnly, "context-task", "project-docs")

	both, err := ResolveToggles([]string{"project-docs", "project-init"})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, both, "context-task", "project-docs", "project-init")
}

func TestResolveTogglesRejectsUnknownAndMandatoryValues(t *testing.T) {
	_, err := ResolveToggles([]string{"bogus"})
	if err == nil {
		t.Fatal("an unknown prompt value must be an error")
	}
	if !strings.Contains(err.Error(), `"bogus" is not a starter skill or a group`) {
		t.Fatalf("error %q must name the unknown value", err.Error())
	}

	_, err = ResolveToggles([]string{Mandatory})
	if err == nil {
		t.Fatal("the mandatory skill must never be a prompt value")
	}
	if !strings.Contains(err.Error(), "mandatory") {
		t.Fatalf("error %q must name the mandatory rule", err.Error())
	}

	_, err = ResolveToggles([]string{"react", "react"})
	if err == nil {
		t.Fatal("a repeated prompt value must be an error")
	}
}

type stubSkillMetadata struct {
	calls     int
	first     []byte
	transform func(doc metadata.SkillDocument) metadata.SkillDocument
}

func (s *stubSkillMetadata) ProcessSkill(data []byte) (metadata.SkillDocument, error) {
	s.calls++
	if s.first == nil {
		s.first = data
	}
	doc, err := metadata.YAMLProcessor{}.ProcessSkill(data)
	if err != nil {
		return metadata.SkillDocument{}, err
	}
	if s.transform != nil {
		doc = s.transform(doc)
	}
	return doc, nil
}

func TestLoadCatalogWithMetadataUsesInjectedSource(t *testing.T) {
	dir := writeStubKit(t)
	src := &stubSkillMetadata{transform: func(doc metadata.SkillDocument) metadata.SkillDocument {
		doc.Frontmatter.Description = "Injected description."
		return doc
	}}
	cat, err := LoadCatalogWithMetadata(dir, src)
	if err != nil {
		t.Fatalf("LoadCatalogWithMetadata: %v", err)
	}
	if src.calls != len(IDs) {
		t.Fatalf("ProcessSkill called %d times, want %d", src.calls, len(IDs))
	}
	first, err := os.ReadFile(filepath.Join(dir, "skills", IDs[0], "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(src.first) != string(first) {
		t.Fatalf("ProcessSkill received %q, want the skill file's own bytes", src.first)
	}
	for _, e := range cat.Entries() {
		if e.Description != "Injected description." {
			t.Fatalf("entry %s description = %q, want the injected description", e.ID, e.Description)
		}
	}

	mismatch := &stubSkillMetadata{transform: func(doc metadata.SkillDocument) metadata.SkillDocument {
		doc.Frontmatter.Name = "not-the-id"
		return doc
	}}
	_, err = LoadCatalogWithMetadata(dir, mismatch)
	if err == nil {
		t.Fatal("an injected name mismatch must fail the catalog load")
	}
	if !strings.Contains(err.Error(), `name "not-the-id" does not match the skill directory`) {
		t.Fatalf("error %q must name the injected mismatch", err.Error())
	}
}

func TestLoadCatalogDefaultsToYAMLSource(t *testing.T) {
	dir := writeStubKit(t)
	def, err := LoadCatalog(dir)
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	fromYAML, err := LoadCatalogWithMetadata(dir, metadata.YAMLProcessor{})
	if err != nil {
		t.Fatalf("LoadCatalogWithMetadata: %v", err)
	}
	defEntries := def.Entries()
	yamlEntries := fromYAML.Entries()
	if len(defEntries) != len(yamlEntries) {
		t.Fatalf("catalog sizes differ: %d vs %d", len(defEntries), len(yamlEntries))
	}
	for i := range defEntries {
		if defEntries[i].ID != yamlEntries[i].ID ||
			defEntries[i].Name != yamlEntries[i].Name ||
			defEntries[i].Description != yamlEntries[i].Description {
			t.Fatalf("entry %d differs between the default and the YAML source: %+v vs %+v", i, defEntries[i], yamlEntries[i])
		}
	}
}
