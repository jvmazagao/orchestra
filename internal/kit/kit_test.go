package kit

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// baseAgentSync is a minimal valid agentsync.yaml.
const baseAgentSync = `version: 1

tools:
  read:
    tiers: [maestro, fast, strong]
  search:
    tiers: [maestro, fast, strong]
  shell:
    tiers: [maestro, strong]
  edit:
    tiers: [fast, strong]
  web:
    tiers: [maestro, strong]

targets:
  example-target:
    maestro:
      enabled: false
      model: "REPLACE_WITH_INSTALLED_MODEL"
`

// baseAgents is a minimal valid AGENTS.base.md.
const baseAgents = `# AGENTS.base.md

Base instructions shared by every agent composed from this kit.
`

// baseHooks is a minimal valid hooks.yaml: an empty hook list, written as [].
const baseHooks = `[]
`

// baseKit returns a minimal valid kit as a map of kit-relative paths to
// file contents.
func baseKit() map[string]string {
	return map[string]string{
		"agentsync.yaml":   baseAgentSync,
		"AGENTS.base.md":   baseAgents,
		"roles/maestro.md": roleDoc("maestro", "Plans work and delegates.", "maestro", "[read, search, shell, web]", "[]"),
		"hooks.yaml":       baseHooks,
	}
}

// roleDoc renders a role markdown file from its frontmatter fields.
func roleDoc(name, description, modelTier, capabilities, skills string) string {
	return fmt.Sprintf(`---
name: %s
description: %s
model_tier: %s
capabilities: %s
skills: %s
---

# %s

Body text.
`, name, description, modelTier, capabilities, skills, name)
}

// skillDoc renders a skill SKILL.md; optional is raw extra frontmatter
// (license, compatibility, metadata) inserted verbatim.
func skillDoc(name, description, optional string) string {
	return fmt.Sprintf(`---
name: %s
description: %s
%s
---

Skill body.
`, name, description, optional)
}

// writeKit materializes files (kit-relative paths mapped to contents) under a
// fresh temporary directory and returns the kit root.
func writeKit(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create directory for %s: %v", rel, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return root
}

// buildFiles layers an override map and a removal list over a base kit.
func buildFiles(base, override map[string]string, remove []string) map[string]string {
	files := make(map[string]string, len(base)+len(override))
	for path, content := range base {
		files[path] = content
	}
	for path, content := range override {
		files[path] = content
	}
	for _, path := range remove {
		delete(files, path)
	}
	return files
}

// joinErrors renders a slice of errors as a bullet list for failure messages.
func joinErrors(errs []error) string {
	var b strings.Builder
	for _, err := range errs {
		fmt.Fprintf(&b, "- %v\n", err)
	}
	return b.String()
}

func TestSafeJoin(t *testing.T) {
	tests := []struct {
		name    string
		rel     string
		want    string
		wantErr string
	}{
		{name: "plain relative path", rel: "scripts/check.sh", want: filepath.Join("root", "scripts", "check.sh")},
		{name: "nested relative path", rel: "a/b/c.txt", want: filepath.Join("root", "a", "b", "c.txt")},
		{name: "dot segment is fine", rel: "./scripts/x.sh", want: filepath.Join("root", "scripts", "x.sh")},
		{name: "traversal rejected", rel: "../outside.sh", wantErr: `must not contain ..`},
		{name: "interior traversal rejected", rel: "scripts/../../outside.sh", wantErr: `must not contain ..`},
		{name: "absolute rejected", rel: "/etc/passwd", wantErr: "absolute path"},
		{name: "empty rejected", rel: "   ", wantErr: "path is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := safeJoin("root", tt.rel)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("safeJoin(%q) error = %v, want containing %q", tt.rel, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("safeJoin(%q) unexpected error: %v", tt.rel, err)
			}
			if filepath.Clean(got) != filepath.Clean(tt.want) {
				t.Fatalf("safeJoin(%q) = %q, want %q", tt.rel, got, tt.want)
			}
		})
	}
}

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
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fm, body, err := splitFrontmatter(tt.content)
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
