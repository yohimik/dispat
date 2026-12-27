// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

const (
	compiledPickerStateTestLinux       = "linux"
	compiledPickerStateTestDarwin      = "darwin"
	compiledPickerStateTestCapacity    = 1
	compiledPickerStateTestSlotDir     = "private-slots"
	compiledPickerStateTestNode        = "local-node"
	compiledPickerStateTestSecret      = "compiled-picker-state-fixture"
	compiledPickerStateTestFileContent = "occupied"
	compiledPickerStateTestFileMode    = 0o600
)

func TestCompiledLocalPickerRefusesNonDirectoryState(t *testing.T) {
	if runtime.GOOS != compiledPickerStateTestLinux && runtime.GOOS != compiledPickerStateTestDarwin {
		t.Skip("compiled local slots require Linux or macOS")
	}

	journalDir := t.TempDir()
	statePath := filepath.Join(journalDir, compiledLocalPickerStateFolder)
	require.NoError(t, os.WriteFile(statePath, []byte(compiledPickerStateTestFileContent), compiledPickerStateTestFileMode))
	signer, err := execution.NewSigner(compiledPickerStateTestSecret)
	require.NoError(t, err)
	slots, err := execution.OpenNodeSlotAuthority(t.Context(), filepath.Join(t.TempDir(), compiledPickerStateTestSlotDir),
		compiledPickerStateTestNode, compiledPickerStateTestCapacity)
	require.NoError(t, err)
	app := &App{returnJournal: &firstRunJournal{dir: journalDir}, localNodeSlots: slots}
	workerCtx, stop, err := app.startCompiledLocalPicker(t.Context(), compiledLocalPickerOptions{
		Coordinator: &execution.Coordinator{Signer: signer, CanonicalEndpoint: t.TempDir()},
		Broker:      new(execution.FirstNodeBroker),
	})

	var pathErr *os.PathError
	require.ErrorAs(t, err, &pathErr)
	require.Equal(t, statePath, pathErr.Path)
	require.Nil(t, workerCtx, "no picker can run without protected state")
	require.Nil(t, stop)
	content, err := os.ReadFile(statePath)
	require.NoError(t, err)
	require.Equal(t, compiledPickerStateTestFileContent, string(content))
}
