package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"agentkit/internal/install"
	"agentkit/internal/opencodeinstall"
	"agentkit/internal/orchestraupdate"
	"agentkit/internal/skillselection"
	"agentkit/internal/terminalui"
)

func runInteractive(args []string) int {
	fs := flag.NewFlagSet("interactive", flag.ExitOnError)

	_ = fs.Parse(args)
	if fs.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "orchestra interactive: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if !stdinIsTTY() || !stdoutIsTTY() {
		fmt.Fprint(os.Stderr, "orchestra: the interactive menu requires an interactive terminal (stdin/stdout is not a TTY); use orchestra --help to see the non-interactive command forms\n")
		return 1
	}
	ui := terminalui.New()
	for {
		choice, err := ui.SelectMenu()
		if err != nil {
			return menuAbort(err)
		}
		var code int
		switch choice {
		case terminalui.MenuInstall:
			code = interactiveInstall(ui)
		case terminalui.MenuModels:
			code = interactiveModels(ui)
		case terminalui.MenuUninstall:
			code = interactiveUninstall(ui)
		case terminalui.MenuUpdate:
			code = interactiveUpdate(ui)
		case terminalui.MenuEvaluate:
			code = interactiveEvaluate(ui)
		case terminalui.MenuExit, "":
			return 0
		default:
			fmt.Fprintf(os.Stderr, "orchestra interactive: unknown menu choice %q\n", choice)
			return 1
		}
		if code != 0 {
			return code
		}
	}
}

const cancelledLine = "cancelled: this operation was not applied and wrote nothing; operations already completed earlier in this session keep their changes"

func menuAbort(err error) int {
	if errors.Is(err, terminalui.ErrCancelled) {
		fmt.Println(cancelledLine)
		return 0
	}
	fmt.Fprintf(os.Stderr, "orchestra interactive: %v\n", err)
	return 1
}

type applyConfirm func() (bool, error)

func uiConfirm(ui *terminalui.UI) applyConfirm {
	return func() (bool, error) { return ui.ConfirmApply() }
}

// planConfirmApply is the flow skeleton every writing operation
// crosses: the dry-run pass prints the backend's REAL plan and writes
// nothing, the confirm seam asks, and only an accepted confirm runs
// the pass for real. A declined or aborted confirm ends the flow with
// zero writes from this operation; a failed preview returns its code
// before the user is asked anything.
func planConfirmApply(confirm applyConfirm, pass func(dryRun bool) int) int {
	if code := pass(true); code != 0 {
		return code
	}
	apply, err := confirm()
	if err != nil {
		return menuAbort(err)
	}
	if !apply {
		fmt.Println(cancelledLine)
		return 0
	}
	return pass(false)
}

func opencodeModelsFlow(confirm applyConfirm, models map[string]string, core func(dryRun bool, models map[string]string) int) int {
	return planConfirmApply(confirm, func(dryRun bool) int {
		return core(dryRun, models)
	})
}

type confirmUI interface {
	Print(text string)
	ConfirmApply() (bool, error)
}

// huhUninstallConfirm adapts the huh apply confirm to the uninstall
// seam: the plan's summary prints first (without its CLI "type yes"
// tail — the huh form asks its own question), then Apply or Cancel.
func huhUninstallConfirm(ui confirmUI) uninstallConfirm {
	return func(prompt string) (bool, error) {
		if body := strings.TrimSuffix(prompt, "Type yes to continue: "); body != "" {
			ui.Print(body)
		}
		return ui.ConfirmApply()
	}
}

func interactiveInstall(ui *terminalui.UI) int {
	env, err := ui.SelectInstallEnv()
	if err != nil {
		return menuAbort(err)
	}
	switch env {
	case terminalui.EnvOpenCode:
		return interactiveInstallOpencode(ui)
	case terminalui.EnvClaude:
		return interactiveInstallClaude(ui)
	}
	fmt.Fprintf(os.Stderr, "orchestra interactive: unknown install target %q\n", env)
	return 1
}

// interactiveInstallClaude runs the Claude Code install through the
// menu's ask->plan->confirm->apply ordering: the skills prompt asks the
// starter-skill selection once — the mandatory context-task printed as
// required, the saved selection prepopulating the rows — then the
// shared core's dry-run pass prints the backend's real plan and writes
// nothing, the huh confirm asks, and only an accepted confirm runs the
// install for real with the SAME selection. The flow stays model-free
// by design (every generated agent carries "model: inherit"), and the
// standalone "orchestra install claude --global" command is always
// non-interactive: its --skills flag, when given, parses the selection
// outright, and without it the saved selection or the legacy default
// applies — the guided menu is the only interactive skills surface.
func interactiveInstallClaude(ui *terminalui.UI) int {
	kitRoot, globalRoot, code := claudeSetup("")
	if code != 0 {
		return code
	}
	sel, err := selectStarterSkills(ui, kitRoot, globalRoot, skillselection.HarnessClaude)
	if err != nil {
		return menuAbort(err)
	}
	projectDir, _ := os.Getwd()
	runner := &installRunner{
		installer: install.ClaudeInstaller{},
		stdout:    os.Stdout,
		stderr:    os.Stderr,
	}
	return runner.confirmApply(uiConfirm(ui), install.Request{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		ProjectDir: projectDir,
		Skills:     sel,
	})
}

func interactiveInstallOpencode(ui *terminalui.UI) int {
	kitRoot, globalRoot, code := opencodeSetup("install", "")
	if code != 0 {
		return code
	}
	inspected, err := opencodeinstall.InspectInstalledModels(globalRoot)
	if err != nil {
		printOpencodeError(err)
		return 1
	}
	models, err := selectInstallModels(ui, inspected.Missing, inspected.Preserved)
	if err != nil {
		return menuAbort(err)
	}
	sel, err := selectStarterSkills(ui, kitRoot, globalRoot, skillselection.HarnessOpencode)
	if err != nil {
		return menuAbort(err)
	}
	ui.Print(modelsReview(opencodeinstall.FixedRoleIDs(), inspected.Preserved, models))
	projectDir, _ := os.Getwd()
	runner := &installRunner{
		installer: install.OpenCodeInstaller{Models: models},
		stdout:    os.Stdout,
		stderr:    os.Stderr,
	}
	return runner.confirmApply(uiConfirm(ui), install.Request{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		ProjectDir: projectDir,
		Skills:     sel,
	})
}

func interactiveModels(ui *terminalui.UI) int {
	kitRoot, globalRoot, code := opencodeSetup("models", "")
	if code != 0 {
		return code
	}
	inspected, err := opencodeinstall.InspectInstalledModels(globalRoot)
	if err != nil {
		printOpencodeError(err)
		return 1
	}
	models, err := selectModelChanges(ui, opencodeinstall.FixedRoleIDs(), inspected.Preserved)
	if err != nil {
		return menuAbort(err)
	}
	ui.Print(modelsReview(opencodeinstall.FixedRoleIDs(), inspected.Preserved, models))
	return opencodeModelsFlow(uiConfirm(ui), models, func(dryRun bool, m map[string]string) int {
		return modelsOpencodeCore(kitRoot, globalRoot, dryRun, m)
	})
}

func interactiveUninstall(ui *terminalui.UI) int {
	target, err := ui.SelectUninstallTarget()
	if err != nil {
		return menuAbort(err)
	}
	switch target {
	case terminalui.TargetOpenCode:
		return uninstallHarness("opencode", false, huhUninstallConfirm(ui))
	case terminalui.TargetClaude:
		return uninstallHarness("claude", false, huhUninstallConfirm(ui))
	case terminalui.TargetCLI:
		return uninstallCLI(false, huhUninstallConfirm(ui))
	}
	fmt.Fprintf(os.Stderr, "orchestra interactive: unknown uninstall target %q\n", target)
	return 1
}

// updateConfirm is the interactive update flow's ask seam; the real
// flow binds the menu UI's ConfirmUpdate, and tests replay an answer.
type updateConfirm func() (bool, error)

// updateRun runs the updater core; the real flow binds
// orchestraupdate.Run, and tests substitute a fake so no flow test
// touches HOME state or the network.
type updateRun func(orchestraupdate.Options) (*orchestraupdate.Result, error)

func interactiveUpdate(ui *terminalui.UI) int {
	home, err := os.UserHomeDir()
	if err != nil {
		ui.Print(fmt.Sprintf("orchestra update: the home directory cannot be determined: %v\n", err))
		return 1
	}
	return interactiveUpdateFlow(ui.Out, ui.ConfirmUpdate, home, func(opts orchestraupdate.Options) (*orchestraupdate.Result, error) {
		return orchestraupdate.Run(opts)
	})
}

// updatePhaseLabel maps an updater phase to the line the update flow
// renders. PhaseChecking is the flow's own initial label — Run never
// signals it — and an unknown phase renders nothing.
func updatePhaseLabel(p orchestraupdate.Phase) string {
	switch p {
	case orchestraupdate.PhaseChecking:
		return "Checking for updates…"
	case orchestraupdate.PhaseDownloading:
		return "Downloading bundle…"
	case orchestraupdate.PhaseInstalling:
		return "Installing update…"
	}
	return ""
}

// interactiveUpdateFlow runs the menu's update. The spinner renders
// the phases — no technical log lines, no CLI printer — over the same
// injected writer the result and the cancellation line print to, and
// it is stopped with its line cleared BEFORE the short friendly result
// or error prints, so the output never interleaves and no orphan
// goroutine outlives either path. On failure the menu states the
// friendly outcome and names exactly one technical escape hatch,
// `orchestra update --verbose` — the menu's only mention of the
// verbose command.
func interactiveUpdateFlow(out io.Writer, confirm updateConfirm, home string, run updateRun) int {
	apply, err := confirm()
	if err != nil {
		return menuAbort(err)
	}
	if !apply {
		fmt.Fprintf(out, "%s\n", cancelledLine)
		return 0
	}
	spinner := terminalui.NewSpinner(out)
	spinner.Start(updatePhaseLabel(orchestraupdate.PhaseChecking))
	defer spinner.Stop()
	res, err := run(orchestraupdate.Options{
		Home: home,
		Path: os.Getenv("PATH"),
		OnPhase: func(p orchestraupdate.Phase) {
			if label := updatePhaseLabel(p); label != "" {
				spinner.SetLabel(label)
			}
		},
	})
	spinner.Stop()
	if err != nil {
		fmt.Fprint(out, updateUIErrorText(err))
		return 1
	}
	fmt.Fprint(out, updateQuietText(res))
	return 0
}

// updateUIErrorText renders an update failure for the interactive
// menu — deliberately NOT the CLI's renderer. The enumerated
// kit-validation problems, the specific refusal reasons, and the raw
// failure message are technical detail the menu never dumps; the menu
// states the friendly outcome and points at
// `orchestra update --verbose` for the diagnosis. Every claim is one
// the updater core guarantees on that path: a refusal happens before
// any write, an invalid kit fails inside the staging area so nothing
// was installed, and no failure path ever deletes a prior version —
// so whatever release is already on disk stays there.
func updateUIErrorText(err error) string {
	var refused *orchestraupdate.RefusedError
	if errors.As(err, &refused) {
		return "orchestra update: the update was refused as a safety check — your current installation was left unchanged.\n" +
			"the usual causes are an existing orchestra command, the ~/.local/bin/orchestra link, or your PATH setup — review your installation.\n" +
			"for the specific refusal reasons, run: orchestra update --verbose\n"
	}
	var invalid *orchestraupdate.KitInvalidError
	if errors.As(err, &invalid) {
		return "orchestra update: the downloaded bundle failed the kit checks, so nothing was installed.\n" +
			"try again in a moment — if it keeps failing, run: orchestra update --verbose\n"
	}
	return "orchestra update: the update did not complete, and this updater never deletes a prior version, so a version you already had is still on disk.\n" +
		"for the full details, run: orchestra update --verbose\n"
}

// selectInstallModels is the interactive install collector: it asks
// which NEW agents to create — every one of them needs an explicit
// model, an install never guesses — then asks each chosen agent's
// model. An empty selection is a cancellation; a partial one fails
// closed naming the unchosen agents instead of letting the run hit the
// installer's missing-model refusal later. Existing agents are not
// offered: their files keep their own models, the one field an
// install preserves.
func selectInstallModels(ui *terminalui.UI, ids []string, current map[string]string) (map[string]string, error) {
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	chosen, err := ui.SelectAgents("Which new agents do you want to create? (every new agent needs an explicit model)", ids)
	if err != nil {
		return nil, err
	}
	if len(chosen) == 0 {
		return nil, terminalui.ErrCancelled
	}
	if skipped := unchosen(ids, chosen); len(skipped) > 0 {
		return nil, fmt.Errorf("agent%s %s %s an explicit model — select every new agent, or cancel with ctrl-c; nothing was written", plural(len(skipped)), strings.Join(skipped, ", "), verbPlural(len(skipped)))
	}
	choices, err := listedModelChoices()
	if err != nil {
		return nil, err
	}
	models := map[string]string{}
	for _, id := range chosen {
		model, err := ui.SelectModel(id, "", choices)
		if err != nil {
			return nil, err
		}
		models[id] = model
	}
	return models, nil
}

func selectModelChanges(ui *terminalui.UI, ids []string, current map[string]string) (map[string]string, error) {
	for _, id := range ids {
		if current[id] == "" {
			return nil, fmt.Errorf("agent %s has no installed model to keep — the models flow needs all eight agents installed; run an install first", id)
		}
	}
	chosen, err := ui.SelectAgents("Which agents' models change? (unchanged agents keep their current models)", ids)
	if err != nil {
		return nil, err
	}
	if len(chosen) == 0 {
		return nil, terminalui.ErrCancelled
	}
	choices, err := listedModelChoices()
	if err != nil {
		return nil, err
	}
	chosenModels := map[string]string{}
	for _, id := range chosen {
		model, err := ui.SelectModel(id, current[id], choices)
		if err != nil {
			return nil, err
		}
		chosenModels[id] = model
	}
	return mergeKeptModels(ids, chosen, current, chosenModels)
}

func selectStarterSkills(ui *terminalui.UI, kitRoot, globalRoot, harness string) (*skillselection.Selection, error) {
	catalog, err := skillselection.LoadCatalog(kitRoot)
	if err != nil {
		return nil, err
	}
	saved, err := skillselection.LoadSelection(globalRoot, harness)
	if err != nil {
		return nil, err
	}
	toggles := catalog.Toggles()
	rows := make([]terminalui.Toggle, 0, len(toggles))
	for _, t := range toggles {
		rows = append(rows, terminalui.Toggle{Label: t.Label, Value: t.Value})
	}
	current := []string{}
	if saved != nil {
		current = selectedToggleValues(toggles, *saved)
	} else {
		ui.Print("no saved starter-skill selection: nothing is preselected — any starter skill already on disk is kept but not enabled until you select it\n")
	}
	required := catalog.MandatoryEntry()
	chosen, err := ui.SelectSkills(fmt.Sprintf("Required (always installed): %s — %s\n", required.ID, required.Description), rows, current)
	if err != nil {
		return nil, err
	}
	sel, err := skillselection.ResolveToggles(chosen)
	if err != nil {
		return nil, err
	}
	return &sel, nil
}

func selectedToggleValues(toggles []skillselection.Toggle, saved skillselection.Selection) []string {
	var values []string
	for _, t := range toggles {
		on := true
		for _, id := range t.IDs {
			if !saved.Has(id) {
				on = false
				break
			}
		}
		if on {
			values = append(values, t.Value)
		}
	}
	return values
}

// listedModelChoices runs the documented `opencode models` listing and
// maps it to the UI's choice shape. A failing listing is the caller's
// error: the flows fail closed rather than letting the user guess
// model IDs.
func listedModelChoices() ([]terminalui.ModelChoice, error) {
	listed, err := opencodeinstall.ListModels()
	if err != nil {
		return nil, err
	}
	choices := make([]terminalui.ModelChoice, 0, len(listed))
	for _, m := range listed {
		choices = append(choices, terminalui.ModelChoice{ID: m.ID, Label: m.ID})
	}
	return choices, nil
}

func mergeKeptModels(ids, chosen []string, current map[string]string, chosenModels map[string]string) (map[string]string, error) {
	models := map[string]string{}
	for _, id := range ids {
		if model, ok := chosenModels[id]; ok {
			models[id] = model
			continue
		}
		kept, ok := current[id]
		if !ok || kept == "" {
			return nil, fmt.Errorf("agent %s was not chosen and has no current model to keep — choose it to set a model, or install it first", id)
		}
		models[id] = kept
	}
	return models, nil
}

// modelsReview renders the plain review lines a resolved Models map
// means: every agent either keeps the model in its own file or takes
// the newly chosen one. The caller prints this before the apply
// confirm; it is pure, and the tests assert its content directly.
func modelsReview(ids []string, current, models map[string]string) string {
	var b strings.Builder
	for _, id := range ids {
		cur, installed := current[id]
		switch {
		case !installed:
			fmt.Fprintf(&b, "agent %s: new — model %s\n", id, models[id])
		case models[id] == "" || models[id] == cur:
			fmt.Fprintf(&b, "agent %s: keeps the model in its own file (%s)\n", id, cur)
		default:
			fmt.Fprintf(&b, "agent %s: %s -> %s\n", id, cur, models[id])
		}
	}
	return b.String()
}

func unchosen(ids, chosen []string) []string {
	picked := make(map[string]bool, len(chosen))
	for _, id := range chosen {
		picked[id] = true
	}
	var skipped []string
	for _, id := range ids {
		if !picked[id] {
			skipped = append(skipped, id)
		}
	}
	return skipped
}

func verbPlural(n int) string {
	if n == 1 {
		return "needs"
	}
	return "need"
}
