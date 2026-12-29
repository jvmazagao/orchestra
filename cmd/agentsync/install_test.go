package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"agentkit/internal/install"
	"agentkit/internal/opencodeinstall"
	"agentkit/internal/skillselection"
)

type fakeInstaller struct {
	requests []install.Request
	result   install.Result
	err      error
}

func (f *fakeInstaller) Install(req install.Request) (install.Result, error) {
	f.requests = append(f.requests, req)
	if f.err != nil {
		return install.Result{}, f.err
	}
	res := f.result
	res.DryRun = req.DryRun
	return res, nil
}

func runInstallRunner(t *testing.T, fake *fakeInstaller, req install.Request, menu bool) (string, string, int) {
	t.Helper()
	var out, errs bytes.Buffer
	runner := &installRunner{installer: fake, stdout: &out, stderr: &errs}
	code := runner.run(req, menu)
	return out.String(), errs.String(), code
}

func TestInstallRunnerDispatchesTheRequestOnce(t *testing.T) {
	sel := skillselection.Core()
	fake := &fakeInstaller{}
	req := install.Request{
		KitRoot:    "kit",
		GlobalRoot: "global",
		ProjectDir: "project",
		DryRun:     true,
		Skills:     &sel,
	}
	out, _, code := runInstallRunner(t, fake, req, false)
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	if len(fake.requests) != 1 {
		t.Fatalf("Install ran %d times, want exactly once", len(fake.requests))
	}
	got := fake.requests[0]
	if got.KitRoot != "kit" || got.GlobalRoot != "global" || got.ProjectDir != "project" || !got.DryRun || got.Skills != &sel {
		t.Errorf("the runner forwarded %+v, want the request unchanged", got)
	}
	if !strings.Contains(out, "dry-run: nothing was written") {
		t.Errorf("output is missing the dry-run note:\n%s", out)
	}
}

func TestInstallRunnerPrintsBoundaryErrorsAndExitsOne(t *testing.T) {
	fake := &fakeInstaller{err: &install.Error{
		Prefix:  "orchestra claude",
		Cause:   errors.New("invalid kit: 2 problems"),
		Details: []string{"roles/maestro.md: missing", "skills/go: missing"},
	}}
	out, errs, code := runInstallRunner(t, fake, install.Request{GlobalRoot: "global"}, false)
	if code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
	want := "orchestra claude: invalid kit: 2 problems\n  - roles/maestro.md: missing\n  - skills/go: missing\n"
	if errs != want {
		t.Errorf("stderr = %q, want %q", errs, want)
	}
}

func TestInstallRunnerPlainErrorStillPrintsAndExitsOne(t *testing.T) {
	fake := &fakeInstaller{err: errors.New("boom")}
	out, errs, code := runInstallRunner(t, fake, install.Request{GlobalRoot: "global"}, false)
	if code != 1 || out != "" || errs != "boom\n" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q; want 1, empty, the plain message", code, out, errs)
	}
}

func TestInstallRunnerDryRunMenuOrder(t *testing.T) {
	fake := &fakeInstaller{result: install.Result{
		Description:  "THE FULL PLAN",
		Preview:      install.Preview{Agents: 2, Skills: 3},
		SkippedLines: []string{"SKIPPED agent scout: unsafe"},
		Warnings:     []string{"one warning"},
		DryRunNotes:  []string{"a real run from this exact state would be PARTIAL / INCOMPLETE"},
	}}
	out, _, code := runInstallRunner(t, fake, install.Request{GlobalRoot: "/global", DryRun: true}, true)
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	want := "SKIPPED agent scout: unsafe\n" +
		"2 agents and 3 skills will be written to /global; replaced files are backed up first\n" +
		"warning: one warning\n" +
		"dry-run: nothing was written\n" +
		"a real run from this exact state would be PARTIAL / INCOMPLETE\n"
	if out != want {
		t.Errorf("menu dry-run output = %q, want %q", out, want)
	}
}

func TestInstallRunnerDryRunNonMenuPrintsThePlan(t *testing.T) {
	fake := &fakeInstaller{result: install.Result{
		Description:  "the plan text",
		Preview:      install.Preview{Agents: 9, Skills: 9},
		SkippedLines: []string{"SKIPPED agent scout: unsafe"},
		Warnings:     []string{"one warning"},
	}}
	out, _, code := runInstallRunner(t, fake, install.Request{GlobalRoot: "/global", DryRun: true}, false)
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	want := "the plan text\ndry-run: nothing was written\n"
	if out != want {
		t.Errorf("non-menu dry-run output = %q, want %q", out, want)
	}
}

func TestInstallRunnerApplyNonMenuCountsWarningsSkipsAndCompletes(t *testing.T) {
	fake := &fakeInstaller{result: install.Result{
		Written:         5,
		Backups:         2,
		SkippedLines:    []string{"SKIPPED agent scout: unsafe"},
		Warnings:        []string{"one warning"},
		Complete:        true,
		CompletionLines: []string{"install complete", "invoke explicitly"},
	}}
	out, _, code := runInstallRunner(t, fake, install.Request{GlobalRoot: "/global"}, false)
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	want := "5 files written, 2 backups kept under /global\n" +
		"warning: one warning\n" +
		"SKIPPED agent scout: unsafe\n" +
		"install complete\ninvoke explicitly\n"
	if out != want {
		t.Errorf("apply output = %q, want %q", out, want)
	}
}

func TestInstallRunnerApplyMenuOmitsWarningsAndSkippedDetail(t *testing.T) {
	fake := &fakeInstaller{result: install.Result{
		Written:         5,
		Backups:         2,
		SkippedLines:    []string{"SKIPPED agent scout: unsafe"},
		Warnings:        []string{"one warning"},
		Complete:        true,
		CompletionLines: []string{"install complete"},
	}}
	out, _, code := runInstallRunner(t, fake, install.Request{GlobalRoot: "/global"}, true)
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	want := "5 files written, 2 backups kept under /global\ninstall complete\n"
	if out != want {
		t.Errorf("menu apply output = %q, want %q", out, want)
	}
}

func TestInstallRunnerApplyPartialStillExitsZero(t *testing.T) {
	fake := &fakeInstaller{result: install.Result{
		PartialLines: []string{
			"PARTIAL / INCOMPLETE: the kit is not fully served",
			"skipped agents (left untouched): scout",
			"exit 0 is this install's requested best-effort behavior",
		},
	}}
	out, _, code := runInstallRunner(t, fake, install.Request{GlobalRoot: "/global"}, true)
	if code != 0 {
		t.Fatalf("a partial best-effort install = %d, want exit 0", code)
	}
	want := "0 files written, 0 backups kept under /global\n" +
		"PARTIAL / INCOMPLETE: the kit is not fully served\n" +
		"skipped agents (left untouched): scout\n" +
		"exit 0 is this install's requested best-effort behavior\n"
	if out != want {
		t.Errorf("partial output = %q, want %q", out, want)
	}
}

func TestInstallRunnerConfirmApplyReplaysOneRequest(t *testing.T) {
	sel := skillselection.Core()
	fake := &fakeInstaller{result: install.Result{
		Description:     "THE FULL PLAN",
		Preview:         install.Preview{Agents: 1, Skills: 1},
		Written:         5,
		Backups:         2,
		Complete:        true,
		CompletionLines: []string{"install complete"},
	}}
	req := install.Request{
		KitRoot:    "kit",
		GlobalRoot: "global",
		ProjectDir: "project",
		Skills:     &sel,
	}
	asks := 0
	var out, errs bytes.Buffer
	runner := &installRunner{installer: fake, stdout: &out, stderr: &errs}
	code := runner.confirmApply(func() (bool, error) {
		asks++
		return true, nil
	}, req)
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	if asks != 1 {
		t.Errorf("the confirm asked %d times, want exactly once", asks)
	}
	if len(fake.requests) != 2 {
		t.Fatalf("Install ran %d times, want the preview pass then the apply pass", len(fake.requests))
	}
	if !fake.requests[0].DryRun || fake.requests[1].DryRun {
		t.Errorf("the passes ran with DryRun %v then %v, want true then false", fake.requests[0].DryRun, fake.requests[1].DryRun)
	}
	for _, call := range fake.requests {
		if call.KitRoot != "kit" || call.GlobalRoot != "global" || call.ProjectDir != "project" || call.Skills != &sel {
			t.Errorf("a pass received %+v, want the one prepared request unchanged except DryRun", call)
		}
	}
	got := out.String()
	if strings.Contains(got, "THE FULL PLAN") {
		t.Errorf("the menu flow must print the preview, not the standalone plan:\n%s", got)
	}
	for _, want := range []string{
		"1 agents and 1 skills will be written to global",
		"dry-run: nothing was written",
		"5 files written, 2 backups kept under global",
		"install complete",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the flow output is missing %q:\n%s", want, got)
		}
	}
	if errs.String() != "" {
		t.Errorf("stderr = %q, want nothing", errs.String())
	}
}

func TestInstallRunnerConfirmApplyDeclinedRunsOnlyThePreview(t *testing.T) {
	fake := &fakeInstaller{}
	var out, errs bytes.Buffer
	runner := &installRunner{installer: fake, stdout: &out, stderr: &errs}
	code := runner.confirmApply(func() (bool, error) { return false, nil }, install.Request{GlobalRoot: "global"})
	if code != 0 {
		t.Fatalf("a declined confirm = %d, want 0", code)
	}
	if len(fake.requests) != 1 || !fake.requests[0].DryRun {
		t.Errorf("a declined confirm ran %+v, want the preview pass only", fake.requests)
	}
	if !strings.Contains(out.String(), "dry-run: nothing was written") {
		t.Errorf("the preview pass must report through the runner:\n%s", out.String())
	}
}

func TestInstallRunnerConfirmApplyFailedPreviewNeverConfirms(t *testing.T) {
	fake := &fakeInstaller{err: &install.Error{
		Prefix:  "orchestra opencode",
		Cause:   errors.New("refusing to install: 1 reason"),
		Details: []string{"agent scout: an explicit model is required"},
	}}
	asks := 0
	var out, errs bytes.Buffer
	runner := &installRunner{installer: fake, stdout: &out, stderr: &errs}
	code := runner.confirmApply(func() (bool, error) {
		asks++
		return true, nil
	}, install.Request{GlobalRoot: "global"})
	if code != 1 {
		t.Fatalf("a failed preview = %d, want 1", code)
	}
	if asks != 0 {
		t.Errorf("the confirm asked %d times, want never after a failed preview", asks)
	}
	if len(fake.requests) != 1 || !fake.requests[0].DryRun {
		t.Errorf("only the preview pass may run, got %+v", fake.requests)
	}
	want := "orchestra opencode: refusing to install: 1 reason\n  - agent scout: an explicit model is required\n"
	if errs.String() != want {
		t.Errorf("stderr = %q, want %q", errs.String(), want)
	}
	if out.String() != "" {
		t.Errorf("stdout = %q, want nothing", out.String())
	}
}

func TestInstallOpencodeCoreDryRunPrintsThePlan(t *testing.T) {
	global := t.TempDir()
	models := map[string]string{}
	for _, id := range opencodeinstall.FixedRoleIDs() {
		models[id] = "provider/m-" + id
	}
	out := stdoutOf(t, func() int { return installOpencodeCore("../..", global, true, false, models, nil) })
	if !strings.Contains(out, "agents (") {
		t.Errorf("the dry run must print the full plan:\n%s", out)
	}
	if !strings.Contains(out, "model: provider/m-maestro") {
		t.Errorf("the prepared model map must reach the engine's plan:\n%s", out)
	}
	if !strings.Contains(out, "dry-run: nothing was written") {
		t.Errorf("the dry run must state that nothing was written:\n%s", out)
	}
}
