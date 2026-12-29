// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGrantedAssignmentMustMatchTheInterpretedFrameAndPredecessor(t *testing.T) {
	resolved := ChoreographyTaskBindings{Env: []string{"DISPAT_STAGE=build", "RELEASE_CHANNEL=staging"},
		PredecessorResultOIDs: []string{"verified-predecessor"}}
	digest, err := DigestChoreographyTaskBindings(resolved)
	require.NoError(t, err)
	assignment := Assignment{InputsDigest: "pinned-inputs", BindingsDigest: digest, Env: resolved.Env}
	expected := grantedClaimIdentity{inputsDigest: assignment.InputsDigest,
		identity: resolved, frame: &InterpretedReadyFrame{Bindings: resolved}}
	require.NoError(t, checkGrantedAssignmentBindings(assignment, expected))

	t.Run("substituted predecessor", func(t *testing.T) {
		other := expected
		other.identity.PredecessorResultOIDs = []string{"unverified-predecessor"}
		require.EqualError(t, checkGrantedAssignmentBindings(assignment, other), compiledNoticeIdentityError)
	})

	t.Run("different interpreted frame", func(t *testing.T) {
		other := expected
		other.frame = &InterpretedReadyFrame{Bindings: resolved}
		other.frame.Bindings.Env = []string{"DISPAT_STAGE=build", "RELEASE_CHANNEL=stable"}
		require.EqualError(t, checkGrantedAssignmentBindings(assignment, other), interpretedReadyFrameMismatchError)
	})
}
