package scanner

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAquaReportsTheInvalidPackageAndDropsDynamicVersions(t *testing.T) {
	for _, tc := range []struct{ body, reason string }{
		{"[]", "document must be a mapping"},
		{"packages: true", "packages must be a sequence"},
		{"packages: [name]", "packages[0] must be a mapping"},
		{"packages: [{}]", "packages[0] needs name or import"},
	} {
		_, err := parseAqua(importRootFile, []byte(tc.body))
		require.ErrorContains(t, err, tc.reason)
	}
	const document = `packages:
 - name: first
   version_expr: dynamic
 - name: second
   go_version_file: go.mod
 - name: third
`
	parsed, err := parseAqua(importRootFile, []byte(document))
	require.NoError(t, err)
	require.Empty(t, parsed.Deps)
	require.Equal(t, []string{"first: version_expr is dynamic and was not evaluated", "second: go_version_file is dynamic and was not read", "third: no literal version"}, parsed.Dropped)
}
