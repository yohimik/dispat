// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"log/slog"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

// gitLogger checks the public zerolog sink's thresholds before wrapping it so
// disabled trace and debug paths do not allocate a bridge or build fields.
func gitLogger(sink zerolog.Logger, level logger.Level) *logger.Logger {
	threshold := logbridge.ZerologLevel(level)
	if threshold < sink.GetLevel() || threshold < zerolog.GlobalLevel() || threshold == zerolog.Disabled {
		return nil
	}
	// With the level checks satisfied, zerolog's Enabled reports whether
	// the sink has a writer. Git events use levels at or below error.
	if !zerolog.NewSlogHandler(sink).Enabled(context.Background(), slog.LevelError) {
		return nil
	}
	return logbridge.FromZerolog(sink)
}
