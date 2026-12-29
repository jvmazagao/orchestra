package install

import (
	"errors"
	"strings"
	"testing"

	"agentkit/internal/opencodeinstall"
)

func TestOpenCodeInstallerNormalizesRefusal(t *testing.T) {
	_, err := OpenCodeInstaller{}.Install(Request{
		KitRoot:    "../..",
		GlobalRoot: t.TempDir(),
		ProjectDir: t.TempDir(),
		DryRun:     true,
	})
	if err == nil {
		t.Fatal("new agents without model choices must refuse the run")
	}
	var refused *opencodeinstall.RefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("the boundary error must keep the engine's RefusedError reachable, got %v", err)
	}
	var boundary *Error
	if !errors.As(err, &boundary) {
		t.Fatalf("the adapter must return the normalized error, got %v", err)
	}
	if boundary.Prefix != "orchestra opencode" {
		t.Errorf("prefix = %q, want %q", boundary.Prefix, "orchestra opencode")
	}
	if len(boundary.Details) == 0 {
		t.Error("the refusal reasons must surface as detail lines")
	}
}

func TestOpenCodeInstallerResultMappingCountsWritesBackupsAndPreview(t *testing.T) {
	plan := &opencodeinstall.Plan{
		KitRoot:    t.TempDir(),
		GlobalRoot: t.TempDir(),
		Agents: []*opencodeinstall.AgentPlan{
			{ID: "maestro", Action: opencodeinstall.AgentCreate},
			{ID: "scout", Action: opencodeinstall.AgentReplace},
			{ID: "ranger", Action: opencodeinstall.AgentNone},
		},
		Skills: []*opencodeinstall.SkillPlan{
			{ID: "context-task", Selected: true},
			{ID: "react", Selected: true, Preserve: true},
			{ID: "go", Selected: false},
		},
	}
	res := &opencodeinstall.Result{
		Plan:             plan,
		Written:          []string{"one", "two", "three"},
		Replaced:         []string{"four"},
		AgentBackupPaths: []string{"bk-one", "bk-two"},
		BackupPath:       "bk-three",
	}
	out := OpenCodeInstaller{}.report(res)
	if out.Written != 4 {
		t.Errorf("Written = %d, want 3 written + 1 replaced", out.Written)
	}
	if out.Backups != 3 {
		t.Errorf("Backups = %d, want 2 agent backups plus the config backup", out.Backups)
	}
	if out.Preview.Agents != 2 {
		t.Errorf("Preview.Agents = %d, want the create and replace plans only", out.Preview.Agents)
	}
	if out.Preview.Skills != 1 {
		t.Errorf("Preview.Skills = %d, want the one selected skill that is not preserved", out.Preview.Skills)
	}
	if len(out.SkippedLines) != 0 {
		t.Errorf("SkippedLines = %v, want none", out.SkippedLines)
	}
	if !out.Complete || len(out.PartialLines) != 0 {
		t.Error("an OpenCode install result is always complete")
	}
	if len(out.CompletionLines) != 1 || out.CompletionLines[0] != "install complete: OpenCode V2 global configuration now serves the kit" {
		t.Errorf("CompletionLines = %v, want the single OpenCode completion line", out.CompletionLines)
	}
	if !strings.Contains(out.Description, "agents (3)") {
		t.Errorf("Description must carry the engine's full plan text:\n%s", out.Description)
	}
}
