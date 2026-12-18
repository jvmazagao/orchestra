package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentkit/internal/commentpolicy"
)

func writeGoFile(t *testing.T, path, source string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func decodeRecord(t *testing.T, line string) map[string]any {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal([]byte(line), &record); err != nil {
		t.Fatalf("decode JSONL record %q: %v", line, err)
	}
	return record
}

func stdoutLines(t *testing.T, stdout *bytes.Buffer) []string {
	t.Helper()
	out := stdout.String()
	if out == "" {
		return nil
	}
	if !strings.HasSuffix(out, "\n") {
		t.Fatalf("stdout does not end with a newline: %q", out)
	}
	return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
}

func decodeErrorRecord(t *testing.T, line string) map[string]any {
	t.Helper()
	record := decodeRecord(t, line)
	inner, ok := record["error"].(map[string]any)
	if !ok {
		t.Fatalf("record %q has no error object", line)
	}
	return inner
}

func TestCleanScanExitsZero(t *testing.T) {
	t.Chdir(t.TempDir())
	writeGoFile(t, "ok.go", "//go:build linux\n\npackage ok\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", "."}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

func TestFindingIsJSONL(t *testing.T) {
	t.Chdir(t.TempDir())
	writeGoFile(t, "one.go", "package one\n\n// bad\nfunc F() {}\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", "."}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	lines := stdoutLines(t, &stdout)
	if len(lines) != 1 {
		t.Fatalf("stdout records = %d, want 1: %q", len(lines), stdout.String())
	}
	finding := decodeRecord(t, lines[0])
	if finding["file"] != "one.go" {
		t.Errorf("file = %v, want one.go", finding["file"])
	}
	if finding["ruleId"] != commentpolicy.RuleID {
		t.Errorf("ruleId = %v, want %q", finding["ruleId"], commentpolicy.RuleID)
	}
	if finding["line"] != float64(3) {
		t.Errorf("line = %v, want 3", finding["line"])
	}
	message, ok := finding["message"].(string)
	if !ok || message == "" {
		t.Errorf("message = %v, want non-empty", finding["message"])
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

func TestScanErrorRecordIsEmittedOnStdoutAndMirroredToStderr(t *testing.T) {
	t.Chdir(t.TempDir())
	writeGoFile(t, "broken.go", "package \nfunc (\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", "."}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	lines := stdoutLines(t, &stdout)
	if len(lines) != 1 {
		t.Fatalf("stdout records = %d, want 1: %q", len(lines), stdout.String())
	}
	errRecord := decodeErrorRecord(t, lines[0])
	if errRecord["file"] != "broken.go" {
		t.Errorf("error file = %v, want broken.go", errRecord["file"])
	}
	message, _ := errRecord["message"].(string)
	if !strings.Contains(message, "parse: ") {
		t.Errorf("error message = %v, want a parse error", errRecord["message"])
	}
	if !strings.Contains(stderr.String(), "broken.go") {
		t.Errorf("stderr = %q, want the stderr mirror with the failing file", stderr.String())
	}
}

func TestMissingRootFailsClosed(t *testing.T) {
	t.Chdir(t.TempDir())
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", "nope"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	lines := stdoutLines(t, &stdout)
	if len(lines) != 1 {
		t.Fatalf("stdout records = %d, want 1: %q", len(lines), stdout.String())
	}
	errRecord := decodeErrorRecord(t, lines[0])
	if errRecord["file"] != "nope" {
		t.Errorf("error file = %v, want nope", errRecord["file"])
	}
	if !strings.Contains(stderr.String(), "nope") {
		t.Errorf("stderr = %q, want the missing root", stderr.String())
	}
	if !strings.Contains(stderr.String(), `"file"`) {
		t.Errorf("stderr = %q, want a JSONL scan error", stderr.String())
	}
}

func TestErrorsOutrankFindings(t *testing.T) {
	t.Chdir(t.TempDir())
	writeGoFile(t, "violating.go", "package v\n\n// bad\nfunc F() {}\n")
	writeGoFile(t, "broken.go", "package \n")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", "."}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	out := stdout.String()
	if !strings.Contains(out, `"ruleId":"`+commentpolicy.RuleID+`"`) {
		t.Errorf("stdout = %q, want the finding to still stream", out)
	}
	if !strings.Contains(out, `"error"`) {
		t.Errorf("stdout = %q, want the error record on stdout", out)
	}
	if stderr.Len() == 0 {
		t.Error("stderr is empty, want the error mirror")
	}
}

func TestRootSymlinkIsRejected(t *testing.T) {
	t.Chdir(t.TempDir())
	writeGoFile(t, "real.go", "package real\n\n// bad\nfunc F() {}\n")
	if err := os.Symlink("real.go", "link.go"); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", "link.go"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (root symlinks are rejected)", code)
	}
	lines := stdoutLines(t, &stdout)
	if len(lines) != 1 {
		t.Fatalf("stdout records = %d, want 1: %q", len(lines), stdout.String())
	}
	errRecord := decodeErrorRecord(t, lines[0])
	if errRecord["file"] != "link.go" {
		t.Errorf("error file = %v, want link.go", errRecord["file"])
	}
}

func TestNonGoFileRootIsRefused(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("SECRET=do-not-read\n"), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", ".env"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	lines := stdoutLines(t, &stdout)
	if len(lines) != 1 {
		t.Fatalf("stdout records = %d, want 1: %q", len(lines), stdout.String())
	}
	errRecord := decodeErrorRecord(t, lines[0])
	if errRecord["file"] != ".env" {
		t.Errorf("error file = %v, want .env", errRecord["file"])
	}
	message, _ := errRecord["message"].(string)
	if !strings.Contains(message, ".go") {
		t.Errorf("error message = %v, want a .go-only refusal", errRecord["message"])
	}
}

func TestRootOutsideWorkingDirectoryIsRejected(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, root := range []string{"../outside", "/definitely/not/inside"} {
		var stdout, stderr bytes.Buffer
		code := run([]string{"-roots", root}, &stdout, &stderr)
		if code != 2 {
			t.Fatalf("exit code = %d, want 2 for root %q", code, root)
		}
		lines := stdoutLines(t, &stdout)
		if len(lines) != 1 {
			t.Fatalf("stdout records = %d, want 1 for root %q: %q", len(lines), root, stdout.String())
		}
		errRecord := decodeErrorRecord(t, lines[0])
		if errRecord["file"] != root {
			t.Errorf("error file = %v, want %q", errRecord["file"], root)
		}
		message, _ := errRecord["message"].(string)
		if !strings.Contains(message, "outside the working directory") {
			t.Errorf("error message = %v for root %q", errRecord["message"], root)
		}
	}
}

func TestSymlinkEntriesInsideARootAreSkipped(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	outside := t.TempDir()
	writeGoFile(t, filepath.Join(outside, "bad.go"), "package bad\n\n// bad\nfunc F() {}\n")
	if err := os.Symlink(filepath.Join(outside, "bad.go"), "linked.go"); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	writeGoFile(t, "ok.go", "package ok\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", "."}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (symlinked entries are not scanned)", code)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

func TestMultipleRootsAreScanned(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("first", 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Mkdir("second", 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeGoFile(t, filepath.Join("first", "one.go"), "package one\n\n// bad\nfunc F() {}\n")
	writeGoFile(t, filepath.Join("second", "two.go"), "package two\n\n// bad\nfunc G() {}\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", "first,second"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	lines := stdoutLines(t, &stdout)
	if len(lines) != 2 {
		t.Fatalf("stdout records = %d, want 2: %q", len(lines), stdout.String())
	}
	files := map[string]bool{}
	for _, line := range lines {
		finding := decodeRecord(t, line)
		files[finding["file"].(string)] = true
	}
	if !files[filepath.Join("first", "one.go")] || !files[filepath.Join("second", "two.go")] {
		t.Errorf("finding files = %v, want one from each root", files)
	}
}

func TestUnexpectedPositionalArgumentRejected(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", ".", "extra"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "unexpected argument") {
		t.Errorf("stderr = %q, want a rejection message", stderr.String())
	}
}

func TestEmptyRootsRejected(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-roots", ""}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "no scan roots given") {
		t.Errorf("stderr = %q, want a rejection message", stderr.String())
	}
}

func TestUnknownFlagRejected(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-nope"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stderr.Len() == 0 {
		t.Error("stderr is empty, want a flag error")
	}
}
