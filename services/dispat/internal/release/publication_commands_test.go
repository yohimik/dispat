// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// recordedPublicationCommands records what a publication command observer
// is told.
type recordedPublicationCommands struct {
	mu   sync.Mutex
	told []string
}

func (o *recordedPublicationCommands) PublicationCommandStarted(rel *plan.Release) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.told = append(o.told, "started "+rel.Pkg.Name)
}

func (o *recordedPublicationCommands) PublicationCommandEnded(_ context.Context, rel *plan.Release) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.told = append(o.told, "ended "+rel.Pkg.Name)
}

// TestPublicationCommandEndIsToldWhenItsCommandPanics: the end of a
// publication command is told however the command ends, a panic included,
// so the command's window does not stay open and keep its folder in every
// later capture.
func TestPublicationCommandEndIsToldWhenItsCommandPanics(t *testing.T) {
	p := mkPlan(planSpec{Names: []string{"a"}})
	runner := &fakeRunner{guard: func(dir, command string) {
		if command == "publish" {
			panic("the publication command broke")
		}
	}}
	r := newRunFor(p, map[string]bool{"a": true}, runner)
	observer := &recordedPublicationCommands{}
	r.PublicationCommands = observer
	tc := &taskCtx{run: r, t: task{"a", taskPublish, ""}, rel: p.Releases["a"], log: r.runLog}

	require.PanicsWithValue(t, "the publication command broke", func() {
		_ = tc.runStageCommands(context.Background(), Stage{Name: "publish", IsAuthorized: true}, taskPublish,
			[]string{"publish"})
	})

	assert.Equal(t, []string{"started a", "ended a"}, observer.told)
}
