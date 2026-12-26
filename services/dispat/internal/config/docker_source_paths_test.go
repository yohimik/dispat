package config

import (
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"os"
	"path/filepath"
	"testing"
)

func TestDockerSourcesRetainTheDeclaringLayerAndTheOriginalKey(t *testing.T) {
	const file = "dispat.yaml"
	const declared = "Web"
	const name = "web"
	const scriptImage = "scripts:1"
	const filtered = true
	const mode = 0o700
	root := t.TempDir()
	path := filepath.Join(root, file)
	repo := Repository{Root: root, ConfigPath: path, Config: &File{
		Runtime:  &public.Runtime{Image: sourceBaseImage},
		Runtimes: &public.Runtimes{Scripts: map[string]public.Runtime{sourceScript: {Image: scriptImage}}, Stages: map[string]public.Runtime{sourceStage: {Type: public.RuntimeOS}}},
		Packages: map[string]public.PackageConfig{declared: {Runtime: &public.Runtime{Build: &public.RuntimeBuild{Image: sourceBuildImage}}}},
	}}
	pkg := &model.Package{Name: name, Space: &model.Space{}, Dir: filepath.Join(root, name)}
	require.NoError(t, os.Mkdir(pkg.Dir, mode))
	var w *Workspace
	script := RuntimeSource{Path: path, Keys: []string{runtimesKey, runtimeScriptsKey, sourceScript, runtimeImageKey}, Image: scriptImage}
	base := RuntimeSource{Path: path, Keys: []string{runtimeKey, runtimeImageKey}, Image: sourceBaseImage}
	build := RuntimeSource{Path: path, Keys: []string{runtimePackagesKey, declared, runtimeKey, runtimeBuildKey, runtimeImageKey}, Image: sourceBuildImage}
	sources, err := w.DockerSources(repo, []*model.Package{pkg}, filtered)
	require.NoError(t, err)
	require.Equal(t, []RuntimeSource{build, script}, sources)
	all, err := w.DockerSources(repo, []*model.Package{pkg}, !filtered)
	require.NoError(t, err)
	require.Equal(t, []RuntimeSource{base, script, build, script, build, script}, all)
	require.NoError(t, os.WriteFile(filepath.Join(pkg.Dir, file), []byte("runtime: ["), mode))
	_, err = w.DockerSources(repo, []*model.Package{pkg}, filtered)
	require.ErrorContains(t, err, file)
}
