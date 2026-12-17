// Package kit loads and validates the files that make up an agent kit:
// agentsync.yaml, AGENTS.base.md, roles/*.md, skills/*/SKILL.md, and hooks.yaml.
//
// Phase 1 is validate-only: the package never generates harness-native
// configuration and never executes hooks.
package kit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// CanonicalTools is the closed set of tool names that roles may reference in
// their capabilities and that agentsync.yaml may map.
var CanonicalTools = []string{"read", "search", "shell", "edit", "web"}

// Tiers is the closed set of tier names.
var Tiers = []string{"maestro", "fast", "strong"}

// HookEvents is the closed set of hook events.
var HookEvents = []string{"after_edit", "before_shell", "before_finish", "session_start"}

// MakeCommands is the closed set of commands a hook run field may hold
// directly: this kit's Make targets. The kit's user contract is that all
// agents and hooks only call Make targets; any other run value must be a
// script inside the kit that itself calls these targets.
var MakeCommands = []string{"make fmt", "make lint", "make test", "make changed"}

// kebabPattern matches lowercase kebab-case identifiers: digits and lowercase
// letters separated by single hyphens, with no leading or trailing hyphen.
var kebabPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// isKebab reports whether s is a lowercase kebab-case identifier.
func isKebab(s string) bool { return kebabPattern.MatchString(s) }

func stringSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}

var (
	canonicalToolSet = stringSet(CanonicalTools)
	tierSet          = stringSet(Tiers)
	hookEventSet     = stringSet(HookEvents)
	makeCommandSet   = stringSet(MakeCommands)
)

// AgentSync is the parsed agentsync.yaml file.
type AgentSync struct {
	Version *int                             `yaml:"version"`
	Tools   map[string]ToolRule              `yaml:"tools"`
	Targets map[string]map[string]TargetTier `yaml:"targets"`
}

// ToolRule explicitly lists the tiers allowed to use one canonical tool.
type ToolRule struct {
	Tiers []string `yaml:"tiers"`
}

// TargetTier is one tier entry of one target in agentsync.yaml. Model is an
// opaque string; agent-kit never checks it against any real harness.
type TargetTier struct {
	Enabled *bool  `yaml:"enabled"`
	Model   string `yaml:"model"`
}

// RoleFrontmatter is the frontmatter schema of roles/*.md. All fields except
// Skills are required.
type RoleFrontmatter struct {
	Name         string   `yaml:"name"`
	Description  string   `yaml:"description"`
	ModelTier    string   `yaml:"model_tier"`
	Capabilities []string `yaml:"capabilities"`
	Skills       []string `yaml:"skills"`
}

// SkillFrontmatter is the frontmatter schema of skills/*/SKILL.md, following
// the Agent Skills standard fields: Name and Description are required;
// License and Compatibility are optional strings, and Metadata is an
// optional free-form mapping.
type SkillFrontmatter struct {
	Name          string         `yaml:"name"`
	Description   string         `yaml:"description"`
	License       *string        `yaml:"license"`
	Compatibility *string        `yaml:"compatibility"`
	Metadata      map[string]any `yaml:"metadata"`
}

// Hook is one entry of the hooks.yaml list.
type Hook struct {
	On       string `yaml:"on"`
	Run      string `yaml:"run"`
	Blocking *bool  `yaml:"blocking"`
}

// RoleFile is one roles/*.md file with its parsed frontmatter.
type RoleFile struct {
	// Path is the file path relative to the kit root, e.g. roles/maestro.md.
	Path string
	// Stem is the file name without the .md extension.
	Stem        string
	Frontmatter RoleFrontmatter
}

// SkillFile is one skills/*/SKILL.md file with its parsed frontmatter.
type SkillFile struct {
	// Path is the file path relative to the kit root, e.g. skills/lint/SKILL.md.
	Path string
	// Dir is the skill directory name, e.g. lint.
	Dir         string
	Frontmatter SkillFrontmatter
}

// safeJoin joins rel onto root and refuses paths that could escape the kit:
// empty paths, absolute paths, and any ".." segment are rejected. This is the
// traversal guard for every path that comes from kit configuration.
func safeJoin(root, rel string) (string, error) {
	clean := strings.TrimSpace(filepath.ToSlash(rel))
	if clean == "" {
		return "", errors.New("path is empty")
	}
	if filepath.IsAbs(clean) {
		return "", fmt.Errorf("absolute path %q is not allowed", rel)
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == ".." {
			return "", fmt.Errorf("path %q must not contain ..", rel)
		}
	}
	return filepath.Join(root, filepath.FromSlash(clean)), nil
}

// splitFrontmatter splits a markdown file into its YAML frontmatter block and
// body. The file must start with a "---" line and close the block with another
// "---" line on its own.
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

// decodeStrict decodes YAML into out, rejecting unknown fields so the kit
// schemas stay closed.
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

// loadFrontmatter reads path, splits its frontmatter, and strictly decodes it
// into a *T.
func loadFrontmatter[T any](path string) (*T, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	front, _, err := splitFrontmatter(string(data))
	if err != nil {
		return nil, err
	}
	var out T
	if err := decodeStrict([]byte(front), &out); err != nil {
		return nil, fmt.Errorf("invalid frontmatter YAML: %w", err)
	}
	return &out, nil
}

// loadAgentSync reads and strictly parses agentsync.yaml.
func loadAgentSync(root string) (*AgentSync, error) {
	data, err := os.ReadFile(filepath.Join(root, "agentsync.yaml"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errors.New("agentsync.yaml: required kit file not found")
		}
		return nil, fmt.Errorf("agentsync.yaml: %w", err)
	}
	var cfg AgentSync
	if err := decodeStrict(data, &cfg); err != nil {
		return nil, fmt.Errorf("agentsync.yaml: invalid YAML: %w", err)
	}
	return &cfg, nil
}

// loadRoles reads every roles/*.md file.
func loadRoles(root string) ([]*RoleFile, []error) {
	dir := filepath.Join(root, "roles")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, []error{errors.New("roles: directory not found; a kit must define at least one role")}
		}
		return nil, []error{fmt.Errorf("roles: %w", err)}
	}
	var roles []*RoleFile
	var errs []error
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".md" {
			continue
		}
		fm, err := loadFrontmatter[RoleFrontmatter](filepath.Join(dir, entry.Name()))
		if err != nil {
			errs = append(errs, fmt.Errorf("roles/%s: %w", entry.Name(), err))
			continue
		}
		roles = append(roles, &RoleFile{
			Path:        "roles/" + entry.Name(),
			Stem:        strings.TrimSuffix(entry.Name(), ".md"),
			Frontmatter: *fm,
		})
	}
	return roles, errs
}

// loadSkills reads every skills/*/SKILL.md file. Skills are optional: a kit
// without a skills directory simply has no skills.
func loadSkills(root string) ([]*SkillFile, []error) {
	matches, err := filepath.Glob(filepath.Join(root, "skills", "*", "SKILL.md"))
	if err != nil {
		return nil, []error{fmt.Errorf("skills: %w", err)}
	}
	var skills []*SkillFile
	var errs []error
	for _, match := range matches {
		dir := filepath.Base(filepath.Dir(match))
		fm, err := loadFrontmatter[SkillFrontmatter](match)
		if err != nil {
			errs = append(errs, fmt.Errorf("skills/%s/SKILL.md: %w", dir, err))
			continue
		}
		skills = append(skills, &SkillFile{
			Path:        "skills/" + dir + "/SKILL.md",
			Dir:         dir,
			Frontmatter: *fm,
		})
	}
	return skills, errs
}

// loadHooks reads and strictly parses hooks.yaml, which is a bare YAML list
// of hooks (fields: on, run, blocking). The file is optional; a missing file
// reports found=false. An empty hook list must be written as [].
func loadHooks(root string) (hooks []Hook, found bool, err error) {
	data, err := os.ReadFile(filepath.Join(root, "hooks.yaml"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, true, fmt.Errorf("hooks.yaml: %w", err)
	}
	if err := decodeStrict(data, &hooks); err != nil {
		return nil, true, fmt.Errorf("hooks.yaml: invalid YAML: %w", err)
	}
	if hooks == nil {
		return nil, true, errors.New("hooks.yaml: must be a list of hooks (use [] when there are none)")
	}
	return hooks, true, nil
}
