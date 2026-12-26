// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package ccme

import (
	"testing"
)

func TestReleaseDirectivesDistinguishHoldsWordsAndTransitions(t *testing.T) {
	const (
		exact      = "exact"
		none       = "none"
		auto       = "auto"
		invalid    = "invalid"
		badKind    = ReleaseAsKind(-1)
		from       = "alpha"
		to         = "beta"
		transition = "alpha>beta"
		wildcard   = "*"
	)
	for kind, word := range map[ReleaseAsKind]string{ReleaseAsExact: exact, ReleaseAsNone: none, ReleaseAsAuto: auto, badKind: invalid} {
		if kind.String() != word || kind.IsHold() != (kind == ReleaseAsNone) {
			t.Errorf("directive %d gave %q, hold %v", kind, kind.String(), kind.IsHold())
		}
	}
	for _, raw := range []string{ChannelInherit, ChannelNone} {
		value := configChannelValue(raw)
		if !value.IsWord() || value.String() != raw {
			t.Errorf("channel %q became %+v", raw, value)
		}
	}
	value := ChannelValue{From: from, To: to}
	if value.IsWord() || value.String() != transition {
		t.Errorf("transition became %q", value)
	}
	target := CorrectionTarget{All: true, Raw: wildcard}
	if !target.IsWildcard() || target.String() != wildcard || (CorrectionTarget{}).IsWildcard() {
		t.Errorf("unexpected correction %q", target)
	}
}
