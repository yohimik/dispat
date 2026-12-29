// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"log/slog"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

// executionLogger keeps disabled events from allocating a bridge or building
// fields. The zerolog sink still carries the caller's context and format.
func executionLogger(sink zerolog.Logger, level logger.Level) *logger.Logger {
	threshold := logbridge.ZerologLevel(level)
	if threshold < sink.GetLevel() || threshold < zerolog.GlobalLevel() || threshold == zerolog.Disabled {
		return nil
	}
	if !zerolog.NewSlogHandler(sink).Enabled(context.Background(), slog.LevelError) {
		return nil
	}
	return logbridge.FromZerolog(sink)
}
