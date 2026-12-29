// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package cli

import (
	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

// logWorkspaceComposition reports what composition decided, at the first
// moment the configured log level is known and before any repository
// operation has happened.
//
// Participation is the part worth the default level: a repository the control
// file excluded is absent from every later line, so a reader who never sees
// this line has no way to tell an excluded repository from one that simply had
// nothing to release. A linked fleet adds the entry to that
// line for the same reason: which repository the run started in decides which
// fleet it found.
func logWorkspaceComposition(log zerolog.Logger, workspace *config.Workspace) {
	if workspace == nil {
		return
	}
	bridge := logbridge.FromZerolog(log)
	participating := make([]string, 0, len(workspace.Repositories))
	for i := range workspace.Repositories {
		participating = append(participating, workspace.Repositories[i].Name)
	}
	// The anchor is named for what it is. An orchestrated fleet's is the
	// control repository, and every reader and log filter knows that field; a
	// choreographed fleet has no control repository at all, so calling its
	// entry root `control` would name a thing that does not exist.
	var fields []logger.Field
	if workspace.IsLinked() {
		fields = append(fields, logger.Str("root", workspace.ControlRoot))
	} else {
		fields = append(fields, logger.Str("control", workspace.ControlRoot))
	}
	fields = append(fields, logger.Strs("repositories", participating))
	if workspace.IsLinked() {
		if entry := workspace.EntryRepository(); entry != nil {
			fields = append(fields, logger.Str("entry", entry.Name))
		}
	}
	if excluded := workspace.DisabledRepositoryNames(); len(excluded) > 0 {
		fields = append(fields, logger.Strs("excludedRepositories", excluded))
	}
	bridge.Info("polyrepo workspace composed", fields...)
	for _, repository := range workspace.DisabledRepositories() {
		bridge.Info("repository excluded from the release",
			logger.Str("repository", repository.Name),
			logger.Str("path", repository.Path),
			logger.Str("reason", "repositoryOverrides."+repository.Name+".enabled=false"),
		)
	}
	if spaces := workspace.ExcludedSpaces(); len(spaces) > 0 {
		if bridge.IsEnabled(logger.LevelDebug) {
			bridge.Debug("control space declarations excluded with their repository",
				logger.Strs("spaces", spaces),
			)
		}
	}
	logLinkFindings(bridge, workspace)
	logUnreachedRosterPeers(bridge, workspace)
	for i := range workspace.Repositories {
		repository := &workspace.Repositories[i]
		if bridge.IsEnabled(logger.LevelTrace) {
			fields := []logger.Field{
				logger.Str("repository", repository.Name),
				logger.Str("root", repository.Root),
				logger.Str("gitlink", repository.GitlinkPath),
				logger.Bool("control", repository.Control),
				logger.Bool("imported", repository.Imported),
				logger.Str("revision", repository.CompositionHead),
			}
			if workspace.IsLinked() {
				fields = append(fields, logger.Bool("entry", repository.Entry), logger.Str("linker", repository.Linker))
			}
			bridge.Trace("repository composed", fields...)
		}
		logRepositoryLinks(bridge, workspace, repository)
	}
}

// logLinkFindings reports every recoverable link problem the walk observed.
// They are warnings because each one is a fleet that still composes and a
// repair `dispat compute` can propose, and because every W diagnostic is read
// at this level.
func logLinkFindings(bridge *logger.Logger, workspace *config.Workspace) {
	for _, finding := range workspace.LinkFindings() {
		bridge.Warn(finding.Message,
			logger.Str("code", finding.Code),
			logger.Str("repository", finding.Repository),
			logger.Str("peer", finding.Peer),
		)
	}
}

// logUnreachedRosterPeers warns about every roster member no fleet link from
// this entry reaches. Such a peer is silently absent from the plan, the locks
// and the release, which matters most when it consumes something this run
// releases: a release started on the unlinked side of a one-sided link would
// otherwise never reach its consumer and never say so.
func logUnreachedRosterPeers(bridge *logger.Logger, workspace *config.Workspace) {
	entry := ""
	if repository := workspace.EntryRepository(); repository != nil {
		entry = repository.Name
	}
	for _, peer := range workspace.UnreachedRosterPeers() {
		bridge.Warn("W334: roster peer is not part of this run: no fleet link reaches it from this repository, so nothing in it is planned, locked or released; run dispat compute to link it",
			logger.Str("code", config.DiagnosticRosterPeerUnreached),
			logger.Str("repository", peer.Name),
			logger.Strs("namedBy", peer.NamedBy),
			logger.Str("entry", entry),
		)
	}
}

// logRepositoryLinks says how the walk reached one repository and which links
// it holds: the decision at debug, every link at trace. Together they are the
// composed fleet read back as the walk that found it, which is the only way to
// see why a repository is in the run or why the walk stopped where it did.
func logRepositoryLinks(bridge *logger.Logger, workspace *config.Workspace, repository *config.Repository) {
	if !workspace.IsLinked() {
		return
	}
	if repository.Linker != "" {
		if bridge.IsEnabled(logger.LevelDebug) {
			bridge.Debug("fleet repository reached through a link",
				logger.Str("repository", repository.Name),
				logger.Str("linker", repository.Linker),
				logger.Str("path", repository.GitlinkPath),
			)
		}
	}
	for _, peer := range repository.LinkPeers() {
		if bridge.IsEnabled(logger.LevelTrace) {
			fields := []logger.Field{
				logger.Str("repository", repository.Name),
				logger.Str("peer", peer),
				logger.Str("path", repository.Links[peer]),
			}
			if peer == repository.Linker {
				// The back-link every two-sided pair carries. It is where the walk
				// turned round rather than entering a second copy of the linker.
				fields = append(fields, logger.Bool("backLink", true))
			}
			bridge.Trace("fleet link", fields...)
		}
	}
}
