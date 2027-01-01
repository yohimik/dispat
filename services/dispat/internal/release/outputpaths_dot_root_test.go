// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestDotOutputRootRemapsOnlyCheckoutRoot(t *testing.T) {
	const source = "/source/pkg"
	task := t.TempDir()
	for _, tc := range []struct {
		name       string
		roots      []string
		sourcePath string
		taskPath   string
		rewrite    bool
	}{
		{"checkout", []string{"."}, source, task, true},
		{"undeclared child", []string{"."}, source + "/dist/report", filepath.Join(task, "dist", "report"), false},
		{"explicit child", []string{".", "dist"}, source + "/dist/report", filepath.Join(task, "dist", "report"), true},
		{"similarly named child", []string{".", "dist"}, source + "/dist-old/report", filepath.Join(task, "dist-old", "report"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mapping := []OutputPathMapping{{SourceRoot: source, TaskRoot: task, Roots: tc.roots}}
			wantInput, wantOutput := tc.sourcePath, tc.taskPath
			if tc.rewrite {
				wantInput, wantOutput = tc.taskPath, tc.sourcePath
			}
			env := []string{"DISPAT_OUTPUT_REPORT=" + tc.sourcePath, "DISPAT_ARTIFACT_REPORT=" + tc.sourcePath}
			assert.Equal(t, []string{"DISPAT_OUTPUT_REPORT=" + wantInput, "DISPAT_ARTIFACT_REPORT=" + wantInput},
				RemapOutputEnvironment(env, mapping))
			outputs := []plan.Output{{Name: "report", Value: tc.taskPath}}
			RemapCapturedOutputs(outputs, mapping)
			assert.Equal(t, wantOutput, outputs[0].Value)
		})
	}
}
