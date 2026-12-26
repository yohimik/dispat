package gitx

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// PushRelease writes a repository's branch and release refs without forcing
// immutable tags. Only explicitly moving aliases may replace a remote ref.
// An empty branch pushes tags only, including from a detached checkout.
func (c *LocalGitx) PushRelease(ctx context.Context, remote, branch string, tags, moving []string) error {
	refs := make([]string, 0, len(tags)+len(moving))
	branchRef := ""
	if branch != "" {
		if err := ValidRefName("refs/heads/" + branch); err != nil {
			return fmt.Errorf("invalid release branch %q: %w", branch, err)
		}
		branchRef = "HEAD:refs/heads/" + branch
	}
	for _, tag := range tags {
		if err := ValidRefName("refs/tags/" + tag); err != nil {
			return err
		}
		refs = append(refs, "refs/tags/"+tag+":refs/tags/"+tag)
	}
	for _, tag := range moving {
		if err := ValidRefName("refs/tags/" + tag); err != nil {
			return err
		}
		refs = append(refs, "+refs/tags/"+tag+":refs/tags/"+tag)
	}
	if branchRef != "" {
		if _, err := c.run(ctx, "push", "--", remote, branchRef); err != nil {
			return classifyPush(err)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	_, err := c.run(ctx, append([]string{"push", "--", remote}, refs...)...)
	return classifyPush(err)
}

// SettlingReleasePush is one repository's release record on its way to the
// remote together with the publication receipt it settles.
type SettlingReleasePush struct {
	Remote string
	// Branch is the branch Revision is pushed to; empty pushes no branch.
	Branch   string
	Revision string
	Tags     []string
	Moving   []string
	Receipt  Receipt
}

const (
	settlingPushHeadRevisionText       = "HEAD"
	settlingPushNoTagErrorFormat       = "gitx: the release push that settles receipt %s carries no release tag"
	settlingPushUnreadReceiptErrorText = "settling receipt %s"
	// settlingPushStaleLeaseText is git's reason for a ref whose lease lost.
	// Under --atomic every other ref reports a rejection too, with a reason
	// of its own, so the receipt's line is read for this reason alone.
	settlingPushStaleLeaseText = "stale info"
)

// PushReleaseSettlingReceipt writes the branch, the release tags and the
// removal of the exact receipt object as one atomic update (CCME SPEC.md
// §19.4): the remote holds either the receipt or the record it stands in for,
// never neither. A remote without atomic pushes refuses, and the receipt stays.
// A lease lost on the receipt alone answers ErrLeaseRejected, so the caller
// can read whether the receipt is gone already.
func (c *LocalGitx) PushReleaseSettlingReceipt(ctx context.Context, push SettlingReleasePush) error {
	if len(push.Tags) == 0 {
		return fmt.Errorf(settlingPushNoTagErrorFormat, push.Receipt.Tag)
	}
	revision := push.Revision
	if revision == "" {
		revision = settlingPushHeadRevisionText
	}
	receiptRef := push.Receipt.Ref()
	args := []string{"push", "--atomic", "--porcelain", "--force-with-lease=" + receiptRef + ":" + push.Receipt.Object, "--", push.Remote}
	if push.Branch != "" {
		if err := ValidRefName("refs/heads/" + push.Branch); err != nil {
			return fmt.Errorf("invalid release branch %q: %w", push.Branch, err)
		}
		args = append(args, revision+":refs/heads/"+push.Branch)
	}
	for _, tag := range push.Tags {
		if err := ValidRefName("refs/tags/" + tag); err != nil {
			return err
		}
		args = append(args, "refs/tags/"+tag+":refs/tags/"+tag)
	}
	for _, tag := range push.Moving {
		if err := ValidRefName("refs/tags/" + tag); err != nil {
			return err
		}
		args = append(args, "+refs/tags/"+tag+":refs/tags/"+tag)
	}
	args = append(args, ":"+receiptRef)
	out, runErr := c.runStream(ctx, gitStream{}, args...)
	if runErr == nil {
		return nil
	}
	status, isReported := findPushStatus(out, receiptRef)
	if isReported && status.resolve() == pushStale && strings.Contains(status.summary, settlingPushStaleLeaseText) {
		return fmt.Errorf("gitx: %s on %s was not the receipt this checkout holds (%s): %w",
			receiptRef, RedactURL(push.Remote), status.formatReason(), ErrLeaseRejected)
	}
	return classifyPush(transportError(runErr, push.Remote, settlingPushUnreadReceiptErrorText, push.Receipt.Tag))
}

// VerifyRemoteRelease proves the immutable source tag is remotely available
// at the exact recorded revision before a control checkpoint can reference it.
func (c *LocalGitx) VerifyRemoteRelease(ctx context.Context, remote, tag, revision string) error {
	ref := "refs/tags/" + tag
	out, err := c.run(ctx, "ls-remote", "--", remote, ref, ref+"^{}")
	if err != nil {
		return err
	}
	var target, peeled string
	for _, line := range strings.Split(out, "\n") {
		sha, name, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if name == ref {
			target = sha
		}
		if name == ref+"^{}" {
			peeled = sha
		}
	}
	if peeled != "" {
		target = peeled
	}
	if target != revision {
		return fmt.Errorf("source tag %s at %s is not available from %s; record and push that source release before pushing its control checkpoint", tag, revision, RedactURL(remote))
	}
	return nil
}

// VerifyRemoteBranch proves a source revision is the configured remote branch
// tip before a control push makes a gitlink to it durable.
func (c *LocalGitx) VerifyRemoteBranch(ctx context.Context, remote, branch, revision string) error {
	ref := "refs/heads/" + branch
	out, err := c.run(ctx, "ls-remote", "--heads", "--", remote, ref)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(out, "\n") {
		sha, name, ok := strings.Cut(line, "\t")
		if ok && name == ref && sha == revision {
			return nil
		}
	}
	return fmt.Errorf("source revision %s is not available as %s/%s; push that source branch before pushing its control checkpoint", revision, RedactURL(remote), branch)
}

// GitlinkCommit resolves one exact gitlink entry from a tree without treating
// the repository-relative path as revision syntax.
func (c *LocalGitx) GitlinkCommit(ctx context.Context, revision, path string) (string, error) {
	out, err := c.run(ctx, "ls-tree", "-z", revision, "--", path)
	if err != nil {
		return "", err
	}
	for _, record := range strings.Split(out, "\x00") {
		metadata, gotPath, ok := strings.Cut(record, "\t")
		if !ok || gotPath != path {
			continue
		}
		fields := strings.Fields(metadata)
		if len(fields) == 3 && fields[0] == "160000" && fields[1] == "commit" {
			return fields[2], nil
		}
	}
	return "", fmt.Errorf("%s has no gitlink at %s", revision, path)
}

// RemoteURL returns the configured destination for a repository's records.
func (c *LocalGitx) RemoteURL(ctx context.Context, remote string) (string, error) {
	out, err := c.run(ctx, "remote", "get-url", remote)
	return strings.TrimSpace(out), err
}

// ErrAmbiguousPushDestination reports a configured remote whose pushes reach
// more than one URL. A lock taken on such a remote would exist in several
// places at once and coordinate nothing, so callers refuse rather than choose.
var ErrAmbiguousPushDestination = errors.New("release locking requires exactly one push destination")

// RemotePushURL resolves the single URL a remote pushes to, so a later cleanup
// cannot follow a mutated alias to a different destination. A remote Git
// cannot resolve by name at all is the caller's decision to make: the error is
// returned as written. An ambiguous remote wraps ErrAmbiguousPushDestination.
func (c *LocalGitx) RemotePushURL(ctx context.Context, remote string) (string, error) {
	out, err := c.run(ctx, "remote", "get-url", "--push", "--all", remote)
	if err != nil {
		return "", err
	}
	seen := map[string]bool{}
	var urls []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !seen[line] {
			seen[line] = true
			urls = append(urls, line)
		}
	}
	if len(urls) != 1 {
		return "", fmt.Errorf("remote %q has %d push destinations: %w", RedactURL(remote), len(urls), ErrAmbiguousPushDestination)
	}
	return urls[0], nil
}
