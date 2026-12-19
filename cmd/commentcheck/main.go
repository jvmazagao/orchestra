// Command commentcheck scans Go sources for comments that violate the
// kit's comment policy and prints one JSONL record per line on stdout:
// findings carry "file", "ruleId", "line", and "message", while scan
// errors (unreadable, unparseable, or out-of-scope roots) are emitted
// as {"error":{...}} records so machine consumers can tell them apart
// without trusting the exit code, and the same errors are mirrored to
// stderr as plain JSONL for direct reading. Errors outrank findings in
// the exit code (0 clean, 1 findings, 2 errors); `go run` wraps every
// nonzero program exit into its own exit 1, so consumers of the go-run
// lane rely on the records instead. Scan roots must name paths inside
// the working directory without symlinked components, and an explicit
// file root must be a .go file. It is internal tooling for
// make ast-check, not part of the orchestra CLI.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"agentkit/internal/commentpolicy"
)

const (
	exitOK       = 0
	exitFindings = 1
	exitErrors   = 2

	defaultRoots = "cmd,internal"
)

type errorRecord struct {
	Error commentpolicy.ScanError `json:"error"`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("commentcheck", flag.ContinueOnError)
	flags.SetOutput(stderr)
	roots := flags.String(
		"roots",
		defaultRoots,
		"comma-separated .go files or directories under the working directory to scan; symlinked path components are rejected",
	)
	if err := flags.Parse(args); err != nil {
		return exitErrors
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "unexpected argument: %s\n", flags.Arg(0))
		return exitErrors
	}
	scanRoots := splitRoots(*roots)
	if len(scanRoots) == 0 {
		fmt.Fprintln(stderr, "no scan roots given")
		return exitErrors
	}
	findings, errs := commentpolicy.Scan(scanRoots)
	encoder := json.NewEncoder(stdout)
	for _, finding := range findings {
		if err := encoder.Encode(finding); err != nil {
			fmt.Fprintf(stderr, "failed to encode finding: %v\n", err)
			return exitErrors
		}
	}
	for _, scanErr := range errs {
		if err := encoder.Encode(errorRecord{Error: scanErr}); err != nil {
			fmt.Fprintf(stderr, "failed to encode scan error: %v\n", err)
			return exitErrors
		}
	}
	errorEncoder := json.NewEncoder(stderr)
	for _, scanErr := range errs {
		if err := errorEncoder.Encode(scanErr); err != nil {
			fmt.Fprintf(stderr, "failed to encode scan error: %v\n", err)
			return exitErrors
		}
	}
	switch {
	case len(errs) > 0:
		return exitErrors
	case len(findings) > 0:
		return exitFindings
	default:
		return exitOK
	}
}

func splitRoots(value string) []string {
	var roots []string
	for _, root := range strings.Split(value, ",") {
		root = strings.TrimSpace(root)
		if root != "" {
			roots = append(roots, root)
		}
	}
	return roots
}
