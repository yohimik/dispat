package writer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/manifest"
)

func TestAquaRefusesUnsafeSourcesBeforeChangingAnyEntry(t *testing.T) {
	const (
		file         = "aqua.yaml"
		mode         = 0o600
		dep          = "tool"
		next         = "v2"
		header       = "packages:\n"
		existing     = "  - name: tool@v1\n"
		malformed    = "packages: ["
		wrong        = "packages: {}"
		flow         = "  - {name: tool@v1}\n"
		blockName    = "  - name: |\n      tool\n"
		blockVersion = "  - name: tool\n    version: |\n      v1\n"
		unsafe       = "v2\nextra"
	)
	for _, tc := range []struct{ source, value, reason string }{
		{malformed, next, "yaml"},
		{wrong, next, "sequence"},
		{header + existing + flow, next, "flow-style"},
		{header + existing + blockName, next, "block-scalar"},
		{header + existing + blockVersion, next, "block-scalar"},
		{header + existing, unsafe, "refusing"},
	} {
		path := filepath.Join(t.TempDir(), file)
		require.NoError(t, os.WriteFile(path, []byte(tc.source), mode))
		_, err := rewriteAqua(path, "", []Edit{{Name: dep, Kind: manifest.KindDependencies, Range: tc.value}})
		require.ErrorContains(t, err, tc.reason)
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, tc.source, string(got))
	}
}
