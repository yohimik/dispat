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
	stallingMirrorURL  = "https://stall.invalid/source.git"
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
