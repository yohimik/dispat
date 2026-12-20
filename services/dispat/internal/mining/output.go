// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/nacl/box"
)

const (
	oversizedEvidenceError        = "oversized artifacts evidence"
	omittedOutputRootError        = "miner artifacts omitted a declared output root"
	unauthenticatedArtifactsError = "cannot authenticate encrypted artifacts"
)

const (
	maxArtifactBytes = 8 << 20
	maxArtifactFiles = 1024
	maxPathBytes     = 4096
	maxPathDepth     = 128
	maxLogBytes      = 128 << 10
	unsafeOutput     = "artifact must be a regular file under a declared output root"
	// The limits are fixed rather than part of the offer: the first node must accept exactly what a miner sends.
	artifactCountErrorFormat = "declared outputs hold more than %d files, the most a miner's sealed artifacts may carry"
	artifactSizeErrorFormat  = "declared outputs hold more than %d bytes, the most a miner's sealed artifacts may carry"
	truncatedLogMarkerFormat = "\n[dispat: console output truncated at %d bytes]\n"
)

type artifact struct {
	Path       string
	Executable bool
	Data       []byte
}

// Limit file count during decoding. A small encrypted payload can encode
// millions of empty objects and exhaust memory before validation runs.
type artifactList []artifact

func (files *artifactList) UnmarshalJSON(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	first, err := dec.Token()
	if err != nil {
		return err
	}
	if first == nil {
		*files = nil
		return nil
	}
	if first != json.Delim('[') {
		return errors.New(unsafeOutput)
	}
	items := make(artifactList, 0)
	for dec.More() {
		if len(items) >= maxArtifactFiles {
			return errors.New(unsafeOutput)
		}
		var file artifact
		if err := dec.Decode(&file); err != nil {
			return err
		}
		items = append(items, file)
	}
	*files = items
	return nil
}

type outcome struct {
	Offer, Approval string
	Success         bool
	Log             string
	Artifacts       artifactList
	// Digest is set only in a Sonic claim, which carries no artifacts: the client learns which results agree
	// before it pays, and receives the artifacts only after the contract has paid this digest.
	Digest [32]byte `json:",omitempty"`
}

// failureEvidence binds a failure report to the run that produced it: the
// signed offer and the console log the miner sealed for the client. The
// success digest of a failure, with no artifacts, is the same for every run.
func (o outcome) failureEvidence(work Work) ([32]byte, error) {
	value, err := json.Marshal(struct {
		Work    Work
		Success bool
		Log     string
	}{work, false, o.Log})
	return sha256.Sum256(value), err
}

// claim strips the artifacts from a Sonic result and states its digest instead.
func (o outcome) claim(digest [32]byte) outcome {
	return outcome{Offer: o.Offer, Approval: o.Approval, Success: o.Success, Log: o.Log, Digest: digest}
}

func (o outcome) digest(work Work) ([32]byte, error) {
	value, err := json.Marshal(struct {
		Work      Work
		Success   bool
		Artifacts []artifact
	}{work, o.Success, o.Artifacts})
	return sha256.Sum256(value), err
}

func collect(root string, outputs []string) ([]artifact, error) {
	var files []artifact
	remaining := int64(maxArtifactBytes)
	for _, output := range outputs {
		if !safePath(output) {
			return nil, errors.New(unsafeOutput)
		}
		base := filepath.Join(root, output)
		resolved, err := filepath.EvalSymlinks(base)
		if err != nil || resolved != base {
			return nil, errors.New(unsafeOutput)
		}
		err = filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				return errors.New(unsafeOutput)
			}
			if len(files) >= maxArtifactFiles {
				return fmt.Errorf(artifactCountErrorFormat, maxArtifactFiles)
			}
			rel, err := filepath.Rel(root, path)
			if err != nil || !safePath(rel) {
				return errors.New(unsafeOutput)
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil || !info.Mode().IsRegular() {
				return errors.New(unsafeOutput)
			}
			if info.Size() > remaining {
				return fmt.Errorf(artifactSizeErrorFormat, maxArtifactBytes)
			}
			data, err := io.ReadAll(io.LimitReader(f, remaining+1))
			if err != nil {
				return err
			}
			if int64(len(data)) > remaining {
				return fmt.Errorf(artifactSizeErrorFormat, maxArtifactBytes)
			}
			remaining -= int64(len(data))
			files = append(files, artifact{rel, info.Mode()&0111 != 0, data})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if err := (outcome{Artifacts: files}).validate(outputs); err != nil {
		return nil, err
	}
	return files, nil
}

func safePath(name string) bool {
	if len(name) > maxPathBytes || strings.Count(name, "/") >= maxPathDepth || !utf8.ValidString(name) || !filepath.IsLocal(name) || filepath.Clean(name) != name || strings.ContainsAny(name, "\\:") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, "git~1") || strings.TrimRight(part, ". ") != part {
			return false
		}
		for _, r := range part {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				return false
			}
		}
	}
	return true
}

// Every declared root needs at least one artifact. Reject impossible
// declarations on both sides before reserving an operator or spending gas.
func validateOutputPaths(outputs []string) error {
	if len(outputs) > maxArtifactFiles {
		return errors.New(unsafeOutput)
	}
	seen := make(map[string]bool, len(outputs))
	for _, path := range outputs {
		folded := strings.ToLower(path)
		if !safePath(path) || seen[folded] {
			return errors.New(unsafeOutput)
		}
		seen[folded] = true
	}
	for path := range seen {
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			if seen[dir] {
				return errors.New(unsafeOutput)
			}
		}
	}
	return nil
}

func (o outcome) validate(outputs []string) error {
	if len(o.Artifacts) > maxArtifactFiles || len(o.Log) > maxLogBytes {
		return errors.New(oversizedEvidenceError)
	}
	declared := make(map[string]bool, len(outputs))
	for _, path := range outputs {
		if !safePath(path) {
			return errors.New(unsafeOutput)
		}
		declared[path] = true
	}
	covered := make(map[string]bool, len(declared))
	remaining := maxArtifactBytes
	files := make(map[string]bool, len(o.Artifacts))
	for _, file := range o.Artifacts {
		remaining -= len(file.Data)
		if remaining < 0 || !safePath(file.Path) {
			return errors.New(unsafeOutput)
		}
		key := strings.ToLower(file.Path)
		if files[key] {
			return errors.New(unsafeOutput)
		}
		files[key] = true
	}
	// Check all sealed artifacts before writing. A file cannot also be a directory
	// in another entry, including on case-insensitive checkouts.
	for _, file := range o.Artifacts {
		allowed := declared[file.Path]
		if allowed {
			covered[file.Path] = true
		}
		for dir := filepath.Dir(file.Path); dir != "."; dir = filepath.Dir(dir) {
			if files[strings.ToLower(dir)] {
				return errors.New(unsafeOutput)
			}
			if declared[dir] {
				covered[dir] = true
				allowed = true
			}
		}
		if !allowed {
			return errors.New(unsafeOutput)
		}
	}
	if len(covered) != len(declared) {
		return errors.New(omittedOutputRootError)
	}
	return nil
}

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

func (o outcome) seal(recipient [32]byte) ([]byte, error) {
	data, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	return box.SealAnonymous(nil, data, &recipient, rand.Reader)
}

func openSealedArtifacts(cipher []byte, recipient, secret *[32]byte) (outcome, error) {
	var result outcome
	data, ok := box.OpenAnonymous(nil, cipher, recipient, secret)
	if !ok {
		return result, errors.New(unauthenticatedArtifactsError)
	}
	err := json.Unmarshal(data, &result)
	return result, err
}
