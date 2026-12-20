// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	goneMirrorURL      = "https://gone.invalid/source.git"
	stallingMirrorURL  = "https://stall.invalid/source.git"
	plainMirrorURL     = "http://mirror.invalid/alpha.git"
	stallBudget        = 2 * time.Second
	stallSlackDuration = 10 * time.Second
	stallCapDuration   = 30 * time.Second
)

// mapMirror sends a mirror URL to another address through the Git configuration mirrorRemotes wrote.
func mapMirror(t *testing.T, url, target string) {
	t.Helper()
	config, err := os.OpenFile(os.Getenv("GIT_CONFIG_GLOBAL"), os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	defer config.Close()
	_, err = fmt.Fprintf(config, "[url %q]\n insteadOf = %s\n", target, url)
	require.NoError(t, err)
}

// TestAJurorSkipsAMirrorThatIsGoneAndNamesEveryFailure is the source-mirror fallback when the project is gone: a
// mirror that cannot be read is passed over for the next one, and when none serves the commit every attempt is
// named in the error.
func TestAJurorSkipsAMirrorThatIsGoneAndNamesEveryFailure(t *testing.T) {
	_, second, project := mirrorRemotes(t)
	miner := mirrorMailbox(t)
	_, err := miner.materialize(t.Context(), second)
	require.NoError(t, err)
	require.NoError(t, miner.mirrorSource(t.Context(), mirrorURL, second, mirroredJobID))
	require.NoError(t, os.RemoveAll(project))
	mapMirror(t, goneMirrorURL, "file://"+t.TempDir()+"/missing.git")
	root, err := mirrorMailbox(t).materializeFrom(t.Context(), second, mirroredJobID, []string{goneMirrorURL, mirrorURL})
	require.NoError(t, err)
	require.FileExists(t, root+"/task.txt")
	_, err = mirrorMailbox(t).materializeFrom(t.Context(), second, mirroredJobID, []string{goneMirrorURL})
	require.ErrorContains(t, err, "Git fetch failed for mining evidence")
	_, err = mirrorMailbox(t).materializeFrom(t.Context(), "not-a-commit", mirroredJobID, []string{mirrorURL})
	require.EqualError(t, err, "invalid source object id")
	require.Error(t, mirrorMailbox(t).mirrorSource(t.Context(), mirrorURL, second, mirroredJobID), "a miner whose project is gone has nothing to mirror")
}

// TestAStallingMirrorEndsAtTheCallersDeadlineAndLeavesNoHelper: a mirror that accepts the connection and never
// answers holds the juror no longer than the run's deadline allows, and the cancelled fetch leaves no Git remote
// helper behind holding the connection open.
func TestAStallingMirrorEndsAtTheCallersDeadlineAndLeavesNoHelper(t *testing.T) {
	_, second, project := mirrorRemotes(t)
	require.NoError(t, os.RemoveAll(project))
	released := make(chan struct{}, 1)
	stall := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		select {
		case <-request.Context().Done():
			released <- struct{}{}
		case <-time.After(stallCapDuration):
		}
	}))
	defer stall.Close()
	t.Setenv("GIT_ALLOW_PROTOCOL", "file:http")
	mapMirror(t, stallingMirrorURL, stall.URL+"/source.git")
	ctx, cancel := context.WithTimeout(t.Context(), stallBudget)
	defer cancel()
	started := time.Now()
	_, err := mirrorMailbox(t).materializeFrom(ctx, second, mirroredJobID, []string{stallingMirrorURL, mirrorURL})
	require.Error(t, err)
	require.Less(t, time.Since(started), stallBudget+stallSlackDuration)
	select {
	case <-released:
	case <-time.After(stallSlackDuration):
		t.Fatal("a Git remote helper still holds the stalled mirror's connection")
	}
}

func TestAPlainHTTPMirrorIsNeverAnnouncedNorTried(t *testing.T) {
	require.EqualError(t, ValidateSourceMirror(plainMirrorURL), sourceMirrorError)
	require.Empty(t, sourceMirrors([]string{sourceLocation(plainMirrorURL)}))
}
