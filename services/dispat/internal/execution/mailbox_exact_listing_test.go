// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

type remoteHeadPatternLister interface {
	ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error)
}

// listExactThroughPatterns answers an exact listing with one pattern listing
// per branch. A test transport that counts or fails pattern listings then
// sees a ledger CAS read back, which is one exact listing, as one listing of
// each ref it moved, the same reads it counted before.
func listExactThroughPatterns(ctx context.Context, lister remoteHeadPatternLister, remote string,
	branches []string) ([]gitx.RemoteHead, error) {
	heads := make([]gitx.RemoteHead, 0, len(branches))
	for _, branch := range branches {
		listed, err := lister.ListRemoteHeads(ctx, remote, "refs/heads/"+branch)
		if err != nil {
			return nil, err
		}
		for _, head := range listed {
			if head.Name == branch {
				heads = append(heads, head)
			}
		}
	}
	return heads, nil
}
