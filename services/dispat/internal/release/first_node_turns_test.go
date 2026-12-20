// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// firstNodeClaims is the order in which a first node's own frames and its
// publications took their claims, by task ID.
type firstNodeClaims struct {
	mu  sync.Mutex
	ids []string
}

func (c *firstNodeClaims) claim(taskID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ids = append(c.ids, taskID)
}

func (c *firstNodeClaims) order() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.ids)
}

// newFirstNodePublicationRun is a compiled-shaped run on a first node of
// capacity one: a provider whose build is delegated and quick, and
// firstNodeFrameCount consumers whose version frames, with no script, are
// ready from the start. The provider's publication becomes ready while most
// of those frames still wait for the node's slot.
func newFirstNodePublicationRun() (*Executor, *plan.Plan, *firstNodeClaims) {
	names := []string{firstNodeProviderName}
	deps := make(map[string][]string, firstNodeFrameCount)
	for index := range firstNodeFrameCount {
		name := fmt.Sprintf("p%d", index)
		names = append(names, name)
		deps[name] = []string{firstNodeProviderName}
	}
	p := mkPlan(planSpec{Names: names, Deps: deps})
	claims := &firstNodeClaims{}
	slot := &pollingNodeSlot{versions: make(map[string]bool)}
	e := newExecutor(execSpec{Runner: &fakeRunner{delay: firstNodeFrameDuration}, Tagger: &fakeTagger{},
		Changelog: &fakeChangelog{}, Build: firstNodeFrameCount, Publish: 1})
	e.Remote = &fakeRemote{}
	e.BeginFirstOnlyTask = func(_ context.Context, taskID string) (func(context.Context, bool, PackageOutcome) error, error) {
		claims.claim(taskID)
		// A signed claim takes a while; the frame holds the slot meanwhile.
		time.Sleep(firstNodeFrameDuration)
		return func(context.Context, bool, PackageOutcome) error { return nil }, nil
	}
	e.BlockFirstOnlyTask = func(context.Context, string, string, PackageOutcome) error { return nil }
	e.BeginLocalAuthorityTask = func(_ context.Context, taskID string) error {
		claims.claim(taskID)
		return nil
	}
	e.BlockLocalAuthorityTask = func(context.Context, string, string, PackageOutcome) error { return nil }
	e.LocalAuthoritySettled = func(context.Context, string, *plan.Release, bool, PackageOutcome) error { return nil }
	e.LocalTaskLifecycle = slot.lifecycle
	e.FirstNodeConcurrency = 1
	return e, p, claims
}

// TestFirstNodePublicationWaitsForEarlierReadyFrames: on a first node of
// capacity one, the provider's publication, which became ready after every
// consumer's version frame, does not take the node's slot before those
// frames took theirs. A publication that took it first would hold it through
// its hooks while the consumers' builds, which the version frames release to
// the other nodes, waited for it.
func TestFirstNodePublicationWaitsForEarlierReadyFrames(t *testing.T) {
	e, p, claims := newFirstNodePublicationRun()

	results := e.Run(t.Context(), p)

	for name, result := range results {
		require.Equal(t, StatusPublished, result.Status, "%s: %v", name, result.Err)
	}
	order := claims.order()
	published := slices.Index(order, taskGraphID(task{pkg: firstNodeProviderName, kind: taskPublish}))
	require.NotEqual(t, -1, published, "the provider's publication claimed: %v", order)
	for index := range firstNodeFrameCount {
		version := taskGraphID(task{pkg: fmt.Sprintf("p%d", index), kind: taskVersion})
		versioned := slices.Index(order, version)
		require.NotEqual(t, -1, versioned, "%s claimed: %v", version, order)
		assert.Less(t, versioned, published, "%s took the slot before the provider's publication: %v", version, order)
	}
}
