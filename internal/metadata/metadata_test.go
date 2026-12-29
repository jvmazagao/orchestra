package metadata

import (
	"strings"
	"testing"
)

func TestSplitFrontmatter(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		wantFM   string
		wantBody string
		wantErr  string
	}{
		{
			name:     "valid frontmatter",
			content:  "---\nname: maestro\n---\n\nBody\n",
			wantFM:   "name: maestro",
			wantBody: "\nBody\n",
		},
		{
			name:     "multiline body",
			content:  "---\nname: maestro\n---\nFirst line\n\nLast line\n",
			wantFM:   "name: maestro",
			wantBody: "First line\n\nLast line\n",
		},
		{
			name:     "no body after closing delimiter",
			content:  "---\nname: maestro\n---",
			wantFM:   "name: maestro",
			wantBody: "",
		},
		{
			name:    "no opening delimiter",
			content: "# Just markdown\n\nBody\n",
			wantErr: "missing YAML frontmatter",
		},
		{
			name:    "unterminated",
			content: "---\nname: maestro\n\nBody but no closing line\n",
			wantErr: "unterminated frontmatter",
		},
		{
			name:    "empty block",
			content: "---\n---\nBody\n",
			wantErr: "frontmatter block is empty",
		},
		{
			name:     "crlf line endings tolerated",
			content:  "---\r\nname: maestro\r\n---\r\nBody\r\n",
			wantFM:   "name: maestro",
			wantBody: "Body\n",
		},
	}
	p := YAMLProcessor{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fm, body, err := p.splitFrontmatter(tt.content)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("splitFrontmatter error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("splitFrontmatter unexpected error: %v", err)
			}
			if fm != tt.wantFM {
				t.Fatalf("splitFrontmatter frontmatter = %q, want %q", fm, tt.wantFM)
			}
			if body != tt.wantBody {
				t.Fatalf("splitFrontmatter body = %q, want %q", body, tt.wantBody)
			}
		})
	}
}

func TestProcessRole(t *testing.T) {
	valid := "---\nname: maestro\ndescription: Plans work and delegates.\nmodel_tier: maestro\ncapabilities: [read, search, shell, web]\nskills: [context-task, commit-pr]\n---\n\n# Maestro\n\nBody text.\n"
	doc, err := YAMLProcessor{}.ProcessRole([]byte(valid))
	if err != nil {
		t.Fatalf("ProcessRole unexpected error: %v", err)
	}
	if doc.Frontmatter.Name != "maestro" ||
		doc.Frontmatter.Description != "Plans work and delegates." ||
		doc.Frontmatter.ModelTier != "maestro" ||
		len(doc.Frontmatter.Capabilities) != 4 ||
		doc.Frontmatter.Capabilities[0] != "read" ||
		doc.Frontmatter.Capabilities[3] != "web" ||
		len(doc.Frontmatter.Skills) != 2 ||
		doc.Frontmatter.Skills[0] != "context-task" ||
		doc.Frontmatter.Skills[1] != "commit-pr" {
		t.Fatalf("ProcessRole frontmatter = %+v", doc.Frontmatter)
	}
	if doc.Body != "\n# Maestro\n\nBody text.\n" {
		t.Fatalf("ProcessRole body = %q", doc.Body)
	}

	crlf := "---\r\nname: maestro\r\n---\r\nBody\r\n"
	doc, err = YAMLProcessor{}.ProcessRole([]byte(crlf))
	if err != nil {
		t.Fatalf("ProcessRole CRLF unexpected error: %v", err)
	}
	if doc.Frontmatter.Name != "maestro" {
		t.Fatalf("ProcessRole CRLF frontmatter = %+v", doc.Frontmatter)
	}
	if doc.Body != "Body\n" {
		t.Fatalf("ProcessRole CRLF body = %q, want %q", doc.Body, "Body\n")
	}

	splitErrs := []struct {
		content string
		want    string
	}{
		{"# Just markdown\n", "missing YAML frontmatter: file must start with a --- line"},
		{"---\nname: maestro\n", "unterminated frontmatter: missing closing --- line"},
		{"---\n---\nBody\n", "frontmatter block is empty"},
	}
	for _, tc := range splitErrs {
		_, err := YAMLProcessor{}.ProcessRole([]byte(tc.content))
		if err == nil || err.Error() != tc.want {
			t.Fatalf("ProcessRole(%q) error = %v, want exactly %q", tc.content, err, tc.want)
		}
	}

	_, err = YAMLProcessor{}.ProcessRole([]byte("---\nname: maestro\ncrab: true\n---\nBody\n"))
	if err == nil || !strings.Contains(err.Error(), "invalid frontmatter YAML") || !strings.Contains(err.Error(), "field crab not found") {
		t.Fatalf("ProcessRole strict error = %v, want invalid frontmatter YAML wrapping field crab not found", err)
	}
}

func TestProcessSkill(t *testing.T) {
	valid := "---\nname: context-task\ndescription: Assembles briefs.\nlicense: MIT\ncompatibility: requires agents with SKILL.md support\nmetadata:\n  author: agent-kit\n  nested:\n    deep: true\n---\n\nSkill body.\n"
	doc, err := YAMLProcessor{}.ProcessSkill([]byte(valid))
	if err != nil {
		t.Fatalf("ProcessSkill unexpected error: %v", err)
	}
	if doc.Frontmatter.Name != "context-task" || doc.Frontmatter.Description != "Assembles briefs." {
		t.Fatalf("ProcessSkill frontmatter = %+v", doc.Frontmatter)
	}
	if doc.Frontmatter.License == nil || *doc.Frontmatter.License != "MIT" {
		t.Fatalf("ProcessSkill license = %v, want *MIT", doc.Frontmatter.License)
	}
	if doc.Frontmatter.Compatibility == nil || *doc.Frontmatter.Compatibility != "requires agents with SKILL.md support" {
		t.Fatalf("ProcessSkill compatibility = %v", doc.Frontmatter.Compatibility)
	}
	if doc.Frontmatter.Metadata == nil || doc.Frontmatter.Metadata["author"] != "agent-kit" {
		t.Fatalf("ProcessSkill metadata = %#v, want author agent-kit", doc.Frontmatter.Metadata)
	}
	nested, ok := doc.Frontmatter.Metadata["nested"].(map[string]any)
	if !ok || nested["deep"] != true {
		t.Fatalf("ProcessSkill nested metadata = %#v, want deep true", doc.Frontmatter.Metadata["nested"])
	}
	if doc.Body != "\nSkill body.\n" {
		t.Fatalf("ProcessSkill body = %q", doc.Body)
	}

	empty := "---\nname: context-task\ndescription: x\nmetadata: {}\n---\nBody\n"
	doc, err = YAMLProcessor{}.ProcessSkill([]byte(empty))
	if err != nil {
		t.Fatalf("ProcessSkill empty-metadata unexpected error: %v", err)
	}
	if doc.Frontmatter.Metadata == nil || len(doc.Frontmatter.Metadata) != 0 {
		t.Fatalf("ProcessSkill metadata: {} = %#v, want a non-nil empty mapping", doc.Frontmatter.Metadata)
	}

	absent := "---\nname: context-task\ndescription: x\n---\nBody\n"
	doc, err = YAMLProcessor{}.ProcessSkill([]byte(absent))
	if err != nil {
		t.Fatalf("ProcessSkill absent-metadata unexpected error: %v", err)
	}
	if doc.Frontmatter.Metadata != nil {
		t.Fatalf("ProcessSkill absent metadata = %#v, want nil", doc.Frontmatter.Metadata)
	}

	emptyLicense := "---\nname: context-task\ndescription: x\nlicense: \"\"\n---\nBody\n"
	doc, err = YAMLProcessor{}.ProcessSkill([]byte(emptyLicense))
	if err != nil {
		t.Fatalf("ProcessSkill empty-license unexpected error: %v", err)
	}
	if doc.Frontmatter.License == nil || *doc.Frontmatter.License != "" {
		t.Fatalf("ProcessSkill license = %v, want a non-nil pointer to an empty string", doc.Frontmatter.License)
	}

	_, err = YAMLProcessor{}.ProcessSkill([]byte("---\nname: context-task\ndescription: x\ncrab: true\n---\nBody\n"))
	if err == nil || !strings.Contains(err.Error(), "invalid frontmatter YAML") || !strings.Contains(err.Error(), "field crab not found") {
		t.Fatalf("ProcessSkill strict error = %v, want invalid frontmatter YAML wrapping field crab not found", err)
	}

	_, err = YAMLProcessor{}.ProcessSkill([]byte("---\nname: context-task\ndescription: x\nmetadata: not-a-mapping\n---\nBody\n"))
	if err == nil || !strings.Contains(err.Error(), "invalid frontmatter YAML") {
		t.Fatalf("ProcessSkill metadata-type error = %v, want invalid frontmatter YAML", err)
	}

	_, err = YAMLProcessor{}.ProcessSkill([]byte("no frontmatter here\n"))
	if err == nil || err.Error() != "missing YAML frontmatter: file must start with a --- line" {
		t.Fatalf("ProcessSkill split error = %v, want exactly the missing YAML frontmatter error", err)
	}
}
