// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	// looseObjectFanOutFolders is how many folders a store spreads its loose
	// objects over: one per first byte of the name.
	looseObjectFanOutFolders = 256
	looseObjectFanOutFormat  = "%02x"
)

// MakeObjectFolders creates the loose object folders that this handle's
// store, and the store of each remote that is a repository on this machine,
// does not have yet, in the store's own objects directory. A fresh clone
// keeps its objects in a pack and has none of them, so otherwise the first
// object of each folder written in a run pays for creating it. A store only
// git may write, a remote reached through the transport, and a local remote
// the object copy would not write into (findWriteRefusal: an address
// rewrite, a namespace, another owner, a hook or setting) are left alone.
// It answers how many folders it made; it stops at the first folder it
// cannot make, and when ctx ends.
func (c *LocalGitx) MakeObjectFolders(ctx context.Context, remotes ...string) (int, error) {
	stores := []*LocalGitx{c}
	for _, remote := range remotes {
		local, isLocal := c.resolveRemote(ctx, remote).(*localRepositoryRemote)
		if !isLocal {
			continue
		}
		if refusal, _ := local.findWriteRefusal(ctx, false); refusal != "" {
			continue
		}
		stores = append(stores, local.repository)
	}
	made := 0
	for _, store := range stores {
		writer, isLoose := store.preferredObjectWriter(ctx).(*looseObjectWriter)
		if !isLoose {
			continue
		}
		count, err := makeLooseObjectFolders(ctx, writer.store.directory)
		made += count
		if err != nil {
			return made, err
		}
	}
	return made, nil
}

// makeLooseObjectFolders creates the missing fan-out folders of one objects
// directory, which must exist: a store that is gone is not made again.
func makeLooseObjectFolders(ctx context.Context, directory string) (int, error) {
	made := 0
	for index := range looseObjectFanOutFolders {
		if err := ctx.Err(); err != nil {
			return made, err
		}
		err := os.Mkdir(filepath.Join(directory, fmt.Sprintf(looseObjectFanOutFormat, index)), looseObjectFolderMode)
		switch {
		case err == nil:
			made++
		case !errors.Is(err, fs.ErrExist):
			return made, err
		}
	}
	return made, nil
}
