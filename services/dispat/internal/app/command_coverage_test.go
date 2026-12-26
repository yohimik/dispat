package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/writer"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/filter"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	loopSpace      = "libraries"
	loopFirst      = "alpha"
	loopLast       = "zulu"
	loopMissing    = "absent"
	loopAny        = "*"
	loopInvalid    = "invalid"
	loopSpaceKey   = "DISPAT_SPACE="
	loopFolderMode = 0o700
)

func TestLoopItemsCarryTheSelectedOwnerAndDirectory(t *testing.T) {
	const missingPackage = "was not discovered"
	const missingDomain = "unknown loop domain"
	root := t.TempDir()
	for _, name := range []string{loopFirst, loopLast} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, loopSpace, name), loopFolderMode))
	}
	const configFile = "dispat.json"
	const contents = `{"spaces":{"libraries":{"path":"libraries"}}}`
	const mode = 0o600
	path := filepath.Join(root, configFile)
	require.NoError(t, os.WriteFile(path, []byte(contents), mode))
	cfg, err := config.Load(path, nil)
	require.NoError(t, err)
	a := newTestApp(root, cfg, zerolog.Nop())
	spaces, err := a.ForItems(t.Context(), ForSelection{Domain: ForSpaces, Window: WindowOptions{Filter: filter.Filter{Spaces: []string{loopSpace}}}})
	require.NoError(t, err)
	require.Equal(t, []ForItem{{Value: loopSpace, Env: []string{loopSpaceKey + loopSpace, DirEnvVar + "=" + filepath.Join(root, loopSpace)}}}, spaces)
	packages, err := a.ForItems(t.Context(), ForSelection{Domain: ForPackages, Window: WindowOptions{Filter: filter.Filter{Packages: []string{loopAny}}}})
	require.NoError(t, err)
	require.Len(t, packages, 2)
	for i, name := range []string{loopFirst, loopLast} {
		require.Equal(t, name, packages[i].Value)
		require.Contains(t, packages[i].Env, plan.PackageEnvVar+"="+name)
		require.Contains(t, packages[i].Env, loopSpaceKey+loopSpace)
		require.Contains(t, packages[i].Env, DirEnvVar+"="+filepath.Join(root, loopSpace, name))
	}
	reversed, err := a.packageItems([]string{loopLast, loopFirst})
	require.NoError(t, err)
	require.Equal(t, []ForItem{packages[1], packages[0]}, reversed)
	_, err = a.packageItems([]string{loopMissing})
	require.ErrorContains(t, err, missingPackage)
	_, err = a.ForItems(t.Context(), ForSelection{Domain: loopInvalid})
	require.ErrorContains(t, err, missingDomain)
	for _, selection := range []ForSelection{
		{Domain: ForPackages, Window: WindowOptions{Filter: filter.Filter{Packages: []string{loopMissing}}}},
		{Domain: ForGroups, Window: WindowOptions{Filter: filter.Filter{Groups: []string{loopMissing}}}},
		{Domain: ForSpaces, Window: WindowOptions{Filter: filter.Filter{Spaces: []string{loopMissing}}}},
	} {
		_, err = a.ForItems(t.Context(), selection)
		require.ErrorContains(t, err, loopMissing)
	}
}
func TestReplacementSweepRespectsNestedPackageOwnershipAndStrictness(t *testing.T) {
	const file = "notes.txt"
	const recursive = "**/*.txt"
	const source = "before"
	const target = "after"
	const stale = "unused pattern"
	const missingReplacement = "also missing"
	const message = "1 replacement(s) matched nothing"
	const listingText = "1 file(s) rewritten"
	const fileMode = 0o600
	const occurrences = 2
	root := t.TempDir()
	child := filepath.Join(root, loopLast)
	require.NoError(t, os.Mkdir(child, loopFolderMode))
	for _, folder := range []string{root, child} {
		require.NoError(t, os.WriteFile(filepath.Join(folder, file), []byte(source+source), fileMode))
	}
	var out, logs bytes.Buffer
	a := newTestApp(root, &config.File{}, zerolog.New(&logs))
	parent := &plan.Release{Pkg: &model.Package{Name: loopFirst, Dir: root, Space: &model.Space{Name: loopSpace}}}
	nested := &plan.Release{Pkg: &model.Package{Name: loopLast, Dir: child, Space: parent.Pkg.Space}}
	pl := &plan.Plan{Order: []string{loopFirst, loopLast}, Releases: map[string]*plan.Release{loopFirst: parent, loopLast: nested}}
	opts := AutoReplacerOptions{Files: []string{file, recursive}, Replacements: []writer.Replacement{{Find: source, Write: target}, {Find: stale, Write: missingReplacement}}, Out: &out}
	work := a.newReplacerWork(t.Context(), pl, opts)
	run, err := work.resolve(t.Context(), parent)
	require.NoError(t, err)
	require.NoError(t, run(t.Context()))
	files, matches := work.tally()
	require.Equal(t, 1, files)
	require.Equal(t, occurrences, matches)
	require.Contains(t, out.String(), listingText)
	require.ErrorContains(t, work.stale(), message)
	require.Contains(t, logs.String(), stale)
	data, err := os.ReadFile(filepath.Join(root, file))
	require.NoError(t, err)
	require.Equal(t, target+target, string(data))
	data, err = os.ReadFile(filepath.Join(child, file))
	require.NoError(t, err)
	require.Equal(t, source+source, string(data))
}
