// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

// Package groupwork stages the declared files returned by miners.
// Local commands never run in these directories.
package groupwork

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	scratchPrefix     = "dispat-group-"
	memberPrefix      = "member-"
	currentDir        = "."
	integrityCode     = "E227"
	integrityCategory = "io-integrity"
	competingPath     = integrityCode + ": conflicting script group changes at %q"
	invalidArtifact   = "invalid mined script group artifact at %q"
)

type integrityError struct{ message string }

func (e integrityError) Error() string            { return e.message }
func (integrityError) DiagnosticCode() string     { return integrityCode }
func (integrityError) DiagnosticCategory() string { return integrityCategory }

func conflictAt(path string) error {
	return integrityError{message: fmt.Sprintf(competingPath, path)}
}

type entry struct {
	mode fs.FileMode
	hash [sha256.Size]byte
}

// MinedOutputs holds the declared file and directory roots and a private
// destination for each paid result. The checkout remains live throughout.
type MinedOutputs struct {
	root, scratch string
	files         map[string]bool
}

// Serialize installation with other groups' publications. No lock is held
// during a mining attempt or the collection of a member's private files.
var publication sync.Mutex

// NewMinedOutputs records only the declared repository-relative output roots.
func NewMinedOutputs(ctx context.Context, root string, declared []string) (*MinedOutputs, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	m := &MinedOutputs{root: root, files: make(map[string]bool)}
	for _, name := range declared {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !isOutputPath(name) {
			return nil, fmt.Errorf(invalidArtifact, name)
		}
		if m.files[name] {
			continue
		}
		m.files[name] = true
		if err := m.checkParents(name); err != nil {
			return nil, err
		}
	}
	m.scratch, err = os.MkdirTemp("", scratchPrefix)
	if err != nil {
		return nil, err
	}
	return m, nil
}

func isOutputPath(name string) bool {
	if name == currentDir || !filepath.IsLocal(name) || filepath.Clean(name) != name {
		return false
	}
	for _, part := range strings.Split(name, string(filepath.Separator)) {
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, "git~1") {
			return false
		}
	}
	return true
}

// Destination returns one empty artifact directory. The miner receives its
// source from Git separately. An unclaimed offer has nothing to publish.
func (m *MinedOutputs) Destination() (string, error) {
	return os.MkdirTemp(m.scratch, memberPrefix)
}

// Close removes only private artifact destinations after the last result.
func (m *MinedOutputs) Close() error { return os.RemoveAll(m.scratch) }

func readEntry(path string) (entry, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return entry{}, err
	}
	if !info.Mode().IsRegular() {
		return entry{}, fmt.Errorf(invalidArtifact, path)
	}
	f, err := os.Open(path)
	if err != nil {
		return entry{}, err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	if err = errors.Join(err, f.Close()); err != nil {
		return entry{}, err
	}
	file := entry{mode: info.Mode().Perm()}
	copy(file.hash[:], h.Sum(nil))
	return file, nil
}

type change struct {
	entry
	from string
}

func (m *MinedOutputs) allows(name string) bool {
	for dir := name; dir != currentDir; dir = filepath.Dir(dir) {
		if m.files[dir] {
			return true
		}
	}
	return false
}

func (m *MinedOutputs) collect(ctx context.Context, root string, changes map[string]change) error {
	if filepath.Dir(root) != m.scratch || !strings.HasPrefix(filepath.Base(root), memberPrefix) {
		return fmt.Errorf(invalidArtifact, root)
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name, err := filepath.Rel(root, path)
		if err != nil || !isOutputPath(name) || !m.allows(name) {
			return fmt.Errorf(invalidArtifact, path)
		}
		file, err := readEntry(path)
		if err != nil {
			return err
		}
		// The first selected miner supplies the mode. Unlike signed sweep
		// entries, returned files conflict only when their bytes differ.
		if old, ok := changes[name]; ok {
			if old.hash != file.hash {
				return conflictAt(name)
			}
			return nil
		}
		changes[name] = change{file, path}
		return nil
	})
}

// Publish checks every selected artifact before writing any. A file absent
// from a result is never a request to delete an existing file.
func (m *MinedOutputs) Publish(ctx context.Context, roots []string) error {
	changes := make(map[string]change)
	for _, root := range roots {
		if err := m.collect(ctx, root, changes); err != nil {
			return err
		}
	}
	publication.Lock()
	defer publication.Unlock()
	names := make([]string, 0, len(changes))
	for name := range changes {
		for dir := filepath.Dir(name); dir != currentDir; dir = filepath.Dir(dir) {
			if _, conflict := changes[dir]; conflict {
				return conflictAt(dir)
			}
		}
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := m.checkLive(name); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, name := range names {
		path := filepath.Join(m.root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := changes[name].install(path); err != nil {
			return err
		}
	}
	return nil
}

func (m *MinedOutputs) checkParents(name string) error {
	parts := strings.Split(name, string(filepath.Separator))
	dir := m.root
	for _, part := range parts[:len(parts)-1] {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf(invalidArtifact, name)
		}
	}
	return nil
}

func (m *MinedOutputs) checkLive(name string) error {
	if err := m.checkParents(name); err != nil {
		return err
	}
	info, err := os.Lstat(filepath.Join(m.root, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf(invalidArtifact, name)
	}
	return nil
}

func (c change) install(path string) error {
	in, err := os.Open(c.from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(path), scratchPrefix)
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), in)
	if err := errors.Join(err, out.Chmod(c.mode.Perm()), out.Close()); err != nil {
		return err
	}
	if !slices.Equal(h.Sum(nil), c.hash[:]) {
		return fmt.Errorf(invalidArtifact, c.from)
	}
	return os.Rename(out.Name(), path)
}
