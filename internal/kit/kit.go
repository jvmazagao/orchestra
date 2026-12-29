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

	"agentkit/internal/metadata"

	"gopkg.in/yaml.v3"
)

var CanonicalTools = []string{"read", "search", "shell", "edit", "web"}

var Tiers = []string{"maestro", "fast", "strong"}

var HookEvents = []string{"after_edit", "before_shell", "before_finish", "session_start"}

// MakeCommands is the closed set of commands a hook run field may hold
// directly: this kit's Make targets. The kit's user contract is that all
// agents and hooks only call Make targets; any other run value must be a
// script inside the kit that itself calls these targets.
var MakeCommands = []string{"make fmt", "make lint", "make test", "make changed"}

var kebabPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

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

type AgentSync struct {
	Version *int                             `yaml:"version"`
	Tools   map[string]ToolRule              `yaml:"tools"`
	Targets map[string]map[string]TargetTier `yaml:"targets"`
}

type ToolRule struct {
	Tiers []string `yaml:"tiers"`
}

type TargetTier struct {
	Enabled *bool  `yaml:"enabled"`
	Model   string `yaml:"model"`
}

type RoleFrontmatter = metadata.RoleFrontmatter

type SkillFrontmatter = metadata.SkillFrontmatter

type RoleMetadata interface {
	ProcessRole(data []byte) (metadata.RoleDocument, error)
}

type SkillMetadata interface {
	ProcessSkill(data []byte) (metadata.SkillDocument, error)
}

type Metadata interface {
	RoleMetadata
	SkillMetadata
}

type Hook struct {
	On       string `yaml:"on"`
	Run      string `yaml:"run"`
	Blocking *bool  `yaml:"blocking"`
}

type RoleFile struct {
	Path string

	Stem        string
	Frontmatter RoleFrontmatter
}

type SkillFile struct {
	Path string

	Dir         string
	Frontmatter SkillFrontmatter
}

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

func loadRoles(root string, src RoleMetadata) ([]*RoleFile, []error) {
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
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			errs = append(errs, fmt.Errorf("roles/%s: %w", entry.Name(), err))
			continue
		}
		doc, err := src.ProcessRole(data)
		if err != nil {
			errs = append(errs, fmt.Errorf("roles/%s: %w", entry.Name(), err))
			continue
		}
		roles = append(roles, &RoleFile{
			Path:        "roles/" + entry.Name(),
			Stem:        strings.TrimSuffix(entry.Name(), ".md"),
			Frontmatter: doc.Frontmatter,
		})
	}
	return roles, errs
}

func loadSkills(root string, src SkillMetadata) ([]*SkillFile, []error) {
	matches, err := filepath.Glob(filepath.Join(root, "skills", "*", "SKILL.md"))
	if err != nil {
		return nil, []error{fmt.Errorf("skills: %w", err)}
	}
	var skills []*SkillFile
	var errs []error
	for _, match := range matches {
		dir := filepath.Base(filepath.Dir(match))
		data, err := os.ReadFile(match)
		if err != nil {
			errs = append(errs, fmt.Errorf("skills/%s/SKILL.md: %w", dir, err))
			continue
		}
		doc, err := src.ProcessSkill(data)
		if err != nil {
			errs = append(errs, fmt.Errorf("skills/%s/SKILL.md: %w", dir, err))
			continue
		}
		skills = append(skills, &SkillFile{
			Path:        "skills/" + dir + "/SKILL.md",
			Dir:         dir,
			Frontmatter: doc.Frontmatter,
		})
	}
	return skills, errs
}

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
