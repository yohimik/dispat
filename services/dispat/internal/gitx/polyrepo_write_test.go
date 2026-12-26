package gitx

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func polyrepoGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

func TestPushReleaseRefusesTagsAfterBranchRejection(t *testing.T) {
	root, g := initRepo(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	polyrepoGit(t, root, "init", "-q", "--bare", remote)
	polyrepoGit(t, root, "remote", "add", "origin", remote)
	polyrepoGit(t, root, "push", "-q", "origin", "HEAD:refs/heads/main")
	require.NoError(t, os.WriteFile(filepath.Join(root, "next"), []byte("change"), 0o644))
	polyrepoGit(t, root, "add", "next")
	polyrepoGit(t, root, "commit", "-qm", "feat: change")
	require.NoError(t, g.CreateTag(context.Background(), "pkg@1.0.0", "release pkg@1.0.0", "HEAD"))
	hook := "#!/bin/sh\ncase \"$1\" in refs/heads/*) exit 1;; esac\n"
	require.NoError(t, os.WriteFile(filepath.Join(remote, "hooks", "update"), []byte(hook), 0o755))
	require.Error(t, g.PushRelease(context.Background(), "origin", "main", []string{"pkg@1.0.0"}, nil))
	assert.Empty(t, polyrepoGit(t, remote, "tag", "--list"), "a rejected branch cannot still publish the immutable tag")
	require.NoError(t, os.Remove(filepath.Join(remote, "hooks", "update")))
	require.NoError(t, g.PushRelease(context.Background(), "origin", "main", []string{"pkg@1.0.0"}, nil))
	sha, err := g.HeadSHA(context.Background())
	require.NoError(t, err)
	require.NoError(t, g.VerifyRemoteRelease(context.Background(), "origin", "pkg@1.0.0", sha))
	require.Error(t, g.VerifyRemoteRelease(context.Background(), "origin", "missing", sha))
	require.Error(t, g.VerifyRemoteRelease(context.Background(), "origin", "pkg@1.0.0", "wrong"))
}

func TestPushReleaseDetachedTagOnlyAndImmutableTags(t *testing.T) {
	root, g := initRepo(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	polyrepoGit(t, root, "init", "-q", "--bare", remote)
	polyrepoGit(t, root, "remote", "add", "origin", remote)
	polyrepoGit(t, root, "checkout", "-q", "--detach")
	require.NoError(t, g.CreateTag(context.Background(), "pkg@1.0.0", "release", "HEAD"))
	require.NoError(t, g.PushRelease(context.Background(), "origin", "", []string{"pkg@1.0.0"}, nil))
	before := polyrepoGit(t, remote, "rev-parse", "refs/tags/pkg@1.0.0")
	require.NoError(t, g.CreateTagForce(context.Background(), "pkg@1.0.0", "changed message", "HEAD"))
	require.Error(t, g.PushRelease(context.Background(), "origin", "", []string{"pkg@1.0.0"}, nil))
	assert.Equal(t, before, polyrepoGit(t, remote, "rev-parse", "refs/tags/pkg@1.0.0"))
	require.NoError(t, g.PushRelease(context.Background(), "origin", "", nil, []string{"pkg@1.0.0"}))
	assert.NotEqual(t, before, polyrepoGit(t, remote, "rev-parse", "refs/tags/pkg@1.0.0"))
}

// settlingFixture is a repository whose remote holds a publication receipt
// for pkg@1.0.0 at the pushed commit, with a release commit and its tag made
// locally on top.
func settlingFixture(t *testing.T) (root, remote string, g *LocalGitx, receipt Receipt) {
	t.Helper()
	ctx := context.Background()
	root, g = initRepo(t)
	remote = filepath.Join(t.TempDir(), "remote.git")
	polyrepoGit(t, root, "init", "-q", "--bare", remote)
	polyrepoGit(t, root, "remote", "add", "origin", remote)
	polyrepoGit(t, root, "push", "-q", "origin", "HEAD:refs/heads/main")
	planned := polyrepoGit(t, root, "rev-parse", "HEAD")
	receipt, err := g.WriteReceipt(ctx, Receipt{Tag: "pkg@1.0.0", Package: "pkg", Version: "1.0.0", Commit: planned})
	require.NoError(t, err)
	_, err = g.PushReceipt(ctx, "origin", receipt)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "CHANGELOG.md"), []byte("release"), 0o644))
	polyrepoGit(t, root, "add", "CHANGELOG.md")
	polyrepoGit(t, root, "commit", "-qm", "chore(release): pkg@1.0.0")
	require.NoError(t, g.CreateTag(ctx, "pkg@1.0.0", "release pkg@1.0.0", "HEAD"))
	return root, remote, g, receipt
}

func TestPushReleaseSettlingReceiptIsOneUpdate(t *testing.T) {
	ctx := context.Background()
	root, remote, g, receipt := settlingFixture(t)
	push := SettlingReleasePush{Remote: "origin", Branch: "main", Tags: []string{"pkg@1.0.0"}, Receipt: receipt}
	hook := "#!/bin/sh\ncase \"$1\" in refs/heads/*) exit 1;; esac\n"
	require.NoError(t, os.WriteFile(filepath.Join(remote, "hooks", "update"), []byte(hook), 0o755))

	require.Error(t, g.PushReleaseSettlingReceipt(ctx, push))
	assert.Empty(t, polyrepoGit(t, remote, "tag", "--list"), "a refused branch writes no tag")
	assert.Equal(t, receipt.Object, polyrepoGit(t, remote, "rev-parse", receipt.Ref()), "and removes no receipt")

	require.NoError(t, os.Remove(filepath.Join(remote, "hooks", "update")))
	require.NoError(t, g.PushReleaseSettlingReceipt(ctx, push))
	head := polyrepoGit(t, root, "rev-parse", "HEAD")
	assert.Equal(t, head, polyrepoGit(t, remote, "rev-parse", "refs/heads/main"))
	assert.Equal(t, head, polyrepoGit(t, remote, "rev-parse", "refs/tags/pkg@1.0.0^{commit}"))
	assert.Empty(t, polyrepoGit(t, remote, "for-each-ref", ReceiptRefPrefix))
}

func TestPushReleaseSettlingReceiptReportsALostLease(t *testing.T) {
	ctx := context.Background()
	_, remote, g, receipt := settlingFixture(t)
	polyrepoGit(t, remote, "update-ref", "-d", receipt.Ref())

	err := g.PushReleaseSettlingReceipt(ctx, SettlingReleasePush{
		Remote: "origin", Branch: "main", Tags: []string{"pkg@1.0.0"}, Receipt: receipt})
	require.ErrorIs(t, err, ErrLeaseRejected)
	assert.Empty(t, polyrepoGit(t, remote, "tag", "--list"), "nothing of the update landed")
	require.Error(t, g.PushReleaseSettlingReceipt(ctx, SettlingReleasePush{Remote: "origin", Receipt: receipt}),
		"a push that settles a receipt carries its tag")
}
