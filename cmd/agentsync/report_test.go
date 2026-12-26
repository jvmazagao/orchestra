package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func stdoutOf(t *testing.T, run func() int) string {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = write
	defer func() { os.Stdout = old }()
	done := make(chan string)
	go func() {
		out, _ := io.ReadAll(read)
		done <- string(out)
	}()
	code := run()
	write.Close()
	out := <-done
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	return out
}

func TestClaudeInstallOutputListsThePlanOnlyOnDryRun(t *testing.T) {
	global := t.TempDir()
	run := func(dryRun, menu bool) string {
		return stdoutOf(t, func() int { return claudeInstallCore("../..", global, dryRun, menu, nil) })
	}
	if out := run(true, false); !strings.Contains(out, "agents (") {
		t.Errorf("--dry-run must print the full plan:\n%s", out)
	}
	for _, out := range []string{run(true, true), run(false, true), run(false, false)} {
		for _, listing := range []string{"agents (", "wrote ", "backup kept at"} {
			if strings.Contains(out, listing) {
				t.Errorf("output still lists %q:\n%s", listing, out)
			}
		}
	}
}
