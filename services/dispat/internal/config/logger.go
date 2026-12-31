package config

// The loader's own events, on dispat's logger.
//
// kit/pkg/config emits which directories the ascent tried and what it made of
// each, which files a `$ref` pulled in, and which key an edit was written to.
// Those are the answer to "it ran with the wrong config", which otherwise
// looks exactly like a configuration bug until you can see the ascent.
//
// The adapter reads the logger through an atomic pointer rather than holding
// one, because the loader is built when the package is initialised and the
// CLI's boot logger only exists once the flags have been parsed. Nothing is
// logged until UseLogger has been called, which is what a test run wants too.

import (
	"sync/atomic"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	lib "github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/logger"
)

// bootLog is where the loader's events go. Nil until the CLI hands over its
// boot logger.
var bootLog atomic.Pointer[logger.Logger]

// UseLogger points the loader's events at the CLI's boot logger, which is the
// one that exists while the configuration is still being found and read: the
// configured logger is built from the file this is about to load.
func UseLogger(l zerolog.Logger) { bootLog.Store(logbridge.FromZerolog(l)) }

// bootLogger is the kit/pkg/config Loggerx over whatever UseLogger last stored.
type bootLogger struct{}

func (bootLogger) Enabled(level lib.Level) bool {
	l := bootLog.Load()
	if l == nil {
		return false
	}
	return l.IsEnabled(bootLogLevel(level))
}

const bootLogInlineFieldCount = 8

func (bootLogger) Log(level lib.Level, event string, fields ...lib.Field) {
	l := bootLog.Load()
	logLevel := bootLogLevel(level)
	if l == nil || !l.IsEnabled(logLevel) {
		return
	}
	var inlineFields [bootLogInlineFieldCount]logger.Field
	eventFields := inlineFields[:0]
	for _, field := range fields {
		eventFields = append(eventFields, bootLogField(field))
	}
	l.Log(logLevel, event, eventFields...)
}

func bootLogField(field lib.Field) logger.Field {
	switch field.Kind() {
	case lib.KindString:
		return logger.Str(field.Key, field.Text())
	case lib.KindInt:
		return logger.Int64(field.Key, field.Number())
	case lib.KindBool:
		return logger.Bool(field.Key, field.Flag())
	case lib.KindError:
		return logger.NamedErr(field.Key, field.Cause())
	}
	return logbridge.NewInterfaceField(field.Key, field.Value())
}

// Unknown config levels retain the boot logger's debug fallback.
func bootLogLevel(level lib.Level) logger.Level {
	switch level {
	case lib.LevelTrace:
		return logger.LevelTrace
	case lib.LevelDebug:
		return logger.LevelDebug
	case lib.LevelInfo:
		return logger.LevelInfo
	case lib.LevelWarn:
		return logger.LevelWarn
	case lib.LevelError:
		return logger.LevelError
	}
	return logger.LevelDebug
}
