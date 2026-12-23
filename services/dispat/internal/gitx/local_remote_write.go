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
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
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
	// whose `update-ref --stdin` has the start, prepare and commit verbs.
	localRemoteTransactionMinimumMinorVersion = 27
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
	localRemoteZeroDigit           = "0"

	localRemotePushOperationName   = "push"
	localRemoteDeleteOperationName = "delete"
	localRemoteMaintenanceCommand  = "maintenance"
	localRemoteMaintenanceRun      = "run"
	localRemoteMaintenanceAuto     = "--auto"
	localRemoteMaintenanceQuiet    = "--quiet"

	localRemoteHookReasonFormat      = "the repository has a %s hook"
	localRemoteWorktreeReason        = "the repository has linked worktrees"
	localRemoteShallowReason         = "the repository is shallow"
	localRemoteWindowsReason         = "writes on Windows are left to the transport"
	localRemoteVersionReasonFormat   = "git %q has no ref transaction verbs"
	localRemoteGateErrorReasonFormat = "the repository could not be checked: %v"
	localRemoteReadErrorReasonFormat = "the refs could not be read: %v"
	localRemoteCopyReasonFormat      = "%v"
	localRemoteDeleteLeaseReason     = "a delete expects a ref to be absent"
	localRemoteRefLineErrorText      = "gitx: malformed local ref line"
	localRemoteMaintenanceFailedText = "automatic maintenance of a local coordination remote failed"
	localRemoteDeleteUnsettledText   = "a leased delete in a local coordination remote did not settle"
)

// localRemoteReceiveHooks are the hooks receive-pack runs, any of which can
// refuse a push or act on it.
var localRemoteReceiveHooks = []string{
	"pre-receive", "update", "post-receive", "post-update", "proc-receive", "push-to-checkout",
}

// localRemoteWriteSettings are the settings with which receive-pack refuses
// or alters a push. A repository stating one, other than as false, is
// written by the transport.
var localRemoteWriteSettings = []string{
	"receive.advertiseatomic",
	"receive.denydeletes",
	"receive.denydeletecurrent",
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
	result := r.writeUpdates(ctx, updates)
	switch result.verdict {
	case localRemotePushHandedOver:
		return r.transport.pushAtomic(ctx, updates)
	case localRemotePushApplied:
		return nil
	case localRemotePushStale:
		return fmt.Errorf("gitx: atomic push on %s: %w", RedactURL(r.remote), ErrLeaseRejected)
	case localRemotePushRefused:
		return fmt.Errorf("gitx: atomic push on %s: %w: %w", RedactURL(r.remote), ErrRemoteRefused, result.reason)
	}
	return fmt.Errorf("%w: %w", ErrPushUnknown, transportError(result.reason, r.remote, "atomically pushing %d refs", len(updates)))
}

func (r *localRepositoryRemote) pushLeased(ctx context.Context, update leasedRefUpdate) error {
	result := r.writeUpdates(ctx, []leasedRefUpdate{update})
	switch result.verdict {
	case localRemotePushHandedOver:
		return r.transport.pushLeased(ctx, update)
	case localRemotePushApplied:
		return nil
	case localRemotePushStale:
		return fmt.Errorf("gitx: %s on %s: %w", update.ref, RedactURL(r.remote), ErrLeaseRejected)
	case localRemotePushRefused:
		return fmt.Errorf("gitx: %s on %s was refused (%w): %w", update.ref, RedactURL(r.remote), result.reason, ErrRemoteRefused)
	}
	return fmt.Errorf("%w: %w", ErrPushUnknown, transportError(result.reason, r.remote, "pushing %s", update.ref))
}

// writeUpdates moves every ref to its new object under its lease, or none.
func (r *localRepositoryRemote) writeUpdates(ctx context.Context, updates []leasedRefUpdate) localRemotePushResult {
	if reason, isOperator := r.findWriteRefusal(ctx); reason != "" {
		r.handOver(localRemotePushOperationName, reason, isOperator)
		return localRemotePushResult{verdict: localRemotePushHandedOver}
	}
	started := time.Now()
	refs := make([]string, 0, len(updates))
	for _, update := range updates {
		refs = append(refs, update.ref)
	}
	current, err := r.readExactRefs(ctx, refs)
	if err != nil {
		r.handOver(localRemotePushOperationName, fmt.Sprintf(localRemoteReadErrorReasonFormat, err), false)
		return localRemotePushResult{verdict: localRemotePushHandedOver}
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
		case at != update.expectedOld:
			return localRemotePushResult{verdict: localRemotePushStale}
		default:
			commands = append(commands, fmt.Sprintf(localRemoteUpdateCommandFormat, update.ref, update.oid,
				formatExpectedOld(update.expectedOld, update.oid)))
			tips = append(tips, update.oid)
		}
	}
	if len(tips) == 0 {
		r.traceOperation(started, append([]string{localRemotePushOperationName}, refs...)...)
		return localRemotePushResult{verdict: localRemotePushApplied}
	}
	copier := localObjectCopy{source: r.transport.git, destination: r.repository}
	if err := copier.copyClosures(ctx, tips); err != nil {
		switch {
		case errors.Is(err, errLocalCopyDeclined):
			r.handOver(localRemotePushOperationName, fmt.Sprintf(localRemoteCopyReasonFormat, err), false)
			return localRemotePushResult{verdict: localRemotePushHandedOver}
		case errors.Is(err, errLocalCopyCorrupt):
			return localRemotePushResult{verdict: localRemotePushRefused, reason: err}
		}
		return localRemotePushResult{verdict: localRemotePushUnknown, reason: err}
	}
	result := r.session.apply(ctx, commands)
	defer r.traceOperation(started, append([]string{localRemotePushOperationName}, refs...)...)
	switch result.outcome {
	case refTransactionCommitted:
		return localRemotePushResult{verdict: localRemotePushApplied}
	case refTransactionUnknown:
		return localRemotePushResult{verdict: localRemotePushUnknown, reason: result.reason}
	}
	return r.settleUnprepared(ctx, expected, result.reason)
}

// settleUnprepared tells a lost lease from a refusal once a transaction moved
// nothing, by one exact read: a ref no longer where the transaction expected
// it lost its lease.
func (r *localRepositoryRemote) settleUnprepared(ctx context.Context, expected map[string]string, reason error) localRemotePushResult {
	if ctx.Err() != nil {
		return localRemotePushResult{verdict: localRemotePushUnknown, reason: reason}
	}
	refs := make([]string, 0, len(expected))
	for ref := range expected {
		refs = append(refs, ref)
	}
	current, err := r.readExactRefs(ctx, refs)
	if err != nil {
		return localRemotePushResult{verdict: localRemotePushUnknown, reason: errors.Join(reason, err)}
	}
	for ref, at := range expected {
		if current[ref] != at {
			return localRemotePushResult{verdict: localRemotePushStale}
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
	if reason, isOperator := r.findWriteRefusal(ctx); reason != "" {
		r.handOver(localRemoteDeleteOperationName, reason, isOperator)
		return r.transport.deleteLeased(ctx, leases, refs)
	}
	started := time.Now()
	current, err := r.readExactRefs(ctx, refs)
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
	isDeleted := false
	for attempt := 0; attempt < localRemoteDeleteAttemptsCount && len(pending) > 0; attempt++ {
		commands := make([]string, 0, len(pending))
		for _, i := range pending {
			commands = append(commands, fmt.Sprintf(localRemoteDeleteCommandFormat, refs[i], leases[i].ExpectedOld))
		}
		result := r.session.apply(ctx, commands)
		if result.outcome == refTransactionCommitted {
			markBranchResults(results, pending, BranchDeleted)
			pending, isDeleted = nil, true
			break
		}
		if result.outcome == refTransactionUnknown || ctx.Err() != nil {
			r.log.Debug().Err(result.reason).Str(localRemoteRemoteField, RedactEndpoint(r.remote)).Msg(localRemoteDeleteUnsettledText)
			markBranchResults(results, pending, BranchUnknown)
			pending = nil
			break
		}
		remaining, err := r.setAsideMovedDeletes(ctx, leases, refs, pending, results)
		if err != nil || len(remaining) == len(pending) {
			r.log.Debug().Err(errors.Join(result.reason, err)).Str(localRemoteRemoteField, RedactEndpoint(r.remote)).
				Msg(localRemoteDeleteUnsettledText)
			markBranchResults(results, remaining, BranchRefused)
			pending = nil
			break
		}
		pending = remaining
	}
	markBranchResults(results, pending, BranchUnknown)
	outcomes := make([]BranchOutcome, 0, len(leases))
	for i, lease := range leases {
		outcomes = append(outcomes, BranchOutcome{Branch: lease.Branch, Result: results[i]})
	}
	r.traceOperation(started, append([]string{localRemoteDeleteOperationName}, refs...)...)
	if isDeleted {
		r.runOwedMaintenance(ctx)
	}
	return outcomes, nil
}

// setAsideMovedDeletes marks stale the pending refs that are no longer at
// their lease, and answers the rest. A read that fails answers every pending
// ref, so nothing is marked on a guess.
func (r *localRepositoryRemote) setAsideMovedDeletes(ctx context.Context, leases []BranchLease, refs []string,
	pending []int, results []BranchResult) ([]int, error) {
	pendingRefs := make([]string, 0, len(pending))
	for _, i := range pending {
		pendingRefs = append(pendingRefs, refs[i])
	}
	current, err := r.readExactRefs(ctx, pendingRefs)
	if err != nil {
		return pending, err
	}
	remaining := make([]int, 0, len(pending))
	for _, i := range pending {
		if current[refs[i]] != leases[i].ExpectedOld {
			results[i] = BranchStale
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
// write and the next hand-off.
func (r *localRepositoryRemote) runOwedMaintenance(ctx context.Context) {
	values, err := r.settings.resolve(ctx, r.repository)
	if err != nil {
		return
	}
	if value, isSet := values[localRemoteAutoGCSetting]; isSet && slices.Contains(localRemoteFalseValues, strings.ToLower(value)) {
		return
	}
	if !automaticMaintenance.isDue(r.repository.Dir) {
		return
	}
	if _, err := r.repository.run(ctx, localRemoteMaintenanceCommand, localRemoteMaintenanceRun,
		localRemoteMaintenanceAuto, localRemoteMaintenanceQuiet); err != nil {
		r.log.Warn().Err(err).Str(localRemoteRemoteField, RedactEndpoint(r.remote)).Msg(localRemoteMaintenanceFailedText)
	}
}

// findWriteRefusal names what makes the transport's write differ from this
// file's, and whether an operator stated it: a hook, a setting, a linked
// worktree, a shallow repository, a git without transaction verbs. It
// answers the empty string when there is nothing.
func (r *localRepositoryRemote) findWriteRefusal(ctx context.Context) (string, bool) {
	if runtime.GOOS == localRemoteWindowsPlatformName {
		return localRemoteWindowsReason, false
	}
	values, err := r.settings.resolve(ctx, r.repository)
	if err != nil {
		return fmt.Sprintf(localRemoteGateErrorReasonFormat, err), false
	}
	if setting := findWriteSetting(values); setting != "" {
		return fmt.Sprintf(localRemoteSettingReasonFormat, setting), true
	}
	if hook := r.findReceiveHook(values); hook != "" {
		return fmt.Sprintf(localRemoteHookReasonFormat, hook), true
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

func findWriteSetting(values map[string]string) string {
	for name, value := range values {
		isWriteSetting := slices.Contains(localRemoteWriteSettings, name) ||
			slices.ContainsFunc(localRemoteWriteSettingPrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
		if isWriteSetting && !slices.Contains(localRemoteFalseValues, strings.ToLower(value)) {
			return name
		}
	}
	return ""
}

// findReceiveHook names a receive hook git would run in the repository: an
// executable file of that name in core.hooksPath, or in its hooks folder.
func (r *localRepositoryRemote) findReceiveHook(values map[string]string) string {
	folder := filepath.Join(r.repository.Dir, localRemoteHookFolderName)
	if path, isSet := values[localRemoteHooksPathSetting]; isSet && path != "" {
		folder = resolveHooksPath(path, r.repository.Dir)
	}
	for _, hook := range localRemoteReceiveHooks {
		info, err := os.Stat(filepath.Join(folder, hook))
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&localRemoteExecutableModeBits != 0 {
			return hook
		}
	}
	return ""
}

// resolveHooksPath reads core.hooksPath as git does: `~/` is the home folder
// and a relative path is relative to where the hooks run, the git directory
// of a bare repository.
func resolveHooksPath(path, gitDir string) string {
	if rest, isHome := strings.CutPrefix(path, localRemoteHomePrefix); isHome {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(gitDir, path)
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
// so that no ref is found by a shorter spelling of another.
func (r *localRepositoryRemote) readExactRefs(ctx context.Context, refs []string) (map[string]string, error) {
	reader := &exactRefReader{wanted: refs, found: make(map[string]string, len(refs))}
	_, err := r.repository.runStream(ctx, gitStream{stdout: reader},
		append([]string{"for-each-ref", localRemoteRefReadFormat}, refs...)...)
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
		end := bytes.IndexByte(p, '\n')
		if end < 0 {
			e.pending.Write(p)
			if e.pending.Len() > MaxTreeEntryBytes {
				e.err = fmt.Errorf("gitx: a local ref entry exceeds %d bytes: %w", MaxTreeEntryBytes, ErrTransportLimit)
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
	r.repository.CloseObjectReader()
}
