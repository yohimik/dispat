// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

//go:build unix

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExecGroupRoutesConcurrentLogsAndStreamsSafely(t *testing.T) {
	root := t.TempDir()
	const cfg = `{"concurrency":2,"logLevel":"trace","logFormat":"json",
		"spaces":{"libs":{"path":"packages","flow":{"build":"right"}}},
		"scripts":{"left":"echo OUT_LEFT; echo ERR_LEFT >&2",
			"right":"echo OUT_RIGHT; echo ERR_RIGHT >&2",
			"join":{"group":["left","right"]}}}`
	require.NoError(t, os.WriteFile(filepath.Join(root, "dispat.json"), []byte(cfg), 0600))
	var both bytes.Buffer
	got := Run([]string{"exec", "join", "--root", root}, &both, &both)
	require.Zero(t, got, both.String())
	for _, marker := range []string{"OUT_LEFT\n", "ERR_LEFT\n", "OUT_RIGHT\n", "ERR_RIGHT\n"} {
		require.Equal(t, 1, strings.Count(both.String(), marker), both.String())
	}
	require.Equal(t, 2, strings.Count(both.String(), "script finished"), both.String())
}
