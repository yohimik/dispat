// Package logbridge lets a package that logs through kit's logger write
// through the run's zerolog logger while dispat moves from one to the other,
// so a line is the same bytes whichever side of the move wrote it. It goes
// one way only, from zerolog to kit: a package that still logs through
// zerolog is handed nothing by a converted one, which is why packages are
// converted callee first. The package goes away with dispat's last zerolog
// call.
package logbridge

import (
	"fmt"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"
)

// FromZerolog returns a kit logger that writes every event through log, with
// log's level, context fields and timestamp, exactly as log itself would.
func FromZerolog(log zerolog.Logger) *logger.Logger {
	return logger.Wrap(logger.WrapOptions{
		OverrideSettings: logger.WrapSettings{IsStackOmitted: true},
		Dependencies:     logger.WrapDependencies{Backend: &zerologBackend{log: log}},
	})
}

// What a backend knows about its logger's writer.
const (
	writerUnknown uint32 = iota
	writerPresent
	writerAbsent
)

// zerologBackend writes kit events through a zerolog logger. It is shared by
// every goroutine that holds the kit logger, so the writer answer is atomic.
type zerologBackend struct {
	log    zerolog.Logger
	writer atomic.Uint32
}

// IsEnabled answers zerolog's own level checks and, only when they pass,
// whether the logger has a writer at all.
func (b *zerologBackend) IsEnabled(level logger.Level) bool {
	threshold := ZerologLevel(level)
	if threshold < b.log.GetLevel() || threshold < zerolog.GlobalLevel() {
		return false
	}
	return b.hasWriter()
}

// hasWriter reports whether the logger has a writer, which only the zero
// zerolog.Logger and the loggers derived from it lack: zerolog drops their
// events at every level while their level still reads as debug. It asks
// zerolog once, lazily, and keeps the answer.
//
// The probe is a copy of the logger that every level lets through, with the
// backend as its sampler. zerolog consults a sampler only after it has found a
// writer and passed the level checks, and the backend answers no, so no event
// is taken from zerolog's pool: Sample being called is the answer. The caller
// has already passed the global level, so a probe at panic level passes it too.
// With sampling disabled process-wide (zerolog.DisableSampling), zerolog hands
// back an event instead, which the probe discards once.
func (b *zerologBackend) hasWriter() bool {
	switch b.writer.Load() {
	case writerPresent:
		return true
	case writerAbsent:
		return false
	}
	probe := b.log.Level(zerolog.TraceLevel).Sample(b)
	if event := probe.WithLevel(zerolog.PanicLevel); event != nil {
		event.Discard()
		b.writer.Store(writerPresent)
		return true
	}
	if b.writer.Load() == writerPresent {
		return true
	}
	if zerolog.GlobalLevel() > zerolog.PanicLevel {
		// The global level moved during the probe: no answer to keep.
		return false
	}
	b.writer.CompareAndSwap(writerUnknown, writerAbsent)
	return b.writer.Load() == writerPresent
}

// Sample is the probe's sampler (see hasWriter); it is never the sampler of a
// logger that writes.
//
//namingcheck:exempt zerolog's Sampler interface names it
func (b *zerologBackend) Sample(zerolog.Level) bool {
	b.writer.Store(writerPresent)
	return false
}

func (b *zerologBackend) Log(level logger.Level, message string, fields ...logger.Field) {
	event := b.log.WithLevel(ZerologLevel(level))
	if event == nil {
		return
	}
	for _, field := range fields {
		event = appendField(event, field)
	}
	event.Msg(message)
}

// NewInterfaceField preserves zerolog's Interface encoding for callers that
// explicitly selected it, even for values with a typed kit representation.
func NewInterfaceField(key string, value any) logger.Field {
	return logger.Any(key, interfaceValue{value: value})
}

type interfaceValue struct{ value any }

// appendField writes ordinary fields the way kit's own JSON encoder does, which is
// zerolog's method for the value's type.
func appendField(event *zerolog.Event, field logger.Field) *zerolog.Event {
	if field.IsOmitted() {
		return event
	}
	switch value := field.Value.(type) {
	case interfaceValue:
		return event.Interface(field.Key, value.value)
	case string:
		return event.Str(field.Key, value)
	case int:
		return event.Int(field.Key, value)
	case int64:
		return event.Int64(field.Key, value)
	case uint64:
		return event.Uint64(field.Key, value)
	case float64:
		return event.Float64(field.Key, value)
	case bool:
		return event.Bool(field.Key, value)
	case time.Time:
		return event.Time(field.Key, value)
	case time.Duration:
		return event.Dur(field.Key, value)
	case error:
		return event.AnErr(field.Key, value)
	case []string:
		return event.Strs(field.Key, value)
	case []byte:
		return event.Bytes(field.Key, value)
	case logger.HexBytes:
		return event.Hex(field.Key, value)
	case []error:
		return event.Errs(field.Key, value)
	case fmt.Stringer:
		// A nil pointer cannot call a value receiver's String method.
		receiver := reflect.ValueOf(value)
		if receiver.Kind() == reflect.Pointer && receiver.IsNil() {
			return event.Interface(field.Key, nil)
		}
		return event.Stringer(field.Key, value)
	}
	return event.Interface(field.Key, field.Value)
}

// ZerologLevel is zerolog's level for a kit level, and zerolog.Disabled for
// anything that is not one of kit's six.
func ZerologLevel(level logger.Level) zerolog.Level {
	switch level {
	case logger.LevelTrace:
		return zerolog.TraceLevel
	case logger.LevelDebug:
		return zerolog.DebugLevel
	case logger.LevelInfo:
		return zerolog.InfoLevel
	case logger.LevelWarn:
		return zerolog.WarnLevel
	case logger.LevelError:
		return zerolog.ErrorLevel
	case logger.LevelFatal:
		return zerolog.FatalLevel
	}
	return zerolog.Disabled
}
