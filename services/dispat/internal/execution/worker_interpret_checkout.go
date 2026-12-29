// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/yohimik/kit/pkg/logger"
	"os"
	"path/filepath"
	"strings"
)

const (
	interpretationWorkDir                 = "interpretation"
	interpretationCheckoutDirMode         = 0o700
	interpretationCheckoutRunHexLength    = 32
	interpretationCheckoutSeparator       = "-"
	interpretationCheckoutPatternWildcard = "*"
	interpretationCheckoutAbsentDir       = ""
	interpretationOrphanRemovedMessage    = "interpretation checkouts an earlier process left were removed"
	interpretationOrphanRetainedMessage   = "an interpretation checkout an earlier process left was not removed"
	interpretationCheckoutCountLogField   = "checkouts"
	interpretationCheckoutDirLogField     = "dir"
)

// FormatCheckoutPattern names a private checkout after a digest of its run,
// so a later process can tell which run left it without trusting the run ID
// as a path segment.
func (o InterpretedRunOptions) FormatCheckoutPattern() string {
	return formatInterpretationCheckoutPrefix(o.Bootstrap.Run) + interpretationCheckoutPatternWildcard
}

func formatInterpretationCheckoutPrefix(run string) string {
	sum := sha256.Sum256([]byte(run))
	return hex.EncodeToString(sum[:])[:interpretationCheckoutRunHexLength] + interpretationCheckoutSeparator
}

// resolveInterpretationCheckoutDir is where a serving node keeps private
// interpretation checkouts: under its own state folder, so a process that
// stops with held leases leaves them where its next start can find them.
func (w *Worker) resolveInterpretationCheckoutDir() (string, error) {
	if w.StateDir == interpretationCheckoutAbsentDir {
		return interpretationCheckoutAbsentDir, nil
	}
	dir := filepath.Join(w.StateDir, interpretationWorkDir)
	if err := os.MkdirAll(dir, interpretationCheckoutDirMode); err != nil {
		return interpretationCheckoutAbsentDir, err
	}
	return dir, nil
}

// removeInterpretationCheckouts deletes the checkouts that isRemovable
// selects by run prefix. A checkout that cannot be removed is reported and
// left for a later start; it holds no state a run still needs.
func (w *Worker) removeInterpretationCheckouts(isRemovable func(prefix string) bool) {
	if w.StateDir == interpretationCheckoutAbsentDir {
		return
	}
	dir := filepath.Join(w.StateDir, interpretationWorkDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(interpretationOrphanRetainedMessage,
				logger.Err(err),
				logger.Str(interpretationCheckoutDirLogField, dir))
		}
		return
	}
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		separator := strings.Index(name, interpretationCheckoutSeparator)
		if !entry.IsDir() || separator != interpretationCheckoutRunHexLength ||
			!isRemovable(name[:separator+len(interpretationCheckoutSeparator)]) {
			continue
		}
		path := filepath.Join(dir, name)
		if err := os.RemoveAll(path); err != nil {
			if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn(interpretationOrphanRetainedMessage,
					logger.Err(err),
					logger.Str(interpretationCheckoutDirLogField, path))
			}
			continue
		}
		removed++
	}
	if removed != workerRuntimeNoActiveWork {
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(interpretationOrphanRemovedMessage,
				logger.Int(interpretationCheckoutCountLogField, removed))
		}
	}
}

// removeOrphanInterpretationCheckouts runs once at start, after held slots
// were recovered. No run is installed yet, so every checkout is an orphan
// unless its run still holds physical capacity.
func (w *Worker) removeOrphanInterpretationCheckouts(held []NodeSlotLease) {
	live := make(map[string]bool, len(held))
	for _, lease := range held {
		live[formatInterpretationCheckoutPrefix(lease.Intent.Run)] = true
	}
	w.removeInterpretationCheckouts(func(prefix string) bool { return !live[prefix] })
}

// removeRetiredInterpretationCheckouts removes what earlier processes left
// for a run this node has just retired: retirement proved no lease is held.
func (w *Worker) removeRetiredInterpretationCheckouts(run string) {
	retired := formatInterpretationCheckoutPrefix(run)
	w.removeInterpretationCheckouts(func(prefix string) bool { return prefix == retired })
}
