//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// An os.Root protects the checkout boundary but intentionally follows internal
// symlinks. Reject those too, so no output alias can redirect writes into .git.
func checkDestination(root *os.Root, path string) error {
	if !safePath(path) {
		return errors.New(unsafeOutput)
	}
	var current string
	for _, part := range strings.Split(path, "/") {
		current = filepath.Join(current, part)
		entry, err := root.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if current == path && !entry.Mode().IsRegular() || current != path && !entry.IsDir() {
			return errors.New(unsafeOutput)
		}
	}
	return nil
}

func (o outcome) install(dir string) error {
	if len(o.Artifacts) == 0 {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, file := range o.Artifacts {
		if err := checkDestination(root, file.Path); err != nil {
			return err
		}
	}
	for _, file := range o.Artifacts {
		if err := root.MkdirAll(filepath.Dir(file.Path), 0755); err != nil {
			return err
		}
		mode := fs.FileMode(0644)
		if file.Executable {
			mode = 0755
		}
		tmp := filepath.Join(filepath.Dir(file.Path), ".dispat-"+nonce())
		f, err := root.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, writeErr := f.Write(file.Data)
		if err = errors.Join(writeErr, f.Close()); err == nil {
			err = root.Rename(tmp, file.Path)
		}
		if err != nil {
			return errors.Join(err, root.Remove(tmp))
		}
	}
	return nil
}
