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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

const (
	localRemoteWorkingTreeFolderName = ".git"
	localRemoteBareAnswerText        = "true"
	localRemoteDescriptionLineCount  = 2
	localRemoteHeadsPrefix           = "refs/heads/"
	localRemotePatternWildcard       = '*'
	// localRemoteUnsupportedPatternCharacters are the glob characters of
	// ls-remote's matching this file does not repeat; a pattern holding one
	// is listed by the transport.
	localRemoteUnsupportedPatternCharacters = "?[\\"
	localRemoteTailPatternPrefix            = "*/"
	localRemoteTailNamePrefix               = "/"
	localRemoteAnyDirectoriesPrefix         = "**/"
	localRemotePeeledSuffix                 = "^{}"
	localRemoteTagObjectType                = "tag"
	localRemoteListingFormat                = "--format=%(objectname) %(objecttype) %(refname)"
	localRemoteListingFieldsCount           = 3
	localRemoteListingFieldSeparator        = " "
	localRemoteHeadLineFormat               = "%s\t%s\n"
	localRemoteGitDirectoryVariable         = "GIT_DIR"
	localRemoteNamespaceVariable            = "GIT_NAMESPACE"
	localRemoteNoLazyFetchVariable          = "GIT_NO_LAZY_FETCH=1"
	localRemoteEnvironmentSeparator         = "="
	localRemoteConfigurationFileName        = "config"
	// localRemoteSettingsLifetime ends a description of the repository's
	// settings even when its own configuration file did not change, so a
	// setting written to a user's or the system's file is honoured within it.
	localRemoteSettingsLifetime = time.Minute

	localRemoteOperationMessage   = "git operation answered in the local repository"
	localRemoteJudgedLocalMessage = "the coordination remote is a local repository: its refs and objects are " +
		"read and written there directly"
	localRemoteJudgedTransportMessage = "the coordination remote is reached through the git transport"
	localRemoteFallbackMessage        = "a coordination remote operation goes through the git transport"
	localRemoteRemoteField            = "remote"
	localRemoteRepositoryField        = "repository"
	localRemoteReasonField            = "reason"
	localRemoteOperationField         = "operation"
	localRemoteArgumentsField         = "args"
	localRemoteDurationField          = "took"
	localRemoteDirectArgument         = "direct"
	localRemoteListOperationName      = "ls-remote"

	localRemoteNotPathReason         = "it is not an absolute path"
	localRemoteNamespaceReason       = "GIT_NAMESPACE is set, which only the transport applies"
	localRemoteWorkingTreeReason     = "the repository has a working tree"
	localRemoteUnreadableReasonText  = "it is not a repository this process can open: "
	localRemoteNotBareReason         = "the repository is not bare"
	localRemoteDescriptionReasonText = "git described the repository as "
	localRemotePatternReasonFormat   = "the pattern %q uses glob characters only the transport matches"
	localRemoteSettingReasonFormat   = "the repository sets %s, which changes what the transport answers"
	localRemoteSettingsErrorFormat   = "gitx: reading the settings of %s: %w"
)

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
	environment := make([]string, 0, len(os.Environ())+localRemoteDescriptionLineCount)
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
	// session moves the repository's refs.
	session refTransactionSession
	// checkout describes the checkout a fetch writes into, once read.
	checkoutMu sync.Mutex
	checkout   *localFetchCheckout
	// version is the git version the write gate checks, once read.
	versionMu sync.Mutex
	version   string
	// reportedReason is the last fallback reason warned about, so a setting
	// that sends every operation to the transport is warned about once.
	reportedMu     sync.Mutex
	reportedReason string
}

// judgeLocalRemote opens remote as a local repository, or answers nil when
// the transport has to reach it, and says which in one debug line.
//
// The repository is found the way git's local transport finds it, path/.git
// before path; a working tree there, or a path git would only reach by adding
// a suffix, is left to the transport.
func judgeLocalRemote(ctx context.Context, c *LocalGitx, remote string) *localRepositoryRemote {
	local, reason := openLocalRemote(ctx, c, remote)
	if local == nil {
		c.Log.Debug().Str(localRemoteRemoteField, RedactEndpoint(remote)).Str(localRemoteReasonField, reason).
			Msg(localRemoteJudgedTransportMessage)
		return nil
	}
	c.Log.Debug().Str(localRemoteRemoteField, RedactEndpoint(remote)).
		Str(localRemoteRepositoryField, local.repository.Dir).Msg(localRemoteJudgedLocalMessage)
	return local
}

func openLocalRemote(ctx context.Context, c *LocalGitx, remote string) (*localRepositoryRemote, string) {
	if !isLocalRemotePath(remote) {
		return nil, localRemoteNotPathReason
	}
	if _, isSet := os.LookupEnv(localRemoteNamespaceVariable); isSet {
		return nil, localRemoteNamespaceReason
	}
	if _, err := os.Lstat(filepath.Join(remote, localRemoteWorkingTreeFolderName)); err == nil {
		return nil, localRemoteWorkingTreeReason
	}
	probe := &LocalGitx{Dir: remote, Log: c.Log, isForeignRepository: true}
	out, err := probe.run(ctx, transportResolveRevisionCommandName, "--is-bare-repository", "--absolute-git-dir")
	if err != nil {
		return nil, localRemoteUnreadableReasonText + err.Error()
	}
	lines := strings.Split(strings.TrimSpace(out), transportObjectLineSeparatorText)
	if len(lines) != localRemoteDescriptionLineCount || !filepath.IsAbs(lines[1]) {
		return nil, localRemoteDescriptionReasonText + strings.TrimSpace(out)
	}
	if lines[0] != localRemoteBareAnswerText {
		return nil, localRemoteNotBareReason
	}
	repository := &LocalGitx{Dir: lines[1], Log: c.Log, isForeignRepository: true}
	// The repository's own shared reader answers which objects it holds, and
	// is what its loose object writer requires.
	repository.RememberImmutableObjects()
	return &localRepositoryRemote{
		remote:     remote,
		repository: repository,
		transport:  gitTransportRemote{git: c, remote: remote},
		log:        c.Log,
		session:    refTransactionSession{repository: repository, log: c.Log},
	}, ""
}

// handOver logs why an operation goes through the transport: a warning the
// first time a setting or a hook of the repository is the reason, because
// an operator who wrote it may want to know, and a debug line otherwise.
func (r *localRepositoryRemote) handOver(operation, reason string, isOperatorReason bool) {
	level := zerolog.DebugLevel
	if isOperatorReason {
		r.reportedMu.Lock()
		if r.reportedReason != reason {
			level = zerolog.WarnLevel
		}
		r.reportedReason = reason
		r.reportedMu.Unlock()
	}
	r.log.WithLevel(level).Str(localRemoteRemoteField, RedactEndpoint(r.remote)).
		Str(localRemoteOperationField, operation).Str(localRemoteReasonField, reason).Msg(localRemoteFallbackMessage)
}

// traceOperation is the trace line of one operation answered here, beside
// the lines of the git processes it ran.
func (r *localRepositoryRemote) traceOperation(started time.Time, arguments ...string) {
	r.log.Trace().Strs(localRemoteArgumentsField, append([]string{localRemoteDirectArgument}, arguments...)).
		Dur(localRemoteDurationField, time.Since(started)).Msg(localRemoteOperationMessage)
}

// findReadRefusal names a setting of the repository that changes what the
// transport lists, or answers the empty string.
func (r *localRepositoryRemote) findReadRefusal(ctx context.Context) (string, error) {
	values, err := r.settings.resolve(ctx, r.repository)
	if err != nil {
		return "", err
	}
	for _, setting := range localRemoteReadSettings {
		if _, isSet := values[setting]; isSet {
			return fmt.Sprintf(localRemoteSettingReasonFormat, setting), nil
		}
	}
	return "", nil
}

func (r *localRepositoryRemote) listHeads(ctx context.Context, pattern string) ([]RemoteHead, error) {
	if strings.ContainsAny(pattern, localRemoteUnsupportedPatternCharacters) {
		r.handOver(localRemoteListOperationName, fmt.Sprintf(localRemotePatternReasonFormat, pattern), false)
		return r.transport.listHeads(ctx, pattern)
	}
	refusal, err := r.findReadRefusal(ctx)
	if err != nil {
		return nil, transportError(err, r.remote, "listing %s", pattern)
	}
	if refusal != "" {
		r.handOver(localRemoteListOperationName, refusal, true)
		return r.transport.listHeads(ctx, pattern)
	}
	started := time.Now()
	scanner := &remoteHeadScanner{}
	listing := &localHeadListing{patterns: []string{pattern}, scanner: scanner}
	_, err = r.repository.runStream(ctx, gitStream{stdout: listing}, append([]string{"for-each-ref", localRemoteListingFormat},
		formatListingFilters(pattern)...)...)
	heads, err := completeLocalHeadListing(listing, err, r.remote, "listing "+pattern)
	r.traceOperation(started, localRemoteListOperationName, pattern)
	return heads, err
}

func (r *localRepositoryRemote) listHeadsExact(ctx context.Context, refs []string) ([]RemoteHead, error) {
	operation := fmt.Sprintf("listing %d exact refs", len(refs))
	refusal, err := r.findReadRefusal(ctx)
	if err != nil {
		return nil, transportError(err, r.remote, "%s", operation)
	}
	if refusal != "" {
		r.handOver(localRemoteListOperationName, refusal, true)
		return r.transport.listHeadsExact(ctx, refs)
	}
	started := time.Now()
	scanner := &remoteHeadScanner{maxHeads: len(refs)}
	listing := &localHeadListing{patterns: refs, scanner: scanner}
	filters := make([]string, 0, len(refs)*localRemoteDescriptionLineCount)
	for _, ref := range refs {
		filters = append(filters, formatListingFilters(ref)...)
	}
	_, err = r.repository.runStream(ctx, gitStream{stdout: listing},
		append([]string{"for-each-ref", localRemoteListingFormat}, filters...)...)
	heads, err := completeLocalHeadListing(listing, err, r.remote, operation)
	r.traceOperation(started, append([]string{localRemoteListOperationName}, refs...)...)
	return heads, err
}

func completeLocalHeadListing(listing *localHeadListing, err error, remote, operation string) ([]RemoteHead, error) {
	if listing.pending.Len() != 0 && listing.scanner.err == nil && err == nil {
		err = errors.New("the local ref listing ended mid-entry")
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
		end := bytes.IndexByte(p, '\n')
		if end < 0 {
			l.pending.Write(p)
			if l.pending.Len() > MaxTreeEntryBytes {
				l.scanner.err = fmt.Errorf("gitx: a local ref entry exceeds %d bytes: %w", MaxTreeEntryBytes, ErrTransportLimit)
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
		l.scanner.err = errors.New("gitx: malformed local ref entry")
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
	values      map[string]string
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

// resolve answers the settings git reads in the repository, names lower case
// as git prints them. A setting stated without a value is true to git, and
// is answered as the empty string.
func (s *repositorySettings) resolve(ctx context.Context, repository *LocalGitx) (map[string]string, error) {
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
		looseObjectStoreListFlag)
	if err != nil {
		return nil, fmt.Errorf(localRemoteSettingsErrorFormat, repository.Dir, err)
	}
	values := make(map[string]string)
	for _, entry := range strings.Split(out, looseObjectStoreFieldTerminatorText) {
		name, value, _ := strings.Cut(entry, transportObjectLineSeparatorText)
		if name != "" {
			values[name] = value
		}
	}
	s.describedAt, s.stamp, s.values = time.Now(), stamp, values
	return values, nil
}
