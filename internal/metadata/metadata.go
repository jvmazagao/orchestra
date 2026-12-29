package metadata

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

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

type RoleDocument struct {
	Frontmatter RoleFrontmatter

	Body string
}

type SkillDocument struct {
	Frontmatter SkillFrontmatter

	Body string
}

type YAMLProcessor struct{}

func (p YAMLProcessor) ProcessRole(data []byte) (RoleDocument, error) {
	front, body, err := p.splitFrontmatter(string(data))
	if err != nil {
		return RoleDocument{}, err
	}
	var fm RoleFrontmatter
	if err := p.decodeStrict([]byte(front), &fm); err != nil {
		return RoleDocument{}, fmt.Errorf("invalid frontmatter YAML: %w", err)
	}
	return RoleDocument{Frontmatter: fm, Body: body}, nil
}

func (p YAMLProcessor) ProcessSkill(data []byte) (SkillDocument, error) {
	front, body, err := p.splitFrontmatter(string(data))
	if err != nil {
		return SkillDocument{}, err
	}
	var fm SkillFrontmatter
	if err := p.decodeStrict([]byte(front), &fm); err != nil {
		return SkillDocument{}, fmt.Errorf("invalid frontmatter YAML: %w", err)
	}
	return SkillDocument{Frontmatter: fm, Body: body}, nil
}

func (YAMLProcessor) splitFrontmatter(content string) (front string, body string, err error) {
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

func (YAMLProcessor) decodeStrict(data []byte, out any) error {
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
