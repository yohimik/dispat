package cli

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestConfiguredHelpersRefuseUnknownLocationsAndSelections(t *testing.T) {
	const cfg = "dispat.json"
	const parser = "{}"
	const missing = "pkg:absent"
	const noAction = "exit 9"
	const failure = 1
	const usage = 2
	const location = "invalid --in"
	const selection = "cannot resolve what to iterate over"
	const expansion = "--consumers expands"
	const changed = "cannot evaluate --changed"
	root := t.TempDir()
	t.Chdir(root)
	writeDiagnosticsConfig(t, root, cfg, parser)
	for _, tc := range []struct {
		args   []string
		code   int
		reason string
	}{
		{[]string{"if", "CI", "--then", noAction, "--in", missing}, failure, location},
		{[]string{"for", "item", "--do", noAction, "--in", missing}, failure, location},
		{[]string{"for", "-p", "absent", "--do", noAction}, failure, selection},
		{[]string{"if", "--changed", "--consumers", "--then", noAction}, usage, expansion},
		{[]string{"if", "--changed", "--since", "absent", "--then", noAction}, failure, changed},
	} {
		code, out, errOut := runDiagnosticsCLI(t, tc.args...)
		require.Equal(t, tc.code, code, out+errOut)
		require.Contains(t, out+errOut, tc.reason)
	}
}
func TestConfiguredLoopPassesEachSelectedPackageToItsCommand(t *testing.T) {
	const cfg = "dispat.json"
	const parser = "{}"
	const pkg = "core"
	const echo = "echo selected-$DISPAT_PACKAGE"
	const line = "selected-core"
	root := t.TempDir()
	t.Chdir(root)
	writeDiagnosticsConfig(t, root, cfg, parser)
	code, out, errOut := runDiagnosticsCLI(t, "for", "-p", pkg, "--do", echo)
	require.Zero(t, code, errOut)
	require.Contains(t, out, line)
}
