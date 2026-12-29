// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	looseObjectStoreConfigurationCommandName = "config"
	looseObjectStoreListFlag                 = "--list"
	looseObjectStoreNamesOnlyFlag            = "--name-only"
	looseObjectStoreNullTerminatedFlag       = "--null"
	looseObjectStoreFieldTerminatorText      = "\x00"
	looseObjectStoreAbsolutePathFlag         = "--path-format=absolute"
	looseObjectStoreFormatFlag               = "--show-object-format"
	looseObjectStorePathFlag                 = "--git-path"
	looseObjectStoreFolderName               = "objects"
	looseObjectStoreParentFolderName         = ".."
	looseObjectStoreOutsideCacheText         = "the node's cache writes its objects through git: its object store is not inside its folder"
	looseObjectStoreOutsideErrorFormat       = "%s is not inside %s"
	looseObjectStoreExtensionPrefix          = "extensions."
	looseObjectStoreDescriptionLineCount     = 2
	looseObjectStoreFormatLineIndex          = 0
	looseObjectStoreDirectoryLineIndex       = 1
	looseObjectStoreLinuxPlatformName        = "linux"
	looseObjectStoreMacPlatformName          = "darwin"
	// looseObjectStoreConfigurationVariable has `git config` read one named
	// file and nothing else, while every other git command ignores it.
	looseObjectStoreConfigurationVariable = "GIT_CONFIG"

	// The releases of git whose default syncs no loose object on Linux and
	// macOS, as the source of each of them states it.
	looseObjectStoreGitMajorVersion        = 2
	looseObjectStoreGitMinimumMinorVersion = 31
	looseObjectStoreGitMaximumMinorVersion = 56
	looseObjectStoreGitVersionFormat       = "git version %d.%d"
	looseObjectStoreGitVersionNumbersCount = 2
	looseObjectStoreNoVersionText          = ""

	// looseObjectStoreDescriptionLifetime ends a description, because a
	// worker keeps one handle for days: a setting or a git that changed is
	// honoured by the first message after it. A busy node writes many
	// messages a minute, so describing the store once a minute costs it next
	// to nothing, and a minute is a delay an operator who turns syncing on
	// can wait for without restarting the node.
	looseObjectStoreDescriptionLifetime = time.Minute

	looseObjectStorePlatformErrorFormat    = "%w: the rules for object files on %s are git's own"
	looseObjectStoreSettingErrorFormat     = "%w: the setting %s of %s decides how git writes objects"
	looseObjectStoreReaderErrorFormat      = "%w: %s keeps no shared object reader to check the objects a message names"
	looseObjectStoreUnreadableErrorFormat  = "%w: the object store of %s could not be described: %w"
	looseObjectStoreDescriptionErrorFormat = "%w: git described the object store of %s as %q"
	looseObjectStoreVariableErrorFormat    = "%w: %s names the one configuration file git config reads, so the settings of %s are unknown"
	looseObjectStoreVersionErrorFormat     = "%w: what %q syncs by default is not verified, only git 2.%d to 2.%d is"
	looseObjectStoreNoVersionErrorText     = "git did not state its version"
	looseObjectStoreVerifiedRangeFormat    = "2.%d-2.%d"
)

const (
	// looseObjectStoreNewerGitMessage is the warning of a store whose git is
	// newer than the releases verified: it is a lasting choice an operator
	// does not make, and costs every message and copy a git process.
	looseObjectStoreNewerGitMessage = "git is newer than the releases dispat writes objects for in place: " +
		"messages and copied objects are written by git processes, which is slower"
	looseObjectStoreGitLogField      = "git"
	looseObjectStoreVerifiedLogField = "verified"
	looseObjectStoreDirLogField      = "dir"
)

// looseObjectStoreWriteSettings are the settings that change how git stores an
// object: what it syncs and how, the permissions, the compression, and
// whether it links or renames the finished file. A store that states any of
// them, or an extension beyond the ones below, is written by git alone, so no
// store is ever synced less, or shared less, than its configuration says.
// Without them no verified git syncs a loose object on Linux and macOS.
var looseObjectStoreWriteSettings = []string{
	"core.compression",
	"core.createobject",
	"core.fsync",
	"core.fsyncmethod",
	"core.fsyncobjectfiles",
	"core.loosecompression",
	"core.sharedrepository",
}

// looseObjectStoreKnownExtensions change nothing about a loose object but its
// hash, which the store's description states.
var looseObjectStoreKnownExtensions = []string{
	"extensions.objectformat",
	"extensions.refstorage",
	"extensions.worktreeconfig",
}

// looseObjectStoreHolder keeps the description of one store until it expires.
// The LocalGitx it belongs to owns it; it holds one value.
type looseObjectStoreHolder struct {
	mu          sync.Mutex
	describedAt time.Time
	store       looseObjectStore
	declined    error
	// reportedReason is the last reason given for leaving the store to git.
	reportedReason string
	// warnedVersion is the newer git last warned about, so a store warns
	// once and its later descriptions do not.
	warnedVersion string
}

// looseObjectStoreNewerGitError declines a store whose git is newer than the
// releases whose default syncing is verified.
type looseObjectStoreNewerGitError struct {
	version string
}

func (e looseObjectStoreNewerGitError) Error() string {
	return fmt.Errorf(looseObjectStoreVersionErrorFormat, errObjectWriteLeftToGit, e.version,
		looseObjectStoreGitMinimumMinorVersion, looseObjectStoreGitMaximumMinorVersion).Error()
}

func (e looseObjectStoreNewerGitError) Unwrap() error {
	return errObjectWriteLeftToGit
}

// looseObjectStore is where a repository keeps its loose objects and the hash
// that names them.
type looseObjectStore struct {
	directory string
	format    string
	// isInsideRepository is a store in the repository's own folder. A
	// GIT_DIR or GIT_OBJECT_DIRECTORY in the environment can name another.
	isInsideRepository bool
}

// preferredObjectWriter is the loose object writer of this store, or a writer
// that declines everything when only git may write here.
func (c *LocalGitx) preferredObjectWriter(ctx context.Context) transportObjectWritable {
	if !c.IsObjectReaderShared() {
		return declinedObjectWriter{reason: fmt.Errorf(looseObjectStoreReaderErrorFormat, errObjectWriteLeftToGit, c.Dir)}
	}
	store, err := c.looseObjects.resolve(ctx, c)
	if err != nil {
		return declinedObjectWriter{reason: err}
	}
	return newLooseObjectWriter(looseObjectWriterOptions{store: store, objects: c, log: c.Log,
		isDispensable: c.isDispensableCache && store.isInsideRepository})
}

// MarkDispensableCache makes this repository a node's own cache: a cache that
// is validated against the whole identity of what it holds, and that holds
// nothing a run recovers from. A loose object file in it that is not the
// whole object its name states is replaced by the object the next write
// brings, where git would keep the file and fail. Call it before the handle
// is first used. The node's git runs in the node's environment, so a GIT_DIR
// or GIT_OBJECT_DIRECTORY there names the store git uses for the cache; the
// mark covers only a store inside the cache's own folder.
func (c *LocalGitx) MarkDispensableCache() {
	c.isDispensableCache = true
}

// IsDispensableCache reports whether this repository is a node's own cache
// (see MarkDispensableCache).
func (c *LocalGitx) IsDispensableCache() bool {
	return c.isDispensableCache
}

// resolve describes the store when it has no description young enough. One
// git could not give is asked for again by the next write.
func (h *looseObjectStoreHolder) resolve(ctx context.Context, git *LocalGitx) (looseObjectStore, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Since(h.describedAt) < looseObjectStoreDescriptionLifetime {
		return h.store, h.declined
	}
	store, declined, err := describeLooseObjectStore(ctx, git)
	if err != nil {
		return looseObjectStore{}, fmt.Errorf(looseObjectStoreUnreadableErrorFormat, errObjectWriteLeftToGit, git.Dir, err)
	}
	h.describedAt, h.store, h.declined = time.Now(), store, declined
	h.warnNewerGit(git, declined)
	return store, declined
}

// warnNewerGit warns, once per store and git, that a git newer than the
// releases verified leaves every object write to git processes. Each write
// then still logs its reason at debug the first time and trace after.
func (h *looseObjectStoreHolder) warnNewerGit(git *LocalGitx, declined error) {
	var newer looseObjectStoreNewerGitError
	if !errors.As(declined, &newer) || h.warnedVersion == newer.version {
		return
	}
	h.warnedVersion = newer.version
	if log := gitLogger(git.Log, logger.LevelWarn); log.IsEnabled(logger.LevelWarn) {
		log.Warn(looseObjectStoreNewerGitMessage,
			logger.Str(looseObjectStoreGitLogField, newer.version),
			logger.Str(looseObjectStoreVerifiedLogField, fmt.Sprintf(looseObjectStoreVerifiedRangeFormat,
				looseObjectStoreGitMinimumMinorVersion, looseObjectStoreGitMaximumMinorVersion)),
			logger.Str(looseObjectStoreDirLogField, git.Dir),
		)
	}
}

// resolveDeclineLevel is the level a store's reason is logged at: every message
// written to such a store has the same one, so only the first is a decision.
func (h *looseObjectStoreHolder) resolveDeclineLevel(reason string) logger.Level {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reportedReason == reason {
		return logger.LevelTrace
	}
	h.reportedReason = reason
	return logger.LevelDebug
}

// describeLooseObjectStore answers the store, or why only git may write it.
func describeLooseObjectStore(ctx context.Context, git *LocalGitx) (store looseObjectStore, declined, err error) {
	if !isLooseObjectPlatform(runtime.GOOS) {
		return looseObjectStore{}, fmt.Errorf(looseObjectStorePlatformErrorFormat, errObjectWriteLeftToGit, runtime.GOOS), nil
	}
	if _, isSet := os.LookupEnv(looseObjectStoreConfigurationVariable); isSet {
		return looseObjectStore{}, operatorStatedError{err: fmt.Errorf(looseObjectStoreVariableErrorFormat,
			errObjectWriteLeftToGit, looseObjectStoreConfigurationVariable, git.Dir)}, nil
	}
	version := git.GitVersion(ctx)
	if version == looseObjectStoreNoVersionText {
		return looseObjectStore{}, nil, errors.New(looseObjectStoreNoVersionErrorText)
	}
	if isLooseObjectGitNewer(version) {
		return looseObjectStore{}, looseObjectStoreNewerGitError{version: version}, nil
	}
	if !isLooseObjectGitVersion(version) {
		return looseObjectStore{}, fmt.Errorf(looseObjectStoreVersionErrorFormat, errObjectWriteLeftToGit, version,
			looseObjectStoreGitMinimumMinorVersion, looseObjectStoreGitMaximumMinorVersion), nil
	}
	settings, err := git.run(ctx, looseObjectStoreConfigurationCommandName, looseObjectStoreNullTerminatedFlag,
		looseObjectStoreNamesOnlyFlag, looseObjectStoreListFlag)
	if err != nil {
		return looseObjectStore{}, nil, err
	}
	for _, setting := range strings.Split(settings, looseObjectStoreFieldTerminatorText) {
		if isLooseObjectStoreSettingLeftToGit(setting) {
			return looseObjectStore{}, operatorStatedError{err: fmt.Errorf(looseObjectStoreSettingErrorFormat,
				errObjectWriteLeftToGit, setting, git.Dir)}, nil
		}
	}
	// Git answers both questions itself, so a linked worktree, a bare store
	// and GIT_OBJECT_DIRECTORY are read by git's rules.
	description, err := git.run(ctx, transportResolveRevisionCommandName, looseObjectStoreAbsolutePathFlag,
		looseObjectStoreFormatFlag, looseObjectStorePathFlag, looseObjectStoreFolderName)
	if err != nil {
		return looseObjectStore{}, nil, err
	}
	store, isRead := parseLooseObjectStore(description)
	if !isRead {
		return looseObjectStore{}, fmt.Errorf(looseObjectStoreDescriptionErrorFormat, errObjectWriteLeftToGit, git.Dir, description), nil
	}
	objectFormats.Store(git.Dir, store.format)
	insideErr := checkPathInside(store.directory, git.Dir)
	store.isInsideRepository = insideErr == nil
	if git.isDispensableCache && insideErr != nil {
		if log := gitLogger(git.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(looseObjectStoreOutsideCacheText,
				logger.Err(insideErr),
				logger.Str(looseObjectStoreDirLogField, store.directory),
			)
		}
	}
	return store, nil, nil
}

// checkPathInside answers nil when path is folder or inside it, once both
// are absolute and their links resolved, and otherwise answers why not. A
// relative folder is read against the working directory, as git reads it.
func checkPathInside(path, folder string) error {
	resolvedPath, err := resolvePathLinks(path)
	if err != nil {
		return err
	}
	resolvedFolder, err := resolvePathLinks(folder)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(resolvedFolder, resolvedPath)
	if err != nil {
		return err
	}
	if relative == looseObjectStoreParentFolderName ||
		strings.HasPrefix(relative, looseObjectStoreParentFolderName+string(filepath.Separator)) {
		return fmt.Errorf(looseObjectStoreOutsideErrorFormat, resolvedPath, resolvedFolder)
	}
	return nil
}

// resolvePathLinks answers path as an absolute path with its links resolved.
func resolvePathLinks(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

// operatorStatedError is a reason to leave objects to git that an operator
// stated: a setting of the store, GIT_CONFIG, or an unpack limit. An
// operation handed to the transport for it is warned about once, since the
// operator may not know it sends every write there.
type operatorStatedError struct {
	err error
}

func (e operatorStatedError) Error() string { return e.err.Error() }

func (e operatorStatedError) Unwrap() error { return e.err }

// isOperatorStated reports whether err is, or wraps, a reason an operator
// stated.
func isOperatorStated(err error) bool {
	var stated operatorStatedError
	return errors.As(err, &stated)
}

// isLooseObjectPlatform reports whether this process may write object files on
// an operating system. Windows is left to git: git syncs loose objects there
// by default, and retries a rename over a file another process has open.
func isLooseObjectPlatform(operatingSystem string) bool {
	return operatingSystem == looseObjectStoreLinuxPlatformName || operatingSystem == looseObjectStoreMacPlatformName
}

// isLooseObjectGitVersion reports whether the syncing a git does by default is
// verified. Vendors append their own words to the version.
func isLooseObjectGitVersion(version string) bool {
	var major, minor int
	read, _ := fmt.Sscanf(version, looseObjectStoreGitVersionFormat, &major, &minor)
	return read == looseObjectStoreGitVersionNumbersCount && major == looseObjectStoreGitMajorVersion &&
		minor >= looseObjectStoreGitMinimumMinorVersion && minor <= looseObjectStoreGitMaximumMinorVersion
}

// isLooseObjectGitNewer reports whether a git is newer than the releases
// verified: a release after them may change what it syncs by default.
func isLooseObjectGitNewer(version string) bool {
	var major, minor int
	read, _ := fmt.Sscanf(version, looseObjectStoreGitVersionFormat, &major, &minor)
	if read != looseObjectStoreGitVersionNumbersCount {
		return false
	}
	return major > looseObjectStoreGitMajorVersion ||
		major == looseObjectStoreGitMajorVersion && minor > looseObjectStoreGitMaximumMinorVersion
}

func isLooseObjectStoreSettingLeftToGit(setting string) bool {
	if strings.HasPrefix(setting, looseObjectStoreExtensionPrefix) {
		return !slices.Contains(looseObjectStoreKnownExtensions, setting)
	}
	return slices.Contains(looseObjectStoreWriteSettings, setting)
}

func parseLooseObjectStore(description string) (looseObjectStore, bool) {
	lines := strings.Split(strings.TrimSuffix(description, transportObjectLineSeparatorText), transportObjectLineSeparatorText)
	if len(lines) != looseObjectStoreDescriptionLineCount {
		return looseObjectStore{}, false
	}
	store := looseObjectStore{directory: lines[looseObjectStoreDirectoryLineIndex], format: lines[looseObjectStoreFormatLineIndex]}
	isKnownFormat := store.format == transportObjectFormatSHA1 || store.format == transportObjectFormatSHA256
	return store, isKnownFormat && filepath.IsAbs(store.directory)
}

// readObjectTypes answers the type of each object on the store's batch
// reader, and transportAbsentObjectText for one the store does not hold.
func (c *LocalGitx) readObjectTypes(ctx context.Context, oids []string) ([]string, error) {
	var types []string
	err := c.UseObjectReader(ctx, func(reader *ObjectReader) error {
		var err error
		types, err = reader.readObjectTypes(oids)
		return err
	})
	return types, err
}

// objectTypeRequestMaximumCount bounds the ids asked for before their answers
// are read: together they fit any pipe, so asking never waits for git.
const objectTypeRequestMaximumCount = 32

const (
	objectTypeRequestErrorFormat = "gitx: asking the object reader for %d objects: %w"
	objectTypeSizeErrorFormat    = "gitx: the object %s is %d bytes, at most %d are read past: %w"
	objectTypeContentErrorFormat = "gitx: reading past the object %s: %w"
	objectTypeEndErrorFormat     = "gitx: the object %s has no terminating newline"
)

// readObjectTypes asks for several objects at once and reads past their
// content, so a message's objects cost one exchange with the reader.
func (r *ObjectReader) readObjectTypes(oids []string) ([]string, error) {
	types := make([]string, 0, len(oids))
	for chunk := range slices.Chunk(oids, objectTypeRequestMaximumCount) {
		request := strings.Join(chunk, transportObjectLineSeparatorText) + transportObjectLineSeparatorText
		if err := r.send(request); err != nil {
			r.isBroken = true
			return nil, fmt.Errorf(objectTypeRequestErrorFormat, len(chunk), err)
		}
		for _, oid := range chunk {
			objectType, err := r.readPastObject(oid)
			if err != nil {
				// The answers of the rest of the chunk are still in the pipe.
				r.isBroken = true
				return nil, err
			}
			types = append(types, objectType)
		}
	}
	return types, nil
}

// readPastObject answers the type of the next object, or
// transportAbsentObjectText when the store does not hold it.
func (r *ObjectReader) readPastObject(oid string) (string, error) {
	objectType, size, err := r.readAnswerHeader(oid)
	if errors.Is(err, ErrObjectMissing) {
		return transportAbsentObjectText, nil
	}
	if err != nil {
		return transportAbsentObjectText, err
	}
	if size > transportTreeReadMaximumBytes {
		return transportAbsentObjectText, fmt.Errorf(objectTypeSizeErrorFormat, oid, size, transportTreeReadMaximumBytes, ErrTransportLimit)
	}
	if _, err := r.stdout.Discard(int(size)); err != nil {
		return transportAbsentObjectText, fmt.Errorf(objectTypeContentErrorFormat, oid, err)
	}
	ending, err := r.stdout.ReadByte()
	if err != nil {
		return transportAbsentObjectText, fmt.Errorf(objectTypeContentErrorFormat, oid, err)
	}
	if ending != transportObjectHeaderLineDelimiterByte {
		return transportAbsentObjectText, fmt.Errorf(objectTypeEndErrorFormat, oid)
	}
	return objectType, nil
}
