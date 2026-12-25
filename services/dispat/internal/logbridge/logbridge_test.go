package logbridge

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/yohimik/kit/pkg/logger"
)

var pinnedTime = time.Date(2026, 12, 25, 10, 20, 30, 123456700, time.UTC)

// newRunLogger is a zerolog logger shaped like the CLI's run logger: a level,
// a timestamp in the CLI's layout and, in a distributed run, the sender's
// fields.
func newRunLogger(t *testing.T, out *bytes.Buffer, level zerolog.Level) zerolog.Logger {
	t.Helper()
	previousFormat, previousStamp := zerolog.TimeFieldFormat, zerolog.TimestampFunc
	zerolog.TimeFieldFormat = time.RFC3339Nano
	zerolog.TimestampFunc = func() time.Time { return pinnedTime }
	t.Cleanup(func() { zerolog.TimeFieldFormat, zerolog.TimestampFunc = previousFormat, previousStamp })
	return zerolog.New(out).Level(level).With().Timestamp().Str("role", "worker").Logger()
}

type wrappedError struct{ cause error }

func (e *wrappedError) Error() string { return "read object: " + e.cause.Error() }
func (e *wrappedError) Unwrap() error { return e.cause }

type objectError struct{ code int }

func (e objectError) Error() string                          { return fmt.Sprintf("code %d", e.code) }
func (e objectError) MarshalZerologObject(ev *zerolog.Event) { ev.Int("code", e.code) }

type mapError map[string]string

func (e mapError) Error() string { return "map error" }

type valueError struct{ text string }

func (e valueError) Error() string { return e.text }

type stringer struct{ name string }

func (s stringer) String() string { return "S(" + s.name + ")" }

type item struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

type parityCase struct {
	name string
	zero func(zerolog.Logger)
	kit  func(*logger.Logger)
}

// parityCases are the zerolog calls dispat makes and the kit calls its
// conversions map them to. Each pair must write the same bytes through the
// bridge as the zerolog call writes natively.
func parityCases() []parityCase {
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 600700800, time.UTC)
	zone := time.FixedZone("CET", 2*3600)
	cause := &wrappedError{cause: errors.New("missing")}
	var nilPointer *wrappedError
	var nilMap mapError
	joined := errors.Join(errors.New("first"), errors.New("second"))
	oid := []byte{0xde, 0xad, 0xbe, 0xef}
	return []parityCase{
		{"every level", func(l zerolog.Logger) {
			l.Trace().Msg("t")
			l.Debug().Msg("d")
			l.Info().Msg("i")
			l.Warn().Msg("w")
			l.Error().Msg("e")
			l.WithLevel(zerolog.FatalLevel).Msg("f")
		}, func(l *logger.Logger) {
			l.Trace("t")
			l.Debug("d")
			l.Info("i")
			l.Warn("w")
			l.Error("e")
			l.Log(logger.LevelFatal, "f")
		}},
		{"Str escaping and an empty key", func(l zerolog.Logger) {
			l.Info().Str("s", "<a> \"é\"\n\x00\xff").Str("", "emptykey").Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Str("s", "<a> \"é\"\n\x00\xff"), logger.Str("", "emptykey"))
		}},
		{"Strs nil, empty and full", func(l zerolog.Logger) {
			l.Info().Strs("n", nil).Strs("e", []string{}).Strs("a", []string{"x", "y"}).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Strs("n", nil), logger.Strs("e", []string{}), logger.Strs("a", []string{"x", "y"}))
		}},
		{"Int, Int64 and Uint64 at their extremes", func(l zerolog.Logger) {
			l.Info().Int("i", math.MinInt).Int64("i64", math.MaxInt64).Uint64("u64", math.MaxUint64).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Int("i", math.MinInt), logger.Int64("i64", math.MaxInt64), logger.Uint64("u64", math.MaxUint64))
		}},
		{"sized ints through Int and Uint64", func(l zerolog.Logger) {
			l.Info().Int8("a", -8).Int16("b", -16).Int32("c", -32).Uint8("d", 255).Uint("e", 1).Uint32("f", 32).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Int("a", int(int8(-8))), logger.Int("b", int(int16(-16))), logger.Int("c", int(int32(-32))),
				logger.Int("d", int(uint8(255))), logger.Uint64("e", uint64(uint(1))), logger.Uint64("f", uint64(uint32(32))))
		}},
		{"Float64 including NaN and infinity", func(l zerolog.Logger) {
			l.Info().Float64("a", 1.5).Float64("b", 1e21).Float64("c", 1e-7).Float64("d", 0.1+0.2).
				Float64("n", math.NaN()).Float64("p", math.Inf(1)).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Float64("a", 1.5), logger.Float64("b", 1e21), logger.Float64("c", 1e-7),
				logger.Float64("d", 0.1+0.2), logger.Float64("n", math.NaN()), logger.Float64("p", math.Inf(1)))
		}},
		{"Bool", func(l zerolog.Logger) {
			l.Info().Bool("t", true).Bool("f", false).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Bool("t", true), logger.Bool("f", false))
		}},
		{"Time in UTC, in a zone and zero", func(l zerolog.Logger) {
			l.Info().Time("t", stamp).Time("l", stamp.In(zone)).Time("z", time.Time{}).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Time("t", stamp), logger.Time("l", stamp.In(zone)), logger.Time("z", time.Time{}))
		}},
		{"Dur through Duration", func(l zerolog.Logger) {
			l.Info().Dur("a", 1500*time.Millisecond).Dur("b", time.Nanosecond).Dur("c", 0).
				Dur("d", -3*time.Millisecond).Dur("e", 1234567*time.Nanosecond).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Duration("a", 1500*time.Millisecond), logger.Duration("b", time.Nanosecond),
				logger.Duration("c", 0), logger.Duration("d", -3*time.Millisecond), logger.Duration("e", 1234567*time.Nanosecond))
		}},
		{"Err plain, wrapped, joined, at error level without a stack", func(l zerolog.Logger) {
			l.Warn().Err(errors.New("boom")).Msg("a")
			l.Warn().Err(cause).Msg("b")
			l.Error().Err(joined).Msg("c")
		}, func(l *logger.Logger) {
			l.Warn("a", logger.Err(errors.New("boom")))
			l.Warn("b", logger.Err(cause))
			l.Error("c", logger.Err(joined))
		}},
		{"Err nil, typed nil pointer, nil map, value and object marshaler", func(l zerolog.Logger) {
			l.Warn().Err(nil).Msg("a")
			l.Warn().Err(nilPointer).Msg("b")
			l.Warn().Err(nilMap).Msg("c")
			l.Warn().Err(valueError{"v"}).Msg("d")
			l.Warn().Err(objectError{code: 7}).Msg("e")
		}, func(l *logger.Logger) {
			l.Warn("a", logger.Err(nil))
			l.Warn("b", logger.Err(nilPointer))
			l.Warn("c", logger.Err(nilMap))
			l.Warn("d", logger.Err(valueError{"v"}))
			l.Warn("e", logger.Err(objectError{code: 7}))
		}},
		{"AnErr through NamedErr", func(l zerolog.Logger) {
			l.Info().AnErr("cause", cause).AnErr("none", nil).AnErr("pointer", nilPointer).
				AnErr("object", objectError{code: 1}).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.NamedErr("cause", cause), logger.NamedErr("none", nil),
				logger.NamedErr("pointer", nilPointer), logger.NamedErr("object", objectError{code: 1}))
		}},
		{"Errs through Strs of the messages", func(l zerolog.Logger) {
			l.Error().Errs("critical", []error{cause, joined}).Msg("a")
			l.Error().Errs("critical", nil).Msg("b")
		}, func(l *logger.Logger) {
			l.Error("a", logger.Strs("critical", []string{cause.Error(), joined.Error()}))
			l.Error("b", logger.Strs("critical", nil))
		}},
		{"Bytes and Hex including nil", func(l zerolog.Logger) {
			l.Info().Bytes("b", []byte("a\"b\xff<")).Bytes("bn", nil).Hex("h", oid).Hex("hn", nil).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Bytes("b", []byte("a\"b\xff<")), logger.Bytes("bn", nil), logger.Hex("h", oid), logger.Hex("hn", nil))
		}},
		{"Stringer through Str of String", func(l zerolog.Logger) {
			l.Info().Stringer("s", stringer{"a"}).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Str("s", stringer{"a"}.String()))
		}},
		{"Func through Lazy, and Lazy returning nil or an error", func(l zerolog.Logger) {
			l.Info().Func(func(e *zerolog.Event) { e.Str("lazy", "built") }).Msg("a")
			l.Info().Interface("n", nil).AnErr("e", cause).Msg("b")
		}, func(l *logger.Logger) {
			l.Info("a", logger.Lazy("lazy", func() any { return "built" }))
			l.Info("b", logger.Lazy("n", func() any { return nil }), logger.Lazy("e", func() any { return cause }))
		}},
		{"Interface through Any for the structs, maps and slices dispat passes", func(l zerolog.Logger) {
			l.Info().Interface("struct", item{Name: "<x>", N: 1}).Interface("map", map[string]int{"b": 2, "a": 1}).
				Interface("slice", []item{{Name: "a"}}).Interface("pointer", &item{N: 2}).Msg("m")
		}, func(l *logger.Logger) {
			l.Info("m", logger.Any("struct", item{Name: "<x>", N: 1}), logger.Any("map", map[string]int{"b": 2, "a": 1}),
				logger.Any("slice", []item{{Name: "a"}}), logger.Any("pointer", &item{N: 2}))
		}},
		{"reserved keys are written as zerolog writes them", func(l zerolog.Logger) {
			l.Error().Str("message", "kind").Str("time", "t").Int("level", 3).Str("stack", "s").Str("error", "e").Msg("m")
		}, func(l *logger.Logger) {
			l.Error("m", logger.Str("message", "kind"), logger.Str("time", "t"), logger.Int("level", 3),
				logger.Str("stack", "s"), logger.Str("error", "e"))
		}},
		{"repeated keys stay repeated, past eight fields too", func(l zerolog.Logger) {
			l.Info().Str("a", "1").Str("a", "2").Str("role", "event").Msg("a")
			l.Info().Int("a", 1).Int("b", 2).Int("c", 3).Int("d", 4).Int("e", 5).Int("f", 6).Int("g", 7).Int("h", 8).
				Int("a", 9).Int("i", 10).Msg("b")
		}, func(l *logger.Logger) {
			l.Info("a", logger.Str("a", "1"), logger.Str("a", "2"), logger.Str("role", "event"))
			l.Info("b", logger.Int("a", 1), logger.Int("b", 2), logger.Int("c", 3), logger.Int("d", 4), logger.Int("e", 5),
				logger.Int("f", 6), logger.Int("g", 7), logger.Int("h", 8), logger.Int("a", 9), logger.Int("i", 10))
		}},
		{"an empty message is left out, no fields, Msgf through Sprintf", func(l zerolog.Logger) {
			l.Info().Str("a", "b").Msg("")
			l.Info().Msg("m")
			l.Info().Msgf("n=%d %s", 3, "x")
		}, func(l *logger.Logger) {
			l.Info("", logger.Str("a", "b"))
			l.Info("m")
			l.Info(fmt.Sprintf("n=%d %s", 3, "x"))
		}},
		{"child fields precede event fields", func(l zerolog.Logger) {
			child := l.With().Str("package", "core").Logger()
			child.Debug().Int("attempt", 2).Msg("child")
		}, func(l *logger.Logger) {
			l.With(logger.Str("package", "core")).Debug("child", logger.Int("attempt", 2))
		}},
		{"a child of a child, and a child with every field type", func(l zerolog.Logger) {
			a := l.With().Str("a", "1").Logger().With().Int("b", 2).Logger()
			a.Info().Str("c", "3").Msg("a")
			b := l.With().Str("a", "1").Time("at", stamp).Dur("took", 1500*time.Microsecond).AnErr("cause", cause).
				Hex("oid", []byte{1, 2}).Strs("ss", []string{"x"}).Bool("ok", true).Interface("any", map[string]int{"a": 1}).Logger()
			b.Debug().Int("n", 1).Msg("b")
		}, func(l *logger.Logger) {
			l.With(logger.Str("a", "1")).With(logger.Int("b", 2)).Info("a", logger.Str("c", "3"))
			l.With(logger.Str("a", "1"), logger.Time("at", stamp), logger.Duration("took", 1500*time.Microsecond),
				logger.NamedErr("cause", cause), logger.Hex("oid", []byte{1, 2}), logger.Strs("ss", []string{"x"}),
				logger.Bool("ok", true), logger.Any("any", map[string]int{"a": 1})).Debug("b", logger.Int("n", 1))
		}},
		{"a child with a nil error, a repeated parent key, and an empty child", func(l zerolog.Logger) {
			a := l.With().Err(nil).Str("role", "child").Logger()
			a.Info().Str("role", "event").Msg("a")
			b := l.With().Logger()
			b.Info().Msg("b")
		}, func(l *logger.Logger) {
			l.With(logger.Err(nil), logger.Str("role", "child")).Info("a", logger.Str("role", "event"))
			l.With().Info("b")
		}},
	}
}

func TestFromZerologWritesWhatZerologWrites(t *testing.T) {
	for _, tc := range parityCases() {
		t.Run(tc.name, func(t *testing.T) {
			var direct, bridged bytes.Buffer
			tc.zero(newRunLogger(t, &direct, zerolog.TraceLevel))
			tc.kit(FromZerolog(newRunLogger(t, &bridged, zerolog.TraceLevel)))
			assert.NotEmpty(t, direct.String())
			assert.Equal(t, direct.String(), bridged.String())
		})
	}
}

var (
	zerologLevels = []zerolog.Level{zerolog.TraceLevel, zerolog.DebugLevel, zerolog.InfoLevel, zerolog.WarnLevel,
		zerolog.ErrorLevel, zerolog.FatalLevel, zerolog.PanicLevel, zerolog.NoLevel, zerolog.Disabled}
	kitLevels = []logger.Level{logger.LevelTrace, logger.LevelDebug, logger.LevelInfo, logger.LevelWarn,
		logger.LevelError, logger.LevelFatal}
)

// TestFromZerologAgreesWithZerologOnEveryLevel: for every level a zerolog
// logger can have and every level kit can ask for, the bridge enables what
// zerolog would write and writes the same bytes.
func TestFromZerologAgreesWithZerologOnEveryLevel(t *testing.T) {
	for _, own := range zerologLevels {
		t.Run(own.String(), func(t *testing.T) {
			var direct, bridged bytes.Buffer
			native := newRunLogger(t, &direct, own)
			bridge := FromZerolog(newRunLogger(t, &bridged, own))
			for _, level := range kitLevels {
				event := native.WithLevel(ZerologLevel(level))
				assert.Equal(t, event != nil, bridge.IsEnabled(level), "level %v", level)
				event.Msg("m")
				bridge.Log(level, "m")
			}
			assert.Equal(t, direct.String(), bridged.String())
		})
	}
}

// TestFromZerologOfAWriterlessLoggerIsDisabled: the zero zerolog.Logger, and a
// logger derived from it, has no writer, so zerolog drops every event although
// its level reads as debug. The bridge must say so, or a level guard builds
// fields for nothing.
func TestFromZerologOfAWriterlessLoggerIsDisabled(t *testing.T) {
	for name, zl := range map[string]zerolog.Logger{
		"zero":         {},
		"zero child":   zerolog.Logger{}.With().Str("package", "core").Logger(),
		"zero at info": zerolog.Logger{}.Level(zerolog.InfoLevel),
	} {
		t.Run(name, func(t *testing.T) {
			log := FromZerolog(zl)
			for _, level := range kitLevels {
				assert.Nil(t, zl.WithLevel(ZerologLevel(level)), "zerolog itself writes nothing at %v", level)
				assert.False(t, log.IsEnabled(level), "level %v", level)
			}
			log.Error("hidden", logger.Err(errors.New("boom")))
		})
	}
	// A logger made by zerolog.New(nil) writes to io.Discard: zerolog enables
	// it, and so does the bridge.
	discarding := zerolog.New(nil)
	assert.NotNil(t, discarding.Debug())
	assert.True(t, FromZerolog(discarding).IsEnabled(logger.LevelDebug))
}

func TestFromZerologKeepsTheLevel(t *testing.T) {
	var out bytes.Buffer
	log := FromZerolog(newRunLogger(t, &out, zerolog.InfoLevel))
	isBuilt := false
	log.Debug("hidden", logger.Lazy("costly", func() any { isBuilt = true; return "value" }))
	assert.False(t, log.IsEnabled(logger.LevelDebug))
	assert.True(t, log.IsEnabled(logger.LevelInfo))
	assert.False(t, isBuilt, "a lazy field of a disabled level must not be built")
	assert.Empty(t, out.String())
}

func TestFromZerologOfADisabledLoggerWritesNothing(t *testing.T) {
	log := FromZerolog(zerolog.Nop())
	assert.False(t, log.IsEnabled(logger.LevelFatal))
	log.Error("hidden", logger.Err(errors.New("boom")))
}

// conversionAllocations is what FromZerolog allocates for a logger with a
// writer, once the kit logger it returns outlives the call. Asking whether the
// logger has a writer must add nothing to it.
const conversionAllocations = 2

// convertedSink keeps a converted logger alive past the measured call, as a
// caller that holds it does.
var convertedSink *logger.Logger

// TestFromZerologAllocatesOnlyTheLoggerAndItsBackend pins the cost of a
// conversion, which held packages pay at every call site of a flipped API.
func TestFromZerologAllocatesOnlyTheLoggerAndItsBackend(t *testing.T) {
	zl := zerolog.New(io.Discard).Level(zerolog.InfoLevel).With().Str("role", "worker").Logger()
	assert.Equal(t, float64(conversionAllocations), testing.AllocsPerRun(200, func() {
		convertedSink = FromZerolog(zl)
	}), "a conversion")
	assert.Equal(t, float64(conversionAllocations), testing.AllocsPerRun(200, func() {
		convertedSink = FromZerolog(zl)
		_ = convertedSink.IsEnabled(logger.LevelTrace)
	}), "a conversion and a disabled level check")
	assert.Equal(t, float64(conversionAllocations), testing.AllocsPerRun(200, func() {
		convertedSink = FromZerolog(zl)
		_ = convertedSink.IsEnabled(logger.LevelInfo)
	}), "a conversion and an enabled level check")
}

// TestFromZerologAsksForTheWriterOnce: the writer question is asked lazily
// and its answer kept, so concurrent level checks agree and stay race-free.
func TestFromZerologAsksForTheWriterOnce(t *testing.T) {
	writing, writerless := FromZerolog(zerolog.New(io.Discard)), FromZerolog(zerolog.Logger{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				assert.True(t, writing.IsEnabled(logger.LevelDebug))
				assert.False(t, writerless.IsEnabled(logger.LevelDebug))
			}
		}()
	}
	wg.Wait()
}

func BenchmarkFromZerolog(b *testing.B) {
	zl := zerolog.New(io.Discard).Level(zerolog.InfoLevel).With().Str("role", "worker").Logger()
	b.Run("conversion", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			convertedSink = FromZerolog(zl)
		}
	})
	b.Run("conversion and a guarded trace", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if log := FromZerolog(zl); log.IsEnabled(logger.LevelTrace) {
				log.Trace("m", logger.Int("n", 1))
			}
		}
	})
	b.Run("conversion and an info line", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			FromZerolog(zl).Info("m", logger.Int("n", 1))
		}
	})
}
