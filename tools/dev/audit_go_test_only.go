//go:build ignore

// Command test-only-go inventories Go declarations referenced only by tests.
// It does not rewrite source, infer public API usage, or run project code.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type finding struct {
	Package   string   `json:"package"`
	Name      string   `json:"name"`
	File      string   `json:"file"`
	Line      int      `json:"line"`
	Kind      string   `json:"kind"`
	TestFiles []string `json:"test_files"`
}

type unit struct {
	path, group string
	test        bool
	file        *ast.File
}

func scan(root string) ([]finding, error) {
	set := token.NewFileSet()
	var units []unit
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root {
				switch d.Name() {
				case ".git", ".cache", "node_modules", "vendor", "testdata":
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(set, path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		test := strings.HasSuffix(path, "_test.go")
		if test && strings.HasSuffix(f.Name.Name, "_test") {
			return nil // An external test package cannot call unexported declarations.
		}
		units = append(units, unit{filepath.ToSlash(rel), filepath.ToSlash(filepath.Dir(rel)) + ":" + f.Name.Name, test, f})
		return nil
	})
	if err != nil {
		return nil, err
	}
	type refs struct {
		production map[string]int
		tests      map[string]map[string]bool
	}
	groups := map[string]refs{}
	// Package-local unexported identifier names cannot be referenced by normal
	// Go code in another package. A production linkname directive is special.
	linkNames := map[string]bool{}
	for _, u := range units {
		r, ok := groups[u.group]
		if !ok {
			r = refs{map[string]int{}, map[string]map[string]bool{}}
			groups[u.group] = r
		}
		ast.Inspect(u.file, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			if u.test {
				if r.tests[id.Name] == nil {
					r.tests[id.Name] = map[string]bool{}
				}
				r.tests[id.Name][u.path] = true
			} else {
				r.production[id.Name]++
			}
			return true
		})
		if !u.test {
			for _, block := range u.file.Comments {
				for _, c := range block.List {
					if strings.HasPrefix(c.Text, "//go:linkname ") {
						for _, name := range strings.Fields(c.Text)[1:] {
							parts := strings.Split(name, ".")
							linkNames[parts[len(parts)-1]] = true
						}
					}
				}
			}
		}
	}
	out := []finding{}
	for _, u := range units {
		if u.test || ast.IsGenerated(u.file) {
			continue
		}
		r := groups[u.group]
		for _, decl := range u.file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok || f.Body == nil || ast.IsExported(f.Name.Name) || f.Name.Name == "init" || f.Name.Name == "main" || linkNames[f.Name.Name] {
				continue
			}
			// Conservative name scan across all build tags: another declaration,
			// a reference in the same body, or an ambiguous identifier keeps it out.
			tests := r.tests[f.Name.Name]
			if r.production[f.Name.Name] != 1 || len(tests) == 0 {
				continue
			}
			names := make([]string, 0, len(tests))
			for p := range tests {
				names = append(names, p)
			}
			sort.Strings(names)
			kind := "function"
			if f.Recv != nil {
				kind = "method"
			}
			out = append(out, finding{u.group, f.Name.Name, u.path, set.Position(f.Pos()).Line, kind, names})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out, nil
}

func run(args []string, w io.Writer) error {
	root := "."
	if len(args) > 1 {
		return fmt.Errorf("usage: test-only-go [repository]")
	}
	if len(args) == 1 {
		root = args[0]
	}
	findings, err := scan(root)
	if err != nil {
		return err
	}
	b := bufio.NewWriter(w)
	enc := json.NewEncoder(b)
	enc.SetIndent("", "  ")
	if err = enc.Encode(findings); err != nil {
		return err
	}
	return b.Flush()
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
