package main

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

type uninstallConfirm func(prompt string) (bool, error)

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

func stdoutIsTTY() bool {
	info, err := os.Stdout.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice) != 0
}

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
