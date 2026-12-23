// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

// TestReservationRootsNotWrittenAheadSayWhy: a sweep whose tasks cannot be
// listed writes no reservation root ahead, and says why at debug instead of
// dropping the error.
func TestReservationRootsNotWrittenAheadSayWhy(t *testing.T) {
	var logged strings.Builder
	a := &App{cfg: &config.File{}, log: zerolog.New(&logged).Level(zerolog.DebugLevel)}
	drafts := a.sweepReservationDrafts(&execution.Coordinator{}, &scriptWork{}, []string{"core"})
	assert.Nil(t, drafts)
	assert.Contains(t, logged.String(), `"level":"debug"`)
	assert.Contains(t, logged.String(), `"message":"`+sweepReservationsSkippedMessage+`"`)
	assert.Contains(t, logged.String(), `"error":`)
}
