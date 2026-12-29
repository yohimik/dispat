// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestDeclaredOutputPathUsesTheMostSpecificMatchingCheckout(t *testing.T) {
	taskRoot := t.TempDir()
	fleet := filepath.Join(taskRoot, "fleet")
	child := filepath.Join(taskRoot, "child")
	mappings := []OutputPathMapping{
		{SourceRoot: "/fleet/repo", TaskRoot: child, Roots: []string{`dist\target`}},
		{SourceRoot: "/fleet", TaskRoot: fleet, Roots: []string{"repo/dist"}},
	}
	env := []string{
		"DISPAT_OUTPUT_PATH=/fleet/repo/dist/target/report.json",
		"DISPAT_OUTPUT_FALLBACK=/fleet/repo/dist/other/report.json",
		"DISPAT_OUTPUT_NEIGHBOR=/fleet/repo/dist-backup/report.json",
	}
	require.Equal(t, []string{
		"DISPAT_OUTPUT_PATH=" + filepath.Join(child, "dist", "target", "report.json"),
		"DISPAT_OUTPUT_FALLBACK=" + filepath.Join(fleet, "repo", "dist", "other", "report.json"),
		env[2],
	}, RemapOutputEnvironment(env, mappings))
	require.Equal(t, "DISPAT_OUTPUT_PATH=/fleet/repo/dist/target/report.json", env[0])
}

func TestDeclaredOutputPathDistinguishesHostRootsFromRelativeAndForeignShares(t *testing.T) {
	taskRoot := t.TempDir()
	for _, tc := range []struct {
		name, source, value, want string
		roots                     []string
	}{
		{"filesystem root", "/", "/dist/report.json", filepath.Join(taskRoot, "dist", "report.json"), []string{"dist"}},
		{"relative root", "checkout", "checkout/dist/report.json", "checkout/dist/report.json", []string{"dist"}},
		{"exact windows root", `C:\source`, `c:\SOURCE`, taskRoot, []string{"."}},
		{"exact unix root", "/source", "/source", taskRoot, []string{"."}},
		{"unc source", `\\Server\Share\source`, `//server/share/SOURCE/dist/report.json`, filepath.Join(taskRoot, "dist", "report.json"), []string{"dist"}},
		{"unix path with share-like name", `\\Server\Share\source`, "/server/share/source/dist/report.json", "/server/share/source/dist/report.json", []string{"dist"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mappings := []OutputPathMapping{{SourceRoot: tc.source, TaskRoot: taskRoot, Roots: tc.roots}}
			require.Equal(t, []string{"DISPAT_OUTPUT_REPORT=" + tc.want},
				RemapOutputEnvironment([]string{"DISPAT_OUTPUT_REPORT=" + tc.value}, mappings))
		})
	}

	captured := []plan.Output{
		{Name: "plain", Value: filepath.Join("dist", "report.json")},
		{Name: "sibling", Value: filepath.Join(taskRoot, "dist-backup", "report.json")},
		{Name: "report", Value: filepath.Join(taskRoot, "dist", "report.json")},
	}
	RemapCapturedOutputs(captured, []OutputPathMapping{{
		SourceRoot: "/", TaskRoot: taskRoot, Roots: []string{"dist"},
	}})
	require.Equal(t, []plan.Output{
		{Name: "plain", Value: filepath.Join("dist", "report.json")},
		{Name: "sibling", Value: filepath.Join(taskRoot, "dist-backup", "report.json")},
		{Name: "report", Value: "/dist/report.json"},
	}, captured)
}
