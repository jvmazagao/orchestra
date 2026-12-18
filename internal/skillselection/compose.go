// Role-body composition: the marker blocks a selection may drop or
// swap. The authored roles/*.md carry whole-line HTML comment markers
// around the prose that exists only for a selectable skill —
//
//	<!-- orchestra:skills require="id1,id2" -->
//	…prose kept when ANY required skill is selected…
//	<!-- orchestra:end -->
//
// Two refinements keep a partially selected install honest without
// touching the all-selection bytes. An any-of block may carry an
// alternative branch after an else marker, rendered when NONE of its
// required skills is selected. A block whose prose claims ALL of its
// required skills at once — "the three stack skills are granted" —
// opens with skills-all instead: the first branch is kept only when
// every required skill is selected, and otherwise the alternative
// branch renders with every {selected} placeholder expanded to the
// required skills the selection actually contains, in canonical
// order. A skills-all block whose required skills are entirely
// absent drops whole, both branches: a partial claim about none of
// them is never honest prose. ComposeBody removes exactly what a
// selection disables plus the marker lines themselves, so the
// full-selection output is byte-identical to the pre-marker bodies.
// Anything that looks like a marker but does not parse, names a skill
// outside the closed vocabulary, is unbalanced or nested, carries a
// misplaced else or {selected} placeholder, or sits at the body's
// opening or closing edge is an error — a role file is never
// silently misread.
package skillselection

import (
	"fmt"
	"strings"
)

const markerIntroducer = "<!-- orchestra:"

const openMarkerPrefix = `<!-- orchestra:skills require="`

const openAllMarkerPrefix = `<!-- orchestra:skills-all require="`

const openMarkerSuffix = `" -->`

const closeMarker = "<!-- orchestra:end -->"

const elseMarker = "<!-- orchestra:else -->"

const selectedPlaceholder = "{selected}"

// ComposeBody applies one selection to a role body: every marker block
// whose required skills are all unselected is dropped with its marker
// lines, and every surviving block's marker lines are dropped too.
// Marker lines must be exact whole lines — the loaders normalize the
// authored files' line endings, so the markers are plain LF lines.
//
// A skills block survives when ANY skill it requires is selected: the
// stack guardrails, for example, stay whole whenever at least one of
// the three stack skills is on, keeping their prose one honest unit
// rather than three fragments. A block may carry an
// alternative branch after an else marker: a skills block renders it
// when none of its required skills is selected, and a skills-all
// block renders it unless every required skill is — an all-of claim
// like "the three stack skills are granted" must not survive a
// partial selection. The alternative branch of a skills-all block may
// name the selection: every {selected} placeholder expands to the
// required skills the selection actually contains, in canonical
// order. A skills-all block whose required skills are entirely
// absent drops whole, both branches — a partial claim about none of
// them is never honest prose. Under the full selection every block
// keeps its first branch verbatim, so the composed body is
// byte-identical to the pre-marker one.
//
// The rules that make composition predictable are errors, never
// guesses: an unknown required id, an unrecognized or malformed
// marker line, an unbalanced or nested block, an else marker with no
// open block or a second one inside it, an empty first or alternative
// branch, a {selected} placeholder where it could only expand empty
// (a skills block's alternative branch), or a block at the body's
// first or last non-empty line — dropping at the edge would leave an
// empty or gap-led body, so it is refused up front.
func ComposeBody(body string, sel Selection) (string, error) {
	if !strings.Contains(body, markerIntroducer) {
		return body, nil
	}
	lines := strings.Split(body, "\n")
	first := firstNonEmptyLine(lines)
	last := lastNonEmptyLine(lines)
	var out, block []string
	inBlock := false
	allOf := false
	openAt := 0
	var require []string
	elseAt := -1
	for i, line := range lines {
		kind, ids, err := markerKind(line)
		if err != nil {
			return "", fmt.Errorf("role body line %d: %w", i+1, err)
		}
		switch kind {
		case markerNone:
			if inBlock {
				block = append(block, line)
			} else {
				out = append(out, line)
			}
		case markerOpen, markerOpenAll:
			if inBlock {
				return "", fmt.Errorf("role body line %d: a marker block opens inside another marker block (opened at line %d)", i+1, openAt+1)
			}
			if i == first {
				return "", fmt.Errorf("role body line %d: a marker block must not start the body", i+1)
			}
			known := idSet()
			for _, id := range ids {
				if !known[id] {
					return "", fmt.Errorf("role body line %d: the marker requires %q, which is not a starter skill", i+1, id)
				}
			}
			inBlock = true
			allOf = kind == markerOpenAll
			openAt = i
			require = ids
			elseAt = -1
			block = nil
		case markerElse:
			if !inBlock {
				return "", fmt.Errorf("role body line %d: an else marker has no opening marker", i+1)
			}
			if elseAt >= 0 {
				return "", fmt.Errorf("role body line %d: a second else marker inside the block opened at line %d", i+1, openAt+1)
			}
			elseAt = len(block)
		case markerClose:
			if !inBlock {
				return "", fmt.Errorf("role body line %d: a closing marker has no opening marker", i+1)
			}
			if i == last {
				return "", fmt.Errorf("role body line %d: a marker block must not end the body", i+1)
			}
			firstBranch := block
			var altBranch []string
			if elseAt >= 0 {
				firstBranch = block[:elseAt]
				altBranch = block[elseAt:]
				if allBlank(firstBranch) {
					return "", fmt.Errorf("role body line %d: the block opened at line %d has an empty first branch", i+1, openAt+1)
				}
				if allBlank(altBranch) {
					return "", fmt.Errorf("role body line %d: the block opened at line %d has an empty alternative branch", i+1, openAt+1)
				}
				if !allOf && branchContains(altBranch, selectedPlaceholder) {
					return "", fmt.Errorf("role body line %d: the %s placeholder is only meaningful in a skills-all block's alternative branch", i+1, selectedPlaceholder)
				}
			}
			everySelected, anySelected := requireSelected(require, sel)
			keepFirst := anySelected && (!allOf || everySelected)
			switch {
			case keepFirst:
				out = append(out, firstBranch...)
			case allOf && !anySelected:

			case elseAt >= 0:
				out = append(out, expandSelected(altBranch, require, sel)...)
			}
			block = nil
			inBlock = false
		}
	}
	if inBlock {
		return "", fmt.Errorf("role body line %d: the marker block opened here is never closed", openAt+1)
	}
	return strings.Join(out, "\n"), nil
}

func markerKind(line string) (kind markerKindType, ids []string, err error) {
	if line == closeMarker {
		return markerClose, nil, nil
	}
	if line == elseMarker {
		return markerElse, nil, nil
	}
	if strings.HasPrefix(line, openAllMarkerPrefix) {
		return parseOpenMarker(line, openAllMarkerPrefix, markerOpenAll)
	}
	if strings.HasPrefix(line, openMarkerPrefix) {
		return parseOpenMarker(line, openMarkerPrefix, markerOpen)
	}
	if strings.HasPrefix(line, markerIntroducer) {
		return markerNone, nil, fmt.Errorf("unrecognized orchestra marker %q", line)
	}
	return markerNone, nil, nil
}

func parseOpenMarker(line, prefix string, kind markerKindType) (markerKindType, []string, error) {
	rest := strings.TrimPrefix(line, prefix)
	if !strings.HasSuffix(rest, openMarkerSuffix) {
		return markerNone, nil, fmt.Errorf("malformed opening marker %q", line)
	}
	idList := strings.TrimSuffix(rest, openMarkerSuffix)
	if idList == "" {
		return markerNone, nil, fmt.Errorf("the opening marker's require list is empty")
	}
	ids := strings.Split(idList, ",")
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" {
			return markerNone, nil, fmt.Errorf("the opening marker's require list has an empty skill id")
		}
		if seen[id] {
			return markerNone, nil, fmt.Errorf("the opening marker requires %q more than once", id)
		}
		seen[id] = true
	}
	return kind, ids, nil
}

type markerKindType int

const (
	markerNone markerKindType = iota
	markerOpen
	markerOpenAll
	markerElse
	markerClose
)

func firstNonEmptyLine(lines []string) int {
	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			return i
		}
	}
	return -1
}

func lastNonEmptyLine(lines []string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return i
		}
	}
	return -1
}

func requireSelected(require []string, sel Selection) (everySelected, anySelected bool) {
	everySelected = true
	for _, id := range require {
		if sel.Has(id) {
			anySelected = true
			continue
		}
		everySelected = false
	}
	return everySelected, anySelected
}

func branchContains(lines []string, s string) bool {
	for _, line := range lines {
		if strings.Contains(line, s) {
			return true
		}
	}
	return false
}

func allBlank(lines []string) bool {
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			return false
		}
	}
	return true
}

func expandSelected(alt []string, require []string, sel Selection) []string {
	requireSet := make(map[string]bool, len(require))
	for _, id := range require {
		requireSet[id] = true
	}
	var chosen []string
	for _, id := range IDs {
		if requireSet[id] && sel.Has(id) {
			chosen = append(chosen, id)
		}
	}
	joined := strings.Join(chosen, ", ")
	out := make([]string, len(alt))
	for i, line := range alt {
		out[i] = strings.ReplaceAll(line, selectedPlaceholder, joined)
	}
	return out
}
