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
	logKeysSourceRoot = "."
	goSourceSuffix    = ".go"
	goTestSuffix      = "_test.go"
	testdataDir       = "testdata"
)

// reservedLogKeys are the keys every log line already carries. A field under
// one of them writes a second key of that name, and a JSON reader keeps only
// one of the two.
var reservedLogKeys = map[string]bool{"level": true, "time": true, "message": true}

// logFieldMethods are the field constructors whose first argument is the key,
// on a zerolog event or context and in kit's logger package alike.
var logFieldMethods = map[string]bool{
	"Str": true, "Strs": true, "Stringer": true, "Int": true, "Int8": true, "Int16": true, "Int32": true,
	"Int64": true, "Ints": true, "Uint": true, "Uint8": true, "Uint16": true, "Uint32": true, "Uint64": true,
	"Bool": true, "Float32": true, "Float64": true, "Dur": true, "Duration": true, "Time": true,
	"Interface": true, "Any": true, "AnErr": true, "NamedErr": true, "Errs": true, "Hex": true,
	"Bytes": true, "RawJSON": true, "Dict": true, "Lazy": true,
}

// TestNoLogFieldUsesAReservedKey reads every source file of the service and
// refuses a log field keyed level, time or message, written as a literal or as
// a string constant of the same package.
func TestNoLogFieldUsesAReservedKey(t *testing.T) {
	files := map[string][]*ast.File{}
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
		files[filepath.Dir(path)] = append(files[filepath.Dir(path)], file)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, pkgFiles := range files {
		constants := collectStringConstants(pkgFiles)
		for _, file := range pkgFiles {
			ast.Inspect(file, func(node ast.Node) bool {
				call, isCall := node.(*ast.CallExpr)
				if !isCall || len(call.Args) == 0 {
					return true
				}
				selector, isSelector := call.Fun.(*ast.SelectorExpr)
				if !isSelector || !logFieldMethods[selector.Sel.Name] {
					return true
				}
				if key, isKey := resolveStringKey(call.Args[0], constants); isKey && reservedLogKeys[key] {
					t.Errorf("%s: log field keyed %q repeats a key every line carries; name what the value is",
						fset.Position(call.Pos()), key)
				}
				return true
			})
		}
	}
	if len(files) == 0 {
		t.Fatalf("no source found under %s", logKeysSourceRoot)
	}
}

func collectStringConstants(files []*ast.File) map[string]string {
	constants := map[string]string{}
	for _, file := range files {
		for _, decl := range file.Decls {
			general, isGeneral := decl.(*ast.GenDecl)
			if !isGeneral || general.Tok != token.CONST {
				continue
			}
			for _, spec := range general.Specs {
				value := spec.(*ast.ValueSpec)
				for i, name := range value.Names {
					if i >= len(value.Values) {
						break
					}
					if text, isText := resolveStringKey(value.Values[i], nil); isText {
						constants[name.Name] = text
					}
				}
			}
		}
	}
	return constants
}

func resolveStringKey(expr ast.Expr, constants map[string]string) (string, bool) {
	switch value := expr.(type) {
	case *ast.BasicLit:
		if value.Kind != token.STRING {
			return "", false
		}
		text, err := strconv.Unquote(value.Value)
		return text, err == nil
	case *ast.Ident:
		text, isConstant := constants[value.Name]
		return text, isConstant
	}
	return "", false
}
