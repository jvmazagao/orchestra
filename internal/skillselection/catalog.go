// Package skillselection owns the user-selectable starter skills: the
// fixed fourteen-skill vocabulary both harness installers copy, the
// per-harness selection state file that records which of them the user
// chose at install time, and the role-body composition that drops the
// role text a selection disables. Selection resolution is one rule both
// installers share: an explicit selection (the --skills flag or the
// interactive prompt) always wins; without one a previously saved state
// file applies; with neither, the legacy default selects the whole
// current starter-skill catalog.
//
// The vocabulary is closed. Exactly fourteen starter skills exist,
// context-task is mandatory and always selected, the three research
// skills form one indivisible group — all three or none — and every
// other skill is individually selectable. A selection naming anything
// else, or a state file carrying anything else, is an error, never a
// silent drop.
package skillselection

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"agentkit/internal/kit"
)

const Mandatory = "context-task"

var IDs = []string{
	"context-task",
	"commit-pr",
	"react",
	"python",
	"go",
	"web-research",
	"docs-research",
	"papers-research",
	"project-docs",
	"project-init",
	"no-ai-slop",
	"security-api",
	"security-web",
	"security-mcp",
}

type Group struct {
	Key string

	Label string

	Atomic bool

	IDs []string
}

var Groups = []Group{
	{Key: "workflow", Label: "Workflow", IDs: []string{"commit-pr"}},
	{Key: "stack", Label: "Stack", IDs: []string{"react", "python", "go"}},
	{
		Key:    "research",
		Label:  "Research",
		Atomic: true,
		IDs:    []string{"web-research", "docs-research", "papers-research"},
	},
	{Key: "docs", Label: "Docs", IDs: []string{"project-docs", "project-init"}},
	{Key: "writing", Label: "Writing", IDs: []string{"no-ai-slop"}},
	{Key: "security", Label: "Security", IDs: []string{"security-api", "security-web", "security-mcp"}},
}

type Selection struct {
	ids map[string]bool
}

func All() Selection {
	m := make(map[string]bool, len(IDs))
	for _, id := range IDs {
		m[id] = true
	}
	return Selection{ids: m}
}

func Core() Selection {
	return Selection{ids: map[string]bool{Mandatory: true}}
}

func FromIDs(ids []string) (Selection, error) {
	sel, err := fromIDs(ids, false)
	if err != nil {
		return Selection{}, err
	}
	sel.ids[Mandatory] = true
	return sel, nil
}

func fromIDs(ids []string, requireMandatory bool) (Selection, error) {
	known := idSet()
	m := make(map[string]bool, len(ids)+1)
	for _, id := range ids {
		if id == "" {
			return Selection{}, errors.New("empty starter skill id")
		}
		if !known[id] {
			return Selection{}, fmt.Errorf("skill id %q is not one of the starter skills (%s)", id, IDList())
		}
		if m[id] {
			return Selection{}, fmt.Errorf("skill id %q is repeated", id)
		}
		m[id] = true
	}
	if requireMandatory && !m[Mandatory] {
		return Selection{}, fmt.Errorf("the selection must include the mandatory skill %s", Mandatory)
	}
	for _, g := range Groups {
		if !g.Atomic {
			continue
		}
		var present, missing []string
		for _, id := range g.IDs {
			if m[id] {
				present = append(present, id)
			} else {
				missing = append(missing, id)
			}
		}
		if len(present) > 0 && len(missing) > 0 {
			return Selection{}, fmt.Errorf("the %s skills are one indivisible group: %s selected without %s; select all of them or none", g.Key, strings.Join(present, ", "), strings.Join(missing, ", "))
		}
	}
	return Selection{ids: m}, nil
}

func (s Selection) Has(id string) bool { return s.ids[id] }

func (s Selection) IDs() []string {
	out := make([]string, 0, len(s.ids))
	for _, id := range IDs {
		if s.ids[id] {
			out = append(out, id)
		}
	}
	return out
}

func (s Selection) Len() int { return len(s.ids) }

func (s Selection) String() string { return strings.Join(s.IDs(), ", ") }

func ParseArg(v string) (Selection, error) {
	trimmed := strings.TrimSpace(v)
	switch trimmed {
	case "":
		return Selection{}, errors.New("the value is empty: use none, all, or a comma-separated list of starter skill ids")
	case "none":
		return Core(), nil
	case "all":
		return All(), nil
	}
	parts := strings.Split(trimmed, ",")
	ids := make([]string, 0, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		if id == "" {
			return Selection{}, errors.New("the value has an empty skill id between commas")
		}
		ids = append(ids, id)
	}
	return FromIDs(ids)
}

func IDList() string { return strings.Join(IDs, ", ") }

func idSet() map[string]bool {
	set := make(map[string]bool, len(IDs))
	for _, id := range IDs {
		set[id] = true
	}
	return set
}

func groupOfIDs() map[string]*Group {
	m := make(map[string]*Group, len(IDs))
	for i := range Groups {
		g := &Groups[i]
		for _, id := range g.IDs {
			m[id] = g
		}
	}
	return m
}

type Entry struct {
	ID string

	Name string

	Description string

	group *Group
}

type Catalog struct {
	entries []Entry
}

func (c *Catalog) Entries() []Entry {
	out := make([]Entry, 0, len(c.entries))
	out = append(out, c.entries...)
	return out
}

func (c *Catalog) MandatoryEntry() Entry {
	for _, e := range c.entries {
		if e.ID == Mandatory {
			return e
		}
	}

	panic("skillselection: catalog has no mandatory entry")
}

func LoadCatalog(kitRoot string) (*Catalog, error) {
	groups := groupOfIDs()
	entries := make([]Entry, 0, len(IDs))
	for _, id := range IDs {
		fm, err := loadSkillFrontmatter(kitRoot, id)
		if err != nil {
			return nil, err
		}
		if fm.Name != id {
			return nil, fmt.Errorf("skills/%s/SKILL.md: name %q does not match the skill directory", id, fm.Name)
		}
		if strings.TrimSpace(fm.Description) == "" {
			return nil, fmt.Errorf("skills/%s/SKILL.md: description is required", id)
		}
		e := Entry{ID: id, Name: fm.Name, Description: fm.Description}
		if id != Mandatory {
			g, ok := groups[id]
			if !ok {
				return nil, fmt.Errorf("skills/%s/SKILL.md: the skill has no selection group; add it to skillselection.Groups", id)
			}
			e.group = g
		}
		entries = append(entries, e)
	}
	return &Catalog{entries: entries}, nil
}

type Toggle struct {
	Value string

	Label string

	IDs []string
}

func (c *Catalog) Toggles() []Toggle {
	var toggles []Toggle
	seenAtomic := map[string]bool{}
	for _, e := range c.entries {
		if e.ID == Mandatory {
			continue
		}
		g := e.group
		if g.Atomic {
			if seenAtomic[g.Key] {
				continue
			}
			seenAtomic[g.Key] = true
			toggles = append(toggles, Toggle{
				Value: g.Key,
				Label: fmt.Sprintf("%s — %s", g.Label, strings.Join(g.IDs, ", ")),
				IDs:   append([]string(nil), g.IDs...),
			})
			continue
		}
		toggles = append(toggles, Toggle{
			Value: e.ID,
			Label: fmt.Sprintf("%s — %s: %s", g.Label, e.Name, truncateForToggle(e.Description)),
			IDs:   []string{e.ID},
		})
	}
	return toggles
}

const maxToggleDescription = 88

func truncateForToggle(d string) string {
	runes := []rune(d)
	if len(runes) <= maxToggleDescription {
		return d
	}
	return string(runes[:maxToggleDescription-1]) + "…"
}

func ResolveToggles(chosen []string) (Selection, error) {
	var ids []string
	for _, value := range chosen {
		if value == "" {
			return Selection{}, errors.New("empty skills-prompt value")
		}
		if g := groupByKey(value); g != nil {
			ids = append(ids, g.IDs...)
			continue
		}
		if value == Mandatory {
			return Selection{}, fmt.Errorf("%s is mandatory and never a prompt value; it is always selected", Mandatory)
		}
		if !idSet()[value] {
			return Selection{}, fmt.Errorf("skills-prompt value %q is not a starter skill or a group", value)
		}
		ids = append(ids, value)
	}
	return FromIDs(ids)
}

func groupByKey(key string) *Group {
	for i := range Groups {
		if Groups[i].Key == key {
			return &Groups[i]
		}
	}
	return nil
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

func loadSkillFrontmatter(kitRoot, id string) (*kit.SkillFrontmatter, error) {
	rel := "skills/" + id + "/SKILL.md"
	p := filepath.Join(kitRoot, "skills", id, "SKILL.md")
	info, err := os.Lstat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s: required starter skill not found (the starter skills are a fixed set: %s)", rel, IDList())
		}
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s: %q is a symbolic link; refusing to read through it", rel, p)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %q is not a regular file; refusing", rel, p)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	front, _, err := splitFrontmatter(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	var fm kit.SkillFrontmatter
	if err := decodeStrict([]byte(front), &fm); err != nil {
		return nil, fmt.Errorf("%s: invalid frontmatter YAML: %w", rel, err)
	}
	return &fm, nil
}
