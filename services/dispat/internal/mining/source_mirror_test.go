// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

const (
	mirrorProjectURL = "https://project.invalid/source.git"
	mirrorURL        = "https://mirror.invalid/alpha.git"
	staleMirrorURL   = "https://mirror.invalid/stale.git"
	mirroredJobID    = "0x00000000000000000000000000000000000000000000000000000000000000a1"
)

// mirrorRemotes maps the project and two mirrors to bare repositories, commits two revisions to the project and
// returns them with the project's bare path.
func mirrorRemotes(t *testing.T) (first, second, project string) {
	t.Helper()
	root := t.TempDir()
	remotes := map[string]string{mirrorProjectURL: "project", mirrorURL: "alpha", staleMirrorURL: "stale"}
	var config strings.Builder
	for url, name := range remotes {
		bare := filepath.Join(root, name)
		gitCommand(t, root, "init", "--bare", "--quiet", bare)
		fmt.Fprintf(&config, "[url %q]\n insteadOf = %s\n", "file://"+bare, url)
	}
	path := filepath.Join(root, "config")
	require.NoError(t, os.WriteFile(path, []byte(config.String()), 0o600))
	t.Setenv("GIT_CONFIG_GLOBAL", path)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	work := filepath.Join(root, "work")
	gitCommand(t, root, "init", "--quiet", work)
	for _, content := range []string{"first", "second"} {
		require.NoError(t, os.WriteFile(filepath.Join(work, "task.txt"), []byte(content), 0o600))
		gitCommand(t, work, "add", "task.txt")
		gitCommand(t, work, "-c", "user.name=t", "-c", "user.email=t@localhost", "commit", "--quiet", "-m", content)
		revision := strings.TrimSpace(gitCommand(t, work, "rev-parse", "HEAD"))
		if first == "" {
			first = revision
		} else {
			second = revision
		}
	}
	gitCommand(t, work, "push", "--quiet", mirrorProjectURL, "HEAD:refs/heads/main")
	gitCommand(t, work, "push", "--quiet", staleMirrorURL, first+":"+sourceMirrorRefPrefix+mirroredJobID)
	return first, second, filepath.Join(root, "project")
}

func gitCommand(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return string(out)
}

func mirrorMailbox(t *testing.T) *mailbox {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	box, err := newMailbox(t.Context(), t.TempDir(), models.MinerRepository{URL: mirrorProjectURL}, key)
	require.NoError(t, err)
	return box
}

// TestAJurorFetchesAWithheldSourceFromAMinersMirrorOnlyAtTheOffersCommit is C3 of the R5 economics review: the
// miner mirrors the source it executed; once the client withholds its repository a juror checks the commit out
// from the mirror, and a mirror that serves another commit under the job's ref is refused.
func TestAJurorFetchesAWithheldSourceFromAMinersMirrorOnlyAtTheOffersCommit(t *testing.T) {
	first, second, project := mirrorRemotes(t)
	miner := mirrorMailbox(t)
	_, err := miner.materialize(t.Context(), second)
	require.NoError(t, err)
	require.NoError(t, miner.mirrorSource(t.Context(), mirrorURL, second, mirroredJobID))
	require.NoError(t, os.RemoveAll(project), "the client withholds its repository")

	_, err = mirrorMailbox(t).materializeFrom(t.Context(), second, mirroredJobID, nil)
	require.Error(t, err, "nothing serves the source without a mirror")
	_, err = mirrorMailbox(t).materializeFrom(t.Context(), second, mirroredJobID, []string{staleMirrorURL})
	require.ErrorContains(t, err, fmt.Sprintf(mirroredSourceFormat, first, second))
	root, err := mirrorMailbox(t).materializeFrom(t.Context(), second, mirroredJobID, []string{staleMirrorURL, mirrorURL})
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(root, "task.txt"))
	require.NoError(t, err)
	require.Equal(t, "second", string(content))
}

func TestOnlyHTTPSMirrorsAnnouncedForTheJobAreTriedNewestFirst(t *testing.T) {
	require.EqualError(t, ValidateSourceMirror("git@mirror.invalid:alpha/source.git"), sourceMirrorError)
	require.EqualError(t, ValidateSourceMirror("https://user@mirror.invalid/alpha.git"), sourceMirrorError)
	require.NoError(t, ValidateSourceMirror(mirrorURL))
	locations := []string{sourceLocation(staleMirrorURL), "dispat-offer:e30", sourceLocation("ssh://git@mirror.invalid/x.git"), sourceLocation(mirrorURL), sourceLocation(staleMirrorURL)}
	require.Equal(t, []string{staleMirrorURL, mirrorURL}, sourceMirrors(locations))
	var many []string
	for i := range maximumSourceMirrors + 2 {
		many = append(many, sourceLocation(fmt.Sprintf("https://mirror.invalid/%d.git", i)))
	}
	require.Len(t, sourceMirrors(many), maximumSourceMirrors)
	require.Equal(t, "https://mirror.invalid/9.git", sourceMirrors(many)[0])
}
