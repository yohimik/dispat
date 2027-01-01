// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package groupwork

import (
	"errors"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMinedOutputsReportNestedReturnedFilesAsIntegrityConflict(t *testing.T) {
	parent := filepath.Join("out", "a")
	child := filepath.Join(parent, "b")
	for _, order := range [][2]string{{parent, child}, {child, parent}} {
		t.Run(order[0], func(t *testing.T) {
			root := t.TempDir()
			group, err := NewMinedOutputs(t.Context(), root, order[:])
			require.NoError(t, err)
			defer group.Close()
			first, second := minedDestination(t, group), minedDestination(t, group)
			minedFile(t, first, order[0], "same")
			minedFile(t, second, order[1], "same")
			err = group.Publish(t.Context(), []string{first, second})
			var diagnostic interface {
				DiagnosticCode() string
				DiagnosticCategory() string
			}
			require.ErrorAs(t, err, &diagnostic)
			require.Equal(t, "E227", diagnostic.DiagnosticCode())
			require.Equal(t, "io-integrity", diagnostic.DiagnosticCategory())
			require.ErrorContains(t, err, strconv.Quote(parent))
			require.NoDirExists(t, filepath.Join(root, "out"))
		})
	}
}

func TestMinedOutputsReportNestedReturnedFilesBeforeLiveObstructions(t *testing.T) {
	parent := filepath.Join("out", "a")
	child := filepath.Join(parent, "b")
	sentinel := filepath.Join(parent, "sentinel")
	root := t.TempDir()
	minedFile(t, root, sentinel, "keep")
	group, err := NewMinedOutputs(t.Context(), root, []string{parent, child})
	require.NoError(t, err)
	defer group.Close()
	flat, nested := minedDestination(t, group), minedDestination(t, group)
	minedFile(t, flat, parent, "same")
	minedFile(t, nested, child, "same")

	for _, order := range [][]string{{flat, nested}, {nested, flat}} {
		err = group.Publish(t.Context(), order)
		var diagnostic interface {
			DiagnosticCode() string
			DiagnosticCategory() string
		}
		require.ErrorAs(t, err, &diagnostic)
		require.Equal(t, "E227", diagnostic.DiagnosticCode())
		require.Equal(t, "io-integrity", diagnostic.DiagnosticCategory())
		require.ErrorContains(t, err, strconv.Quote(parent))
		requireMinedFile(t, root, sentinel, "keep")
		require.NoFileExists(t, filepath.Join(root, child))
	}
}

func TestMinedOutputsReportNestedReturnedFilesOnlyWhenBothSelected(t *testing.T) {
	parent := filepath.Join("out", "a")
	child := filepath.Join(parent, "b")
	sentinel := filepath.Join(parent, "sentinel")
	root := t.TempDir()
	minedFile(t, root, sentinel, "keep")
	group, err := NewMinedOutputs(t.Context(), root, []string{parent, child})
	require.NoError(t, err)
	defer group.Close()
	flat, nested := minedDestination(t, group), minedDestination(t, group)
	minedFile(t, flat, parent, "same")
	minedFile(t, nested, child, "same")

	err = group.Publish(t.Context(), []string{flat})
	require.ErrorContains(t, err, "invalid mined script group artifact")
	var diagnostic interface{ DiagnosticCode() string }
	require.False(t, errors.As(err, &diagnostic))
	requireMinedFile(t, root, sentinel, "keep")
	require.NoFileExists(t, filepath.Join(root, child))

	require.NoError(t, group.Publish(t.Context(), []string{nested}))
	requireMinedFile(t, root, sentinel, "keep")
	requireMinedFile(t, root, child, "same")
}
