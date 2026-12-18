package main

// The interactive menu: "orchestra interactive" drives the same Go
// handlers the direct commands run — install, models, uninstall, and
// update — through huh prompts on a real terminal. No subprocess is
// ever spawned for a flow, and no flow gains new write powers: every
// handler is the shared core its CLI command already runs, so the
// menu's behavior and the command's behavior cannot drift.
//
// A user abort at ANY prompt — a ctrl-c or escape — surfaces as
// terminalui.ErrCancelled and ends the CURRENT operation cleanly:
// exit 0 with a cancellation line that stops that operation before
// any of ITS writes. It makes no blanket claim about the session:
// operations already completed earlier in the menu keep their
// changes. Declining the final Apply confirm is the same clean exit.
// Exit codes: 0 completed, cancelled, or exited; 1 any operational
// failure; 2 usage error.

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"agentkit/internal/opencodeinstall"
	"agentkit/internal/terminalui"
)

// runInteractive handles the interactive menu in BOTH its forms: the
// explicit "orchestra interactive" alias and the bare "orchestra"
// invocation, which main normalizes to this same call. The prompts run
// only on a real terminal — the same os.ModeCharDevice check the CLI's
// confirm uses — and a TERM=dumb terminal is refused explicitly
// before any form renders (terminalui never silently enables huh's
// accessible mode).
func runInteractive(args []string) int {
	fs := flag.NewFlagSet("interactive", flag.ExitOnError)
	// ExitOnError exits the process on a parse error, so Parse never
	// returns a non-nil error here.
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

// cancelledLine is what a declined or aborted flow prints: THIS
// operation stops before any of its writes. It deliberately makes no
// claim about the whole session — operations already completed
// earlier in the menu keep their changes.
const cancelledLine = "cancelled: this operation was not applied and wrote nothing; operations already completed earlier in this session keep their changes"

// menuAbort maps one prompt error to the session's exit code: a user
// cancellation ends the current operation cleanly — it stops before
// any of ITS writes, while operations already completed earlier in
// the session keep theirs — and anything else is an operational
// failure.
func menuAbort(err error) int {
	if errors.Is(err, terminalui.ErrCancelled) {
		fmt.Println(cancelledLine)
		return 0
	}
	fmt.Fprintf(os.Stderr, "orchestra interactive: %v\n", err)
	return 1
}

// applyConfirm is the final gate of an interactive flow: it asks the
// user to apply the plan the flow just printed. (false, nil) is a
// decline; an error may be terminalui.ErrCancelled (a clean abort) or
// an operational failure. It is a seam so the flows' plan->confirm->
// apply ordering — and the zero-writes-on-cancel contract — are
// pinnable without a terminal.
type applyConfirm func() (bool, error)

// uiConfirm adapts the huh apply confirm to the flow seam.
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

// opencodeModelsFlow binds one ALREADY-collected models map to one
// OpenCode core (install or models) and runs it through the
// plan->confirm->apply skeleton: the preview pass and the real pass
// receive the SAME map — the user is never asked to select anything
// twice — and the backend re-derives and re-checks its own plan from
// the world on every pass.
func opencodeModelsFlow(confirm applyConfirm, models map[string]string, core func(dryRun bool, models map[string]string) int) int {
	return planConfirmApply(confirm, func(dryRun bool) int {
		return core(dryRun, models)
	})
}

// confirmUI is the slice of *terminalui.UI the uninstall confirm
// adapter needs: printing the plan body and asking the huh apply
// question. The real UI satisfies it structurally, so the adapter's
// runtime behavior is unchanged, and tests fake the two methods so
// no test drives a real huh form.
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

// interactiveInstall runs the install flow: pick the harness, then the
// harness's own collector and shared core.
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
// menu's plan->confirm->apply ordering: the shared core's dry-run pass
// prints the backend's real plan and writes nothing, the huh confirm
// asks, and only an accepted confirm runs the install for real. The
// flow itself stays prompt-free by design (every generated agent
// carries "model: inherit") — the standalone "orchestra install claude
// --global" command stays non-interactive and prompts nothing.
func interactiveInstallClaude(ui *terminalui.UI) int {
	kitRoot, globalRoot, code := claudeSetup("")
	if code != 0 {
		return code
	}
	return planConfirmApply(uiConfirm(ui), func(dryRun bool) int {
		return claudeInstallCore(kitRoot, globalRoot, dryRun)
	})
}

// interactiveInstallOpencode runs the OpenCode install: the collector
// resolves models for the new agents, the review prints the resolved
// models, the backend's own dry run prints the REAL filesystem plan —
// writes nothing — and only an accepted apply confirm runs the same
// models for real; the backend re-derives and re-checks everything
// itself, and no second selection is ever offered.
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
	ui.Print(modelsReview(opencodeinstall.FixedRoleIDs(), inspected.Preserved, models))
	return opencodeModelsFlow(uiConfirm(ui), models, func(dryRun bool, m map[string]string) int {
		return installOpencodeCore(kitRoot, globalRoot, dryRun, m)
	})
}

// interactiveModels runs the model-only update flow: the collector
// resolves which agents change and everyone else keeps their own
// file's model, the review prints the resolved models, and the
// backend's own dry run prints the REAL plan over the merged map —
// writes nothing — before the apply confirm; the real run receives
// the same models, never a second selection.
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

// interactiveUninstall runs one uninstall flow through the shared
// harness and CLI-link handlers, with the huh confirm in place of the
// terminal "type yes" read.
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

// interactiveUpdate asks the one network question, then runs the exact
// core the "orchestra update" command runs. Update has no dry run and
// the flow invents none: the confirm asks about the real network
// action, and a decline or abort stops it with zero writes.
func interactiveUpdate(ui *terminalui.UI) int {
	confirm, err := ui.ConfirmUpdate()
	if err != nil {
		return menuAbort(err)
	}
	if !confirm {
		fmt.Println(cancelledLine)
		return 0
	}
	return updateCore()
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

// selectModelChanges is the interactive models collector: it asks
// which agents' models change, asks each chosen agent's new model with
// its current one offered as the explicit keep choice, and merges every
// UNchosen agent's current model into the result — the models update
// requires a model for all seven, and the merged map is exactly
// "chosen agents change, everyone else keeps the model in their own
// file". An agent with no current model at all fails closed first: the
// models flow needs all seven installed.
func selectModelChanges(ui *terminalui.UI, ids []string, current map[string]string) (map[string]string, error) {
	for _, id := range ids {
		if current[id] == "" {
			return nil, fmt.Errorf("agent %s has no installed model to keep — the models flow needs all seven agents installed; run an install first", id)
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

// mergeKeptModels builds the complete Models map for a models run:
// every unchosen agent keeps its current model, every chosen agent
// takes its freshly selected one. An unchosen agent without a current
// model cannot be kept — the error names it, and no model is ever
// invented. The test suite drives this directly: the merge is where
// "unchosen means keep" is pinned, with no current state lost.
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

// unchosen returns every id in ids missing from chosen, in ids order.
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

// verbPlural mirrors plural for "need(s)": one agent needs, several
// need.
func verbPlural(n int) string {
	if n == 1 {
		return "needs"
	}
	return "need"
}
