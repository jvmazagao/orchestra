package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"agentkit/internal/spend"
	"agentkit/internal/terminalui"
)

func runEvaluate(args []string) int {
	fs := flag.NewFlagSet("evaluate", flag.ExitOnError)
	project := fs.String("project", "", "substring of the project folder name")
	since := fs.String("since", "", "YYYY-MM-DD (UTC), inclusive")
	maxOver := fs.Float64("max-over", spend.DefaultMaxOver, "highest passing percent of builder requests over 100k")
	_ = fs.Parse(args)
	if fs.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "orchestra evaluate: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if _, err := time.Parse(time.DateOnly, *since); *since != "" && err != nil {
		fmt.Fprintf(os.Stderr, "orchestra evaluate: --since %q is not YYYY-MM-DD\n", *since)
		return 2
	}
	return evaluateCore(os.Stdout, spend.Options{Project: *project, Since: *since}, *maxOver)
}

func evaluateCore(out io.Writer, opts spend.Options, maxOver float64) int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra evaluate: %v\n", err)
		return 1
	}
	opts.Root = filepath.Join(home, ".claude", "projects")
	agents, err := spend.Collect(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra evaluate: %v\n", err)
		return 1
	}
	return spend.Report(out, agents, maxOver)
}

func interactiveEvaluate(ui *terminalui.UI) int {
	days, err := ui.SelectPeriod()
	if err != nil {
		return menuAbort(err)
	}
	since := ""
	if days > 0 {
		since = time.Now().UTC().AddDate(0, 0, 1-days).Format(time.DateOnly)
	}
	evaluateCore(ui.Out, spend.Options{Since: since}, spend.DefaultMaxOver)
	return 0
}
