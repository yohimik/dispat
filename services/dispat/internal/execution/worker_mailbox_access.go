// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "context"

const (
	// workerMailboxAccessLogField names on the worker started line how the
	// mailbox is reached, so an operator sees it without debug lines.
	workerMailboxAccessLogField = "mailboxAccess"
	workerMailboxInPlaceText    = "in place"
	workerMailboxTransportText  = "git transport"
)

// mailboxAccessx is a mailbox that can say how this process reaches it.
type mailboxAccessx interface {
	isReadInPlace(ctx context.Context) bool
}

// isReadInPlace reports whether this process reads and writes the mailbox's
// repository in place rather than through the git transport.
func (m *GitMailbox) isReadInPlace(ctx context.Context) bool {
	return m.plumbing != nil && m.plumbing.IsRemoteReadInPlace(ctx, m.endpoint)
}

// resolveMailboxAccess answers how this process reaches mailbox, or false
// for a mailbox that cannot say.
func resolveMailboxAccess(ctx context.Context, mailbox mailboxx) (string, bool) {
	access, isAccessx := mailbox.(mailboxAccessx)
	if !isAccessx {
		return "", false
	}
	if access.isReadInPlace(ctx) {
		return workerMailboxInPlaceText, true
	}
	return workerMailboxTransportText, true
}
