// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// captureWithStore is capture with the object store a node passes: the same
// repository, keeping a shared reader, so a small plain set is written in
// process.
func (f *outputFixture) captureWithStore(t *testing.T, roots []string) (*OutputManifest, error) {
	t.Helper()
	store := &gitx.LocalGitx{Dir: f.dir, Log: zerolog.Nop()}
	store.RememberImmutableObjects()
	t.Cleanup(store.CloseObjectReader)
	return CaptureOutputs(context.Background(), CaptureRequest{
		Git: f.git, Store: store, Dir: f.pkgDir, PackagePath: f.pkgPath, Roots: roots, Limits: testLimits,
		Manifest: OutputManifest{Run: "run-1", PlanDigest: "digest", Task: "core:build",
			Attempt: 1, Generation: "generation", Node: "build-a", Package: "core", Version: "1.0.0",
			Platform: Platform{OS: "linux", Arch: "amd64", Dispat: "test"}},
	})
}

// TestSmallOutputCaptureEqualsGitsCapture: for every set, the in-process
// capture answers the tree, the entries and the digests git's capture
// answers, byte for byte, and every object it names is in the store, where
// `git fsck --strict` finds each one whole and well formed. Sets it
// leaves to git (a link, a hidden name, a set larger than it reads) are
// captured by git and so are equal too.
func TestSmallOutputCaptureEqualsGitsCapture(t *testing.T) {
	large := strings.Repeat("0123456789abcdef", 1<<16)
	for _, test := range []struct {
		name    string
		pkgPath string
		roots   []string
		write   func(t *testing.T, f *outputFixture)
	}{
		{name: "an empty root", pkgPath: "packages/core", roots: []string{"dist"}, write: func(t *testing.T, f *outputFixture) {
			require.NoError(t, os.MkdirAll(filepath.Join(f.pkgDir, "dist", "empty"), 0o755))
		}},
		{name: "nested folders", pkgPath: "packages/core", roots: []string{"dist", "assets"}, write: func(t *testing.T, f *outputFixture) {
			f.write(t, "dist/a/b/c.txt", "c\n", 0o644)
			f.write(t, "dist/x.txt", "x\n", 0o644)
			f.write(t, "dist/empty.txt", "", 0o644)
			f.write(t, "assets/logo.svg", "<svg/>\n", 0o644)
		}},
		{name: "the executable bit", pkgPath: "packages/core", roots: []string{"dist"}, write: func(t *testing.T, f *outputFixture) {
			f.write(t, "dist/run.sh", "#!/bin/sh\n", 0o755)
			f.write(t, "dist/owner-only", "x\n", 0o744)
			f.write(t, "dist/plain", "y\n", 0o644)
		}},
		{name: "names that sort with care", pkgPath: "packages/core", roots: []string{"dist"}, write: func(t *testing.T, f *outputFixture) {
			f.write(t, "dist/a.b", "dot\n", 0o644)
			f.write(t, "dist/a/b", "folder\n", 0o644)
			f.write(t, "dist/a-b", "dash\n", 0o644)
			f.write(t, "dist/a0", "zero\n", 0o644)
			f.write(t, "dist/A", "upper\n", 0o644)
			f.write(t, "dist/a_b/c", "underscore\n", 0o644)
		}},
		{name: "a package at the root", pkgPath: "", roots: []string{"dist"}, write: func(t *testing.T, f *outputFixture) {
			f.write(t, "dist/app.js", "console.log(1)\n", 0o644)
		}},
		{name: "a file of a megabyte", pkgPath: "packages/core", roots: []string{"dist"}, write: func(t *testing.T, f *outputFixture) {
			f.write(t, "dist/bundle.js", large, 0o644)
		}},
		{name: "a set larger than is read into memory", pkgPath: "packages/core", roots: []string{"dist"}, write: func(t *testing.T, f *outputFixture) {
			for index := range smallOutputMaximumBytes/len(large) + 1 {
				f.write(t, filepath.Join("dist", "part"+strings.Repeat("x", index)), large, 0o644)
			}
		}},
		{name: "a link falls back to git", pkgPath: "packages/core", roots: []string{"dist"}, write: func(t *testing.T, f *outputFixture) {
			f.write(t, "dist/app.js", "console.log(1)\n", 0o644)
			require.NoError(t, os.Symlink("app.js", filepath.Join(f.pkgDir, "dist", "current.js")))
		}},
		{name: "a hidden name falls back to git", pkgPath: "packages/core", roots: []string{"dist"}, write: func(t *testing.T, f *outputFixture) {
			f.write(t, "dist/.cache", "hidden\n", 0o644)
			f.write(t, "dist/app.js", "console.log(1)\n", 0o644)
		}},
		{name: "a name with a space falls back to git", pkgPath: "packages/core", roots: []string{"dist"}, write: func(t *testing.T, f *outputFixture) {
			f.write(t, "dist/a b.txt", "space\n", 0o644)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newOutputFixture(t, test.pkgPath)
			test.write(t, fixture)
			// In process first, so that what it wrote is what git reads.
			actual, err := fixture.captureWithStore(t, test.roots)
			require.NoError(t, err)
			for _, entry := range actual.Entries {
				fixture.run(t, "cat-file", "-e", actual.OutputTree+":"+entry.Path)
			}
			fixture.run(t, "fsck", "--strict", "--no-dangling")
			expected, err := fixture.capture(t, test.roots, testLimits)
			require.NoError(t, err)
			assert.Equal(t, expected, actual)
		})
	}
}

// TestSmallOutputCaptureStartsNoGitProcess: once the store's reader runs, a
// small plain set is captured without one git process, where git's capture
// starts six (`rev-parse`, `hash-object`, `update-index`, `write-tree`,
// `ls-tree` and a batch reader).
func TestSmallOutputCaptureStartsNoGitProcess(t *testing.T) {
	fixture := newOutputFixture(t, "packages/core")
	fixture.write(t, "dist/app.js", "console.log(1)\n", 0o644)
	fixture.write(t, "dist/lib/util.js", "export {}\n", 0o644)
	store := &gitx.LocalGitx{Dir: fixture.dir, Log: zerolog.Nop()}
	store.RememberImmutableObjects()
	t.Cleanup(store.CloseObjectReader)
	request := CaptureRequest{Git: fixture.git, Store: store, Dir: fixture.pkgDir, PackagePath: fixture.pkgPath,
		Roots: []string{"dist"}, Limits: testLimits}
	_, err := CaptureOutputs(t.Context(), request)
	require.NoError(t, err)
	fixture.write(t, "dist/app.js", "console.log(2)\n", 0o644)
	before := gitx.GitInvocations()
	manifest, err := CaptureOutputs(t.Context(), request)
	require.NoError(t, err)
	assert.Zero(t, gitx.GitInvocations()-before, "the set is written and described in process")
	assert.Equal(t, 2, manifest.Files)
	fixture.run(t, "cat-file", "-e", manifest.OutputTree+":dist/app.js")
}

// TestSmallOutputCaptureNeedsThePackageAtItsPath: a package folder reached
// through a link sits elsewhere in its repository than its package path says,
// and is captured by git, which answers the same refusal or tree it always
// did.
func TestSmallOutputCaptureNeedsThePackageAtItsPath(t *testing.T) {
	fixture := newOutputFixture(t, "packages/core")
	fixture.write(t, "dist/app.js", "console.log(1)\n", 0o644)
	request := CaptureRequest{Git: fixture.git, Dir: fixture.pkgDir, PackagePath: "packages/other"}
	assert.False(t, isPackageFolderAtItsPath(request))
	request.PackagePath = "packages/core"
	assert.True(t, isPackageFolderAtItsPath(request))
	request.Git = &gitx.LocalGitx{Dir: filepath.Join(fixture.dir, "packages"), Log: zerolog.Nop()}
	request.PackagePath = "core"
	assert.False(t, isPackageFolderAtItsPath(request), "a folder that is not the working tree's top")
}
