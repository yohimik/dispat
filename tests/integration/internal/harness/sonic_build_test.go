package harness

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestTheFakeSonicNodeIsInstrumentedOnlyUnderCoverage pins that the fake node's blocks reach the integration
// coverage denominator: under DISPAT_COVERDIR it is built like dispat and writes its counters there.
func TestTheFakeSonicNodeIsInstrumentedOnlyUnderCoverage(t *testing.T) {
	clearBuildSelectionEnv(t)
	t.Setenv("DISPAT_COVERPKG", "")
	require.Empty(t, fakeSonicBuildArgs(), "a plain run builds the fake node plain")
	require.Empty(t, fakeSonicEnv())
	t.Setenv("DISPAT_TEST_RACE", "1")
	require.Empty(t, fakeSonicBuildArgs(), "the race lane keeps the plain fake node")
	require.Empty(t, fakeSonicEnv())
	t.Setenv("DISPAT_TEST_RACE", "")
	t.Setenv("DISPAT_COVERDIR", "/coverage")
	require.Equal(t, []string{"-cover", "-covermode=atomic", "-coverpkg=" + productionCoverpkg()}, fakeSonicBuildArgs())
	require.Contains(t, productionCoverpkg(), "github.com/yohimik/dispat/services/dispat/...", "the scope holds sonictest and fakesonic")
	require.Equal(t, []string{"GOCOVERDIR=/coverage"}, fakeSonicEnv())
}
