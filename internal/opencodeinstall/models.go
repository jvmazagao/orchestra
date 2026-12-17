package opencodeinstall

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Model ID rules for generated agent frontmatter.
//
// Every agent gets an explicit `model: provider/model[#variant]` choice;
// per the official docs the provider ends at the FIRST slash, so the
// model part may itself contain further slashes (subpaths). There is no
// default and no inherited model: an install without a complete, valid
// choice for every fixed agent is refused before anything is written.
const (
	// modelIDMaxLen bounds accepted model IDs.
	modelIDMaxLen = 128
	// modelIDCharset is the closed character set for the provider and
	// model parts (and the #variant suffix).
	modelIDCharset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-"
)

// ValidateModelID checks one OpenCode model ID of the form
// provider/model[#variant]: non-empty; a non-empty provider separated by
// the FIRST slash from a non-empty model part, which is drawn from the
// closed character set plus internal / separators (model subpaths, per
// the official docs); an optional single non-empty #variant drawn from
// the closed character set; no whitespace, no placeholder markers, and a
// sane length. It is a syntax check only — agent-kit never verifies a
// model against the installed harness, and it deliberately cannot list
// a harness's available models.
func ValidateModelID(id string) error {
	model := strings.TrimSpace(id)
	if model == "" {
		return errors.New("model ID is empty")
	}
	upper := strings.ToUpper(model)
	if strings.Contains(upper, "PLACEHOLDER") || strings.HasPrefix(upper, "REPLACE_WITH") {
		return errors.New("model ID is a placeholder; enter a real model ID from the installed OpenCode")
	}
	if len(model) > modelIDMaxLen {
		return fmt.Errorf("model ID is longer than %d characters", modelIDMaxLen)
	}
	if strings.ContainsAny(model, " \t\r\n") {
		return errors.New("model ID contains whitespace")
	}
	body := model
	variant := ""
	if i := strings.Index(model, "#"); i >= 0 {
		variant = model[i+1:]
		if variant == "" {
			return errors.New("model variant after # is empty")
		}
		if strings.Contains(variant, "#") {
			return errors.New("model ID has more than one #variant")
		}
		body = model[:i]
	}
	slash := strings.Index(body, "/")
	if slash < 0 {
		return errors.New(`model ID must have the form provider/model[#variant], e.g. anthropic/claude-sonnet-4-5`)
	}
	provider, modelPart := body[:slash], body[slash+1:]
	if provider == "" || modelPart == "" {
		return errors.New("model ID must have a non-empty provider and a non-empty model")
	}
	// checkChars rejects any rune outside the closed character set,
	// except the separators listed in extra: the model part may contain
	// further slashes (subpaths, per the official docs), which are
	// separators, not content.
	checkChars := func(part, where, extra string) error {
		for _, r := range part {
			if !strings.ContainsRune(modelIDCharset, r) && !strings.ContainsRune(extra, r) {
				return fmt.Errorf("model ID contains an invalid character %q in the %s", string(r), where)
			}
		}
		return nil
	}
	if err := checkChars(provider, "provider", ""); err != nil {
		return err
	}
	if err := checkChars(modelPart, "model", "/"); err != nil {
		return err
	}
	if variant != "" {
		if err := checkChars(variant, "#variant", ""); err != nil {
			return err
		}
	}
	return nil
}

// FixedRoleIDs returns the fixed role IDs in install order. The CLI uses
// it to prompt a model choice for every agent before anything is written.
func FixedRoleIDs() []string {
	ids := make([]string, 0, len(fixedRoles))
	for _, spec := range fixedRoles {
		ids = append(ids, spec.id)
	}
	return ids
}

// validateModelChoices enforces the all-choices rule: every fixed agent
// needs its own valid model ID. Missing, empty, placeholder, or
// malformed choices are collected as refusal reasons.
func validateModelChoices(models map[string]string) []string {
	var reasons []string
	for _, spec := range fixedRoles {
		model, ok := models[spec.id]
		if !ok || model == "" {
			reasons = append(reasons, fmt.Sprintf("agent %s: a model choice is required (no default or inherited model is written)", spec.id))
			continue
		}
		if err := ValidateModelID(model); err != nil {
			reasons = append(reasons, fmt.Sprintf("agent %s: invalid model choice: %v", spec.id, err))
		}
	}
	return reasons
}

// listedModelPattern matches one ENTIRE line of `opencode models` output:
// provider/model[/subpath][#variant]. It is anchored (^...$) and the
// parser only ever tests whole, trimmed lines against it, so a fragment
// of a larger token — a URL, a numbered row, a column layout — can
// never be offered as a model. Every accepted line is re-validated by
// ValidateModelID as well.
var listedModelPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]+)*(?:#[A-Za-z0-9._-]+)?$`)

// ListedModel is one model ID extracted from `opencode models`.
type ListedModel struct {
	ID string
}

// ListModels runs the documented `opencode models` command and cautiously
// extracts every recognizable model ID from its output. It never passes
// undocumented flags (there is no documented --json), and it never
// quotes command output into errors. A missing binary, a failing
// command, a hung command (bounded to 30 seconds), or output without a
// single recognizable model ID is an error: callers fail closed rather
// than letting the user guess model IDs.
func ListModels() ([]ListedModel, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "opencode", "models")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, errors.New("running `opencode models` failed; refusing to continue without a verified model list — check that opencode is installed and on PATH")
	}
	models := extractModelIDs(stdout.String())
	if len(models) == 0 {
		return nil, errors.New("`opencode models` produced no recognizable model IDs (provider/model[#variant]); refusing to guess — run it yourself and verify the output")
	}
	return models, nil
}

// extractModelIDs scans listing text one line at a time and accepts only
// lines that are exactly one well-formed model ID — whole lines only, so
// URLs and rows carrying extra text are never offered. First-seen order
// is kept and duplicates are dropped.
func extractModelIDs(text string) []ListedModel {
	seen := map[string]bool{}
	var models []ListedModel
	for _, line := range strings.Split(text, "\n") {
		token := strings.TrimSpace(line)
		if token == "" {
			continue
		}
		if !listedModelPattern.MatchString(token) {
			continue
		}
		if seen[token] {
			continue
		}
		if err := ValidateModelID(token); err != nil {
			continue
		}
		seen[token] = true
		models = append(models, ListedModel{ID: token})
	}
	return models
}
