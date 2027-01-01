// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

// The durable authority has a process-global wake channel. Its lifetime must
// be wholly inside the virtual clock used to cross the capacity deadline.
func TestScriptGroupWaitsForLateSiblingHoldingLocalSlot(t *testing.T) {
	const child = "DISPAT_TEST_GROUP_SLOT_CHILD"
	if os.Getenv(child) != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestScriptGroupWaitsForLateSiblingHoldingLocalSlot$")
		cmd.Env = append(os.Environ(), child+"=1")
		data, err := cmd.CombinedOutput()
		require.NoError(t, err, string(data))
		return
	}
	synctest.Test(t, func(t *testing.T) {
		slots, err := execution.OpenNodeSlotAuthority(t.Context(), filepath.Join(t.TempDir(), "authority"), "worker", 1)
		require.NoError(t, err)
		held, release := make(chan struct{}), make(chan struct{})
		started := make(chan string, 4)
		work := configuredLocalSettle(t, "race", func(_ context.Context, dir, cmd string, _ []string) error {
			name := filepath.Base(dir)
			started <- name + "/" + cmd
			if name == "a" && cmd == "two --watch" {
				close(held)
				<-release
			}
			return nil
		})
		work.app.cfg.Execution = &public.ExecutionConfig{Concurrency: public.Int(1)}
		work.covered["b"].Pkg.Space = work.covered["a"].Pkg.Space
		for _, rel := range work.covered {
			rel.Pkg.BuildWeight = 1
		}
		s := &sweep{app: work.app, pl: work.pl, work: work, covered: work.covered, groups: newLocalScriptGroups(work, 2),
			localSlots: slots, localRun: "local-groups", slotWait: time.Second}
		require.NoError(t, s.runLocalScript(t.Context(), "a", nil))
		<-held
		done := make(chan error, 1)
		go func() { done <- s.runLocalScript(t.Context(), "b", nil) }()
		// Advance virtual time beyond both original one-member deadlines.
		synctest.Wait()
		time.Sleep(3 * s.slotWait)
		synctest.Wait()
		before := len(started)
		close(release)
		require.NoError(t, <-done)
		s.groups.drain.Wait()
		require.Equal(t, 2, before)
		close(started)
		var sequence []string
		for event := range started {
			sequence = append(sequence, event)
		}
		require.Equal(t, []string{"a/one --watch", "a/two --watch", "b/one --watch", "b/two --watch"}, sequence)
		active, err := slots.Held(t.Context())
		require.NoError(t, err)
		require.Empty(t, active)
	})
}
