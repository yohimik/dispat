// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

const testMailboxURL = "https://example.invalid/project.git"

func localMailbox(t testing.TB) (*mailbox, string) {
	t.Helper()
	root := t.TempDir()
	remote := filepath.Join(root, "bare")
	config := filepath.Join(root, "config")
	require.NoError(t, os.WriteFile(config, []byte("[url \""+remote+"\"]\n insteadOf = "+testMailboxURL+"\n"), 0600))
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	_, secret, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	b, err := newMailbox(t.Context(), root, models.MinerRepository{URL: testMailboxURL}, secret)
	require.NoError(t, err)
	_, err = b.git(t.Context(), nil, "init", "--bare", "--quiet", remote)
	require.NoError(t, err)
	return b, remote
}

func TestMailboxRejectsStaleCachedEvidence(t *testing.T) {
	b, remote := localMailbox(t)
	ctx := t.Context()
	name := "task/offer"
	id, err := b.publish(ctx, b.artifacts, name, "first")
	require.NoError(t, err)
	newer, err := b.publish(ctx, b.artifacts, "different/offer", "different")
	require.NoError(t, err)
	_, err = b.git(ctx, nil, "--git-dir="+remote, "update-ref", branchRoot+name, newer, id)
	require.NoError(t, err)
	var data string
	_, err = b.read(ctx, b.artifacts, name, id, &data)
	require.Error(t, err)
	require.Empty(t, data)
	_, err = b.read(ctx, b.artifacts, name, newer, &data)
	require.ErrorContains(t, err, badSignature)
}

func TestMailboxChecksPinnedSourceAndProbe(t *testing.T) {
	b, _ := localMailbox(t)
	ctx := t.Context()
	require.Equal(t, testMailboxURL, b.artifacts)
	require.NoError(t, b.probe(ctx))
	refs, err := b.list(ctx, b.source, "*")
	require.NoError(t, err)
	require.Empty(t, refs)
	name := "example/offer"
	id, err := b.publish(ctx, b.artifacts, name, "original")
	require.NoError(t, err)
	require.True(t, objectID.MatchString(id))
	_, err = b.publish(ctx, b.artifacts, name, "replacement")
	require.ErrorContains(t, err, artifactsAccessError)
	refs, err = b.list(ctx, b.source, "*/offer")
	require.NoError(t, err)
	require.Equal(t, map[string]string{name: id}, refs)
	var data string
	key, err := b.read(ctx, b.source, name, id, &data)
	require.NoError(t, err)
	require.Equal(t, base64.RawURLEncoding.EncodeToString(b.private.Public().(ed25519.PublicKey)), key)
	require.Equal(t, "original", data)
	root, err := b.materialize(ctx, id)
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(root, evidenceFile))
	require.NoDirExists(t, filepath.Join(root, ".git"))
	_, err = b.materialize(ctx, id)
	require.Error(t, err)
	_, err = b.materialize(ctx, "HEAD")
	require.Error(t, err)
	_, err = b.materialize(ctx, strings.Repeat("0", 40))
	require.Error(t, err)
	_, err = b.read(ctx, b.source, name, "HEAD", &data)
	require.Error(t, err)
	_, err = b.read(ctx, b.source, "unknown", id, &data)
	require.Error(t, err)
	_, err = b.publish(ctx, b.source, "bad", make(chan int))
	require.Error(t, err)
	b.artifacts = "https://example.invalid/unavailable.git"
	require.ErrorContains(t, b.probe(ctx), artifactsAccessError)
}

func TestMailboxURLAndKey(t *testing.T) {
	for _, value := range []string{"git@host.example:org/repo.git", "https://host.example:9443/org/repo.git", "ssh://git@host.example:8022/repo.git", "ssh://host.example/repo"} {
		require.NoError(t, ValidateURL(value))
	}
	for _, value := range []string{"", "file:///tmp/other", "http://host/example", "ext::run", "https://user:pass@host/path", "ssh://git:pass@host/repo", "git@host:../repo.git", "https://host/%2E%2e/repo", "ssh://host/%0Apath", "git@host:org/../repo", "https://host/path?token=secret", "ssh://-option/repo", "https://host/path#fragment"} {
		require.ErrorContains(t, ValidateURL(value), badRemote, value)
	}
	_, err := newMailbox(t.Context(), t.TempDir(), models.MinerRepository{URL: testMailboxURL, ArtifactsRepository: "http://example.invalid/"}, nil)
	require.ErrorContains(t, err, badRemote)
	const seedEnv = "DISPAT_TEST_SEED"
	for _, value := range []string{"", "not a key", "Zg"} {
		t.Setenv(seedEnv, value)
		_, err := signingKey(seedEnv)
		require.ErrorContains(t, err, signingError)
	}
	seed := bytes.Repeat([]byte{77}, ed25519.SeedSize)
	t.Setenv(seedEnv, base64.RawURLEncoding.EncodeToString(seed))
	key, err := signingKey(seedEnv)
	require.NoError(t, err)
	require.Equal(t, seed, key.Seed())
	require.NotEqual(t, nonce(), nonce())
	require.Equal(t, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", digest([]byte("abc")))
}

func TestBoundedBufferReadAndWrite(t *testing.T) {
	b := &boundedBuffer{limit: 3}
	_, err := b.ReadFrom(strings.NewReader("abc"))
	require.NoError(t, err)
	_, err = b.Write([]byte("d"))
	require.Error(t, err)
	_, err = b.ReadFrom(strings.NewReader("e"))
	require.Error(t, err)
	require.Equal(t, "abc", b.String())
}

func TestMailboxProbeRequiresLeaseCleanup(t *testing.T) {
	b, remote := localMailbox(t)
	ctx := t.Context()
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "parent"))
	_, err := b.git(ctx, nil, "--git-dir="+remote, "config", "receive.denyDeletes", "true")
	require.NoError(t, err)
	require.ErrorContains(t, b.probe(ctx), artifactsAccessError)
	refs, err := b.list(ctx, b.source, "probes/*")
	require.NoError(t, err)
	require.Len(t, refs, 1)
}

func TestMailboxRejectsMissingEvidence(t *testing.T) {
	b, _ := localMailbox(t)
	ctx := t.Context()
	_, err := b.git(ctx, nil, "commit", "-qm", "fixture", "--allow-empty")
	require.NoError(t, err)
	name := "test/offer"
	id, err := b.git(ctx, nil, "rev-parse", "HEAD")
	require.NoError(t, err)
	_, err = b.git(ctx, nil, "push", b.source, id+":"+branchRoot+name)
	require.NoError(t, err)
	var data string
	_, err = b.read(ctx, b.source, name, id, &data)
	require.Error(t, err)
	t.Setenv("GIT_AUTHOR_DATE", "invalid-date")
	_, err = b.publish(ctx, b.artifacts, "cannot-commit", "proposal")
	require.ErrorContains(t, err, "commit-tree")
	b.dir = filepath.Join(b.dir, "absent")
	_, err = b.publish(ctx, b.artifacts, "absent", "body")
	require.ErrorContains(t, err, "hash-object")
}
