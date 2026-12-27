//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/filter"
	"github.com/yohimik/kit/pkg/clock"
)

func TestPeerReleaseReplanFailsClosedAndLeavesRetainedInputsIntact(t *testing.T) {
	ctx := t.Context()
	f := newRetainedReleaseReplayFixture(t, nil)
	c := f.coordinator
	parent := t.TempDir()
	base := peerReleasePlanningOptions{Inputs: *c.PinnedInputs, Binding: f.options.Binding,
		SemanticGraphDigest: f.compiled.Digest(), MaxPackBytes: c.Limits.MaxPackBytes,
		SourceDirs: map[string]string{"": f.root}, Log: zerolog.Nop(), Clock: clock.System{}, CheckoutDir: parent}
	head, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, head.OID)
	for _, tc := range []struct {
		name, reason string
		alter        func(*testing.T, *peerReleasePlanningOptions)
	}{
		{"captured source missing", "importing pinned planning source", func(t *testing.T, o *peerReleasePlanningOptions) {
			o.SourceDirs = map[string]string{"": filepath.Join(t.TempDir(), "missing-source")}
		}},
		{"signed selection does not exist in the plan", "absent-package", func(t *testing.T, o *peerReleasePlanningOptions) {
			selection, _, err := f.app.pinnedReleaseDocuments(ReleaseOptions{Filter: filter.Filter{Packages: []string{"absent-package"}}})
			require.NoError(t, err)
			o.Inputs.Selection = selection
		}},
		{"signed selection directory does not exist", "absent-directory", func(t *testing.T, o *peerReleasePlanningOptions) {
			var selection pinnedPlanningSelection
			require.NoError(t, json.Unmarshal(o.Inputs.Selection, &selection))
			selection.Dir = "packages/absent-directory"
			var err error
			o.Inputs.Selection, err = json.Marshal(selection)
			require.NoError(t, err)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := base
			tc.alter(t, &bad)
			planned, err := recomputePeerReleasePlan(ctx, bad)
			require.ErrorContains(t, err, tc.reason)
			require.Nil(t, planned)
			requirePlanningCheckoutRemoved(t, parent)
			require.Equal(t, head.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
		})
	}
	planned, err := recomputePeerReleasePlan(ctx, base)
	require.NoError(t, err)
	require.Equal(t, c.PinnedInputs.Repositories[0].PlannedHead, recordGit(t, planned.inputs.root, "rev-parse", "HEAD"))
	require.Equal(t, f.compiled.Digest(), planned.compiled.Digest())
	require.NoError(t, planned.close())
	requirePlanningCheckoutRemoved(t, parent)
}

func TestPinnedReleaseFrameBindingRequiresAnInitializedRunAndValidTaskPolicy(t *testing.T) {
	ctx := t.Context()
	f := newRetainedReleaseReplayFixture(t, nil)
	options := releaseChoreographyBindingCacheOptions{Coordinator: f.coordinator, Compiled: f.compiled,
		Plan: f.selected, Tasks: f.options.Tasks, Templates: f.options.Templates,
		Persist: f.persist, LedgerRootOID: f.options.Ledger.OID}
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)
	for _, tc := range []struct {
		name, reason string
		alter        func(*releaseChoreographyBindingCacheOptions)
	}{
		{"missing retained ledger identity", missingReleaseFramePolicyError, func(o *releaseChoreographyBindingCacheOptions) { o.LedgerRootOID = "" }},
		{"run not initialized", "refs are not initialized", func(o *releaseChoreographyBindingCacheOptions) { o.Coordinator = &execution.Coordinator{} }},
		{"invalid synthetic fallback weight", invalidReleaseSyntheticTemplateError, func(o *releaseChoreographyBindingCacheOptions) {
			o.Tasks = slices.Clone(o.Tasks)
			for i := range o.Tasks {
				if o.Tasks[i].ExecutorOwned && o.Tasks[i].TemplateDigest != "" {
					o.Tasks[i].Weight = 0
					return
				}
			}
			t.Fatal("fixture did not have a first-only executable task")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := options
			tc.alter(&bad)
			resolve, err := f.app.newReleaseChoreographyBindingCache(bad)
			require.ErrorContains(t, err, tc.reason)
			require.Nil(t, resolve)
			require.Equal(t, before.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
		})
	}
	resolve, err := f.app.newReleaseChoreographyBindingCache(options)
	require.NoError(t, err)
	require.NotNil(t, resolve)
	var task string
	for _, spec := range options.Tasks {
		if spec.Kind == execution.KindBuild && !spec.Virtual {
			task = spec.Task
			break
		}
	}
	require.NotEmpty(t, task)
	offline := f.remote + ".offline"
	require.NoError(t, os.Rename(f.remote, offline))
	bindings, err := resolve(ctx, task, f.coordinator.Local.Name)
	require.NoError(t, os.Rename(offline, f.remote))
	require.ErrorContains(t, err, f.remote)
	require.Zero(t, bindings)
	require.Equal(t, before.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
}
