//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestReleaseBindingReplayRequiresExactTemplateAndSignedPredecessors(t *testing.T) {
	f := newRetainedReleaseReplayFixture(t, nil)
	ctx := t.Context()
	options := releaseChoreographyBindingCacheOptions{Coordinator: f.coordinator, Compiled: f.compiled,
		Plan: f.selected, Tasks: f.options.Tasks, Templates: f.options.Templates,
		Persist: f.persist, LedgerRootOID: f.options.Ledger.OID}
	var publish execution.ChoreographyTaskSpec
	for _, task := range options.Tasks {
		if task.LocalAuthority && task.Kind == execution.KindPublish {
			publish = task
		}
	}
	require.NotEmpty(t, publish.Task)
	require.NotEmpty(t, publish.Predecessors)
	before, err := f.persist.LedgerHead(ctx)
	require.NoError(t, err)

	mismatched := options
	mismatched.Templates = slices.Clone(options.Templates)
	index := slices.IndexFunc(mismatched.Templates, func(template execution.ChoreographyCompiledTemplate) bool {
		return template.Task == publish.Task
	})
	require.NotEqual(t, -1, index)
	mismatched.Templates[index].Limits.MaxManifestBytes++
	resolve, err := f.app.newReleaseChoreographyBindingCache(mismatched)
	require.EqualError(t, err, invalidReleaseSyntheticTemplateError)
	require.Nil(t, resolve)

	withoutPackage := options
	withoutPackage.Plan = choreographySpecsErrorsWithoutSpace(options.Plan)
	resolve, err = f.app.newReleaseChoreographyBindingCache(withoutPackage)
	require.ErrorContains(t, err, "has no pinned release frame policy")
	require.Nil(t, resolve)

	wrongRoot := options
	wrongRoot.LedgerRootOID = f.options.BootstrapOID
	resolve, err = f.app.newReleaseChoreographyBindingCache(wrongRoot)
	require.NoError(t, err)
	bindings, err := resolve(ctx, publish.Task, f.coordinator.Local.Name)
	require.ErrorContains(t, err, "cursor")
	require.Zero(t, bindings)

	resolve, err = f.app.newReleaseChoreographyBindingCache(options)
	require.NoError(t, err)
	bindings, err = resolve(ctx, publish.Task, f.coordinator.Local.Name)
	require.ErrorContains(t, err, fmt.Sprintf("task %q", publish.Task))
	require.ErrorContains(t, err, "predecessor")
	require.Zero(t, bindings)
	require.Equal(t, before.OID, recordGit(t, f.remote, "rev-parse", f.options.Ledger.Branch))
}
