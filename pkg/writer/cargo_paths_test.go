package writer

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCargoVersionLocatorDistinguishesLiteralDotsAndNestedKeys(t *testing.T) {
	const (
		header  = "[dependencies]"
		table   = "dependencies"
		core    = "core"
		literal = "core.version"
		quoted  = "other"
		first   = "1.0"
		second  = "2.0"
		third   = "3.0"
		missing = "absent"
	)
	lines := []string{header, "# retained", "core.version = '1.0'", "\"core.version\" = { version = '2.0' }", "[dependencies.\"other\"]", "version = '3.0'"}
	index := buildTOMLIndex(lines)
	for key, want := range map[string]string{core: first, literal: second, quoted: third} {
		i, lo, hi, ok := cargoVersionSpan(index, lines, table, key)
		require.True(t, ok, key)
		require.Equal(t, want, lines[i][lo:hi])
	}
	_, _, _, ok := cargoVersionSpan(index, lines, table, missing)
	require.False(t, ok)
	_, ok = cargoDependencyName(missing, false)
	require.False(t, ok)
}
