package kit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Validate checks the agent kit rooted at root and returns every problem it
// finds; an empty result means the kit is valid. The kit is checked for
// internal consistency only: validation says nothing about whether any
// external harness would accept the kit's configuration.
func Validate(root string) []error {
	var errs []error

	syncCfg, syncErr := loadAgentSync(root)
	if syncErr != nil {
		errs = append(errs, syncErr)
	}

	errs = append(errs, checkBaseFile(root)...)

	roles, roleErrs := loadRoles(root)
	errs = append(errs, roleErrs...)
	if len(roles) == 0 && len(roleErrs) == 0 {
		errs = append(errs, errors.New("roles: no role files found; a kit must define at least one role"))
	}

	skills, skillErrs := loadSkills(root)
	errs = append(errs, skillErrs...)
	skillDirs := make(map[string]bool, len(skills))
	for _, skill := range skills {
		skillDirs[skill.Dir] = true
	}

	hooks, hooksFound, hooksErr := loadHooks(root)
	if hooksErr != nil {
		errs = append(errs, hooksErr)
	}

	if syncCfg != nil {
		errs = append(errs, validateAgentSync(syncCfg)...)
	}
	for _, role := range roles {
		errs = append(errs, validateRole(root, role, skillDirs)...)
	}
	for _, skill := range skills {
		errs = append(errs, validateSkill(skill)...)
	}
	if hooksFound && hooksErr == nil {
		errs = append(errs, validateHooks(root, hooks)...)
	}
	return errs
}

// checkBaseFile verifies that AGENTS.base.md exists and is non-empty.
func checkBaseFile(root string) []error {
	data, err := os.ReadFile(filepath.Join(root, "AGENTS.base.md"))
	if err != nil {
		if os.IsNotExist(err) {
			return []error{errors.New("AGENTS.base.md: required base instructions file not found")}
		}
		return []error{fmt.Errorf("AGENTS.base.md: %w", err)}
	}
	if strings.TrimSpace(string(data)) == "" {
		return []error{errors.New("AGENTS.base.md: base instructions file is empty")}
	}
	return nil
}

// validateAgentSync checks the agentsync.yaml tier and target mapping.
func validateAgentSync(cfg *AgentSync) []error {
	var errs []error
	if cfg.Version == nil {
		errs = append(errs, errors.New("agentsync.yaml: version is required"))
	} else if *cfg.Version != 1 {
		errs = append(errs, fmt.Errorf("agentsync.yaml: unsupported version %d; only version 1 is supported", *cfg.Version))
	}
	if cfg.Tools == nil {
		errs = append(errs, errors.New("agentsync.yaml: tools mapping is required"))
	} else {
		for _, name := range sortedKeys(cfg.Tools) {
			rule := cfg.Tools[name]
			if !canonicalToolSet[name] {
				errs = append(errs, fmt.Errorf("agentsync.yaml: unknown tool %q in tools mapping (allowed: %s)", name, strings.Join(CanonicalTools, ", ")))
				continue
			}
			if len(rule.Tiers) == 0 {
				errs = append(errs, fmt.Errorf("agentsync.yaml: tools.%s: at least one tier is required", name))
				continue
			}
			seen := make(map[string]bool, len(rule.Tiers))
			for _, tier := range rule.Tiers {
				if !tierSet[tier] {
					errs = append(errs, fmt.Errorf("agentsync.yaml: tools.%s: unknown tier %q (allowed: %s)", name, tier, strings.Join(Tiers, ", ")))
					continue
				}
				if seen[tier] {
					errs = append(errs, fmt.Errorf("agentsync.yaml: tools.%s: duplicate tier %q", name, tier))
				}
				seen[tier] = true
			}
		}
	}
	errs = append(errs, validateTargets(cfg)...)
	return errs
}

// mappedTiers returns the set of tiers granted by at least one tool rule.
func mappedTiers(cfg *AgentSync) map[string]bool {
	granted := make(map[string]bool)
	for _, rule := range cfg.Tools {
		for _, tier := range rule.Tiers {
			if tierSet[tier] {
				granted[tier] = true
			}
		}
	}
	return granted
}

// validateTargets checks every target entry: names must be kebab-case, tier
// keys must be enumerated tiers, and enabled entries need a real model and a
// tier that the tools mapping actually grants.
func validateTargets(cfg *AgentSync) []error {
	if cfg.Targets == nil {
		return nil
	}
	var errs []error
	granted := mappedTiers(cfg)
	for _, name := range sortedKeys(cfg.Targets) {
		if !isKebab(name) {
			errs = append(errs, fmt.Errorf("agentsync.yaml: target name %q must be kebab-case", name))
		}
		tiers := cfg.Targets[name]
		for _, tier := range sortedKeys(tiers) {
			entry := tiers[tier]
			if !tierSet[tier] {
				errs = append(errs, fmt.Errorf("agentsync.yaml: target %q: unknown tier %q (allowed: %s)", name, tier, strings.Join(Tiers, ", ")))
				continue
			}
			if entry.Enabled == nil || !*entry.Enabled {
				continue
			}
			if entry.Model == "" {
				errs = append(errs, fmt.Errorf("agentsync.yaml: target %q: tier %q is enabled and requires a non-empty model", name, tier))
			} else if isPlaceholderModel(entry.Model) {
				errs = append(errs, fmt.Errorf("agentsync.yaml: target %q: tier %q is enabled but model %q is a placeholder; set a real model ID from the installed harness first", name, tier, entry.Model))
			}
			if !granted[tier] {
				errs = append(errs, fmt.Errorf("agentsync.yaml: target %q: tier %q is enabled but no tool in the tools mapping grants that tier", name, tier))
			}
		}
	}
	return errs
}

// isPlaceholderModel reports whether a model string is an illustrative
// placeholder rather than a real model ID.
func isPlaceholderModel(model string) bool {
	upper := strings.ToUpper(model)
	return strings.Contains(upper, "PLACEHOLDER") || strings.HasPrefix(upper, "REPLACE_WITH")
}

// validateRole checks one role file: name, description, tier, capabilities,
// and skill references (including that referenced skills exist).
func validateRole(root string, role *RoleFile, skillDirs map[string]bool) []error {
	var errs []error
	fm := role.Frontmatter
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: %s", role.Path, fmt.Sprintf(format, args...)))
	}

	if !isKebab(fm.Name) {
		add("role name %q must be kebab-case", fm.Name)
	} else if fm.Name != role.Stem {
		add("role name %q does not match file name %q", fm.Name, role.Stem+".md")
	}
	if strings.TrimSpace(fm.Description) == "" {
		add("description is required")
	}
	if !tierSet[fm.ModelTier] {
		add("model_tier %q is not one of: %s", fm.ModelTier, strings.Join(Tiers, ", "))
	}
	if len(fm.Capabilities) == 0 {
		add("capabilities must list at least one of: %s", strings.Join(CanonicalTools, ", "))
	}
	seenCap := make(map[string]bool, len(fm.Capabilities))
	for _, capability := range fm.Capabilities {
		if !canonicalToolSet[capability] {
			add("capability %q is not one of: %s", capability, strings.Join(CanonicalTools, ", "))
			continue
		}
		if seenCap[capability] {
			add("duplicate capability %q", capability)
		}
		seenCap[capability] = true
	}
	for _, skillRef := range fm.Skills {
		if !isKebab(skillRef) {
			add("skill reference %q must be kebab-case", skillRef)
			continue
		}
		// Defense in depth: kebab-case already excludes separators, but
		// references still resolve through safeJoin so they can never
		// traverse outside the kit.
		skillPath, err := safeJoin(root, "skills/"+skillRef+"/SKILL.md")
		if err != nil {
			add("skill reference %q is unsafe: %v", skillRef, err)
			continue
		}
		if _, statErr := os.Stat(skillPath); statErr != nil {
			add("skill %q not found at skills/%s/SKILL.md", skillRef, skillRef)
			continue
		}
		if !skillDirs[skillRef] {
			add("skill %q exists but its SKILL.md failed to parse", skillRef)
		}
	}
	return errs
}

// validateSkill checks one skill file's Agent Skills standard frontmatter
// fields: required name and description, and optional license,
// compatibility, and metadata.
func validateSkill(skill *SkillFile) []error {
	var errs []error
	fm := skill.Frontmatter
	if !isKebab(fm.Name) {
		errs = append(errs, fmt.Errorf("%s: skill name %q must be kebab-case", skill.Path, fm.Name))
	} else if fm.Name != skill.Dir {
		errs = append(errs, fmt.Errorf("%s: skill name %q does not match its directory %q", skill.Path, fm.Name, skill.Dir))
	}
	if strings.TrimSpace(fm.Description) == "" {
		errs = append(errs, fmt.Errorf("%s: description is required", skill.Path))
	}
	if fm.License != nil && strings.TrimSpace(*fm.License) == "" {
		errs = append(errs, fmt.Errorf("%s: license must not be empty when present", skill.Path))
	}
	if fm.Compatibility != nil && strings.TrimSpace(*fm.Compatibility) == "" {
		errs = append(errs, fmt.Errorf("%s: compatibility must not be empty when present", skill.Path))
	}
	if fm.Metadata != nil && len(fm.Metadata) == 0 {
		errs = append(errs, fmt.Errorf("%s: metadata must be a non-empty mapping when present", skill.Path))
	}
	return errs
}

// validateHooks checks every entry of the hooks.yaml list: its on event, run
// command (one of the kit's Make targets, or a safe existing script inside
// the kit), and blocking flag. Nothing is ever executed.
func validateHooks(root string, hooks []Hook) []error {
	var errs []error
	for i, hook := range hooks {
		where := fmt.Sprintf("hooks.yaml: hooks[%d]", i)
		if !hookEventSet[hook.On] {
			errs = append(errs, fmt.Errorf("%s: on %q is not one of: %s", where, hook.On, strings.Join(HookEvents, ", ")))
		}
		run := strings.TrimSpace(hook.Run)
		switch {
		case run == "":
			errs = append(errs, fmt.Errorf("%s: run is required", where))
		case makeCommandSet[run]:
			// The kit contract: hooks only call Make targets. There is no
			// path to resolve and nothing is executed in Phase 1.
		default:
			scriptPath, err := safeJoin(root, run)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: run %q is unsafe: %v", where, run, err))
			} else if _, statErr := os.Stat(scriptPath); statErr != nil {
				errs = append(errs, fmt.Errorf("%s: run %q is neither a Make target command (%s) nor an existing script inside the kit", where, run, strings.Join(MakeCommands, ", ")))
			}
		}
		if hook.Blocking == nil {
			errs = append(errs, fmt.Errorf("%s: blocking is required (true or false)", where))
		}
	}
	return errs
}

// sortedKeys returns the sorted keys of a string-keyed map so that reported
// errors are deterministic.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
