// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"slices"
	"time"
)

const (
	concurrentReputationError = "concurrent private reputation updates require reconciliation"
)

// A Git-only score is scoped to one pinned project and operator. Never use
// it as an on-chain score or to grant a miner access to another project.
const (
	dailyPoints       = 5
	oneProjectCeiling = 20
	historyRetries    = 8
)

type history struct {
	Operator         string
	Completed, Score int
	Day              string
	Groups           []string
	Awarded          []string
	LastEvidence     string
}

func (h *history) credit(day, group, evidence string) bool {
	// Retain the logical tasks that earned this project's points across
	// UTC day boundaries. Their number is bounded by the score ceiling.
	if day < h.Day || slices.Contains(h.Awarded, group) {
		return false
	}
	if day != h.Day {
		h.Day = day
		h.Groups = nil
	}
	if len(h.Groups) >= dailyPoints || slices.Contains(h.Groups, group) {
		return false
	}
	h.Groups = append(h.Groups, group)
	if h.Score < oneProjectCeiling {
		h.Awarded = append(h.Awarded, group)
		h.Score++
	}
	h.Completed++
	h.LastEvidence = evidence
	return true
}

func (m *mailbox) identity() string {
	return base64.RawURLEncoding.EncodeToString(m.private.Public().(ed25519.PublicKey))
}

func (m *mailbox) history(ctx context.Context, key string) (history, string, string, error) {
	h := history{Operator: key}
	name := "history/" + digest([]byte(m.identity()+"\x00"+key))
	refs, err := m.list(ctx, m.source, name)
	if err != nil || refs[name] == "" {
		return h, name, "", err
	}
	signer, err := m.read(ctx, m.source, name, refs[name], &h)
	if err != nil || signer != m.identity() || h.Operator != key {
		return history{}, name, "", errors.Join(errors.New(badSignature), err)
	}
	return h, name, refs[name], nil
}

func (r *round) credit(ctx context.Context, key, proof string) error {
	group := digest([]byte(r.job.Run + "\x00" + r.job.Task))
	day := time.Now().UTC().Format(time.DateOnly)
	for range historyRetries {
		h, name, head, err := r.history(ctx, key)
		if err != nil {
			return err
		}
		if !h.credit(day, group, proof) {
			return nil
		}
		if _, err = r.appendSigned(ctx, r.source, name, head, h); err == nil {
			r.log.Info().Int("reputation", h.Score).Str("miner", key).Msg("recorded private miner reputation")
			return nil
		}
		refs, readErr := r.list(ctx, r.source, name)
		if readErr != nil || refs[name] == head {
			return errors.Join(err, readErr)
		}
	}
	return errors.New(concurrentReputationError)
}
