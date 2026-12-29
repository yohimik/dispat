// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// TestAdmittedOutputsNameTheWorkerOnlyWhenItIsAnotherNode: the `outputs
// admitted` line names the producing node in `worker` when another node built
// the set, and leaves `worker` out when the first node's own pickup did,
// because the writer of the line is then the node it is about.
func TestAdmittedOutputsNameTheWorkerOnlyWhenItIsAnotherNode(t *testing.T) {
	for _, tc := range []struct {
		name     string
		producer string
		isNamed  bool
	}{
		{name: "another node", producer: "build-a", isNamed: true},
		{name: "the first node's own pickup", producer: "control", isNamed: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newOutputFixture(t, "packages/core")
			fixture.write(t, "dist/app.js", "built\n", 0o644)
			manifest, err := CaptureOutputs(t.Context(), CaptureRequest{
				Git: fixture.git, Dir: fixture.pkgDir, PackagePath: fixture.pkgPath, Roots: []string{"dist"},
				Limits: testLimits,
				Manifest: OutputManifest{Run: "run-1", PlanDigest: "digest", Task: "core:build", Attempt: 1,
					Generation: "generation", Node: tc.producer, Package: "core",
					Platform: Platform{OS: "linux", Arch: "amd64", Dispat: "test"}},
			})
			require.NoError(t, err)
			var out bytes.Buffer
			coordinator := &Coordinator{Run: "run-1", PlanDigest: "digest", Generation: "generation",
				Local: LocalNode{Name: "control"}, Log: zerolog.New(&out),
				Limits: testLimits, outputs: newOutputRegistry(), dispatch: Dispatch{
					Sources:        func(string) []Source { return []Source{{Name: "app", Path: ".", Dir: fixture.dir}} },
					OpenRepository: func(string) *gitx.LocalGitx { return fixture.git },
				}}
			request := release.StageRequest{Dir: t.TempDir(), Release: &plan.Release{
				Pkg: &model.Package{Name: "core", Repository: "app", Dir: fixture.pkgDir,
					Space: &model.Space{BuildOutputs: []string{"dist"}}},
			}}

			require.NoError(t, coordinator.admitOutputs(t.Context(), "core:build", producedOutputs{
				node: tc.producer, store: fixture.git, manifest: manifest, attempt: 1,
			}, request))

			var admitted map[string]any
			for _, line := range strings.Split(out.String(), "\n") {
				if strings.Contains(line, `"message":"artifacts admitted"`) {
					require.NoError(t, json.Unmarshal([]byte(line), &admitted))
				}
			}
			require.NotNil(t, admitted, "the admission is reported:\n%s", out.String())
			worker, isNamed := admitted["worker"]
			assert.Equal(t, tc.isNamed, isNamed, "worker field on %v", admitted)
			if tc.isNamed {
				assert.Equal(t, tc.producer, worker)
			}
		})
	}
}
