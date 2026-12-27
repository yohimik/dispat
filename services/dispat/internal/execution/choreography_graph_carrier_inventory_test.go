// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"os/exec"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestChoreographyGraphCarrierRefusesSubstitutedTaskInventory(t *testing.T) {
	f := newCompleteGraphCarrierFixture(t)
	peer := f.endpoint.second(t)
	const maxBytes = 1 << 20
	remoteGit := &gitx.LocalGitx{Dir: f.endpoint.endpoint, Log: zerolog.Nop()}
	updateTaskRef := func(t *testing.T, branch string, oid string) {
		t.Helper()
		ref := "refs/heads/" + branch
		args := []string{"-C", f.endpoint.endpoint, "update-ref"}
		if oid == "" {
			args = append(args, "-d", ref)
		} else {
			args = append(args, ref, oid)
		}
		out, err := exec.CommandContext(t.Context(), "git", args...).CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	requireRefused := func(t *testing.T, want string) {
		t.Helper()
		carrier, root, err := peer.mailbox.ReadChoreographyGraphCarrier(t.Context(), f.binding, f.bootstrap, maxBytes)
		require.EqualError(t, err, want)
		require.Zero(t, carrier)
		require.Empty(t, root)
		require.Equal(t, f.complete, remoteChoreographyOID(t, f.endpoint, FormatChoreographyLedgerBranch(f.binding.Run)))
	}
	requireRecovered := func(t *testing.T) {
		t.Helper()
		carrier, root, err := peer.mailbox.ReadChoreographyGraphCarrier(t.Context(), f.binding, f.bootstrap, maxBytes)
		require.NoError(t, err)
		require.Equal(t, f.root, root)
		require.Equal(t, f.carrier.Tasks, carrier.Tasks)
	}

	t.Run("a different branch keeps the inventory count unchanged", func(t *testing.T) {
		other := FormatChoreographyTaskBranch(f.binding.Run, "core:other")
		updateTaskRef(t, other, f.taskRoot)
		updateTaskRef(t, f.spec.Branch, "")
		requireRefused(t, fmt.Sprintf(graphRootAdditionalTaskRefErrorFormat, other))
		updateTaskRef(t, f.spec.Branch, f.taskRoot)
		updateTaskRef(t, other, "")
		requireRecovered(t)
	})
	t.Run("a valid reservation has a different object identity", func(t *testing.T) {
		reservation := &Reservation{Header: Header{Protocol: ChoreographyProtocolVersion,
			Kind: f.spec.Kind, Run: f.binding.Run, Generation: f.binding.Generation, PlanDigest: f.binding.PlanDigest,
			Task: f.spec.Task, Attempt: 1, Branch: f.spec.Branch, IssuedAt: "2025-01-01T00:00:00Z"},
			BootstrapOID: f.bootstrap, MaxAttempts: maxPlacementAttempts}
		remoteMailbox := NewGitMailbox(f.endpoint.endpoint, remoteGit, f.endpoint.signer, zerolog.Nop())
		fork, err := remoteMailbox.PrepareChoreographyReservation(t.Context(), reservation)
		require.NoError(t, err)
		require.NotEqual(t, f.taskRoot, fork)
		updateTaskRef(t, f.spec.Branch, fork)
		requireRefused(t, fmt.Sprintf(graphRootTaskRootMismatchErrorFormat, f.spec.Branch))
		updateTaskRef(t, f.spec.Branch, f.taskRoot)
		requireRecovered(t)
	})
}
