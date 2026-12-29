package cli

import (
	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
)

// logConfigError writes one pre-command refusal with whatever names it
// carries for itself: the numbered code, and, for the refusals of the
// distributed execution profile, the outcome class beside it. An error
// carrying neither is logged exactly as it always was.
func logConfigError(log zerolog.Logger, err error, message string, extra ...logger.Field) {
	fields := []logger.Field{logger.Err(err)}
	if code := config.DiagnosticCode(err); code != "" {
		fields = append(fields, logger.Str("code", code))
	}
	if category := execution.DiagnosticCategory(err); category != "" {
		fields = append(fields, logger.Str("category", category))
	}
	fields = execution.AppendIdentityFields(fields, err)
	logbridge.FromZerolog(log).Error(message, append(fields, extra...)...)
}
