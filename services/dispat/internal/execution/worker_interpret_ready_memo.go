// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "strings"

const readyFramePredecessorSeparator = ","

// readyFrameKey names one ready frame by everything a pinned task's
// derivation reads: the task and attempt, the digest of its signed
// predecessor finality, and the exact predecessor result identities.
type readyFrameKey struct {
	task         string
	attempt      int
	inputsDigest string
	predecessors string
}

// readyFrameMemo keeps, within one run on one node, the ready frames derived
// for pinned tasks. After a stale refusal the node proposes the same task at
// the next ledger epoch; its frame would be derived from the same immutable,
// content-addressed inputs again, which cost one read of the signed ledger
// and of every Result accepted since the last read. The frame is still
// checked against the selected task before every proposal, and the first
// node still compares its own derivation with the proposal's digest.
type readyFrameMemo struct {
	frames map[readyFrameKey]InterpretedReadyFrame
}

// formatReadyFrameKey answers the key of a frame and whether it may be kept:
// only a pinned task of a run whose frames are fully determined by that key.
func formatReadyFrameKey(options interpretedReadyFrameOptions) (readyFrameKey, bool) {
	key := readyFrameKey{task: options.selected.Spec.Task, attempt: options.selected.Attempt,
		inputsDigest: options.inputsDigest,
		predecessors: strings.Join(options.identity.PredecessorResultOIDs, readyFramePredecessorSeparator)}
	return key, options.run.interpreted.IsReadyFrameReusable && options.selected.Spec.IsInputIdentityPinned() &&
		options.identity.PreparedInputOID == choreographyBindingMissingOID
}

func (m *readyFrameMemo) find(key readyFrameKey, isReusable bool) (InterpretedReadyFrame, bool) {
	if !isReusable {
		return InterpretedReadyFrame{}, false
	}
	frame, found := m.frames[key]
	return frame, found
}

func (m *readyFrameMemo) remember(key readyFrameKey, isReusable bool, frame InterpretedReadyFrame) {
	if !isReusable {
		return
	}
	if m.frames == nil {
		m.frames = make(map[readyFrameKey]InterpretedReadyFrame)
	}
	m.frames[key] = frame
}
