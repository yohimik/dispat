// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// Fetching from a mailbox that is a local repository: the tips are read by
// the exact listing (local_remote.go), the objects they need beyond this
// checkout's transport refs are copied into its store by the same verifying
// copier a write uses (local_object_copy.go), and the transport refs are set
// in one `git update-ref --stdin`, which states the value each was read at and
// every other ref the copy stopped at. What is left behind is what `git fetch`
// leaves: the refs at the remote's objects with every object they reach, and
// no FETCH_HEAD, no tag, no alternate and no shared object folder.
//
// A fetch whose checkout checks incoming objects (fetch.fsckObjects,
// transfer.fsckObjects) or is shallow, a shallow repository, a requested
// branch the remote does not hold, and a copy the copier declines are fetched
// by git as before.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	localRemoteFetchOperationName = "fetch"
	localRemotePathFormatFlag     = "--path-format=absolute"
	localRemoteGitPathFlag        = "--git-path"
	localRemoteCommonDirFlag      = "--git-common-dir"
	localRemoteCheckoutPathsCount = 6
	localRemoteConfigPathIndex    = 0
	localRemoteShallowPathIndex   = 1
	localRemotePrePushPathIndex   = 2
	localRemoteCommonDirIndex     = 3
	localRemoteObjectFormatIndex  = 4
	localRemoteRefHookIndex       = 5
	// localRemotePrePushHookPath is the hook `git push` runs in the pushing
	// checkout; git's --git-path follows core.hooksPath for it.
	localRemotePrePushHookPath = "hooks/pre-push"
	localRemotePrePushReason   = "this checkout has a pre-push hook, which only git push runs"
	// localRemoteTransactionHookPath is the hook git runs for every ref
	// transaction of the checkout. A fetch in place would hand it the
	// transaction's verify lines, each as `<old> <zero> <ref>`, which it
	// cannot tell from a delete and which git fetch never sends.
	localRemoteTransactionHookPath   = "hooks/reference-transaction"
	localRemoteTransactionHookReason = "this checkout has a reference-transaction hook"

	localRemoteCheckoutSettingReasonFormat = "%s sets %s, which git applies to fetched objects"
	localRemoteCheckoutSubject             = "this checkout"
	localRemoteCheckoutShallowReason       = "this checkout is shallow"
	localRemoteSourceShallowReason         = "the repository is shallow"
	localRemoteAbsentBranchReasonFormat    = "the remote does not hold %s"
	localRemoteWriterReasonFormat          = "%v"
	localRemoteCheckoutPathsErrorFormat    = "gitx: describing the checkout %s: %w"
	localRemoteCheckoutPathsMalformedText  = "git described the checkout as %q"
	localRemoteFetchErrorFormat            = "fetching %d refs"
	localRemoteFetchMovedReasonFormat      = "setting the transport refs failed: %v"
)

// localRemoteFetchSettings are the settings with which `git fetch` checks the
// objects it receives.
var localRemoteFetchSettings = []string{"fetch.fsckobjects", "transfer.fsckobjects"}

// localFetchCheckout is where a fetch writes: the checkout's configuration
// and shallow file, as git names them, its settings, and its ref files. It is
// described again when its configuration file changes, which is where
// core.hooksPath moves the pre-push hook, and at least once a minute.
type localFetchCheckout struct {
	shallowPath string
	prePushPath string
	// refHookPath is where git looks for the checkout's
	// reference-transaction hook.
	refHookPath string
	settings    repositorySettings
	refFiles    *refFileReader
	stamp       localFileStamp
	describedAt time.Time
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
	// A store only git may write is fetched by git, before any listing.
	if declined, isDeclined := checkoutGit.preferredObjectWriter(ctx).(declinedObjectWriter); isDeclined {
		r.handOver(localRemoteFetchOperationName, fmt.Sprintf(localRemoteWriterReasonFormat, declined.reason),
			isOperatorStated(declined.reason))
		return r.transport.fetchRefs(ctx, branches, refs)
	}
	started := time.Now()
	heads, err := r.listHeadsExact(ctx, slices.Compact(slices.Sorted(slices.Values(refs))))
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
	// targets is each transport ref to set and the object it is set to; a
	// branch asked for twice is one update, as git fetch makes it.
	targets := make(map[string]string, len(branches))
	for i, ref := range refs {
		oid, isHeld := tips[branches[i]]
		if !isHeld {
			r.handOver(localRemoteFetchOperationName, fmt.Sprintf(localRemoteAbsentBranchReasonFormat, ref), false)
			return r.transport.fetchRefs(ctx, branches, refs)
		}
		targets[TransportRefPrefix+branches[i]] = oid
	}
	expected, err := r.copyFetched(ctx, targets)
	if err != nil {
		if errors.Is(err, errLocalCopyCorrupt) || ctx.Err() != nil {
			return r.endFetch(started, refs, transportError(err, r.remote, localRemoteFetchErrorFormat, len(branches)))
		}
		r.handOver(localRemoteFetchOperationName, err.Error(), isOperatorStated(err))
		return r.transport.fetchRefs(ctx, branches, refs)
	}
	commands := make([]string, 0, len(expected))
	for _, ref := range slices.Sorted(maps.Keys(expected)) {
		if oid, isTarget := targets[ref]; isTarget {
			commands = append(commands, fmt.Sprintf(localRemoteUpdateCommandFormat, ref, oid, formatExpectedOld(expected[ref], oid)))
			continue
		}
		commands = append(commands, fmt.Sprintf(localRemoteVerifyCommandFormat, ref, expected[ref]))
	}
	if result := r.fetchSession.apply(ctx, commands); result.outcome != refTransactionCommitted {
		if ctx.Err() != nil {
			return r.endFetch(started, refs, transportError(result.reason, r.remote, localRemoteFetchErrorFormat,
				len(branches)))
		}
		// A ref the copy relied on moved, another fetch set a transport ref
		// first, or the helper failed: git fetches against the refs as they
		// are now, which sets the same refs again at most.
		r.handOver(localRemoteFetchOperationName, fmt.Sprintf(localRemoteFetchMovedReasonFormat, result.reason), false)
		return r.transport.fetchRefs(ctx, branches, refs)
	}
	r.traceOperation(started, append([]string{localRemoteFetchOperationName}, refs...)...)
	r.runFetchMaintenance(ctx)
	return nil
}

// endFetch traces a fetch that ends here with err and hands nothing over to
// the transport, as one whose caller ended does: without the line, the fetch
// would leave none.
func (r *localRepositoryRemote) endFetch(started time.Time, refs []string, err error) error {
	r.traceOperationOutcome(started, err, append([]string{localRemoteFetchOperationName}, refs...)...)
	return err
}

// copyFetched copies what the fetched objects need into this checkout. The
// boundary is the transport refs this fetch sets, as they are now, widened to
// every ref of the checkout when a fetched commit names a parent outside
// them. It answers the value each target was read at, absent for none, and
// each other ref the copy stopped at: the transaction that sets the targets
// states them all.
func (r *localRepositoryRemote) copyFetched(ctx context.Context, targets map[string]string) (map[string]string, error) {
	checkout, err := r.resolveCheckout(ctx)
	if err != nil {
		return nil, err
	}
	values, err := checkout.settings.resolve(ctx, r.transport.git)
	if err != nil {
		return nil, err
	}
	names := slices.Sorted(maps.Keys(targets))
	current, err := checkout.refFiles.readRefs(names, values.isTrue(localRemoteIgnoreCaseSetting))
	if err != nil {
		if current, err = readExactRefsWithGit(ctx, r.transport.git, names); err != nil {
			return nil, err
		}
	}
	stops := make(map[string]string)
	limits := resolveCopyLimits(values, localRemoteFetchUnpackLimit)
	objects := slices.Compact(slices.Sorted(maps.Values(targets)))
	copier := localObjectCopy{source: r.repository, destination: r.transport.git, boundary: invertRefs(current),
		widenBoundary: func() map[string]string {
			return listRefTips(ctx, refTipsListing{git: r.transport.git, files: checkout.refFiles, prefix: localRemoteRefsPrefix, log: r.log})
		},
		maxCount: limits.maxCount, syncCount: limits.syncCount, stops: stops,
		unpackSetting: localRemoteFetchUnpackLimit, closures: selectClosureMemo(&r.fetchedClosures, values)}
	if err := r.ceilings.copyWithMemo(ctx, copier, objects); err != nil {
		return nil, err
	}
	expected := maps.Clone(stops)
	for _, name := range names {
		expected[name] = current[name]
	}
	return expected, nil
}

// findFetchRefusal names what makes git's fetch differ from this file's:
// hidden refs in the remote, a shallow remote, and a checkout that checks
// what it receives, is shallow or has a reference-transaction hook.
func (r *localRepositoryRemote) findFetchRefusal(ctx context.Context) (string, bool, error) {
	if refusal, err := r.findReadRefusal(ctx); err != nil || refusal != "" {
		// A failed read is no operator's doing.
		return refusal, err == nil, err
	}
	if _, err := os.Lstat(filepath.Join(r.repository.Dir, localRemoteShallowFileName)); err == nil {
		return localRemoteSourceShallowReason, true, nil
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
		if _, isSet := values[setting]; isSet && !values.isFalse(setting) {
			subject := values.describeSetter(setting)
			if subject == localRemoteRepositorySubject {
				subject = localRemoteCheckoutSubject
			}
			return fmt.Sprintf(localRemoteCheckoutSettingReasonFormat, subject, setting), true, nil
		}
	}
	if _, err := os.Lstat(checkout.shallowPath); err == nil {
		return localRemoteCheckoutShallowReason, false, nil
	}
	if isExecutableFile(checkout.refHookPath) {
		return localRemoteTransactionHookReason, true, nil
	}
	return "", false, nil
}

// resolveCheckout asks git where this checkout keeps its configuration, its
// shallow file, its pre-push hook and its shared refs, which a linked
// worktree keeps in the main one, and asks again once the description is
// stale.
func (r *localRepositoryRemote) resolveCheckout(ctx context.Context) (*localFetchCheckout, error) {
	r.checkoutMu.Lock()
	defer r.checkoutMu.Unlock()
	if r.checkout != nil && time.Since(r.checkout.describedAt) < localRemoteSettingsLifetime &&
		stampLocalFile(r.checkout.settings.configPath) == r.checkout.stamp {
		return r.checkout, nil
	}
	describedAt := time.Now()
	git := r.transport.git
	out, err := git.run(ctx, transportResolveRevisionCommandName, localRemotePathFormatFlag,
		localRemoteGitPathFlag, localRemoteConfigurationFileName, localRemoteGitPathFlag, localRemoteShallowFileName,
		localRemoteGitPathFlag, localRemotePrePushHookPath, localRemoteCommonDirFlag, looseObjectStoreFormatFlag,
		localRemoteGitPathFlag, localRemoteTransactionHookPath)
	if err != nil {
		return nil, fmt.Errorf(localRemoteCheckoutPathsErrorFormat, git.Dir, err)
	}
	paths := strings.Split(strings.TrimSpace(out), transportObjectLineSeparatorText)
	if len(paths) != localRemoteCheckoutPathsCount || !filepath.IsAbs(paths[localRemoteCommonDirIndex]) {
		return nil, fmt.Errorf(localRemoteCheckoutPathsErrorFormat, git.Dir, fmt.Errorf(localRemoteCheckoutPathsMalformedText, out))
	}
	configPath := paths[localRemoteConfigPathIndex]
	r.checkout = &localFetchCheckout{shallowPath: paths[localRemoteShallowPathIndex], prePushPath: paths[localRemotePrePushPathIndex],
		refHookPath: paths[localRemoteRefHookIndex], settings: repositorySettings{configPath: configPath}, refFiles: newFormatRefFileReader(paths[localRemoteCommonDirIndex], paths[localRemoteObjectFormatIndex]),
		stamp: stampLocalFile(configPath), describedAt: describedAt}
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
		if log := gitLogger(r.log, logger.LevelWarn); log.IsEnabled(logger.LevelWarn) {
			log.Warn(localRemoteCheckoutMaintenanceFailedMessage,
				logger.Err(err),
				logger.Str(refTransactionDirField, git.Dir),
				logger.Str(localRemoteRemoteField, RedactEndpoint(r.remote)),
			)
		}
	}
}
