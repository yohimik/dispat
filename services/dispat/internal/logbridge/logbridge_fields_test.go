package logbridge

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"runtime/debug"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	fieldKey            = "key"
	fieldMessage        = "encoded field"
	fieldText           = "input"
	fieldEscapedText    = "\n\t\"\\\xff"
	fieldErrorText      = "failed"
	fieldWrapperFormat  = "wrapped %w"
	fieldZoneName       = "east"
	fieldZoneSeconds    = 19800
	fieldPositiveSign   = 1
	fieldNegativeSign   = -1
	fieldZeroDuration   = 0
	fieldTrueValue      = true
	fieldFalseValue     = false
	fieldNullJSON       = `"key":null`
	fieldLoggerPath     = "github.com/yohimik/kit/pkg/logger"
	fieldLoggerVersion  = "v1.0.0-rc.3"
	fieldVersionMessage = "kit logger changed from %s to %s. Compare field.go constructors with TestBridgeWritesEveryKitFieldKindAsKitDoes and update both the table and version"
	fieldMissingMessage = "expected kit logger %s in test build dependencies"
)

type fieldClock struct{}

func (fieldClock) Now() time.Time { return pinnedTime }

type pointerLabel struct{}

func (*pointerLabel) String() string { return fieldText }

type labeledError struct{ pointerLabel }

func (labeledError) Error() string { return fieldErrorText }

func compareField(t *testing.T, field logger.Field) string {
	t.Helper()
	previousFormat, previousClock := zerolog.TimeFieldFormat, zerolog.TimestampFunc
	clock := fieldClock{}
	zerolog.TimeFieldFormat, zerolog.TimestampFunc = time.RFC3339Nano, clock.Now
	t.Cleanup(func() { zerolog.TimeFieldFormat, zerolog.TimestampFunc = previousFormat, previousClock })
	var kitOut, bridgeOut bytes.Buffer
	reference, err := logger.New(logger.Options{
		OverrideSettings: logger.Settings{Level: logger.LevelTrace, Format: logger.FormatJSON, AreFieldsFirst: fieldTrueValue, IsStackOmitted: fieldTrueValue},
		Dependencies:     logger.Dependencies{Output: &kitOut, Clock: clock},
	})
	require.NoError(t, err)
	bridge := FromZerolog(zerolog.New(&bridgeOut).Level(zerolog.TraceLevel).With().Timestamp().Logger())
	reference.Info(fieldMessage, field)
	bridge.Info(fieldMessage, field)
	require.NotEmpty(t, kitOut.String())
	assert.Equal(t, kitOut.String(), bridgeOut.String())
	return bridgeOut.String()
}

func TestBridgeFieldTableNamesKitVersion(t *testing.T) {
	info, ok := debug.ReadBuildInfo()
	require.True(t, ok)
	for _, dependency := range info.Deps {
		if dependency.Path == fieldLoggerPath {
			require.Equal(t, fieldLoggerVersion, dependency.Version, fieldVersionMessage, fieldLoggerVersion, dependency.Version)
			return
		}
	}
	t.Fatalf(fieldMissingMessage, fieldLoggerVersion)
}

func TestBridgeNeverStringsANilStringer(t *testing.T) {
	var missing *stringer
	for _, field := range []logger.Field{logger.Stringer(fieldKey, missing), logger.Any(fieldKey, missing)} {
		assert.NotPanics(t, func() { assert.Contains(t, compareField(t, field), fieldNullJSON) })
	}
}

func TestBridgeWritesEveryKitFieldKindAsKitDoes(t *testing.T) {
	plain := errors.New(fieldErrorText)
	wrapped := fmt.Errorf(fieldWrapperFormat, plain)
	joined := errors.Join(plain, wrapped)
	pair := []error{plain, wrapped}
	label := stringer{name: fieldText}
	var absent *valueError
	var missing *stringer
	for _, test := range []struct {
		name  string
		field logger.Field
	}{
		{fieldStrCase, logger.Str(fieldKey, fieldText)},
		{fieldStrEscapesCase, logger.Str(fieldKey, fieldEscapedText)},
		{fieldIntMinCase, logger.Int(fieldKey, math.MinInt)},
		{fieldIntMaxCase, logger.Int(fieldKey, math.MaxInt)},
		{fieldInt64MinCase, logger.Int64(fieldKey, math.MinInt64)},
		{fieldInt64MaxCase, logger.Int64(fieldKey, math.MaxInt64)},
		{fieldUint64MaxCase, logger.Uint64(fieldKey, math.MaxUint64)},
		{fieldUint64MinCase, logger.Uint64(fieldKey, uint64(fieldZeroCount))},
		{fieldFloat64NaNCase, logger.Float64(fieldKey, math.NaN())},
		{fieldFloat64PosInfCase, logger.Float64(fieldKey, math.Inf(fieldPositiveSign))},
		{fieldFloat64NegInfCase, logger.Float64(fieldKey, math.Inf(fieldNegativeSign))},
		{fieldBoolTrueCase, logger.Bool(fieldKey, fieldTrueValue)},
		{fieldBoolFalseCase, logger.Bool(fieldKey, fieldFalseValue)},
		{fieldTimeUTCCase, logger.Time(fieldKey, pinnedTime)},
		{fieldTimeOffsetCase, logger.Time(fieldKey, pinnedTime.In(time.FixedZone(fieldZoneName, fieldZoneSeconds)))},
		{fieldTimeZeroCase, logger.Time(fieldKey, time.Time{})},
		{fieldDurationPositiveCase, logger.Duration(fieldKey, time.Second)},
		{fieldDurationNegativeCase, logger.Duration(fieldKey, -time.Second)},
		{fieldDurationZeroCase, logger.Duration(fieldKey, fieldZeroDuration)},
		{fieldDurationSubMSCase, logger.Duration(fieldKey, time.Microsecond)},
		{fieldErrPlainCase, logger.Err(plain)},
		{fieldErrWrappedCase, logger.Err(wrapped)},
		{fieldErrJoinedCase, logger.Err(joined)},
		{fieldErrNilCase, logger.Err(nil)},
		{fieldErrTypedNilCase, logger.Err(absent)},
		{fieldNamedErrPlainCase, logger.NamedErr(fieldKey, plain)},
		{fieldNamedErrWrappedCase, logger.NamedErr(fieldKey, wrapped)},
		{fieldNamedErrJoinedCase, logger.NamedErr(fieldKey, joined)},
		{fieldNamedErrNilCase, logger.NamedErr(fieldKey, nil)},
		{fieldNamedErrTypedNilCase, logger.NamedErr(fieldKey, absent)},
		{fieldStrsNilCase, logger.Strs(fieldKey, nil)},
		{fieldStrsEmptyCase, logger.Strs(fieldKey, []string{})},
		{fieldStrsFullCase, logger.Strs(fieldKey, []string{fieldText, fieldEscapedText})},
		{fieldBytesNilCase, logger.Bytes(fieldKey, nil)},
		{fieldBytesEmptyCase, logger.Bytes(fieldKey, []byte{})},
		{fieldBytesFullCase, logger.Bytes(fieldKey, []byte(fieldText))},
		{fieldHexNilCase, logger.Hex(fieldKey, nil)},
		{fieldHexFullCase, logger.Hex(fieldKey, []byte(fieldEscapedText))},
		{fieldStringerValueCase, logger.Stringer(fieldKey, label)},
		{fieldStringerPointerCase, logger.Stringer(fieldKey, &pointerLabel{})},
		{fieldStringerNilCase, logger.Stringer(fieldKey, missing)},
		{fieldStringerErrorCase, logger.Stringer(fieldKey, &labeledError{})},
		{fieldErrsNilCase, logger.Errs(fieldKey, nil)},
		{fieldErrsEmptyCase, logger.Errs(fieldKey, []error{})},
		{fieldErrsPairCase, logger.Errs(fieldKey, pair)},
		{fieldErrsTypedNilCase, logger.Errs(fieldKey, []error{plain, absent})},
		{fieldErrsWithNilCase, logger.Errs(fieldKey, []error{plain, nil})},
		{fieldLazyStringerCase, logger.Lazy(fieldKey, func() any { return label })},
		{fieldLazyErrorsCase, logger.Lazy(fieldKey, func() any { return pair })},
		{fieldLazyNilCase, logger.Lazy(fieldKey, func() any { return nil })},
		{fieldLazyErrorCase, logger.Lazy(fieldKey, func() any { return plain })},
		{fieldAnyStringerCase, logger.Any(fieldKey, label)},
		{fieldAnyErrorsCase, logger.Any(fieldKey, pair)},
		{fieldAnyStructCase, logger.Any(fieldKey, item{Name: fieldText})},
		{fieldAnyMapCase, logger.Any(fieldKey, map[string]string{fieldKey: fieldText})},
		{fieldAnyUintCase, logger.Any(fieldKey, uint(fieldPositiveSign))},
		{fieldAnyFloat32Case, logger.Any(fieldKey, float32(fieldNegativeSign))},
	} {
		t.Run(test.name, func(t *testing.T) { compareField(t, test.field) })
	}
}

const (
	fieldZeroCount            = 0
	fieldErrsTypedNilCase     = "ErrsTypedNil"
	fieldStrCase              = "Str"
	fieldStrEscapesCase       = "StrEscapes"
	fieldIntMinCase           = "IntMin"
	fieldIntMaxCase           = "IntMax"
	fieldInt64MinCase         = "Int64Min"
	fieldInt64MaxCase         = "Int64Max"
	fieldUint64MaxCase        = "Uint64Max"
	fieldUint64MinCase        = "Uint64Min"
	fieldFloat64NaNCase       = "Float64NaN"
	fieldFloat64PosInfCase    = "Float64PosInf"
	fieldFloat64NegInfCase    = "Float64NegInf"
	fieldBoolTrueCase         = "BoolTrue"
	fieldBoolFalseCase        = "BoolFalse"
	fieldTimeUTCCase          = "TimeUTC"
	fieldTimeOffsetCase       = "TimeOffset"
	fieldTimeZeroCase         = "TimeZero"
	fieldDurationPositiveCase = "DurationPositive"
	fieldDurationNegativeCase = "DurationNegative"
	fieldDurationZeroCase     = "DurationZero"
	fieldDurationSubMSCase    = "DurationSubMS"
	fieldErrPlainCase         = "ErrPlain"
	fieldErrWrappedCase       = "ErrWrapped"
	fieldErrJoinedCase        = "ErrJoined"
	fieldErrNilCase           = "ErrNil"
	fieldErrTypedNilCase      = "ErrTypedNil"
	fieldNamedErrPlainCase    = "NamedErrPlain"
	fieldNamedErrWrappedCase  = "NamedErrWrapped"
	fieldNamedErrJoinedCase   = "NamedErrJoined"
	fieldNamedErrNilCase      = "NamedErrNil"
	fieldNamedErrTypedNilCase = "NamedErrTypedNil"
	fieldStrsNilCase          = "StrsNil"
	fieldStrsEmptyCase        = "StrsEmpty"
	fieldStrsFullCase         = "StrsFull"
	fieldBytesNilCase         = "BytesNil"
	fieldBytesEmptyCase       = "BytesEmpty"
	fieldBytesFullCase        = "BytesFull"
	fieldHexNilCase           = "HexNil"
	fieldHexFullCase          = "HexFull"
	fieldStringerValueCase    = "StringerValue"
	fieldStringerPointerCase  = "StringerPointer"
	fieldStringerNilCase      = "StringerNil"
	fieldStringerErrorCase    = "StringerError"
	fieldErrsNilCase          = "ErrsNil"
	fieldErrsEmptyCase        = "ErrsEmpty"
	fieldErrsPairCase         = "ErrsPair"
	fieldErrsWithNilCase      = "ErrsWithNil"
	fieldLazyStringerCase     = "LazyStringer"
	fieldLazyErrorsCase       = "LazyErrors"
	fieldLazyNilCase          = "LazyNil"
	fieldLazyErrorCase        = "LazyError"
	fieldAnyStringerCase      = "AnyStringer"
	fieldAnyErrorsCase        = "AnyErrors"
	fieldAnyStructCase        = "AnyStruct"
	fieldAnyMapCase           = "AnyMap"
	fieldAnyUintCase          = "AnyUint"
	fieldAnyFloat32Case       = "AnyFloat32"
)
