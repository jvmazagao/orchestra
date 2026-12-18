package terminalui

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"charm.land/huh/v2"
)

// Tests for the huh wrapper: the TERM=dumb fail-closed refusal, the
// per-UI form runner seam every prompt delegates to, the ctrl-c →
// ErrCancelled and operational error mappings at that seam, and the
// pure option-building helpers. No test in this package ever drives
// a real huh Run — the injected runner stands in for the TUI loop,
// so the suite cannot block on terminal input.

// TestRunFormRefusesDumbTerminal pins the fail-closed choice: a
// dumb terminal is an explicit error before any form runs — huh's
// accessible mode is never silently enabled — nothing renders, and
// the runner seam is never even reached.
func TestRunFormRefusesDumbTerminal(t *testing.T) {
	t.Setenv("TERM", "dumb")
	var out bytes.Buffer
	calls := 0
	ui := &UI{In: strings.NewReader(""), Out: &out, run: func(*huh.Form) error {
		calls++
		return nil
	}}
	_, err := ui.SelectMenu()
	if err == nil {
		t.Fatal("TERM=dumb must be refused before any form runs")
	}
	if !strings.Contains(err.Error(), "TERM=dumb") {
		t.Errorf("the refusal must name TERM=dumb: %v", err)
	}
	if errors.Is(err, ErrCancelled) {
		t.Errorf("a dumb-terminal refusal is an operational error, not a user cancellation: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("nothing may render under TERM=dumb, got %q", out.String())
	}
	if calls != 0 {
		t.Errorf("the runner must never be reached under TERM=dumb, got %d call(s)", calls)
	}
}

// TestSelectMenuDelegatesToRunner pins the delegation contract: the
// menu builds its form and hands it to the UI's runner exactly once,
// with no test driving the real TUI loop and nothing pretending a
// selection was made — what huh writes into a bound value when the
// form never runs is the library's behavior, not this package's to
// pin. The menu's own choice order — the entry a real form's
// highlighted default falls on — is pinned through menuOptions
// below.
func TestSelectMenuDelegatesToRunner(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	var out bytes.Buffer
	calls := 0
	ui := &UI{In: strings.NewReader(""), Out: &out, run: func(form *huh.Form) error {
		calls++
		if form == nil {
			t.Error("the runner must receive the constructed form, not nil")
		}
		return nil
	}}
	_, err := ui.SelectMenu()
	if err != nil {
		t.Fatalf("the menu must delegate its form to the runner: %v", err)
	}
	if calls != 1 {
		t.Errorf("the menu must run its form exactly once, got %d call(s)", calls)
	}

	// The first-option contract the real form's highlighted default
	// carries: install leads the menu, exit closes it.
	pairs := menuOptions()
	if len(pairs) != 5 {
		t.Fatalf("the menu carries exactly its five choices, got %d", len(pairs))
	}
	if pairs[0].Value != MenuInstall || !strings.Contains(pairs[0].Label, "install") {
		t.Errorf("install must be the menu's first — the highlighted — option, got %+v", pairs[0])
	}
	if pairs[len(pairs)-1].Value != MenuExit {
		t.Errorf("exit must be the menu's last option, got %+v", pairs[len(pairs)-1])
	}
}

// TestCtrlCMapsToCancelled pins the abort mapping at the runner seam:
// a runner reporting huh's user-aborted error — what a real ctrl-c
// produces — surfaces as this package's ErrCancelled.
func TestCtrlCMapsToCancelled(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	ui := &UI{In: strings.NewReader(""), Out: &bytes.Buffer{}, run: func(*huh.Form) error {
		return huh.ErrUserAborted
	}}
	if _, err := ui.SelectMenu(); !errors.Is(err, ErrCancelled) {
		t.Fatalf("huh's user abort must map to ErrCancelled, got %v", err)
	}
}

// TestRunnerOperationalErrorIsWrapped pins the other side of the
// error mapping: a runner failure that is not a user abort stays
// errors.Is-traceable and carries the operational story.
func TestRunnerOperationalErrorIsWrapped(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	boom := errors.New("the terminal broke")
	ui := &UI{In: strings.NewReader(""), Out: &bytes.Buffer{}, run: func(*huh.Form) error {
		return boom
	}}
	_, err := ui.SelectMenu()
	if err == nil {
		t.Fatal("a runner failure must surface as an error")
	}
	if !errors.Is(err, boom) {
		t.Errorf("the operational error must stay wrapped, got %v", err)
	}
	if !strings.Contains(err.Error(), "the interactive prompt failed") {
		t.Errorf("the wrapped error must carry the operational story: %v", err)
	}
	if errors.Is(err, ErrCancelled) {
		t.Errorf("an operational failure is not a user cancellation: %v", err)
	}
}

// TestModelOptionsKeepFirst covers the pure option builder: the
// explicit keep-current choice comes first and carries the current
// model as its value, catalog order is preserved, and no current
// model means no keep option.
func TestModelOptionsKeepFirst(t *testing.T) {
	models := []ModelChoice{
		{ID: "provider/m1", Label: "provider m1 (fast)"},
		{ID: "provider/m2", Label: "provider m2 (strong)"},
	}
	pairs := modelOptions("builder", "provider/m1", models)
	if len(pairs) != 3 {
		t.Fatalf("keep + 2 catalog entries = 3 options, got %d", len(pairs))
	}
	if !strings.Contains(pairs[0].Label, "keep builder's current model") || pairs[0].Value != "provider/m1" {
		t.Errorf("the keep option must come first carrying the current model: %+v", pairs[0])
	}
	if pairs[1].Value != "provider/m1" || pairs[2].Value != "provider/m2" {
		t.Errorf("catalog order must be preserved: %+v", pairs)
	}

	pairs = modelOptions("maestro", "", models)
	if len(pairs) != 2 || strings.Contains(pairs[0].Label, "keep") {
		t.Errorf("no current model means no keep option: %+v", pairs)
	}
	if len(modelOptions("validator", "", nil)) != 0 {
		t.Error("an empty catalog with no current model must yield no options")
	}
}

// TestSelectAgentsEmptyIDsIsNoop: an empty id list never renders a
// form at all.
func TestSelectAgentsEmptyIDsIsNoop(t *testing.T) {
	var out bytes.Buffer
	ui := &UI{In: strings.NewReader("\n"), Out: &out}
	chosen, err := ui.SelectAgents("pick agents", nil)
	if err != nil {
		t.Fatalf("an empty id list is a no-op ask, not an error: %v", err)
	}
	if len(chosen) != 0 {
		t.Errorf("an empty id list selects nothing, got %v", chosen)
	}
	if out.Len() != 0 {
		t.Errorf("nothing may render for an empty ask: %q", out.String())
	}
}

// TestPrintWritesToOut pins the plain-text seam the review lines
// render through.
func TestPrintWritesToOut(t *testing.T) {
	var out bytes.Buffer
	(&UI{In: strings.NewReader(""), Out: &out}).Print("review line\n")
	if out.String() != "review line\n" {
		t.Errorf("Print = %q", out.String())
	}
}
