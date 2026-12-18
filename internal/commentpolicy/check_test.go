package commentpolicy

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRuleIDMatchesRetiredYAMLRule(t *testing.T) {
	if RuleID != "no-go-comments" {
		t.Fatalf("RuleID = %q, want no-go-comments", RuleID)
	}
}

func TestCheck(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []int
	}{
		{
			"comment-free source",
			`package main

func main() {
	sum := 1 + 2
	println(sum)
}
`,
			nil,
		},
		{
			"slashes in string and raw literals are not comments",
			"package main\n\nfunc main() {\n\turl := \"https://example.com/docs//guide\"\n\traw := `raw text // is not a comment either`\n\tprintln(url, raw)\n}\n",
			nil,
		},
		{
			"floating build directive above a blank line",
			`//go:build linux

package main
`,
			nil,
		},
		{
			"generate directive on a function",
			`package main

//go:generate go run gen.go
func main() {}
`,
			nil,
		},
		{
			"noinline directive on a function",
			`package main

//go:noinline
func slow() int { return 1 }
`,
			nil,
		},
		{
			"embed directive on a var",
			`package main

//go:embed data.txt
var data string
`,
			nil,
		},
		{
			"tab after the directive prefix",
			"package main\n\n//go:embed\tdata.txt\nvar tabbed string\n",
			nil,
		},
		{
			"linkname directive",
			`package main

//go:linkname fast runtime.nanotime
func fast() int64 { return 0 }
`,
			nil,
		},
		{
			"cgo_ldflags directive",
			`package main

//go:cgo_ldflags "-lm"
func helper() {}
`,
			nil,
		},
		{
			"bare prefix, nonsense, and unknown directive names",
			`package main

//go:
//go: nonsense
//go:build-extra
func main() {}
`,
			nil,
		},
		{
			"package doc with separator and continuations",
			`// Package kit loads and validates the files that make up an agent kit:
// agentsync.yaml, AGENTS.base.md, roles/*.md, skills/*/SKILL.md, and hooks.yaml.
//
// Phase 1 is validate-only: the package never generates harness-native
// configuration and never executes hooks.
package kit
`,
			nil,
		},
		{
			"package doc on package main",
			`// Package main demonstrates the kit.
package main
`,
			nil,
		},
		{
			"command doc on package main",
			`// Command commentcheck scans Go sources.
package main
`,
			nil,
		},
		{
			"directive inside a qualifying doc group",
			`// Package foo does one thing.
//go:generate go run gen.go
package foo
`,
			nil,
		},
		{
			"ordinary-looking continuation line in a doc group",
			`// Package foo does one thing.
// An ordinary-looking continuation is still part of the doc group.
package foo
`,
			nil,
		},
		{
			"build constraint detached from a qualifying doc",
			`//go:build linux

// Package foo does things on linux.
package foo
`,
			nil,
		},
		{
			"crlf package doc with separator",
			"// Package main does x.\r\n//\r\n// More detail.\r\npackage main\r\n",
			nil,
		},
		{
			"crlf floating directive",
			"//go:build linux\r\n\r\npackage main\r\n",
			nil,
		},
		{
			"line comment before a function",
			`package main

// line comment
func main() {}
`,
			[]int{3},
		},
		{
			"block comment before a function",
			`package main

/* block comment */
func main() {}
`,
			[]int{3},
		},
		{
			"ordinary comment immediately before the package clause",
			`// TODO rewrite this header
package foo
`,
			[]int{1},
		},
		{
			"command label on a non-main package",
			`// Command foo runs the foo server.
package util
`,
			[]int{1},
		},
		{
			"detached package header above a blank line",
			`// Package foo does things.

package foo
`,
			[]int{1},
		},
		{
			"ordinary comment beside a floating directive",
			`//go:build linux

// ordinary comment next to a directive
package main
`,
			[]int{3},
		},
		{
			"space before the go prefix",
			`package main

// go:build linux
func main() {}
`,
			[]int{3},
		},
		{
			"go without a colon",
			`package main

//go
func main() {}
`,
			[]int{3},
		},
		{
			"block comment imitating a directive",
			`/* //go:generate go run gen.go */
package main
`,
			[]int{1},
		},
		{
			"multi-line block doc imitation",
			`/*
Package foo does things.
*/
package foo
`,
			[]int{1},
		},
		{
			"directive first in the doc group leaves the package line ordinary",
			`//go:build linux
// Package foo does things.
package foo
`,
			[]int{2},
		},
		{
			"package label with an empty remainder",
			`// Package
package foo
`,
			[]int{1},
		},
		{
			"doc group mixing line and block comments",
			`// Package foo does things.
/* note */
package foo
`,
			[]int{1, 2},
		},
		{
			"comments on declarations after the package clause",
			`package main

// MakeCommands is a var doc.
var MakeCommands = []string{"make fmt"}

// Foo does something.
func Foo() {}

// T is a type.
type T struct{}

// C is a constant.
const C = 1
`,
			[]int{3, 6, 9, 12},
		},
		{
			"comment inside a function body",
			`package main

func main() {
	// body comment
	println(1)
}
`,
			[]int{4},
		},
		{
			"comment trailing the package clause",
			"package main // trailing note\n",
			[]int{1},
		},
		{
			"comment in the import block",
			`package main

import (
	"fmt" // trailing import comment
)

func main() { fmt.Println(1) }
`,
			[]int{4},
		},
		{
			"generated-style header is not exempt",
			`// Code generated by protoc. DO NOT EDIT.

package gen

// F is a func doc.
func F() {}
`,
			[]int{1, 5},
		},
		{
			"crlf ordinary comment is still banned",
			"package main\r\n\r\n// bad\r\nfunc main() {}\r\n",
			[]int{3},
		},
		{
			"each line of an ordinary group is flagged",
			`package main

// first
// second
func main() {}

// third
var x = 1
`,
			[]int{3, 4, 7},
		},
		{
			"bare separator comment outside a qualifying doc group",
			`package main

//
func main() {}
`,
			[]int{3},
		},
		{
			"stray header above a detached qualifying doc",
			`// stray header

// Package foo does things.
package foo
`,
			[]int{1},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "fixture.go", test.src, parser.ParseComments|parser.AllErrors)
			if err != nil {
				t.Fatalf("fixture does not parse: %v", err)
			}
			findings := Check(fset, file)
			var lines []int
			for _, finding := range findings {
				if finding.File != "fixture.go" {
					t.Errorf("finding file = %q, want fixture.go", finding.File)
				}
				if finding.RuleID != RuleID {
					t.Errorf("finding ruleId = %q, want %q", finding.RuleID, RuleID)
				}
				if finding.Message == "" {
					t.Error("finding message is empty")
				}
				lines = append(lines, finding.Line)
			}
			if !reflect.DeepEqual(lines, test.want) {
				t.Errorf("findings at lines %v, want %v", lines, test.want)
			}
		})
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestScanNestedDirectoriesAndFileFiltering(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("a", 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join("a", "b.go"), "package b\n\n// bad\nfunc F() {}\n")
	writeFile(t, filepath.Join("a", "notes.txt"), "// bad\n")
	writeFile(t, "c.go", "package c\n")
	findings, errs := Scan([]string{"."})
	if len(errs) != 0 {
		t.Fatalf("scan errors: %v", errs)
	}
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].File != filepath.Join("a", "b.go") {
		t.Errorf("finding file = %q", findings[0].File)
	}
	if findings[0].Line != 3 {
		t.Errorf("finding line = %d, want 3", findings[0].Line)
	}
	if findings[0].RuleID != RuleID {
		t.Errorf("finding ruleId = %q, want %q", findings[0].RuleID, RuleID)
	}
}

func TestScanParseFailureFailsClosed(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "bad.go", "package \n\nfunc (\n")
	findings, errs := Scan([]string{"."})
	if len(findings) != 0 {
		t.Fatalf("findings = %d, want 0 from an unparseable file", len(findings))
	}
	if len(errs) != 1 {
		t.Fatalf("scan errors = %d, want 1", len(errs))
	}
	if errs[0].File != "bad.go" {
		t.Errorf("error file = %q, want bad.go", errs[0].File)
	}
	if !strings.HasPrefix(errs[0].Message, "parse: ") {
		t.Errorf("error message = %q, want a parse error", errs[0].Message)
	}
}

func TestScanMissingRootIsAnError(t *testing.T) {
	t.Chdir(t.TempDir())
	findings, errs := Scan([]string{"nope"})
	if len(findings) != 0 {
		t.Fatalf("findings = %d, want 0", len(findings))
	}
	if len(errs) != 1 {
		t.Fatalf("scan errors = %d, want 1", len(errs))
	}
	if errs[0].File != "nope" {
		t.Errorf("error file = %q, want nope", errs[0].File)
	}
	if errs[0].Message != "scan root does not exist" {
		t.Errorf("error message = %q", errs[0].Message)
	}
}

func TestScanSymlinkedEntriesInsideARootAreSkipped(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "bad.go"), "package bad\n\n// bad\nfunc F() {}\n")
	if err := os.Mkdir(filepath.Join(outside, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(outside, "sub", "bad2.go"), "package bad\n\n// bad\nfunc G() {}\n")
	if err := os.Symlink(filepath.Join(outside, "bad.go"), "linked.go"); err != nil {
		t.Fatalf("symlink file: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "sub"), "subdir"); err != nil {
		t.Fatalf("symlink dir: %v", err)
	}
	writeFile(t, "ok.go", "package ok\n")
	findings, errs := Scan([]string{"."})
	if len(errs) != 0 {
		t.Fatalf("scan errors: %v", errs)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %d, want 0 (symlinked entries are not traversed)", len(findings))
	}
}

func TestScanRootSymlinkFileIsRejected(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "real.go", "package real\n")
	if err := os.Symlink("real.go", "link.go"); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	findings, errs := Scan([]string{"link.go"})
	if len(findings) != 0 {
		t.Fatalf("findings = %d, want 0 (root symlinks are never followed)", len(findings))
	}
	if len(errs) != 1 {
		t.Fatalf("scan errors = %d, want 1", len(errs))
	}
	if errs[0].File != "link.go" {
		t.Errorf("error file = %q, want link.go", errs[0].File)
	}
	if !strings.Contains(errs[0].Message, "symlink") {
		t.Errorf("error message = %q, want a symlink rejection", errs[0].Message)
	}
}

func TestScanRootSymlinkDirIsRejected(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("real", 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join("real", "bad.go"), "package bad\n\n// bad\nfunc F() {}\n")
	if err := os.Symlink("real", "linkdir"); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	findings, errs := Scan([]string{"linkdir"})
	if len(findings) != 0 {
		t.Fatalf("findings = %d, want 0 (root symlinks are never followed)", len(findings))
	}
	if len(errs) != 1 {
		t.Fatalf("scan errors = %d, want 1", len(errs))
	}
	if !strings.Contains(errs[0].Message, "symlink") {
		t.Errorf("error message = %q, want a symlink rejection", errs[0].Message)
	}
}

func TestScanSymlinkedAncestorOfRootIsRejected(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("real", 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Symlink("real", "gate"); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	findings, errs := Scan([]string{filepath.Join("gate", "nested.go")})
	if len(findings) != 0 {
		t.Fatalf("findings = %d, want 0", len(findings))
	}
	if len(errs) != 1 {
		t.Fatalf("scan errors = %d, want 1", len(errs))
	}
	if !strings.Contains(errs[0].Message, "symlink") {
		t.Errorf("error message = %q, want a symlink rejection", errs[0].Message)
	}
}

func TestScanNonGoFileRootIsRefused(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, ".env", "SECRET=do-not-read\n")
	findings, errs := Scan([]string{".env"})
	if len(findings) != 0 {
		t.Fatalf("findings = %d, want 0", len(findings))
	}
	if len(errs) != 1 {
		t.Fatalf("scan errors = %d, want 1", len(errs))
	}
	if errs[0].File != ".env" {
		t.Errorf("error file = %q, want .env", errs[0].File)
	}
	if !strings.Contains(errs[0].Message, ".go") {
		t.Errorf("error message = %q, want a .go-only refusal", errs[0].Message)
	}
}

func TestScanRootOutsideWorkingDirectoryIsRejected(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, root := range []string{"../outside", "/definitely/not/inside"} {
		findings, errs := Scan([]string{root})
		if len(findings) != 0 {
			t.Fatalf("findings = %d, want 0 for root %q", len(findings), root)
		}
		if len(errs) != 1 {
			t.Fatalf("scan errors = %d, want 1 for root %q", len(errs), root)
		}
		if errs[0].File != root {
			t.Errorf("error file = %q, want %q", errs[0].File, root)
		}
		if !strings.Contains(errs[0].Message, "outside the working directory") {
			t.Errorf("error message = %q for root %q", errs[0].Message, root)
		}
	}
}

func TestScanSingleFileRoot(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "one.go", "package one\n\n// bad\nfunc F() {}\n")
	findings, errs := Scan([]string{"one.go"})
	if len(errs) != 0 {
		t.Fatalf("scan errors: %v", errs)
	}
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].File != "one.go" {
		t.Errorf("finding file = %q, want one.go", findings[0].File)
	}
}

func TestScanGeneratedFilesAreScanned(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(
		t,
		"gen.go",
		"// Code generated by x. DO NOT EDIT.\n\npackage gen\n\n// F is a doc.\nfunc F() {}\n",
	)
	findings, errs := Scan([]string{"."})
	if len(errs) != 0 {
		t.Fatalf("scan errors: %v", errs)
	}
	if len(findings) != 2 {
		t.Fatalf("findings = %d, want 2 (generated files are not skipped)", len(findings))
	}
}

func TestScanCRLFFileOnDisk(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "win.go", "package win\r\n\r\n// bad\r\nfunc F() {}\r\n")
	findings, errs := Scan([]string{"."})
	if len(errs) != 0 {
		t.Fatalf("scan errors: %v", errs)
	}
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	if findings[0].Line != 3 {
		t.Errorf("finding line = %d, want 3", findings[0].Line)
	}
}
