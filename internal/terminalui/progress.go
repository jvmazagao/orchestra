// progress.go — the update flow's one-line indeterminate spinner,
// drawn with the Go standard library only: no huh, no dependency, no
// completion percentage (none exists to report).
//
// The contract the update flow relies on:
//
//   - One stream, never interleaved: every byte renders through the
//     injected Out the UI already uses, serialized under one mutex, so
//     frames, label changes, and the final clear can never interleave
//     with each other or with the result the caller prints after
//     Stop.
//   - One background goroutine: Start on a terminal launches exactly
//     one frame loop; Stop closes its stop channel, clears the line,
//     and JOINS the loop before returning — no orphan ticker, no
//     orphan goroutine, on the success and the error path alike.
//   - No stdin: the spinner never reads input, so it never competes
//     with the menu's huh forms for the terminal.
//   - No ANSI on a non-terminal: when Out is not a real character
//     device (a pipe, a test buffer), the spinner degrades to one
//     plain line per phase — no carriage returns, no erase sequence,
//     nothing for a pipe to garble. The animated form is reserved for
//     a real terminal.
package terminalui

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

const defaultSpinnerInterval = 100 * time.Millisecond

// clearLine is the only cursor control the animated form uses: a
// carriage return plus the ANSI erase-to-end-of-line sequence, so
// every frame fully rewrites its own single line and Stop leaves the
// line empty for whatever prints next.
const clearLine = "\r\033[K"

var defaultSpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Spinner is a one-line indeterminate progress indicator that cycles
// frames beside a phase label until Stop clears the line. Construct
// it with NewSpinner, or inline with the Frames, Interval, and
// IsTerminal seams overridden for tests.
type Spinner struct {
	// Out is where every line renders — the UI's injected writer, so
	// the interactive menu's update output all lands on one stream.
	Out io.Writer

	// Frames overrides the default braille cycle (a test seam).
	Frames []string

	// Interval overrides the tick period (a test seam).
	Interval time.Duration

	// IsTerminal decides whether the animated form is safe; the
	// default recognizes a real character device through
	// *os.File.Stat, and every other writer (pipes, buffers) gets
	// plain lines.
	IsTerminal func(io.Writer) bool

	mu       sync.Mutex
	label    string
	frame    int
	running  bool
	animated bool
	stop     chan struct{}
	done     chan struct{}
}

func NewSpinner(out io.Writer) *Spinner {
	return &Spinner{Out: out}
}

func (s *Spinner) frames() []string {
	if len(s.Frames) == 0 {
		return defaultSpinnerFrames
	}
	return s.Frames
}

func (s *Spinner) interval() time.Duration {
	if s.Interval > 0 {
		return s.Interval
	}
	return defaultSpinnerInterval
}

func (s *Spinner) isTerminal() bool {
	if s.IsTerminal != nil {
		return s.IsTerminal(s.Out)
	}
	return writerIsTerminal(s.Out)
}

// writerIsTerminal reports whether w is a real character device — a
// terminal. A non-*os.File writer (a pipe adapter, a test buffer) is
// never one, and a Stat failure fails closed the same way.
func writerIsTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// Start renders the initial phase label — synchronously, so the line
// exists the moment the work begins — and, on a terminal, launches the
// frame loop. On a non-terminal it prints the label as one plain line.
// Starting an already-running spinner just relabels it.
func (s *Spinner) Start(label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		s.relabelLocked(label)
		return
	}
	s.label = label
	s.frame = 0
	s.running = true
	s.animated = s.isTerminal()
	if s.animated {
		s.stop = make(chan struct{})
		s.done = make(chan struct{})
		s.renderLocked()
		go s.loop()
		return
	}
	fmt.Fprintf(s.Out, "%s\n", label)
}

// SetLabel renders a phase transition: the animated form redraws the
// current line carrying the new label; the plain form prints it as
// the next line. After Stop it writes nothing.
func (s *Spinner) SetLabel(label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return
	}
	s.relabelLocked(label)
}

func (s *Spinner) relabelLocked(label string) {
	if s.label == label {
		return
	}
	s.label = label
	if s.animated {
		s.renderLocked()
		return
	}
	fmt.Fprintf(s.Out, "%s\n", label)
}

// Stop ends the spinner and clears its line BEFORE the caller prints
// any result or error: the loop's stop channel closes, the animated
// line is erased under the same mutex no frame can slip past, and the
// loop goroutine is joined before Stop returns. Idempotent: a second
// Stop (a caller's defer after an explicit Stop) writes nothing.
func (s *Spinner) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	var done chan struct{}
	if s.animated {
		done = s.done
		close(s.stop)
		fmt.Fprint(s.Out, clearLine)
	}
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

// tick advances one frame; the loop calls it per interval, and tests
// call it directly for a deterministic frame sequence.
func (s *Spinner) tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || !s.animated {
		return
	}
	s.frame++
	s.renderLocked()
}

func (s *Spinner) renderLocked() {
	frames := s.frames()
	fmt.Fprintf(s.Out, "%s%s %s", clearLine, frames[s.frame%len(frames)], s.label)
}

// loop is the single frame goroutine Start launched. It leaves the
// ticker stopped and done closed behind it on every exit path, so
// nothing outlives Stop.
func (s *Spinner) loop() {
	defer close(s.done)
	ticker := time.NewTicker(s.interval())
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.tick()
		case <-s.stop:
			return
		}
	}
}
