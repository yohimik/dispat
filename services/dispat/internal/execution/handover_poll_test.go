// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSlotHandoverNotifiesWithoutReturningTheSuccessorsSlot(t *testing.T) {
	const capacity = 1
	worker := &Worker{slots: make(chan struct{}, capacity)}
	worker.slots <- struct{}{}
	wake := worker.pollNotifications()
	task := &claimedTask{isSlotHandedOver: true}
	worker.releaseTaskSlot(task)
	require.Len(t, worker.slots, capacity)
	require.Len(t, wake, capacity)
}
