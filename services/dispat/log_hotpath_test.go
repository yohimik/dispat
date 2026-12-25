// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const (
	levelGuardMethod  = "IsEnabled"
	kitLoggerPackage  = "logger"
	kitLogMethod      = "Log"
	kitWithMethod     = "With"
	logtestImportPath = "github.com/yohimik/dispat/services/dispat/internal/logtest"
)

// The rules a trace or debug call can break, as findings name them.
const (
	ruleLoop   = "loop"
	ruleCostly = "costly arguments"
	ruleStrict = "strict package"
)

// logLevelOrder ranks kit's levels from the most verbose. A guard covers a
// call when the guard's level ranks at or below the call's: a trace guard
// covers a debug call, a debug or error guard does not cover a trace call.
//
//	| level         | rank |
//	|---------------|------|
//	| LevelTrace    | 0    |
//	| LevelDebug    | 1    |
//	| LevelInfo     | 2    |
//	| LevelWarn     | 3    |
//	| LevelError    | 4    |
//	| LevelFatal    | 5    |
//	| LevelDisabled | 6    |
var logLevelOrder = map[string]int{
	"LevelTrace": 0, "LevelDebug": 1, "LevelInfo": 2, "LevelWarn": 3,
	"LevelError": 4, "LevelFatal": 5, "LevelDisabled": 6,
}

// guardedLogMethods are kit's per-event methods that must sit behind a level
// guard on a hot path, with the level they write at. A disabled kit call still
// builds its field slice and boxes every value before the level is read;
// behind `if log.IsEnabled(level)` it costs a comparison.
var guardedLogMethods = map[string]int{"Trace": logLevelOrder["LevelTrace"], "Debug": logLevelOrder["LevelDebug"]}

// conversionsAndBuiltins are the calls a log argument may make without a
// guard: conversions to predeclared types and the builtins that cost nothing.
var conversionsAndBuiltins = map[string]bool{
	"len": true, "cap": true, "string": true, "bool": true, "byte": true, "rune": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "uintptr": true,
	"float32": true, "float64": true,
}

// strictLogPackages are the packages, by folder under the service, in which
// every trace and debug call must be guarded, each with its reason. Their hot
// paths are per-object functions (a ref, a task, a store entry) that the loop
// rule cannot see. internal/execution and internal/gitx join the list in the
// commits that convert them to kit.
var strictLogPackages = map[string]string{
	"internal/plan":    "its phases run per package, per commit and per edge in helpers no loop of their own holds",
	"internal/release": "its stage and task lines run once per stage of every package, in task helpers",
}

// unguardedLogs excuses a function's unguarded calls under one rule, keyed by
// "file:Function rule", each with the reason the path is not hot. An entry
// nothing matches any more fails the test, so the list cannot outlive the code.
var unguardedLogs = map[string]string{}

// TestTraceAndDebugCallsAreGuarded reads every source file of the service and
// refuses a kit trace or debug call that is not inside the body of a level
// guard when any of three rules applies:
//
//   - loop: the call, or a kit With(…), sits in the body of a for or range
//     statement, at any depth, including in a function literal written there
//     and in loops inside function literals anywhere (package-level
//     `var f = func…` too);
//   - costly arguments: wherever the call is, its arguments call something
//     other than a logger.<Field>(…) constructor, a conversion to a
//     predeclared type, len or cap (fmt.Sprintf, time.Since, strings.Join, a
//     method such as rel.TagName() are refused; a function literal handed to
//     logger.Lazy is not called and is not looked at);
//   - strict package: the call is in a package of strictLogPackages.
//
// A trace or debug call is log.Trace(…) or log.Debug(…) with arguments, or
// log.Log(logger.LevelTrace or logger.LevelDebug, …). A level guard is an if
// statement whose condition, through && and parentheses only, is either
// `<expr>.IsEnabled(logger.Level…)` with exactly that one argument, or a
// variable declared once with := from such a call in the same function, never
// assigned again, and resolved by scope (a shadowing variable or a struct
// field of the same name is not a guard). The guard's level must rank at or
// below the call's (logLevelOrder). Negated guards and guards beside || do
// not count, nor do guards by early return or continue, in a switch case, or
// in an enclosing for condition: write those the positive way, and put any
// work done only for the line inside the guard's body too.
//
// What is NOT checked: a helper, method or callback that logs once per item
// but is called from a loop elsewhere, recursion, goto loops and calls in a
// for statement's post, outside the strict packages. Those are a review rule
// (plan rule 2), not a checked one. A log.Log call whose level is not a
// logger.Level… selector is not looked at.
//
// A zerolog chain (`log.Trace().…Msg`) is not a kit call: its Trace takes no
// argument, and zerolog checks the level before it builds anything.
func TestTraceAndDebugCallsAreGuarded(t *testing.T) {
	fset, files := parseServiceSource(t)
	used := map[string]bool{}
	for _, file := range files {
		path := fset.Position(file.Package).Filename
		_, isStrict := strictLogPackages[filepath.ToSlash(filepath.Dir(path))]
		for _, finding := range unguardedLogCalls(file, isStrict) {
			key := path + ":" + finding.site + " " + finding.rule
			if _, isAllowed := unguardedLogs[key]; isAllowed {
				used[key] = true
				continue
			}
			t.Errorf("%s: kit %s call without a level guard (%s); wrap it in `if log.IsEnabled(…)`, "+
				"or list %q in unguardedLogs with the reason the path is not hot",
				fset.Position(finding.call.Pos()), finding.call.Fun.(*ast.SelectorExpr).Sel.Name, finding.rule, key)
		}
	}
	var stale []string
	for key := range unguardedLogs {
		if !used[key] {
			stale = append(stale, key)
		}
	}
	sort.Strings(stale)
	for _, key := range stale {
		t.Errorf("unguardedLogs lists %s, which has no unguarded call under that rule any more", key)
	}
	for folder := range strictLogPackages {
		if matches, _ := filepath.Glob(filepath.Join(logKeysSourceRoot, folder, "*"+goSourceSuffix)); len(matches) == 0 {
			t.Errorf("strictLogPackages lists %s, which holds no Go source", folder)
		}
	}
}

// TestUnguardedLogCallsFindsWhatTheRulesRefuse pins the scan itself on small
// sources, so a scan that finds nothing cannot pass for a clean tree.
func TestUnguardedLogCallsFindsWhatTheRulesRefuse(t *testing.T) {
	for _, tc := range []struct {
		name     string
		source   string
		isFile   bool
		isStrict bool
		wanted   []string
	}{
		// The loop rule and the guards it accepts.
		{name: "a trace call in a range body", source: `for _, x := range xs { log.Trace("m", logger.Int("x", x)) }`, wanted: []string{ruleLoop}},
		{name: "a debug call in a for body", source: `for i := 0; i < 3; i++ { log.Debug("m") }`, wanted: []string{ruleLoop}},
		{name: "a call in a closure written in a loop", source: `for range xs { go func() { log.Trace("m") }() }`, wanted: []string{ruleLoop}},
		{name: "a guarded call", source: `for range xs { if log.IsEnabled(logger.LevelTrace) { log.Trace("m") } }`},
		{name: "a guard declared in the if statement's init", source: `for range xs { if on := log.IsEnabled(logger.LevelDebug); on { log.Debug("m") } }`},
		{name: "a guard around the loop", source: `if log.IsEnabled(logger.LevelTrace) { for range xs { log.Trace("m") } }`},
		{name: "a call outside any loop", source: `log.Trace("m"); log.Debug("m")`},
		{name: "a zerolog chain in a loop", source: `for range xs { log.Trace().Int("x", 1).Msg("m") }`},
		{name: "an info call in a loop", source: `for range xs { log.Info("m") }`},
		{name: "a call in the else branch of a guard", source: `for range xs { if log.IsEnabled(logger.LevelTrace) {} else { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a call in the loop's init only", source: `for log.Debug("m"); false; {}`},
		{name: "a guard variable read once before the loop", source: `tracing := log.IsEnabled(logger.LevelTrace); for range xs { if tracing { log.Trace("m") } }`},
		{name: "a guard variable beside && ", source: `tracing := log.IsEnabled(logger.LevelTrace); for range xs { if tracing && x { log.Trace("m") } }`},
		{name: "a guard call beside &&", source: `for range xs { if x && log.IsEnabled(logger.LevelTrace) { log.Trace("m") } }`},
		{name: "a parenthesised guard", source: `for range xs { if (log.IsEnabled(logger.LevelDebug)) { log.Debug("m") } }`},
		{name: "a trace guard covers a debug call", source: `for range xs { if log.IsEnabled(logger.LevelTrace) { log.Debug("m") } }`},
		{name: "a guard variable read in a closure in the loop", source: `on := log.IsEnabled(logger.LevelTrace); for range xs { func() { if on { log.Trace("m") } }() }`},
		{name: "a variable that is not a guard", source: `on := len(xs) > 0; for range xs { if on { log.Debug("m") } }`, wanted: []string{ruleLoop}},
		{name: "an inverted guard that continues", source: `for range xs { if !log.IsEnabled(logger.LevelTrace) { continue }; log.Trace("m") }`, wanted: []string{ruleLoop}},
		// Conditions that look like guards and are not.
		{name: "a negated guard", source: `for range xs { if !log.IsEnabled(logger.LevelTrace) { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a guard at a higher level", source: `for range xs { if log.IsEnabled(logger.LevelError) { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a debug guard over a trace call", source: `for range xs { if log.IsEnabled(logger.LevelDebug) { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a guard beside ||", source: `for range xs { if force || log.IsEnabled(logger.LevelTrace) { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a configuration predicate", source: `if cfg.Commit.IsEnabled() { for range xs { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a configuration predicate through a variable", source: `commitMode := cfg.Commit.IsEnabled(); for range xs { if commitMode { log.Debug("m") } }`, wanted: []string{ruleLoop}},
		{name: "a level that is not a logger selector", source: `for range xs { if log.IsEnabled(level) { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a guard variable assigned again", source: `on := log.IsEnabled(logger.LevelTrace); on = true; for range xs { if on { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a guard variable whose address is taken", source: `on := log.IsEnabled(logger.LevelTrace); set(&on); for range xs { if on { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a guard variable declared with var", source: `var on = log.IsEnabled(logger.LevelDebug); for range xs { if on { log.Debug("m") } }`, wanted: []string{ruleLoop}},
		{name: "a shadowing variable", source: `on := log.IsEnabled(logger.LevelTrace); for range xs { on := true; if on { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a struct field of the guard's name", source: `on := log.IsEnabled(logger.LevelTrace); for range xs { if cfg.on { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a variable from an expression holding the call", source: `on := x || log.IsEnabled(logger.LevelTrace); for range xs { if on { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		{name: "a guard of the same name in another closure", source: `func() { on := log.IsEnabled(logger.LevelTrace); use(on) }(); func() { on := len(xs) > 0; for range xs { if on { log.Trace("m") } } }()`, wanted: []string{ruleLoop}},
		// What the loop rule reaches beyond Trace and Debug in a function body.
		{name: "Log at trace in a loop", source: `for range xs { log.Log(logger.LevelTrace, "m") }`, wanted: []string{ruleLoop}},
		{name: "Log at info in a loop", source: `for range xs { log.Log(logger.LevelInfo, "m") }`},
		{name: "Log at debug under a debug guard", source: `for range xs { if log.IsEnabled(logger.LevelDebug) { log.Log(logger.LevelDebug, "m") } }`},
		{name: "a kit With in a loop", source: `for _, x := range xs { child := log.With(logger.Str("k", x)); use(child) }`, wanted: []string{ruleLoop}},
		{name: "a kit With under a guard", source: `for _, x := range xs { if log.IsEnabled(logger.LevelDebug) { use(log.With(logger.Str("k", x))) } }`},
		{name: "a zerolog With in a loop", source: `for range xs { use(log.With().Str("k", "v").Logger()) }`},
		{name: "a loop in a function literal in a function literal", source: `g := func() { h := func() { for range xs { log.Debug("m") } }; h() }; g()`, wanted: []string{ruleLoop}},
		{name: "a loop in a package-level function literal", isFile: true, source: `var f = func() { for range xs { log.Trace("m") } }`, wanted: []string{ruleLoop}},
		// Costly arguments, wherever the call is.
		{name: "a method call in an argument", source: `log.Debug("m", logger.Str("tag", rel.TagName()))`, wanted: []string{ruleCostly}},
		{name: "time.Since in an argument", source: `log.Trace("m", logger.Duration("took", time.Since(start)))`, wanted: []string{ruleCostly}},
		{name: "a formatted message", source: `log.Debug(fmt.Sprintf("m %d", n))`, wanted: []string{ruleCostly}},
		{name: "Log at debug with a costly argument", source: `log.Log(logger.LevelDebug, "m", logger.Str("k", strings.Join(xs, ",")))`, wanted: []string{ruleCostly}},
		{name: "cheap arguments", source: `log.Debug("m", logger.Int("n", len(xs)), logger.Str("k", a.b.c), logger.Int64("x", int64(n)), logger.Str("i", names[i]), logger.Err(err))`},
		{name: "a costly argument under a guard", source: `if log.IsEnabled(logger.LevelDebug) { log.Debug("m", logger.Str("tag", rel.TagName())) }`},
		{name: "a costly argument at info", source: `log.Info("m", logger.Str("tag", rel.TagName()))`},
		{name: "a lazy field's function literal", source: `log.Debug("m", logger.Lazy("k", func() any { return build() }))`},
		{name: "a costly argument in a loop counts once", source: `for range xs { log.Debug("m", logger.Str("tag", rel.TagName())) }`, wanted: []string{ruleLoop}},
		// Strict packages.
		{name: "a plain trace call in a strict package", source: `log.Trace("m")`, isStrict: true, wanted: []string{ruleStrict}},
		{name: "a guarded call in a strict package", source: `if log.IsEnabled(logger.LevelTrace) { log.Trace("m") }`, isStrict: true},
		{name: "an info call in a strict package", source: `log.Info("m")`, isStrict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "package p\n" + tc.source + "\n"
			if !tc.isFile {
				source = "package p\nfunc f() {\n" + tc.source + "\n}\n"
			}
			file, err := parser.ParseFile(token.NewFileSet(), "snippet.go", source, 0)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, finding := range unguardedLogCalls(file, tc.isStrict) {
				got = append(got, finding.rule)
			}
			if !reflect.DeepEqual(got, tc.wanted) {
				t.Errorf("found %v, want %v", got, tc.wanted)
			}
		})
	}
}

// TestLogtestIsImportedByTestsOnly: logtest exists for tests, and the service
// must not log through a test logger.
func TestLogtestIsImportedByTestsOnly(t *testing.T) {
	fset, files := parseServiceSource(t)
	for _, file := range files {
		for _, spec := range file.Imports {
			if path, err := strconv.Unquote(spec.Path.Value); err == nil && path == logtestImportPath {
				t.Errorf("%s: imports logtest outside a test", fset.Position(spec.Pos()))
			}
		}
	}
}

// logFinding is one call the rules refuse, with the function it sits in.
type logFinding struct {
	call *ast.CallExpr
	rule string
	site string
}

// unguardedLogCalls answers the kit calls of file that break a rule (see
// TestTraceAndDebugCallsAreGuarded), one finding per call: loop first, then
// costly arguments, then strict package.
func unguardedLogCalls(file *ast.File, isStrict bool) []logFinding {
	guards := levelGuardVariables(file)
	var found []logFinding
	var stack []ast.Node
	ast.Inspect(file, func(node ast.Node) bool {
		if node == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, node)
		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}
		level, isLevelCall := kitLevelCall(call)
		isWith := isKitWith(call)
		if !isLevelCall && !isWith {
			return true
		}
		isInLoop, guardLevel := false, len(logLevelOrder)
		for i, ancestor := range stack[:len(stack)-1] {
			child := stack[i+1]
			switch statement := ancestor.(type) {
			case *ast.ForStmt:
				isInLoop = isInLoop || child == ast.Node(statement.Body)
			case *ast.RangeStmt:
				isInLoop = isInLoop || child == ast.Node(statement.Body)
			case *ast.IfStmt:
				if child == ast.Node(statement.Body) {
					if covered, isGuard := guardConditionLevel(statement.Cond, guards); isGuard && covered < guardLevel {
						guardLevel = covered
					}
				}
			}
		}
		rule := ""
		switch {
		case isWith:
			if isInLoop && guardLevel == len(logLevelOrder) {
				rule = ruleLoop
			}
		case guardLevel <= level:
		case isInLoop:
			rule = ruleLoop
		case hasCostlyArgument(call):
			rule = ruleCostly
		case isStrict:
			rule = ruleStrict
		}
		if rule != "" {
			found = append(found, logFinding{call: call, rule: rule, site: enclosingFunction(stack)})
		}
		return true
	})
	return found
}

// kitLevelCall answers the level of a kit trace or debug call.
func kitLevelCall(call *ast.CallExpr) (int, bool) {
	selector, isSelector := call.Fun.(*ast.SelectorExpr)
	if !isSelector || len(call.Args) == 0 {
		return 0, false
	}
	if level, isGuarded := guardedLogMethods[selector.Sel.Name]; isGuarded {
		return level, true
	}
	if selector.Sel.Name != kitLogMethod || len(call.Args) < 2 {
		return 0, false
	}
	level, isLevel := levelSelector(call.Args[0])
	return level, isLevel && level <= guardedLogMethods["Debug"]
}

// isKitWith reports a kit With: arguments, every one a logger constructor.
func isKitWith(call *ast.CallExpr) bool {
	selector, isSelector := call.Fun.(*ast.SelectorExpr)
	if !isSelector || selector.Sel.Name != kitWithMethod || len(call.Args) == 0 {
		return false
	}
	for _, argument := range call.Args {
		inner, isCall := argument.(*ast.CallExpr)
		if !isCall || !isLoggerConstructor(inner) {
			return false
		}
	}
	return true
}

// levelSelector answers the rank of a logger.Level… expression.
func levelSelector(expression ast.Expr) (int, bool) {
	selector, isSelector := unparen(expression).(*ast.SelectorExpr)
	if !isSelector {
		return 0, false
	}
	if pkg, isIdent := selector.X.(*ast.Ident); !isIdent || pkg.Name != kitLoggerPackage {
		return 0, false
	}
	level, isLevel := logLevelOrder[selector.Sel.Name]
	return level, isLevel
}

// levelGuardCall answers the level of `<expr>.IsEnabled(logger.Level…)`.
func levelGuardCall(expression ast.Expr) (int, bool) {
	call, isCall := unparen(expression).(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 {
		return 0, false
	}
	if selector, isSelector := call.Fun.(*ast.SelectorExpr); !isSelector || selector.Sel.Name != levelGuardMethod {
		return 0, false
	}
	return levelSelector(call.Args[0])
}

// guardConditionLevel answers the lowest level a condition proves enabled,
// through && and parentheses only.
func guardConditionLevel(condition ast.Expr, guards map[*ast.Object]int) (int, bool) {
	switch expression := unparen(condition).(type) {
	case *ast.BinaryExpr:
		if expression.Op != token.LAND {
			return 0, false
		}
		left, isLeft := guardConditionLevel(expression.X, guards)
		right, isRight := guardConditionLevel(expression.Y, guards)
		switch {
		case isLeft && isRight:
			return min(left, right), true
		case isLeft:
			return left, true
		default:
			return right, isRight
		}
	case *ast.Ident:
		if expression.Obj == nil {
			return 0, false
		}
		level, isGuard := guards[expression.Obj]
		return level, isGuard
	default:
		return levelGuardCall(expression)
	}
}

// levelGuardVariables answers the variables of file declared once with :=
// from a level guard call and never written again, by scope object.
func levelGuardVariables(file *ast.File) map[*ast.Object]int {
	declared := map[*ast.Object]int{}
	written := map[*ast.Object]bool{}
	markWritten := func(expression ast.Expr) {
		if name, isName := unparen(expression).(*ast.Ident); isName && name.Obj != nil {
			written[name.Obj] = true
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch statement := node.(type) {
		case *ast.AssignStmt:
			for i, target := range statement.Lhs {
				name, isName := target.(*ast.Ident)
				isDeclaration := isName && statement.Tok == token.DEFINE && name.Obj != nil && name.Obj.Decl == statement
				if !isDeclaration {
					markWritten(target)
					continue
				}
				if len(statement.Lhs) != len(statement.Rhs) {
					continue
				}
				if level, isGuard := levelGuardCall(statement.Rhs[i]); isGuard {
					declared[name.Obj] = level
				}
			}
		case *ast.RangeStmt:
			if statement.Tok == token.ASSIGN {
				markWritten(statement.Key)
				if statement.Value != nil {
					markWritten(statement.Value)
				}
			}
		case *ast.UnaryExpr:
			if statement.Op == token.AND {
				markWritten(statement.X)
			}
		case *ast.IncDecStmt:
			markWritten(statement.X)
		}
		return true
	})
	for object := range written {
		delete(declared, object)
	}
	return declared
}

// hasCostlyArgument reports an argument that calls something other than a
// logger constructor, a conversion to a predeclared type, len or cap.
func hasCostlyArgument(call *ast.CallExpr) bool {
	isCostly := false
	for _, argument := range call.Args {
		ast.Inspect(argument, func(node ast.Node) bool {
			switch expression := node.(type) {
			case *ast.FuncLit:
				return false
			case *ast.CallExpr:
				if !isLoggerConstructor(expression) && !isConversionOrBuiltin(expression) {
					isCostly = true
				}
			}
			return !isCostly
		})
	}
	return isCostly
}

func isLoggerConstructor(call *ast.CallExpr) bool {
	selector, isSelector := call.Fun.(*ast.SelectorExpr)
	if !isSelector {
		return false
	}
	pkg, isIdent := selector.X.(*ast.Ident)
	return isIdent && pkg.Name == kitLoggerPackage
}

func isConversionOrBuiltin(call *ast.CallExpr) bool {
	switch function := unparen(call.Fun).(type) {
	case *ast.Ident:
		return conversionsAndBuiltins[function.Name]
	case *ast.ArrayType:
		return true
	}
	return false
}

func unparen(expression ast.Expr) ast.Expr {
	for {
		paren, isParen := expression.(*ast.ParenExpr)
		if !isParen {
			return expression
		}
		expression = paren.X
	}
}

// enclosingFunction names the declaration a node sits in: Receiver.Method,
// a function name, or "var name" for a package-level function literal.
func enclosingFunction(stack []ast.Node) string {
	for _, node := range stack {
		switch declaration := node.(type) {
		case *ast.FuncDecl:
			return functionName(declaration)
		case *ast.ValueSpec:
			if len(declaration.Names) > 0 {
				return "var " + declaration.Names[0].Name
			}
		}
	}
	return ""
}

// functionName is Receiver.Method for a method and the bare name otherwise.
func functionName(function *ast.FuncDecl) string {
	if function.Recv == nil || len(function.Recv.List) == 0 {
		return function.Name.Name
	}
	receiver := function.Recv.List[0].Type
	if star, isStar := receiver.(*ast.StarExpr); isStar {
		receiver = star.X
	}
	if generic, isGeneric := receiver.(*ast.IndexExpr); isGeneric {
		receiver = generic.X
	}
	if generic, isGeneric := receiver.(*ast.IndexListExpr); isGeneric {
		receiver = generic.X
	}
	if name, isName := receiver.(*ast.Ident); isName {
		return name.Name + "." + function.Name.Name
	}
	return function.Name.Name
}

// parseServiceSource parses every non-test source file of the service, with
// identifiers resolved to their scope objects.
func parseServiceSource(t *testing.T) (*token.FileSet, []*ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	var files []*ast.File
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
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		files = append(files, file)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no source found under %s", logKeysSourceRoot)
	}
	return fset, files
}
