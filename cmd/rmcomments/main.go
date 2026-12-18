// rmcomments removes comments from .go files under a directory.
// Dry run by default; -write applies. Blanks comment bytes with
// spaces (\n, \r, \t, byte offsets and CRLF endings survive); NOT
// a formatter. Keeps the whole header region above `package`
// (licenses, build tags, package doc - conservative tradeoff),
// groups with copyright/license/licence/SPDX/"all rights reserved",
// and directive-like lines anywhere, unknown ones included. Skips
// generated ("DO NOT EDIT") and cgo (import "C") files entirely.
// Backups: <file>.comments.bak (O_EXCL). Writes are per-file, not
// transactional. Usage: go run ./cmd/rmcomments [-dir DIR] [-write]
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	dir := flag.String("dir", ".", "directory to process")
	write := flag.Bool("write", false, "write changes (default: dry run)")
	flag.Parse()
	os.Exit(run(*dir, *write))
}

type plan struct {
	path string
	src  []byte
	out  []byte
	n    int
}

func run(root string, write bool) int {
	var plans []plan
	hadErr, total := false, 0
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %s: %v\n", path, err)
			hadErr = true
			return nil
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "vendor" || d.Name() == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		p, skip, perr := planFile(path)
		switch {
		case perr != nil:
			fmt.Fprintf(os.Stderr, "error: %s: %v\n", path, perr)
			hadErr = true
		case skip != "":
			fmt.Printf("%s: %s\n", path, skip)
		case p.n > 0:
			plans = append(plans, p)
			total += p.n
			fmt.Printf("%s: %d comment(s) to remove\n", path, p.n)
		}
		return nil
	})
	if hadErr {
		fmt.Fprintln(os.Stderr, "nothing written; fix the errors above and re-run")
		return 1
	}
	if !write {
		fmt.Printf("dry run: %d file(s), %d comment(s); re-run with -write to apply\n", len(plans), total)
		return 0
	}
	failed := false
	for _, p := range plans {
		if err := apply(p); err != nil {
			fmt.Fprintf(os.Stderr, "error: %s: %v\n", p.path, err)
			failed = true
		}
	}
	if failed {
		fmt.Fprintln(os.Stderr, "some files not written; others were (not transactional)")
		return 1
	}
	fmt.Printf("done: %d file(s) rewritten, %d comment(s) removed (backups: *.comments.bak)\n", len(plans), total)
	return 0
}

func planFile(path string) (p plan, skip string, err error) {
	p.path = path
	p.src, err = os.ReadFile(path)
	if err != nil {
		return p, "", err
	}
	fset := token.NewFileSet()
	f, perr := parser.ParseFile(fset, path, p.src, parser.ParseComments|parser.AllErrors)
	if perr != nil {
		return p, "", fmt.Errorf("parse: %w", perr)
	}
	for _, imp := range f.Imports {
		if imp.Path != nil && (imp.Path.Value == `"C"` || imp.Path.Value == "`C`") {
			return p, `skip: cgo (import "C")`, nil
		}
	}
	tf := fset.File(f.Package)
	p.out = append([]byte(nil), p.src...)
	for _, g := range f.Comments {
		if g.Pos() < f.Package {
			for _, c := range g.List {
				t := strings.ToLower(c.Text)
				if strings.Contains(t, "code generated") && strings.Contains(t, "do not edit") {
					return p, `skip: generated ("DO NOT EDIT")`, nil
				}
			}
			continue
		}
		keep := false
		for _, c := range g.List {
			t := strings.ToLower(c.Text)
			keep = keep || isDirective(c.Text) || strings.Contains(t, "copyright") ||
				strings.Contains(t, "licen") || strings.Contains(t, "spdx") ||
				strings.Contains(t, "all rights reserved")
		}
		if keep {
			continue
		}
		for _, c := range g.List {
			start := tf.Offset(c.Pos())
			end := len(p.src)
			if p.src[start+1] == '/' {
				if i := bytes.IndexByte(p.src[start:], '\n'); i >= 0 {
					end = start + i
				}
				if end > start && p.src[end-1] == '\r' {
					end--
				}
			} else if i := bytes.Index(p.src[start:], []byte("*/")); i < 0 {
				return p, "", fmt.Errorf("unterminated comment at byte %d", start)
			} else {
				end = start + i + 2
			}
			for k := start; k < end; k++ {
				if p.out[k] != '\n' && p.out[k] != '\r' && p.out[k] != '\t' {
					p.out[k] = ' '
				}
			}
			p.n++
		}
	}
	return p, "", nil
}

func isDirective(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) < 2 {
		return false
	}
	for _, line := range strings.Split(strings.TrimSuffix(s[2:], "*/"), "\n") {
		f := strings.Fields(strings.TrimLeft(line, " \t*"))
		if len(f) == 0 {
			continue
		}
		w := f[0]
		if strings.Contains(w, ":") || strings.HasPrefix(w, "+") ||
			strings.HasPrefix(w, "@") || strings.HasPrefix(w, "#") {
			return true
		}
		switch strings.ToLower(w) {
		case "line", "export", "nolint", "noqa", "nosec",
			"lint", "swagger", "region", "endregion":
			return true
		}
	}
	return false
}

func apply(p plan) error {
	cur, err := os.ReadFile(p.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(cur, p.src) {
		return fmt.Errorf("file changed since planning; re-run")
	}
	info, err := os.Stat(p.path)
	if err != nil {
		return err
	}
	bak, err := os.OpenFile(p.path+".comments.bak", os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	_, werr := bak.Write(p.src)
	if cerr := bak.Close(); werr != nil {
		return fmt.Errorf("backup: %w", werr)
	} else if cerr != nil {
		return fmt.Errorf("backup: %w", cerr)
	}
	return os.WriteFile(p.path, p.out, info.Mode().Perm())
}
