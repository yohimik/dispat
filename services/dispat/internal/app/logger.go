// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"log/slog"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

// appLogAt checks the legacy sink without allocating a bridge on a disabled
// diagnostic path. The bridge still handles the event and its fields.
func appLogAt(sink zerolog.Logger, level logger.Level) *logger.Logger {
	threshold := logbridge.ZerologLevel(level)
	if threshold < sink.GetLevel() || threshold < zerolog.GlobalLevel() || threshold == zerolog.Disabled {
		return nil
	}
	if !zerolog.NewSlogHandler(sink).Enabled(context.Background(), slog.LevelError) {
		return nil
	}
	return logbridge.FromZerolog(sink)
}
