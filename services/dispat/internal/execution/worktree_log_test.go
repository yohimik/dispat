// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// TestAFailedPruneIsNotReportedAsACheckoutLeft: when every worktree was
// removed and only the prune of the records failed, the warning says that,
// not that a checkout was left.
func TestAFailedPruneIsNotReportedAsACheckoutLeft(t *testing.T) {
	var logged strings.Builder
	log := zerolog.New(&logged).Level(zerolog.DebugLevel)
	missing := &gitx.LocalGitx{Dir: filepath.Join(t.TempDir(), "absent"), Log: zerolog.Nop()}
	checkout := NewCheckout(missing, filepath.Join(t.TempDir(), "checkout"), log)
	require.Error(t, checkout.Remove(t.Context()))
	lines := findTestLogLines(logged.String(), checkoutRecordsNotPrunedMessage)
	require.Len(t, lines, 1, logged.String())
	assert.Contains(t, lines[0], `"level":"warn"`)
	assert.Empty(t, findTestLogLines(logged.String(), checkoutNotRemovedMessage))
}

// TestAnOutputSetThatCannotBeReadSaysWhy: an output entry that cannot be read
// is left to git with the error as the reason, not as an entry that is not a
// regular file.
func TestAnOutputSetThatCannotBeReadSaysWhy(t *testing.T) {
	fixture := newOutputFixture(t, "packages/core")
	request := CaptureRequest{Git: fixture.git, Dir: fixture.pkgDir, PackagePath: "packages/core"}
	_, reason := readSmallOutputSet(request, []string{"absent"})
	assert.True(t, strings.HasPrefix(reason, smallOutputUnreadableReason), reason)
}
