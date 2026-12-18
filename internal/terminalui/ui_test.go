package terminalui

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"charm.land/huh/v2"
)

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

func TestCtrlCMapsToCancelled(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	ui := &UI{In: strings.NewReader(""), Out: &bytes.Buffer{}, run: func(*huh.Form) error {
		return huh.ErrUserAborted
	}}
	if _, err := ui.SelectMenu(); !errors.Is(err, ErrCancelled) {
		t.Fatalf("huh's user abort must map to ErrCancelled, got %v", err)
	}
}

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

func TestSelectSkillsPrintsRequiredAndDelegates(t *testing.T) {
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
	current := []string{"research", "go"}
	chosen, err := ui.SelectSkills("Required: context-task — the task-initialization brief\n", []Toggle{
		{Value: "go", Label: "Stack — go: the Go skill"},
		{Value: "research", Label: "Research — web-research, docs-research, papers-research"},
	}, current)
	if err != nil {
		t.Fatalf("the skills prompt must delegate its form to the runner: %v", err)
	}
	if calls != 1 {
		t.Errorf("the skills prompt must run its form exactly once, got %d call(s)", calls)
	}
	if out.String() != "Required: context-task — the task-initialization brief\n" {
		t.Errorf("the required line must print verbatim above the form, got %q", out.String())
	}
	if len(chosen) != len(current) {
		t.Fatalf("the returned values are the form's bound value — preseeded with current — got %v", chosen)
	}
	for i := range current {
		if chosen[i] != current[i] {
			t.Errorf("preseeded values must survive a no-op runner: %v", chosen)
		}
	}

	chosen[0] = "mutated"
	if current[0] == "mutated" {
		t.Error("the preseeded values must be a copy of current, not an alias")
	}
}

func TestToggleOptionsPassthrough(t *testing.T) {
	pairs := toggleOptions([]Toggle{
		{Value: "commit-pr", Label: "Workflow — commit-pr: one"},
		{Value: "research", Label: "Research — three"},
		{Value: "", Label: ""},
	})
	if len(pairs) != 3 {
		t.Fatalf("every toggle becomes one option, got %d", len(pairs))
	}
	if pairs[0].Value != "commit-pr" || pairs[0].Label != "Workflow — commit-pr: one" {
		t.Errorf("labels and values must pass through untouched: %+v", pairs[0])
	}
	if pairs[1].Value != "research" || pairs[1].Label != "Research — three" {
		t.Errorf("order must be preserved: %+v", pairs)
	}
	if pairs[2].Value != "" || pairs[2].Label != "" {
		t.Errorf("the builder never invents content: %+v", pairs[2])
	}
	if len(toggleOptions(nil)) != 0 {
		t.Error("no toggles means no options")
	}
}

// TestSelectSkillsNoTogglesIsNoop: with no toggles the required line
// still prints, no form ever runs, and the preselected values come
// back unchanged — the caller resolves them.
func TestSelectSkillsNoTogglesIsNoop(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	var out bytes.Buffer
	calls := 0
	ui := &UI{In: strings.NewReader(""), Out: &out, run: func(*huh.Form) error {
		calls++
		return nil
	}}
	current := []string{"go"}
	chosen, err := ui.SelectSkills("Required: context-task — the task-initialization brief\n", nil, current)
	if err != nil {
		t.Fatalf("no toggles is a no-op ask, not an error: %v", err)
	}
	if calls != 0 {
		t.Errorf("no toggles means no form, got %d call(s)", calls)
	}
	if out.String() != "Required: context-task — the task-initialization brief\n" {
		t.Errorf("the required line must still print: %q", out.String())
	}
	if len(chosen) != 1 || chosen[0] != "go" {
		t.Errorf("the current values must come back unchanged, got %v", chosen)
	}
}

func TestPrintWritesToOut(t *testing.T) {
	var out bytes.Buffer
	(&UI{In: strings.NewReader(""), Out: &out}).Print("review line\n")
	if out.String() != "review line\n" {
		t.Errorf("Print = %q", out.String())
	}
}
