// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Whose turn it is to move an output set into a checkout several tasks
// install into (CCME §28.5).
//
// Putting a root in place is two renames: the previous root goes aside, and
// the staged one takes its name. Two installs of one root that interleave
// between them find a root gone that they just saw, or a root back that they
// just moved, so the pair, and the rollback of a pair that failed, belong to
// one install at a time.

import (
	"context"
	"fmt"
	"sync"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	installTurnWaitingLogText       = "the install waits for another install into this checkout"
	installTurnCancelledErrorFormat = "execution: the output set is not installed, the run was cancelled before any of it was moved: %w"
	installTurnWaitingFolderLogKey  = "folder"
)

// installTurn is the turn at one shared checkout. The coordinator owns the
// one of its own checkout.
//
// It covers the whole checkout rather than one root. The turn is held for the
// renames of an install and of its rollback, never while a set is read from
// Git or assembled or while a replaced folder is removed, so a turn per root
// would gain nothing and would need a table to bound. Whoever takes it already
// holds the shared side of the snapshot guard, and takes no other lock while
// it has it.
type installTurn struct {
	mu sync.Mutex
}

// run makes one install's moves when its turn comes. An install cancelled by
// then moves nothing. A nil turn belongs to a checkout one task has to itself.
func (t *installTurn) run(ctx context.Context, request InstallRequest, moves func() error) error {
	if t != nil {
		t.wait(request.Dir, request.Log)
		defer t.mu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf(installTurnCancelledErrorFormat, err)
	}
	return moves()
}

// wait takes the turn, and says so when another install has it.
func (t *installTurn) wait(folder string, log zerolog.Logger) {
	if t.mu.TryLock() {
		return
	}
	if outputLog := executionLogger(log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(installTurnWaitingLogText,
			logger.Str(installTurnWaitingFolderLogKey, folder))
	}
	t.mu.Lock()
}
