// Package terminalui renders the kit's interactive prompts on top of
// huh v2: the orchestra menu, the install/uninstall target choices,
// the agent multiselect, the searchable model select, the starter-
// skills multiselect, and the apply and update confirms.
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

var ErrCancelled = errors.New("cancelled")

const (
	MenuInstall   = "install"
	MenuModels    = "models"
	MenuUninstall = "uninstall"
	MenuUpdate    = "update"
	MenuEvaluate  = "evaluate"
	MenuExit      = "exit"
)

const (
	EnvOpenCode = "opencode"
	EnvClaude   = "claude"
)

const (
	TargetOpenCode = "opencode"
	TargetClaude   = "claude"
	TargetCLI      = "cli"
)

type UI struct {
	In io.Reader

	Out io.Writer

	run func(*huh.Form) error
}

func New() *UI {
	return &UI{In: os.Stdin, Out: os.Stdout}
}

func (u *UI) Print(text string) {
	fmt.Fprint(u.Out, text)
}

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
		{Label: "evaluate — estimate agent costs from local transcripts", Value: MenuEvaluate},
		{Label: "exit", Value: MenuExit},
	}
}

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

func (u *UI) SelectPeriod() (int, error) {
	days := 7
	err := u.runForm(huh.NewSelect[int]().
		Title("Costs for which period?").
		Options(
			huh.NewOption("last 7 days", 7),
			huh.NewOption("today (UTC)", 1),
			huh.NewOption("last 30 days", 30),
			huh.NewOption("everything", 0),
		).
		Value(&days).
		Height(10))
	return days, err
}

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

type ModelChoice struct {
	ID string

	Label string
}

type optionPair struct {
	Label string
	Value string
}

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

// Toggle is one selectable row of the skills prompt: the label shown
// and the value submitted when the row is on — a starter skill id for
// an individual skill, or one atomic group's key when a caller folds
// a whole group into a single row. This package stays generic over
// strings: which ids exist, how rows are labeled, and what a group's
// key expands to belong to the caller.
type Toggle struct {
	Label string

	Value string
}

func toggleOptions(toggles []Toggle) []optionPair {
	out := make([]optionPair, 0, len(toggles))
	for _, t := range toggles {
		out = append(out, optionPair{Label: t.Label, Value: t.Value})
	}
	return out
}

func (u *UI) SelectSkills(requiredLine string, toggles []Toggle, current []string) ([]string, error) {
	u.Print(requiredLine)
	chosen := append([]string(nil), current...)
	if len(toggles) == 0 {
		return chosen, nil
	}
	pairs := toggleOptions(toggles)
	options := make([]huh.Option[string], 0, len(pairs))
	for _, p := range pairs {
		options = append(options, huh.NewOption(p.Label, p.Value))
	}
	err := u.runForm(huh.NewMultiSelect[string]().
		Title("Optional starter skills — space to toggle, / to search").
		Options(options...).
		Value(&chosen).
		Height(20).
		Filterable(true))
	return chosen, err
}

func (u *UI) ConfirmApply() (bool, error) {
	apply := false
	err := u.runForm(huh.NewConfirm().
		Title("Apply these changes?").
		Affirmative("Apply").
		Negative("Cancel").
		Value(&apply))
	return apply, err
}

func (u *UI) ConfirmUpdate() (bool, error) {
	confirm := false
	err := u.runForm(huh.NewConfirm().
		Title("Check for and install the latest orchestra release?").
		Affirmative("Update").
		Negative("Cancel").
		Value(&confirm))
	return confirm, err
}
