// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

// Package logtest gives tests the kit loggers they log through: one that
// writes every event to a buffer as a JSON line, and one that writes nothing.
//
// Tests import it instead of building a logger themselves, so that the move
// from zerolog to kit's encoder changes this file and no test. Until that move
// the capturing logger is zerolog behind logbridge, the bytes the CLI writes
// today; afterwards it is kit's own JSON encoder, which adds a "time" key to
// every line. A test that reads lines through Lines sees the same fields
// either way; one that compares raw lines will have to change at the move.
//
// It is for tests only. No package of the service imports it outside a
// _test.go file.
package logtest

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
)

// lineTerminatorRoom is the byte the scanner needs beyond the longest line,
// which is at most everything written.
const lineTerminatorRoom = 1

// Capture returns a logger that writes every event, trace and up, to out as
// one JSON line, with no timestamp.
func Capture(out io.Writer) *logger.Logger { return CaptureAt(out, logger.LevelTrace) }

// CaptureAt is Capture that drops the events below level.
func CaptureAt(out io.Writer, level logger.Level) *logger.Logger {
	return logbridge.FromZerolog(zerolog.New(out).Level(logbridge.ZerologLevel(level)))
}

// Silent returns a logger that writes nothing and enables no level, so a
// guarded trace line costs nothing in a test either.
func Silent() *logger.Logger { return logger.Nop() }

// Lines decodes what a capturing logger wrote, one map per line, and fails the
// test on a line that is not a JSON object.
func Lines(t testing.TB, written string) []map[string]any {
	t.Helper()
	var lines []map[string]any
	scanner := bufio.NewScanner(strings.NewReader(written))
	scanner.Buffer(nil, len(written)+lineTerminatorRoom)
	for scanner.Scan() {
		if scanner.Text() == "" {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			t.Fatalf("logtest: line %q is not a JSON object: %v", scanner.Text(), err)
		}
		lines = append(lines, line)
	}
	return lines
}
