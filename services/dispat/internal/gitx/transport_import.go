// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
)

// ImportCommitFrom copies the exact commit and its reachable object closure
// from a local source repository into this object store without creating a
// ref in either repository. A carried assignment can then name that commit as
// a secondary parent, so its one task-branch push transports the snapshot or
// admitted local result without a runtime snapshot/relay branch.
//
// Git's object id proves the bytes were preserved: an import that does not
// leave this store holding the requested commit is an error. The caller's
// context bounds the fetch; the object's reachable history is transferred as
// required by Git and is not truncated at a guessed depth.
func (c *LocalGitx) ImportCommitFrom(ctx context.Context, sourceRepoPath, oid string) error {
	return c.importCommit(ctx, commitImport{source: sourceRepoPath, oid: oid})
}

// The options of a fetch into a private store that lives for one read: the
// objects stay the one pack the source sent, nothing of it is flushed to the
// disk, and no maintenance runs.
const (
	transportImportConfigOption   = "-c"
	transportImportKeepPackConfig = "fetch.unpackLimit=1"
	// transportImportNoFlushConfig flushes nothing a fetch writes. It is
	// given only to the one fetch into a new private folder that this process
	// reads once and removes, and that no later process reads, so a crash
	// loses nothing anybody needs. Git before 2.36 ignores the key.
	transportImportNoFlushConfig = "core.fsync=none"
)

// ImportCommitAsPackFrom is ImportCommitFrom for a private, short-lived store.
//
// A fetch of fewer objects than Git's unpack limit writes each object as a
// loose file of its own: for a planning snapshot that is a few hundred files
// and fan-out folders, most of the import's time. Here the objects stay the
// one indexed pack the source sent, which holds the same objects under the
// same ids, and the fetch starts no automatic maintenance in a store nobody
// keeps. A long-lived store keeps ImportCommitFrom: a pack per import would
// pile up there.
//
// Git flushes a fetched pack and its index to the disk by default. The store
// is removed when its one read ends and a crash loses nothing anybody needs,
// so its pack is not flushed: a flush waits for the disk and buys this store
// nothing.
func (c *LocalGitx) ImportCommitAsPackFrom(ctx context.Context, sourceRepoPath, oid string) error {
	options := append([]string{transportImportConfigOption, transportImportKeepPackConfig,
		transportImportConfigOption, transportImportNoFlushConfig},
		automaticMaintenanceOffOptions...)
	return c.importCommit(ctx, commitImport{source: sourceRepoPath, oid: oid, options: options})
}

// commitImport is one commit fetched from a local source repository, with the
// configuration options its fetch runs under.
type commitImport struct {
	source  string
	oid     string
	options []string
}

func (c *LocalGitx) importCommit(ctx context.Context, request commitImport) error {
	sourceRepoPath, oid := request.source, request.oid
	if !transportOID(oid) {
		return fmt.Errorf("gitx: invalid source commit object id")
	}
	if !filepath.IsAbs(sourceRepoPath) {
		return fmt.Errorf("gitx: source repository path must be absolute")
	}
	// A source at this store's own folder is this store: its shared reader
	// answers for both, without a process for either question.
	source := c
	if !c.isAtFolder(sourceRepoPath) {
		source = &LocalGitx{Dir: sourceRepoPath, Log: c.Log}
	}
	if !source.holdsCommit(ctx, oid) {
		return fmt.Errorf("gitx: source repository does not hold commit %s: %w", oid, ErrCommitNotOnRef)
	}
	if c.holdsCommit(ctx, oid) {
		return nil
	}
	fetch := append(slices.Clone(request.options), "fetch", "--no-tags", "--no-write-fetch-head", "--", sourceRepoPath, oid)
	if _, err := c.run(ctx, fetch...); err != nil {
		return fmt.Errorf("gitx: importing commit %s from %s: %w", oid, sourceRepoPath, err)
	}
	if !c.holdsCommit(ctx, oid) {
		return fmt.Errorf("gitx: imported commit %s is unavailable: %w", oid, ErrCommitNotOnRef)
	}
	return nil
}

// holdsCommit reports whether the store holds the exact commit oid: on the
// shared reader when it answers, through `rev-parse <oid>^{commit}` otherwise.
func (c *LocalGitx) holdsCommit(ctx context.Context, oid string) bool {
	if kind, isAnswered := c.sharedObjectType(ctx, oid); isAnswered {
		return kind == transportCommitObjectTypeName
	}
	resolved, err := c.ResolveCommit(ctx, oid)
	return err == nil && resolved == oid
}

// isAtFolder reports whether this store's folder is the absolute folder dir,
// spelled the same way once both are cleaned.
func (c *LocalGitx) isAtFolder(dir string) bool {
	own, err := filepath.Abs(c.Dir)
	return err == nil && own == filepath.Clean(dir)
}
