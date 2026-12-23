// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gitRefs is what git itself reads for the named refs, by full name.
func gitRefs(t *testing.T, dir string, names ...string) map[string]string {
	t.Helper()
	found := map[string]string{}
	for _, name := range names {
		out, err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "-q", name).Output()
		if err == nil && strings.HasPrefix(name, "refs/") {
			found[name] = strings.TrimSpace(string(out))
		}
	}
	return found
}

// TestRefFileReaderSeesEveryChangeAnotherProcessMakes: one reader, kept
// across reads, answers what git answers after another git process created,
// moved, packed, moved again and deleted a ref, loose and packed.
func TestRefFileReaderSeesEveryChangeAnotherProcessMakes(t *testing.T) {
	f := newTransportFixture(t)
	runGit(t, f.root, "push", "-q", f.bare, f.first+":refs/heads/keep", f.second+":refs/heads/other")
	reader := newRefFileReader(f.bare)
	names := []string{"refs/heads/x", "refs/heads/other"}
	steps := []struct {
		name   string
		change []string
	}{
		{name: "absent"},
		{name: "created loose", change: []string{"update-ref", "refs/heads/x", f.first}},
		{name: "moved loose", change: []string{"update-ref", "refs/heads/x", f.second}},
		{name: "packed", change: []string{"pack-refs", "--all"}},
		{name: "moved over its packed value", change: []string{"update-ref", "refs/heads/x", f.first}},
		{name: "packed again", change: []string{"pack-refs", "--all"}},
		{name: "deleted while packed", change: []string{"update-ref", "-d", "refs/heads/x"}},
		{name: "created after the deletion", change: []string{"update-ref", "refs/heads/x", f.second}},
		{name: "deleted while loose", change: []string{"update-ref", "-d", "refs/heads/x"}},
		{name: "a packed neighbour moved", change: []string{"update-ref", "refs/heads/other", f.first}},
	}
	for _, step := range steps {
		if step.change != nil {
			runGit(t, f.bare, step.change...)
		}
		found, err := reader.readRefs(names, false)
		require.NoError(t, err, step.name)
		assert.Equal(t, gitRefs(t, f.bare, names...), found, step.name)
		listed, err := reader.listRefs("refs/heads/", func(string) bool { return true })
		require.NoError(t, err, step.name)
		assert.Equal(t, gitRefs(t, f.bare, "refs/heads/x", "refs/heads/other", "refs/heads/keep"), listed, step.name)
	}
}

// TestRefFileReaderNeverReadsARevision: a name is looked up as itself, so a
// tag that revision syntax would find for an absent branch, an id-like branch
// name and a name of the case-folded spelling of another answer what the
// branch itself is.
func TestRefFileReaderNeverReadsARevision(t *testing.T) {
	f := newTransportFixture(t)
	oidName := "refs/heads/" + f.second
	runGit(t, f.root, "push", "-q", f.bare, f.first+":refs/tags/refs/heads/x", f.first+":"+oidName,
		f.first+":refs/heads/refs/heads/y", f.first+":refs/heads/Case")
	reader := newRefFileReader(f.bare)

	found, err := reader.readRefs([]string{"refs/heads/x", oidName, "refs/heads/y", "refs/heads/case"}, true)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{oidName: f.first}, found)
	for _, name := range []string{"refs/heads/x^{}", "refs/heads/x~1", "heads/x", "refs/heads/x@{0}", "refs/heads/é"} {
		_, err := reader.readRefs([]string{name}, false)
		require.ErrorIs(t, err, errRefFilesLeftToGit, name)
	}
}

// TestRefFileReaderLeavesWhatItDoesNotReadToGit: a symbolic ref, a ref git
// calls broken, a repository with the reftable backend and one that shares
// its refs through a common directory are read by git.
func TestRefFileReaderLeavesWhatItDoesNotReadToGit(t *testing.T) {
	f := newTransportFixture(t)
	runGit(t, f.root, "push", "-q", f.bare, f.first+":refs/heads/x")
	runGit(t, f.bare, "symbolic-ref", "refs/heads/sym", "refs/heads/x")
	reader := newRefFileReader(f.bare)
	_, err := reader.readRefs([]string{"refs/heads/sym"}, false)
	require.ErrorIs(t, err, errRefFilesLeftToGit)
	_, err = reader.listRefs("refs/heads/", func(name string) bool { return name == "refs/heads/sym" })
	require.ErrorIs(t, err, errRefFilesLeftToGit)
	listed, err := reader.listRefs("refs/heads/", func(name string) bool { return name == "refs/heads/x" })
	require.NoError(t, err, "a symbolic ref nobody asked for is not read")
	assert.Equal(t, map[string]string{"refs/heads/x": f.first}, listed)

	require.NoError(t, os.WriteFile(filepath.Join(f.bare, "refs", "heads", "broken"), []byte("not an id\n"), 0o644))
	_, err = reader.readRefs([]string{"refs/heads/broken"}, false)
	require.ErrorIs(t, err, errRefFilesLeftToGit)

	reftable := filepath.Join(t.TempDir(), "reftable.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", "--ref-format=reftable", reftable).CombinedOutput(); err == nil {
		_, err := newRefFileReader(reftable).readRefs([]string{"refs/heads/x"}, false)
		require.ErrorIs(t, err, errRefFilesLeftToGit)
	} else {
		t.Logf("this git creates no reftable repository: %s", out)
	}
	require.NoError(t, os.WriteFile(filepath.Join(f.bare, "commondir"), []byte("..\n"), 0o644))
	_, err = reader.readRefs([]string{"refs/heads/x"}, false)
	require.ErrorIs(t, err, errRefFilesLeftToGit)
}

// TestLocalRemoteExactReadsAnswerAsLsRemoteWithoutAProcess: exact listings of
// a symbolic ref, a branch holding a tag, an id-like name, a name revision
// syntax would read as a tag, an absent ref and a ref whose object is gone
// answer what ls-remote answers, loose and packed, and a plain exact listing
// starts no git process.
func TestLocalRemoteExactReadsAnswerAsLsRemoteWithoutAProcess(t *testing.T) {
	f := newLocalRemoteFixture(t)
	runGit(t, f.root, "tag", "-a", "annotated", "-m", "annotated", f.first)
	runGit(t, f.root, "push", "-q", f.bare, "refs/tags/annotated:refs/tags/annotated", f.first+":refs/tags/refs/heads/x")
	// Git refuses to point a branch at a tag; a repository written by other
	// means can still hold one.
	tag := revParse(t, f.bare, "refs/tags/annotated")
	require.NoError(t, os.WriteFile(filepath.Join(f.bare, "refs", "heads", "tagged"), []byte(tag+"\n"), 0o644))
	runGit(t, f.bare, "symbolic-ref", "refs/heads/sym", "refs/heads/other")
	gone := strings.Repeat("e", len(f.first))
	require.NoError(t, os.WriteFile(filepath.Join(f.bare, "refs", "heads", "gone"), []byte(gone+"\n"), 0o644))
	exact := [][]string{{"tagged"}, {"sym"}, {"x"}, {strings.Repeat("a", 40)}, {"absent"}, {"gone"}, {"other", "tagged"}}
	for _, packing := range []string{"loose", "packed"} {
		if packing == "packed" {
			runGit(t, f.bare, "pack-refs", "--all")
		}
		answers := map[string][]listingAnswer{}
		for _, strategy := range remoteStrategies {
			git, _ := newLoggedGitx(f.root)
			remote := strategy.address(f.bare)
			for _, branches := range exact {
				heads, err := git.ListRemoteHeadsExact(t.Context(), remote, branches)
				answers[strategy.name] = append(answers[strategy.name], newListingAnswer(heads, err, remote))
			}
			git.CloseLocalRemotes()
		}
		require.Equal(t, answers["transport"], answers["local"], packing)
	}

	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	_, err := git.ListRemoteHeadsExact(t.Context(), f.bare, []string{"other"})
	require.NoError(t, err)
	log.Reset()
	before := GitInvocations()
	heads, err := git.ListRemoteHeadsExact(t.Context(), f.bare, []string{"other", "dispat-b/c"})
	require.NoError(t, err)
	assert.Equal(t, []RemoteHead{{Name: "dispat-b/c", OID: f.first}, {Name: "other", OID: f.second}}, heads)
	assert.Zero(t, GitInvocations()-before, "an exact listing started a git process:\n%s", log.String())
}
