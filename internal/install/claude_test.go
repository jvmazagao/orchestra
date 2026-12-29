package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentkit/internal/claudeinstall"
	"agentkit/internal/skillselection"
)

func TestClaudeInstallerNormalizesKitInvalid(t *testing.T) {
	_, err := ClaudeInstaller{}.Install(Request{KitRoot: t.TempDir(), GlobalRoot: t.TempDir(), ProjectDir: t.TempDir(), DryRun: true})
	if err == nil {
		t.Fatal("an empty kit directory must fail validation")
	}
	var invalid *claudeinstall.KitInvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("the boundary error must keep the engine's KitInvalidError reachable, got %v", err)
	}
	var boundary *Error
	if !errors.As(err, &boundary) {
		t.Fatalf("the adapter must return the normalized error, got %v", err)
	}
	if boundary.Prefix != "orchestra claude" {
		t.Errorf("prefix = %q, want %q", boundary.Prefix, "orchestra claude")
	}
	if len(boundary.Details) == 0 {
		t.Error("the kit's validation problems must surface as detail lines")
	}
}

func TestClaudeInstallerGenericErrorKeepsMessage(t *testing.T) {
	_, err := ClaudeInstaller{}.Install(Request{GlobalRoot: t.TempDir()})
	var boundary *Error
	if !errors.As(err, &boundary) {
		t.Fatalf("the adapter must return the normalized error, got %v", err)
	}
	if boundary.Prefix != "orchestra claude" {
		t.Errorf("prefix = %q, want %q", boundary.Prefix, "orchestra claude")
	}
	if len(boundary.Details) != 0 {
		t.Errorf("details = %v, want none for a plain failure", boundary.Details)
	}
	if want := "claudeinstall: kit root is required"; boundary.Error() != want {
		t.Errorf("Error() = %q, want %q", boundary.Error(), want)
	}
}

func TestClaudeInstallerDryRunMapsACompletePlan(t *testing.T) {
	res, err := ClaudeInstaller{}.Install(Request{
		KitRoot:    "../..",
		GlobalRoot: t.TempDir(),
		ProjectDir: t.TempDir(),
		DryRun:     true,
	})
	if err != nil {
		t.Fatalf("dry run against the repository kit: %v", err)
	}
	if !res.DryRun {
		t.Error("DryRun = false, want true")
	}
	if res.Preview.Agents != 8 {
		t.Errorf("Preview.Agents = %d, want all 8 fixed agents", res.Preview.Agents)
	}
	if res.Preview.Skills != len(skillselection.IDs) {
		t.Errorf("Preview.Skills = %d, want the legacy default's whole catalog of %d", res.Preview.Skills, len(skillselection.IDs))
	}
	if len(res.SkippedLines) != 0 {
		t.Errorf("SkippedLines = %v, want none on a fresh global root", res.SkippedLines)
	}
	if !res.Complete {
		t.Error("Complete = false, want true on a fresh global root")
	}
	if len(res.DryRunNotes) != 0 {
		t.Errorf("DryRunNotes = %v, want none for a complete plan", res.DryRunNotes)
	}
	if len(res.CompletionLines) != 2 || res.CompletionLines[0] != "install complete: Claude Code user-level configuration now serves the kit" {
		t.Errorf("CompletionLines = %v, want the two Claude completion lines", res.CompletionLines)
	}
	if !strings.Contains(res.Description, "agents (8)") {
		t.Errorf("Description must carry the engine's full plan text:\n%s", res.Description)
	}
}

func TestClaudeInstallerPartialRunMapsSkippedDetail(t *testing.T) {
	globalRoot := filepath.Join(t.TempDir(), "claude")
	if err := os.Symlink(t.TempDir(), globalRoot); err != nil {
		t.Fatal(err)
	}
	res, err := ClaudeInstaller{}.Install(Request{
		KitRoot:    "../..",
		GlobalRoot: globalRoot,
		ProjectDir: t.TempDir(),
		DryRun:     false,
	})
	if err != nil {
		t.Fatalf("an unsafe anchor is a best-effort skip, not an error: %v", err)
	}
	if res.Complete {
		t.Fatal("a symlinked global root must map to an incomplete result")
	}
	if res.Preview.Agents != 0 || res.Preview.Skills != 0 {
		t.Errorf("preview counts = %d agents / %d skills, want 0/0 under an unsafe anchor", res.Preview.Agents, res.Preview.Skills)
	}
	if res.Written != 0 || res.Backups != 0 {
		t.Errorf("written/backups = %d/%d, want 0/0", res.Written, res.Backups)
	}
	if len(res.SkippedLines) != 8+len(skillselection.IDs) {
		t.Fatalf("SkippedLines holds %d lines, want one per agent (8) and per starter skill (%d)", len(res.SkippedLines), len(skillselection.IDs))
	}
	if !strings.HasPrefix(res.SkippedLines[0], "SKIPPED agent ") {
		t.Errorf("first skipped line = %q, want an agent skip", res.SkippedLines[0])
	}
	if res.PartialLines[0] != "PARTIAL / INCOMPLETE: Claude Code user-level configuration does not yet serve the full kit" {
		t.Errorf("partial headline = %q", res.PartialLines[0])
	}
	summary := strings.Join(res.PartialLines, "\n")
	if !strings.Contains(summary, "skipped agents (left untouched): ") {
		t.Error("the partial summary must list the skipped agents")
	}
	if !strings.Contains(summary, "skipped skills (left untouched): ") {
		t.Error("the partial summary must list every skipped skill, unselected ones included")
	}
	if last := res.PartialLines[len(res.PartialLines)-1]; !strings.HasPrefix(last, "exit 0 is this install's requested best-effort behavior") {
		t.Errorf("partial tail = %q, want the exit-0 explanation", last)
	}

	dry, err := ClaudeInstaller{}.Install(Request{
		KitRoot:    "../..",
		GlobalRoot: globalRoot,
		ProjectDir: t.TempDir(),
		DryRun:     true,
	})
	if err != nil {
		t.Fatalf("dry run against the unsafe anchor: %v", err)
	}
	if len(dry.DryRunNotes) != 1 || !strings.HasPrefix(dry.DryRunNotes[0], "a real run from this exact state would be PARTIAL / INCOMPLETE") {
		t.Errorf("DryRunNotes = %v, want the single PARTIAL / INCOMPLETE note", dry.DryRunNotes)
	}
}
