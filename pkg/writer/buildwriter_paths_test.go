package writer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildCounterReadersLeaveInvalidAndDeferredFilesUntouched(t *testing.T) {
	const (
		mode      = 0o600
		code      = "12"
		plist     = "Info.plist"
		android   = "AndroidManifest.xml"
		gradle    = "build.gradle"
		xcode     = "project.pbxproj"
		pub       = "pubspec.yaml"
		malformed = "<"
		deferred  = "<plist><dict><key>CFBundleVersion</key><string>$(BUILD_NUMBER)</string></dict></plist>"
		empty     = "version: # deferred\n"
		existing  = "version: 1.0.0+12\n"
		nested    = "nested:\n  version: 1.0.0\n"
	)
	for _, name := range []string{plist, android, gradle, xcode, pub} {
		path := filepath.Join(t.TempDir(), name)
		_, err := SetBuild(path, code)
		require.ErrorIs(t, err, os.ErrNotExist)
	}
	for _, tc := range []struct {
		name, content string
		isInvalid     bool
	}{
		{plist, malformed, true}, {android, malformed, true}, {plist, deferred, false},
		{pub, empty, false}, {pub, existing, false}, {pub, nested, false},
	} {
		path := filepath.Join(t.TempDir(), tc.name)
		require.NoError(t, os.WriteFile(path, []byte(tc.content), mode))
		result, err := SetBuild(path, code)
		if tc.isInvalid {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
		require.False(t, result.BuildWritten)
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, tc.content, string(got))
	}
}
