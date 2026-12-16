// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"path/filepath"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// mailboxStoreRefsSlotCount is how many writers of one store's transport refs
// may run at once.
const mailboxStoreRefsSlotCount = 1

// mailboxStoreRefs holds one transport-ref semaphore per local object store
// in this process.
//
// Git updates a fetched ref with a compare-and-swap against the value it read
// when the fetch began, so two fetches of the same branch into the same store
// fail with "cannot lock ref" when they overlap and the branch moved between
// them. One process can hold several mailboxes on one store: an
// interpretation first node opens its own run mailbox on the repository its
// coordinator already fetches into. The semaphore therefore belongs to the
// store, not to the mailbox.
var mailboxStoreRefs sync.Map

// mailboxStoreRefsFor answers the semaphore every mailbox of this store
// shares. A mailbox without a store writes no transport ref and gets one of
// its own.
func mailboxStoreRefsFor(store *gitx.LocalGitx) chan struct{} {
	if store == nil {
		return make(chan struct{}, mailboxStoreRefsSlotCount)
	}
	key := store.Dir
	if absolute, err := filepath.Abs(store.Dir); err == nil {
		key = absolute
	}
	refs, _ := mailboxStoreRefs.LoadOrStore(filepath.Clean(key), make(chan struct{}, mailboxStoreRefsSlotCount))
	return refs.(chan struct{})
}
