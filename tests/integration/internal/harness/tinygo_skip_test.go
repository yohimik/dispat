// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package harness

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
	tinyGoHarnessPath = "github.com/yohimik/dispat/tests/integration/internal/harness"
	tinyGoPredicate   = "IsTinyGo"
)

func TestIntegrationTestsDoNotSkipTinyGo(t *testing.T) {
	t.Run("guards", checkTinyGoSkipGuards)

	// The export gate refuses every skipped test. Read all test sources,
	// including ones the current host's build constraints would leave out.
	files := token.NewFileSet()
	err := filepath.WalkDir(moduleRoot(), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			return err
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, pos := range tinyGoSkipPositions(file) {
			t.Errorf("%s: the TinyGo gate refuses skips. Assert the TinyGo behaviour and return", files.Position(pos))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func tinyGoSkipPositions(file *ast.File) []token.Pos {
	aliases := map[string]bool{"": file.Name.Name == "harness"}
	for _, imp := range file.Imports {
		if path, _ := strconv.Unquote(imp.Path.Value); path != tinyGoHarnessPath {
			continue
		}
		switch {
		case imp.Name == nil:
			aliases["harness"] = true
		case imp.Name.Name == ".":
			aliases[""] = true
		default:
			aliases[imp.Name.Name] = true
		}
	}
	var positions []token.Pos
	ast.PreorderStack(file, nil, func(node ast.Node, stack []ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		method, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch method.Sel.Name {
		case "Skip", "Skipf", "SkipNow":
			if tinyGoSkipBranch(stack, aliases) {
				positions = append(positions, method.Sel.Pos())
			}
		}
		return true
	})
	return positions
}

func tinyGoSkipBranch(stack []ast.Node, aliases map[string]bool) bool {
	for i, parent := range stack {
		if i+1 == len(stack) {
			break
		}
		child := stack[i+1]
		switch guard := parent.(type) {
		case *ast.IfStmt:
			if (child == guard.Body || child == guard.Else) && tinyGoGuard(guard.Cond, child == guard.Body, aliases) {
				return true
			}
		case *ast.ForStmt:
			if child == guard.Body && guard.Cond != nil && tinyGoGuard(guard.Cond, true, aliases) {
				return true
			}
		case *ast.CaseClause:
			// A case is a child of the switch body. Ignore type switches.
			stmt, ok := stack[i-2].(*ast.SwitchStmt)
			if !ok {
				continue
			}
			for _, expr := range guard.List {
				if stmt.Tag != nil {
					expr = &ast.BinaryExpr{X: stmt.Tag, Op: token.EQL, Y: expr}
				}
				if tinyGoGuard(expr, true, aliases) {
					return true
				}
			}
		}
	}
	return false
}

// A skip behind !IsTinyGo belongs to the other compiler. The else branch
// and comparisons with false each reverse which side selects TinyGo.
func tinyGoGuard(expr ast.Expr, positive bool, aliases map[string]bool) bool {
	switch value := ast.Unparen(expr).(type) {
	case *ast.CallExpr:
		switch fn := ast.Unparen(value.Fun).(type) {
		case *ast.Ident:
			return positive && aliases[""] && fn.Name == tinyGoPredicate
		case *ast.SelectorExpr:
			pkg, ok := ast.Unparen(fn.X).(*ast.Ident)
			return positive && ok && aliases[pkg.Name] && fn.Sel.Name == tinyGoPredicate
		}
	case *ast.UnaryExpr:
		return value.Op == token.NOT && tinyGoGuard(value.X, !positive, aliases)
	case *ast.BinaryExpr:
		switch value.Op {
		case token.LOR, token.LAND:
			return tinyGoGuard(value.X, positive, aliases) || tinyGoGuard(value.Y, positive, aliases)
		case token.EQL, token.NEQ:
			for _, pair := range [][2]ast.Expr{{value.X, value.Y}, {value.Y, value.X}} {
				literal, ok := ast.Unparen(pair[1]).(*ast.Ident)
				if ok && (literal.Name == "true" || literal.Name == "false") {
					equal := (value.Op == token.EQL) == (literal.Name == "true")
					return tinyGoGuard(pair[0], positive == equal, aliases)
				}
			}
		}
	}
	return false
}

func checkTinyGoSkipGuards(t *testing.T) {
	const header = "package probe\nimport h \"" + tinyGoHarnessPath + "\"\nfunc probe() {\n"
	for _, tc := range []struct {
		body string
		want int
	}{
		{`if root || h.IsTinyGo() { probe.Skip("compiler") }`, 1},
		{`if !(h.IsTinyGo()) { return } else { if other { probe.SkipNow() } }`, 1},
		{`if false != h.IsTinyGo() && other { probe.Skipf("compiler") }`, 1},
		{`for h.IsTinyGo() { probe.SkipNow() }`, 1},
		{`switch { case h.IsTinyGo(): probe.SkipNow() }`, 1},
		{`switch h.IsTinyGo() { case true: probe.SkipNow() }`, 1},
		{`switch h.IsTinyGo() { case false: probe.SkipNow() }`, 0},
		{`if root { probe.Skip("root") }; if h.IsTinyGo() { check(); return }`, 0},
		{`if other && !h.IsTinyGo() { probe.SkipNow() }`, 0},
		{`if h.IsTinyGo() == false { probe.SkipNow() }`, 0},
		{`if h.IsTinyGo() { check() } else { probe.SkipNow() }`, 0},
		{`if another.IsTinyGo() { probe.SkipNow() }; /* if h.IsTinyGo() { probe.SkipNow() } */`, 0},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "probe_test.go", header+tc.body+"\n}", parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(tinyGoSkipPositions(file)); got != tc.want {
			t.Errorf("%s: found %d TinyGo skips, want %d", tc.body, got, tc.want)
		}
	}
}
