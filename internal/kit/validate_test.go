package kit

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"agentkit/internal/metadata"
)

const toolsBlock = `tools:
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
`

const disabledTargetsBlock = `targets:
  example-target:
    maestro:
      enabled: false
      model: "REPLACE_WITH_INSTALLED_MODEL"
`

func agentsyncDoc(version, tools, targets string) string {
	return version + "\n" + tools + "\n" + targets
}

const validHooksList = `- on: after_edit
  run: scripts/check.sh
  blocking: true
`

const validSkill = `---
name: example
description: Example skill for fixtures.
license: MIT
compatibility: requires agents with SKILL.md support
metadata:
  author: agent-kit
---

Skill body.
`

const validScript = `#!/bin/sh
exit 0
`

func TestValidate(t *testing.T) {
	tests := []struct {
		name     string
		override map[string]string
		remove   []string
		wantErr  string
	}{

		{name: "valid kit", wantErr: ""},
		{
			name: "valid kit with skill and hook",
			override: map[string]string{
				"skills/example/SKILL.md": validSkill,
				"roles/maestro.md":        roleDoc("maestro", "Plans work and delegates.", "maestro", "[read, search, shell, web]", "[example]"),
				"hooks.yaml":              validHooksList,
				"scripts/check.sh":        validScript,
			},
			wantErr: "",
		},
		{
			name:    "valid kit without hooks.yaml (hooks are optional)",
			remove:  []string{"hooks.yaml"},
			wantErr: "",
		},
		{
			name: "valid kit with enabled target and real model",
			override: map[string]string{
				"agentsync.yaml": agentsyncDoc("version: 1", toolsBlock, `targets:
  example-target:
    fast:
      enabled: true
      model: some-real-model
`),
			},
			wantErr: "",
		},
		{
			name: "valid kit with enabled maestro target and real model",
			override: map[string]string{
				"agentsync.yaml": agentsyncDoc("version: 1", toolsBlock, `targets:
  example-target:
    maestro:
      enabled: true
      model: some-real-model
`),
			},
			wantErr: "",
		},

		{
			name:     "role name not kebab-case",
			override: map[string]string{"roles/maestro.md": roleDoc("Maestro", "Plans work.", "maestro", "[read]", "[]")},
			wantErr:  `role name "Maestro" must be kebab-case`,
		},
		{
			name:     "role name does not match file name",
			override: map[string]string{"roles/maestro.md": roleDoc("planner", "Plans work.", "maestro", "[read]", "[]")},
			wantErr:  `role name "planner" does not match file name "maestro.md"`,
		},
		{
			name:     "role missing description",
			override: map[string]string{"roles/maestro.md": roleDoc("maestro", "", "maestro", "[read]", "[]")},
			wantErr:  "roles/maestro.md: description is required",
		},
		{
			name:     "role model_tier not enumerated",
			override: map[string]string{"roles/maestro.md": roleDoc("maestro", "Plans work.", "turbo", "[read]", "[]")},
			wantErr:  `model_tier "turbo" is not one of: maestro, fast, strong`,
		},
		{
			name:     "role model_tier uses retired orchestrator tier",
			override: map[string]string{"roles/maestro.md": roleDoc("maestro", "Plans work.", "orchestrator", "[read]", "[]")},
			wantErr:  `model_tier "orchestrator" is not one of: maestro, fast, strong`,
		},

		{
			name:     "roles/orchestrator.md with maestro tier is valid",
			override: map[string]string{"roles/orchestrator.md": roleDoc("orchestrator", "Plans work.", "maestro", "[read, search, shell, web]", "[]")},
			wantErr:  "",
		},
		{
			name:     "roles/orchestrator.md with retired orchestrator tier is rejected",
			override: map[string]string{"roles/orchestrator.md": roleDoc("orchestrator", "Plans work.", "orchestrator", "[read, search, shell, web]", "[]")},
			wantErr:  `roles/orchestrator.md: model_tier "orchestrator" is not one of: maestro, fast, strong`,
		},
		{
			name:     "role capabilities empty",
			override: map[string]string{"roles/maestro.md": roleDoc("maestro", "Plans work.", "maestro", "[]", "[]")},
			wantErr:  "capabilities must list at least one of: read, search, shell, edit, web",
		},
		{
			name:     "role capability outside canonical set",
			override: map[string]string{"roles/maestro.md": roleDoc("maestro", "Plans work.", "maestro", "[read, delete]", "[]")},
			wantErr:  `capability "delete" is not one of: read, search, shell, edit, web`,
		},
		{
			name:     "role duplicate capability",
			override: map[string]string{"roles/maestro.md": roleDoc("maestro", "Plans work.", "maestro", "[read, read]", "[]")},
			wantErr:  `duplicate capability "read"`,
		},
		{
			name:     "role skill reference not kebab-case",
			override: map[string]string{"roles/maestro.md": roleDoc("maestro", "Plans work.", "maestro", "[read]", `["../outside"]`)},
			wantErr:  `skill reference "../outside" must be kebab-case`,
		},
		{
			name:     "role references missing skill",
			override: map[string]string{"roles/maestro.md": roleDoc("maestro", "Plans work.", "maestro", "[read]", "[ghost]")},
			wantErr:  `skill "ghost" not found at skills/ghost/SKILL.md`,
		},
		{
			name: "role references skill whose SKILL.md fails to parse",
			override: map[string]string{
				"skills/broken/SKILL.md": "---\nname: [unclosed\n---\nBody\n",
				"roles/maestro.md":       roleDoc("maestro", "Plans work.", "maestro", "[read]", "[broken]"),
			},
			wantErr: `skill "broken" exists but its SKILL.md failed to parse`,
		},
		{
			name:     "role frontmatter has unknown field",
			override: map[string]string{"roles/maestro.md": "---\nname: maestro\ndescription: Plans work.\nmodel_tier: maestro\ncapabilities: [read]\ncrab: true\n---\nBody\n"},
			wantErr:  "field crab not found",
		},
		{
			name:     "role missing frontmatter",
			override: map[string]string{"roles/maestro.md": "# Just markdown\n\nNo frontmatter here.\n"},
			wantErr:  "missing YAML frontmatter",
		},
		{
			name:     "role frontmatter malformed yaml",
			override: map[string]string{"roles/maestro.md": "---\nname: maestro\ndescription: bad: colon: here\nmodel_tier: maestro\ncapabilities: [read]\n---\nBody\n"},
			wantErr:  "invalid frontmatter YAML",
		},

		{
			name:    "agentsync.yaml missing",
			remove:  []string{"agentsync.yaml"},
			wantErr: "agentsync.yaml: required kit file not found",
		},
		{
			name:     "agentsync.yaml malformed yaml",
			override: map[string]string{"agentsync.yaml": "version: 1\ntools:\n\tread:\n    tiers: []\n"},
			wantErr:  "agentsync.yaml: invalid YAML",
		},
		{
			name:     "agentsync.yaml unsupported version",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 2", toolsBlock, disabledTargetsBlock)},
			wantErr:  "unsupported version 2; only version 1 is supported",
		},
		{
			name:     "agentsync.yaml version missing",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("", toolsBlock, disabledTargetsBlock)},
			wantErr:  "agentsync.yaml: version is required",
		},
		{
			name:     "agentsync.yaml tools mapping missing",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", "", disabledTargetsBlock)},
			wantErr:  "agentsync.yaml: tools mapping is required",
		},
		{
			name: "agentsync.yaml unknown tool",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", `tools:
  read:
    tiers: [fast]
  write:
    tiers: [fast]
`, "")},
			wantErr: `unknown tool "write" in tools mapping`,
		},
		{
			name: "agentsync.yaml tool with empty tiers",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", `tools:
  read:
    tiers: []
`, "")},
			wantErr: "tools.read: at least one tier is required",
		},
		{
			name: "agentsync.yaml tool with unknown tier",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", `tools:
  read:
    tiers: [turbo]
`, "")},
			wantErr: `tools.read: unknown tier "turbo"`,
		},
		{
			name: "agentsync.yaml tool with retired orchestrator tier",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", `tools:
  read:
    tiers: [orchestrator]
`, "")},
			wantErr: `tools.read: unknown tier "orchestrator"`,
		},
		{
			name: "agentsync.yaml tool with duplicate tier",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", `tools:
  read:
    tiers: [fast, fast]
`, "")},
			wantErr: `tools.read: duplicate tier "fast"`,
		},
		{
			name:     "agentsync.yaml unknown top-level field",
			override: map[string]string{"agentsync.yaml": "version: 1\ncrab: true\n" + toolsBlock},
			wantErr:  "field crab not found",
		},
		{
			name: "agentsync.yaml target name not kebab-case",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", toolsBlock, `targets:
  Example_Target:
    maestro:
      enabled: false
`)},
			wantErr: `target name "Example_Target" must be kebab-case`,
		},
		{
			name: "agentsync.yaml target with unknown tier",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", toolsBlock, `targets:
  example-target:
    turbo:
      enabled: false
`)},
			wantErr: `unknown tier "turbo"`,
		},
		{
			name: "agentsync.yaml target with retired orchestrator tier key",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", toolsBlock, `targets:
  example-target:
    orchestrator:
      enabled: false
`)},
			wantErr: `unknown tier "orchestrator"`,
		},
		{
			name: "enabled target with empty model",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", toolsBlock, `targets:
  example-target:
    fast:
      enabled: true
      model: ""
`)},
			wantErr: `tier "fast" is enabled and requires a non-empty model`,
		},
		{
			name: "enabled target with placeholder model",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", toolsBlock, `targets:
  example-target:
    fast:
      enabled: true
      model: REPLACE_WITH_INSTALLED_MODEL
`)},
			wantErr: `is a placeholder`,
		},
		{
			name: "enabled target tier not granted by tools mapping",
			override: map[string]string{"agentsync.yaml": agentsyncDoc("version: 1", `tools:
  read:
    tiers: [maestro, strong]
  search:
    tiers: [maestro, strong]
  shell:
    tiers: [maestro, strong]
  edit:
    tiers: [strong]
  web:
    tiers: [maestro, strong]
`, `targets:
  example-target:
    fast:
      enabled: true
      model: some-real-model
`)},
			wantErr: `tier "fast" is enabled but no tool in the tools mapping grants that tier`,
		},

		{
			name:     "hooks.yaml empty list is valid",
			override: map[string]string{"hooks.yaml": "[]\n"},
			wantErr:  "",
		},
		{
			name:     "hooks.yaml null instead of a list",
			override: map[string]string{"hooks.yaml": "null\n"},
			wantErr:  "hooks.yaml: must be a list of hooks (use [] when there are none)",
		},
		{
			name:     "hooks.yaml is a mapping, not a list",
			override: map[string]string{"hooks.yaml": "version: 1\n"},
			wantErr:  "hooks.yaml: invalid YAML",
		},
		{
			name:     "hook on outside enum",
			override: map[string]string{"hooks.yaml": "- on: on_boot\n  run: scripts/check.sh\n  blocking: true\n", "scripts/check.sh": validScript},
			wantErr:  `on "on_boot" is not one of: after_edit, before_shell, before_finish, session_start`,
		},
		{
			name:     "hook run missing",
			override: map[string]string{"hooks.yaml": "- on: after_edit\n  blocking: true\n"},
			wantErr:  "hooks.yaml: hooks[0]: run is required",
		},
		{
			name:     "hook run path traversal",
			override: map[string]string{"hooks.yaml": "- on: after_edit\n  run: ../../evil.sh\n  blocking: true\n"},
			wantErr:  `run "../../evil.sh" is unsafe`,
		},
		{
			name:     "hook run absolute path",
			override: map[string]string{"hooks.yaml": "- on: after_edit\n  run: /bin/true\n  blocking: true\n"},
			wantErr:  `run "/bin/true" is unsafe`,
		},
		{
			name: "hook run make target commands are valid",
			override: map[string]string{"hooks.yaml": `- on: after_edit
  run: make fmt
  blocking: true
- on: before_shell
  run: make lint
  blocking: false
- on: before_finish
  run: make test
  blocking: true
- on: session_start
  run: make changed
  blocking: false
`},
			wantErr: "",
		},
		{
			name:     "hook run make target outside the allowed set",
			override: map[string]string{"hooks.yaml": "- on: after_edit\n  run: make deploy\n  blocking: true\n"},
			wantErr:  `run "make deploy" is neither a Make target command`,
		},
		{
			name:     "hook run arbitrary shell string rejected",
			override: map[string]string{"hooks.yaml": "- on: after_edit\n  run: make fmt && make lint\n  blocking: true\n"},
			wantErr:  "is neither a Make target command",
		},
		{
			name:     "hook run script not found",
			override: map[string]string{"hooks.yaml": "- on: after_edit\n  run: scripts/nope.sh\n  blocking: true\n"},
			wantErr:  `run "scripts/nope.sh" is neither a Make target command`,
		},
		{
			name:     "hook blocking missing",
			override: map[string]string{"hooks.yaml": "- on: after_edit\n  run: scripts/check.sh\n", "scripts/check.sh": validScript},
			wantErr:  "hooks.yaml: hooks[0]: blocking is required",
		},
		{
			name:     "hook blocking wrong type",
			override: map[string]string{"hooks.yaml": "- on: after_edit\n  run: scripts/check.sh\n  blocking: maybe\n"},
			wantErr:  "hooks.yaml: invalid YAML",
		},
		{
			name:     "hooks.yaml malformed yaml",
			override: map[string]string{"hooks.yaml": "- on: after_edit\n  run: [unclosed\n"},
			wantErr:  "hooks.yaml: invalid YAML",
		},
		{
			name:     "hook has unknown field",
			override: map[string]string{"hooks.yaml": "- on: after_edit\n  run: scripts/check.sh\n  blocking: true\n  description: extra\n", "scripts/check.sh": validScript},
			wantErr:  "field description not found",
		},

		{
			name:     "skill missing description",
			override: map[string]string{"skills/broken/SKILL.md": skillDoc("broken", "", "")},
			wantErr:  "skills/broken/SKILL.md: description is required",
		},
		{
			name:     "skill name not kebab-case",
			override: map[string]string{"skills/example/SKILL.md": skillDoc(`"Example Skill"`, "Example skill.", "")},
			wantErr:  `skill name "Example Skill" must be kebab-case`,
		},
		{
			name:     "skill name does not match directory",
			override: map[string]string{"skills/example/SKILL.md": skillDoc("other", "Example skill.", "")},
			wantErr:  `skill name "other" does not match its directory "example"`,
		},
		{
			name:     "skill license empty",
			override: map[string]string{"skills/broken/SKILL.md": skillDoc("broken", "Broken skill.", `license: ""`)},
			wantErr:  "skills/broken/SKILL.md: license must not be empty when present",
		},
		{
			name:     "skill compatibility empty",
			override: map[string]string{"skills/broken/SKILL.md": skillDoc("broken", "Broken skill.", `compatibility: ""`)},
			wantErr:  "skills/broken/SKILL.md: compatibility must not be empty when present",
		},
		{
			name:     "skill metadata empty mapping",
			override: map[string]string{"skills/broken/SKILL.md": skillDoc("broken", "Broken skill.", "metadata: {}")},
			wantErr:  "skills/broken/SKILL.md: metadata must be a non-empty mapping when present",
		},
		{
			name:     "skill metadata not a mapping",
			override: map[string]string{"skills/broken/SKILL.md": skillDoc("broken", "Broken skill.", "metadata: not-a-mapping")},
			wantErr:  "invalid frontmatter YAML",
		},
		{
			name:     "skill frontmatter has unknown field",
			override: map[string]string{"skills/example/SKILL.md": "---\nname: example\ndescription: Example.\ncrab: true\n---\nBody\n"},
			wantErr:  "field crab not found",
		},

		{
			name:    "AGENTS.base.md missing",
			remove:  []string{"AGENTS.base.md"},
			wantErr: "AGENTS.base.md: required base instructions file not found",
		},
		{
			name:     "AGENTS.base.md empty",
			override: map[string]string{"AGENTS.base.md": "   \n"},
			wantErr:  "AGENTS.base.md: base instructions file is empty",
		},
		{
			name:    "roles directory missing",
			remove:  []string{"roles/maestro.md"},
			wantErr: "roles: directory not found; a kit must define at least one role",
		},
		{
			name:     "roles directory has no role files",
			override: map[string]string{"roles/.keep": ""},
			remove:   []string{"roles/maestro.md"},
			wantErr:  "roles: no role files found; a kit must define at least one role",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := buildFiles(baseKit(), tt.override, tt.remove)
			errs := Validate(writeKit(t, files))
			if tt.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("expected a valid kit, got errors:\n%s", joinErrors(errs))
				}
				return
			}
			if len(errs) == 0 {
				t.Fatalf("expected an error containing %q, got none", tt.wantErr)
			}
			if !strings.Contains(joinErrors(errs), tt.wantErr) {
				t.Fatalf("expected an error containing %q, got:\n%s", tt.wantErr, joinErrors(errs))
			}
		})
	}
}

func TestValidateHooksRun(t *testing.T) {
	tests := []struct {
		name    string
		run     string
		wantErr string
	}{
		{name: "empty run", run: "", wantErr: "hooks.yaml: hooks[0]: run is required"},
		{name: "whitespace-only run", run: " \t\n ", wantErr: "hooks.yaml: hooks[0]: run is required"},
		{name: "canonical Make command", run: "make changed"},
		{name: "whitespace-surrounded Make command", run: " \tmake changed\n "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocking := true
			errs := validateHooks(t.TempDir(), []Hook{{On: "after_edit", Run: tt.run, Blocking: &blocking}})
			if tt.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("validateHooks unexpected errors:\n%s", joinErrors(errs))
				}
				return
			}
			if len(errs) != 1 {
				t.Fatalf("validateHooks returned %d errors, want exactly one: %q; got:\n%s", len(errs), tt.wantErr, joinErrors(errs))
			}
			if errs[0].Error() != tt.wantErr {
				t.Fatalf("validateHooks error = %q, want %q", errs[0].Error(), tt.wantErr)
			}
		})
	}
}

func TestValidateShippedKit(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the test source file")
	}

	repoRoot := filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
	if errs := Validate(repoRoot); len(errs) != 0 {
		t.Fatalf("shipped kit must stay valid:\n%s", joinErrors(errs))
	}
}

type stubMetadata struct {
	roleCalls  int
	skillCalls int
}

func (s *stubMetadata) ProcessRole(data []byte) (metadata.RoleDocument, error) {
	s.roleCalls++
	return metadata.RoleDocument{Frontmatter: metadata.RoleFrontmatter{
		Name:         "maestro",
		Description:  "Injected role.",
		ModelTier:    "turbo",
		Capabilities: []string{"read"},
	}}, nil
}

func (s *stubMetadata) ProcessSkill(data []byte) (metadata.SkillDocument, error) {
	s.skillCalls++
	return metadata.SkillDocument{Frontmatter: metadata.SkillFrontmatter{
		Name:        "mismatch",
		Description: "Injected skill.",
	}}, nil
}

func TestValidateWithMetadataUsesInjectedSource(t *testing.T) {
	files := buildFiles(baseKit(), map[string]string{
		"skills/example/SKILL.md": validSkill,
		"roles/maestro.md":        roleDoc("maestro", "Plans work and delegates.", "maestro", "[read, search, shell, web]", "[example]"),
	}, nil)
	src := &stubMetadata{}
	errs := ValidateWithMetadata(writeKit(t, files), src)
	got := joinErrors(errs)
	for _, want := range []string{
		`model_tier "turbo" is not one of: maestro, fast, strong`,
		`skill name "mismatch" does not match its directory "example"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected an error containing %q, got:\n%s", want, got)
		}
	}
	if src.roleCalls != 1 {
		t.Fatalf("ProcessRole called %d times, want 1", src.roleCalls)
	}
	if src.skillCalls != 1 {
		t.Fatalf("ProcessSkill called %d times, want 1", src.skillCalls)
	}
}

func TestValidateDefaultsToYAMLSource(t *testing.T) {
	files := buildFiles(baseKit(), map[string]string{
		"roles/maestro.md": roleDoc("maestro", "Plans work.", "turbo", "[read]", "[]"),
	}, nil)
	root := writeKit(t, files)
	defaultErrs := joinErrors(Validate(root))
	if defaultErrs == "" {
		t.Fatal("the fixture must be invalid")
	}
	yamlErrs := joinErrors(ValidateWithMetadata(root, metadata.YAMLProcessor{}))
	if defaultErrs != yamlErrs {
		t.Fatalf("Validate and ValidateWithMetadata with the YAML source disagree:\n%s\n%s", defaultErrs, yamlErrs)
	}
}
