// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

type rootGroupCommand func(context.Context, string) error

func (run rootGroupCommand) Run(ctx context.Context, _, command string, _ []string, _, _ io.Writer) error {
	return run(ctx, command)
}

func TestRootGroupRunsFollowingSpanWhileLateMemberIsActive(t *testing.T) {
	const safetyTimeout = 3 * time.Second
	ctx, cancel := context.WithTimeout(t.Context(), safetyTimeout)
	defer cancel()
	root := t.TempDir()
	path := filepath.Join(root, "dispat.json")
	require.NoError(t, os.WriteFile(path, []byte(`{
		"scripts":{"checks":{"group":["a","b"],"settle":"any"},"a":"first","b":"late","tail":"following","build":"build"},
		"run":{"beforeAll":["checks","tail"]},"spaces":{"libs":{"path":"pkgs","flow":{"build":"build"}}}
	}`), 0o600))
	cfg, err := config.Load(path, nil)
	require.NoError(t, err)
	cfg.BuildConcurrency = 2
	lateStarted, following := make(chan struct{}), make(chan struct{})
	var finished atomic.Bool
	runner := rootGroupCommand(func(ctx context.Context, command string) error {
		switch strings.TrimSpace(command) {
		case "first":
			select {
			case <-lateStarted:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		case "late":
			close(lateStarted)
			select {
			case <-following:
				finished.Store(true)
				return errors.New("late member finished after the successor")
			case <-ctx.Done():
				return ctx.Err()
			}
		case "following":
			close(following)
			return nil
		}
		return errors.New("unexpected root hook command")
	})
	hooks := &runHooks{cfg: cfg, root: root, runner: runner, log: zerolog.Nop()}
	require.NoError(t, hooks.runGating(ctx, "beforeAll", cfg.Run.BeforeAll))
	require.True(t, finished.Load(), "the root gate returns only after late writes finish")
}
