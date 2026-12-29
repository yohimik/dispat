// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

// `dispat compute --init`: from a plain clone of any peer to a fleet that
// composes.
//
// A clone holds the entry and nothing else, and `git submodule update --init`
// reaches one level, at the pins the last commit recorded. In a linked fleet a
// pin is advisory (CCME §27.11): the back-link a peer carries was pinned before
// its linker committed its own links, and the hub's pin of a consumer predates
// that consumer's last release commit. What composes is every link the walk
// reaches, checked out at its branch tip, and that is what this does and all
// it does: no configuration is read for suggestions, nothing is staged and
// nothing is committed.
//
// It walks the way composition walks, a layer at a time, because a link's own
// links are the ones its tip declares and not the ones its stale pin did: a
// repository is handled only after its linker is at its tip and the fleet was
// composed again. The back-link a peer carries to the repository it was
// reached from is never entered, so it stays the empty folder `compute
// --write` leaves it as.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/globx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	// fleetLinkRemoteName is the remote a link checkout is cloned from and
	// `git submodule update --remote` follows.
	fleetLinkRemoteName = "origin"
	// fleetInitRoundsPerRosterEntry bounds the walk: every round handles at
	// least one more layer of the link tree, and a tree over Q identities has
	// at most Q layers. The extra rounds absorb identities a tip reveals.
	fleetInitRoundsPerRosterEntry = 2
	fleetInitExtraRoundCount      = 2
	fleetInitEntryRound           = -1
	fleetInitShortRevisionLength  = 12
	fleetInitGitDirName           = ".git"

	fleetInitNotLinkedErrorText = "compute --init brings the links of a linked fleet to their branch tips, " +
		"and this configuration declares no repository identity; a control repository initializes its sources " +
		"with `git submodule update --init`"
	fleetInitUncommittedErrorFormat = "repository %s at %s has uncommitted changes (%s); commit and push them, " +
		"or discard them, then run `%s` again"
	fleetInitUnpublishedErrorFormat = "repository %s at %s holds commits its remote does not have (HEAD %s); " +
		"push them, then run `%s` again"
	fleetInitFetchErrorFormat     = "repository %s at %s: fetching its remote: %w"
	fleetInitReadErrorFormat      = "repository %s at %s: reading the checkout: %w"
	fleetInitMoveErrorFormat      = "repository %s: checking out the fleet link at %s at its branch tip: %w"
	fleetInitCreateErrorFormat    = "repository %s: initializing the fleet link at %s: %w"
	fleetInitUnfixableErrorFormat = "repository %s: the fleet link to %s at %s is checked out and still does not " +
		"compose: %s"
	fleetInitPersistsErrorFormat = "repository %s: the fleet link to %s at %s was initialized and still does not " +
		"compose: %s"
	fleetInitLimitErrorFormat = "fleet links were still changing after %d rounds; run `%s` again to continue"
	// fleetInitBranchMissingErrorFormat names the two settings that choose a
	// link checkout's branch when the one dispat compares it with is absent.
	fleetInitBranchMissingErrorFormat = "repository %s: %s names branch %s, which its remote %s does not have, " +
		"while the fleet link follows %s; make the peer's `commit.branch` and the roster's `branch` for %s name " +
		"the same branch of its remote, then run `%s` again"
	fleetInitCommitBranchSetting = "its `commit.branch`"
	fleetInitRosterBranchSetting = "the roster's `branch`"
	fleetInitRemoteDefaultBranch = "the remote's default branch"
	// fleetInitNoFindingText stands in for composition's sentence when it
	// reports nothing about a link that still does not compose.
	fleetInitNoFindingText = "the fleet composed again does not reach it"
)

// fleetInitState is one invocation's progress: which repositories are at
// their tips, from which round, and which links it already initialized.
type fleetInitState struct {
	// handled maps each folded identity to the round it reached its tip in;
	// the entry is there from the start.
	handled map[string]int
	// created holds the links this invocation initialized, so a link that
	// still fails to compose afterwards is reported instead of retried.
	created map[string]bool
	// unaligned holds the folded identities of the peers this invocation
	// initialized whose checkout has not yet been put on the branch the stale
	// check compares it with; that branch is known once the peer composes.
	unaligned map[string]bool
	counts    fleetInitCounts
}

// fleetInitCounts is what the closing line reports.
type fleetInitCounts struct {
	initialized, updated, current int
}

// isReady reports whether a repository's links may be handled in round: its
// own checkout reached its tip in an earlier round, so the fleet composed
// since then reads the links that tip declares.
func (s *fleetInitState) isReady(name string, round int) bool {
	reached, ok := s.handled[globx.Fold(name)]
	return ok && reached < round
}

// InitFleetLinks initializes every fleet link the entry reaches, nested links
// included, and checks each out at its branch tip. It changes nothing in the
// entry's own checkout but the link checkouts, and refuses to move a checkout
// holding uncommitted changes or commits its remote does not have.
func (a *App) InitFleetLinks(ctx context.Context, cfgPath string, out io.Writer) error {
	if !a.workspace.IsLinked() {
		err := errors.New(fleetInitNotLinkedErrorText)
		logbridge.FromZerolog(a.log).Error("cannot initialize fleet links",
			logger.Err(err),
		)
		return err
	}
	entry := a.workspace.EntryRepository()
	state := &fleetInitState{handled: map[string]int{globx.Fold(entry.Name): fleetInitEntryRound}, created: map[string]bool{},
		unaligned: map[string]bool{}}
	limit := fleetInitRoundsPerRosterEntry*len(a.fleetRoster()) + fleetInitExtraRoundCount
	for round := 0; ; round++ {
		if round >= limit {
			err := fmt.Errorf(fleetInitLimitErrorFormat, limit, config.FleetLinksInitCommand)
			logbridge.FromZerolog(a.log).Error("cannot initialize fleet links",
				logger.Err(err),
			)
			return err
		}
		changed, pending, err := a.initFleetRound(ctx, state, round, out)
		if err != nil {
			logbridge.FromZerolog(a.log).Error("cannot initialize fleet links",
				logger.Err(err),
			)
			return err
		}
		if !pending {
			break
		}
		if !changed {
			continue
		}
		fresh, err := config.ComposeWorkspaceForRepair(ctx, a.cfg, cfgPath, a.root, nil, nil, nil)
		if err != nil {
			wrapped := fmt.Errorf("reading the fleet again after initializing its links: %w", err)
			logbridge.FromZerolog(a.log).Error("cannot initialize fleet links",
				logger.Err(wrapped),
			)
			return wrapped
		}
		if fresh == nil {
			return errors.New(linkRepairMissingWorkspaceErrorMessage)
		}
		a.workspace = fresh
	}
	for _, finding := range a.workspace.LinkFindings() {
		logbridge.FromZerolog(a.log).Warn(finding.Message,
			logger.Str("code", finding.Code),
			logger.Str("repository", finding.Repository),
			logger.Str("peer", finding.Peer),
		)
	}
	fmt.Fprintf(out, "fleet links at their branch tips: %d initialized, %d updated, %d already current\n",
		state.counts.initialized, state.counts.updated, state.counts.current)
	return nil
}

// initFleetRound handles every repository and missing link that is ready in
// this round. It reports whether any checkout changed, which is when the
// fleet must be composed again, and whether anything is still to be handled.
func (a *App) initFleetRound(ctx context.Context, state *fleetInitState, round int, out io.Writer) (bool, bool, error) {
	changed, pending := false, false
	for i := range a.workspace.Repositories {
		repository := &a.workspace.Repositories[i]
		if state.unaligned[globx.Fold(repository.Name)] {
			moved, err := a.checkoutFleetBranch(ctx, repository)
			if err != nil {
				return false, false, err
			}
			delete(state.unaligned, globx.Fold(repository.Name))
			changed = changed || moved
			pending = pending || moved
		}
		if _, done := state.handled[globx.Fold(repository.Name)]; done {
			continue
		}
		if !state.isReady(repository.Linker, round) {
			pending = true
			continue
		}
		moved, err := a.bringLinkToTip(ctx, repository, out, &state.counts)
		if err != nil {
			return false, false, err
		}
		state.handled[globx.Fold(repository.Name)] = round
		changed = changed || moved
		pending = true
	}
	for _, missing := range a.missingCheckouts() {
		if !state.isReady(missing.repository, round) {
			pending = true
			continue
		}
		if err := a.createFleetLink(ctx, state, missing, out); err != nil {
			return false, false, err
		}
		state.handled[globx.Fold(missing.peer)] = round
		state.unaligned[globx.Fold(missing.peer)] = true
		changed, pending = true, true
	}
	return changed, pending, nil
}

// bringLinkToTip checks one composed link checkout out at its branch tip,
// through the repository that links it, and reports whether HEAD moved.
func (a *App) bringLinkToTip(ctx context.Context, repository *config.Repository, out io.Writer, counts *fleetInitCounts) (bool, error) {
	linker := a.workspace.RepositoryByName(repository.Linker)
	if linker == nil {
		return false, fmt.Errorf(linkRepairMissingRepositoryErrorFormat, repository.Linker, repository.Name)
	}
	path := repository.GitlinkPath
	git := &gitx.LocalGitx{Dir: repository.Root, Log: a.log}
	if log := appLogAt(a.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace("checking a fleet link before moving it",
			logger.Str("repository", repository.Name),
			logger.Str("path", path),
		)
	}
	dirty, err := git.UncommittedPaths(ctx)
	if err != nil {
		return false, fmt.Errorf(fleetInitReadErrorFormat, repository.Name, repository.Root, err)
	}
	if len(dirty) > 0 {
		return false, fmt.Errorf(fleetInitUncommittedErrorFormat, repository.Name, repository.Root,
			strings.Join(dirty, ", "), config.FleetLinksInitCommand)
	}
	before, err := git.HeadSHA(ctx)
	if err != nil {
		return false, fmt.Errorf(fleetInitMoveErrorFormat, linker.Name, path, err)
	}
	if err := git.FetchBranches(ctx, fleetLinkRemoteName); err != nil {
		return false, fmt.Errorf(fleetInitFetchErrorFormat, repository.Name, repository.Root, err)
	}
	published, err := git.IsHeadPublished(ctx, fleetLinkRemoteName)
	if err != nil {
		return false, fmt.Errorf(fleetInitReadErrorFormat, repository.Name, repository.Root, err)
	}
	if !published {
		return false, fmt.Errorf(fleetInitUnpublishedErrorFormat, repository.Name, repository.Root,
			shortFleetRevision(before), config.FleetLinksInitCommand)
	}
	linkerGit := &gitx.LocalGitx{Dir: linker.Root, Log: a.log}
	if err := linkerGit.InitSubmodule(ctx, path); err != nil {
		return false, fmt.Errorf(fleetInitMoveErrorFormat, linker.Name, path, err)
	}
	if _, err := a.checkoutFleetBranch(ctx, repository); err != nil {
		return false, err
	}
	after, err := git.HeadSHA(ctx)
	if err != nil {
		return false, fmt.Errorf(fleetInitMoveErrorFormat, linker.Name, path, err)
	}
	if after == before {
		if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("the fleet link is at its branch tip",
				logger.Str("repository", repository.Name),
				logger.Str("revision", after),
			)
		}
		fmt.Fprintf(out, "current %s %s %s\n", linker.Name, path, shortFleetRevision(after))
		counts.current++
		return false, nil
	}
	logbridge.FromZerolog(a.log).Info("moved the fleet link to its branch tip",
		logger.Str("repository", repository.Name),
		logger.Str("from", before),
		logger.Str("to", after),
	)
	fmt.Fprintf(out, "updated %s %s %s -> %s\n", linker.Name, path, shortFleetRevision(before), shortFleetRevision(after))
	counts.updated++
	return true, nil
}

// createFleetLink initializes one declared link that has no checkout. A link
// whose checkout exists and still fails to compose is not something an
// initialization can repair, and neither is one this invocation already
// initialized: both are reported with composition's own finding.
func (a *App) createFleetLink(ctx context.Context, state *fleetInitState, missing linkSuggestion, out io.Writer) error {
	owner := a.workspace.RepositoryByName(missing.repository)
	if owner == nil {
		return fmt.Errorf(linkRepairMissingRepositoryErrorFormat, missing.repository, missing.peer)
	}
	finding := a.linkFindingMessage(missing.repository, missing.peer)
	key := globx.Fold(missing.repository) + "\x00" + globx.Fold(missing.peer)
	if state.created[key] {
		return fmt.Errorf(fleetInitPersistsErrorFormat, owner.Name, missing.peer, missing.path, finding)
	}
	if _, err := os.Lstat(filepath.Join(owner.Root, filepath.FromSlash(missing.path), fleetInitGitDirName)); err == nil {
		return fmt.Errorf(fleetInitUnfixableErrorFormat, owner.Name, missing.peer, missing.path, finding)
	}
	state.created[key] = true
	git := &gitx.LocalGitx{Dir: owner.Root, Log: a.log}
	if err := git.InitSubmodule(ctx, missing.path); err != nil {
		return fmt.Errorf(fleetInitCreateErrorFormat, owner.Name, missing.path, err)
	}
	logbridge.FromZerolog(a.log).Info("initialized the fleet link at its branch tip",
		logger.Str("repository", owner.Name),
		logger.Str("peer", missing.peer),
		logger.Str("path", missing.path),
	)
	fmt.Fprintf(out, "initialized %s %s\n", owner.Name, missing.path)
	state.counts.initialized++
	return nil
}

// checkoutFleetBranch puts a link checkout at the tip of the branch the stale
// check compares it with (linkCheckoutOf), which can differ from the branch
// `git submodule update --remote` followed: that one is the roster's branch
// or the remote's default, and a peer's own commit.branch comes first. It
// reports whether HEAD moved. A link with no stated branch keeps what
// `--remote` checked out, and the stale check compares it with nothing.
func (a *App) checkoutFleetBranch(ctx context.Context, repository *config.Repository) (bool, error) {
	branch := a.linkCheckoutOf(repository).branch
	if branch == "" {
		return false, nil
	}
	git := &gitx.LocalGitx{Dir: repository.Root, Log: a.log}
	tip, err := git.RemoteBranchCommit(ctx, fleetLinkRemoteName, branch)
	if err != nil {
		return false, fmt.Errorf(fleetInitReadErrorFormat, repository.Name, repository.Root, err)
	}
	if tip == "" {
		setting, follows := fleetInitRosterBranchSetting, fleetInitRemoteDefaultBranch
		if repository.Commit != nil && repository.Commit.Branch != "" {
			setting = fleetInitCommitBranchSetting
			if roster := a.rosterBranchOf(repository.Name); roster != "" {
				follows = roster
			}
		}
		return false, fmt.Errorf(fleetInitBranchMissingErrorFormat, repository.Name, setting, branch,
			fleetLinkRemoteName, follows, repository.Name, config.FleetLinksInitCommand)
	}
	head, err := git.HeadSHA(ctx)
	if err != nil {
		return false, fmt.Errorf(fleetInitReadErrorFormat, repository.Name, repository.Root, err)
	}
	if head == tip {
		return false, nil
	}
	if err := git.CheckoutDetached(ctx, tip); err != nil {
		return false, fmt.Errorf(fleetInitMoveErrorFormat, repository.Linker, repository.GitlinkPath, err)
	}
	if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug("checked the fleet link out at the tip of the branch the fleet states for it",
			logger.Str("repository", repository.Name),
			logger.Str("branch", branch),
			logger.Str("revision", tip),
		)
	}
	return true, nil
}

// linkFindingMessage is composition's own sentence about one link, or a
// fallback when composition reports nothing about it.
func (a *App) linkFindingMessage(repository, peer string) string {
	for _, finding := range a.workspace.LinkFindings() {
		if strings.EqualFold(finding.Repository, repository) && strings.EqualFold(finding.Peer, peer) {
			return finding.Message
		}
	}
	return fleetInitNoFindingText
}

func shortFleetRevision(revision string) string {
	if len(revision) > fleetInitShortRevisionLength {
		return revision[:fleetInitShortRevisionLength]
	}
	return revision
}
