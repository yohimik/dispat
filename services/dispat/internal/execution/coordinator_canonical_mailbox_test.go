// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanonicalMailboxCollisionPreservesTheCoordinator(t *testing.T) {
	current := &GitMailbox{endpoint: coordinatorErrorsEndpoint}
	refused := &GitMailbox{endpoint: coordinatorErrorsOther}
	t.Run("before binding", func(t *testing.T) {
		coordinator := &Coordinator{Local: LocalNode{Name: coordinatorErrorsLocal},
			mailboxes: map[string]*GitMailbox{coordinatorErrorsLocal: current}}
		require.ErrorContains(t, coordinator.SetCanonicalChoreographyMailbox(refused.endpoint, refused),
			coordinatorMailboxCollisionError)
		assert.Empty(t, coordinator.CanonicalEndpoint)
		assert.Nil(t, coordinator.canonicalMailbox)
		assert.Same(t, current, coordinator.mailboxes[coordinatorErrorsLocal])
	})
	t.Run("after binding", func(t *testing.T) {
		coordinator := &Coordinator{Local: LocalNode{Name: coordinatorErrorsLocal}}
		require.NoError(t, coordinator.SetCanonicalChoreographyMailbox(current.endpoint, current))
		require.ErrorContains(t, coordinator.SetCanonicalChoreographyMailbox(refused.endpoint, refused),
			coordinatorMailboxCollisionError)
		assert.Equal(t, current.endpoint, coordinator.CanonicalEndpoint)
		assert.Same(t, current, coordinator.canonicalMailbox)
		assert.Same(t, current, coordinator.mailboxes[coordinatorErrorsLocal])
	})
}
