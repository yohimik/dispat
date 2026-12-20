//go:build !tinygo

package mining

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The release build sets no override: its duty loops and its wait for a final payout pause 30 s.
func TestAReleaseBuildPacesItsDutyLoopsAtThirtySeconds(t *testing.T) {
	require.Empty(t, dutyPaceOverride, "only a linker flag sets the override, and the release build passes none")
	require.Equal(t, 30*time.Second, paced(dutyInterval))
	require.Equal(t, 30*time.Second, (&round{}).finalPoll())
}

// The override only shortens a pause: a longer, zero, negative or malformed value leaves the interval.
func TestThePaceOverrideOnlyShortensAPause(t *testing.T) {
	previous := dutyPaceOverride
	t.Cleanup(func() { dutyPaceOverride = previous })
	for value, want := range map[string]time.Duration{
		"200ms": 200 * time.Millisecond, "1m": dutyInterval, "30s": dutyInterval, "0s": dutyInterval, "-1s": dutyInterval, "soon": dutyInterval,
	} {
		dutyPaceOverride = value
		require.Equal(t, want, paced(dutyInterval), value)
	}
}

// The release build waits the full grace for a claim and a delivery; the override only shortens it.
func TestTheGraceOverrideOnlyShortensTheFirstNodesWaits(t *testing.T) {
	require.Empty(t, graceOverride, "only a linker flag sets the override, and the release build passes none")
	require.Equal(t, outcomeGrace, graced(outcomeGrace))
	require.Equal(t, deliveryTimeout, graced(deliveryTimeout))
	previous := graceOverride
	t.Cleanup(func() { graceOverride = previous })
	for value, want := range map[string]time.Duration{"3s": 3 * time.Second, "1h": outcomeGrace, "0s": outcomeGrace, "late": outcomeGrace} {
		graceOverride = value
		require.Equal(t, want, graced(outcomeGrace), value)
	}
}
