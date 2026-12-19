// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingRegistrar remembers every registered write with what the file
// held when it was registered.
type recordingRegistrar struct {
	registered []string
	heldThen   []string
	done       []string
}

func (r *recordingRegistrar) RegisterNativeWrite(_ context.Context, path string, data []byte, _ os.FileMode) {
	held, _ := os.ReadFile(path)
	r.registered = append(r.registered, filepath.Base(path)+"="+string(data))
	r.heldThen = append(r.heldThen, string(held))
}

func (r *recordingRegistrar) NativeWriteDone(_ context.Context, path string) {
	held, _ := os.ReadFile(path)
	r.done = append(r.done, filepath.Base(path)+"="+string(held))
}

func (r *recordingRegistrar) EndNativeStep(context.Context) {}

var errStagedWriter = errors.New("refused")

// TestNativeWriteRegistersItsBytesBeforeWritingThem: inside a registered
// native step a writer runs on a private copy under the file's name outside
// the file's folder, the bytes the copy then holds are registered while the
// file still holds its old ones, and only then written over the file, mode
// kept, leaving nothing else in its folder. A writer that changes nothing
// registers nothing, and one that fails leaves the file alone with an error
// about the file itself. Outside a registered step the writer runs on the
// file.
func TestNativeWriteRegistersItsBytesBeforeWritingThem(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "package.json")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o755))
	registrar := &recordingRegistrar{}
	writes := &nativeWrites{ctx: t.Context(), registrar: registrar}
	rewrite := func(content string) func(string) (string, error) {
		return func(target string) (string, error) {
			return target, os.WriteFile(target, []byte(content), 0o644)
		}
	}

	staged, err := writeNative(writes, path, rewrite("new"))
	require.NoError(t, err)
	assert.NotEqual(t, path, staged, "the writer runs on a copy")
	assert.Equal(t, filepath.Base(path), filepath.Base(staged), "the copy keeps the file's name")
	relative, err := filepath.Rel(folder, staged)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(relative, ".."), "the copy is outside the file's folder: %s", staged)
	_, err = writeNative(writes, path, rewrite("new"))
	require.NoError(t, err)
	_, err = writeNative(writes, path, func(target string) (string, error) {
		return "", fmt.Errorf("%s: %w", target, errStagedWriter)
	})

	require.ErrorIs(t, err, errStagedWriter)
	assert.Equal(t, path+": refused", err.Error(), "the error names the file, not its copy")
	assert.Equal(t, []string{"package.json=new"}, registrar.registered, "an unchanged file registers nothing")
	assert.Equal(t, []string{"old"}, registrar.heldThen, "registered before the file was written")
	assert.Equal(t, []string{"package.json=new"}, registrar.done, "told done once the file holds the bytes")
	held, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "new", string(held))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm(), "the file keeps its mode")
	entries, err := os.ReadDir(folder)
	require.NoError(t, err)
	require.Len(t, entries, 1, "nothing but the file is left in its folder")

	target, err := writeNative(nil, path, rewrite("direct"))
	require.NoError(t, err)
	assert.Equal(t, path, target, "outside a registered step the writer runs on the file")
}
