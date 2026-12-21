package harness

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// timingBoundNotEnforcedPrefix starts the line that records a timing bound an
// instrumented or TinyGo dispat did not meet.
const timingBoundNotEnforcedPrefix = "timing bound not enforced on an instrumented or TinyGo dispat: "

// TimingBounds is what a test asserts a timing or opportunity bound through:
// a duration, or how many continuations the first node grants before its
// answer hold ends, which holds only where the machine answers promptly.
// With a plain gc dispat it is t itself, and the bound is enforced. With a
// coverage- or race-instrumented one, the two passes of Dockerfile.gotest
// that run six shards at once on a four-vCPU runner, or with a TinyGo one,
// whose single-threaded scheduler answers later and which the TinyGo gate
// runs in six shards too, a bound it misses is logged with the measured
// values instead of failing the test. Correctness assertions never go
// through it.
func TimingBounds(t testing.TB) require.TestingT {
	if !IsInstrumented() && !IsTinyGo() {
		return t
	}
	return timingBoundLogger{t: t}
}

// IsInstrumented reports whether the dispat under test is a coverage- or
// race-instrumented build, which runs several times slower than a plain one:
// a test scales a hard time limit of its own by it, rather than a bound it
// asserts, which goes through TimingBounds.
func IsInstrumented() bool {
	return coverDir() != "" || raceBuild()
}

// timingBoundLogger records a missed bound and lets the test go on, so the
// correctness assertions after it still run.
type timingBoundLogger struct {
	t testing.TB
}

func (l timingBoundLogger) Errorf(format string, args ...any) {
	l.t.Helper()
	l.t.Logf(timingBoundNotEnforcedPrefix+format, args...)
}

func (l timingBoundLogger) FailNow() {}

func (l timingBoundLogger) Helper() { l.t.Helper() }
