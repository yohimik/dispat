//go:build !tinygo

package cli

import (
	"bytes"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestVerboseVersionNamesTheBuildTreasury: a verbose --version names the treasury wallet the release build
// stamped (none in this unstamped test binary), and the plain --version that install scripts and CI jobs run
// stays the version line alone. The stamped case is scripts/treasury-ldflags-test.sh's.
func TestVerboseVersionNamesTheBuildTreasury(t *testing.T) {
	version := "dispat dev (" + runtime.GOOS + "_" + runtime.GOARCH + ")\n"
	for level, expected := range map[string]string{
		"trace": version + "treasury wallet: none\n",
		"debug": version + "treasury wallet: none\n",
		"info":  version,
		"warn":  version,
	} {
		var stdout, stderr bytes.Buffer
		code := Run([]string{"--version", "--log-level", level}, &stdout, &stderr)
		assert.Equal(t, 0, code, level)
		assert.Equal(t, logo+"\n\n"+expected, stdout.String(), level)
	}
}
