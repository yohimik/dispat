package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestWorkspacePinArtifactTwinsAndExplicitOverride(t *testing.T) {
	const stored = "0123456789abcdef0123456789abcdef01234567"
	const current = "89abcdef0123456789abcdef0123456789abcdef"
	const canonical = "DISPAT_ARTIFACT_PACKAGE_LIB"
	const legacy = "DISPAT_OUTPUT_PACKAGE_LIB"
	pins := &workspacePins{}
	release := &plan.Release{Pkg: &model.Package{Name: "lib", Repository: "source"}}
	require.NoError(t, pins.remember("source", release, stored))
	for _, row := range []struct {
		env  []string
		want string
	}{
		{nil, stored},
		{[]string{legacy + "=" + current}, current},
		{[]string{canonical + "=" + current}, current},
		{[]string{canonical + "=" + current, legacy + "=" + current}, current},
		{nil, stored},
	} {
		env := pins.environment(row.env)
		require.Equal(t, row.want, lastPinValue(env, canonical))
		require.Equal(t, row.want, lastPinValue(env, legacy))
	}
}
