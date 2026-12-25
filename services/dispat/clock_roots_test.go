// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	kitClockImportPath = "github.com/yohimik/kit/pkg/clock"
	kitClockImportName = "clock"
	// clockCompositionRoot is the one file that builds the service's clock and
	// hands it to everything else. Any use of the clock package is allowed
	// there.
	clockCompositionRoot = "internal/cli/cli.go"
	clockRootSelector    = "System"
)

// allowedClockSelectors are the names of kit's clock package that code outside
// the composition root may use: the interface types it takes as parameters and
// keeps in fields. Anything else builds or names a concrete clock.
func allowedClockSelectors() map[string]string {
	return map[string]string{
		"Schedulerx": "the clock every constructor and function takes",
	}
}

// clockSelectorExceptions are the files outside the composition root that may
// use more of the clock package, each with the names it may use and why. A
// listed name the file no longer uses is stale and fails the test, so the
// list only shrinks.
func clockSelectorExceptions() map[string]clockException {
	return map[string]clockException{
		"internal/execution/node_slots.go": {selectors: []string{"System"},
			reason: "execution is held: the node slot lock takes its clock later"},
		"internal/sonic/journal_binding.go": {selectors: []string{"System"},
			reason: "sonic is held: the journal lock takes its clock later"},
		"internal/clocktest/clocktest.go": {selectors: []string{"Mock"},
			reason: "test support: its helpers wait on the mock the tests drive"},
	}
}

type clockException struct {
	selectors []string
	reason    string
}

// TestOnlyTheCompositionRootBuildsAClock reads every source file of the
// service and refuses any use of kit's clock package beyond its interface
// types outside the composition root and the listed exceptions, and any
// import of the package under another name.
func TestOnlyTheCompositionRootBuildsAClock(t *testing.T) {
	exceptions := clockSelectorExceptions()
	used := map[string]map[string]bool{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(logKeysSourceRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == testdataDir {
			return filepath.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(path, goSourceSuffix) || strings.HasSuffix(path, goTestSuffix) {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		slashed := filepath.ToSlash(path)
		problems, selectors := checkClockFile(fset, slashed, file, exceptions)
		for _, problem := range problems {
			t.Error(problem)
		}
		used[slashed] = selectors
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !used[clockCompositionRoot][clockRootSelector] {
		t.Errorf("%s builds no clock: the composition root moved, so this test must follow it", clockCompositionRoot)
	}
	for path, exception := range exceptions {
		for _, selector := range exception.selectors {
			if !used[path][selector] {
				t.Errorf("%s no longer uses clock.%s: remove it from clockSelectorExceptions", path, selector)
			}
		}
	}
}

// TestTheClockScanRefusesEveryWayToBuildAClock feeds the scan the forms it
// must refuse and the forms it must let through, outside the composition
// root.
func TestTheClockScanRefusesEveryWayToBuildAClock(t *testing.T) {
	const header = "package sample\n\nimport "
	const plain = header + "\"" + kitClockImportPath + "\"\n\n"
	refused := map[string]string{
		"a System literal":    plain + "var _ = clock.System{}\n",
		"NewSystem":           plain + "var _ = clock.NewSystem(clock.SystemOptions{})\n",
		"a System variable":   plain + "func f() { var x clock.System; _ = x }\n",
		"new(System)":         plain + "var _ = new(clock.System)\n",
		"NewMock":             plain + "var _ = clock.NewMock(clock.MockOptions{})\n",
		"a cached clock":      plain + "var _ = clock.NewCached\n",
		"a dot import":        header + ". \"" + kitClockImportPath + "\"\n\nvar _ Schedulerx = System{}\n",
		"an alias import":     header + "c \"" + kitClockImportPath + "\"\n\nvar _ c.Schedulerx\n",
		"a blank import":      header + "_ \"" + kitClockImportPath + "\"\n",
		"a Mock type in code": plain + "func f(*clock.Mock) {}\n",
	}
	allowed := map[string]string{
		"a parameter":           plain + "func f(scheduler clock.Schedulerx) { _ = scheduler }\n",
		"a field":               plain + "type t struct{ clk clock.Schedulerx }\n",
		"no clock at all":       "package sample\n\nfunc f() {}\n",
		"a named plain import":  header + "clock \"" + kitClockImportPath + "\"\n\nvar _ clock.Schedulerx\n",
		"another clock package": header + "\"example.com/other/clock\"\n\nvar _ = clock.System{}\n",
	}
	for name, src := range refused {
		if problems := scanClockSample(t, src); len(problems) == 0 {
			t.Errorf("%s passed the scan; it must fail", name)
		}
	}
	for name, src := range allowed {
		if problems := scanClockSample(t, src); len(problems) != 0 {
			t.Errorf("%s failed the scan: %v", name, problems)
		}
	}
}

func scanClockSample(t *testing.T, src string) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "internal/sample/sample.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("sample does not parse: %v\n%s", err, src)
	}
	problems, _ := checkClockFile(fset, "internal/sample/sample.go", file, clockSelectorExceptions())
	return problems
}

// checkClockFile returns what file does with kit's clock package that its
// place does not allow, and the names of that package it uses.
func checkClockFile(fset *token.FileSet, path string, file *ast.File,
	exceptions map[string]clockException) ([]string, map[string]bool) {
	var problems []string
	used := map[string]bool{}
	name := ""
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil || importPath != kitClockImportPath {
			continue
		}
		name = kitClockImportName
		if spec.Name != nil && spec.Name.Name != kitClockImportName {
			problems = append(problems, fset.Position(spec.Pos()).String()+
				": imports kit's clock as "+strconv.Quote(spec.Name.Name)+"; import it as clock so its uses can be read")
			name = ""
		}
	}
	if name == "" {
		return problems, used
	}
	allowed := allowedClockSelectors()
	extra := map[string]bool{}
	for _, selector := range exceptions[path].selectors {
		extra[selector] = true
	}
	ast.Inspect(file, func(node ast.Node) bool {
		selector, isSelector := node.(*ast.SelectorExpr)
		if !isSelector {
			return true
		}
		ident, isIdent := selector.X.(*ast.Ident)
		if !isIdent || ident.Name != name {
			return true
		}
		used[selector.Sel.Name] = true
		if path == clockCompositionRoot || allowed[selector.Sel.Name] != "" || extra[selector.Sel.Name] {
			return true
		}
		problems = append(problems, fset.Position(selector.Pos()).String()+
			": uses clock."+selector.Sel.Name+"; take the composition root's clock as a clock.Schedulerx instead")
		return true
	})
	return problems, used
}
