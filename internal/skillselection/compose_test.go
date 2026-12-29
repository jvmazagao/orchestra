package skillselection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentkit/internal/metadata"
)

const sampleTwoBlocks = "# Maestro\n" +
	"\n" +
	"You coordinate work.\n" +
	"\n" +
	"<!-- orchestra:skills require=\"react,python,go\" -->\n" +
	"## Stack working set\n" +
	"\n" +
	"- The three stack skills.\n" +
	"\n" +
	"<!-- orchestra:end -->\n" +
	"<!-- orchestra:skills require=\"commit-pr\" -->\n" +
	"## Git and pull requests\n" +
	"\n" +
	"- The task-scoped Git flow.\n" +
	"\n" +
	"<!-- orchestra:end -->\n" +
	"## Always-on section\n" +
	"\n" +
	"- This survives every selection.\n"

func TestComposeBodyNoMarkersIsByteIdentical(t *testing.T) {
	body := "# Role\n\nA plain body with an unrelated comment:\n\n<!-- some other comment -->\n\nEnd.\n"
	for _, sel := range []Selection{All(), Core()} {
		got, err := ComposeBody(body, sel)
		if err != nil {
			t.Fatal(err)
		}
		if got != body {
			t.Fatalf("a body without markers must pass through unchanged:\n%q", got)
		}
	}
}

func TestComposeBodyFullSelectionReproducesPreMarkerBody(t *testing.T) {
	want := "# Maestro\n" +
		"\n" +
		"You coordinate work.\n" +
		"\n" +
		"## Stack working set\n" +
		"\n" +
		"- The three stack skills.\n" +
		"\n" +
		"## Git and pull requests\n" +
		"\n" +
		"- The task-scoped Git flow.\n" +
		"\n" +
		"## Always-on section\n" +
		"\n" +
		"- This survives every selection.\n"
	got, err := ComposeBody(sampleTwoBlocks, All())
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("full selection must strip exactly the marker lines:\n%q\nwant:\n%q", got, want)
	}
}

func TestComposeBodyCoreSelectionDropsBothBlocksCleanly(t *testing.T) {
	want := "# Maestro\n" +
		"\n" +
		"You coordinate work.\n" +
		"\n" +
		"## Always-on section\n" +
		"\n" +
		"- This survives every selection.\n"
	got, err := ComposeBody(sampleTwoBlocks, Core())
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("core selection must drop both blocks with their markers and leave clean markdown:\n%q\nwant:\n%q", got, want)
	}
}

func TestComposeBodyAnyRequiredSelectedKeepsBlock(t *testing.T) {

	stackOnly, err := FromIDs([]string{"react"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ComposeBody(sampleTwoBlocks, stackOnly)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "## Stack working set") {
		t.Fatalf("the stack block must survive when one required skill is selected:\n%q", got)
	}
	if strings.Contains(got, "## Git and pull requests") {
		t.Fatalf("the commit-pr block must be dropped when commit-pr is unselected:\n%q", got)
	}

	commitOnly, err := FromIDs([]string{"commit-pr"})
	if err != nil {
		t.Fatal(err)
	}
	got, err = ComposeBody(sampleTwoBlocks, commitOnly)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "## Stack working set") {
		t.Fatalf("the stack block must be dropped when every required skill is unselected:\n%q", got)
	}
	if !strings.Contains(got, "## Git and pull requests") {
		t.Fatalf("the commit-pr block must survive when commit-pr is selected:\n%q", got)
	}
}

func TestComposeBodyUnknownRequiredIDFails(t *testing.T) {
	body := "# Role\n\nIntro.\n\n<!-- orchestra:skills require=\"bogus\" -->\nKept text.\n<!-- orchestra:end -->\n\nEnd.\n"
	_, err := ComposeBody(body, All())
	if err == nil {
		t.Fatal("a marker requiring an unknown skill must fail")
	}
	if !strings.Contains(err.Error(), `"bogus", which is not a starter skill`) {
		t.Fatalf("error %q must name the unknown id", err.Error())
	}
}

func TestComposeBodyMalformedMarkersFail(t *testing.T) {
	cases := []struct {
		name string
		line string
		want string
	}{
		{"junk after opening marker", "<!-- orchestra:skills require=\"react\" --> junk", "malformed opening marker"},
		{"empty require list", "<!-- orchestra:skills require=\"\" -->", "require list is empty"},
		{"empty id in require list", "<!-- orchestra:skills require=\"react,,go\" -->", "empty skill id"},
		{"repeated id in require list", "<!-- orchestra:skills require=\"react,react\" -->", `requires "react" more than once`},
		{"unrecognized marker", "<!-- orchestra:bogus -->", "unrecognized orchestra marker"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := "# Role\n\nIntro.\n\n" + tc.line + "\nInside.\n<!-- orchestra:end -->\n\nEnd.\n"
			_, err := ComposeBody(body, All())
			if err == nil {
				t.Fatalf("%s must fail composition", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q must mention %q", err.Error(), tc.want)
			}
		})
	}
}

func TestComposeBodyUnbalancedAndNestedMarkersFail(t *testing.T) {
	open := "<!-- orchestra:skills require=\"react\" -->"
	close := "<!-- orchestra:end -->"

	unclosed := "# Role\n\nIntro.\n\n" + open + "\nInside.\n"
	if _, err := ComposeBody(unclosed, All()); err == nil {
		t.Fatal("an unclosed marker block must fail")
	} else if !strings.Contains(err.Error(), "never closed") {
		t.Fatalf("error %q must name the unclosed block", err.Error())
	}

	stray := "# Role\n\nIntro.\n\n" + close + "\nEnd.\n"
	if _, err := ComposeBody(stray, All()); err == nil {
		t.Fatal("a closing marker without an opening one must fail")
	} else if !strings.Contains(err.Error(), "no opening marker") {
		t.Fatalf("error %q must name the stray close", err.Error())
	}

	nested := "# Role\n\nIntro.\n\n" + open + "\nInside.\n" + open + "\nMore.\n" + close + "\n" + close + "\n\nEnd.\n"
	if _, err := ComposeBody(nested, All()); err == nil {
		t.Fatal("a nested marker block must fail")
	} else if !strings.Contains(err.Error(), "inside another marker block") {
		t.Fatalf("error %q must name the nesting", err.Error())
	}
}

func TestComposeBodyMarkerAtBodyEdgeFails(t *testing.T) {
	open := "<!-- orchestra:skills require=\"react\" -->"
	close := "<!-- orchestra:end -->"

	leading := open + "\nInside.\n" + close + "\n\nEnd.\n"
	if _, err := ComposeBody(leading, All()); err == nil {
		t.Fatal("a marker block starting the body must fail")
	} else if !strings.Contains(err.Error(), "must not start the body") {
		t.Fatalf("error %q must name the leading-block rule", err.Error())
	}

	leadingBlank := "\n" + open + "\nInside.\n" + close + "\n\nEnd.\n"
	if _, err := ComposeBody(leadingBlank, All()); err == nil {
		t.Fatal("a marker block at the first non-empty line must fail")
	}

	trailing := "# Role\n\nIntro.\n\n" + open + "\nInside.\n" + close
	if _, err := ComposeBody(trailing, All()); err == nil {
		t.Fatal("a marker block ending the body must fail")
	} else if !strings.Contains(err.Error(), "must not end the body") {
		t.Fatalf("error %q must name the trailing-block rule", err.Error())
	}
}

func TestComposeBodyDroppedBlockLeavesSurroundingBlanksIntact(t *testing.T) {

	body := "# Role\n\nIntro.\n\n<!-- orchestra:skills require=\"no-ai-slop\" -->\n## Writing discipline\n\n- The writing skill bullet.\n\n<!-- orchestra:end -->\n## Next section\n\n- Kept.\n"
	core, err := FromIDs(nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ComposeBody(body, core)
	if err != nil {
		t.Fatal(err)
	}
	want := "# Role\n\nIntro.\n\n## Next section\n\n- Kept.\n"
	if got != want {
		t.Fatalf("dropped block must leave exactly the surrounding text:\n%q\nwant:\n%q", got, want)
	}

	got, err = ComposeBody(body, All())
	if err != nil {
		t.Fatal(err)
	}
	want = "# Role\n\nIntro.\n\n## Writing discipline\n\n- The writing skill bullet.\n\n## Next section\n\n- Kept.\n"
	if got != want {
		t.Fatalf("kept block must drop only its marker lines:\n%q\nwant:\n%q", got, want)
	}
}

const sampleAllBlock = "# Maestro\n" +
	"\n" +
	"Intro.\n" +
	"\n" +
	"<!-- orchestra:skills-all require=\"go,react,python\" -->\n" +
	"## Stack skills\n" +
	"\n" +
	"The frontmatter grants three stack skills.\n" +
	"<!-- orchestra:else -->\n" +
	"## Stack skills\n" +
	"\n" +
	"The selected stack skills — {selected} — are granted.\n" +
	"<!-- orchestra:end -->\n" +
	"<!-- orchestra:skills require=\"go,react,python\" -->\n" +
	"\n" +
	"- The shared stack guardrails.\n" +
	"\n" +
	"<!-- orchestra:end -->\n" +
	"Tail.\n"

func TestComposeBodySkillsAllFullSelectionKeepsFirstBranch(t *testing.T) {
	want := "# Maestro\n\nIntro.\n\n## Stack skills\n\nThe frontmatter grants three stack skills.\n\n- The shared stack guardrails.\n\nTail.\n"
	got, err := ComposeBody(sampleAllBlock, All())
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("full selection must keep the first branch and drop the alternative:\n%q\nwant:\n%q", got, want)
	}
}

func TestComposeBodySkillsAllPartialRendersCanonicalSelected(t *testing.T) {
	one, err := FromIDs([]string{"react"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ComposeBody(sampleAllBlock, one)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "The selected stack skills — react — are granted.") {
		t.Fatalf("a partial selection must render the alternative naming it:\n%q", got)
	}
	if strings.Contains(got, "The frontmatter grants three stack skills.") {
		t.Fatalf("the all-of claim survived a partial selection:\n%q", got)
	}
	if n := strings.Count(got, "## Stack skills"); n != 1 {
		t.Fatalf("the alternative must render the heading exactly once, got %d:\n%q", n, got)
	}
	if !strings.Contains(got, "- The shared stack guardrails.") {
		t.Fatalf("one selected stack skill must keep the guardrail block:\n%q", got)
	}

	two, err := FromIDs([]string{"go", "react"})
	if err != nil {
		t.Fatal(err)
	}
	got, err = ComposeBody(sampleAllBlock, two)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "The selected stack skills — react, go — are granted.") {
		t.Fatalf("the {selected} expansion must follow canonical order:\n%q", got)
	}
}

func TestComposeBodySkillsAllNoneSelectionDropsWholeConstruct(t *testing.T) {
	want := "# Maestro\n\nIntro.\n\nTail.\n"
	got, err := ComposeBody(sampleAllBlock, Core())
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("no required skill selected must drop the whole construct, alternative included:\n%q\nwant:\n%q", got, want)
	}
}

const sampleElseBlock = "# Role\n\nIntro.\n<!-- orchestra:skills require=\"react\" -->\nReact prose.\n<!-- orchestra:else -->\nNo react prose.\n<!-- orchestra:end -->\nTail.\n"

func TestComposeBodyAnyOfElseBranches(t *testing.T) {
	got, err := ComposeBody(sampleElseBlock, All())
	if err != nil {
		t.Fatal(err)
	}
	if want := "# Role\n\nIntro.\nReact prose.\nTail.\n"; got != want {
		t.Fatalf("a selected required skill keeps the first branch:\n%q\nwant:\n%q", got, want)
	}
	got, err = ComposeBody(sampleElseBlock, Core())
	if err != nil {
		t.Fatal(err)
	}
	if want := "# Role\n\nIntro.\nNo react prose.\nTail.\n"; got != want {
		t.Fatalf("no required skill selected renders the alternative:\n%q\nwant:\n%q", got, want)
	}
}

func TestComposeBodyElseAndSkillsAllMisuseFails(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"else without an open block", "# Role\n\nIntro.\n<!-- orchestra:else -->\nX\n<!-- orchestra:end -->\nTail.\n", "an else marker has no opening marker"},
		{"a second else marker", "# Role\n\nIntro.\n<!-- orchestra:skills require=\"react\" -->\nA.\n<!-- orchestra:else -->\nB.\n<!-- orchestra:else -->\nC.\n<!-- orchestra:end -->\nTail.\n", "a second else marker"},
		{"an empty first branch", "# Role\n\nIntro.\n<!-- orchestra:skills require=\"react\" -->\n\n<!-- orchestra:else -->\nB.\n<!-- orchestra:end -->\nTail.\n", "empty first branch"},
		{"an empty alternative branch", "# Role\n\nIntro.\n<!-- orchestra:skills require=\"react\" -->\nA.\n<!-- orchestra:else -->\n<!-- orchestra:end -->\nTail.\n", "empty alternative branch"},
		{"the placeholder in an any-of alternative", "# Role\n\nIntro.\n<!-- orchestra:skills require=\"react\" -->\nA.\n<!-- orchestra:else -->\nSelected: {selected}\n<!-- orchestra:end -->\nTail.\n", "only meaningful in a skills-all block"},
		{"an unknown id in a skills-all marker", "# Role\n\nIntro.\n<!-- orchestra:skills-all require=\"bogus\" -->\nA.\n<!-- orchestra:end -->\nTail.\n", `"bogus", which is not a starter skill`},
		{"a malformed skills-all marker", "# Role\n\nIntro.\n<!-- orchestra:skills-all require=\"react\" --> junk\nA.\n<!-- orchestra:end -->\nTail.\n", "malformed opening marker"},
		{"an empty require list in a skills-all marker", "# Role\n\nIntro.\n<!-- orchestra:skills-all require=\"\" -->\nA.\n<!-- orchestra:end -->\nTail.\n", "require list is empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ComposeBody(tc.body, All())
			if err == nil {
				t.Fatalf("%s must fail composition", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q must mention %q", err.Error(), tc.want)
			}
		})
	}
}

func TestComposeBodySkillsAllWithoutElseDropsOnPartial(t *testing.T) {
	body := "# Role\n\nIntro.\n<!-- orchestra:skills-all require=\"react,go\" -->\nAll-of prose.\n<!-- orchestra:end -->\nTail.\n"
	got, err := ComposeBody(body, All())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "All-of prose.") {
		t.Fatalf("full selection must keep an all-of block without an else:\n%q", got)
	}
	for _, ids := range [][]string{{"react"}, {"go"}, nil} {
		sel, err := FromIDs(ids)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ComposeBody(body, sel)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, "All-of prose.") {
			t.Fatalf("a partial or empty selection must drop an all-of block without an else (ids %v):\n%q", ids, got)
		}
		if !strings.Contains(got, "Intro.") || !strings.Contains(got, "Tail.") {
			t.Fatalf("the surrounding prose must survive (ids %v):\n%q", ids, got)
		}
	}
}

// --- the authored roles the composer actually serves ----------------
//
// The synthetic samples above pin the grammar; these read the real
// roles/*.md this kit ships and pin the honesty the grammar exists
// for: the full selection reproduces each body byte for byte with
// its marker lines and alternative branches removed, the core
// maestro names no optional skill beyond its unconditional
// authored text, a commit-pr selection names exactly its own
// section, and the researcher sentence keeps its
// non-delegation claim under every selection.

func realRoleBody(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "roles", name))
	if err != nil {
		t.Fatalf("reading roles/%s: %v", name, err)
	}
	normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
	doc, err := metadata.YAMLProcessor{}.ProcessRole([]byte(normalized))
	if err != nil {
		t.Fatalf("roles/%s: %v", name, err)
	}
	return doc.Body
}

// markerStrippedFullSelection removes exactly what the full selection
// removes: every marker line and every alternative branch, leaving
// the pre-marker body the composer must reproduce byte for byte. It
// knows the marker shapes only, never the selection rules, so it
// stays an independent oracle for the byte-identity pin.
func markerStrippedFullSelection(body string) string {
	lines := strings.Split(body, "\n")
	out := make([]string, 0, len(lines))
	skippingAlt := false
	for _, line := range lines {
		switch {
		case line == elseMarker:
			skippingAlt = true
			continue
		case line == closeMarker:
			skippingAlt = false
			continue
		case strings.HasPrefix(line, openMarkerPrefix),
			strings.HasPrefix(line, openAllMarkerPrefix):
			continue
		}
		if skippingAlt {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// unconditionalBaseline returns the prose no selection can change:
// every line outside the marker blocks, joined the way the composer
// joins them. A block opens at a line carrying an opening marker
// prefix, runs to its closing marker line, and drops whole — the
// kept branch and the else alternative alike — so a conditional's
// wording is never spent as budget for what a selection may render.
// The helper is structural and test-only: it knows the marker
// shapes, never the selection rules, and it neither parses nor
// validates — malformed markers are ComposeBody's error, pinned
// above, and this oracle runs only on bodies that already composed
// cleanly.
func unconditionalBaseline(body string) string {
	lines := strings.Split(body, "\n")
	out := make([]string, 0, len(lines))
	inBlock := false
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, openMarkerPrefix),
			strings.HasPrefix(line, openAllMarkerPrefix):
			inBlock = true
		case line == closeMarker:
			inBlock = false
		default:
			if !inBlock {
				out = append(out, line)
			}
		}
	}
	return strings.Join(out, "\n")
}

// countStandaloneID counts the occurrences of id in body that stand
// alone as a word: bounded on both sides by characters that cannot
// belong to a skill id, so "gopher", hyphenated compounds like
// "task-go-round", and words that merely contain the id never count.
// Ordinary verbs count too — "proposed commands go to the user"
// holds one standalone "go" — which is why the authored-prose
// baseline above, never this scanner alone, decides what a selection
// may render: counting keeps the detector honest about authored
// prose while still catching every occurrence composition introduces
// beyond it.
func countStandaloneID(body, id string) int {
	count := 0
	for i := 0; i+len(id) <= len(body); i++ {
		if body[i:i+len(id)] != id {
			continue
		}
		before := i == 0 || !isIDWordChar(body[i-1])
		after := i+len(id) == len(body) || !isIDWordChar(body[i+len(id)])
		if before && after {
			count++
		}
	}
	return count
}

func isIDWordChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		return true
	}
	return false
}

// The oracle above is what keeps authored prose honest without
// guessing natural language: these pin its two halves — the scanner's
// word boundaries, and the baseline's refusal to budget either
// conditional branch.
func TestCountStandaloneIDBoundaries(t *testing.T) {
	cases := []struct {
		name string
		body string
		id   string
		want int
	}{
		{"the ordinary verb prose", "the\nproposed commands go to the user and validator interprets the\nresults the user supplies.", "go", 1},
		{"a longer word is not the id", "A gopher digs; gophers dig more.", "go", 0},
		{"hyphenated compounds are not the id", "task-go-round and said-go stay silent.", "go", 0},
		{"punctuation bounds the id", "Use go, then go.", "go", 2},
		{"a hyphenated id in prose", "grants commit-pr alongside context-task", "commit-pr", 1},
		{"a longer word around the hyphenated id", "commit-prs is not a skill", "commit-pr", 0},
		{"a slash-delimited list counts its member", "forbids react/python/go and any other stack", "go", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := countStandaloneID(tc.body, tc.id); got != tc.want {
				t.Fatalf("countStandaloneID(%q, %q) = %d, want %d", tc.body, tc.id, got, tc.want)
			}
		})
	}
}

func TestUnconditionalBaselineExcludesBothConditionalBranches(t *testing.T) {
	body := "# Role\n\nIntro.\n" +
		"<!-- orchestra:skills require=\"react\" -->\n" +
		"First branch names go.\n" +
		"<!-- orchestra:else -->\n" +
		"Alternative names python.\n" +
		"<!-- orchestra:end -->\n" +
		"Tail.\n"
	baseline := unconditionalBaseline(body)
	for _, id := range []string{"go", "python"} {
		if n := countStandaloneID(baseline, id); n != 0 {
			t.Fatalf("the baseline must not budget either branch's %q, found %d:\n%q", id, n, baseline)
		}
	}
	if !strings.Contains(baseline, "Intro.") || !strings.Contains(baseline, "Tail.") {
		t.Fatalf("the baseline must keep the unconditional prose:\n%q", baseline)
	}

	got, err := ComposeBody(body, All())
	if err != nil {
		t.Fatal(err)
	}
	if n := countStandaloneID(got, "go"); n != 1 {
		t.Fatalf("a kept first branch naming go must stay detectable beyond the baseline, got %d:\n%q", n, got)
	}

	got, err = ComposeBody(body, Core())
	if err != nil {
		t.Fatal(err)
	}
	if n := countStandaloneID(got, "python"); n != 1 {
		t.Fatalf("a rendered alternative naming python must stay detectable beyond the baseline, got %d:\n%q", n, got)
	}
}

func TestAuthoredRolesFullSelectionReproduceMarkerStrippedBodies(t *testing.T) {
	for _, name := range []string{"maestro.md", "builder.md", "researcher.md"} {
		body := realRoleBody(t, name)
		got, err := ComposeBody(body, All())
		if err != nil {
			t.Fatalf("roles/%s: %v", name, err)
		}
		if want := markerStrippedFullSelection(body); got != want {
			t.Fatalf("roles/%s: full selection must reproduce the marker-stripped body:\ngot:  %q\nwant: %q", name, got, want)
		}
	}
}

func TestAuthoredMaestroCoreSelectionClaimsOnlyTheMandatorySkill(t *testing.T) {
	body := realRoleBody(t, "maestro.md")
	got, err := ComposeBody(body, Core())
	if err != nil {
		t.Fatal(err)
	}
	baseline := unconditionalBaseline(body)
	if !strings.Contains(got, "context-task") {
		t.Fatalf("the core maestro must still name the mandatory skill:\n%q", got)
	}
	for _, id := range IDs {
		if id == Mandatory {
			continue
		}
		if rendered, authored := countStandaloneID(got, id), countStandaloneID(baseline, id); rendered > authored {
			t.Errorf("the core maestro composition introduced the unselected skill %q beyond its unconditional authored text (%d occurrences rendered, %d authored)", id, rendered, authored)
		}
	}
	if !strings.Contains(got, "with only the skills granted in this installation") {
		t.Errorf("the core maestro must render the researcher fallback:\n%s", got)
	}
	if !strings.Contains(got, "trigger or route work to it") {
		t.Errorf("the core maestro must keep the researcher non-delegation claim:\n%s", got)
	}
	if strings.Contains(got, "## Git and pull-request flow") {
		t.Errorf("the core maestro must not carry the commit-pr section")
	}
	if !strings.Contains(got, "## Delegation guide") {
		t.Errorf("the core maestro must keep its unconditional sections:\n%s", got)
	}
}

func TestAuthoredMaestroCommitPRSelectionRendersOnlyTheGitFlow(t *testing.T) {
	sel, err := FromIDs([]string{"commit-pr"})
	if err != nil {
		t.Fatal(err)
	}
	body := realRoleBody(t, "maestro.md")
	baseline := unconditionalBaseline(body)
	got, err := ComposeBody(body, sel)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "## Git and pull-request flow (commit-pr)") {
		t.Errorf("the commit-pr selection must render exactly its own section:\n%s", got)
	}
	if !strings.Contains(strings.Join(strings.Fields(got), " "), "never as a default finishing step") {
		t.Errorf("the Git and pull-request section must render whole:\n%s", got)
	}
	if !strings.Contains(got, "with only the skills granted in this installation") {
		t.Errorf("the researcher fallback must render while the trio is unselected:\n%s", got)
	}
	if !strings.Contains(got, "## Delegation guide") {
		t.Errorf("the unconditional sections must survive:\n%s", got)
	}
	for _, id := range IDs {
		if id == Mandatory || id == "commit-pr" {
			continue
		}
		if rendered, authored := countStandaloneID(got, id), countStandaloneID(baseline, id); rendered > authored {
			t.Errorf("the commit-pr-only maestro composition introduced the unselected skill %q beyond its unconditional authored text (%d occurrences rendered, %d authored)", id, rendered, authored)
		}
	}
}

// The maestro's authored prose uses "go" as an ordinary verb —
// "proposed commands go to the user" — inside text no selection can
// drop. That sentence is unconditional authored policy, not a skill
// grant: it must survive composition unchanged, and the honest
// acceptance is that no selection renders optional names beyond the
// unconditional authored text, never that the body carries no token
// at all. The fix is the baseline oracle above — rewording the role
// is not one, and this test pins the prose so the oracle cannot go
// vacuous.
func TestComposedMaestroKeepsItsOrdinaryGoProse(t *testing.T) {
	const sentence = "proposed commands go to the user and validator interprets the"
	body := realRoleBody(t, "maestro.md")
	got, err := ComposeBody(body, Core())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, sentence) {
		t.Fatalf("the core maestro must keep its ordinary authored verb prose:\n%s", got)
	}
	if rendered, authored := countStandaloneID(got, "go"), countStandaloneID(unconditionalBaseline(body), "go"); rendered != authored {
		t.Fatalf("the ordinary verb must stay baseline-budgeted, never composition-introduced: rendered %d, authored %d", rendered, authored)
	}
}

func TestAuthoredMaestroResearchSelectionKeepsTheOriginalResearcherSentence(t *testing.T) {
	trio, err := FromIDs([]string{"web-research", "docs-research", "papers-research"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ComposeBody(realRoleBody(t, "maestro.md"), trio)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "carrying its own research skills (web-research, docs-research,") {
		t.Errorf("a research selection must keep the original researcher sentence:\n%s", got)
	}
	if !strings.Contains(got, "papers-research). You never trigger or route work to it") {
		t.Errorf("the original sentence must keep its non-delegation claim:\n%s", got)
	}
	if strings.Contains(got, "with only the skills granted in this installation") {
		t.Errorf("the researcher fallback must not render while the trio is selected:\n%s", got)
	}

	sel, err := FromIDs([]string{"web-research", "docs-research", "papers-research", "commit-pr"})
	if err != nil {
		t.Fatal(err)
	}
	got, err = ComposeBody(realRoleBody(t, "maestro.md"), sel)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "## Git and pull-request flow (commit-pr)") {
		t.Errorf("the combined selection must still render the Git and pull-request section for its one workflow skill:\n%s", got)
	}
	if !strings.Contains(got, "carrying its own research skills (web-research, docs-research,") {
		t.Errorf("the combined selection must keep the original researcher sentence:\n%s", got)
	}
}

func TestAuthoredBuilderAndResearcherCoreSelectionsDropUnselectedClaims(t *testing.T) {

	builder, err := ComposeBody(realRoleBody(t, "builder.md"), Core())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(builder, "no-ai-slop") {
		t.Errorf("the core builder body still names the unselected writing skill:\n%s", builder)
	}
	if !strings.Contains(builder, "Unknown profile means role-only") {
		t.Errorf("the builder's unconditional discipline did not survive:\n%s", builder)
	}

	researcher, err := ComposeBody(realRoleBody(t, "researcher.md"), Core())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"web-research", "docs-research", "papers-research"} {
		if strings.Contains(researcher, id) {
			t.Errorf("the core researcher body still names the unselected skill %q", id)
		}
	}
	if strings.Contains(researcher, "Your three skills cover the source types") {
		t.Errorf("the core researcher body still claims the research trio:\n%s", researcher)
	}
	if !strings.Contains(researcher, "discipline below alone and say so") {
		t.Errorf("the researcher's generic method fallback did not survive:\n%s", researcher)
	}
}
