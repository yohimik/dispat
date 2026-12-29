package script

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDockerArtifactFileAliasesUseOneMountPath(t *testing.T) {
	runner := &DockerRuntime{}
	for _, pairs := range [][]string{
		{"DISPAT_ARTIFACT=/tmp/dispat-output-fixture", "DISPAT_OUTPUT=/tmp/dispat-output-fixture"},
		{"DISPAT_OUTPUT=/tmp/dispat-output-fixture", "DISPAT_ARTIFACT=/tmp/dispat-output-fixture"},
		{"DISPAT_ARTIFACT=/tmp/dispat-output-fixture"},
		{"DISPAT_OUTPUT=/tmp/dispat-output-fixture"},
	} {
		env, err := runner.environment(pairs)
		require.NoError(t, err)
		require.Equal(t, "/tmp/dispat-output-fixture", env.output)
		require.Len(t, env.file, len(pairs))
	}
}

func TestBuildxArtifactDirUsesExplicitBindingsBeforeHost(t *testing.T) {
	t.Setenv("DISPAT_ARTIFACT_DIST_DIR", "host-canonical")
	t.Setenv("DISPAT_OUTPUT_DIST_DIR", "host-legacy")
	for _, row := range []struct {
		input map[string]string
		want  string
	}{
		{map[string]string{"DISPAT_OUTPUT_DIST_DIR": "task-legacy"}, "task-legacy"},
		{map[string]string{"DISPAT_ARTIFACT_DIST_DIR": "", "DISPAT_OUTPUT_DIST_DIR": "task-legacy"}, ""},
		{map[string]string{}, "host-canonical"},
	} {
		resolveBuildArtifactDir(row.input)
		require.Equal(t, row.want, row.input["DISPAT_ARTIFACT_DIST_DIR"])
		require.Equal(t, row.want, row.input["DISPAT_OUTPUT_DIST_DIR"])
	}
}
