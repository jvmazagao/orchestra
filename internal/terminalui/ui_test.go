package terminalui

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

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

// ---- spinner (progress.go) ----------------------------------------------

// animatedSpinner builds a spinner whose loop can never fire on its
// own (an hour-long interval) and whose frames are deterministic;
// tests drive tick() directly, so nothing here depends on timing.
func animatedSpinner(out *bytes.Buffer) *Spinner {
	return &Spinner{
		Out:        out,
		Frames:     []string{"a", "b", "c"},
		Interval:   time.Hour,
		IsTerminal: func(io.Writer) bool { return true },
	}
}

// TestSpinnerPlainLinesWhenOutputIsNotATerminal pins the non-terminal
// contract: a buffer (or any non-character-device writer) gets one
// plain line per phase — no carriage returns, no ANSI, so a pipe or a
// test log never collects escape garbage.
func TestSpinnerPlainLinesWhenOutputIsNotATerminal(t *testing.T) {
	var out bytes.Buffer
	s := NewSpinner(&out)
	s.Start("Checking for updates…")
	s.SetLabel("Downloading bundle…")
	s.SetLabel("Installing update…")
	s.Stop()
	want := "Checking for updates…\nDownloading bundle…\nInstalling update…\n"
	if got := out.String(); got != want {
		t.Fatalf("spinner output = %q, want exactly the three plain phase lines %q", got, want)
	}
}

// TestSpinnerAnimatedFramesAndClearOnStop pins the terminal contract
// deterministically: Start renders the first frame synchronously,
// tick advances the cycle, SetLabel redraws the same line carrying
// the new label, and Stop erases the line — after which nothing
// renders anymore, on any path.
func TestSpinnerAnimatedFramesAndClearOnStop(t *testing.T) {
	var out bytes.Buffer
	s := animatedSpinner(&out)
	s.Start("Checking for updates…")
	if got := out.String(); !strings.Contains(got, "a Checking for updates…") {
		t.Fatalf("Start must render the first frame synchronously, got %q", got)
	}
	s.tick()
	if got := out.String(); !strings.Contains(got, "b Checking for updates…") {
		t.Fatalf("tick must advance the frame cycle, got %q", got)
	}
	s.SetLabel("Downloading bundle…")
	if got := out.String(); !strings.Contains(got, "b Downloading bundle…") {
		t.Fatalf("SetLabel must redraw the current line with the new label, got %q", got)
	}
	s.tick()
	if got := out.String(); !strings.Contains(got, "c Downloading bundle…") {
		t.Fatalf("the cycle continues from the same frame index, got %q", got)
	}
	s.Stop()
	if got := out.String(); !strings.HasSuffix(got, clearLine) {
		t.Fatalf("Stop must erase the animated line, got %q", got)
	}
	stopped := out.String()
	s.tick()
	s.SetLabel("Installing update…")
	if out.String() != stopped {
		t.Fatalf("a stopped spinner must write nothing more, got %q", out.String())
	}
}

// TestSpinnerStopJoinsTheLoopAndIsIdempotent pins the lifecycle
// guarantees: Stop returns only after the frame-loop goroutine has
// exited (done is closed), a second Stop writes nothing, and the
// plain form's Stop clears no line at all.
func TestSpinnerStopJoinsTheLoopAndIsIdempotent(t *testing.T) {
	var out bytes.Buffer
	s := &Spinner{
		Out:        &out,
		Interval:   time.Millisecond,
		IsTerminal: func(io.Writer) bool { return true },
	}
	s.Start("Checking for updates…")
	s.Stop()
	select {
	case <-s.done:
	default:
		t.Fatal("Stop must join the frame loop before returning — done is still open")
	}
	after := out.String()
	s.Stop()
	if out.String() != after {
		t.Fatalf("a second Stop must write nothing, got %q", out.String())
	}
	if !strings.HasSuffix(after, clearLine) {
		t.Fatalf("the animated Stop must clear the line, got %q", after)
	}

	var plain bytes.Buffer
	p := NewSpinner(&plain)
	p.Start("Checking for updates…")
	p.Stop()
	if plain.String() != "Checking for updates…\n" {
		t.Fatalf("the plain Stop clears no line, got %q", plain.String())
	}
}

// TestWriterIsTerminalRecognizesOnlyCharDevices pins the fail-closed
// default: a buffer and a regular file are never terminals, and a
// Stat failure would fail closed the same way.
func TestWriterIsTerminalRecognizesOnlyCharDevices(t *testing.T) {
	if writerIsTerminal(&bytes.Buffer{}) {
		t.Error("a buffer is not a terminal")
	}
	f, err := os.CreateTemp(t.TempDir(), "not-a-tty")
	if err != nil {
		t.Fatalf("create a regular file: %v", err)
	}
	defer f.Close()
	if writerIsTerminal(f) {
		t.Error("a regular file is not a terminal")
	}
}

// TestNewSpinnerDefaults pins the constructor's fallbacks the plain
// path already exercises: the default frame cycle and interval exist
// even when no seam overrides them.
func TestNewSpinnerDefaults(t *testing.T) {
	s := NewSpinner(&bytes.Buffer{})
	if len(s.frames()) == 0 {
		t.Fatal("the default frame cycle must not be empty")
	}
	if s.interval() <= 0 {
		t.Fatalf("the default interval must be positive, got %v", s.interval())
	}
}
