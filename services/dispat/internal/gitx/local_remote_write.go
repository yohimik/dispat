// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// Writing a mailbox that is a local repository: the objects a push would send
// are copied into its store (local_object_copy.go) and its refs are moved in
// one transaction of its ref backend (ref_transaction_session.go).
//
// receive-pack does more than move refs: it runs hooks and applies the
// receive.* and transfer.* settings. The direct path is taken only when the
// repository has none of those that could refuse or alter a push, which the
// gate checks before every write; anything else, including a write the
// copier declines, goes through the transport as it always did, with one
// line saying why. What is left of receive-pack is its outcome: a lease is the
// expected old value of an update, a ref already at its new object is
// verified rather than moved, and the answer is told apart by what git
// acknowledged, never by its wording.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	localRemoteHookFolderName      = "hooks"
	localRemoteHooksPathSetting    = "core.hookspath"
	localRemoteAutoGCSetting       = "receive.autogc"
	localRemoteHomePrefix          = "~/"
	localRemoteWorktreesFolderName = "worktrees"
	localRemoteShallowFileName     = "shallow"
	localRemoteWindowsPlatformName = "windows"
	localRemoteExecutableModeBits  = 0o111
	// localRemoteTransactionMinimumMinorVersion is the first git 2 release
	// whose `update-ref --stdin` runs a second transaction after a first one
	// was committed, which the held-open session relies on; 2.27 brought the
	// start, prepare and commit verbs, and 2.30 a session of many.
	localRemoteTransactionMinimumMinorVersion = 30
	localRemoteGitMajorVersion                = 2
	localRemoteGitVersionNumbersCount         = 2
	// localRemoteDeleteAttemptsCount bounds the transactions of one delete:
	// a ref that moved after the first read is set aside and the rest tried
	// once more, which is what a non-atomic push does with a stale ref.
	localRemoteDeleteAttemptsCount = 2

	localRemoteUpdateCommandFormat = "update %s %s %s"
	localRemoteVerifyCommandFormat = "verify %s %s"
	localRemoteDeleteCommandFormat = "delete %s %s"
	localRemoteRefReadFormat       = "--format=%(objectname) %(refname)"
	// localRemoteStopMovedReasonFormat is a write whose copy relied on a ref
	// that moved before the transaction.
	localRemoteStopMovedReasonFormat = "the ref %s the copy stopped at moved during the write"
	// localRemoteRefsPrefix is every ref a copy's boundary widens to, as
	// git's own negotiation counts every ref of the receiving side.
	localRemoteRefsPrefix        = "refs/"
	localRemoteSymbolicRefPrefix = "ref:"
	localRemoteTipsFailedText    = "the refs a copy widens its boundary to could not be listed"
	localRemoteZeroDigit         = "0"
	localRemoteHeadFileName      = "HEAD"
	localRemoteHooksPathPrefixes = "~%"

	localRemoteAdvertiseAtomicSetting     = "receive.advertiseatomic"
	localRemoteDenyDeleteCurrentSetting   = "receive.denydeletecurrent"
	localRemoteReceiveUnpackLimit         = "receive.unpacklimit"
	localRemoteFetchUnpackLimit           = "fetch.unpacklimit"
	localRemoteTransferUnpackLimitSetting = "transfer.unpacklimit"

	localRemotePushOperationName   = "push"
	localRemoteDeleteOperationName = "delete"
	localRemoteMaintenanceCommand  = "maintenance"
	localRemoteMaintenanceRun      = "run"
	localRemoteMaintenanceAuto     = "--auto"
	localRemoteMaintenanceQuiet    = "--quiet"

	localRemoteHookReasonFormat       = "the repository has a %s hook"
	localRemoteHooksPathReasonFormat  = "core.hooksPath is %q, which only git expands"
	localRemoteAtomicReason           = "receive.advertiseAtomic is false, so the transport refuses an atomic push"
	localRemoteDeleteCurrentReason    = "a delete names the branch the repository's HEAD names"
	localRemoteDeleteHeadUnreadReason = "the repository keeps its refs where only git reads which branch HEAD names"
	localRemoteCancelledReasonText    = "the caller stopped waiting before anything was sent"
	localRemoteAtomicErrorFormat      = "gitx: atomic push on %s: %w"
	localRemoteAtomicRefusedFormat    = "gitx: atomic push on %s: %w: %w"
	localRemoteLeasedErrorFormat      = "gitx: %s on %s: %w"
	localRemoteLeasedRefusedFormat    = "gitx: %s on %s was refused (%w): %w"
	localRemoteUnknownErrorFormat     = "%w: %w"
	localRemoteAtomicOperationFormat  = "atomically pushing %d refs"
	localRemoteLeasedOperationFormat  = "pushing %s"
	localRemoteWriteMessage           = "a coordination remote was written in place"
	localRemoteWorktreeReason         = "the repository has linked worktrees"
	localRemoteShallowReason          = "the repository is shallow"
	localRemoteWindowsReason          = "writes on Windows are left to the transport"
	localRemoteVersionReasonFormat    = "git %q has no ref transaction verbs"
	localRemoteGateErrorReasonFormat  = "the repository could not be checked: %v"
	localRemoteReadErrorReasonFormat  = "the refs could not be read: %v"
	localRemoteCopyReasonFormat       = "%v"
	localRemoteDeleteLeaseReason      = "a delete expects a ref to be absent"
	localRemoteRefLineErrorText       = "gitx: malformed local ref line"
	localRemoteMaintenanceFailedText  = "automatic maintenance of a local coordination remote failed"
	localRemoteDeleteUnsettledText    = "a leased delete in a local coordination remote did not settle"
	localRemoteSettingsFailedText     = "the settings of a local coordination remote could not be read for its maintenance"

	// localRemoteCheckoutMaintenanceFailedMessage is the maintenance a fetch
	// runs in this checkout failing, not the mailbox's.
	localRemoteCheckoutMaintenanceFailedMessage = "automatic maintenance of this checkout failed after a fetch " +
		"from a local coordination remote"
)

// localRemoteUnsetBranchResult is a ref of a delete with no outcome yet.
const localRemoteUnsetBranchResult BranchResult = 0

// localRemoteVerdictNames name a push verdict in the debug line of a write.
var localRemoteVerdictNames = map[localRemotePushVerdict]string{
	localRemotePushApplied: "applied", localRemotePushStale: "stale", localRemotePushRefused: "refused",
	localRemotePushUnknown: "unknown", localRemotePushHandedOver: "handed over",
}

// localRemoteDeleteCurrentAllowances are the values of receive.denyDeleteCurrent
// with which receive-pack deletes the branch HEAD names.
var localRemoteDeleteCurrentAllowances = []string{"false", "no", "off", "0", "ignore", "warn"}

// localRemoteReceiveHooks are the hooks receive-pack runs, any of which can
// refuse a push or act on it. The reference-transaction hook would run for a
// write in place too, but it would be handed the transaction's verify lines,
// each as `<old> <zero> <ref>`, which it cannot tell from a delete and which
// a push never sends.
var localRemoteReceiveHooks = []string{
	"pre-receive", "update", "post-receive", "post-update", "proc-receive", "push-to-checkout",
	"reference-transaction",
}

// localRemoteWriteSettings are the settings with which receive-pack refuses
// or alters a push. A repository stating one, other than as false, is
// written by the transport.
var localRemoteWriteSettings = []string{
	"receive.denydeletes",
	"receive.denynonfastforwards",
	"receive.fsckobjects",
	"receive.hiderefs",
	"receive.maxinputsize",
	"receive.procreceiverefs",
	"receive.shallowupdate",
	"receive.updateserverinfo",
	"transfer.fsckobjects",
	"transfer.hiderefs",
}

// localRemoteWriteSettingPrefixes are families of such settings: fsck rules
// for incoming objects, and hooks stated in configuration.
var localRemoteWriteSettingPrefixes = []string{"receive.fsck.", "hook."}

// localRemoteFalseValues are the spellings git reads as false; a numeric
// limit of zero is no limit.
var localRemoteFalseValues = []string{"false", "no", "off", "0"}

// localRemoteBranchResultNames name a delete's results in its log line.
var localRemoteBranchResultNames = map[BranchResult]string{
	BranchDeleted: "deleted",
	BranchStale:   "stale",
	BranchRefused: "refused",
	BranchUnknown: "unknown",
}

// localRemotePushVerdict is what became of a push answered here.
type localRemotePushVerdict int

const (
	localRemotePushApplied localRemotePushVerdict = iota + 1
	localRemotePushStale
	localRemotePushRefused
	localRemotePushUnknown
	// localRemotePushHandedOver is a push this file did not make: the
	// transport is to make it.
	localRemotePushHandedOver
)

type localRemotePushResult struct {
	verdict localRemotePushVerdict
	reason  error
}

// errLocalCopyCorrupt marks an object of this checkout that does not hash to
// its name: the receiving side would refuse it.
var errLocalCopyCorrupt = errors.New("gitx: an object to send is corrupt")

func (r *localRepositoryRemote) pushAtomic(ctx context.Context, updates []leasedRefUpdate) error {
	result := r.writeUpdates(ctx, updates, true)
	switch result.verdict {
	case localRemotePushHandedOver:
		return r.transport.pushAtomic(ctx, updates)
	case localRemotePushApplied:
		return nil
	case localRemotePushStale:
		return fmt.Errorf(localRemoteAtomicErrorFormat, RedactURL(r.remote), ErrLeaseRejected)
	case localRemotePushRefused:
		return fmt.Errorf(localRemoteAtomicRefusedFormat, RedactURL(r.remote), ErrRemoteRefused, result.reason)
	}
	return fmt.Errorf(localRemoteUnknownErrorFormat, ErrPushUnknown,
		transportError(result.reason, r.remote, localRemoteAtomicOperationFormat, len(updates)))
}

func (r *localRepositoryRemote) pushLeased(ctx context.Context, update leasedRefUpdate) error {
	result := r.writeUpdates(ctx, []leasedRefUpdate{update}, false)
	switch result.verdict {
	case localRemotePushHandedOver:
		return r.transport.pushLeased(ctx, update)
	case localRemotePushApplied:
		return nil
	case localRemotePushStale:
		return fmt.Errorf(localRemoteLeasedErrorFormat, update.ref, RedactURL(r.remote), ErrLeaseRejected)
	case localRemotePushRefused:
		return fmt.Errorf(localRemoteLeasedRefusedFormat, update.ref, RedactURL(r.remote), result.reason, ErrRemoteRefused)
	}
	return fmt.Errorf(localRemoteUnknownErrorFormat, ErrPushUnknown,
		transportError(result.reason, r.remote, localRemoteLeasedOperationFormat, update.ref))
}

// writeUpdates moves every ref to its new object under its lease, or none,
// and logs what became of it. isAtomic is a write the transport would make
// as an atomic push, whatever its number of refs.
func (r *localRepositoryRemote) writeUpdates(ctx context.Context, updates []leasedRefUpdate, isAtomic bool) localRemotePushResult {
	refs := updateRefNames(updates)
	started := time.Now()
	result := r.decideUpdates(ctx, updates, isAtomic)
	if result.verdict != localRemotePushHandedOver {
		r.logWrite(localRemotePushOperationName, refs, result)
		r.traceOperation(started, append([]string{localRemotePushOperationName}, refs...)...)
	}
	return result
}

func updateRefNames(updates []leasedRefUpdate) []string {
	refs := make([]string, 0, len(updates))
	for _, update := range updates {
		refs = append(refs, update.ref)
	}
	return refs
}

// logWrite is the debug line of a write answered here: its refs, its verdict,
// and for a refusal or an unknown outcome why.
func (r *localRepositoryRemote) logWrite(operation string, refs []string, result localRemotePushResult) {
	if log := gitLogger(r.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(localRemoteWriteMessage,
			logger.Str(localRemoteRemoteField, RedactEndpoint(r.remote)),
			logger.Str(localRemoteOperationField, operation),
			logger.Strs(localRemoteRefsField, refs),
			logger.Str(localRemoteVerdictField, localRemoteVerdictNames[result.verdict]),
			logger.Err(result.reason),
		)
	}
}

func (r *localRepositoryRemote) decideUpdates(ctx context.Context, updates []leasedRefUpdate, isAtomic bool) localRemotePushResult {
	if err := ctx.Err(); err != nil {
		return localRemotePushResult{verdict: localRemotePushUnknown, reason: fmt.Errorf(localRemoteUnknownErrorFormat,
			errors.New(localRemoteCancelledReasonText), err)}
	}
	if reason, isOperator := r.findWriteRefusal(ctx, isAtomic); reason != "" {
		r.handOver(localRemotePushOperationName, reason, isOperator)
		return localRemotePushResult{verdict: localRemotePushHandedOver}
	}
	refs := updateRefNames(updates)
	current, err := r.readExactRefs(ctx, refs)
	if err == nil && slices.ContainsFunc(updates, func(update leasedRefUpdate) bool { return isLeaseLost(update, current[update.ref]) }) {
		current, err = r.rereadExactRefs(ctx, refs)
	}
	if err != nil {
		return r.handOverOrUnknown(ctx, localRemoteHandOver{operation: localRemotePushOperationName,
			reason: fmt.Sprintf(localRemoteReadErrorReasonFormat, err), err: err})
	}
	commands, tips := make([]string, 0, len(updates)), make([]string, 0, len(updates))
	// expected is where each ref has to be for the transaction to prepare.
	expected := make(map[string]string, len(updates))
	for _, update := range updates {
		at := current[update.ref]
		expected[update.ref] = at
		switch {
		case at == update.oid:
			commands = append(commands, fmt.Sprintf(localRemoteVerifyCommandFormat, update.ref, update.oid))
		case isLeaseLost(update, at):
			return localRemotePushResult{verdict: localRemotePushStale}
		default:
			commands = append(commands, fmt.Sprintf(localRemoteUpdateCommandFormat, update.ref, update.oid,
				formatExpectedOld(update.expectedOld, update.oid)))
			tips = append(tips, update.oid)
		}
	}
	if len(tips) > 0 {
		stops, result, isDecided := r.copyTips(ctx, tips, current)
		if isDecided {
			return result
		}
		for _, ref := range slices.Sorted(maps.Keys(stops)) {
			if _, isLeased := expected[ref]; !isLeased {
				commands = append(commands, fmt.Sprintf(localRemoteVerifyCommandFormat, ref, stops[ref]))
				expected[ref] = stops[ref]
			}
		}
	}
	result := r.session.apply(ctx, commands)
	switch result.outcome {
	case refTransactionCommitted:
		return localRemotePushResult{verdict: localRemotePushApplied}
	case refTransactionUnknown:
		return localRemotePushResult{verdict: localRemotePushUnknown, reason: result.reason}
	}
	return r.settleUnprepared(ctx, settledRefs{expected: expected, leased: refs}, result.reason)
}

// isLeaseLost is a ref neither at its lease nor already at its new object.
func isLeaseLost(update leasedRefUpdate, at string) bool {
	return at != update.oid && at != update.expectedOld
}

// rereadExactRefs reads the refs again with the packed-refs file parsed anew,
// so that no lost lease is reported on a parse the file's timestamps could not
// tell from a newer one.
func (r *localRepositoryRemote) rereadExactRefs(ctx context.Context, refs []string) (map[string]string, error) {
	r.refFiles.forgetPackedRefs()
	return r.readExactRefs(ctx, refs)
}

// copyTips copies what the tips need into the repository, the refs the write
// read being the boundary, and answers the refs the copy stopped at, or a
// verdict when the write ends here. Nothing was sent to any ref yet, so a
// copy that failed for anything but a corrupt object or a cancelled caller is
// the transport's to make.
func (r *localRepositoryRemote) copyTips(ctx context.Context, tips []string, current map[string]string) (map[string]string,
	localRemotePushResult, bool) {
	values, err := r.settings.resolve(ctx, r.repository)
	if err != nil {
		return nil, r.handOverOrUnknown(ctx, localRemoteHandOver{operation: localRemotePushOperationName,
			reason: fmt.Sprintf(localRemoteGateErrorReasonFormat, err), err: err}), true
	}
	stops := make(map[string]string)
	limits := resolveCopyLimits(values, localRemoteReceiveUnpackLimit)
	copier := localObjectCopy{source: r.transport.git, destination: r.repository, boundary: invertRefs(current),
		widenBoundary: func() map[string]string {
			return listRefTips(ctx, refTipsListing{git: r.repository, files: r.refFiles, prefix: localRemoteRefsPrefix, log: r.log})
		}, maxCount: limits.maxCount, syncCount: limits.syncCount, stops: stops,
		unpackSetting: localRemoteReceiveUnpackLimit, closures: selectClosureMemo(&r.writtenClosures, values)}
	err = r.ceilings.copyWithMemo(ctx, copier, tips)
	switch {
	case err == nil:
		return stops, localRemotePushResult{}, false
	case errors.Is(err, errLocalCopyCorrupt):
		return nil, localRemotePushResult{verdict: localRemotePushRefused, reason: err}, true
	}
	return nil, r.handOverOrUnknown(ctx, localRemoteHandOver{operation: localRemotePushOperationName,
		reason: fmt.Sprintf(localRemoteCopyReasonFormat, err), err: err}), true
}

// invertRefs answers each object of refs with one ref that points at it, the
// first by name.
func invertRefs(refs map[string]string) map[string]string {
	inverted := make(map[string]string, len(refs))
	for _, ref := range slices.Sorted(maps.Keys(refs)) {
		if _, isKnown := inverted[refs[ref]]; !isKnown {
			inverted[refs[ref]] = ref
		}
	}
	return inverted
}

// handOverOrUnknown hands an operation nothing was sent for to the transport,
// unless the caller stopped waiting: then the transport would not run either,
// and the outcome is unknown, as a push cut short is.
func (r *localRepositoryRemote) handOverOrUnknown(ctx context.Context, handOver localRemoteHandOver) localRemotePushResult {
	if ctx.Err() != nil {
		return localRemotePushResult{verdict: localRemotePushUnknown, reason: handOver.err}
	}
	r.handOver(handOver.operation, handOver.reason, isOperatorStated(handOver.err))
	return localRemotePushResult{verdict: localRemotePushHandedOver}
}

// localRemoteHandOver is an operation nothing was sent for, why it goes to
// the transport, and the failure behind that.
type localRemoteHandOver struct {
	operation string
	reason    string
	err       error
}

// deleteBatch is one delete call: the leases, the full ref name of each, and
// the result of each, unset until it is known.
type deleteBatch struct {
	leases  []BranchLease
	refs    []string
	results []BranchResult
}

// refTipsListing is where listRefTips reads: a repository, the reader of its
// ref files, and the refs to list.
type refTipsListing struct {
	git    *LocalGitx
	files  *refFileReader
	prefix string
	log    zerolog.Logger
}

// listRefTips answers every ref below a prefix with its object: the boundary
// a copy widens to when a new commit names a parent outside the refs the
// operation read. It reads the ref files, or runs one for-each-ref when they
// cannot answer; a listing that fails widens nothing.
func listRefTips(ctx context.Context, listing refTipsListing) map[string]string {
	found, err := listing.files.listRefs(listing.prefix, isEveryRefWanted)
	if err == nil {
		return found
	}
	if log := gitLogger(listing.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(localRemoteFilesLeftMessage,
			logger.Err(err),
			logger.Str(refTransactionDirField, listing.git.Dir),
		)
	}
	out, err := listing.git.run(ctx, localRemoteListingCommandName, localRemoteRefReadFormat, listing.prefix)
	if err != nil {
		if log := gitLogger(listing.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(localRemoteTipsFailedText,
				logger.Err(err),
				logger.Str(refTransactionDirField, listing.git.Dir),
			)
		}
		return nil
	}
	found = make(map[string]string)
	for line := range strings.Lines(out) {
		oid, ref, isLine := strings.Cut(strings.TrimSuffix(line, transportObjectLineSeparatorText), localRemoteListingFieldSeparator)
		if !isLine || !transportOID(oid) {
			if log := gitLogger(listing.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(localRemoteTipsFailedText,
					logger.Str(refTransactionDirField, listing.git.Dir),
				)
			}
			return nil
		}
		found[ref] = oid
	}
	return found
}

// settledRefs is what a transaction that moved nothing stated: every ref
// with the value it expected, and which of them it leased; the others are the
// refs a copy stopped at.
type settledRefs struct {
	expected map[string]string
	leased   []string
}

// settleUnprepared tells a lost lease from a refusal once a transaction moved
// nothing, by one exact read: a leased ref no longer where the transaction
// expected it lost its lease. A ref the copy stopped at that moved leaves the
// write to the transport, which copies against the refs as they are now.
func (r *localRepositoryRemote) settleUnprepared(ctx context.Context, settled settledRefs, reason error) localRemotePushResult {
	if ctx.Err() != nil {
		return localRemotePushResult{verdict: localRemotePushUnknown, reason: reason}
	}
	refs := slices.Sorted(maps.Keys(settled.expected))
	current, err := r.rereadExactRefs(ctx, refs)
	if err != nil {
		return localRemotePushResult{verdict: localRemotePushUnknown, reason: errors.Join(reason, err)}
	}
	for _, ref := range settled.leased {
		if current[ref] != settled.expected[ref] {
			return localRemotePushResult{verdict: localRemotePushStale}
		}
	}
	for _, ref := range refs {
		if current[ref] != settled.expected[ref] {
			r.handOver(localRemotePushOperationName, fmt.Sprintf(localRemoteStopMovedReasonFormat, ref), false)
			return localRemotePushResult{verdict: localRemotePushHandedOver}
		}
	}
	return localRemotePushResult{verdict: localRemotePushRefused, reason: reason}
}

// formatExpectedOld is the old value an update states: the lease, or the
// zero id of the object format, which says the ref must not exist.
func formatExpectedOld(expectedOld, newOID string) string {
	if expectedOld != "" {
		return expectedOld
	}
	return strings.Repeat(localRemoteZeroDigit, len(newOID))
}

func (r *localRepositoryRemote) deleteLeased(ctx context.Context, leases []BranchLease, refs []string) ([]BranchOutcome, error) {
	if slices.ContainsFunc(leases, func(lease BranchLease) bool { return lease.ExpectedOld == "" }) {
		r.handOver(localRemoteDeleteOperationName, localRemoteDeleteLeaseReason, false)
		return r.transport.deleteLeased(ctx, leases, refs)
	}
	if err := ctx.Err(); err != nil {
		return r.formatDeleteOutcomes(deleteBatch{leases: leases, refs: refs, results: make([]BranchResult, len(leases))}, BranchUnknown), nil
	}
	if reason, isOperator := r.findDeleteRefusal(ctx, refs); reason != "" {
		r.handOver(localRemoteDeleteOperationName, reason, isOperator)
		return r.transport.deleteLeased(ctx, leases, refs)
	}
	started := time.Now()
	current, err := r.readExactRefs(ctx, refs)
	if err == nil && isAnyDeleteLeaseLost(leases, refs, current) {
		current, err = r.rereadExactRefs(ctx, refs)
	}
	if err != nil {
		r.handOver(localRemoteDeleteOperationName, fmt.Sprintf(localRemoteReadErrorReasonFormat, err), false)
		return r.transport.deleteLeased(ctx, leases, refs)
	}
	results := make([]BranchResult, len(leases))
	var pending []int
	for i, lease := range leases {
		if current[refs[i]] != lease.ExpectedOld {
			results[i] = BranchStale
			continue
		}
		pending = append(pending, i)
	}
	batch := deleteBatch{leases: leases, refs: refs, results: results}
	pending = r.deleteTogether(ctx, batch, pending)
	for _, i := range pending {
		r.deleteAlone(ctx, batch, i)
	}
	outcomes := r.formatDeleteOutcomes(batch, BranchUnknown)
	r.traceOperation(started, append([]string{localRemoteDeleteOperationName}, refs...)...)
	if slices.Contains(results, BranchDeleted) {
		r.runOwedMaintenance(ctx)
	}
	return outcomes, nil
}

func isAnyDeleteLeaseLost(leases []BranchLease, refs []string, current map[string]string) bool {
	for i, lease := range leases {
		if current[refs[i]] != lease.ExpectedOld {
			return true
		}
	}
	return false
}

// formatDeleteOutcomes answers an outcome per lease, unset ones as fallback,
// and logs them by name.
func (r *localRepositoryRemote) formatDeleteOutcomes(batch deleteBatch, fallback BranchResult) []BranchOutcome {
	outcomes := make([]BranchOutcome, 0, len(batch.leases))
	names := make([]string, 0, len(batch.leases))
	for i, lease := range batch.leases {
		if batch.results[i] == localRemoteUnsetBranchResult {
			batch.results[i] = fallback
		}
		outcomes = append(outcomes, BranchOutcome{Branch: lease.Branch, Result: batch.results[i]})
		names = append(names, localRemoteBranchResultNames[batch.results[i]])
	}
	if log := gitLogger(r.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(localRemoteWriteMessage,
			logger.Str(localRemoteRemoteField, RedactEndpoint(r.remote)),
			logger.Str(localRemoteOperationField, localRemoteDeleteOperationName),
			logger.Strs(localRemoteRefsField, batch.refs),
			logger.Strs(localRemoteVerdictField, names),
		)
	}
	return outcomes
}

// deleteTogether deletes the pending refs in one transaction, setting aside
// the ones another writer moved, as a non-atomic push does with a stale ref,
// and answers the refs left for one transaction each: those of a transaction
// that failed for another reason than a moved ref, which a push would still
// have deleted one by one.
func (r *localRepositoryRemote) deleteTogether(ctx context.Context, batch deleteBatch, pending []int) []int {
	for attempt := 0; attempt < localRemoteDeleteAttemptsCount && len(pending) > 0; attempt++ {
		commands := make([]string, 0, len(pending))
		for _, i := range pending {
			commands = append(commands, fmt.Sprintf(localRemoteDeleteCommandFormat, batch.refs[i], batch.leases[i].ExpectedOld))
		}
		result := r.session.apply(ctx, commands)
		switch {
		case result.outcome == refTransactionCommitted:
			markBranchResults(batch.results, pending, BranchDeleted)
			return nil
		case result.outcome == refTransactionUnknown || ctx.Err() != nil:
			if log := gitLogger(r.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(localRemoteDeleteUnsettledText,
					logger.Err(result.reason),
					logger.Str(localRemoteRemoteField, RedactEndpoint(r.remote)),
				)
			}
			markBranchResults(batch.results, pending, BranchUnknown)
			return nil
		}
		remaining, err := r.setAsideMovedDeletes(ctx, batch, pending)
		if err != nil {
			if log := gitLogger(r.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(localRemoteDeleteUnsettledText,
					logger.Err(errors.Join(result.reason, err)),
					logger.Str(localRemoteRemoteField, RedactEndpoint(r.remote)),
				)
			}
			markBranchResults(batch.results, pending, BranchUnknown)
			return nil
		}
		if len(remaining) == len(pending) {
			return remaining
		}
		pending = remaining
	}
	return pending
}

// deleteAlone deletes one ref in a transaction of its own.
func (r *localRepositoryRemote) deleteAlone(ctx context.Context, batch deleteBatch, i int) {
	ref, lease := batch.refs[i], batch.leases[i]
	result := r.session.apply(ctx, []string{fmt.Sprintf(localRemoteDeleteCommandFormat, ref, lease.ExpectedOld)})
	if result.outcome == refTransactionCommitted {
		batch.results[i] = BranchDeleted
		return
	}
	if result.outcome == refTransactionUnknown || ctx.Err() != nil {
		batch.results[i] = BranchUnknown
		return
	}
	settled := r.settleUnprepared(ctx, settledRefs{expected: map[string]string{ref: lease.ExpectedOld},
		leased: []string{ref}}, result.reason)
	switch settled.verdict {
	case localRemotePushStale:
		batch.results[i] = BranchStale
	case localRemotePushRefused:
		if log := gitLogger(r.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(localRemoteDeleteUnsettledText,
				logger.Err(settled.reason),
				logger.Str(localRemoteRemoteField, RedactEndpoint(r.remote)),
			)
		}
		batch.results[i] = BranchRefused
	default:
		batch.results[i] = BranchUnknown
	}
}

// setAsideMovedDeletes marks stale the pending refs that are no longer at
// their lease, and answers the rest. A read that fails is answered as an
// error, so nothing is marked on a guess.
func (r *localRepositoryRemote) setAsideMovedDeletes(ctx context.Context, batch deleteBatch, pending []int) ([]int, error) {
	pendingRefs := make([]string, 0, len(pending))
	for _, i := range pending {
		pendingRefs = append(pendingRefs, batch.refs[i])
	}
	current, err := r.rereadExactRefs(ctx, pendingRefs)
	if err != nil {
		return pending, err
	}
	remaining := make([]int, 0, len(pending))
	for _, i := range pending {
		if current[batch.refs[i]] != batch.leases[i].ExpectedOld {
			batch.results[i] = BranchStale
			continue
		}
		remaining = append(remaining, i)
	}
	return remaining, nil
}

func markBranchResults(results []BranchResult, indexes []int, result BranchResult) {
	for _, i := range indexes {
		results[i] = result
	}
}

// runOwedMaintenance is the automatic maintenance receive-pack would have run
// after the push (receive.autogc), paced as a fetch's is. It runs once a run
// closed branches, after their outcome is known, so it is never between a
// write and the next hand-off. The repository's reader is ended after it, so
// no answer about a pack the maintenance removed outlives it.
func (r *localRepositoryRemote) runOwedMaintenance(ctx context.Context) {
	values, err := r.settings.resolve(ctx, r.repository)
	if err != nil {
		if log := gitLogger(r.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(localRemoteSettingsFailedText,
				logger.Err(err),
				logger.Str(localRemoteRemoteField, RedactEndpoint(r.remote)),
			)
		}
		return
	}
	if values.isFalse(localRemoteAutoGCSetting) || !automaticMaintenance.isDue(r.repository.Dir) {
		return
	}
	defer r.repository.CloseObjectReader()
	if _, err := r.repository.run(ctx, localRemoteMaintenanceCommand, localRemoteMaintenanceRun,
		localRemoteMaintenanceAuto, localRemoteMaintenanceQuiet); err != nil {
		if log := gitLogger(r.log, logger.LevelWarn); log.IsEnabled(logger.LevelWarn) {
			log.Warn(localRemoteMaintenanceFailedText,
				logger.Err(err),
				logger.Str(localRemoteRemoteField, RedactEndpoint(r.remote)),
			)
		}
	}
}

// findWriteRefusal names what makes the transport's write differ from this
// file's, and whether an operator stated it: a hook, a setting, a linked
// worktree, a shallow repository, a git without the transaction verbs this
// file needs. It answers the empty string when there is nothing.
func (r *localRepositoryRemote) findWriteRefusal(ctx context.Context, isAtomic bool) (string, bool) {
	if runtime.GOOS == localRemoteWindowsPlatformName {
		return localRemoteWindowsReason, false
	}
	if refusal, err := r.findOperationRefusal(ctx); err != nil || refusal != "" {
		if err != nil {
			return fmt.Sprintf(localRemoteGateErrorReasonFormat, err), false
		}
		return refusal, true
	}
	values, err := r.settings.resolve(ctx, r.repository)
	if err != nil {
		return fmt.Sprintf(localRemoteGateErrorReasonFormat, err), false
	}
	if setting := findWriteSetting(values); setting != "" {
		return fmt.Sprintf(localRemoteSettingReasonFormat, values.describeSetter(setting), setting), true
	}
	// Every write here is atomic; the transport's atomic push needs the
	// receiving side to offer it.
	if isAtomic && values.isFalse(localRemoteAdvertiseAtomicSetting) {
		return localRemoteAtomicReason, true
	}
	if reason := r.findReceiveHook(values); reason != "" {
		return reason, true
	}
	checkout, err := r.resolveCheckout(ctx)
	if err != nil {
		return fmt.Sprintf(localRemoteGateErrorReasonFormat, err), false
	}
	if isExecutableFile(checkout.prePushPath) {
		return localRemotePrePushReason, true
	}
	if entries, err := os.ReadDir(filepath.Join(r.repository.Dir, localRemoteWorktreesFolderName)); err == nil && len(entries) > 0 {
		return localRemoteWorktreeReason, true
	}
	if _, err := os.Lstat(filepath.Join(r.repository.Dir, localRemoteShallowFileName)); err == nil {
		return localRemoteShallowReason, true
	}
	if version := r.resolveVersion(ctx); !isRefTransactionGitVersion(version) {
		return fmt.Sprintf(localRemoteVersionReasonFormat, version), false
	}
	return "", false
}

// findDeleteRefusal is findWriteRefusal for a delete, which receive-pack also
// refuses for the branch HEAD names unless receive.denyDeleteCurrent allows it.
func (r *localRepositoryRemote) findDeleteRefusal(ctx context.Context, refs []string) (string, bool) {
	if reason, isOperator := r.findWriteRefusal(ctx, false); reason != "" {
		return reason, isOperator
	}
	values, err := r.settings.resolve(ctx, r.repository)
	if err != nil {
		return fmt.Sprintf(localRemoteGateErrorReasonFormat, err), false
	}
	if setting, isSet := values[localRemoteDenyDeleteCurrentSetting]; isSet &&
		slices.Contains(localRemoteDeleteCurrentAllowances, strings.ToLower(setting.value)) {
		return "", false
	}
	// A repository whose refs are not files keeps a stub HEAD file; git
	// alone reads which branch HEAD names there.
	if err := r.refFiles.requireFilesBackend(); err != nil {
		return localRemoteDeleteHeadUnreadReason, false
	}
	head, err := os.ReadFile(filepath.Join(r.repository.Dir, localRemoteHeadFileName))
	if err != nil {
		return fmt.Sprintf(localRemoteGateErrorReasonFormat, err), false
	}
	target, isSymbolic := strings.CutPrefix(strings.TrimSpace(string(head)), localRemoteSymbolicRefPrefix)
	if isSymbolic && slices.Contains(refs, strings.TrimSpace(target)) {
		return localRemoteDeleteCurrentReason, false
	}
	return "", false
}

// findWriteSetting names the first write setting the repository states other
// than as false, in a fixed order so the reason is the same at every call.
func findWriteSetting(values settingValues) string {
	for _, name := range localRemoteWriteSettings {
		if _, isSet := values[name]; isSet && !values.isFalse(name) {
			return name
		}
	}
	for _, name := range sortedSettingNames(values) {
		isFamily := slices.ContainsFunc(localRemoteWriteSettingPrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
		if isFamily && !values.isFalse(name) {
			return name
		}
	}
	return ""
}

// isExecutableFile is a file git would run as a hook.
func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&localRemoteExecutableModeBits != 0
}

// findReceiveHook names a receive hook git would run in the repository: an
// executable file of that name in core.hooksPath, or in its hooks folder. A
// core.hooksPath only git can expand is a reason too.
func (r *localRepositoryRemote) findReceiveHook(values settingValues) string {
	folder := filepath.Join(r.repository.Dir, localRemoteHookFolderName)
	if setting, isSet := values[localRemoteHooksPathSetting]; isSet && setting.value != "" {
		resolved, isResolved := resolveHooksPath(setting.value, r.repository.Dir)
		if !isResolved {
			return fmt.Sprintf(localRemoteHooksPathReasonFormat, setting.value)
		}
		folder = resolved
	}
	for _, hook := range localRemoteReceiveHooks {
		if isExecutableFile(filepath.Join(folder, hook)) {
			return fmt.Sprintf(localRemoteHookReasonFormat, hook)
		}
	}
	return ""
}

// resolveHooksPath reads core.hooksPath as git does: `~/` is the home folder
// and a relative path is relative to where the hooks run, the git directory
// of a bare repository. Any other form git expands (`~user/`, `%(prefix)/`)
// is not resolved here.
func resolveHooksPath(path, gitDir string) (string, bool) {
	if rest, isHome := strings.CutPrefix(path, localRemoteHomePrefix); isHome {
		home, err := os.UserHomeDir()
		return filepath.Join(home, rest), err == nil
	}
	if strings.ContainsAny(path[:1], localRemoteHooksPathPrefixes) {
		return "", false
	}
	if filepath.IsAbs(path) {
		return path, true
	}
	return filepath.Join(gitDir, path), true
}

func (r *localRepositoryRemote) resolveVersion(ctx context.Context) string {
	r.versionMu.Lock()
	defer r.versionMu.Unlock()
	if r.version == "" {
		r.version = r.repository.GitVersion(ctx)
	}
	return r.version
}

func isRefTransactionGitVersion(version string) bool {
	var major, minor int
	read, _ := fmt.Sscanf(version, looseObjectStoreGitVersionFormat, &major, &minor)
	return read == localRemoteGitVersionNumbersCount &&
		(major > localRemoteGitMajorVersion || major == localRemoteGitMajorVersion && minor >= localRemoteTransactionMinimumMinorVersion)
}

// readExactRefs answers the object of each ref that exists, read by full name
// so that no ref is found by a shorter spelling of another: from the ref
// files, or from one for-each-ref when they cannot answer.
func (r *localRepositoryRemote) readExactRefs(ctx context.Context, refs []string) (map[string]string, error) {
	values, err := r.settings.resolve(ctx, r.repository)
	if err == nil {
		found, err := r.refFiles.readRefs(refs, values.isTrue(localRemoteIgnoreCaseSetting))
		if err == nil {
			return found, nil
		}
		r.logFilesLeft(err)
	}
	return readExactRefsWithGit(ctx, r.repository, refs)
}

// readExactRefsWithGit is one for-each-ref naming every ref.
func readExactRefsWithGit(ctx context.Context, git *LocalGitx, refs []string) (map[string]string, error) {
	reader := &exactRefReader{wanted: refs, found: make(map[string]string, len(refs))}
	_, err := git.runStream(ctx, gitStream{stdout: reader},
		append([]string{localRemoteListingCommandName, localRemoteRefReadFormat}, refs...)...)
	if err == nil && reader.err == nil && reader.pending.Len() != 0 {
		reader.err = errors.New(localRemoteRefLineErrorText)
	}
	if err != nil {
		return nil, err
	}
	return reader.found, reader.err
}

// exactRefReader keeps the lines of the wanted refs and drops the refs a
// for-each-ref pattern also lists below them, holding at most one line.
type exactRefReader struct {
	wanted  []string
	found   map[string]string
	pending bytes.Buffer
	err     error
}

func (e *exactRefReader) Write(p []byte) (int, error) {
	consumed := len(p)
	for len(p) > 0 && e.err == nil {
		end := bytes.IndexByte(p, localRemoteLineTerminator)
		if end < 0 {
			e.pending.Write(p)
			if e.pending.Len() > MaxTreeEntryBytes {
				e.err = fmt.Errorf(localRemoteEntryLimitErrorFormat, MaxTreeEntryBytes, ErrTransportLimit)
			}
			break
		}
		e.pending.Write(p[:end])
		oid, ref, isLine := strings.Cut(e.pending.String(), localRemoteListingFieldSeparator)
		e.pending.Reset()
		p = p[end+1:]
		if !isLine || !transportOID(oid) {
			e.err = errors.New(localRemoteRefLineErrorText)
			break
		}
		if slices.Contains(e.wanted, ref) {
			e.found[ref] = oid
		}
	}
	return consumed, e.err
}

// close ends the helper processes this remote keeps: its ref transaction
// session and its repository's shared object reader.
func (r *localRepositoryRemote) close() {
	r.session.close()
	r.fetchSession.close()
	r.repository.CloseObjectReader()
}
