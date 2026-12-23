// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// TestTheWorkerSaysHowItReachesItsMailbox: the access the worker started
// line names is in place for a mailbox named by its path and the git
// transport for one named by a URL; a mailbox that cannot say names none.
func TestTheWorkerSaysHowItReachesItsMailbox(t *testing.T) {
	root := t.TempDir()
	checkout, bare := filepath.Join(root, "checkout"), filepath.Join(root, "mailbox.git")
	for _, args := range [][]string{{"init", "-q", checkout}, {"init", "-q", "--bare", bare}} {
		out, err := exec.Command("git", args...).CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	git := &gitx.LocalGitx{Dir: checkout, Log: zerolog.Nop()}
	defer git.CloseLocalRemotes()
	for endpoint, want := range map[string]string{
		bare:             workerMailboxInPlaceText,
		"file://" + bare: workerMailboxTransportText,
	} {
		access, isKnown := resolveMailboxAccess(t.Context(), NewGitMailbox(endpoint, git, nil, zerolog.Nop()))
		assert.True(t, isKnown, endpoint)
		assert.Equal(t, want, access, endpoint)
	}
	_, isKnown := resolveMailboxAccess(t.Context(), &fakeMailbox{})
	assert.False(t, isKnown)
}

// accessMailbox is a fake mailbox that says how it is reached.
type accessMailbox struct {
	*fakeMailbox
	isInPlace bool
}

func (m *accessMailbox) isReadInPlace(context.Context) bool { return m.isInPlace }

// TestTheWorkerStartedLineNamesTheMailboxAccess: the worker started line, at
// info, carries how the worker reaches its mailbox.
func TestTheWorkerStartedLineNamesTheMailboxAccess(t *testing.T) {
	for isInPlace, want := range map[bool]string{true: workerMailboxInPlaceText, false: workerMailboxTransportText} {
		worker, mailbox := newWorkerFixture(t, "", ChainTip{}, nil)
		mailbox.heads = nil
		worker.Mailbox = &accessMailbox{fakeMailbox: mailbox, isInPlace: isInPlace}
		var logged bytes.Buffer
		worker.Log = zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.InfoLevel)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		worker.Serve(ctx)
		var started []string
		for line := range strings.SplitSeq(logged.String(), "\n") {
			if strings.Contains(line, `"message":"worker started"`) {
				started = append(started, line)
			}
		}
		require.Len(t, started, 1, logged.String())
		assert.Contains(t, started[0], `"`+workerMailboxAccessLogField+`":"`+want+`"`)
	}
}
