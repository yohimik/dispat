// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// Fetching from a mailbox that is a local repository: the tips are read by
// the exact listing (local_remote.go), the objects this checkout lacks are
// copied into its store by the same verifying copier a write uses
// (local_object_copy.go), and the transport refs are set in one
// `git update-ref --stdin`. What is left behind is what `git fetch` leaves:
// the refs at the remote's objects with every object they reach, and no
// FETCH_HEAD, no tag, no alternate and no shared object folder.
//
// A fetch whose checkout checks incoming objects (fetch.fsckObjects,
// transfer.fsckObjects) or is shallow, a requested branch the remote does not
// hold, and a copy the copier declines are fetched by git as before.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	localRemoteFetchOperationName = "fetch"
	localRemotePathFormatFlag     = "--path-format=absolute"
	localRemoteGitPathFlag        = "--git-path"
	localRemoteSetCommandFormat   = "update %s %s\n"
	localRemoteCheckoutPathsCount = 2

	localRemoteCheckoutSettingReasonFormat = "this checkout sets %s, which git applies to fetched objects"
	localRemoteCheckoutShallowReason       = "this checkout is shallow"
	localRemoteAbsentBranchReasonFormat    = "the remote does not hold %s"
	localRemoteCheckoutPathsErrorFormat    = "gitx: describing the checkout %s: %w"
	localRemoteCheckoutPathsMalformedText  = "git described the checkout as %q"
)

// localRemoteFetchSettings are the settings with which `git fetch` checks the
// objects it receives.
var localRemoteFetchSettings = []string{"fetch.fsckobjects", "transfer.fsckobjects"}

// localFetchCheckout is where a fetch writes: the checkout's configuration
// and shallow file, as git names them, and its settings.
type localFetchCheckout struct {
	shallowPath string
	settings    repositorySettings
}

func (r *localRepositoryRemote) fetchRefs(ctx context.Context, branches, refs []string) error {
	checkoutGit := r.transport.git
	if reason, isOperator, err := r.findFetchRefusal(ctx); err != nil || reason != "" {
		if err != nil {
			reason = fmt.Sprintf(localRemoteGateErrorReasonFormat, err)
		}
		r.handOver(localRemoteFetchOperationName, reason, isOperator)
		return r.transport.fetchRefs(ctx, branches, refs)
	}
	started := time.Now()
	heads, err := r.listHeadsExact(ctx, refs)
	if err != nil {
		// A listing bounded the way ls-remote's is can refuse what a fetch,
		// which names its refs exactly, does not.
		r.handOver(localRemoteFetchOperationName, fmt.Sprintf(localRemoteReadErrorReasonFormat, err), false)
		return r.transport.fetchRefs(ctx, branches, refs)
	}
	tips := make(map[string]string, len(heads))
	for _, head := range heads {
		tips[head.Name] = head.OID
	}
	var commands bytes.Buffer
	objects := make([]string, 0, len(refs))
	for i, ref := range refs {
		oid, isHeld := tips[branches[i]]
		if !isHeld {
			r.handOver(localRemoteFetchOperationName, fmt.Sprintf(localRemoteAbsentBranchReasonFormat, ref), false)
			return r.transport.fetchRefs(ctx, branches, refs)
		}
		fmt.Fprintf(&commands, localRemoteSetCommandFormat, TransportRefPrefix+branches[i], oid)
		if !slices.Contains(objects, oid) {
			objects = append(objects, oid)
		}
	}
	copier := localObjectCopy{source: r.repository, destination: checkoutGit}
	if err := copier.copyClosures(ctx, objects); err != nil {
		if errors.Is(err, errLocalCopyDeclined) {
			r.handOver(localRemoteFetchOperationName, err.Error(), false)
			return r.transport.fetchRefs(ctx, branches, refs)
		}
		return transportError(err, r.remote, "fetching %d refs", len(branches))
	}
	if _, err := checkoutGit.runStream(ctx, gitStream{stdin: &commands}, refTransactionCommandName, refTransactionStdinFlag); err != nil {
		return transportError(err, r.remote, "fetching %d refs", len(branches))
	}
	r.traceOperation(started, append([]string{localRemoteFetchOperationName}, refs...)...)
	r.runFetchMaintenance(ctx)
	return nil
}

// findFetchRefusal names what makes git's fetch differ from this file's:
// hidden refs in the remote, and a checkout that checks what it receives or
// is shallow.
func (r *localRepositoryRemote) findFetchRefusal(ctx context.Context) (string, bool, error) {
	if refusal, err := r.findReadRefusal(ctx); err != nil || refusal != "" {
		return refusal, true, err
	}
	checkout, err := r.resolveCheckout(ctx)
	if err != nil {
		return "", false, err
	}
	values, err := checkout.settings.resolve(ctx, r.transport.git)
	if err != nil {
		return "", false, err
	}
	for _, setting := range localRemoteFetchSettings {
		if value, isSet := values[setting]; isSet && !slices.Contains(localRemoteFalseValues, strings.ToLower(value)) {
			return fmt.Sprintf(localRemoteCheckoutSettingReasonFormat, setting), true, nil
		}
	}
	if _, err := os.Lstat(checkout.shallowPath); err == nil {
		return localRemoteCheckoutShallowReason, false, nil
	}
	return "", false, nil
}

// resolveCheckout asks git once where this checkout keeps its configuration
// and its shallow file, which a linked worktree keeps in the main one.
func (r *localRepositoryRemote) resolveCheckout(ctx context.Context) (*localFetchCheckout, error) {
	r.checkoutMu.Lock()
	defer r.checkoutMu.Unlock()
	if r.checkout != nil {
		return r.checkout, nil
	}
	git := r.transport.git
	out, err := git.run(ctx, transportResolveRevisionCommandName, localRemotePathFormatFlag,
		localRemoteGitPathFlag, localRemoteConfigurationFileName, localRemoteGitPathFlag, localRemoteShallowFileName)
	if err != nil {
		return nil, fmt.Errorf(localRemoteCheckoutPathsErrorFormat, git.Dir, err)
	}
	paths := strings.Split(strings.TrimSpace(out), transportObjectLineSeparatorText)
	if len(paths) != localRemoteCheckoutPathsCount {
		return nil, fmt.Errorf(localRemoteCheckoutPathsErrorFormat, git.Dir, fmt.Errorf(localRemoteCheckoutPathsMalformedText, out))
	}
	r.checkout = &localFetchCheckout{shallowPath: paths[1], settings: repositorySettings{configPath: paths[0]}}
	return r.checkout, nil
}

// runFetchMaintenance is the automatic maintenance `git fetch` runs in the
// checkout, at the pace dispat allows a fetch to run it.
func (r *localRepositoryRemote) runFetchMaintenance(ctx context.Context) {
	git := r.transport.git
	if !automaticMaintenance.isDue(git.Dir) {
		return
	}
	if _, err := git.run(ctx, localRemoteMaintenanceCommand, localRemoteMaintenanceRun,
		localRemoteMaintenanceAuto, localRemoteMaintenanceQuiet); err != nil {
		r.log.Warn().Err(err).Str(localRemoteRemoteField, RedactEndpoint(r.remote)).Msg(localRemoteMaintenanceFailedText)
	}
}
