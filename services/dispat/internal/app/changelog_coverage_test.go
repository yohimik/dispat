package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	recordToolName      = "core"
	recordSpaceName     = "libs"
	recordFileName      = "updates.md"
	recordTitleText     = "Changes in core"
	recordAlternateName = "Release notes"
	recordYearLayout    = "2006"
	recordMajorNumber   = 2
	recordEnabled       = true
	recordLoggedText    = "changelog written"
	recordFailureText   = "changelog write failed"
	recordDirectoryMode = 0o700
	recordBadSetting    = "unsupported"
	recordRefusalText   = "cannot write the changelog"
)

func TestChangelogOverridesWriteOnceAndReportAnUnreadableDestination(t *testing.T) {
	dir := t.TempDir()
	var messages bytes.Buffer
	runner := newTestApp(dir, &config.File{}, zerolog.New(&messages))
	rel := &plan.Release{Pkg: &model.Package{Name: recordToolName, Dir: dir, Space: &model.Space{Name: recordSpaceName}, Changelog: model.ChangelogSpec{Enabled: recordEnabled}}, Next: ccme.Version{Major: recordMajorNumber}, Channel: ccme.ChannelStable, Bump: ccme.BumpMajor, NewWork: recordEnabled}
	step := changelogWork{app: runner, opts: ChangelogOptions{File: recordFileName, FileTitle: recordTitleText, DateFormat: recordYearLayout}}
	write, err := step.resolve(t.Context(), rel)
	require.NoError(t, err)
	require.NotNil(t, write)
	require.NoError(t, write(t.Context()))
	path := filepath.Join(dir, recordFileName)
	first, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(first), recordTitleText)
	require.Contains(t, string(first), rel.TagName())
	require.Contains(t, messages.String(), recordLoggedText)
	messages.Reset()
	require.NoError(t, write(t.Context()))
	again, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, first, again)
	require.NotContains(t, messages.String(), recordLoggedText)
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Mkdir(path, recordDirectoryMode))
	step.opts.ReleaseName = recordAlternateName
	write, err = step.resolve(t.Context(), rel)
	require.NoError(t, err)
	require.ErrorContains(t, write(t.Context()), recordFailureText)
	require.DirExists(t, path)
}

func TestChangelogRejectsInvalidAuthorSettingsBeforePlanning(t *testing.T) {
	for _, authors := range []AuthorOptions{{Placement: recordBadSetting}, {Format: recordBadSetting}, {Commits: recordBadSetting}} {
		var messages bytes.Buffer
		runner := newTestApp(t.TempDir(), &config.File{}, zerolog.New(&messages))
		err := runner.Changelog(t.Context(), ChangelogOptions{Authors: authors})
		require.ErrorContains(t, err, recordBadSetting)
		require.Contains(t, messages.String(), recordRefusalText)
	}
}
