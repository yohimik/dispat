// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func TestFleetReceiptRefusalEndsTheAttemptAndTheNextRunPushes(t *testing.T) {
	fleet, published := countingFleet(t, countingFleetOptions{})
	sdk := fleet.peer("sdk")
	entry := fleet.enter("api")
	const releaseTag = "sdk-pkg@0.1.0"
	const receiptRef = "refs/dispat/receipts/" + releaseTag
	planned := sdk.Git("rev-parse", "HEAD")

	control := t.TempDir()
	attempts := filepath.Join(control, "attempts")
	allow := filepath.Join(control, "allow")
	hook := fmt.Sprintf(`#!/bin/sh
while read -r old new ref; do
    [ "$ref" = %q ] || continue
    case "$new" in
        *[!0]*)
            if [ ! -f %q ]; then
                echo refused >> %q
                exit 1
            fi
            echo accepted >> %q
            ;;
        *) echo settled >> %q ;;
    esac
done
`, receiptRef, allow, attempts, attempts, attempts)
	require.NoError(t, os.WriteFile(filepath.Join(sdk.remote, "hooks", "pre-receive"), []byte(hook), 0o755))

	failed := entry.CommandEnv(fileProtocolEnv(), "--package", "*")
	require.NotZero(t, failed.Code, "stdout:\n%s\nstderr:\n%s", failed.Stdout, failed.Stderr)
	requireDiagnostic(t, failed, "E335")
	entries, err := os.ReadFile(attempts)
	require.NoError(t, err)
	require.Equal(t, "refused", strings.TrimSpace(string(entries)), "the first invocation attempts the receipt once")
	require.Equal(t, planned, entry.Git("-C", ".links/sdk", "rev-parse", receiptRef+"^{commit}"),
		"the refused write retains a local receipt")
	require.Empty(t, remoteRefsUnder(sdk.Repo, sdk.remote, receiptRef), "the remote refused the local receipt")
	branch := "refs/heads/" + harness.DefaultBranch
	assert.Equal(t, planned, sdk.Git("-C", sdk.remote, "rev-parse", branch))
	assert.Empty(t, remoteRefsUnder(sdk.Repo, sdk.remote, "refs/tags/"+releaseTag))
	assert.Equal(t, 1, publishCount(t, published, "sdk-pkg", "0.1.0"))
	assert.Zero(t, publishCount(t, published, "api-pkg", "0.1.0"))

	require.NoError(t, os.WriteFile(allow, nil, 0o600))
	next := entry.CommandEnv(fileProtocolEnv(), "--package", "*")
	require.Equal(t, 0, next.Code, "stdout:\n%s\nstderr:\n%s", next.Stdout, next.Stderr)
	entries, err = os.ReadFile(attempts)
	require.NoError(t, err)
	require.Equal(t, "refused\naccepted\nsettled", strings.TrimSpace(string(entries)),
		"the next invocation pushes a receipt before settling it")
	tagTarget := sdk.Git("-C", sdk.remote, "rev-parse", "refs/tags/"+releaseTag+"^{commit}")
	assert.Equal(t, tagTarget, sdk.Git("-C", sdk.remote, "rev-parse", branch))
	assert.Empty(t, remoteRefsUnder(sdk.Repo, sdk.remote, receiptRef))
	assert.Empty(t, entry.Git("-C", ".links/sdk", "for-each-ref", "--format=%(refname)", receiptRef))
	assert.Equal(t, 1, publishCount(t, published, "api-pkg", "0.1.0"))
	t.Logf("provider publish count across the two invocations: %d", publishCount(t, published, "sdk-pkg", "0.1.0"))
}
