// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

// A stale fleet checkout, told apart from a wrong plan.
//
// A link checkout sits at the pin its linker last recorded, and in a linked
// fleet that pin is advisory: after a release, the hub's pin of a consumer
// predates the consumer's own release commit. A plan read from there
// recomputes versions that are already published, and the release built on it
// is refused once it reaches that repository's branch. The question is asked
// before any plan instead, by status and by release alike, and the answer
// names every stale repository and the one command that refreshes them all.

import (
	"context"
	"errors"
	"fmt"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/globx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	behindLinkErrorFormat  = "repository %s is behind remote branch %s; run `%s` in %s to bring every fleet link to its branch tip"
	behindEntryErrorFormat = "repository %s is behind remote branch %s; update the checkout before releasing"
	staleFleetLogMessage   = "the fleet checkout is stale; a release would refuse it"
	unverifiedFleetMessage = "cannot tell whether this fleet checkout is current; the plan below may be stale"
)

// linkCheckout is what a linked fleet knows about one non-entry checkout.
type linkCheckout struct {
	// branch is the branch a detached link checkout is compared against:
	// its own commit.branch, else the branch the rosters state for it.
	branch string
	// entryRoot is where the refresh command runs.
	entryRoot string
}

// linkCheckoutOf answers the fleet facts of one repository, which are empty
// for the entry and outside a linked fleet.
func (a *App) linkCheckoutOf(repo *config.Repository) linkCheckout {
	if repo.Linker == "" || !a.workspace.IsLinked() {
		return linkCheckout{}
	}
	checkout := linkCheckout{entryRoot: a.workspace.EntryRepository().Root}
	if repo.Commit != nil && repo.Commit.Branch != "" {
		checkout.branch = repo.Commit.Branch
		return checkout
	}
	checkout.branch = a.rosterBranchOf(repo.Name)
	return checkout
}

// rosterBranchOf is the branch the fleet's rosters state for one member, ""
// when none states one.
func (a *App) rosterBranchOf(name string) string {
	branch := ""
	for _, member := range a.fleetRoster() {
		if globx.Fold(member.name) == globx.Fold(name) {
			branch = member.branch
		}
	}
	return branch
}

// behindRemoteError is one checkout whose remote branch holds commits it does
// not. A link checkout names the command that refreshes the fleet; any other
// checkout is the operator's own branch to update.
type behindRemoteError struct {
	repository, branch, entryRoot string
}

func (e *behindRemoteError) Error() string {
	if e.entryRoot != "" {
		return fmt.Sprintf(behindLinkErrorFormat, e.repository, e.branch, config.FleetLinksInitCommand, e.entryRoot)
	}
	return fmt.Sprintf(behindEntryErrorFormat, e.repository, e.branch)
}

// staleParticipants asks every participant that pushes with commit.verify on
// whether it is behind its remote branch. It answers the stale checkouts and,
// apart, every check that could not be made, so release can refuse the second
// and status can report it.
func (w *workspaceRecorder) staleParticipants(ctx context.Context) ([]*behindRemoteError, []error) {
	var stale []*behindRemoteError
	var unverified []error
	for _, r := range w.ordered {
		if !r.repo.Commit.IsPushEnabled() || !r.repo.Commit.IsVerifyEnabled() {
			continue
		}
		err := verifyRemoteState(ctx, r)
		if err == nil {
			continue
		}
		var behind *behindRemoteError
		if errors.As(err, &behind) {
			stale = append(stale, behind)
			continue
		}
		unverified = append(unverified, err)
	}
	return stale, unverified
}

// joinStale is every stale checkout, then every check that could not be
// made, as one error, nil for none.
func joinStale(stale []*behindRemoteError, unverified ...error) error {
	errs := make([]error, 0, len(stale)+len(unverified))
	for _, behind := range stale {
		errs = append(errs, behind)
	}
	return errors.Join(append(errs, unverified...)...)
}

// refuseStaleFleet is status's half of the check release makes before its
// plan: a linked fleet checkout that is behind is refused before a plan is
// printed, and a remote that cannot be asked is a warning, because status
// reads and a release still refuses it.
func (a *App) refuseStaleFleet(ctx context.Context) error {
	if !a.workspace.IsLinked() {
		return nil
	}
	stale, unverified := a.newWorkspaceRecorder().staleParticipants(ctx)
	for _, err := range unverified {
		logbridge.FromZerolog(a.log).Warn(unverifiedFleetMessage,
			logger.Err(err),
		)
	}
	if len(stale) == 0 {
		return nil
	}
	names := make([]string, 0, len(stale))
	for _, behind := range stale {
		names = append(names, behind.repository)
	}
	// Each stale link's own error carries the remedy sentence.
	err := joinStale(stale)
	logbridge.FromZerolog(a.log).Error(staleFleetLogMessage,
		logger.Err(err),
		logger.Strs("repositories", names),
	)
	return fmt.Errorf("%s: %w", staleFleetLogMessage, err)
}
