// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// The Git operations a distributed run coordinates through (CCME §28.4).
//
// Everything here is compare and swap. A coordination branch moves by one
// push carrying a lease over the value the pusher believed the ref held, so
// the remote decides who won and no reader has to trust a check it made a
// moment earlier. PushBranchAt is deliberately not used for any of it: it asks
// ls-remote whether a name is free and then pushes, which is two operations
// with a race between them, and the whole point of a mailbox is that two
// parties write to it.
//
// A rejection is told from a failure by machine-readable output rather than
// by git's wording. `git push --porcelain` prints one status line per ref with
// a flag in the first column (`!` not updated, `*` new, `=` already there, a
// space for a fast-forward, `-` for a delete) and the bracketed summary after
// it, and it prints them even when it exits non-zero. Three answers follow from
// that line and from its absence, and a coordination protocol needs all three
// apart: `[rejected]` is a lease this push lost, so the ref never took the
// update; `[remote rejected]` is a server rule or hook refusing it, so the ref
// never took it either; and `[remote failure]`, any other refusal, or no line
// at all is an update that may or may not have landed, which only a read of
// the remote can settle.
//
// Three rules hold throughout. Every remote argument follows `--`, so a
// mailbox address can never be read as an option. Every remote that reaches a
// message goes through RedactURL. And every invocation goes through this
// package's own runner, so the trace line, the redaction and the cancellation
// of a transport call are the ones every other git call in dispat gets.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yohimik/dispat/services/dispat/internal/script"
)

// Transportx is the mailbox surface of a Git remote: create a branch nobody
// else holds, advance one this node still owns, read what is there, bring the
// objects home and close the branch again.
//
// It is declared here, beside its only implementation, for the same reason
// CommitProbex and UnionHistoryx are: this package owns what a Git remote can
// be asked, and the coordinator and the worker that consume it in later gates
// are two callers of one capability rather than two opinions about it.
//
// The local implementation is asserted to satisfy it here rather than where
// it is consumed, so that a method that drifts is a compilation failure in
// the file that owns both halves.
type Transportx interface {
	PushCreate(ctx context.Context, remote, oid, branch string) error
	PushAdvance(ctx context.Context, remote, oid, branch, expectedOld string) error
	DeleteRemoteBranchesLease(ctx context.Context, remote string, leases []BranchLease) ([]BranchOutcome, error)
	ListRemoteHeads(ctx context.Context, remote, pattern string) ([]RemoteHead, error)
	FetchRefs(ctx context.Context, remote string, branches []string) error
	DeleteLocalTransportRefs(ctx context.Context, branches []string) error
	ResolveFetchedCommit(ctx context.Context, localRef, wantOID string, maxDepth int) error
	RemoteTagObject(ctx context.Context, remote, tag string) (string, error)
}

var _ Transportx = (*LocalGitx)(nil)

// ErrLeaseRejected is the remote refusing a compare-and-swap push: the ref was
// not what the pusher leased it against, because somebody else created it,
// moved it, or removed it. Git reports it as `[rejected]`, and the ref never
// took the update.
//
// It is a sentinel rather than a message because it is the answer a
// coordination protocol acts on: the caller re-reads the branch and follows
// the state machine from wherever it now is.
var ErrLeaseRejected = errors.New("gitx: the remote rejected a leased ref update")

// ErrRemoteRefused is the remote declining an update for a reason of its own:
// a hook, a protected-branch rule or a size limit, reported by git as
// `[remote rejected] (reason)`. The ref never took the update. The reason is
// carried in the error, redacted, because it is the one thing an operator can
// act on: a token without push rights and a hook that refuses large pushes
// look identical from anywhere else.
var ErrRemoteRefused = errors.New("gitx: the remote refused a ref update")

// ErrPushUnknown is a push whose outcome this process cannot state: git said
// `[remote failure]`, reported a refusal it does not name, or never reported
// the ref at all because the connection, the credential helper or the process
// ended first. The update may have landed. A caller that has to know reads the
// remote; a caller that treated this as a refusal would forget a message the
// other party may already be acting on.
var ErrPushUnknown = errors.New("gitx: the outcome of a ref update is unknown")

// ErrTransportLimit is a documented ceiling refusing what it bounds: too many
// remote refs, too many refs in one batch, or an object larger than the caller
// is willing to read. A mailbox is written to by other machines, so every read
// of it has a bound that is stated rather than discovered as a full disk.
var ErrTransportLimit = errors.New("gitx: a transport limit was exceeded")

// ErrCommitNotOnRef is a fetched commit that is not the one the caller was
// promised: absent from the object store, or present but not on the fetched
// ref's first-parent chain. A mailbox branch is an append-only first-parent
// chain by construction, so a commit reachable only some other way is one
// nobody in the protocol wrote there.
var ErrCommitNotOnRef = errors.New("gitx: the commit is not on the fetched ref")

// TransportRefPrefix is the private local namespace fetched coordination
// branches land in. It is neither refs/heads/ nor refs/tags/, so a fetched
// mailbox branch can never be mistaken for a branch of this checkout, can
// never be read back as a release tag, and is never pushed anywhere by the
// ordinary release paths.
const TransportRefPrefix = "refs/dispat-transport/"

// bareStoreRefFormatVariable makes git init create a store whose refs are
// loose and packed files; it outranks init.defaultRefFormat.
const bareStoreRefFormatVariable = "GIT_DEFAULT_REF_FORMAT=files"

// bareStoreHeadFileName is the file every repository has, whatever its ref
// format; a store folder without it is not a repository yet.
const bareStoreHeadFileName = "HEAD"

// The ceilings ErrTransportLimit reports. They bound what a hostile or broken
// mailbox can make this process allocate, and they are constants rather than
// settings because they bound dispat's own memory rather than a user's
// policy: the configurable ceilings are the ones on build outputs.
const (
	// MaxRemoteHeads is the largest number of refs one ls-remote answer may
	// carry. A run's own mailbox holds a handful of branches per node.
	MaxRemoteHeads = 10000
	// MaxTransportBatch is the largest number of refs one fetch or one
	// batched delete may name, which keeps a command line bounded whatever
	// the mailbox holds. Callers batch.
	MaxTransportBatch = 32
	// MaxTreeEntryBytes bounds one entry of a streamed tree listing, so a
	// reply with no separator in it cannot be accumulated without end.
	MaxTreeEntryBytes = 1 << 16
	// MaxObjectHeaderBytes bounds the batch protocol's object id, type and size.
	MaxObjectHeaderBytes = 1024
)

// The identity every transport object is written under. A worker's cache
// clone is bare and has no user.name of its own, and a transport commit is
// dispat's own plumbing rather than anybody's work, so the identity is fixed
// here and passed in the child environment rather than read from a
// configuration that may not exist.
const (
	TransportIdentityName  = "dispat transport"
	TransportIdentityEmail = "transport@dispat.invalid"
)

// transportMessagePrefix begins every transport commit message. The text is
// inert on purpose: it carries no ":" and no separator line, so it cannot
// parse as a CCME unit and a coordination commit can never contribute a bump
// to anything that reads the history it sits in.
const transportMessagePrefix = "dispat transport "

// BranchLease is one ref of a batched delete with the value its owner
// believes it holds. Deleting without the lease would remove a branch another
// party recreated between the read and the delete.
type BranchLease struct {
	Branch      string
	ExpectedOld string
}

// CreateRef is one initially absent coordination ref in an atomic batch.
type CreateRef struct {
	Branch string
	OID    string
}

// BranchAdvance is one exact compare-and-swap update in an atomic batch.
type BranchAdvance struct {
	Branch      string
	OID         string
	ExpectedOld string
}

// BranchResult is what one ref of a batched delete ended as, in the three
// answers a push can give plus the success.
type BranchResult int

const (
	// BranchDeleted is a ref the remote removed.
	BranchDeleted BranchResult = iota + 1
	// BranchStale is a ref whose lease the remote refused: it held another
	// value, or none at all. Git answers a lease over a ref that is already
	// gone this way too, so a caller that has to know whether the ref still
	// exists reads the remote.
	BranchStale
	// BranchRefused is a ref a server rule or hook would not let this push
	// remove. It is still there.
	BranchRefused
	// BranchUnknown is a ref the push never reported on, or reported a
	// failure it does not name for: it may or may not be gone.
	BranchUnknown
)

// BranchOutcome is what one ref of a batched delete ended as.
type BranchOutcome struct {
	Branch string
	Result BranchResult
}

// RemoteHead is one branch a remote advertises.
type RemoteHead struct {
	// Name is the branch name with refs/heads/ taken off, which is the form
	// a coordination branch is routed by.
	Name string
	OID  string
}

// PushCreate puts oid on the remote under branch only while that branch does
// not exist: the lease is written with an empty expected value, which is git's
// spelling of "the ref must not be there".
//
// It is the create half of the protocol, and it is one operation rather than a
// read and a write, so two orchestrators offering the same name at the same
// instant produce exactly one winner. A ref that already carries this exact
// object is this caller's own earlier push whose response was lost, and it
// answers success, for the same reason the release lock reads its own attempt
// id back off the remote rather than concluding it lost.
func (c *LocalGitx) PushCreate(ctx context.Context, remote, oid, branch string) error {
	return c.pushLeased(ctx, remote, oid, branch, "")
}

// PushAdvance moves branch from expectedOld to oid, and is refused when the
// branch is anywhere else. It is how every later transition of a coordination
// branch is written: each party pushes the state it read plus its own step,
// and a lost race is an ErrLeaseRejected the caller resolves by re-reading.
func (c *LocalGitx) PushAdvance(ctx context.Context, remote, oid, branch, expectedOld string) error {
	return c.pushLeased(ctx, remote, oid, branch, expectedOld)
}

// PushCreateAtomic installs a bounded set of reservations together. An
// already occupied ref prevents every other ref in this transaction from
// being created. A lost response is reported as unknown for the caller to
// settle by reading every exact remote object id.
func (c *LocalGitx) PushCreateAtomic(ctx context.Context, remote string, refs []CreateRef) error {
	updates := make([]BranchAdvance, len(refs))
	for i, ref := range refs {
		updates[i] = BranchAdvance{Branch: ref.Branch, OID: ref.OID}
	}
	return c.PushAtomicAdvances(ctx, remote, updates)
}

// PushAtomicAdvances moves all named refs under their individual exact leases
// or moves none. In particular the task reservation and its node-slot notice
// become visible in one transaction. This method never guesses after a lost
// response: the caller must compare the remote refs with the proposed OIDs.
func (c *LocalGitx) PushAtomicAdvances(ctx context.Context, remote string, refs []BranchAdvance) error {
	if len(refs) == 0 {
		return nil
	}
	if len(refs) > MaxTransportBatch {
		return fmt.Errorf("gitx: %d refs in one atomic push, at most %d: %w", len(refs), MaxTransportBatch, ErrTransportLimit)
	}
	updates := make([]leasedRefUpdate, 0, len(refs))
	seen := make(map[string]bool, len(refs))
	for _, update := range refs {
		ref, err := transportBranchRef(update.Branch)
		if err != nil {
			return err
		}
		if seen[ref] {
			return fmt.Errorf("gitx: duplicate atomic push ref %s", ref)
		}
		seen[ref] = true
		if !transportOID(update.OID) || (update.ExpectedOld != "" && !transportOID(update.ExpectedOld)) {
			return fmt.Errorf("gitx: invalid object id for %s", ref)
		}
		updates = append(updates, leasedRefUpdate{ref: ref, oid: update.OID, expectedOld: update.ExpectedOld})
	}
	return c.resolveRemote(ctx, remote).pushAtomic(ctx, updates)
}

// leasedRefUpdate is one validated ref of a push: the full ref, the object
// it is to hold, and the object it is leased on, empty for a ref that must
// not exist.
type leasedRefUpdate struct {
	ref         string
	oid         string
	expectedOld string
}

// pushAtomicOverTransport is PushAtomicAdvances through one `git push --atomic`.
func (c *LocalGitx) pushAtomicOverTransport(ctx context.Context, remote string, updates []leasedRefUpdate) error {
	args := []string{"push", "--atomic", "--porcelain", "--no-follow-tags"}
	refspecs := make([]string, 0, len(updates))
	refNames := make([]string, 0, len(updates))
	for _, update := range updates {
		args = append(args, "--force-with-lease="+update.ref+":"+update.expectedOld)
		refspecs = append(refspecs, update.oid+":"+update.ref)
		refNames = append(refNames, update.ref)
	}
	args = append(args, "--", remote)
	out, runErr := c.runStream(ctx, gitStream{}, append(args, refspecs...)...)
	report := readPushReport(out)
	allApplied := runErr == nil
	stale, refused := false, false
	for _, ref := range refNames {
		status, found := report[ref]
		if !found {
			allApplied = false
			continue
		}
		switch status.resolve() {
		case pushApplied:
		case pushStale:
			allApplied, stale = false, true
		case pushRefused:
			allApplied, refused = false, true
		default:
			allApplied = false
		}
	}
	if allApplied {
		return nil
	}
	// Git's atomic rejection leaves all refs unchanged. Only an explicit
	// rejection is a definitive non-write; absent or other status is unknown.
	if stale {
		return fmt.Errorf("gitx: atomic push on %s: %w", RedactURL(remote), ErrLeaseRejected)
	}
	if refused {
		return fmt.Errorf("gitx: atomic push on %s: %w", RedactURL(remote), ErrRemoteRefused)
	}
	return fmt.Errorf("%w: %w", ErrPushUnknown, transportError(runErr, remote, "atomically pushing %d refs", len(updates)))
}

func transportOID(oid string) bool {
	if len(oid) != 40 && len(oid) != 64 {
		return false
	}
	for _, digit := range oid {
		if digit < '0' || digit > '9' && (digit < 'a' || digit > 'f') {
			return false
		}
	}
	return true
}

// CommitParents reads the ordered direct parents of an exact commit. It does
// not follow a ref or infer ancestry from an object merely present locally.
func (c *LocalGitx) CommitParents(ctx context.Context, oid string) ([]string, error) {
	if !transportOID(oid) {
		return nil, fmt.Errorf(invalidSnapshotCommitIDErrorText)
	}
	return c.rawCommitParents(ctx, oid)
}

// ImportTagAsBlobFrom copies one exact annotated tag object's raw bytes from
// a source repository into this store as a blob. The bootstrap tree can then
// carry that blob without a mutable tag ref; a receiving node recreates the
// tag object and checks its original OID before planning. Memory use is
// constant and the temporary file never exceeds maxBytes.
func (c *LocalGitx) ImportTagAsBlobFrom(ctx context.Context, sourceDir, tagOID string,
	maxBytes int64) (string, int64, error) {
	if sourceDir == objectClosureMissingSourcePath || !transportOID(tagOID) || maxBytes <= transportNoObjectBytesCount {
		return transportAbsentObjectText, transportNoObjectBytesCount, fmt.Errorf(invalidAnnotatedTagImportErrorText)
	}
	source := &LocalGitx{Dir: sourceDir, Log: c.Log}
	kind, err := source.runEnv(ctx, []string{transportDisableReplacementEnvironmentValue}, transportReadObjectCommandName, transportObjectTypeFlag, tagOID)
	if err != nil {
		return transportAbsentObjectText, transportNoObjectBytesCount, fmt.Errorf(pinnedTagUnavailableErrorFormat, tagOID, err)
	}
	if strings.TrimSpace(kind) != transportTagObjectTypeName {
		return transportAbsentObjectText, transportNoObjectBytesCount, fmt.Errorf(pinnedObjectNotTagErrorFormat, tagOID)
	}
	sizeText, err := source.runEnv(ctx, []string{transportDisableReplacementEnvironmentValue}, transportReadObjectCommandName, transportObjectSizeFlag, tagOID)
	if err != nil {
		return transportAbsentObjectText, transportNoObjectBytesCount, fmt.Errorf(pinnedTagSizeReadErrorFormat, tagOID, err)
	}
	size, err := strconv.ParseInt(strings.TrimSpace(sizeText), transportByteCountRadix, transportObjectSizeIntegerBits)
	if err != nil {
		return transportAbsentObjectText, transportNoObjectBytesCount, fmt.Errorf(invalidPinnedTagByteCountErrorFormat, tagOID, strings.TrimSpace(sizeText), err)
	}
	if size < transportNoObjectBytesCount || size > maxBytes {
		return transportAbsentObjectText, transportNoObjectBytesCount, fmt.Errorf(pinnedTagSizeLimitErrorFormat, ErrTransportLimit)
	}
	tmp, err := os.CreateTemp(transportSystemTemporaryDirectoryPath, transportPinnedTagFilePattern)
	if err != nil {
		return transportAbsentObjectText, transportNoObjectBytesCount, fmt.Errorf(pinnedTagStagingErrorFormat, err)
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	bounded := &blobWriter{to: tmp, remaining: size}
	if _, err := source.runStream(ctx, gitStream{stdout: bounded, env: []string{transportDisableReplacementEnvironmentValue}}, transportReadObjectCommandName, transportTagObjectTypeName, tagOID); err != nil {
		return transportAbsentObjectText, transportNoObjectBytesCount, fmt.Errorf(pinnedTagReadErrorFormat, err)
	}
	if bounded.remaining != transportNoObjectBytesCount {
		return transportAbsentObjectText, transportNoObjectBytesCount, fmt.Errorf(pinnedTagTruncatedErrorText)
	}
	if _, err := tmp.Seek(transportObjectStartOffsetBytes, io.SeekStart); err != nil {
		return transportAbsentObjectText, transportNoObjectBytesCount, fmt.Errorf(pinnedTagRewindErrorFormat, err)
	}
	plumbing := NewPlumbing(c)
	blobOID := plumbing.HashObject(ctx, tmp)
	if err := plumbing.Err(); err != nil {
		return transportAbsentObjectText, transportNoObjectBytesCount, err
	}
	return blobOID, size, nil
}

type TagBlobRestoreOptions struct {
	BlobOID   string
	TagOID    string
	PeeledOID string
	MaxBytes  int64
}

// RestoreTagFromBlob reconstructs one exact annotated tag from the bootstrap
// blob in this object store. The OID and peeled commit must both match the
// signed inventory before a private planner may install the tag ref.
func (c *LocalGitx) RestoreTagFromBlob(ctx context.Context, options TagBlobRestoreOptions) (int64, error) {
	blobOID, tagOID, peeledOID, maxBytes := options.BlobOID, options.TagOID, options.PeeledOID, options.MaxBytes
	if !transportOID(blobOID) || !transportOID(tagOID) || !transportOID(peeledOID) || maxBytes <= transportNoObjectBytesCount {
		return transportNoObjectBytesCount, fmt.Errorf(invalidPinnedTagRestoreErrorText)
	}
	tmp, err := os.CreateTemp(transportSystemTemporaryDirectoryPath, transportRestoredTagFilePattern)
	if err != nil {
		return transportNoObjectBytesCount, fmt.Errorf(restoredTagStagingErrorFormat, err)
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	plumbing := NewPlumbing(c)
	plumbing.ReadBlob(ctx, blobOID, tmp, maxBytes)
	if err := plumbing.Err(); err != nil {
		return transportNoObjectBytesCount, fmt.Errorf(restoredTagBlobReadErrorFormat, err)
	}
	info, err := tmp.Stat()
	if err != nil {
		return transportNoObjectBytesCount, fmt.Errorf(restoredTagMetadataUnavailableErrorFormat, err)
	}
	if info.Size() > maxBytes {
		return transportNoObjectBytesCount, fmt.Errorf(restoredTagSizeLimitErrorFormat, ErrTransportLimit)
	}
	if _, err := tmp.Seek(transportObjectStartOffsetBytes, io.SeekStart); err != nil {
		return transportNoObjectBytesCount, fmt.Errorf(restoredTagRewindErrorFormat, err)
	}
	actual, err := c.runStream(ctx, gitStream{stdin: tmp}, transportHashObjectCommandName, transportObjectTypeFlag, transportTagObjectTypeName, transportWriteObjectFlag, transportInputStreamFlag)
	if err != nil {
		return transportNoObjectBytesCount, fmt.Errorf(restoredTagWriteErrorFormat, err)
	}
	if strings.TrimSpace(actual) != tagOID {
		return transportNoObjectBytesCount, fmt.Errorf(restoredTagIdentityMismatchErrorText)
	}
	resolved, err := c.runEnv(ctx, []string{transportDisableReplacementEnvironmentValue}, transportResolveRevisionCommandName,
		transportVerifyRevisionFlag, transportEndOptionsFlag, tagOID+transportRawCommitPeelSuffix)
	if err != nil {
		return transportNoObjectBytesCount, fmt.Errorf(restoredTagTargetUnavailableErrorFormat, err)
	}
	if strings.TrimSpace(resolved) != peeledOID {
		return transportNoObjectBytesCount, fmt.Errorf(restoredTagTargetMismatchErrorText)
	}
	return info.Size(), nil
}

// FirstParentOIDs streams the exact new first-parent history once, oldest
// first. Callers retain an indexed event state after this one-time replay;
// this operation must not be repeated for each page of a peer's backlog.
func (c *LocalGitx) FirstParentOIDs(ctx context.Context, tip, after string) ([]string, error) {
	if !transportOID(tip) || !transportOID(after) {
		return nil, fmt.Errorf(invalidFirstParentReplayErrorText)
	}
	return c.rawFirstParentOIDs(ctx, tip, after)
}

func (c *LocalGitx) pushLeased(ctx context.Context, remote, oid, branch, expectedOld string) error {
	ref, err := transportBranchRef(branch)
	if err != nil {
		return err
	}
	return c.resolveRemote(ctx, remote).pushLeased(ctx, leasedRefUpdate{ref: ref, oid: oid, expectedOld: expectedOld})
}

// pushLeasedOverTransport is one leased ref update through `git push`.
func (c *LocalGitx) pushLeasedOverTransport(ctx context.Context, remote string, update leasedRefUpdate) error {
	ref := update.ref
	out, runErr := c.runStream(ctx, gitStream{}, "push", "--porcelain", "--no-follow-tags",
		"--force-with-lease="+ref+":"+update.expectedOld, "--", remote, update.oid+":"+ref)
	status, isReported := findPushStatus(out, ref)
	if !isReported {
		return fmt.Errorf("%w: %w", ErrPushUnknown, transportError(runErr, remote, "pushing %s", ref))
	}
	switch status.resolve() {
	case pushApplied:
		return nil
	case pushStale:
		return fmt.Errorf("gitx: %s on %s: %w", ref, RedactURL(remote), ErrLeaseRejected)
	case pushRefused:
		return fmt.Errorf("gitx: %s on %s was refused (%s): %w",
			ref, RedactURL(remote), status.formatReason(), ErrRemoteRefused)
	default:
		return fmt.Errorf("gitx: %s on %s ended as %s: %w",
			ref, RedactURL(remote), status.formatReason(), ErrPushUnknown)
	}
}

// DeleteRemoteBranchesLease closes several coordination branches in one push,
// each under its own lease, and reports what became of each.
//
// One push rather than one per ref: a run closes every branch of an endpoint
// at the end, and a fork per branch would make cleanup cost grow with the
// number of tasks. A stale lease fails its own ref and no other, which is the
// behaviour the batch exists for: the branches this run still owns are closed
// even when one of them was taken over. A push that ended before git reported
// on a ref, the connection lost for one, answers BranchUnknown for that ref
// rather than an error for the batch: the caller settles it by reading the
// remote, exactly as it settles a stale lease.
func (c *LocalGitx) DeleteRemoteBranchesLease(ctx context.Context, remote string, leases []BranchLease) ([]BranchOutcome, error) {
	if len(leases) == 0 {
		return nil, nil
	}
	if len(leases) > MaxTransportBatch {
		return nil, fmt.Errorf("gitx: %d refs in one delete, at most %d: %w",
			len(leases), MaxTransportBatch, ErrTransportLimit)
	}
	refs := make([]string, 0, len(leases))
	for _, lease := range leases {
		ref, err := transportBranchRef(lease.Branch)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	outcomes, err := c.resolveRemote(ctx, remote).deleteLeased(ctx, leases, refs)
	if err != nil {
		return nil, err
	}
	sort.Slice(outcomes, func(i, j int) bool { return outcomes[i].Branch < outcomes[j].Branch })
	return outcomes, nil
}

// deleteLeasedOverTransport is DeleteRemoteBranchesLease through one `git
// push` of delete refspecs; refs[i] is the full ref of leases[i].
func (c *LocalGitx) deleteLeasedOverTransport(ctx context.Context, remote string, leases []BranchLease,
	refs []string) []BranchOutcome {
	args := []string{"push", "--porcelain", "--no-follow-tags"}
	refspecs := make([]string, 0, len(leases))
	for i, lease := range leases {
		args = append(args, "--force-with-lease="+refs[i]+":"+lease.ExpectedOld)
		refspecs = append(refspecs, ":"+refs[i])
	}
	args = append(args, "--", remote)
	out, runErr := c.runStream(ctx, gitStream{}, append(args, refspecs...)...)
	outcomes := make([]BranchOutcome, 0, len(leases))
	report := readPushReport(out)
	for i, ref := range refs {
		status, isReported := report[ref]
		if !isReported {
			c.Log.Debug().Err(transportError(runErr, remote, "deleting %s", ref)).
				Msg("the remote reported nothing about a leased delete")
			outcomes = append(outcomes, BranchOutcome{Branch: leases[i].Branch, Result: BranchUnknown})
			continue
		}
		outcomes = append(outcomes, BranchOutcome{Branch: leases[i].Branch, Result: status.resolveDelete()})
	}
	return outcomes
}

// ListRemoteHeads is one poll of a mailbox: the branches the remote
// advertises under pattern, in name order so two polls of one unchanged
// mailbox read identically.
//
// The answer is bounded. A mailbox is a repository other machines write to,
// and a reply naming a million refs would otherwise be read into memory
// before anything had a chance to refuse it.
func (c *LocalGitx) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]RemoteHead, error) {
	return c.resolveRemote(ctx, remote).listHeads(ctx, pattern)
}

// listRemoteHeadsOverTransport is ListRemoteHeads through `git ls-remote`.
func (c *LocalGitx) listRemoteHeadsOverTransport(ctx context.Context, remote, pattern string) ([]RemoteHead, error) {
	scanner := &remoteHeadScanner{}
	_, err := c.runStream(ctx, gitStream{stdout: scanner}, "ls-remote", "--heads", "--", remote, pattern)
	return completeRemoteHeadListing(scanner, err, remote, "listing "+pattern)
}

// completeRemoteHeadListing is the end of one listing, whichever strategy
// read it: the scanner's own refusal first, then the reader's failure, then
// an entry cut off, and otherwise the heads in name order.
func completeRemoteHeadListing(scanner *remoteHeadScanner, err error, remote, operation string) ([]RemoteHead, error) {
	if scanner.err != nil {
		return nil, transportError(scanner.err, remote, "%s", operation)
	}
	if err != nil {
		return nil, transportError(err, remote, "%s", operation)
	}
	if scanner.pending.Len() != 0 {
		return nil, transportError(errors.New("the remote ref listing ended mid-entry"), remote, "%s", operation)
	}
	sort.Slice(scanner.heads, func(i, j int) bool { return scanner.heads[i].Name < scanner.heads[j].Name })
	return scanner.heads, nil
}

// ListRemoteHeadsExact reads at most one bounded batch of named coordination
// branches in a single ls-remote. Unlike a wildcard listing it scales with
// the active tasks a watcher owns, not with inert reservations on an endpoint.
// An absent branch contributes no head. A conflicting duplicate name is an
// ambiguous remote answer and is refused before any caller can use it.
func (c *LocalGitx) ListRemoteHeadsExact(ctx context.Context, remote string, branches []string) ([]RemoteHead, error) {
	if len(branches) == 0 {
		return nil, nil
	}
	if len(branches) > MaxTransportBatch {
		return nil, fmt.Errorf("gitx: %d refs in one exact listing, at most %d: %w",
			len(branches), MaxTransportBatch, ErrTransportLimit)
	}
	refs := make([]string, 0, len(branches))
	wanted := make(map[string]bool, len(branches))
	for _, branch := range branches {
		ref, err := transportBranchRef(branch)
		if err != nil {
			return nil, err
		}
		if wanted[branch] {
			return nil, fmt.Errorf("gitx: duplicate exact listing ref %s", ref)
		}
		wanted[branch] = true
		refs = append(refs, ref)
	}
	scanned, err := c.resolveRemote(ctx, remote).listHeadsExact(ctx, refs)
	if err != nil {
		return nil, err
	}
	return selectExactHeads(scanned, wanted, remote)
}

// listRemoteHeadsExactOverTransport is one `git ls-remote` naming every ref.
// What it answers is ls-remote's own listing, which can name more refs than
// were asked for: selectExactHeads keeps the asked ones.
func (c *LocalGitx) listRemoteHeadsExactOverTransport(ctx context.Context, remote string, refs []string) ([]RemoteHead, error) {
	args := append([]string{"ls-remote", "--heads", "--", remote}, refs...)
	scanner := &remoteHeadScanner{maxHeads: len(refs)}
	_, err := c.runStream(ctx, gitStream{stdout: scanner}, args...)
	return completeRemoteHeadListing(scanner, err, remote, fmt.Sprintf("listing %d exact refs", len(refs)))
}

// selectExactHeads keeps the heads that were asked for, once each, in name
// order, and refuses two different answers about one name.
func selectExactHeads(scanned []RemoteHead, wanted map[string]bool, remote string) ([]RemoteHead, error) {
	seen := make(map[string]string, len(wanted))
	heads := make([]RemoteHead, 0, len(wanted))
	for _, head := range scanned {
		if !wanted[head.Name] {
			continue
		}
		if oid, exists := seen[head.Name]; exists {
			if oid != head.OID {
				return nil, fmt.Errorf("gitx: conflicting exact remote answers for %s on %s", head.Name, RedactURL(remote))
			}
			continue
		}
		seen[head.Name] = head.OID
		heads = append(heads, head)
	}
	sort.Slice(heads, func(i, j int) bool { return heads[i].Name < heads[j].Name })
	return heads, nil
}

// FetchRefs brings coordination branches into this checkout's private
// transport namespace in one fetch.
//
// Nothing about the fetch touches anything else: no tags travel with it, and
// FETCH_HEAD is not written, because FETCH_HEAD is a moving name and every
// read in the protocol resolves an exact object id instead (see
// ResolveFetchedCommit).
func (c *LocalGitx) FetchRefs(ctx context.Context, remote string, branches []string) error {
	if len(branches) == 0 {
		return nil
	}
	if len(branches) > MaxTransportBatch {
		return fmt.Errorf("gitx: %d refs in one fetch, at most %d: %w",
			len(branches), MaxTransportBatch, ErrTransportLimit)
	}
	refs := make([]string, 0, len(branches))
	for _, branch := range branches {
		ref, err := transportBranchRef(branch)
		if err != nil {
			return err
		}
		refs = append(refs, ref)
	}
	return c.resolveRemote(ctx, remote).fetchRefs(ctx, branches, refs)
}

// fetchRefsOverTransport is FetchRefs through one `git fetch`; refs[i] is the
// full ref of branches[i].
func (c *LocalGitx) fetchRefsOverTransport(ctx context.Context, remote string, branches, refs []string) error {
	args := []string{"fetch", "--no-tags", "--no-write-fetch-head", "--", remote}
	for i, branch := range branches {
		args = append(args, "+"+refs[i]+":"+TransportRefPrefix+branch)
	}
	// A node's own cache runs the fetch once more when git failed over loose
	// files of the cache that do not hold their objects, once the files are
	// gone, and then makes sure each removed object came back (see
	// fetchCacheAgain). The first run is the fetch any repository runs.
	started := time.Now()
	_, err := c.run(ctx, args...)
	if err == nil {
		return nil
	}
	if isEndedFetch(ctx, err) {
		c.removeEndedFetchLocks(ctx, branches, started)
		return transportError(err, remote, "fetching %d refs", len(branches))
	}
	removed := c.removeCorruptLooseObjects(ctx, err)
	if len(removed) == 0 {
		return transportError(err, remote, "fetching %d refs", len(branches))
	}
	return c.fetchCacheAgain(ctx, cacheFetchAgain{remote: remote, branches: branches, args: args,
		env: c.formatCacheFetchEnvironment(), removed: removed})
}

// cacheFetchAgain is the one fetch a node's cache runs again after it
// removed loose files a failed fetch named.
type cacheFetchAgain struct {
	remote   string
	branches []string
	args     []string
	env      []string
	removed  []cacheRemovedObject
}

// fetchCacheAgain runs a cache's failed fetch once more, with --refetch
// where git has it, so that an object below a commit the cache already
// holds is sent again too, and with the cache's fetch configuration, so that
// git reads every object it sends that the cache holds. It never runs a third: files the second fetch
// names are removed for the next one. An object it removed that is still
// not readable after the fetch is the error, naming the cache, the object
// and the file.
func (c *LocalGitx) fetchCacheAgain(ctx context.Context, again cacheFetchAgain) error {
	args := again.args
	if isRefetchVersion(c.GitVersion(ctx)) {
		args = append([]string{args[0], cacheRefetchFlag}, args[1:]...)
	}
	started := time.Now()
	_, err := c.runEnv(ctx, again.env, args...)
	if err != nil {
		if isEndedFetch(ctx, err) {
			c.removeEndedFetchLocks(ctx, again.branches, started)
		} else {
			c.removeCorruptLooseObjects(ctx, err)
		}
		return transportError(err, again.remote, "fetching %d refs", len(again.branches))
	}
	if err := c.requireObjectsReadable(ctx, again.removed); err != nil {
		return transportError(err, again.remote, "fetching %d refs", len(again.branches))
	}
	return nil
}

// DeleteLocalTransportRefs removes fetched coordination branches from this
// checkout in one update-ref batch. Deleting a ref that is not there succeeds,
// so cleanup converges however far a previous run got.
func (c *LocalGitx) DeleteLocalTransportRefs(ctx context.Context, branches []string) error {
	if len(branches) == 0 {
		return nil
	}
	var commands bytes.Buffer
	for _, branch := range branches {
		ref := TransportRefPrefix + branch
		if err := validRefName(ref); err != nil {
			return fmt.Errorf("gitx: coordination branch %q: %w", branch, err)
		}
		commands.WriteString("delete " + ref + "\n")
	}
	_, err := c.runStream(ctx, gitStream{stdin: &commands}, "update-ref", "--stdin")
	if err != nil {
		return fmt.Errorf("gitx: removing %d fetched transport refs: %w", len(branches), err)
	}
	return nil
}

// ClearTransportRefs removes every fetched coordination branch from this
// handle's bare object store, in one listing and one update-ref batch, and
// answers how many it removed.
//
// It is how a serving node starts: the refs an earlier process fetched are
// remembered by no one once that process is gone, and each keeps a task's
// inputs or an output set reachable for as long as it exists. It is refused
// anywhere but in a bare repository, because the one other kind of store a
// transport ref lives in is the checkout being released, where another dispat
// process may still be reading its own.
func (c *LocalGitx) ClearTransportRefs(ctx context.Context) (int, error) {
	if err := c.requireBareStore(ctx, "clearing the fetched transport refs"); err != nil {
		return 0, err
	}
	out, err := c.run(ctx, "for-each-ref", "--format=%(refname)", TransportRefPrefix)
	if err != nil {
		return 0, fmt.Errorf("gitx: listing the fetched transport refs of %s: %w", c.Dir, err)
	}
	var commands bytes.Buffer
	cleared := 0
	for line := range strings.Lines(out) {
		ref := strings.TrimSpace(line)
		if ref == "" {
			continue
		}
		commands.WriteString("delete " + ref + "\n")
		cleared++
	}
	if cleared == 0 {
		return 0, nil
	}
	if _, err := c.runStream(ctx, gitStream{stdin: &commands}, "update-ref", "--stdin"); err != nil {
		return 0, fmt.Errorf("gitx: removing %d fetched transport refs of %s: %w", cleared, c.Dir, err)
	}
	return cleared, nil
}

// requireBareStore refuses an operation meant for a serving node's own cache
// when this handle's folder is anything else. git resolves a folder that is
// not a repository to the repository around it, so a cache folder that was
// never initialized inside a checkout would otherwise be that checkout.
func (c *LocalGitx) requireBareStore(ctx context.Context, operation string) error {
	out, err := c.run(ctx, "rev-parse", "--is-bare-repository")
	if err != nil {
		return fmt.Errorf("gitx: %s: %s is not a repository: %w", operation, c.Dir, err)
	}
	if strings.TrimSpace(out) != "true" {
		return fmt.Errorf("gitx: %s: %s is not a bare object store", operation, c.Dir)
	}
	return nil
}

// ResolveFetchedCommit proves that wantOID is a commit this checkout holds and
// that it sits on localRef's first-parent chain within maxDepth steps of its
// tip. It returns nothing but an error: callers read from wantOID afterwards,
// never from the ref, so what they read cannot move under them.
//
// Both halves matter. The object check refuses a reference to something that
// was never fetched; the chain check refuses an object that exists locally for
// some unrelated reason, which on a shared checkout is every object of every
// other branch. A depth below one admits nothing at all, not even the tip.
func (c *LocalGitx) ResolveFetchedCommit(ctx context.Context, localRef, wantOID string, maxDepth int) error {
	_, err := c.rawFetchedCommit(ctx, localRef, wantOID, maxDepth)
	return err
}

// ResolveFetchedCommitTip is ResolveFetchedCommit that also answers the tip
// of localRef it walked from, so a caller that has just fetched the ref
// learns where the remote had it without asking the remote again.
func (c *LocalGitx) ResolveFetchedCommitTip(ctx context.Context, localRef, wantOID string, maxDepth int) (string, error) {
	return c.rawFetchedCommit(ctx, localRef, wantOID, maxDepth)
}

// InitBareStore makes this handle's folder a bare repository, leaves one that
// is already there as it is, and turns git's automatic maintenance off in it.
//
// It is what a serving node opens its object cache with. The cache holds
// nothing but fetched coordination objects, so it is dispensable by design: a
// node whose cache was deleted, or never existed, creates it again and pays
// one full fetch, which is why this is safe to call on every recovery rather
// than only once. git init is idempotent, so no caller has to ask first
// whether the folder is already a repository.
//
// Automatic maintenance is off because every fetch would otherwise start it,
// in the foreground (see newCommand), and a poll would stall on a repack at
// whatever moment the cache crossed git's threshold. The node compacts the
// cache itself, with CollectGarbage, when it has nothing else to do.
//
// A new store keeps its refs as files whatever format the operator's git
// would choose: the ref locks an ended git leaves are found and removed only
// in that format (see RemoveAbandonedRefLocks). A git too old to know the
// variable knows no other format. A store already there is reopened without
// the variable and keeps its format: a git from 2.45 until re-init learned to
// keep the existing format resets a reftable store's repository version when
// it is given one, which leaves a store no git opens again.
func (c *LocalGitx) InitBareStore(ctx context.Context) error {
	var env []string
	if _, err := os.Lstat(filepath.Join(c.Dir, bareStoreHeadFileName)); errors.Is(err, fs.ErrNotExist) {
		env = append(env, bareStoreRefFormatVariable)
	}
	if _, err := c.runEnv(ctx, env, "init", "--bare", "--quiet"); err != nil {
		return fmt.Errorf("gitx: opening the bare object store at %s: %w", c.Dir, err)
	}
	for _, setting := range [][2]string{{"gc.auto", "0"}, {"maintenance.auto", "false"}} {
		if _, err := c.run(ctx, "config", setting[0], setting[1]); err != nil {
			return fmt.Errorf("gitx: setting %s in the bare object store at %s: %w", setting[0], c.Dir, err)
		}
	}
	return nil
}

// CollectGarbage packs what this handle's bare object store still reaches and
// deletes everything else at once.
//
// Pruning with no grace period is only safe while nothing else writes the
// store, because an object a concurrent fetch has written and not yet
// referenced is unreachable too. A serving node's cache has exactly one
// writer, the node itself, which calls this only while it runs no task and
// polls nothing. It is refused anywhere but in a bare repository, for the
// reason ClearTransportRefs is.
//
// The tree listings kept in memory end with it, also when it fails, because
// it may have deleted objects by then; so does the shared object reader, whose
// process may still hold the packs the collection deleted and answer from
// them.
func (c *LocalGitx) CollectGarbage(ctx context.Context) error {
	if err := c.requireBareStore(ctx, "collecting garbage"); err != nil {
		return err
	}
	defer c.objectMemo().forgetTreeListings()
	defer c.CloseObjectReader()
	if _, err := c.run(ctx, "gc", "--prune=now", "--quiet"); err != nil {
		return fmt.Errorf("gitx: collecting the garbage of %s: %w", c.Dir, err)
	}
	return nil
}

// IndexPath is where this repository keeps the index, as an absolute path.
//
// It exists for the one operation that has to start from the real index and
// must not touch it: capturing a working tree as a tree object through a copy
// (see the execution package's snapshots). The path is asked of git rather
// than assembled, because a repository whose git directory is elsewhere — a
// worktree, a separate GIT_DIR, a configured index file — keeps its index
// where git says it does and nowhere a caller could guess.
func (c *LocalGitx) IndexPath(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", fmt.Errorf("gitx: locating the index of %s: %w", c.Dir, err)
	}
	path := strings.TrimSpace(out)
	if path == "" {
		return "", fmt.Errorf("gitx: %s reported no index path", c.Dir)
	}
	if filepath.IsAbs(path) {
		return path, nil
	}
	// git answers relative to the repository it was asked in, which is this
	// handle's folder because every invocation carries -C.
	return filepath.Join(c.Dir, path), nil
}

// CountChangedPaths is how many tracked paths of this checkout differ from
// what it was materialized at, ignoring the folders the caller declared.
//
// Untracked paths are deliberately not counted. A build's own products are
// untracked by construction, so counting them would report every successful
// build as a build that wrote where it should not have; what this asks about
// is the source a task was given, and whether it came back changed. The
// declared folders are excluded for the same reason one step further on: a
// tracked file inside a declared build output root is a file the run carries
// deliberately, so counting it would report a transfer as a stray write.
//
// The listing is NUL separated, so a path holding a space, a quote or a
// newline arrives as itself rather than as git's quoted rendering of it.
func (c *LocalGitx) CountChangedPaths(ctx context.Context, declared []string) (int, error) {
	out, err := c.run(ctx, "status", "--porcelain", "-z")
	if err != nil {
		return 0, fmt.Errorf("gitx: reading the status of %s: %w", c.Dir, err)
	}
	changed := 0
	for _, record := range strings.Split(out, "\x00") {
		if len(record) < 4 || strings.HasPrefix(record, "??") {
			continue
		}
		if isPathDeclared(record[3:], declared) {
			continue
		}
		changed++
	}
	return changed, nil
}

// isPathDeclared reports whether one changed path lies in a folder the caller
// declared. The comparison is by component, so `dist-old/x` is not a file
// inside `dist`.
func isPathDeclared(path string, declared []string) bool {
	for _, folder := range declared {
		if path == folder || strings.HasPrefix(path, folder+"/") {
			return true
		}
	}
	return false
}

// GitVersion is what the git behind this repository calls itself, and the
// empty string when it cannot be asked.
//
// The failure is deliberately not returned. The version travels in a node's
// description of itself, where it is a diagnostic a person reads, so a node
// whose git could not be asked reports nothing rather than refusing to serve
// over it. The one decision made from it, whether this process may write loose
// objects, takes the empty answer for a no.
func (c *LocalGitx) GitVersion(ctx context.Context) string {
	out, _ := c.run(ctx, "--version")
	return strings.TrimSpace(out)
}

// ChangedPathsBetween is the tracked paths that differ between two commits,
// restricted to the pathspecs the caller names.
//
// It is a tree-to-tree comparison and touches neither the working tree nor the
// index, which is what makes it safe to ask while a release is running: a run
// that had to hold a folder still to ask whether that folder changed would be
// a run serialising itself on its own question.
//
// The pathspecs are git's own, magic included, because the one caller needs to
// say "these folders except these files" and git already has a spelling for
// it. The listing is NUL separated, so a path holding a space or a newline
// arrives as itself rather than as git's quoted rendering of it.
func (c *LocalGitx) ChangedPathsBetween(ctx context.Context, from, to string, pathspecs []string) ([]string, error) {
	out, err := c.run(ctx, append([]string{"diff", "--name-only", "-z", from, to, "--"}, pathspecs...)...)
	if err != nil {
		return nil, fmt.Errorf("gitx: comparing %s with %s in %s: %w", from, to, c.Dir, err)
	}
	var changed []string
	for _, path := range strings.Split(out, "\x00") {
		if path == "" {
			continue
		}
		changed = append(changed, path)
	}
	return changed, nil
}

// RemoteTagObject is the object id the remote advertises for a tag, empty when
// the remote does not carry it.
//
// The tag OBJECT is what comes back, not the commit it peels to: the release
// lock is an annotated tag whose object id is the identity of one acquisition
// (see release.Lock), so peeling it would answer about the commit every
// acquisition of that checkout shares.
func (c *LocalGitx) RemoteTagObject(ctx context.Context, remote, tag string) (string, error) {
	ref := "refs/tags/" + tag
	out, err := c.run(ctx, "ls-remote", "--tags", "--", remote, ref)
	if err != nil {
		return "", transportError(err, remote, "reading %s", ref)
	}
	for line := range strings.Lines(out) {
		oid, name, isEntry := strings.Cut(strings.TrimSpace(line), "\t")
		// The peeled "^{}" line names the commit under an annotated tag and is
		// exactly the answer this must not give.
		if isEntry && name == ref {
			return oid, nil
		}
	}
	return "", nil
}

// The porcelain status flags this package reads. A release record tells a
// name that was already there from one this push created (see records.go);
// the coordination protocol reads the summary of a `!` line as well, because
// that flag covers a lost lease, a server's refusal and a failure nobody can
// read the outcome of.
const (
	pushRejected = '!'
	pushUpToDate = '='
	pushForced   = '+'
)

// The flags git prints for an update it made: a fast-forward, a forced
// update, a new ref, a deletion and a ref that already held the object.
const pushAppliedFlags = " +*-="

// pushStatus is one ref's line of `git push --porcelain` output: the flag in
// the first column and the summary after the refspec.
type pushStatus struct {
	flag    rune
	summary string
}

// pushOutcome is what one status line says became of the update.
type pushOutcome int

const (
	pushApplied pushOutcome = iota + 1
	pushStale
	pushRefused
	pushUnknown
)

// resolve reads a status line as one of the transport's outcomes. `[rejected]`
// with any reason (stale info, fetch first, non-fast-forward, already exists)
// is an update the remote never applied because the ref was not what the push
// expected; `[remote rejected]` is one a server rule declined; and every other
// refusal, `[remote failure]` above all, may have landed.
func (s pushStatus) resolve() pushOutcome {
	if strings.ContainsRune(pushAppliedFlags, s.flag) {
		return pushApplied
	}
	if s.flag != pushRejected {
		return pushUnknown
	}
	switch {
	case strings.HasPrefix(s.summary, "[rejected]"):
		return pushStale
	case strings.HasPrefix(s.summary, "[remote rejected]"):
		return pushRefused
	default:
		return pushUnknown
	}
}

// resolveDelete is resolve, in the words of a leased delete.
func (s pushStatus) resolveDelete() BranchResult {
	switch s.resolve() {
	case pushApplied:
		return BranchDeleted
	case pushStale:
		return BranchStale
	case pushRefused:
		return BranchRefused
	default:
		return BranchUnknown
	}
}

// formatReason is the summary a refusal carries, redacted: a server's reason
// is text a hook chose, and a hook can echo a URL with a credential in it.
func (s pushStatus) formatReason() string {
	return redactGitOutput(strings.TrimSpace(s.summary), nil)
}

// findPushStatus reads the status line of one ref out of `git push
// --porcelain` output, and reports whether the ref was mentioned at all.
//
// A ref with no line of its own means git never got as far as deciding about
// it, which says nothing about whether the remote took the update.
func findPushStatus(out, ref string) (pushStatus, bool) {
	for line := range strings.Lines(out) {
		if destination, status, isStatus := parsePushStatusLine(line); isStatus && destination == ref {
			return status, true
		}
	}
	return pushStatus{}, false
}

// pushReport is the status line of every ref one `git push --porcelain`
// answer mentions, by destination ref, for a push of many refs: reading the
// answer once rather than once per ref keeps a release push of R refs linear
// in R. A ref mentioned twice keeps its first line, as findPushStatus does.
type pushReport map[string]pushStatus

func readPushReport(out string) pushReport {
	report := make(pushReport, strings.Count(out, "\n"))
	for line := range strings.Lines(out) {
		destination, status, isStatus := parsePushStatusLine(line)
		if !isStatus {
			continue
		}
		if _, isKnown := report[destination]; !isKnown {
			report[destination] = status
		}
	}
	return report
}

// parsePushStatusLine reads one porcelain line, "<flag>\t<from>:<to>\t<summary>",
// where a deletion writes an empty or "(delete)" source half.
func parsePushStatusLine(line string) (string, pushStatus, bool) {
	flag, rest, isStatus := strings.Cut(strings.TrimRight(line, "\n"), "\t")
	if !isStatus || utf8.RuneCountInString(flag) != 1 {
		return "", pushStatus{}, false
	}
	refspec, summary, _ := strings.Cut(rest, "\t")
	_, destination, isPair := strings.Cut(refspec, ":")
	if !isPair {
		return "", pushStatus{}, false
	}
	flagRune, _ := utf8.DecodeRuneInString(flag)
	return destination, pushStatus{flag: flagRune, summary: summary}, true
}

// transportError names the operation and the remote, redacted, around
// whatever git reported. A nil run error means git succeeded and still said
// nothing about the ref, which is a broken reply rather than a failure, and
// is reported as one.
func transportError(err error, remote, format string, args ...any) error {
	operation := fmt.Sprintf(format, args...)
	if err == nil {
		return fmt.Errorf("gitx: %s on %s: the remote reported no result for it",
			operation, RedactURL(remote))
	}
	return fmt.Errorf("gitx: %s on %s: %w", operation, RedactURL(remote), err)
}

// transportBranchRef turns a coordination branch name into the ref it is, and
// refuses a name git would not accept, before it reaches a command line where
// it would be read as something else.
func transportBranchRef(branch string) (string, error) {
	ref := "refs/heads/" + branch
	if err := validRefName(ref); err != nil {
		return "", fmt.Errorf("gitx: coordination branch %q: %w", branch, err)
	}
	return ref, nil
}

// formatTransportIdentity is the child environment every transport object is
// written under: both identities and both dates, stated rather than inherited.
//
// The dates are the current time rather than a fixed one on purpose. A git
// object is identified by its content, its identity and its date to the
// second, so two nodes writing identical trees under a fixed date would
// produce one object, and a create-only push of an object the remote already
// has succeeds instead of reporting that somebody got there first.
func formatTransportIdentity(now time.Time) []string {
	stamp := strconv.FormatInt(now.Unix(), 10) + " +0000"
	return []string{
		"GIT_AUTHOR_NAME=" + TransportIdentityName,
		"GIT_AUTHOR_EMAIL=" + TransportIdentityEmail,
		"GIT_AUTHOR_DATE=" + stamp,
		"GIT_COMMITTER_NAME=" + TransportIdentityName,
		"GIT_COMMITTER_EMAIL=" + TransportIdentityEmail,
		"GIT_COMMITTER_DATE=" + stamp,
	}
}

// TreeEntry is one entry of a Git tree: what MakeTree is given and what
// ListTree hands back. Size is the blob's size in bytes and is -1 for an
// entry that has none, which is every tree.
type TreeEntry struct {
	Mode string
	Type string
	OID  string
	Size int64
	Name string
}

// The two tree modes the transport writes. A coordination tree holds data
// files and the sub-trees they sit in, and nothing else: no symlink, no
// executable bit and no gitlink, because none of them would mean anything to
// a reader that only ever reads blobs back out.
const (
	TreeModeFile = "100644"
	TreeModeDir  = "040000"
)

// Plumbing is one multi-step object construction, with the first failure
// remembered and every later step skipped.
//
// A transport message is a blob, a tree, a parent tree and a commit, built in
// that order, and checking four errors in a row would put four arms in the
// caller that mean the same thing. Here the caller builds the object and asks
// Err once. Every step is still one git invocation with a subcommand of its
// own, so a test that has to make the third step fail can name it.
//
// One Plumbing belongs to one operation and to one goroutine: the remembered
// error is its whole state, and sharing it would make two operations decide
// each other's outcome.
type Plumbing struct {
	git *LocalGitx
	err error
}

// NewPlumbing opens a plumbing session on a repository.
func NewPlumbing(git *LocalGitx) *Plumbing { return &Plumbing{git: git} }

// Err is the first failure of the session, or nil when every step ran.
func (p *Plumbing) Err() error { return p.err }

// fail remembers the first error of the session; a later one is dropped,
// because the first is the one that explains the rest.
func (p *Plumbing) fail(err error) {
	if p.err == nil {
		p.err = err
	}
}

// HashObject writes the reader's bytes into the object store and answers the
// blob's id. The content is streamed into git rather than read into memory:
// what travels through a mailbox is build output, and a build output is
// exactly the thing that does not fit.
func (p *Plumbing) HashObject(ctx context.Context, content io.Reader) string {
	if p.err != nil {
		return ""
	}
	out, err := p.git.runStream(ctx, gitStream{stdin: content}, "hash-object", "-w", "--stdin")
	if err != nil {
		p.fail(fmt.Errorf("gitx: hashing a transport blob: %w", err))
		return ""
	}
	return strings.TrimSpace(out)
}

// MakeTree writes one tree level and answers its id. Git's mktree builds a
// single level, so a nested path is built innermost first and the result
// named as a sub-tree entry of its parent, which is what keeps the entry
// names free of any separator a caller could smuggle a path through.
func (p *Plumbing) MakeTree(ctx context.Context, entries []TreeEntry) string {
	if p.err != nil {
		return ""
	}
	var listing bytes.Buffer
	for _, entry := range entries {
		if strings.ContainsAny(entry.Name, "/\x00") {
			p.fail(fmt.Errorf("gitx: tree entry %q names more than one level", entry.Name))
			return ""
		}
		fmt.Fprintf(&listing, "%s %s %s\t%s\x00", entry.Mode, entry.Type, entry.OID, entry.Name)
	}
	out, err := p.git.runStream(ctx, gitStream{stdin: &listing}, "mktree", "-z")
	if err != nil {
		p.fail(fmt.Errorf("gitx: writing a transport tree: %w", err))
		return ""
	}
	return strings.TrimSpace(out)
}

// CommitTree wraps a tree in a commit under the fixed transport identity and
// answers its id. The kind is the only part of the message a caller chooses,
// and the message it lands in carries no colon and no separator, so a
// coordination commit can never parse as a release unit.
func (p *Plumbing) CommitTree(ctx context.Context, tree string, parents []string, kind string) string {
	if p.err != nil {
		return ""
	}
	args := []string{"commit-tree", tree}
	for _, parent := range parents {
		args = append(args, "-p", parent)
	}
	args = append(args, "-m", transportMessagePrefix+kind)
	out, err := p.git.runStream(ctx, gitStream{env: formatTransportIdentity(time.Now().UTC())}, args...)
	if err != nil {
		p.fail(fmt.Errorf("gitx: writing the transport commit for %s: %w", kind, err))
		return ""
	}
	return strings.TrimSpace(out)
}

// CommitTreeCarried writes a transport commit with arbitrarily many direct
// carrier parents without putting each parent on the process argument vector.
// It first validates the tree and all parents in one batch-check process,
// preserving commit-tree's refusal of missing or wrong-type objects. The
// commit bytes then stream to hash-object under the same fixed identity and
// message shape as CommitTree. No ref is created.
func (p *Plumbing) CommitTreeCarried(ctx context.Context, tree string, parents []string, kind string) string {
	if p.err != nil {
		return ""
	}
	if !transportOID(tree) {
		p.fail(fmt.Errorf("gitx: invalid transport tree object id"))
		return ""
	}
	seen := make(map[string]bool, len(parents))
	for _, parent := range parents {
		if !transportOID(parent) {
			p.fail(fmt.Errorf("gitx: invalid transport parent object id"))
			return ""
		}
		if seen[parent] {
			// commit-tree silently omits a duplicate parent. The carried
			// protocol requires an exact secondary-parent set, so refusing is
			// clearer than hashing a different object than the caller requested.
			p.fail(fmt.Errorf("gitx: duplicate carried transport parent %s", parent))
			return ""
		}
		seen[parent] = true
	}
	if err := p.git.validateTransportCommitObjects(ctx, tree, parents); err != nil {
		p.fail(err)
		return ""
	}
	now := time.Now().UTC()
	stamp := strconv.FormatInt(now.Unix(), 10) + " +0000"
	identity := TransportIdentityName + " <" + TransportIdentityEmail + "> " + stamp + "\n"
	content := io.MultiReader(
		strings.NewReader("tree "+tree+"\n"),
		&oidLineReader{oids: parents, prefix: "parent "},
		strings.NewReader("author "+identity+"committer "+identity+"\n"+transportMessagePrefix+kind+"\n"),
	)
	out, err := p.git.runStream(ctx, gitStream{stdin: content}, "hash-object", "-t", "commit", "-w", "--stdin")
	if err != nil {
		p.fail(fmt.Errorf("gitx: writing the carried transport commit for %s: %w", kind, err))
		return ""
	}
	oid := strings.TrimSpace(out)
	if !transportOID(oid) {
		p.fail(fmt.Errorf("gitx: hashing the carried transport commit returned no object id"))
		return ""
	}
	return oid
}

// oidLineReader serializes an already-held OID slice one line at a time for
// Git's stdin protocols. The same reader writes batch-check requests and
// direct parent headers without a second O(N) string allocation.
type oidLineReader struct {
	oids    []string
	prefix  string
	index   int
	pending string
}

func (r *oidLineReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	written := 0
	for written < len(p) {
		if r.pending == "" {
			if r.index == len(r.oids) {
				if written == 0 {
					return 0, io.EOF
				}
				return written, nil
			}
			r.pending = r.prefix + r.oids[r.index] + "\n"
			r.index++
		}
		n := copy(p[written:], r.pending)
		r.pending = r.pending[n:]
		written += n
	}
	return written, nil
}

func (c *LocalGitx) validateTransportCommitObjects(ctx context.Context, tree string, parents []string) error {
	requests := io.MultiReader(strings.NewReader(tree+"\n"), &oidLineReader{oids: parents})
	checker := &transportObjectChecker{tree: tree, parents: parents}
	_, err := c.runStream(ctx, gitStream{stdin: requests, stdout: checker, env: []string{transportDisableReplacementEnvironmentValue}}, "cat-file", "--batch-check")
	if checker.err != nil {
		return checker.err
	}
	if err != nil {
		return fmt.Errorf("gitx: validating carried commit objects: %w", err)
	}
	if len(checker.pending) != 0 || checker.index != len(parents)+1 {
		return fmt.Errorf("gitx: the carried commit object check ended before every object was verified")
	}
	return nil
}

// transportObjectChecker parses cat-file's one line per requested object as
// it arrives. Its pending line has a fixed bound even when the parent count
// does not, and it refuses a missing, reordered or wrong-type object.
type transportObjectChecker struct {
	tree    string
	parents []string
	index   int
	pending []byte
	err     error
}

func (c *transportObjectChecker) Write(data []byte) (int, error) {
	original := len(data)
	for len(data) != 0 {
		end := bytes.IndexByte(data, '\n')
		if end < 0 {
			if len(c.pending)+len(data) > MaxObjectHeaderBytes {
				c.err = fmt.Errorf("gitx: the carried commit object answer exceeds %d bytes: %w", MaxObjectHeaderBytes, ErrTransportLimit)
				return 0, c.err
			}
			c.pending = append(c.pending, data...)
			break
		}
		if len(c.pending)+end > MaxObjectHeaderBytes {
			c.err = fmt.Errorf("gitx: the carried commit object answer exceeds %d bytes: %w", MaxObjectHeaderBytes, ErrTransportLimit)
			return 0, c.err
		}
		c.pending = append(c.pending, data[:end]...)
		if err := c.acceptLine(string(c.pending)); err != nil {
			c.err = err
			return 0, err
		}
		c.pending = c.pending[:0]
		data = data[end+1:]
	}
	return original, nil
}

func (c *transportObjectChecker) acceptLine(line string) error {
	if c.index > len(c.parents) {
		return fmt.Errorf("gitx: carried commit object check returned an extra object")
	}
	wantOID, wantType := c.tree, "tree"
	if c.index > 0 {
		wantOID, wantType = c.parents[c.index-1], "commit"
	}
	fields := strings.Fields(line)
	if len(fields) != 3 || fields[0] != wantOID || fields[1] != wantType {
		return fmt.Errorf("gitx: carried commit object %s is missing or not a %s", wantOID, wantType)
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || size < 0 {
		return fmt.Errorf("gitx: carried commit object %s has an invalid size", wantOID)
	}
	c.index++
	return nil
}

// WriteTreeFromPaths captures paths of a working folder as a tree, through a
// temporary index of its own so that neither the repository's index nor its
// worktree is touched.
//
// Forcing is what a build output needs: the paths a package declares are
// usually ignored by Git, which is the whole reason they have to be declared
// instead of discovered. The pathspecs are literal, so a folder whose name
// holds a glob character is the folder it is named, and they are read
// relative to dir while the tree itself comes out rooted at the repository,
// because that is what an index holds and what the manifest of a release
// names its files by.
func (p *Plumbing) WriteTreeFromPaths(ctx context.Context, dir, indexFile string, paths []string, isForced bool) string {
	if p.err != nil {
		return ""
	}
	env := []string{"GIT_INDEX_FILE=" + indexFile}
	if isForced {
		if err := p.stageWithoutConversion(ctx, dir, env, paths); err != nil {
			p.fail(fmt.Errorf("gitx: staging %d transport paths: %w", len(paths), err))
			return ""
		}
	} else {
		add := []string{"-C", dir, "--literal-pathspecs", "add", "--"}
		if _, err := p.git.runStream(ctx, gitStream{env: env}, append(add, paths...)...); err != nil {
			p.fail(fmt.Errorf("gitx: staging %d transport paths: %w", len(paths), err))
			return ""
		}
	}
	out, err := p.git.runStream(ctx, gitStream{env: env}, "write-tree")
	if err != nil {
		p.fail(fmt.Errorf("gitx: writing the staged transport tree: %w", err))
		return ""
	}
	return strings.TrimSpace(out)
}

// WriteTreeExceptPaths stages the current source state except declared output
// roots. Entries under those roots stay as they were in indexFile, which is a
// copy of the run's immutable pre-output baseline index.
func (p *Plumbing) WriteTreeExceptPaths(ctx context.Context, dir, indexFile, baselineTree string,
	excluded []string) string {
	if p.err != nil {
		return ""
	}
	env := []string{"GIT_INDEX_FILE=" + indexFile}
	if _, err := p.git.runStream(ctx, gitStream{env: env},
		"-C", dir, "--literal-pathspecs", "add", "--all", "--", "."); err != nil {
		p.fail(fmt.Errorf("gitx: staging source paths outside declared outputs: %w", err))
		return ""
	}
	reset := append([]string{"--literal-pathspecs", "reset", baselineTree, "--"}, excluded...)
	if _, err := p.git.runStream(ctx, gitStream{env: env}, reset...); err != nil {
		p.fail(fmt.Errorf("gitx: restoring original entries beneath declared outputs: %w", err))
		return ""
	}
	out, err := p.git.runStream(ctx, gitStream{env: env}, "write-tree")
	if err != nil {
		p.fail(fmt.Errorf("gitx: writing the staged source tree: %w", err))
		return ""
	}
	return strings.TrimSpace(out)
}

// TreeKeep is a set of repository paths whose entries a capture takes from
// Tree, a commit or tree, rather than from the working tree.
type TreeKeep struct {
	Tree  string
	Paths []string
	// IsWalked leaves the paths in the staging walk, which then reads them
	// as an ordinary capture does before their entries are restored from
	// Tree. It is for paths git ignores, such as declared build outputs:
	// naming an ignored path in an exclusion fails git add.
	IsWalked bool
	// Except is the folders beneath Paths that are not kept: the capture
	// stages them from the working tree, as it does a path outside every
	// kept one. They are the folders of the packages nested inside a kept
	// package folder, which that package does not hold.
	Except []string
}

const (
	// keptPathExcludeMagic leaves one kept path out of the staging walk:
	// from the repository root, read literally.
	keptPathExcludeMagic = ":(exclude,top,literal)"
	// keptPathLiteralMagic names one excepted folder: from the repository
	// root, read literally.
	keptPathLiteralMagic = ":(top,literal)"
	// keptWholeRepositoryPath is the kept path of a package at the root:
	// nothing is staged from the working tree at all.
	keptWholeRepositoryPath = "."
)

// WriteTreeKeepingPaths stages the current state of dir outside every kept
// path, and each kept path as its keep's tree holds it. Nothing beneath a
// kept path is read from the working tree, so files another process creates
// and removes there while this runs, as a running publication command does
// with a tarball or a build folder, cannot fail the capture. A later keep wins
// over an earlier one for a path both name.
//
// A keep's Except folders are read from the working tree after all, but for
// the paths of other keeps that lie in them, which their keeps still take:
// the deepest of the kept paths and the excepted folders holding a path
// decides where it comes from, a kept path over an excepted folder it equals.
func (p *Plumbing) WriteTreeKeepingPaths(ctx context.Context, dir, indexFile string, keeps []TreeKeep) string {
	if p.err != nil {
		return ""
	}
	env := []string{"GIT_INDEX_FILE=" + indexFile}
	add := []string{"-C", dir, "add", "--all", "--", "."}
	isWholeRepositoryKept := false
	for _, keep := range keeps {
		if keep.IsWalked {
			continue
		}
		for _, kept := range keep.Paths {
			isWholeRepositoryKept = isWholeRepositoryKept || kept == keptWholeRepositoryPath
			add = append(add, keptPathExcludeMagic+kept)
		}
	}
	if !isWholeRepositoryKept {
		if _, err := p.git.runStream(ctx, gitStream{env: env}, add...); err != nil {
			p.fail(fmt.Errorf("gitx: staging source paths outside kept paths: %w", err))
			return ""
		}
	}
	for _, keep := range keeps {
		if !p.restoreKeptPaths(ctx, env, keep, keep.Paths) {
			return ""
		}
	}
	for _, folder := range resolveExceptedFolders(keeps) {
		if !p.stageExceptedFolder(ctx, env, dir, folder, keeps) {
			return ""
		}
	}
	out, err := p.git.runStream(ctx, gitStream{env: env}, "write-tree")
	if err != nil {
		p.fail(fmt.Errorf("gitx: writing the staged source tree: %w", err))
		return ""
	}
	return strings.TrimSpace(out)
}

// restoreKeptPaths stages paths, kept paths of keep, as keep's tree holds
// them.
func (p *Plumbing) restoreKeptPaths(ctx context.Context, env []string, keep TreeKeep, paths []string) bool {
	reset := append([]string{"--literal-pathspecs", "reset", "-q", keep.Tree, "--"}, paths...)
	if _, err := p.git.runStream(ctx, gitStream{env: env}, reset...); err != nil {
		p.fail(fmt.Errorf("gitx: restoring kept paths from %s: %w", keep.Tree, err))
		return false
	}
	return true
}

// stageExceptedFolder stages folder, an excepted folder of a keep, from the
// working tree, and then restores every kept path inside it, or equal to it,
// from its keep's tree, in the order of keeps. An excepted folder inside it
// is staged afterwards, being deeper (see resolveExceptedFolders). A folder
// the working tree no longer holds is staged as removed.
func (p *Plumbing) stageExceptedFolder(ctx context.Context, env []string, dir, folder string, keeps []TreeKeep) bool {
	pathspecs := []string{keptPathLiteralMagic + folder}
	inside := make([][]string, len(keeps))
	for index, keep := range keeps {
		for _, kept := range keep.Paths {
			if !isInsideFolder(kept, folder) {
				continue
			}
			inside[index] = append(inside[index], kept)
			if !keep.IsWalked {
				pathspecs = append(pathspecs, keptPathExcludeMagic+kept)
			}
		}
	}
	stage := append([]string{"-C", dir, "add", "--all", "--"}, pathspecs...)
	if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(folder))); errors.Is(err, os.ErrNotExist) {
		// git add refuses a pathspec that matches nothing at all.
		stage = append([]string{"-C", dir, "rm", "-r", "-q", "--cached", "--ignore-unmatch", "--"}, pathspecs...)
	} else if err != nil {
		p.fail(fmt.Errorf("gitx: reading the excepted folder %s: %w", folder, err))
		return false
	}
	if _, err := p.git.runStream(ctx, gitStream{env: env}, stage...); err != nil {
		p.fail(fmt.Errorf("gitx: staging the excepted folder %s: %w", folder, err))
		return false
	}
	for index, keep := range keeps {
		if len(inside[index]) > 0 && !p.restoreKeptPaths(ctx, env, keep, inside[index]) {
			return false
		}
	}
	return true
}

// resolveExceptedFolders is every keep's excepted folders once, the shallower
// of two nested ones first, so the deeper one is staged over it.
func resolveExceptedFolders(keeps []TreeKeep) []string {
	var folders []string
	for _, keep := range keeps {
		folders = append(folders, keep.Except...)
	}
	sort.Strings(folders)
	folders = slices.Compact(folders)
	sort.SliceStable(folders, func(i, j int) bool { return len(folders[i]) < len(folders[j]) })
	return folders
}

// isInsideFolder reports whether a repository path is folder or lies in it.
func isInsideFolder(repositoryPath, folder string) bool {
	return repositoryPath == folder || strings.HasPrefix(repositoryPath, folder+"/")
}

// stagedPath is one entry of a forced capture: the mode git records for it,
// its path from the repository root, and where its bytes are.
type stagedPath struct {
	mode string
	path string
	oid  string
	file string
}

// stageWithoutConversion fills the index with the paths exactly as the working
// folder holds them.
//
// A build output is not source. A checkout's `.gitattributes` describe how its
// sources are stored, and `git add` applies them to whatever it stages: a
// `text` attribute rewrites every CRLF pair inside a file, a clean filter
// replaces its content, `ident` expands a keyword. Applied to a library a
// build wrote, that is corruption, and it happened: a project that marks its
// whole tree as text shipped three libraries whose bytes the consumer could not
// verify. `git add` has no way to leave attributes out, so the entries are
// hashed with `--no-filters` and written into the index by hand, with the modes
// git itself would record: 100755 for an executable, 120000 for a link, 160000
// for a nested repository, which the manifest rules refuse afterwards exactly
// as they refused what `add` produced.
func (p *Plumbing) stageWithoutConversion(ctx context.Context, dir string, env []string, paths []string) error {
	// The folder's place in the repository is asked of git rather than computed
	// from the repository root, which git answers with symlinks resolved while
	// the caller's path may carry them.
	prefix, err := p.git.runStream(ctx, gitStream{}, "-C", dir, "rev-parse", "--show-prefix")
	if err != nil {
		return fmt.Errorf("locating %s in its repository: %w", dir, err)
	}
	prefix = strings.TrimSpace(prefix)
	var staged []stagedPath
	for _, root := range paths {
		if err := p.collectStagedPaths(ctx, dir, prefix, filepath.Join(dir, root), &staged); err != nil {
			return err
		}
	}
	if err := p.hashStagedFiles(ctx, dir, staged); err != nil {
		return err
	}
	var records bytes.Buffer
	for _, entry := range staged {
		fmt.Fprintf(&records, "%s %s\t%s\x00", entry.mode, entry.oid, entry.path)
	}
	if _, err := p.git.runStream(ctx, gitStream{stdin: &records, env: env},
		"-C", dir, "update-index", "-z", "--add", "--index-info"); err != nil {
		return fmt.Errorf("writing %d entries into the transport index: %w", len(staged), err)
	}
	return nil
}

// collectStagedPaths walks one declared root lexically, in name order, and
// records what git would have recorded for each entry, named from the
// repository root.
func (p *Plumbing) collectStagedPaths(ctx context.Context, dir, prefix, abs string, staged *[]stagedPath) error {
	info, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(dir, abs)
	if err != nil {
		return fmt.Errorf("placing %s under %s: %w", abs, dir, err)
	}
	path := prefix + filepath.ToSlash(rel)
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(abs)
		if err != nil {
			return err
		}
		oid, err := p.hashBytes(ctx, dir, []byte(target))
		if err != nil {
			return err
		}
		*staged = append(*staged, stagedPath{mode: "120000", path: path, oid: oid})
	case info.Mode().IsRegular():
		mode := "100644"
		if info.Mode()&0o111 != 0 {
			mode = "100755"
		}
		*staged = append(*staged, stagedPath{mode: mode, path: path, file: abs})
	case info.IsDir():
		if _, err := os.Lstat(filepath.Join(abs, ".git")); err == nil {
			*staged = append(*staged, stagedPath{mode: "160000", path: path,
				oid: p.resolveNestedHead(ctx, abs)})
			return nil
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := p.collectStagedPaths(ctx, dir, prefix, filepath.Join(abs, entry.Name()), staged); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("%s is neither a file, a link nor a folder", path)
	}
	return nil
}

// resolveNestedHead is the object a nested repository is recorded as, or the
// null object when it has no commit: either way the manifest rules refuse it.
func (p *Plumbing) resolveNestedHead(ctx context.Context, dir string) string {
	head, err := p.git.runStream(ctx, gitStream{}, "-C", dir, "rev-parse", "HEAD")
	if err != nil {
		return strings.Repeat("0", 40)
	}
	return strings.TrimSpace(head)
}

// hashStagedFiles writes every regular file into the object store with no
// filter or conversion, and fills in their object ids: one git invocation for
// every path git can read from a list, and one of its own for a path holding
// a newline, which no list can carry.
func (p *Plumbing) hashStagedFiles(ctx context.Context, dir string, staged []stagedPath) error {
	var listed []int
	var names bytes.Buffer
	for index, entry := range staged {
		if entry.file == "" {
			continue
		}
		if strings.Contains(entry.file, "\n") {
			oid, err := p.hashFile(ctx, dir, entry.file)
			if err != nil {
				return err
			}
			staged[index].oid = oid
			continue
		}
		listed = append(listed, index)
		names.WriteString(entry.file)
		names.WriteByte('\n')
	}
	if len(listed) == 0 {
		return nil
	}
	out, err := p.git.runStream(ctx, gitStream{stdin: &names},
		"-C", dir, "hash-object", "-w", "--no-filters", "--stdin-paths")
	if err != nil {
		return fmt.Errorf("hashing %d transport files: %w", len(listed), err)
	}
	oids := strings.Fields(out)
	if len(oids) != len(listed) {
		return fmt.Errorf("hashing %d transport files answered %d objects", len(listed), len(oids))
	}
	for position, index := range listed {
		staged[index].oid = oids[position]
	}
	return nil
}

// hashFile writes one file's bytes as a blob through standard input, which no
// attribute applies to, and answers its id.
func (p *Plumbing) hashFile(ctx context.Context, dir, file string) (string, error) {
	handle, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer handle.Close()
	out, err := p.git.runStream(ctx, gitStream{stdin: handle},
		"-C", dir, "hash-object", "-w", "--no-filters", "--stdin")
	if err != nil {
		return "", fmt.Errorf("hashing %s: %w", file, err)
	}
	return strings.TrimSpace(out), nil
}

// hashBytes writes one blob of the given bytes and answers its id.
func (p *Plumbing) hashBytes(ctx context.Context, dir string, content []byte) (string, error) {
	out, err := p.git.runStream(ctx, gitStream{stdin: bytes.NewReader(content)},
		"-C", dir, "hash-object", "-w", "--no-filters", "--stdin")
	if err != nil {
		return "", fmt.Errorf("hashing a link target: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// ReadBlob streams one blob into the caller's writer, refusing anything larger
// than maxBytes before a byte of it is read.
//
// The size is asked for first and separately, because the point of the ceiling
// is that an oversized object is never written anywhere: a check made while
// copying would have already filled a disk by the time it fired.
func (p *Plumbing) ReadBlob(ctx context.Context, oid string, to io.Writer, maxBytes int64) {
	if p.err != nil {
		return
	}
	out, err := p.git.runEnv(ctx, []string{transportDisableReplacementEnvironmentValue}, "cat-file", "-s", oid)
	if err != nil {
		p.fail(fmt.Errorf("gitx: sizing the transport blob %s: %w", oid, err))
		return
	}
	size, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		p.fail(fmt.Errorf("gitx: the size of the transport blob %s is not a number: %w", oid, err))
		return
	}
	if size < 0 {
		p.fail(fmt.Errorf("gitx: the size of the transport blob %s is negative", oid))
		return
	}
	if size > maxBytes {
		p.fail(fmt.Errorf("gitx: the transport blob %s is %d bytes, at most %d: %w",
			oid, size, maxBytes, ErrTransportLimit))
		return
	}
	bounded := &blobWriter{to: to, remaining: size}
	if _, err := p.git.runStream(ctx, gitStream{stdout: bounded, env: []string{transportDisableReplacementEnvironmentValue}}, "cat-file", "blob", oid); err != nil {
		p.fail(fmt.Errorf("gitx: reading the transport blob %s: %w", oid, err))
		return
	}
	if bounded.remaining != 0 {
		p.fail(fmt.Errorf("gitx: the transport blob %s ended before its declared size", oid))
	}
}

// blobWriter enforces a measured blob's size while it arrives. A corrupt
// size reply must not permit an unbounded document to fill the caller's buffer.
type blobWriter struct {
	to        io.Writer
	remaining int64
}

func (w *blobWriter) Write(content []byte) (int, error) {
	if int64(len(content)) > w.remaining {
		return 0, ErrTransportLimit
	}
	n, err := w.to.Write(content)
	w.remaining -= int64(n)
	return n, err
}

// ObjectReader is one long-running `git cat-file --batch`, asked for objects
// one at a time and streaming each answer straight into the caller's writer.
//
// It exists because the alternative is two forks per file. A build output set
// is tens of thousands of files, and both the node that captures it and the
// node that installs it have to read every blob once: doing that through
// Plumbing.ReadBlob would start eighty thousand git processes where one is
// enough. The process is also the boundary the bytes never cross as a whole,
// since every answer is copied out with io.CopyN.
//
// One reader belongs to one operation and to one goroutine: the request and
// the answer share a pipe, so two callers interleaving on it would each read
// the other's object.
type ObjectReader struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stop   context.CancelFunc
	// isBroken is set by a read that left the pipe mid-object, which is every
	// refusal: the protocol is a stream, so a reader that stopped early can
	// answer nothing more and is killed rather than asked again.
	isBroken bool
}

// ErrObjectMissing is the object store answering that it does not have what it
// was asked for. It is a sentinel because it is the one answer a caller acts
// on: a digest, a file name or a branch reference whose bytes cannot be
// retrieved is a transfer that did not happen (§28.5), and that fails the
// prerequisite rather than the process.
var ErrObjectMissing = errors.New("gitx: the object store does not hold the object")

// OpenObjectReader starts one batch reader on a repository.
//
// The caller's context is wrapped rather than used directly so that Close can
// kill a reader that was abandoned mid-object without cancelling anything else
// the caller is doing.
func OpenObjectReader(ctx context.Context, git *LocalGitx) (*ObjectReader, error) {
	gitInvocations.Add(1)
	running, stop := context.WithCancel(ctx)
	cmd := git.newCommand(running, "cat-file", "--batch")
	cmd.Env = append(git.formatEnvironment(), "LC_ALL=C", "LANG=C", transportDisableReplacementEnvironmentValue)
	cmd.WaitDelay = 10 * time.Second
	script.SetProcessGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		stop()
		return nil, fmt.Errorf("gitx: opening the object reader of %s: %w", git.Dir, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stop()
		return nil, fmt.Errorf("gitx: opening the object reader of %s: %w", git.Dir, err)
	}
	if err := cmd.Start(); err != nil {
		stop()
		return nil, fmt.Errorf("gitx: starting the object reader of %s: %w", git.Dir, err)
	}
	git.Log.Trace().Str("dir", git.Dir).Msg("object reader opened")
	return &ObjectReader{cmd: cmd, stdin: stdin, stdout: bufio.NewReaderSize(stdout, 64<<10), stop: stop}, nil
}

// ReadBlob streams one blob into to and answers how many bytes it was,
// refusing anything the caller is not willing to read before a byte of it is
// copied.
//
// The size comes from the object's own header, which is the first thing the
// batch answers, so the ceiling is applied to the real length rather than to
// however much arrived.
func (r *ObjectReader) ReadBlob(oid string, to io.Writer, maxBytes int64) (int64, error) {
	return r.readObject(transportObjectRead{oid: oid, objectType: transportBlobObjectTypeName, to: to, maxBytes: maxBytes})
}

type transportObjectRead struct {
	oid, objectType string
	to              io.Writer
	maxBytes        int64
}

func (r *ObjectReader) readObject(request transportObjectRead) (int64, error) {
	oid, objectType, to, maxBytes := request.oid, request.objectType, request.to, request.maxBytes
	if r.isBroken {
		return 0, fmt.Errorf("gitx: the object reader stopped at an earlier object: %w", ErrTransportLimit)
	}
	size, err := r.request(oid, objectType)
	if err != nil {
		return 0, err
	}
	if size > maxBytes {
		r.isBroken = true
		return 0, fmt.Errorf("gitx: the object %s is %d bytes, at most %d: %w",
			oid, size, maxBytes, ErrTransportLimit)
	}
	if _, err := io.CopyN(to, r.stdout, size); err != nil {
		r.isBroken = true
		return 0, fmt.Errorf("gitx: reading the %d bytes of %s: %w", size, oid, err)
	}
	// Every answer ends with one newline the caller never sees; leaving it in
	// the pipe would make the next header unreadable.
	ending, err := r.stdout.ReadByte()
	if err != nil {
		r.isBroken = true
		return 0, fmt.Errorf("gitx: reading the end of %s: %w", oid, err)
	}
	if ending != '\n' {
		r.isBroken = true
		return 0, fmt.Errorf("gitx: the object %s has no terminating newline", oid)
	}
	return size, nil
}

// request asks for one object of one type and answers the length the header
// promised.
func (r *ObjectReader) request(oid, objectType string) (int64, error) {
	answered, size, err := r.requestAnyType(oid)
	if err != nil {
		return 0, err
	}
	if answered != objectType {
		r.isBroken = true
		return 0, fmt.Errorf("gitx: the object reader answered %q about %s, which is not a %s header",
			oid+" "+answered+" "+strconv.FormatInt(size, 10), oid, objectType)
	}
	return size, nil
}

// requestAnyType asks for one object and answers its type and the length the
// header promised.
func (r *ObjectReader) requestAnyType(oid string) (string, int64, error) {
	if err := r.send(oid + transportObjectLineSeparatorText); err != nil {
		r.isBroken = true
		return "", 0, fmt.Errorf("gitx: asking the object reader for %s: %w", oid, err)
	}
	return r.readAnswerHeader(oid)
}

func (r *ObjectReader) send(request string) error {
	n, err := io.WriteString(r.stdin, request)
	if err == nil && n != len(request) {
		err = io.ErrShortWrite
	}
	return err
}

// readAnswerHeader reads the type and the length the reader answers about an
// object it was asked for.
func (r *ObjectReader) readAnswerHeader(oid string) (string, int64, error) {
	header, err := r.stdout.ReadSlice(transportObjectHeaderLineDelimiterByte)
	if errors.Is(err, bufio.ErrBufferFull) || len(header) > MaxObjectHeaderBytes {
		r.isBroken = true
		return "", 0, fmt.Errorf("gitx: the object header exceeds %d bytes: %w", MaxObjectHeaderBytes, ErrTransportLimit)
	}
	if err != nil {
		r.isBroken = true
		return "", 0, fmt.Errorf("gitx: the object reader did not answer about %s: %w", oid, err)
	}
	fields := strings.Fields(string(header))
	if len(fields) > 0 && fields[0] != oid {
		r.isBroken = true
		return "", 0, fmt.Errorf("gitx: the object reader answered about %s instead of %s", fields[0], oid)
	}
	if len(fields) == 2 && fields[1] == "missing" {
		return "", 0, fmt.Errorf("gitx: %s: %w", oid, ErrObjectMissing)
	}
	if len(fields) != 3 {
		r.isBroken = true
		return "", 0, fmt.Errorf("gitx: the object reader answered %q about %s, which is not an object header",
			strings.TrimSpace(string(header)), oid)
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		r.isBroken = true
		return "", 0, fmt.Errorf("gitx: the length of %s is not a number: %w", oid, err)
	}
	if size < 0 {
		r.isBroken = true
		return "", 0, fmt.Errorf("gitx: the length of %s is negative", oid)
	}
	return fields[1], size, nil
}

// Close ends the reader and reports what git made of the session.
//
// A reader that answered everything it was asked is closed by closing its
// input, which is how the batch protocol ends; one abandoned mid-object is
// killed instead, because the bytes still in the pipe are bytes nobody is
// going to read and git would block writing them.
func (r *ObjectReader) Close() error {
	if r.isBroken {
		r.stop()
		_ = r.stdin.Close()
		_ = r.cmd.Wait()
		return nil
	}
	if err := r.stdin.Close(); err != nil {
		r.stop()
		_ = r.cmd.Wait()
		return fmt.Errorf("gitx: ending the object reader: %w", err)
	}
	err := r.cmd.Wait()
	r.stop()
	if err != nil {
		return fmt.Errorf("gitx: the object reader failed: %w", err)
	}
	return nil
}

// ResolveSubtree is the object id of one path inside a tree, which is how a
// tree written from a repository's index is narrowed to the folder a package
// owns.
//
// The path is read as git reads `<tree>:<path>`, and the caller passes a path
// it composed rather than one a message carried: what comes back is an object
// id, so a path naming something else would answer something else rather than
// reach anywhere it should not.
func (p *Plumbing) ResolveSubtree(ctx context.Context, tree, path string) string {
	if p.err != nil {
		return ""
	}
	if path == "" || path == "." {
		return tree
	}
	out, err := p.git.runEnv(ctx, []string{transportDisableReplacementEnvironmentValue}, "rev-parse", "--verify", "--end-of-options", tree+":"+path)
	if err != nil {
		p.fail(fmt.Errorf("gitx: resolving %s inside the tree %s: %w", path, tree, err))
		return ""
	}
	return strings.TrimSpace(out)
}

// ListTree walks a tree recursively and calls visit once per entry, as the
// entries arrive. Nothing accumulates: a manifest of a hundred thousand files
// is read one entry at a time, and a visit that fails stops the walk with its
// own error.
//
// The listing is NUL separated, which is what makes a path holding a space, a
// newline or any other byte git allows arrive as itself instead of as git's
// quoted rendering of itself.
func (p *Plumbing) ListTree(ctx context.Context, tree string, visit func(TreeEntry) error) {
	if p.err != nil {
		return
	}
	scanner := &treeScanner{visit: visit}
	if _, err := p.git.runStream(ctx, gitStream{stdout: scanner, env: []string{transportDisableReplacementEnvironmentValue}}, "ls-tree", "-r", "-l", "-z", tree); err != nil {
		p.fail(fmt.Errorf("gitx: listing the transport tree %s: %w", tree, err))
		return
	}
	if scanner.err != nil {
		p.fail(scanner.err)
		return
	}
	if scanner.pending.Len() > 0 {
		p.fail(fmt.Errorf("gitx: the listing of %s ended mid-entry", tree))
	}
}

// WorktreeAdd materializes a commit in its own detached worktree, which is how
// a node reads a transported tree as files without disturbing the checkout it
// is releasing from.
func (p *Plumbing) WorktreeAdd(ctx context.Context, dir, oid string) {
	if p.err != nil {
		return
	}
	if _, err := p.git.runEnv(ctx, []string{transportDisableReplacementEnvironmentValue}, "worktree", "add", "--detach", "--", dir, oid); err != nil {
		p.fail(fmt.Errorf("gitx: adding the transport worktree: %w", err))
	}
}

// WorktreeRemove takes a transport worktree away again, forced because the
// folder it is removing is one a build wrote into.
func (p *Plumbing) WorktreeRemove(ctx context.Context, dir string) {
	if p.err != nil {
		return
	}
	if err := p.git.removeWorktree(ctx, dir); err != nil {
		p.fail(fmt.Errorf("gitx: removing the transport worktree: %w", err))
	}
}

// WorktreePrune forgets the administrative records of transport worktrees
// whose folders are gone, which is what an interrupted run leaves behind.
func (p *Plumbing) WorktreePrune(ctx context.Context) {
	if p.err != nil {
		return
	}
	if _, err := p.git.run(ctx, "worktree", "prune"); err != nil {
		p.fail(fmt.Errorf("gitx: pruning the transport worktrees: %w", err))
	}
}

// treeScanner turns the NUL-separated stream of `ls-tree -r -l -z` into
// entries as they arrive. It is an io.Writer so that the listing is consumed
// while git is still producing it and never exists in one piece.
type treeScanner struct {
	visit   func(TreeEntry) error
	pending bytes.Buffer
	err     error
}

func (s *treeScanner) Write(p []byte) (int, error) {
	consumed := len(p)
	for s.err == nil {
		index := bytes.IndexByte(p, 0)
		if index < 0 {
			break
		}
		if s.pending.Len()+index > MaxTreeEntryBytes {
			s.err = fmt.Errorf("gitx: a tree listing entry exceeds %d bytes: %w", MaxTreeEntryBytes, ErrTransportLimit)
			break
		}
		s.pending.Write(p[:index])
		s.handle(s.pending.String())
		s.pending.Reset()
		p = p[index+1:]
	}
	if s.err == nil {
		s.pending.Write(p)
		if s.pending.Len() > MaxTreeEntryBytes {
			s.err = fmt.Errorf("gitx: a tree listing entry exceeds %d bytes: %w",
				MaxTreeEntryBytes, ErrTransportLimit)
		}
	}
	// The whole write is always reported as consumed: git is told to stop by
	// cancellation rather than by a short write, and a short write here would
	// be reported as an I/O failure that hides the visit's own error.
	return consumed, nil
}

// handle parses one record, "<mode> SP <type> SP <oid> SP* <size> TAB <path>",
// where the size is right-aligned and is "-" for a tree.
func (s *treeScanner) handle(record string) {
	head, name, isRecord := strings.Cut(record, "\t")
	if !isRecord {
		s.err = errors.New("gitx: a tree listing entry has no path")
		return
	}
	fields := strings.Fields(head)
	if len(fields) != 4 {
		s.err = fmt.Errorf("gitx: a tree listing entry has %d fields rather than four", len(fields))
		return
	}
	entry := TreeEntry{Mode: fields[0], Type: fields[1], OID: fields[2], Size: -1, Name: name}
	if size, err := strconv.ParseInt(fields[3], 10, 64); err == nil {
		entry.Size = size
	}
	s.err = s.visit(entry)
}
