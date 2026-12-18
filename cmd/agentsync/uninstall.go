package main

// The uninstall commands: "orchestra uninstall opencode --global",
// "orchestra uninstall claude --global", and "orchestra uninstall cli"
// — the reverse surfaces of the installers and the updater, each
// opt-in, single-target, and backup-only: recorded agent files (or the
// one managed command link) are MOVED into a unique backup directory,
// never deleted, and nothing else on the machine is ever read for
// changes or written — no skills, no plugins, no configuration, no
// prior backups, no PATH, no shell startup files, and never Claude
// Code's settings.json.
//
// Every real run is confirmed by a human on the terminal: the plan is
// printed in full first, and only the literal word "yes" proceeds —
// anything else, including a ctrl-d, cancels with exit 0, none of
// THIS run's writes applied (the interactive menu can reach these
// handlers after earlier operations already wrote, so no claim is
// ever made about the whole session). A dry run prints the same plan
// and writes nothing, no terminal needed. Exit codes: 0 success, no-op,
// or cancellation; 1 any refusal or operational failure; 2 usage
// error.

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"agentkit/internal/claudeinstall"
	"agentkit/internal/installmanifest"
	"agentkit/internal/opencodeinstall"
	"agentkit/internal/orchestraupdate"
	"agentkit/internal/uninstall"
)

// runUninstall handles "orchestra uninstall <target>": exactly one
// target per invocation, exactly one of the three uninstall surfaces.
func runUninstall(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usageText)
		return 2
	}
	target := args[0]
	switch target {
	case "opencode", "claude":
		fs := flag.NewFlagSet("uninstall "+target, flag.ExitOnError)
		global := fs.Bool("global", false, "required: uninstall from the harness's global / user-level configuration only")
		dryRun := fs.Bool("dry-run", false, "print the full plan and write nothing")
		// ExitOnError exits the process on a parse error, so Parse
		// never returns a non-nil error here.
		_ = fs.Parse(args[1:])
		if fs.NArg() != 0 {
			fmt.Fprintf(os.Stderr, "orchestra uninstall %s: unexpected argument %q\n", target, fs.Arg(0))
			return 2
		}
		if !*global {
			if target == "opencode" {
				fmt.Fprint(os.Stderr, "orchestra uninstall opencode: --global is required: the only supported scope is OpenCode global\nconfiguration, and project configuration is never touched.\n\n")
			} else {
				fmt.Fprint(os.Stderr, "orchestra uninstall claude: --global is required: the only supported scope is Claude Code user-level\nconfiguration, and project configuration is never touched.\n\n")
			}
			return 2
		}
		return uninstallHarness(target, *dryRun, confirmUninstall)
	case "cli":
		fs := flag.NewFlagSet("uninstall cli", flag.ExitOnError)
		dryRun := fs.Bool("dry-run", false, "print the full plan and write nothing")
		// ExitOnError exits the process on a parse error, so Parse
		// never returns a non-nil error here.
		_ = fs.Parse(args[1:])
		if fs.NArg() != 0 {
			fmt.Fprintf(os.Stderr, "orchestra uninstall cli: unexpected argument %q\n", fs.Arg(0))
			return 2
		}
		return uninstallCLI(*dryRun, confirmUninstall)
	default:
		fmt.Fprintf(os.Stderr, "orchestra uninstall: unknown target %q; supported targets are: opencode, claude, cli\n\n", target)
		fmt.Fprint(os.Stderr, usageText)
		return 2
	}
}

// uninstallConfirm asks the user to confirm one uninstall plan whose
// summary text is prompt. The CLI implementation reads a literal "yes"
// from the terminal; the interactive menu substitutes its huh confirm.
// An error is an operational failure (exit 1); (false, nil) is a clean
// cancellation (exit 0, nothing written).
type uninstallConfirm func(prompt string) (bool, error)

// uninstallHarness runs one harness uninstall: Prepare computes and
// describes everything read-only, the plan prints in full, the confirm
// seam asks, and Apply re-verifies the world before the first rename.
func uninstallHarness(target string, dryRun bool, confirm uninstallConfirm) int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra uninstall %s: the home directory cannot be determined: %v\n", target, err)
		return 1
	}
	harness := installmanifest.HarnessOpencode
	root, err := opencodeinstall.GlobalRoot(os.Getenv("XDG_CONFIG_HOME"), home)
	if target == "claude" {
		harness = installmanifest.HarnessClaude
		root, err = claudeinstall.GlobalRoot(home)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra uninstall %s: %v\n", target, err)
		return 1
	}
	opts := uninstall.Options{Harness: harness, Root: root}
	plan, err := uninstall.Prepare(opts)
	if err != nil {
		printUninstallError("orchestra uninstall "+target, err)
		return 1
	}
	fmt.Print(plan.Describe())
	if dryRun {
		fmt.Println("dry-run: nothing was written")
		return 0
	}
	if plan.Noop() {
		fmt.Println("nothing to uninstall: no recorded agent file is present")
		return 0
	}
	confirmed, err := confirm(plan.Summary())
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra uninstall %s: %v\n", target, err)
		return 1
	}
	if !confirmed {
		// The interactive menu reaches this handler too, so the line
		// scopes the claim to THIS operation — earlier completed menu
		// operations keep their writes.
		fmt.Println(cancelledLine)
		return 0
	}
	res, err := uninstall.Apply(opts, plan)
	if err != nil {
		printUninstallError("orchestra uninstall "+target, err)
		return 1
	}
	fmt.Print(res.Describe())
	return 0
}

// uninstallCLI runs the command-link uninstall over the same
// plan-print-confirm-apply shape as the harness flows.
func uninstallCLI(dryRun bool, confirm uninstallConfirm) int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra uninstall cli: the home directory cannot be determined: %v\n", err)
		return 1
	}
	plan, err := orchestraupdate.PrepareLinkUninstall(orchestraupdate.LinkUninstallOptions{Home: home})
	if err != nil {
		printUninstallError("orchestra uninstall cli", err)
		return 1
	}
	fmt.Print(plan.Describe())
	if dryRun {
		fmt.Println("dry-run: nothing was written")
		return 0
	}
	if plan.Noop() {
		fmt.Printf("nothing to uninstall: no orchestra command link exists at %s\n", plan.LinkPath)
		return 0
	}
	prompt := fmt.Sprintf("Move the command link %s into a new unique directory under %s.\nThe managed bundles under ~/opt are kept, never deleted; no disk is reclaimed. PATH and shell startup files are never touched. Type yes to continue: ", plan.LinkPath, plan.BackupBase)
	confirmed, err := confirm(prompt)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra uninstall cli: %v\n", err)
		return 1
	}
	if !confirmed {
		// Same scoped claim as the harness flows: this operation
		// wrote nothing; earlier completed menu operations keep
		// their writes.
		fmt.Println(cancelledLine)
		return 0
	}
	res, err := orchestraupdate.ApplyLinkUninstall(orchestraupdate.LinkUninstallOptions{Home: home}, plan)
	if err != nil {
		printUninstallError("orchestra uninstall cli", err)
		return 1
	}
	fmt.Print(res.Describe())
	return 0
}

// confirmUninstall asks on the real terminal: the full summary prints,
// and only the literal word yes proceeds — anything else, including a
// ctrl-d on an empty line, cancels with nothing written. A stdin or
// stdout that is not an interactive terminal never even asks: a real
// uninstall requires a human confirmation, so the run fails closed
// instead of guessing.
func confirmUninstall(prompt string) (bool, error) {
	if !stdinIsTTY() || !stdoutIsTTY() {
		return false, errors.New("an interactive terminal is required to confirm a real uninstall (stdin/stdout is not a TTY); nothing was written — rerun from a terminal, or pass --dry-run to preview")
	}
	fmt.Println()
	fmt.Print(prompt)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return false, nil
	}
	return strings.TrimSpace(line) == "yes", nil
}

// stdoutIsTTY reports whether stdout is an interactive terminal.
func stdoutIsTTY() bool {
	info, err := os.Stdout.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice) != 0
}

// printUninstallError reports a failed uninstall. Reasons are listed
// one per line, mirroring the other commands' error reporting; the
// uninstall packages never quote file contents, so error output cannot
// leak configuration or secret material.
func printUninstallError(prefix string, err error) {
	switch typed := err.(type) {
	case *uninstall.RefusedError:
		fmt.Fprintf(os.Stderr, "%s: %s\n", prefix, typed.Error())
		for _, reason := range typed.Reasons {
			fmt.Fprintf(os.Stderr, "  - %s\n", reason)
		}
	case *orchestraupdate.RefusedError:
		fmt.Fprintf(os.Stderr, "%s: %s\n", prefix, typed.Error())
		for _, reason := range typed.Reasons {
			fmt.Fprintf(os.Stderr, "  - %s\n", reason)
		}
	default:
		fmt.Fprintf(os.Stderr, "%s: %v\n", prefix, err)
	}
}
