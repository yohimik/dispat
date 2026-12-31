// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package main

import (
	"go/parser"
	"go/token"
	"testing"
)

// A helper called once per task can have cheap arguments and no local loop.
// Only the package rule can detect the two unguarded calls in this fixture.
func TestTaskLogPackagesRejectUnguardedCalls(t *testing.T) {
	const source = `package fixture
func task() {
	log.Debug("starting")
	log.Trace("running")
	if log.IsEnabled(logger.LevelDebug) {
		log.Debug("finishing")
	}
}`
	for _, folder := range []string{"internal/execution", "internal/app"} {
		t.Run(folder, func(t *testing.T) {
			file, err := parser.ParseFile(token.NewFileSet(), folder+"/task.go", source, 0)
			if err != nil {
				t.Fatal(err)
			}
			_, strict := strictLogPackages[folder]
			got := unguardedLogCalls(file, strict)
			if len(got) != 2 || got[0].rule != ruleStrict || got[1].rule != ruleStrict {
				t.Errorf("expected two strict package findings for task helpers, got %v", got)
			}
		})
	}
}
