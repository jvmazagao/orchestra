package main

// Unit tests for the interactive layer: the models collector's merge
// seam (chosen agents take their new models, every unchosen agent keeps
// the model in its own file — no current state is ever lost), the
// review rendering, the fail-closed guards that fire before any prompt,
// and the huh confirm adapter that strips the CLI's literal-yes tail.

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"agentkit/internal/opencodeinstall"
	"agentkit/internal/terminalui"
)

// fixedCurrent builds one current-models map over all seven fixed
// agents, each under its own id-derived model.
func fixedCurrent() map[string]string {
	current := map[string]string{}
	for _, id := range opencodeinstall.FixedRoleIDs() {
		current[id] = "provider/cur-" + id
	}
	return current
}

// TestMergeKeptModelsKeepsUnchosenCurrent pins the interactive models
// contract at the seam where the group's choices land: the chosen
// agents' freshly selected models win, every UNchosen agent keeps the
// model in its own file, and no fixed agent loses its entry — the map
// the models core receives is complete, never partial.
func TestMergeKeptModelsKeepsUnchosenCurrent(t *testing.T) {
	ids := opencodeinstall.FixedRoleIDs()
	current := fixedCurrent()
	chosen := []string{opencodeinstall.RoleMaestro, opencodeinstall.RoleScout}
	chosenModels := map[string]string{
		opencodeinstall.RoleMaestro: "provider2/new-maestro",
		opencodeinstall.RoleScout:   "provider2/new-scout",
	}

	models, err := mergeKeptModels(ids, chosen, current, chosenModels)
	if err != nil {
		t.Fatalf("merging kept and chosen models: %v", err)
	}
	if len(models) != len(ids) {
		t.Fatalf("merged map holds %d entries, want every one of the %d fixed agents", len(models), len(ids))
	}
	for _, id := range ids {
		switch id {
		case opencodeinstall.RoleMaestro:
			if models[id] != "provider2/new-maestro" {
				t.Errorf("agent %s = %q, want its newly chosen model", id, models[id])
			}
		case opencodeinstall.RoleScout:
			if models[id] != "provider2/new-scout" {
				t.Errorf("agent %s = %q, want its newly chosen model", id, models[id])
			}
		default:
			if models[id] != current[id] {
				t.Errorf("unchosen agent %s = %q, want its current model %q kept", id, models[id], current[id])
			}
		}
	}
}

// TestMergeKeptModelsRefusesUnchosenWithoutCurrent pins the fail-closed
// hole: an unchosen agent with no current model cannot be "kept", and
// the merge refuses naming it rather than inventing a model or dropping
// the entry.
func TestMergeKeptModelsRefusesUnchosenWithoutCurrent(t *testing.T) {
	ids := opencodeinstall.FixedRoleIDs()
	current := fixedCurrent()
	delete(current, opencodeinstall.RoleRanger)

	models, err := mergeKeptModels(ids, []string{opencodeinstall.RoleMaestro}, current, map[string]string{
		opencodeinstall.RoleMaestro: "provider2/new-maestro",
	})
	if err == nil {
		t.Fatalf("an unchosen agent with no current model: want refusal, got %v", models)
	}
	if !strings.Contains(err.Error(), opencodeinstall.RoleRanger) {
		t.Errorf("the refusal does not name the unkept agent: %v", err)
	}
}

// TestSelectModelChangesRequiresEveryCurrentModel pins the guard that
// fires before any prompt: the models flow needs all seven agents
// installed, so one agent with no current model ends the flow with a
// named error — the UI is never asked anything.
func TestSelectModelChangesRequiresEveryCurrentModel(t *testing.T) {
	current := fixedCurrent()
	delete(current, opencodeinstall.RoleBuilder)

	models, err := selectModelChanges(&terminalui.UI{}, opencodeinstall.FixedRoleIDs(), current)
	if err == nil {
		t.Fatalf("a missing current model: want a fail-closed error, got %v", models)
	}
	if !strings.Contains(err.Error(), opencodeinstall.RoleBuilder) {
		t.Errorf("the error does not name the agent with no current model: %v", err)
	}
}

// TestSelectInstallModelsNoNewAgents pins the no-prompt install path:
// with nothing new to create the collector returns an empty map without
// touching the UI — the interactive install runs non-interactively.
func TestSelectInstallModelsNoNewAgents(t *testing.T) {
	models, err := selectInstallModels(&terminalui.UI{}, nil, fixedCurrent())
	if err != nil {
		t.Fatalf("no new agents: %v", err)
	}
	if len(models) != 0 {
		t.Errorf("models = %v, want empty", models)
	}
}

// TestModelsReviewRendersEveryState pins the review lines the flow
// prints before its apply confirm: a kept agent names the model in its
// own file, a changed agent shows old -> new, a new agent shows its
// fresh model.
func TestModelsReviewRendersEveryState(t *testing.T) {
	ids := []string{opencodeinstall.RoleMaestro, opencodeinstall.RoleRanger, opencodeinstall.RoleScout}
	current := map[string]string{
		opencodeinstall.RoleMaestro: "provider/cur-maestro",
		opencodeinstall.RoleRanger:  "provider/cur-ranger",
	}
	models := map[string]string{
		opencodeinstall.RoleMaestro: "provider/cur-maestro", // kept
		opencodeinstall.RoleRanger:  "provider2/new-ranger", // changed
		opencodeinstall.RoleScout:   "provider2/new-scout",  // new
	}

	review := modelsReview(ids, current, models)
	for _, want := range []string{
		"agent maestro: keeps the model in its own file (provider/cur-maestro)",
		"agent ranger: provider/cur-ranger -> provider2/new-ranger",
		"agent scout: new — model provider2/new-scout",
	} {
		if !strings.Contains(review, want) {
			t.Errorf("the review is missing %q:\n%s", want, review)
		}
	}
}

// TestUnchosenPreservesIDsOrder pins the helper the partial-selection
// error uses: the missing IDs come back in the caller's order.
func TestUnchosenPreservesIDsOrder(t *testing.T) {
	ids := opencodeinstall.FixedRoleIDs()
	got := unchosen(ids, []string{ids[1], ids[4]})
	want := []string{ids[0], ids[2], ids[3], ids[5], ids[6]}
	if len(got) != len(want) {
		t.Fatalf("unchosen = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("unchosen[%d] = %s, want %s", i, got[i], want[i])
		}
	}
}

// TestMenuAbortMapsCancellationToExitCodes pins the session exit codes:
// a user cancellation is a clean exit 0, an operational failure is 1.
func TestMenuAbortMapsCancellationToExitCodes(t *testing.T) {
	if code := menuAbort(terminalui.ErrCancelled); code != 0 {
		t.Errorf("menuAbort(ErrCancelled) = %d, want 0", code)
	}
	if code := menuAbort(errors.New("the prompt failed")); code != 1 {
		t.Errorf("menuAbort(operational) = %d, want 1", code)
	}
}

// fakeConfirmUI fakes the confirmUI slice the uninstall adapter
// needs: it records the printed body, snapshots what had printed by
// the time the confirm fired, counts the asks, and replays a
// configured answer.
type fakeConfirmUI struct {
	out     bytes.Buffer
	asked   int
	atAsk   string
	confirm bool
	err     error
}

// Print records plan body text.
func (f *fakeConfirmUI) Print(text string) {
	f.out.WriteString(text)
}

// ConfirmApply snapshots the body printed so far and replays the
// configured answer.
func (f *fakeConfirmUI) ConfirmApply() (bool, error) {
	f.asked++
	f.atAsk = f.out.String()
	return f.confirm, f.err
}

// TestHuhUninstallConfirmPrintsBodyAndAsks pins the adapter between
// the uninstall plans and the confirm UI: the plan body prints
// through the UI before the confirm asks exactly once, the CLI's
// literal-yes tail never leaks into the interactive flow, and a
// cancelled confirm is the clean terminalui.ErrCancelled. The fake
// stands in for the real UI, so no test drives a real huh form.
func TestHuhUninstallConfirmPrintsBodyAndAsks(t *testing.T) {
	ui := &fakeConfirmUI{err: terminalui.ErrCancelled}

	confirmed, err := huhUninstallConfirm(ui)("Move 2 agent files into the backup:\n  details here\nSkills and configuration are never touched. Type yes to continue: ")
	if err != terminalui.ErrCancelled {
		t.Fatalf("a cancelled confirm = %v, want terminalui.ErrCancelled", err)
	}
	if confirmed {
		t.Error("a cancelled confirm reported true")
	}
	if ui.asked != 1 {
		t.Errorf("the confirm must ask exactly once, got %d ask(s)", ui.asked)
	}
	if !strings.Contains(ui.atAsk, "Move 2 agent files into the backup:") || !strings.Contains(ui.atAsk, "details here") {
		t.Errorf("the plan body did not print through the UI before the confirm asked: %q", ui.atAsk)
	}
	if strings.Contains(ui.atAsk, "Type yes to continue") {
		t.Errorf("the CLI literal-yes tail leaked into the interactive flow: %q", ui.atAsk)
	}
}

// TestRunInteractiveRejectsUnexpectedArgument pins the usage contract.
func TestRunInteractiveRejectsUnexpectedArgument(t *testing.T) {
	if code := runInteractive([]string{"unexpected"}); code != 2 {
		t.Fatalf("runInteractive code = %d, want 2", code)
	}
}

// TestRunInteractiveWithoutTTYFailsClosed pins the terminal gate: the
// menu needs an interactive terminal, and go test runs over pipes, so
// the command refuses with exit 1 before any form renders.
func TestRunInteractiveWithoutTTYFailsClosed(t *testing.T) {
	if code := runInteractive(nil); code != 1 {
		t.Fatalf("runInteractive without an interactive terminal = %d, want fail-closed exit 1", code)
	}
}

// --- the plan->confirm->apply flow seam --------------------------------
//
// The seams exist so this ordering — and the zero-writes-on-cancel
// contract — are pinnable without a terminal and without kit fixtures:
// the real no-writes guarantee underneath them is the backends' own
// dry-run behavior, pinned in the installer packages' tests.

// TestPlanConfirmApplyRunsPreviewBeforeConfirm pins the flow
// skeleton's ordering: exactly one dry-run pass runs first, the
// confirm seam decides, and only an accepted confirm runs the real
// pass — the backend's own dry run is the preview, never a fabricated
// one.
func TestPlanConfirmApplyRunsPreviewBeforeConfirm(t *testing.T) {
	var calls []string
	confirms := 0
	code := planConfirmApply(func() (bool, error) {
		confirms++
		return true, nil
	}, func(dryRun bool) int {
		if dryRun {
			calls = append(calls, "preview")
		} else {
			calls = append(calls, "apply")
		}
		return 0
	})
	if code != 0 {
		t.Fatalf("planConfirmApply code = %d, want 0", code)
	}
	if confirms != 1 {
		t.Errorf("the confirm seam ran %d times, want exactly once", confirms)
	}
	if len(calls) != 2 || calls[0] != "preview" || calls[1] != "apply" {
		t.Errorf("pass calls = %v, want [preview apply]", calls)
	}
}

// TestPlanConfirmApplyDeclineAndCancelWriteNothing pins the
// zero-writes contract at the seam: a declined confirm runs ONE
// preview pass and never the real pass, and a ctrl-c abort at the
// confirm is the same clean exit. The printed line says the CURRENT
// operation wrote nothing — it never claims the whole session did.
func TestPlanConfirmApplyDeclineAndCancelWriteNothing(t *testing.T) {
	// A decline: preview only.
	var passes []bool
	code := planConfirmApply(func() (bool, error) { return false, nil }, func(dryRun bool) int {
		passes = append(passes, dryRun)
		return 0
	})
	if code != 0 {
		t.Errorf("a declined confirm = %d, want cancellation exit 0", code)
	}
	if len(passes) != 1 || !passes[0] {
		t.Errorf("a declined confirm ran passes %v, want the dry-run pass only", passes)
	}

	// A ctrl-c at the confirm: still zero real passes.
	passes = nil
	code = planConfirmApply(func() (bool, error) { return false, terminalui.ErrCancelled }, func(dryRun bool) int {
		passes = append(passes, dryRun)
		return 0
	})
	if code != 0 {
		t.Errorf("an aborted confirm = %d, want clean exit 0", code)
	}
	if len(passes) != 1 || !passes[0] {
		t.Errorf("an aborted confirm ran passes %v, want the dry-run pass only", passes)
	}
}

// TestPlanConfirmApplyPropagatesCoreCodes pins the code plumbing: a
// failed preview returns its code before the confirm is ever asked,
// and the real pass's code is the flow's code.
func TestPlanConfirmApplyPropagatesCoreCodes(t *testing.T) {
	confirmed := false
	code := planConfirmApply(func() (bool, error) { confirmed = true; return true, nil }, func(dryRun bool) int {
		if dryRun {
			return 1
		}
		return 0
	})
	if code != 1 {
		t.Errorf("a failed preview = %d, want its own code 1", code)
	}
	if confirmed {
		t.Error("a failed preview must not ask the confirm")
	}

	code = planConfirmApply(func() (bool, error) { return true, nil }, func(dryRun bool) int {
		if dryRun {
			return 0
		}
		return 3
	})
	if code != 3 {
		t.Errorf("the real pass's code did not propagate: %d, want 3", code)
	}
}

// TestOpencodeModelsFlowSharesOneModelsMap pins the collector-to-core
// contract: the preview pass and the real pass receive the SAME
// already-collected models map — the user is never offered a second
// selection — and only after an accepted confirm does the real pass
// run.
func TestOpencodeModelsFlowSharesOneModelsMap(t *testing.T) {
	models := map[string]string{
		opencodeinstall.RoleMaestro: "provider/new-maestro",
		opencodeinstall.RoleScout:   "provider2/new-scout",
	}
	var calls []struct {
		dryRun bool
		models map[string]string
	}
	core := func(dryRun bool, m map[string]string) int {
		calls = append(calls, struct {
			dryRun bool
			models map[string]string
		}{dryRun, m})
		return 0
	}

	if code := opencodeModelsFlow(func() (bool, error) { return true, nil }, models, core); code != 0 {
		t.Fatalf("opencodeModelsFlow code = %d, want 0", code)
	}
	if len(calls) != 2 {
		t.Fatalf("the core ran %d times, want preview then apply", len(calls))
	}
	if calls[0].dryRun != true || calls[1].dryRun != false {
		t.Errorf("the passes ran with dryRun %v then %v, want true then false", calls[0].dryRun, calls[1].dryRun)
	}
	for i, call := range calls {
		if !reflect.DeepEqual(call.models, models) {
			t.Errorf("pass %d received models %v, want the one collected map %v", i, call.models, models)
		}
	}

	// A declined confirm never reaches the core's real pass.
	calls = nil
	if code := opencodeModelsFlow(func() (bool, error) { return false, nil }, models, core); code != 0 {
		t.Fatalf("a declined models flow = %d, want 0", code)
	}
	if len(calls) != 1 || !calls[0].dryRun {
		t.Errorf("a declined models flow ran %v, want the preview pass only", calls)
	}
}
