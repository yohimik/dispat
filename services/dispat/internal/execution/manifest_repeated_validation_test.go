// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// TestRepeatedOutputValidationComparesTheSameTree: the first node holds one
// Result's outputs to their manifest several times. Its store lists the tree
// once, and each validation still compares every entry with the manifest it
// was given.
func TestRepeatedOutputValidationComparesTheSameTree(t *testing.T) {
	fixture := newOutputFixture(t, "packages/core")
	fixture.write(t, "dist/a.txt", "a\n", 0o644)
	fixture.write(t, "dist/b.txt", "b\n", 0o644)
	manifest, err := fixture.capture(t, []string{"dist"}, testLimits)
	require.NoError(t, err)
	expect := OutputExpectation{Roots: []string{"dist"}, Limits: testLimits}
	fixture.git.RememberImmutableObjects()
	first, err := ValidateOutputs(t.Context(), fixture.git, manifest, expect)
	require.NoError(t, err)
	before := gitx.GitInvocations()
	again, err := ValidateOutputs(t.Context(), fixture.git, manifest, expect)
	require.NoError(t, err)
	assert.Equal(t, first, again)
	assert.Equal(t, before, gitx.GitInvocations())

	for reason, change := range map[OutputReason]func(*OutputManifest){
		ReasonTreeMode: func(m *OutputManifest) { m.Entries[0].Mode = EntryModeExecutable },
		ReasonTreeSize: func(m *OutputManifest) { m.Entries[0].Size++; m.Bytes++ },
		ReasonTreeExtra: func(m *OutputManifest) {
			m.Bytes -= m.Entries[1].Size
			m.Entries, m.Files = m.Entries[:1], 1
		},
	} {
		altered := *manifest
		altered.Entries = append([]ManifestEntry(nil), manifest.Entries...)
		change(&altered)
		altered.Digest = CalculateManifestDigest(&altered)
		_, err := ValidateOutputs(t.Context(), fixture.git, &altered, expect)
		assert.Equal(t, reason, OutputFaultReason(err), string(reason))
	}
	assert.Equal(t, before, gitx.GitInvocations())
}

// TestValidationAfterACollectionAsksTheStoreAgain: a serving node collects its
// cache's garbage between runs. A later run that names an output tree the
// collection deleted is refused for its missing bytes, not answered from the
// listing an earlier run made.
func TestValidationAfterACollectionAsksTheStoreAgain(t *testing.T) {
	fixture := newOutputFixture(t, "packages/core")
	fixture.write(t, "dist/a.txt", "a\n", 0o644)
	manifest, err := fixture.capture(t, []string{"dist"}, testLimits)
	require.NoError(t, err)
	cache := &gitx.LocalGitx{Dir: filepath.Join(t.TempDir(), "cache.git"), Log: zerolog.Nop()}
	fixture.run(t, "clone", "-q", "--bare", "--no-local", fixture.dir, cache.Dir)
	require.NoError(t, cache.InitBareStore(t.Context()))
	fixture.run(t, "push", "-q", cache.Dir, manifest.OutputTree+":refs/tags/run")
	cache.RememberImmutableObjects()
	expect := OutputExpectation{Roots: []string{"dist"}, Limits: testLimits}
	_, err = ValidateOutputs(t.Context(), cache, manifest, expect)
	require.NoError(t, err)
	fixture.run(t, "push", "-q", "--delete", cache.Dir, "refs/tags/run")

	require.NoError(t, cache.CollectGarbage(t.Context()))

	_, err = ValidateOutputs(t.Context(), cache, manifest, expect)
	assert.Equal(t, ReasonBytesMissing, OutputFaultReason(err))
}
