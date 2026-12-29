package install

import (
	"fmt"
	"strings"

	"agentkit/internal/claudeinstall"
)

type ClaudeInstaller struct{}

func (c ClaudeInstaller) Install(req Request) (Result, error) {
	res, err := claudeinstall.Run(claudeinstall.Options{
		KitRoot:    req.KitRoot,
		GlobalRoot: req.GlobalRoot,
		ProjectDir: req.ProjectDir,
		DryRun:     req.DryRun,
		Skills:     req.Skills,
	})
	if err != nil {
		return Result{}, c.failure(err)
	}
	return c.report(res), nil
}

func (c ClaudeInstaller) failure(err error) error {
	boundary := &Error{Prefix: "orchestra claude", Cause: err}
	switch typed := err.(type) {
	case *claudeinstall.KitInvalidError:
		for _, problem := range typed.Problems {
			boundary.Details = append(boundary.Details, fmt.Sprintf("%v", problem))
		}
	case *claudeinstall.RefusedError:
		boundary.Details = append(boundary.Details, typed.Reasons...)
	}
	return boundary
}

func (c ClaudeInstaller) report(res *claudeinstall.Result) Result {
	out := Result{
		DryRun:      res.DryRun,
		Description: res.Plan.Describe(),
		Warnings:    res.Plan.Warnings,
		Written:     len(res.Written),
		Backups:     len(res.Backups),
		Complete:    res.Plan.Complete(),
	}
	for _, a := range res.Plan.Agents {
		if a.Skipped() {
			out.SkippedLines = append(out.SkippedLines, fmt.Sprintf("SKIPPED agent %s: %s", a.ID, a.Reason))
			continue
		}
		out.Preview.Agents++
	}
	for _, s := range res.Plan.Skills {
		switch {
		case !s.Selected:
		case s.Skipped():
			out.SkippedLines = append(out.SkippedLines, fmt.Sprintf("SKIPPED skill %s: %s", s.ID, s.Reason))
		default:
			out.Preview.Skills++
		}
	}
	if out.Complete {
		out.CompletionLines = []string{
			"install complete: Claude Code user-level configuration now serves the kit",
			"invoke explicitly, e.g.: claude --agent maestro (no default agent is configured; Claude Code documents no default_agent equivalent)",
		}
		return out
	}
	out.PartialLines = []string{"PARTIAL / INCOMPLETE: Claude Code user-level configuration does not yet serve the full kit"}
	var skippedAgents, skippedSkills []string
	for _, a := range res.Plan.Agents {
		if a.Skipped() {
			skippedAgents = append(skippedAgents, a.ID)
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Skipped() {
			skippedSkills = append(skippedSkills, s.ID)
		}
	}
	if len(skippedAgents) > 0 {
		out.PartialLines = append(out.PartialLines, fmt.Sprintf("skipped agents (left untouched): %s", strings.Join(skippedAgents, ", ")))
	}
	if len(skippedSkills) > 0 {
		out.PartialLines = append(out.PartialLines, fmt.Sprintf("skipped skills (left untouched): %s", strings.Join(skippedSkills, ", ")))
	}
	out.PartialLines = append(out.PartialLines, "exit 0 is this install's requested best-effort behavior, NOT completion: resolve the SKIPPED reasons above (they name the exact paths), then rerun")
	if res.DryRun {
		out.DryRunNotes = []string{"a real run from this exact state would be PARTIAL / INCOMPLETE: the SKIPPED items above would be left untouched (best-effort policy, exit 0 — never reported as complete)"}
	}
	return out
}
