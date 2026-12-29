package release

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/clock"
)

type artifactCaptureRunner struct {
	t *testing.T
}

func (r artifactCaptureRunner) Run(_ context.Context, _, _ string, env []string, _, _ io.Writer) error {
	vars := make(map[string]string)
	for _, pair := range env {
		name, value, _ := strings.Cut(pair, "=")
		vars[name] = value
	}
	require.NotEmpty(r.t, vars["DISPAT_ARTIFACT"])
	require.Equal(r.t, vars["DISPAT_OUTPUT"], vars["DISPAT_ARTIFACT"])
	return os.WriteFile(vars["DISPAT_ARTIFACT"], []byte("DISPAT_ARTIFACT_X=first\nSOURCE_X=literal\nDISPAT_OUTPUT_X=last\nDISPAT_ARTIFACT_DISPAT_EXPORT_GITHUB=upload\n"), 0600)
}

func TestArtifactCaptureAliasesUseOneFileAndFirstPosition(t *testing.T) {
	sequence := Sequence{Runner: artifactCaptureRunner{t}, Commands: []string{"emit"}}
	outputs, runErr, parseErr := sequence.capture(t.Context(), "core:build")
	require.NoError(t, runErr)
	require.NoError(t, parseErr)
	require.Equal(t, []plan.Output{
		{Name: "X", Value: "last", Source: "core:build"},
		{Name: "SOURCE_X", Value: "literal", Source: "core:build"},
		{Name: "DISPAT_EXPORT_GITHUB", Value: "upload", Source: "core:build"},
	}, outputs)
	rel := plan.Release{Outputs: outputs}
	vars := make(map[string]string)
	for _, pair := range rel.OutputVars() {
		name, value, _ := strings.Cut(pair, "=")
		vars[name] = value
	}
	require.Equal(t, "X SOURCE_X", vars["DISPAT_ARTIFACTS"])
	require.Equal(t, vars["DISPAT_OUTPUTS"], vars["DISPAT_ARTIFACTS"])
	require.Equal(t, "literal", vars["DISPAT_ARTIFACT_SOURCE_X"])
	require.Equal(t, vars["DISPAT_OUTPUT_SOURCE_X"], vars["DISPAT_ARTIFACT_SOURCE_X"])
	require.Equal(t, "last", vars["DISPAT_ARTIFACT_X"])
	require.Equal(t, vars["DISPAT_OUTPUT_X"], vars["DISPAT_ARTIFACT_X"])
	require.Equal(t, "upload", vars["DISPAT_EXPORT_GITHUB"])
}

func TestArtifactAliasesFollowPlacedCheckoutPaths(t *testing.T) {
	taskRoot := t.TempDir()
	mappings := []OutputPathMapping{{SourceRoot: "/source/core", TaskRoot: taskRoot, Roots: []string{"dist"}}}
	require.Equal(t, []string{
		"DISPAT_ARTIFACT_BIN=" + filepath.Join(taskRoot, "dist", "bin"),
		"DISPAT_OUTPUT_BIN=" + filepath.Join(taskRoot, "dist", "bin"),
		"DISPAT_ARTIFACTS=BIN",
	}, RemapOutputEnvironment([]string{
		"DISPAT_ARTIFACT_BIN=/source/core/dist/bin",
		"DISPAT_OUTPUT_BIN=/source/core/dist/bin",
		"DISPAT_ARTIFACTS=BIN",
	}, mappings))
}

func TestShellArtifactAliasesReachAnnounce(t *testing.T) {
	p, dir := shellPlan(t, &model.Space{
		Name: "libs",
		BuildScript: []string{
			`test "$DISPAT_ARTIFACT" = "$DISPAT_OUTPUT" &&
			  printf '%s\n' DISPAT_ARTIFACT_VALUE=first >> "$DISPAT_ARTIFACT" &&
			  printf '%s\n' DISPAT_OUTPUT_VALUE=last >> "$DISPAT_OUTPUT"`,
		},
		AnnounceScript: []string{
			`test "$DISPAT_ARTIFACTS" = "$DISPAT_OUTPUTS" &&
			  test "$DISPAT_ARTIFACT_VALUE" = "$DISPAT_OUTPUT_VALUE" &&
			  test "$DISPAT_ARTIFACT_SOURCE_VALUE" = "$DISPAT_OUTPUT_SOURCE_VALUE" &&
			  printf '%s\n' "$DISPAT_ARTIFACTS" "$DISPAT_ARTIFACT_VALUE" "$DISPAT_ARTIFACT_SOURCE_VALUE" > artifact-evidence`,
		},
	})
	executor := NewExecutor(clock.System{}, Executor{Runner: &script.ShellRunner{}, Log: zerolog.Nop()})
	result := executor.Run(t.Context(), p)["core"]
	require.Equal(t, StatusPublished, result.Status, "err: %v", result.Err)
	data, err := os.ReadFile(filepath.Join(dir, "artifact-evidence"))
	require.NoError(t, err)
	require.Equal(t, "VALUE\nlast\ncore:build\n", string(data))
}
