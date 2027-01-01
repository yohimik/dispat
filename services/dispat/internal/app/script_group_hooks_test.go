// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

type groupedHookRunner struct {
	mu       sync.Mutex
	commands []string
}

func (r *groupedHookRunner) Run(_ context.Context, _, command string, _ []string, _, _ io.Writer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.commands = append(r.commands, command)
	switch command {
	case "deny", "later":
		return errors.New(command)
	default:
		return nil
	}
}

func TestRootGroupHooksRetainFirstFailureAndOuterPolicy(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "dispat.json")
	require.NoError(t, os.WriteFile(path, []byte(`{
		"concurrency":1,
		"scripts":{"checks":{"group":["zeta","alpha"]},"zeta":["deny","never"],"alpha":["later","also-never"],
			"tail":"tail","build":"build"},
		"run":{"beforeAll":["checks","tail"],"postAll":["checks","tail"]},
		"spaces":{"libs":{"path":"pkgs","flow":{"build":"build"}}}
	}`), 0o600))
	cfg, err := config.Load(path, nil)
	require.NoError(t, err)
	runner := &groupedHookRunner{}
	hooks := &runHooks{cfg: cfg, runner: runner, root: root, log: zerolog.Nop()}
	err = hooks.runGating(t.Context(), "beforeAll", cfg.Run.BeforeAll)
	require.ErrorContains(t, err, "deny")
	require.Equal(t, []string{"deny", "later"}, runner.commands)

	runner.commands = nil
	hooks.run(t.Context(), "postAll", cfg.Run.PostAll)
	require.Len(t, runner.commands, 3)
	require.Equal(t, "deny", runner.commands[0])
	require.ElementsMatch(t, []string{"later", "tail"}, runner.commands[1:])
}
