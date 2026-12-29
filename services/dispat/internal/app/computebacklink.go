// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/kit/pkg/logger"
)

// backLinkPath is where the other half of a link lives inside the peer: the
// path the peer's own roster declares for the linking repository, or the
// fleet default when it states none. Roster paths are relative to the
// repository that declares them, so the peer's roster is the one read, from
// the composed workspace when the peer is in it and from its checkout when
// compute has only just created that checkout.
func (a *App) backLinkPath(peerRoot, peer, linker string) string {
	if composed := a.workspace.RepositoryByName(peer); composed != nil && composed.Config != nil {
		return resolveRepositoryLinkPath(composed, linker)
	}
	cfg, err := config.LoadPeerConfig(peerRoot)
	if err != nil {
		if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("the peer's configuration cannot be read, so the other half of the link takes the default path",
				logger.Err(err),
				logger.Str("repository", peer),
				logger.Str("peer", linker),
			)
		}
		return config.DefaultLinkPath(linker)
	}
	return resolveRepositoryLinkPath(&config.Repository{Name: peer, Config: cfg}, linker)
}
