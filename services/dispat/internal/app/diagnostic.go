package app

import (
	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

// logError writes a failure with its ordered diagnostic fields, followed by
// any fields specific to the place that reports it.
func (a *App) logError(message string, err error, fields ...logger.Field) {
	logAppError(a.log, message, err, fields...)
}

func logAppError(log zerolog.Logger, message string, err error, fields ...logger.Field) {
	logbridge.FromZerolog(log).Error(message, append(appErrorFields(err), fields...)...)
}

func appErrorFields(err error) []logger.Field {
	fields := []logger.Field{logger.Err(err)}
	if code := config.DiagnosticCode(err); code != "" {
		fields = append(fields, logger.Str("code", code))
	}
	if category := execution.DiagnosticCategory(err); category != "" {
		fields = append(fields, logger.Str("category", category))
	}
	return execution.AppendIdentityFields(fields, err)
}
