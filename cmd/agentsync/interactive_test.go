package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"agentkit/internal/opencodeinstall"
	"agentkit/internal/orchestraupdate"
	"agentkit/internal/skillselection"
	"agentkit/internal/terminalui"
)

func fixedCurrent() map[string]string {
	current := map[string]string{}
	for _, id := range opencodeinstall.FixedRoleIDs() {
		current[id] = "provider/cur-" + id
	}
	return current
}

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

func TestSelectInstallModelsNoNewAgents(t *testing.T) {
	models, err := selectInstallModels(&terminalui.UI{}, nil, fixedCurrent())
	if err != nil {
		t.Fatalf("no new agents: %v", err)
	}
	if len(models) != 0 {
		t.Errorf("models = %v, want empty", models)
	}
}

func TestModelsReviewRendersEveryState(t *testing.T) {
	ids := []string{opencodeinstall.RoleMaestro, opencodeinstall.RoleRanger, opencodeinstall.RoleScout}
	current := map[string]string{
		opencodeinstall.RoleMaestro: "provider/cur-maestro",
		opencodeinstall.RoleRanger:  "provider/cur-ranger",
	}
	models := map[string]string{
		opencodeinstall.RoleMaestro: "provider/cur-maestro",
		opencodeinstall.RoleRanger:  "provider2/new-ranger",
		opencodeinstall.RoleScout:   "provider2/new-scout",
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

func TestUnchosenPreservesIDsOrder(t *testing.T) {
	ids := opencodeinstall.FixedRoleIDs()
	got := unchosen(ids, []string{ids[1], ids[4]})
	want := []string{ids[0], ids[2], ids[3], ids[5], ids[6], ids[7]}
	if len(got) != len(want) {
		t.Fatalf("unchosen = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("unchosen[%d] = %s, want %s", i, got[i], want[i])
		}
	}
}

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

func (f *fakeConfirmUI) Print(text string) {
	f.out.WriteString(text)
}

func (f *fakeConfirmUI) ConfirmApply() (bool, error) {
	f.asked++
	f.atAsk = f.out.String()
	return f.confirm, f.err
}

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

func TestRunInteractiveRejectsUnexpectedArgument(t *testing.T) {
	if code := runInteractive([]string{"unexpected"}); code != 2 {
		t.Fatalf("runInteractive code = %d, want 2", code)
	}
}

func TestRunInteractiveWithoutTTYFailsClosed(t *testing.T) {
	if code := runInteractive(nil); code != 1 {
		t.Fatalf("runInteractive without an interactive terminal = %d, want fail-closed exit 1", code)
	}
}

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

func TestPlanConfirmApplyDeclineAndCancelWriteNothing(t *testing.T) {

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

	calls = nil
	if code := opencodeModelsFlow(func() (bool, error) { return false, nil }, models, core); code != 0 {
		t.Fatalf("a declined models flow = %d, want 0", code)
	}
	if len(calls) != 1 || !calls[0].dryRun {
		t.Errorf("a declined models flow ran %v, want the preview pass only", calls)
	}
}

func skillsCatalogKit(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, id := range skillselection.IDs {
		dir := filepath.Join(root, "skills", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
		doc := "---\nname: " + id + "\ndescription: The " + id + " starter skill.\n---\nOne body line.\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(doc), 0o644); err != nil {
			t.Fatalf("write %s/SKILL.md: %v", id, err)
		}
	}
	return root
}

func writeSelectionState(t *testing.T, root, harness string, sel skillselection.Selection) {
	t.Helper()
	if err := os.MkdirAll(skillselection.StateDir(root), 0o755); err != nil {
		t.Fatalf("create %s: %v", skillselection.StateDir(root), err)
	}
	data, err := skillselection.EncodeSelection(sel, harness)
	if err != nil {
		t.Fatalf("encoding the selection state: %v", err)
	}
	if err := os.WriteFile(skillselection.StatePath(root), data, 0o644); err != nil {
		t.Fatalf("write the selection state: %v", err)
	}
}

func TestSelectedToggleValuesMapsRows(t *testing.T) {
	toggles := []skillselection.Toggle{
		{Value: "commit-pr", Label: "Workflow — commit-pr", IDs: []string{"commit-pr"}},
		{Value: "react", Label: "Stack — react", IDs: []string{"react"}},
		{
			Value: "research",
			Label: "Research — web-research, docs-research, papers-research",
			IDs:   []string{"web-research", "docs-research", "papers-research"},
		},
		{Value: "no-ai-slop", Label: "Writing — no-ai-slop", IDs: []string{"no-ai-slop"}},
	}
	sel, err := skillselection.FromIDs([]string{
		"commit-pr",
		"web-research",
		"docs-research",
		"papers-research",
	})
	if err != nil {
		t.Fatalf("building the saved selection: %v", err)
	}
	got := selectedToggleValues(toggles, sel)
	if want := []string{"commit-pr", "research"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("selectedToggleValues = %v, want %v", got, want)
	}

	sel, err = skillselection.FromIDs([]string{"commit-pr"})
	if err != nil {
		t.Fatalf("building the smaller selection: %v", err)
	}
	if got := selectedToggleValues(toggles, sel); !reflect.DeepEqual(got, []string{"commit-pr"}) {
		t.Fatalf("without research selectedToggleValues = %v, want just commit-pr", got)
	}
	if got := selectedToggleValues(toggles, skillselection.Core()); len(got) != 0 {
		t.Fatalf("a core-only selection preselects %v, want no rows", got)
	}
}

// TestSelectStarterSkillsRefusesCorruptSavedState pins the fail-closed
// order: a saved state that cannot be validated refuses the flow
// BEFORE the form renders and before anything prints — the same
// refusal the backend's own resolution would make later, never a
// silent fall back to an unpreselected prompt.
func TestSelectStarterSkillsRefusesCorruptSavedState(t *testing.T) {
	kitRoot := skillsCatalogKit(t)
	globalRoot := t.TempDir()
	if err := os.MkdirAll(skillselection.StateDir(globalRoot), 0o755); err != nil {
		t.Fatalf("create the state directory: %v", err)
	}
	if err := os.WriteFile(skillselection.StatePath(globalRoot), []byte("not a selection\n"), 0o644); err != nil {
		t.Fatalf("write the corrupt state: %v", err)
	}
	var out bytes.Buffer
	ui := &terminalui.UI{Out: &out}

	sel, err := selectStarterSkills(ui, kitRoot, globalRoot, skillselection.HarnessOpencode)
	if err == nil {
		t.Fatalf("a corrupt saved state must refuse the flow, got %v", sel)
	}
	if !strings.Contains(err.Error(), "skills-selection.json") {
		t.Errorf("the refusal must name the state file: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("nothing may print before the refusal, got %q", out.String())
	}
}

func TestSelectStarterSkillsRefusesTheOtherHarnessState(t *testing.T) {
	kitRoot := skillsCatalogKit(t)
	globalRoot := t.TempDir()
	sel, err := skillselection.FromIDs([]string{"commit-pr"})
	if err != nil {
		t.Fatalf("building the selection: %v", err)
	}
	writeSelectionState(t, globalRoot, skillselection.HarnessClaude, sel)
	var out bytes.Buffer
	ui := &terminalui.UI{Out: &out}

	got, err := selectStarterSkills(ui, kitRoot, globalRoot, skillselection.HarnessOpencode)
	if err == nil {
		t.Fatalf("the other harness's state must refuse the flow, got %v", got)
	}
	if !strings.Contains(err.Error(), "belongs to the other harness") {
		t.Errorf("the refusal must name the harness mismatch: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("nothing may print before the refusal, got %q", out.String())
	}
}

func TestSelectStarterSkillsNoSavedStateNoticesThenFailsClosed(t *testing.T) {
	t.Setenv("TERM", "dumb")
	kitRoot := skillsCatalogKit(t)
	globalRoot := t.TempDir()
	var out bytes.Buffer
	ui := &terminalui.UI{Out: &out}

	sel, err := selectStarterSkills(ui, kitRoot, globalRoot, skillselection.HarnessClaude)
	if err == nil {
		t.Fatalf("TERM=dumb must refuse the form, got %v", sel)
	}
	if !strings.Contains(err.Error(), "TERM=dumb") {
		t.Errorf("the refusal must name the dumb terminal: %v", err)
	}
	for _, want := range []string{
		"no saved starter-skill selection",
		"kept but not enabled until you select it",
		"Required (always installed): context-task",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the prompt output is missing %q: %q", want, out.String())
		}
	}
}

func TestSelectStarterSkillsRefusesKitWithoutStarterSkills(t *testing.T) {
	var out bytes.Buffer
	ui := &terminalui.UI{Out: &out}

	sel, err := selectStarterSkills(ui, t.TempDir(), t.TempDir(), skillselection.HarnessOpencode)
	if err == nil {
		t.Fatalf("a kit without the starter skills must refuse the flow, got %v", sel)
	}
	if !strings.Contains(err.Error(), "context-task") {
		t.Errorf("the refusal must name the first missing starter skill: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("nothing may print before the refusal, got %q", out.String())
	}
}

// ---- interactive update flow -------------------------------------------

func TestUpdatePhaseLabelRendersTheFlowLines(t *testing.T) {
	for _, tt := range []struct {
		phase orchestraupdate.Phase
		want  string
	}{
		{orchestraupdate.PhaseChecking, "Checking for updates…"},
		{orchestraupdate.PhaseDownloading, "Downloading bundle…"},
		{orchestraupdate.PhaseInstalling, "Installing update…"},
	} {
		if got := updatePhaseLabel(tt.phase); got != tt.want {
			t.Errorf("updatePhaseLabel(%d) = %q, want %q", int(tt.phase), got, tt.want)
		}
	}
	if got := updatePhaseLabel(orchestraupdate.Phase(99)); got != "" {
		t.Errorf("an unknown phase renders %q, want nothing", got)
	}
}

// TestInteractiveUpdateFlowSpinnerLinesThenQuietResult pins the
// whole happy path through local seams: the confirm asks once, the
// run receives the resolved home and the process PATH, the spinner's
// non-terminal form renders each phase as one plain line before the
// short friendly result, and no verbose-only detail (paths, link
// lines) or ANSI ever reaches the flow's writer.
func TestInteractiveUpdateFlowSpinnerLinesThenQuietResult(t *testing.T) {
	var out bytes.Buffer
	var gotOpts orchestraupdate.Options
	code := interactiveUpdateFlow(&out, func() (bool, error) { return true, nil }, "/home/example", func(opts orchestraupdate.Options) (*orchestraupdate.Result, error) {
		gotOpts = opts
		if opts.OnPhase != nil {
			opts.OnPhase(orchestraupdate.PhaseDownloading)
			opts.OnPhase(orchestraupdate.PhaseInstalling)
		}
		return &orchestraupdate.Result{
			Tag:          "v1.2.3",
			BundleDir:    "/home/example/opt/orchestra-v1.2.3-darwin-arm64",
			LinkPath:     "/home/example/.local/bin/orchestra",
			LinkTarget:   "/home/example/opt/orchestra-v1.2.3-darwin-arm64/orchestra",
			LinkCreated:  true,
			OldBundleDir: "/home/example/opt/orchestra-v1.1.0-darwin-arm64",
		}, nil
	})
	if code != 0 {
		t.Fatalf("a successful update flow = %d, want 0", code)
	}
	if gotOpts.Home != "/home/example" {
		t.Errorf("the run received Home = %q, want the flow's resolved home", gotOpts.Home)
	}
	if gotOpts.Path != os.Getenv("PATH") {
		t.Errorf("the run received Path = %q, want the process PATH", gotOpts.Path)
	}
	want := "Checking for updates…\nDownloading bundle…\nInstalling update…\norchestra v1.2.3 installed\nnote: the previous bundle /home/example/opt/orchestra-v1.1.0-darwin-arm64 was kept — this updater never deletes it; once the new version runs, remove the old directory yourself if you no longer want it\n"
	if got := out.String(); got != want {
		t.Fatalf("flow output = %q, want exactly %q", got, want)
	}
}

// TestInteractiveUpdateFlowErrorIsFriendlyAfterThePhases pins the
// refusal path: the phases render first, then a short friendly
// summary — safety outcome, where to look, and the one technical
// escape hatch — through the same writer. The specific refusal reason
// and the CLI's enumerated formatting never reach the menu, and the
// non-terminal form emits no ANSI at all.
func TestInteractiveUpdateFlowErrorIsFriendlyAfterThePhases(t *testing.T) {
	var out bytes.Buffer
	code := interactiveUpdateFlow(&out, func() (bool, error) { return true, nil }, "/home/example", func(opts orchestraupdate.Options) (*orchestraupdate.Result, error) {
		if opts.OnPhase != nil {
			opts.OnPhase(orchestraupdate.PhaseDownloading)
		}
		return nil, &orchestraupdate.RefusedError{Reasons: []string{"an 'orchestra' command already resolves earlier on your PATH at /usr/local/bin/orchestra — remove or rename that command yourself first"}}
	})
	if code != 1 {
		t.Fatalf("a refused update flow = %d, want 1", code)
	}
	got := out.String()
	if !strings.HasPrefix(got, "Checking for updates…\nDownloading bundle…\n") {
		t.Fatalf("the phases must render before the error, got %q", got)
	}
	for _, want := range []string{
		"orchestra update: the update was refused as a safety check",
		"your current installation was left unchanged",
		"review your installation",
		"orchestra update --verbose",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the friendly refusal is missing %q: %q", want, got)
		}
	}
	// The raw reason, the CLI's enumerated headline, and raw paths are
	// the direct command's detail; the menu never dumps them.
	for _, banned := range []string{
		"already resolves earlier on your PATH",
		"refusing to update",
		"/usr/local/bin/orchestra",
	} {
		if strings.Contains(got, banned) {
			t.Errorf("the friendly refusal must not dump %q: %q", banned, got)
		}
	}
	if strings.Contains(got, "\033[") {
		t.Errorf("the non-terminal flow must not emit ANSI: %q", got)
	}
}

// TestInteractiveUpdateFlowKitInvalidIsASummaryNotADump pins the
// invalid-kit path — the one whose error the core may return joined
// with a staging-cleanup warning, so the fake mirrors that chain.
// The menu renders the outcome and the verbose command; the
// enumerated validation problems and the joined cleanup warning are
// technical detail that must stay on the direct command's side.
func TestInteractiveUpdateFlowKitInvalidIsASummaryNotADump(t *testing.T) {
	var out bytes.Buffer
	code := interactiveUpdateFlow(&out, func() (bool, error) { return true, nil }, "/home/example", func(opts orchestraupdate.Options) (*orchestraupdate.Result, error) {
		if opts.OnPhase != nil {
			opts.OnPhase(orchestraupdate.PhaseDownloading)
			opts.OnPhase(orchestraupdate.PhaseInstalling)
		}
		return nil, errors.Join(
			&orchestraupdate.KitInvalidError{Problems: []error{
				errors.New("role frontmatter: missing required field 'name'"),
				errors.New("skill directory context-task is missing SKILL.md"),
			}},
			errors.New("could not fully clean up this run's staging directory /home/example/opt/.orchestra-update-123: it was left in place"),
		)
	})
	if code != 1 {
		t.Fatalf("an invalid-kit update flow = %d, want 1", code)
	}
	got := out.String()
	for _, want := range []string{
		"orchestra update: the downloaded bundle failed the kit checks",
		"nothing was installed",
		"try again",
		"orchestra update --verbose",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the friendly kit failure is missing %q: %q", want, got)
		}
	}
	// The enumerated problems, the joined cleanup warning, and the
	// CLI's headline word are the direct command's detail.
	for _, banned := range []string{
		"frontmatter",
		"SKILL.md",
		"staging directory",
		"problems",
	} {
		if strings.Contains(got, banned) {
			t.Errorf("the friendly kit failure must not dump %q: %q", banned, got)
		}
	}
}

// TestInteractiveUpdateFlowGenericFailureIsFriendly pins the plain-
// failure path: the outcome, the only guarantee the core universally
// makes (a prior version is never deleted), and the verbose command.
// The raw technical message — URL, transport error, file names —
// never reaches the menu.
func TestInteractiveUpdateFlowGenericFailureIsFriendly(t *testing.T) {
	var out bytes.Buffer
	code := interactiveUpdateFlow(&out, func() (bool, error) { return true, nil }, "/home/example", func(opts orchestraupdate.Options) (*orchestraupdate.Result, error) {
		if opts.OnPhase != nil {
			opts.OnPhase(orchestraupdate.PhaseDownloading)
		}
		return nil, errors.New(`downloading orchestra-v1.2.3-darwin-arm64.tar.gz: Get "https://example.com/releases/v1.2.3/orchestra-v1.2.3-darwin-arm64.tar.gz": dial tcp: no such host — nothing was installed`)
	})
	if code != 1 {
		t.Fatalf("a failed update flow = %d, want 1", code)
	}
	got := out.String()
	for _, want := range []string{
		"orchestra update: the update did not complete",
		"a version you already had is still on disk",
		"orchestra update --verbose",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the friendly failure is missing %q: %q", want, got)
		}
	}
	// The raw transport message and any file name stay verbose-only.
	for _, banned := range []string{
		"no such host",
		"tar.gz",
		"Get \"",
	} {
		if strings.Contains(got, banned) {
			t.Errorf("the friendly failure must not dump %q: %q", banned, got)
		}
	}
}

func TestInteractiveUpdateFlowDeclinedCancelsThroughTheWriter(t *testing.T) {
	var out bytes.Buffer
	ran := false
	code := interactiveUpdateFlow(&out, func() (bool, error) { return false, nil }, "/home/example", func(opts orchestraupdate.Options) (*orchestraupdate.Result, error) {
		ran = true
		return &orchestraupdate.Result{}, nil
	})
	if code != 0 || ran {
		t.Fatalf("a declined update = (%d, ran=%v), want (0, never-run)", code, ran)
	}
	if got, want := out.String(), cancelledLine+"\n"; got != want {
		t.Fatalf("a declined update prints the cancelled line through the flow writer, got %q, want %q", got, want)
	}
}

func TestInteractiveUpdateFlowAbortedConfirmCancelsCleanly(t *testing.T) {
	var out bytes.Buffer
	ran := false
	code := interactiveUpdateFlow(&out, func() (bool, error) { return false, terminalui.ErrCancelled }, "/home/example", func(opts orchestraupdate.Options) (*orchestraupdate.Result, error) {
		ran = true
		return &orchestraupdate.Result{}, nil
	})
	if code != 0 || ran {
		t.Fatalf("an aborted confirm = (%d, ran=%v), want a clean (0, never-run) cancellation", code, ran)
	}
	if out.Len() != 0 {
		t.Fatalf("an aborted confirm writes nothing to the flow writer, got %q", out.String())
	}
}
