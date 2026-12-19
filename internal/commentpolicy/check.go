// Package commentpolicy enforces the kit's Go comment policy over parsed
// sources: every comment is banned except line comments whose own text
// starts with the immediate //go: prefix, plus the file's package doc
// group when that group is line comments only and its first line begins
// with "Package " (any package) or "Command " (package main only),
// followed by a non-empty name or description.
//
// Scan's scope is the process working directory: every requested root
// must name a path inside it, every named path component must be a real
// file or directory (roots reached through a symlink are rejected as
// scan errors rather than followed), and an explicitly named file root
// must be a .go file. Symlinked entries found inside a scanned
// directory are skipped, not errors: they are never followed.
package commentpolicy

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	RuleID = "no-go-comments"

	findingMessage = "Go comments are not allowed in this kit's Go sources; allowed: //go: directive lines and a qualifying line-comment package doc group."
)

type Finding struct {
	File    string `json:"file"`
	RuleID  string `json:"ruleId"`
	Line    int    `json:"line"`
	Message string `json:"message"`
}

type ScanError struct {
	File    string `json:"file"`
	Message string `json:"message"`
}

func Check(fset *token.FileSet, file *ast.File) []Finding {
	if file == nil {
		return nil
	}
	isMain := file.Name != nil && file.Name.Name == "main"
	exemptDoc := qualifiesDoc(file.Doc, isMain)
	var findings []Finding
	for _, group := range file.Comments {
		if exemptDoc && group == file.Doc {
			continue
		}
		for _, comment := range group.List {
			if isDirectiveLine(comment) {
				continue
			}
			position := fset.Position(comment.Pos())
			findings = append(findings, Finding{
				File:    position.Filename,
				RuleID:  RuleID,
				Line:    position.Line,
				Message: findingMessage,
			})
		}
	}
	return findings
}

func isDirectiveLine(comment *ast.Comment) bool {
	return strings.HasPrefix(comment.Text, "//go:")
}

func qualifiesDoc(doc *ast.CommentGroup, isMain bool) bool {
	if doc == nil || len(doc.List) == 0 {
		return false
	}
	for _, comment := range doc.List {
		if !strings.HasPrefix(comment.Text, "//") {
			return false
		}
	}
	first := strings.TrimSpace(strings.TrimPrefix(doc.List[0].Text, "//"))
	if qualifiesLabel(first, "Package ") {
		return true
	}
	return isMain && qualifiesLabel(first, "Command ")
}

func qualifiesLabel(text, prefix string) bool {
	return strings.HasPrefix(text, prefix) && strings.TrimSpace(text[len(prefix):]) != ""
}

var errSymlinkComponent = errors.New("symlink path component")

func lstatComponents(path string) (os.FileInfo, error) {
	clean := filepath.Clean(path)
	base := ""
	if filepath.IsAbs(clean) {
		base = string(filepath.Separator)
	}
	var info os.FileInfo
	for _, part := range strings.Split(strings.TrimPrefix(clean, string(filepath.Separator)), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		base = filepath.Join(base, part)
		entry, err := os.Lstat(base)
		if err != nil {
			return nil, err
		}
		if entry.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s: %w", base, errSymlinkComponent)
		}
		info = entry
	}
	if info == nil {
		return os.Lstat(clean)
	}
	return info, nil
}

func Scan(roots []string) ([]Finding, []ScanError) {
	fset := token.NewFileSet()
	wd, wdErr := os.Getwd()
	var findings []Finding
	var errs []ScanError
	if wdErr != nil {
		return nil, []ScanError{{File: ".", Message: "working directory unavailable: " + wdErr.Error()}}
	}
	for _, root := range roots {
		clean := filepath.Clean(root)
		abs := clean
		if !filepath.IsAbs(clean) {
			abs = filepath.Join(wd, clean)
		}
		if rel, relErr := filepath.Rel(wd, abs); relErr != nil ||
			rel == ".." ||
			strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			errs = append(errs, ScanError{File: root, Message: "scan root is outside the working directory"})
			continue
		}
		info, statErr := lstatComponents(clean)
		if statErr != nil {
			switch {
			case errors.Is(statErr, errSymlinkComponent):
				errs = append(errs, ScanError{File: root, Message: "scan root path reaches through a symlink; name the real path instead"})
			case os.IsNotExist(statErr):
				errs = append(errs, ScanError{File: root, Message: "scan root does not exist"})
			default:
				errs = append(errs, ScanError{File: root, Message: statErr.Error()})
			}
			continue
		}
		switch {
		case info.IsDir():
			walkErr := filepath.WalkDir(clean, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					errs = append(errs, ScanError{File: path, Message: err.Error()})
					return nil
				}
				if entry.IsDir() || !entry.Type().IsRegular() || !strings.HasSuffix(path, ".go") {
					return nil
				}
				fileFindings, fileErrs := checkFile(fset, path)
				findings = append(findings, fileFindings...)
				errs = append(errs, fileErrs...)
				return nil
			})
			if walkErr != nil {
				errs = append(errs, ScanError{File: root, Message: walkErr.Error()})
			}
		case info.Mode().IsRegular():
			if !strings.HasSuffix(clean, ".go") {
				errs = append(errs, ScanError{File: root, Message: "scan root is not a .go file; refusing to read it"})
				continue
			}
			fileFindings, fileErrs := checkFile(fset, clean)
			findings = append(findings, fileFindings...)
			errs = append(errs, fileErrs...)
		default:
			errs = append(errs, ScanError{File: root, Message: "not a regular file or directory"})
		}
	}
	return findings, errs
}

func checkFile(fset *token.FileSet, path string) ([]Finding, []ScanError) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, []ScanError{{File: path, Message: err.Error()}}
	}
	file, err := parser.ParseFile(fset, path, source, parser.ParseComments|parser.AllErrors)
	if err != nil {
		return nil, []ScanError{{File: path, Message: "parse: " + err.Error()}}
	}
	return Check(fset, file), nil
}
