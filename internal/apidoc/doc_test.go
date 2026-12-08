// Package apidoc tests that the supported public packages keep their Go doc
// comments. It is a v1.0 stability guard: exported API without documentation
// should fail the normal test suite.
package apidoc

import (
	"go/ast"
	"go/build"
	"go/doc"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var publicPackages = []string{
	"analysis",
	"arch",
	"arch/amd64",
	"arch/arm64",
	"builder",
	"codegen",
	"ir",
	"opt",
	"parser",
	"pipeline",
	"util",
}

func TestPublicDocumentation(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, importPath := range publicPackages {
		t.Run(importPath, func(t *testing.T) {
			dir := filepath.Join(root, importPath)
			pkg, err := build.ImportDir(dir, 0)
			if err != nil {
				t.Fatalf("import %s: %v", importPath, err)
			}
			fset := token.NewFileSet()
			files := make(map[string]*ast.File, len(pkg.GoFiles))
			for _, name := range pkg.GoFiles {
				file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ParseComments)
				if err != nil {
					t.Fatalf("parse %s: %v", name, err)
				}
				files[name] = file
			}
			if len(files) == 0 {
				t.Fatalf("%s has no Go files", importPath)
			}
			astPkg := &ast.Package{Name: pkg.Name, Files: files}
			d := doc.New(astPkg, pkg.Name, doc.AllDecls)
			var missing []string
			if d.Doc == "" {
				missing = append(missing, "package")
			}
			for _, f := range d.Funcs {
				if ast.IsExported(f.Name) && f.Doc == "" {
					missing = append(missing, f.Name+"()")
				}
			}
			for _, typ := range d.Types {
				if !ast.IsExported(typ.Name) {
					continue
				}
				if typ.Doc == "" {
					missing = append(missing, typ.Name)
				}
				for _, m := range typ.Methods {
					if ast.IsExported(m.Name) && m.Doc == "" {
						missing = append(missing, typ.Name+"."+m.Name+"()")
					}
				}
				for _, field := range exportedFields(typ) {
					missing = append(missing, typ.Name+"."+field)
				}
			}
			for _, v := range d.Vars {
				for _, name := range v.Names {
					if ast.IsExported(name) && v.Doc == "" {
						missing = append(missing, name)
					}
				}
			}
			for _, c := range d.Consts {
				for _, name := range c.Names {
					if ast.IsExported(name) && c.Doc == "" {
						missing = append(missing, name)
					}
				}
			}
			if len(missing) > 0 {
				sort.Strings(missing)
				t.Fatalf("missing exported doc comments:\n  %s", strings.Join(missing, "\n  "))
			}
		})
	}
}

func exportedFields(typ *doc.Type) []string {
	var out []string
	ast.Inspect(typ.Decl, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok {
			return true
		}
		for _, field := range st.Fields.List {
			if field.Doc != nil || field.Comment != nil {
				continue
			}
			for _, name := range field.Names {
				if ast.IsExported(name.Name) {
					out = append(out, name.Name)
				}
			}
		}
		return false
	})
	return out
}
