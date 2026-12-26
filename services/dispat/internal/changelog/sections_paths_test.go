package changelog

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNoChangesLineRequiresBothEmptyNotesAndNoDependencyUpdates(t *testing.T) {
	rel := sectionsRelease()
	f := Format{}.withDefaults()
	require.False(t, carriesNoChangesLine(rel, f))
	rel.Updates = nil
	require.False(t, carriesNoChangesLine(rel, f))
	rel.Units = nil
	require.True(t, carriesNoChangesLine(rel, f))
	rel.FixedRide = true
	require.True(t, carriesNoChangesLine(rel, f))
}

func TestRecordLinkFallbackNeverExpandsUnknownNamesOrMalformedHosts(t *testing.T) {
	const (
		known   = "commit"
		unknown = "absent"
		bad     = "https://%zz"
		value   = "abc"
	)
	lookup := scoped(nil, map[string]string{known: value})
	got, ok := lookup(known)
	require.True(t, ok)
	require.Equal(t, value, got)
	got, ok = lookup(unknown)
	require.False(t, ok)
	require.Empty(t, got)
	require.False(t, IsPublicGitHub(bad))
}
