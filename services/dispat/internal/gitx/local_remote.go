// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// A mailbox that is a bare repository on this machine, read and written in
// place rather than through `git ls-remote`, `git push` and `git fetch`.
//
// Every answer is the one the transport would give for the same request. A
// listing is `git for-each-ref` in the repository, filtered by the rule
// ls-remote applies to its patterns. The repository is opened in the
// environment git's local transport gives the remote side: the variables
// git clears for a local remote are cleared here, so configuration and object
// directories of this process never leak into the other repository. Whatever
// this file cannot answer the transport's way, it hands to the transport.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	localRemoteWorkingTreeFolderName  = ".git"
	localRemoteBareAnswerText         = "true"
	localRemoteDescriptionLineCount   = 3
	localRemoteDescriptionBareIndex   = 0
	localRemoteDescriptionDirIndex    = 1
	localRemoteDescriptionFormatIndex = 2
	// localRemoteScopedFieldsCount is the NUL separated fields of one
	// setting `git config --show-scope --null --list` prints.
	localRemoteScopedFieldsCount = 2
	// localRemoteAddedVariablesCount is the variables formatEnvironment adds.
	localRemoteAddedVariablesCount = 2
	// localRemoteFiltersPerPattern is the for-each-ref patterns one listed
	// name needs (formatListingFilters).
	localRemoteFiltersPerPattern  = 2
	localRemoteListingCommandName = "for-each-ref"
	localRemoteLocaleVariables    = "LC_ALL=C"
	localRemoteLanguageVariable   = "LANG=C"
	localRemoteHeadsPrefix        = "refs/heads/"
	localRemotePatternWildcard    = '*'
	// localRemoteUnsupportedPatternCharacters are the glob characters of
	// ls-remote's matching this file does not repeat; a pattern holding one
	// is listed by the transport.
	localRemoteUnsupportedPatternCharacters = "?[\\"
	localRemoteTailPatternPrefix            = "*/"
	localRemoteTailNamePrefix               = "/"
	localRemoteAnyDirectoriesPrefix         = "**/"
	localRemotePeeledSuffix                 = "^{}"
	localRemotePeeledPatternReason          = "the listing can name a peeled line, which only git prints"
	localRemoteTagObjectType                = "tag"
	localRemoteListingFormat                = "--format=%(objectname) %(objecttype) %(refname)"
	localRemoteListingFieldsCount           = 3
	localRemoteListingFieldSeparator        = " "
	localRemoteHeadLineFormat               = "%s\t%s\n"
	localRemoteLineTerminator               = '\n'
	localRemoteGitDirectoryVariable         = "GIT_DIR"
	localRemoteNamespaceVariable            = "GIT_NAMESPACE"
	localRemoteNoLazyFetchVariable          = "GIT_NO_LAZY_FETCH=1"
	localRemoteEnvironmentSeparator         = "="
	localRemoteConfigurationFileName        = "config"
	// localRemoteSettingsLifetime ends a description of the repository's
	// settings even when its own configuration file did not change, so a
	// setting written to a user's or the system's file is honoured within it.
	localRemoteSettingsLifetime = time.Minute
	// isLocalRemoteJudgedAhead says a remote is judged ahead of any write.
	isLocalRemoteJudgedAhead = true

	localRemoteOperationMessage   = "git operation answered in the local repository"
	localRemoteJudgedLocalMessage = "the coordination remote is a local repository: its refs and objects are " +
		"read and written there directly"
	localRemoteJudgedTransportMessage = "the coordination remote is reached through the git transport"
	localRemoteFallbackMessage        = "a coordination remote operation goes through the git transport"
	localRemoteRemoteField            = "remote"
	localRemoteReasonField            = "reason"
	localRemoteOperationField         = "operation"
	localRemoteArgumentsField         = "args"
	localRemoteDurationField          = "took"
	localRemoteDirectArgument         = "direct"
	localRemoteListOperationName      = "ls-remote"
	localRemoteVerdictField           = "verdict"
	localRemoteRefsField              = "refs"
	localRemoteReportedReasonsCount   = 64
	// localRemoteReportKeySeparator joins the parts of a key of
	// reportedOperations; no reason or operation holds it.
	localRemoteReportKeySeparator = "\x00"

	localRemoteNotPathReason           = "it is not an absolute path"
	localRemoteNamespaceReason         = "GIT_NAMESPACE is set, which only the transport applies"
	localRemoteWorkingTreeReason       = "the repository has a working tree"
	localRemoteUnreadableReasonText    = "it is not a repository this process can open: "
	localRemoteNotBareReason           = "the repository is not bare"
	localRemoteDescriptionReasonText   = "git described the repository as "
	localRemotePatternReasonFormat     = "the pattern %q uses glob characters only the transport matches"
	localRemoteSettingReasonFormat     = "%s sets %s, which changes what the transport answers"
	localRemoteSettingsErrorFormat     = "gitx: reading the settings of %s: %w"
	localRemoteOwnerReason             = "the repository belongs to another user, whose ownership only the transport checks"
	localRemoteRewriteReasonFormat     = "this checkout's %s rewrites the remote's address"
	localRemoteCheckoutErrorFormat     = "this checkout could not be described: %v"
	localRemoteListingOperationText    = "listing "
	localRemoteExactOperationFormat    = "listing %d exact refs"
	localRemoteListingOperationFormat  = "listing %s"
	localRemoteVerbatimOperationFormat = "%s"
	localRemoteIsBareFlag              = "--is-bare-repository"
	localRemoteAbsoluteGitDirFlag      = "--absolute-git-dir"
	localRemoteEntryLimitErrorFormat   = "gitx: a local ref entry exceeds %d bytes: %w"
	localRemoteMidEntryErrorText       = "the local ref listing ended mid-entry"
	localRemoteMalformedEntryText      = "gitx: malformed local ref entry"
	localRemoteFilesLeftMessage        = "the refs of a local coordination remote are read by git"

	// The scopes `git config --show-scope` names, and who sets a setting in
	// each, as a reason says it.
	localRemoteLocalScope         = "local"
	localRemoteWorktreeScope      = "worktree"
	localRemoteRepositorySubject  = "the repository"
	localRemoteScopeSubjectFormat = "the %s git configuration"
	localRemoteShowScopeFlag      = "--show-scope"
	localRemoteScopeSeparator     = "\x00"
	localRemoteIgnoreCaseSetting  = "core.ignorecase"
	localRemoteInsteadOfPrefix    = "url."
	// localRemoteAllowProtocolVariable restricts the protocols git uses; a
	// path remote is git's `file` protocol.
	localRemoteAllowProtocolVariable = "GIT_ALLOW_PROTOCOL"
	localRemoteAllowProtocolReason   = "GIT_ALLOW_PROTOCOL is set, a protocol policy only git applies"
	localRemoteProtocolReasonFormat  = "%s sets %s, a protocol policy only git applies"
	localRemoteInsteadOfSuffix       = ".insteadof"
	localRemotePushInsteadOfSuffix   = ".pushinsteadof"
)

// localRemoteProtocolSettings are the settings by which git allows or refuses
// its `file` protocol.
var localRemoteProtocolSettings = []string{"protocol.allow", "protocol.file.allow"}

// localRemoteTrueValues are the spellings git reads as true.
var localRemoteTrueValues = []string{"true", "yes", "on", "1", ""}

// localRemoteClearedVariables are the variables git clears for the remote
// side of a local transport (git's local_repo_env), so that the other
// repository is opened as that repository and nothing of this one.
var localRemoteClearedVariables = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_CONFIG",
	"GIT_CONFIG_PARAMETERS",
	"GIT_CONFIG_COUNT",
	"GIT_OBJECT_DIRECTORY",
	localRemoteGitDirectoryVariable,
	"GIT_WORK_TREE",
	"GIT_IMPLICIT_WORK_TREE",
	"GIT_GRAFT_FILE",
	"GIT_INDEX_FILE",
	"GIT_NO_REPLACE_OBJECTS",
	"GIT_REPLACE_REF_BASE",
	"GIT_PREFIX",
	"GIT_SHALLOW_FILE",
	"GIT_COMMON_DIR",
}

// localRemoteReadSettings are the settings that hide refs from what
// upload-pack advertises. A repository stating one is listed by the
// transport, which applies them.
var localRemoteReadSettings = []string{
	"transfer.hiderefs",
	"uploadpack.hiderefs",
}

// isLocalRemotePath reports whether a remote is written as an absolute path,
// the one form git reaches without its transport.
func isLocalRemotePath(remote string) bool {
	return filepath.IsAbs(remote)
}

// formatEnvironment is the environment of one git process of this handle.
func (c *LocalGitx) formatEnvironment() []string {
	if !c.isForeignRepository {
		return os.Environ()
	}
	environment := make([]string, 0, len(os.Environ())+localRemoteAddedVariablesCount)
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, localRemoteEnvironmentSeparator)
		if slices.Contains(localRemoteClearedVariables, name) {
			continue
		}
		environment = append(environment, variable)
	}
	return append(environment, localRemoteGitDirectoryVariable+localRemoteEnvironmentSeparator+c.Dir,
		localRemoteNoLazyFetchVariable)
}

// localRepositoryRemote is a mailbox in a bare repository this process can
// open. It answers the mailbox operations there and hands to its transport
// whatever it cannot answer the transport's way.
type localRepositoryRemote struct {
	remote     string
	repository *LocalGitx
	transport  gitTransportRemote
	log        zerolog.Logger
	settings   repositorySettings
	// session moves the repository's refs, fetchSession the checkout's.
	session      *refTransactionSession
	fetchSession *refTransactionSession
	// refFiles reads the repository's refs without a process.
	refFiles *refFileReader
	// ceilings remembers the copies into the repository that were too large.
	ceilings localCopyCeilingMemo
	// writtenClosures and fetchedClosures remember the commits copied whole
	// into the repository and into the checkout.
	writtenClosures localClosureMemo
	fetchedClosures localClosureMemo
	// checkout describes the checkout a fetch writes into, once read.
	checkoutMu sync.Mutex
	checkout   *localFetchCheckout
	// version is the git version the write gate checks, once read.
	versionMu sync.Mutex
	version   string
	// reportedReasons are the operator reasons warned about, so a setting
	// that sends every operation to the transport is warned about once and
	// repeats at trace. reportedOperations are the keys of the debug lines,
	// an operation with its reason or a cause the ref files gave up on. They
	// are kept apart so that many distinct operations, such as fetches of
	// distinct refs, cannot push an operator reason out of its set and warn
	// about it again.
	reportedMu         sync.Mutex
	reportedReasons    localRemoteReportSet
	reportedOperations localRemoteReportSet
}

// localRemoteReportSet is a bounded set of the keys a remote reported.
// Past its bound it is emptied, so its keys are reported once more.
type localRemoteReportSet map[string]bool

// localRemoteJudgement is what one handle judged a remote to be: a local
// repository, or nil for the transport, and until when the judgement holds.
type localRemoteJudgement struct {
	local *localRepositoryRemote
	// expires is when a judgement that may change is made again; zero for
	// one that holds for the life of the handle.
	expires time.Time
	// reason is why the transport reaches the remote, empty for a local one.
	reason string
}

// localRemoteJudging is what judgeLocalRemote is told about the judgement:
// why the last judgement of the remote found no repository to open, and
// whether it is made ahead of any write, which keeps and warns about no
// path it cannot read in place.
type localRemoteJudging struct {
	previousReason string
	isAhead        bool
}

// judgeLocalRemote opens remote as a local repository, or answers nil when
// the transport has to reach it, and says which in one line. A judgement made
// while the caller's context ended is not kept, nor is one made ahead of any
// write that found no repository, and one that found no repository to open
// is made again after a while.
//
// A remote named by its path that cannot be read in place is a warning: the
// path was chosen to be read in place, and what prevents it is the
// operator's to remove. The same reason found again is a trace line. A
// remote named otherwise, a judgement that is not kept, and on Windows a
// repository whose owner is not read, are a debug line. A path read in place is a debug line, or an info line when the
// judgement before it found a reason not to.
//
// The repository is found the way git's local transport finds it, path/.git
// before path; a working tree there, or a path git would only reach by adding
// a suffix, is left to the transport.
func judgeLocalRemote(ctx context.Context, c *LocalGitx, remote string, judging localRemoteJudging) (localRemoteJudgement, bool) {
	local, reason, isLasting := openLocalRemote(ctx, c, remote)
	isKept := ctx.Err() == nil
	judgement := localRemoteJudgement{local: local, reason: reason}
	if !isLasting {
		judgement.expires = time.Now().Add(localRemoteSettingsLifetime)
	}
	if local == nil {
		level := logger.LevelDebug
		switch {
		case reason == judging.previousReason:
			level = logger.LevelTrace
		case !isKept, judging.isAhead, reason == localRemoteOwnerReason && !isRepositoryOwnerRead:
		case isLocalRemotePath(remote):
			level = logger.LevelWarn
		}
		if log := gitLogger(c.Log, level); log.IsEnabled(level) {
			log.Log(level, localRemoteJudgedTransportMessage,
				logger.Str(localRemoteRemoteField, RedactEndpoint(remote)),
				logger.Str(localRemoteReasonField, reason),
			)
		}
		return judgement, isKept && !judging.isAhead
	}
	// A path judged unreadable before, whose warning and worker started line
	// said the transport, is read in place from now on: that is said where
	// the warning was seen.
	level := logger.LevelDebug
	if judging.previousReason != "" {
		level = logger.LevelInfo
	}
	if log := gitLogger(c.Log, level); log.IsEnabled(level) {
		log.Log(level, localRemoteJudgedLocalMessage,
			logger.Str(localRemoteRemoteField, RedactEndpoint(remote)),
			logger.Str(refTransactionDirField, local.repository.Dir),
		)
	}
	return judgement, isKept
}

// openLocalRemote answers the local repository, or why there is none and
// whether that reason lasts.
func openLocalRemote(ctx context.Context, c *LocalGitx, remote string) (*localRepositoryRemote, string, bool) {
	if !isLocalRemotePath(remote) {
		return nil, localRemoteNotPathReason, true
	}
	if _, isSet := os.LookupEnv(localRemoteNamespaceVariable); isSet {
		return nil, localRemoteNamespaceReason, true
	}
	if _, err := os.Lstat(filepath.Join(remote, localRemoteWorkingTreeFolderName)); err == nil {
		return nil, localRemoteWorkingTreeReason, true
	}
	probe := &LocalGitx{Dir: remote, Log: c.Log, isForeignRepository: true}
	out, err := probe.run(ctx, transportResolveRevisionCommandName, localRemoteIsBareFlag, localRemoteAbsoluteGitDirFlag,
		looseObjectStoreFormatFlag)
	if err != nil {
		return nil, localRemoteUnreadableReasonText + err.Error(), false
	}
	lines := strings.Split(strings.TrimSpace(out), transportObjectLineSeparatorText)
	if len(lines) != localRemoteDescriptionLineCount || !filepath.IsAbs(lines[localRemoteDescriptionDirIndex]) {
		return nil, localRemoteDescriptionReasonText + strings.TrimSpace(out), true
	}
	if lines[localRemoteDescriptionBareIndex] != localRemoteBareAnswerText {
		return nil, localRemoteNotBareReason, true
	}
	// Git's transport refuses a repository another user owns unless
	// safe.directory names it; a git started with its directory named, as
	// every command here is, does not check. So such a repository is the
	// transport's, which applies the rule.
	gitDir := lines[localRemoteDescriptionDirIndex]
	if !isOwnedByThisUser(gitDir) {
		return nil, localRemoteOwnerReason, true
	}
	repository := &LocalGitx{Dir: gitDir, Log: c.Log, isForeignRepository: true}
	// The repository's own shared reader answers which objects it holds, and
	// is what its loose object writer requires.
	repository.RememberImmutableObjects()
	local := &localRepositoryRemote{
		remote:     remote,
		repository: repository,
		transport:  gitTransportRemote{git: c, remote: remote},
		log:        c.Log,
		session:    newRefTransactionSession(repository, c.Log),
		// The checkout's own session sets the transport refs a fetch sets.
		fetchSession: newRefTransactionSession(c, c.Log),
		refFiles:     newFormatRefFileReader(gitDir, lines[localRemoteDescriptionFormatIndex]),
	}
	return local, "", true
}

// findOperationRefusal names what sends every operation to the transport and
// can change while the handle lives: GIT_NAMESPACE, the repository's owner,
// a protocol policy only git applies, and an address rewrite of this
// checkout. It is asked at every operation; the settings it reads are read
// again when the checkout's configuration file changes, and at least once a
// minute.
func (r *localRepositoryRemote) findOperationRefusal(ctx context.Context) (string, error) {
	if _, isSet := os.LookupEnv(localRemoteNamespaceVariable); isSet {
		return localRemoteNamespaceReason, nil
	}
	if !isOwnedByThisUser(r.repository.Dir) {
		return localRemoteOwnerReason, nil
	}
	if _, isSet := os.LookupEnv(localRemoteAllowProtocolVariable); isSet {
		return localRemoteAllowProtocolReason, nil
	}
	checkout, err := r.resolveCheckout(ctx)
	if err != nil {
		return "", fmt.Errorf(localRemoteCheckoutErrorFormat, err)
	}
	values, err := checkout.settings.resolve(ctx, r.transport.git)
	if err != nil {
		return "", err
	}
	for _, setting := range localRemoteProtocolSettings {
		if _, isSet := values[setting]; isSet {
			return fmt.Sprintf(localRemoteProtocolReasonFormat, values.describeSetter(setting), setting), nil
		}
	}
	return r.findAddressRewrite(values), nil
}

// findAddressRewrite names a url.<base>.insteadOf or pushInsteadOf of this
// checkout that rewrites the remote: git would reach the address it rewrites
// to, which only the transport follows. Each value of a setting stated more
// than once is a rewrite of its own.
func (r *localRepositoryRemote) findAddressRewrite(values settingValues) string {
	for _, name := range sortedSettingNames(values) {
		isRewrite := strings.HasPrefix(name, localRemoteInsteadOfPrefix) &&
			(strings.HasSuffix(name, localRemoteInsteadOfSuffix) || strings.HasSuffix(name, localRemotePushInsteadOfSuffix))
		if isRewrite && slices.ContainsFunc(values[name].all, func(value string) bool {
			return value != "" && strings.HasPrefix(r.remote, value)
		}) {
			return fmt.Sprintf(localRemoteRewriteReasonFormat, redactRewriteSetting(name))
		}
	}
	return ""
}

// redactRewriteSetting is the name of a url.<base>.insteadOf or pushInsteadOf
// setting with its base redacted: the base is an address, which can carry a
// credential.
func redactRewriteSetting(name string) string {
	suffix := localRemoteInsteadOfSuffix
	if strings.HasSuffix(name, localRemotePushInsteadOfSuffix) {
		suffix = localRemotePushInsteadOfSuffix
	}
	base := strings.TrimSuffix(strings.TrimPrefix(name, localRemoteInsteadOfPrefix), suffix)
	return localRemoteInsteadOfPrefix + RedactEndpoint(base) + suffix
}

// handOver logs why an operation goes through the transport: a warning the
// first time a setting or a hook of the repository is the reason, because
// an operator who wrote it may want to know, a debug line the first time an
// operation is handed over for any other reason, and a trace line for every
// repeat, since a reason that holds hands over every operation and poll.
func (r *localRepositoryRemote) handOver(operation, reason string, isOperatorReason bool) {
	level := logger.LevelTrace
	if r.isFirstReport(&r.reportedOperations, operation+localRemoteReportKeySeparator+reason) {
		level = logger.LevelDebug
	}
	if isOperatorReason && r.isFirstReport(&r.reportedReasons, reason) {
		level = logger.LevelWarn
	}
	if log := gitLogger(r.log, level); log.IsEnabled(level) {
		log.Log(level, localRemoteFallbackMessage,
			logger.Str(localRemoteRemoteField, RedactEndpoint(r.remote)),
			logger.Str(localRemoteOperationField, operation),
			logger.Str(localRemoteReasonField, reason),
		)
	}
}

// isFirstReport reports whether key is reported for the first time in
// reported, and remembers it there.
func (r *localRepositoryRemote) isFirstReport(reported *localRemoteReportSet, key string) bool {
	r.reportedMu.Lock()
	defer r.reportedMu.Unlock()
	if (*reported)[key] {
		return false
	}
	if *reported == nil || len(*reported) >= localRemoteReportedReasonsCount {
		*reported = make(localRemoteReportSet)
	}
	(*reported)[key] = true
	return true
}

// logFilesLeft says that the ref files could not answer a listing and git
// reads the refs instead: a debug line the first time for a cause, a trace
// line after it, since the cause holds for every later listing.
func (r *localRepositoryRemote) logFilesLeft(err error) {
	if r.log.GetLevel() > zerolog.DebugLevel || zerolog.GlobalLevel() > zerolog.DebugLevel {
		return
	}
	level := logger.LevelTrace
	if r.isFirstReport(&r.reportedOperations, localRemoteFilesLeftMessage+localRemoteReportKeySeparator+err.Error()) {
		level = logger.LevelDebug
	}
	if log := gitLogger(r.log, level); log.IsEnabled(level) {
		log.Log(level, localRemoteFilesLeftMessage,
			logger.Err(err),
			logger.Str(localRemoteRemoteField, RedactEndpoint(r.remote)),
		)
	}
}

// traceOperation is the trace line of one operation answered here, beside
// the lines of the git processes it ran.
func (r *localRepositoryRemote) traceOperation(started time.Time, arguments ...string) {
	r.traceOperationOutcome(started, nil, arguments...)
}

// traceOperationOutcome is the trace line of one operation answered here,
// with the error it answered, if any.
func (r *localRepositoryRemote) traceOperationOutcome(started time.Time, err error, arguments ...string) {
	if log := gitLogger(r.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(localRemoteOperationMessage,
			logger.Err(err),
			logger.Strs(localRemoteArgumentsField, append([]string{localRemoteDirectArgument}, arguments...)),
			logger.Duration(localRemoteDurationField, time.Since(started)),
		)
	}
}

// findReadRefusal names a setting of the repository that changes what the
// transport lists, or anything findOperationRefusal names, or answers the
// empty string.
func (r *localRepositoryRemote) findReadRefusal(ctx context.Context) (string, error) {
	if refusal, err := r.findOperationRefusal(ctx); err != nil || refusal != "" {
		return refusal, err
	}
	values, err := r.settings.resolve(ctx, r.repository)
	if err != nil {
		return "", err
	}
	for _, setting := range localRemoteReadSettings {
		if _, isSet := values[setting]; isSet {
			return fmt.Sprintf(localRemoteSettingReasonFormat, values.describeSetter(setting), setting), nil
		}
	}
	return "", nil
}

func (r *localRepositoryRemote) listHeads(ctx context.Context, pattern string) (listed []RemoteHead, err error) {
	if strings.ContainsAny(pattern, localRemoteUnsupportedPatternCharacters) {
		r.handOver(localRemoteListOperationName, fmt.Sprintf(localRemotePatternReasonFormat, pattern), false)
		return r.transport.listHeads(ctx, pattern)
	}
	refusal, err := r.findReadRefusal(ctx)
	if err != nil {
		return nil, transportError(err, r.remote, localRemoteListingOperationFormat, pattern)
	}
	if refusal != "" {
		r.handOver(localRemoteListOperationName, refusal, true)
		return r.transport.listHeads(ctx, pattern)
	}
	started := time.Now()
	defer func() { r.traceOperationOutcome(started, err, localRemoteListOperationName, pattern) }()
	heads, err := r.listHeadsFromFiles(ctx, pattern)
	if err == nil || errors.Is(err, ErrTransportLimit) {
		return heads, err
	}
	r.logFilesLeft(err)
	scanner := &remoteHeadScanner{}
	listing := &localHeadListing{patterns: []string{pattern}, scanner: scanner}
	_, err = r.repository.runStream(ctx, gitStream{stdout: listing}, append([]string{localRemoteListingCommandName,
		localRemoteListingFormat}, formatListingFilters(pattern)...)...)
	return completeLocalHeadListing(listing, err, r.remote, localRemoteListingOperationText+pattern)
}

// listHeadsFromFiles is a pattern listing read from the repository's ref
// files, bounded by the scanner an ls-remote answer goes through. ls-remote
// also prints a peeled line for a branch that holds an annotated tag, which a
// wildcard can match: the objects a wildcard listing names are typed by the
// repository's shared reader, and a tag among them, or a pattern that could
// name a peeled line itself, leaves the listing to for-each-ref.
func (r *localRepositoryRemote) listHeadsFromFiles(ctx context.Context, pattern string) ([]RemoteHead, error) {
	if strings.Contains(pattern, localRemotePeeledSuffix[:1]) {
		return nil, fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, localRemotePeeledPatternReason)
	}
	found, err := r.refFiles.listRefs(localRemoteHeadsPrefix, func(name string) bool { return isRemoteHeadPatternMatch(pattern, name) })
	if err != nil {
		return nil, err
	}
	names := sortedRefNames(found)
	if strings.ContainsRune(pattern, localRemotePatternWildcard) && len(names) > 0 {
		oids := make([]string, 0, len(names))
		for _, name := range names {
			oids = append(oids, found[name])
		}
		types, err := r.repository.readObjectTypes(ctx, oids)
		if err != nil {
			return nil, fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, err.Error())
		}
		if slices.Contains(types, localRemoteTagObjectType) {
			return nil, fmt.Errorf(refFilesReadErrorFormat, errRefFilesLeftToGit, localRemotePeeledPatternReason)
		}
	}
	scanner := &remoteHeadScanner{}
	for _, name := range names {
		if _, err := fmt.Fprintf(scanner, localRemoteHeadLineFormat, found[name], name); err != nil {
			break
		}
	}
	return completeRemoteHeadListing(scanner, nil, r.remote, localRemoteListingOperationText+pattern)
}

func (r *localRepositoryRemote) listHeadsExact(ctx context.Context, refs []string) (listed []RemoteHead, err error) {
	operation := fmt.Sprintf(localRemoteExactOperationFormat, len(refs))
	refusal, err := r.findReadRefusal(ctx)
	if err != nil {
		return nil, transportError(err, r.remote, localRemoteVerbatimOperationFormat, operation)
	}
	if refusal != "" {
		r.handOver(localRemoteListOperationName, refusal, true)
		return r.transport.listHeadsExact(ctx, refs)
	}
	started := time.Now()
	defer func() {
		r.traceOperationOutcome(started, err, append([]string{localRemoteListOperationName}, refs...)...)
	}()
	heads, err := r.listHeadsExactFromFiles(refs, operation)
	if err == nil || errors.Is(err, ErrTransportLimit) {
		return heads, err
	}
	r.logFilesLeft(err)
	scanner := &remoteHeadScanner{maxHeads: len(refs)}
	listing := &localHeadListing{patterns: refs, scanner: scanner}
	filters := make([]string, 0, len(refs)*localRemoteFiltersPerPattern)
	for _, ref := range refs {
		filters = append(filters, formatListingFilters(ref)...)
	}
	_, err = r.repository.runStream(ctx, gitStream{stdout: listing},
		append([]string{localRemoteListingCommandName, localRemoteListingFormat}, filters...)...)
	return completeLocalHeadListing(listing, err, r.remote, operation)
}

// listHeadsExactFromFiles is the exact listing read from the repository's
// ref files: every branch ls-remote's tail rule matches against a requested
// ref, bounded by the same scanner. Like ls-remote, and unlike for-each-ref,
// it lists a branch whose object the repository does not hold.
func (r *localRepositoryRemote) listHeadsExactFromFiles(refs []string, operation string) ([]RemoteHead, error) {
	found, err := r.refFiles.listRefs(localRemoteHeadsPrefix, func(name string) bool {
		return slices.ContainsFunc(refs, func(ref string) bool { return isRemoteHeadPatternMatch(ref, name) })
	})
	if err != nil {
		return nil, err
	}
	scanner := &remoteHeadScanner{maxHeads: len(refs)}
	for _, name := range sortedRefNames(found) {
		if _, err := fmt.Fprintf(scanner, localRemoteHeadLineFormat, found[name], name); err != nil {
			break
		}
	}
	return completeRemoteHeadListing(scanner, nil, r.remote, operation)
}

func completeLocalHeadListing(listing *localHeadListing, err error, remote, operation string) ([]RemoteHead, error) {
	if listing.pending.Len() != 0 && listing.scanner.err == nil && err == nil {
		err = errors.New(localRemoteMidEntryErrorText)
	}
	return completeRemoteHeadListing(listing.scanner, err, remote, operation)
}

// formatListingFilters are for-each-ref patterns that select at least every
// ref ls-remote would match against pattern. for-each-ref matches a `*` within
// one path component and ls-remote across them, so a wildcard pattern lists
// every branch; a literal one lists its ref, the refs below it, and the refs
// that end in it, which are the ones ls-remote's tail match also selects.
func formatListingFilters(pattern string) []string {
	if strings.ContainsRune(pattern, localRemotePatternWildcard) || !strings.HasPrefix(pattern, localRemoteHeadsPrefix) {
		return []string{localRemoteHeadsPrefix}
	}
	return []string{pattern, localRemoteAnyDirectoriesPrefix + pattern}
}

// localHeadListing turns `for-each-ref` lines into the lines `ls-remote
// --heads` prints for the same patterns, and hands those to the scanner that
// bounds and parses an ls-remote answer, so both strategies refuse the same
// listings for the same reasons.
type localHeadListing struct {
	patterns []string
	scanner  *remoteHeadScanner
	pending  bytes.Buffer
}

func (l *localHeadListing) Write(p []byte) (int, error) {
	consumed := len(p)
	for len(p) > 0 && l.scanner.err == nil {
		end := bytes.IndexByte(p, localRemoteLineTerminator)
		if end < 0 {
			l.pending.Write(p)
			if l.pending.Len() > MaxTreeEntryBytes {
				l.scanner.err = fmt.Errorf(localRemoteEntryLimitErrorFormat, MaxTreeEntryBytes, ErrTransportLimit)
			}
			break
		}
		l.pending.Write(p[:end])
		l.acceptLine(l.pending.String())
		l.pending.Reset()
		p = p[end+1:]
	}
	return consumed, l.scanner.err
}

// acceptLine passes one ref on as ls-remote prints it: the ref when a
// pattern matches it, and, for a ref holding an annotated tag, its peeled
// line when a pattern matches that name, which the scanner then refuses as
// ls-remote's own peeled line is refused.
func (l *localHeadListing) acceptLine(line string) {
	fields := strings.SplitN(line, localRemoteListingFieldSeparator, localRemoteListingFieldsCount)
	if len(fields) != localRemoteListingFieldsCount {
		l.scanner.err = errors.New(localRemoteMalformedEntryText)
		return
	}
	oid, objectType, ref := fields[0], fields[1], fields[2]
	if !strings.HasPrefix(ref, localRemoteHeadsPrefix) {
		return
	}
	if l.isMatch(ref) {
		_, _ = fmt.Fprintf(l.scanner, localRemoteHeadLineFormat, oid, ref)
	}
	if objectType == localRemoteTagObjectType && l.isMatch(ref+localRemotePeeledSuffix) {
		_, _ = fmt.Fprintf(l.scanner, localRemoteHeadLineFormat, oid, ref+localRemotePeeledSuffix)
	}
}

func (l *localHeadListing) isMatch(ref string) bool {
	return slices.ContainsFunc(l.patterns, func(pattern string) bool { return isRemoteHeadPatternMatch(pattern, ref) })
}

// isRemoteHeadPatternMatch is ls-remote's pattern rule: the pattern matches
// the end of the ref at a path boundary, and `*` matches any text, slashes
// included. Only `*` is special here; the callers hand any other glob to the
// transport.
func isRemoteHeadPatternMatch(pattern, ref string) bool {
	return isWildcardMatch(localRemoteTailPatternPrefix+pattern, localRemoteTailNamePrefix+ref)
}

// isWildcardMatch matches text against a pattern whose only special
// character is `*`, which matches any run of characters.
func isWildcardMatch(pattern, text string) bool {
	starPattern, starText := -1, 0
	patternIndex, textIndex := 0, 0
	for textIndex < len(text) {
		switch {
		case patternIndex < len(pattern) && pattern[patternIndex] == localRemotePatternWildcard:
			starPattern, starText = patternIndex, textIndex
			patternIndex++
		case patternIndex < len(pattern) && pattern[patternIndex] == text[textIndex]:
			patternIndex++
			textIndex++
		case starPattern >= 0:
			starText++
			patternIndex, textIndex = starPattern+1, starText
		default:
			return false
		}
	}
	for patternIndex < len(pattern) && pattern[patternIndex] == localRemotePatternWildcard {
		patternIndex++
	}
	return patternIndex == len(pattern)
}

// repositorySettings keeps the settings a repository states, each with its
// last value, until its configuration file changes or the description
// expires. The localRepositoryRemote it belongs to owns it.
type repositorySettings struct {
	// configPath is the repository's own configuration file, whose changes
	// end the description; empty is the config file of a bare repository.
	configPath  string
	mu          sync.Mutex
	describedAt time.Time
	stamp       localFileStamp
	values      settingValues
}

// settingValues are the settings git reads in a repository, names lower case
// as git prints them, each with the last value stated and where.
type settingValues map[string]settingValue

// settingValue is one setting: its last value, the empty string for a
// setting stated without one (which git reads as true), the scope that stated
// it, and every value stated, in git's order, for a setting git reads as a
// list.
type settingValue struct {
	value string
	scope string
	all   []string
}

// isFalse reports whether name is stated as false.
func (v settingValues) isFalse(name string) bool {
	setting, isSet := v[name]
	return isSet && slices.Contains(localRemoteFalseValues, strings.ToLower(setting.value))
}

// isTrue reports whether name is stated as true.
func (v settingValues) isTrue(name string) bool {
	setting, isSet := v[name]
	return isSet && slices.Contains(localRemoteTrueValues, strings.ToLower(setting.value))
}

// describeSetter is who stated a setting, as a reason says it: the
// repository for its own configuration, the scope otherwise.
func (v settingValues) describeSetter(name string) string {
	switch scope := v[name].scope; scope {
	case localRemoteLocalScope, localRemoteWorktreeScope:
		return localRemoteRepositorySubject
	default:
		return fmt.Sprintf(localRemoteScopeSubjectFormat, scope)
	}
}

// sortedSettingNames is the names of the settings in byte order, so a reason
// chosen among several is the same at every call.
func sortedSettingNames(values settingValues) []string {
	return slices.Sorted(maps.Keys(values))
}

// localFileStamp is what tells one state of a file from another without
// reading it: its size and time, or its absence.
type localFileStamp struct {
	isPresent bool
	size      int64
	modified  time.Time
}

func stampLocalFile(path string) localFileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return localFileStamp{}
	}
	return localFileStamp{isPresent: true, size: info.Size(), modified: info.ModTime()}
}

// resolve answers the settings git reads in the repository.
func (s *repositorySettings) resolve(ctx context.Context, repository *LocalGitx) (settingValues, error) {
	configPath := s.configPath
	if configPath == "" {
		configPath = filepath.Join(repository.Dir, localRemoteConfigurationFileName)
	}
	stamp := stampLocalFile(configPath)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values != nil && stamp == s.stamp && time.Since(s.describedAt) < localRemoteSettingsLifetime {
		return s.values, nil
	}
	out, err := repository.run(ctx, looseObjectStoreConfigurationCommandName, looseObjectStoreNullTerminatedFlag,
		localRemoteShowScopeFlag, looseObjectStoreListFlag)
	if err != nil {
		return nil, fmt.Errorf(localRemoteSettingsErrorFormat, repository.Dir, err)
	}
	s.describedAt, s.stamp, s.values = time.Now(), stamp, parseScopedSettings(out)
	return s.values, nil
}

// parseScopedSettings reads `git config --null --show-scope --list`: a scope
// and an entry per setting, each ended by a NUL, the entry a name and, after
// a newline, its value.
func parseScopedSettings(out string) settingValues {
	values := make(settingValues)
	fields := strings.Split(out, localRemoteScopeSeparator)
	for index := 0; index+1 < len(fields); index += localRemoteScopedFieldsCount {
		name, value, _ := strings.Cut(fields[index+1], transportObjectLineSeparatorText)
		if name != "" {
			values[name] = settingValue{value: value, scope: fields[index], all: append(values[name].all, value)}
		}
	}
	return values
}
