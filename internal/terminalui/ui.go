// Package terminalui renders the kit's interactive prompts on top of
// huh v2: the orchestra menu, the install/uninstall target choices,
// the agent multiselect, the searchable model select, and the apply
// and update confirms.
//
// The package is a thin, honest wrapper. Every prompt renders through
// injected io seams (os.Stdin and os.Stdout by default) so the CLI
// layer and tests control the terminal; every prompt returns
// (choice, error); and every user abort — huh's ErrUserAborted, a
// ctrl-c at any prompt — maps to this package's ErrCancelled, the one
// signal the CLI turns into a clean exit-0 "cancelled" with nothing
// written.
//
// One deliberate refusal: this package never silently enables huh's
// accessible (non-TUI) mode. A terminal reporting TERM=dumb gets an
// explicit error before any form runs, telling the user to use the
// non-interactive command forms instead — a fail-closed choice over
// half-working rendering. Callers gate prompts on a real TTY
// themselves, the same os.ModeCharDevice check the CLI already uses.
package terminalui

import (
	"errors"
	"fmt"
	"io"
	"os"

	"charm.land/huh/v2"
)

// ErrCancelled reports the user aborted the interactive flow — a
// ctrl-c or escape at any prompt — before anything was submitted.
// The CLI maps it to a clean cancellation: exit 0, nothing written.
var ErrCancelled = errors.New("cancelled")

// Menu choices.
const (
	MenuInstall   = "install"
	MenuModels    = "models"
	MenuUninstall = "uninstall"
	MenuUpdate    = "update"
	MenuExit      = "exit"
)

// Install environments.
const (
	EnvOpenCode = "opencode"
	EnvClaude   = "claude"
)

// Uninstall targets.
const (
	TargetOpenCode = "opencode"
	TargetClaude   = "claude"
	TargetCLI      = "cli"
)

// UI carries the I/O seams every prompt renders through.
type UI struct {
	// In is where the prompts read key input.
	In io.Reader
	// Out is where the prompts render.
	Out io.Writer
	// run executes one constructed form. Production leaves it nil and
	// runForm uses the form's real Run; same-package tests inject a
	// fake so no test ever drives a real TUI loop. It is per-UI state,
	// never a package global, and deliberately unexported.
	run func(*huh.Form) error
}

// New builds a UI over the process's real terminal.
func New() *UI {
	return &UI{In: os.Stdin, Out: os.Stdout}
}

// Print writes plain text to the UI output — the review lines the
// caller renders before an apply or update confirm.
func (u *UI) Print(text string) {
	fmt.Fprint(u.Out, text)
}

// runForm runs one huh form group. TERM=dumb is refused explicitly
// before anything renders — accessible mode is never implicitly
// enabled, and the refusal always fires before the runner seam is
// reached. The constructed form executes through that seam — the
// form's real Run in production, the injected fake in tests — and
// huh's user-aborted error maps to ErrCancelled.
func (u *UI) runForm(fields ...huh.Field) error {
	if os.Getenv("TERM") == "dumb" {
		return errors.New("the terminal reports TERM=dumb, so the interactive prompts refuse to run rather than render half-working output; use the non-interactive command forms instead (orchestra install, orchestra models, orchestra uninstall, orchestra update)")
	}
	form := huh.NewForm(huh.NewGroup(fields...)).WithInput(u.In).WithOutput(u.Out)
	run := u.run
	if run == nil {
		run = func(form *huh.Form) error { return form.Run() }
	}
	if err := run(form); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return ErrCancelled
		}
		return fmt.Errorf("the interactive prompt failed: %w", err)
	}
	return nil
}

// menuOptions lists the top-level menu's choices in display order —
// every flow with an interactive form, then exit. It is pure so the
// menu's first-option contract is pinnable without running a real
// form: the first entry is the choice a bare submit highlights.
func menuOptions() []optionPair {
	return []optionPair{
		{Label: "install — install or repair the kit's agents for a harness", Value: MenuInstall},
		{Label: "models — choose the OpenCode agents' models", Value: MenuModels},
		{Label: "uninstall — move a harness's kit agents into a backup", Value: MenuUninstall},
		{Label: "update — update the orchestra command from the network", Value: MenuUpdate},
		{Label: "exit", Value: MenuExit},
	}
}

// SelectMenu asks the top-level question. The menu carries exactly
// the flows with an interactive form — validate and plugin have
// none, and their non-interactive commands are the documented way to
// run them.
func (u *UI) SelectMenu() (string, error) {
	choice := ""
	pairs := menuOptions()
	options := make([]huh.Option[string], 0, len(pairs))
	for _, p := range pairs {
		options = append(options, huh.NewOption(p.Label, p.Value))
	}
	err := u.runForm(huh.NewSelect[string]().
		Title("What do you want to do?").
		Options(options...).
		Value(&choice).
		Height(10))
	return choice, err
}

// SelectInstallEnv asks which harness an install targets.
func (u *UI) SelectInstallEnv() (string, error) {
	env := ""
	err := u.runForm(huh.NewSelect[string]().
		Title("Install for which harness?").
		Options(
			huh.NewOption("OpenCode — global configuration (~/.config/opencode)", EnvOpenCode),
			huh.NewOption("Claude Code — user-level configuration (~/.claude)", EnvClaude),
		).
		Value(&env).
		Height(10))
	return env, err
}

// SelectUninstallTarget asks what an uninstall removes.
func (u *UI) SelectUninstallTarget() (string, error) {
	target := ""
	err := u.runForm(huh.NewSelect[string]().
		Title("Uninstall what?").
		Options(
			huh.NewOption("OpenCode — the kit's agents under ~/.config/opencode, moved into a backup", TargetOpenCode),
			huh.NewOption("Claude Code — the kit's agents under ~/.claude, moved into a backup", TargetClaude),
			huh.NewOption("the orchestra command link only (~/.local/bin/orchestra; managed bundles are kept)", TargetCLI),
		).
		Value(&target).
		Height(10))
	return target, err
}

// SelectAgents asks which agent IDs to act on. Nothing is
// preselected; the returned IDs preserve the caller's order. The
// caller decides what an empty selection means — for an install it
// asks again or treats it as a refusal, never as "all".
func (u *UI) SelectAgents(title string, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	chosen := []string{}
	options := make([]huh.Option[string], 0, len(ids))
	for _, id := range ids {
		options = append(options, huh.NewOption(id, id))
	}
	err := u.runForm(huh.NewMultiSelect[string]().
		Title(title).
		Options(options...).
		Value(&chosen).
		Height(10).
		Filterable(true))
	return chosen, err
}

// ModelChoice is one listed model the catalog offers.
type ModelChoice struct {
	// ID is the model identifier submitted.
	ID string
	// Label is the line the select shows.
	Label string
}

// optionPair is one rendered choice: the label shown and the value
// submitted.
type optionPair struct {
	Label string
	Value string
}

// modelOptions builds one model select's option list: the explicit
// keep-current choice first when the agent already carries a model,
// then every listed model in catalog order. The keep option's value
// IS the current model, so a submitted "keep" needs no second
// translation; a catalog entry equal to the current model simply
// appears twice with the same value, which is harmless.
func modelOptions(agentID, currentModel string, models []ModelChoice) []optionPair {
	var out []optionPair
	if currentModel != "" {
		out = append(out, optionPair{
			Label: fmt.Sprintf("keep %s's current model (%s)", agentID, currentModel),
			Value: currentModel,
		})
	}
	for _, m := range models {
		out = append(out, optionPair{Label: m.Label, Value: m.ID})
	}
	return out
}

// SelectModel asks for one agent's model. The select carries huh's
// built-in "/" filtering for long catalogs; an empty option list
// fails loudly rather than rendering a prompt with nothing to pick.
func (u *UI) SelectModel(agentID, currentModel string, models []ModelChoice) (string, error) {
	pairs := modelOptions(agentID, currentModel, models)
	if len(pairs) == 0 {
		return "", fmt.Errorf("no model choice exists for %s — the catalog is empty and no current model is installed", agentID)
	}
	choice := ""
	options := make([]huh.Option[string], 0, len(pairs))
	for _, p := range pairs {
		options = append(options, huh.NewOption(p.Label, p.Value))
	}
	err := u.runForm(huh.NewSelect[string]().
		Title(fmt.Sprintf("Model for %s — press / to search the list", agentID)).
		Options(options...).
		Value(&choice).
		Height(10))
	return choice, err
}

// ConfirmApply asks the final question after the caller has printed
// the review lines: apply exactly what was reviewed, or cancel.
func (u *UI) ConfirmApply() (bool, error) {
	apply := false
	err := u.runForm(huh.NewConfirm().
		Title("Apply these changes?").
		Affirmative("Apply").
		Negative("Cancel").
		Value(&apply))
	return apply, err
}

// ConfirmUpdate asks the one network question after the caller has
// printed the update summary.
func (u *UI) ConfirmUpdate() (bool, error) {
	confirm := false
	err := u.runForm(huh.NewConfirm().
		Title("Check for and install the latest orchestra release?").
		Affirmative("Update").
		Negative("Cancel").
		Value(&confirm))
	return confirm, err
}
