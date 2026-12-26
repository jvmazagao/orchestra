package main

import (
	"fmt"

	"agentkit/internal/claudeinstall"
	"agentkit/internal/opencodeinstall"
)

func printPreview(agents, skills int, root string) {
	fmt.Printf("%d agents and %d skills will be written to %s; replaced files are backed up first\n", agents, skills, root)
}

func printCounts(written, backups int, root string) {
	fmt.Printf("%d files written, %d backups kept under %s\n", written, backups, root)
}

func printWarnings(warnings []string) {
	for _, warning := range warnings {
		fmt.Printf("warning: %s\n", warning)
	}
}

func claudePreview(p *claudeinstall.Plan) {
	agents, skills := 0, 0
	for _, a := range p.Agents {
		if a.Skipped() {
			fmt.Printf("SKIPPED agent %s: %s\n", a.ID, a.Reason)
		} else {
			agents++
		}
	}
	for _, s := range p.Skills {
		switch {
		case !s.Selected:
		case s.Skipped():
			fmt.Printf("SKIPPED skill %s: %s\n", s.ID, s.Reason)
		default:
			skills++
		}
	}
	printPreview(agents, skills, p.GlobalRoot)
}

func opencodePreview(p *opencodeinstall.Plan) {
	agents, skills := 0, 0
	for _, a := range p.Agents {
		if a.Action != opencodeinstall.AgentNone {
			agents++
		}
	}
	for _, s := range p.Skills {
		if s.Selected && !s.Preserve {
			skills++
		}
	}
	printPreview(agents, skills, p.GlobalRoot)
}
