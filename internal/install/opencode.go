package install

import (
	"fmt"

	"agentkit/internal/opencodeinstall"
)

type OpenCodeInstaller struct {
	Models map[string]string
}

func (o OpenCodeInstaller) Install(req Request) (Result, error) {
	res, err := opencodeinstall.Run(opencodeinstall.Options{
		KitRoot:    req.KitRoot,
		GlobalRoot: req.GlobalRoot,
		ProjectDir: req.ProjectDir,
		DryRun:     req.DryRun,
		Models:     o.Models,
		Skills:     req.Skills,
	})
	if err != nil {
		return Result{}, o.failure(err)
	}
	return o.report(res), nil
}

func (o OpenCodeInstaller) failure(err error) error {
	boundary := &Error{Prefix: "orchestra opencode", Cause: err}
	switch typed := err.(type) {
	case *opencodeinstall.KitInvalidError:
		for _, problem := range typed.Problems {
			boundary.Details = append(boundary.Details, fmt.Sprintf("%v", problem))
		}
	case *opencodeinstall.RefusedError:
		boundary.Details = append(boundary.Details, typed.Reasons...)
	}
	return boundary
}

func (o OpenCodeInstaller) report(res *opencodeinstall.Result) Result {
	backups := len(res.AgentBackupPaths)
	if res.BackupPath != "" {
		backups++
	}
	out := Result{
		DryRun:          res.DryRun,
		Description:     res.Plan.Describe(),
		Warnings:        res.Plan.Warnings,
		Written:         len(res.Written) + len(res.Replaced),
		Backups:         backups,
		Complete:        true,
		CompletionLines: []string{"install complete: OpenCode V2 global configuration now serves the kit"},
	}
	for _, a := range res.Plan.Agents {
		if a.Action != opencodeinstall.AgentNone {
			out.Preview.Agents++
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Selected && !s.Preserve {
			out.Preview.Skills++
		}
	}
	return out
}
