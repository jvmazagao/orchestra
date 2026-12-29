package main

import (
	"errors"
	"fmt"
	"io"

	"agentkit/internal/install"
)

type installRunner struct {
	installer install.Installer
	stdout    io.Writer
	stderr    io.Writer
}

func (r *installRunner) run(req install.Request, menu bool) int {
	res, err := r.installer.Install(req)
	if err != nil {
		r.printError(err)
		return 1
	}
	if res.DryRun {
		return r.reportDryRun(res, req.GlobalRoot, menu)
	}
	return r.reportApply(res, req.GlobalRoot, menu)
}

func (r *installRunner) reportDryRun(res install.Result, globalRoot string, menu bool) int {
	if menu {
		for _, line := range res.SkippedLines {
			fmt.Fprintln(r.stdout, line)
		}
		printPreview(r.stdout, res.Preview.Agents, res.Preview.Skills, globalRoot)
		printWarnings(r.stdout, res.Warnings)
	} else {
		fmt.Fprintln(r.stdout, res.Description)
	}
	fmt.Fprintln(r.stdout, "dry-run: nothing was written")
	for _, line := range res.DryRunNotes {
		fmt.Fprintln(r.stdout, line)
	}
	return 0
}

func (r *installRunner) reportApply(res install.Result, globalRoot string, menu bool) int {
	printCounts(r.stdout, res.Written, res.Backups, globalRoot)
	if !menu {
		printWarnings(r.stdout, res.Warnings)
		for _, line := range res.SkippedLines {
			fmt.Fprintln(r.stdout, line)
		}
	}
	if res.Complete {
		for _, line := range res.CompletionLines {
			fmt.Fprintln(r.stdout, line)
		}
		return 0
	}
	for _, line := range res.PartialLines {
		fmt.Fprintln(r.stdout, line)
	}
	return 0
}

func (r *installRunner) printError(err error) {
	var boundary *install.Error
	if !errors.As(err, &boundary) {
		fmt.Fprintf(r.stderr, "%v\n", err)
		return
	}
	fmt.Fprintf(r.stderr, "%s: %s\n", boundary.Prefix, boundary.Error())
	for _, detail := range boundary.Details {
		fmt.Fprintf(r.stderr, "  - %s\n", detail)
	}
}

func (r *installRunner) confirmApply(confirm applyConfirm, req install.Request) int {
	return planConfirmApply(confirm, func(dryRun bool) int {
		req.DryRun = dryRun
		return r.run(req, true)
	})
}
