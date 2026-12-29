// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"fmt"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	retirementMissingNativeEvidence = "execution: task %q at destination %q cannot retire: %s"
	retirementNativeIdentityMissing = "the task has no exact package, version and native destination in the pinned plan"
	retirementNativeAmbiguous       = "multiple accepted claims have no single exact native outcome"
	retirementNativeUnsettled       = "the accepted claim has no authenticated terminal or definitive request fence"
	retirementNativeFailed          = "the accepted claim has no proof of an exact publication or a definitive no-effect fence"
	retirementNativeOpaque          = "the pinned external publisher has no authenticated exact artifact and request settlement"
	retirementNativeGitHub          = "the pinned GitHub publication has no authenticated exact release and request settlement"
	retirementNativeRecordMissing   = "the terminal lacks the exact authoritative Git tag object and peeled target"
	retirementNativeUnexpectedTag   = "the destination already holds a tag without a matching authenticated native outcome"
	retirementNativeTagReadFailed   = "the authoritative Git tag cannot be read"
	retirementNativeTagChanged      = "the authoritative Git tag object or peeled target differs from the signed outcome"
	retirementGitLocalDestination   = "local Git repository"
	retirementGitRemoteDestination  = "native Git lock repository"
)

type retirementNativeProof struct {
	Task       string `json:"task"`
	Repository string `json:"repository"`
	Package    string `json:"package"`
	Version    string `json:"version"`
	Tag        string `json:"tag"`
	Claim      string `json:"claim,omitempty"`
	Terminal   string `json:"terminal,omitempty"`
	Object     string `json:"object,omitempty"`
	Target     string `json:"target,omitempty"`
	Deferred   bool   `json:"deferred,omitempty"`
}

func (a *App) verifyRetirementEffects(ctx context.Context, identity firstRunIdentity,
	opened *openedRetainedRelease, stopped retirementLedger) ([]retirementNativeProof, error) {
	claims := make(map[string][]retirementPickupKey)
	for key := range stopped.claims {
		claims[key.task] = append(claims[key.task], key)
	}
	var proofs []retirementNativeProof
	deferred := make(map[string]bool)
	for _, spec := range opened.retained.Carrier.Tasks {
		if !spec.LocalAuthority || spec.Virtual {
			continue
		}
		proof, err := a.verifyRetirementEffect(ctx, retirementEffectQuery{
			identity: identity, opened: opened, stopped: stopped, spec: spec, claims: claims[spec.Task],
			readOutcome: opened.mailbox.ReadChoreographyLocalOutcome,
		})
		if err != nil {
			return nil, err
		}
		if proof.Deferred {
			if deferred[proof.Tag] {
				return nil, fmt.Errorf(retainedReleaseDuplicateDeferredTagErrorFormat, proof.Tag)
			}
			deferred[proof.Tag] = true
		}
		proofs = append(proofs, proof)
	}
	if err := a.verifyDeferredTagInventory(ctx, deferredTagInventoryCheck{
		Identity: identity, Expected: deferred, Push: opened.plan.app.cfg.Commit.IsPushEnabled(), RequireSnapshot: true,
	}); err != nil {
		return nil, err
	}
	return proofs, nil
}

type retirementEffectQuery struct {
	identity    firstRunIdentity
	opened      *openedRetainedRelease
	stopped     retirementLedger
	spec        execution.ChoreographyTaskSpec
	claims      []retirementPickupKey
	readOutcome func(context.Context, execution.ChoreographyRunBinding, execution.ChoreographyEvent,
		execution.ChoreographyTaskSpec) (execution.ChoreographyLocalOutcome, error)
}

func (a *App) verifyRetirementEffect(ctx context.Context, q retirementEffectQuery) (retirementNativeProof, error) {
	var proof retirementNativeProof
	rel := q.opened.plan.plan.Releases[q.spec.Package]
	if rel == nil || rel.Pkg == nil || rel.Pkg.Space == nil {
		return proof, fmt.Errorf(retirementMissingNativeEvidence, q.spec.Task, q.spec.Package, retirementNativeIdentityMissing)
	}
	pkg, tag := rel.Pkg, rel.TagName()
	destination := fmt.Sprintf("%s %s", retirementGitLocalDestination, tag)
	commit, err := q.opened.plan.app.releaseCommitConfig(pkg.Repository)
	if err != nil {
		return proof, err
	}
	pushed := commit.IsPushEnabled() || commit.IsTagPushEnabled()
	prepared, locked := q.identity.PreparedLocks[pkg.Repository]
	if pushed {
		destination = fmt.Sprintf("%s %s tag %s", retirementGitRemoteDestination, gitx.RedactURL(prepared.Remote), tag)
		if !locked || prepared.Run != q.identity.Run || prepared.Remote == retainedRunAbsentValueText {
			return proof, fmt.Errorf(retirementMissingNativeEvidence, q.spec.Task, destination, retirementNativeIdentityMissing)
		}
	}
	report := func(reason string) error {
		return fmt.Errorf(retirementMissingNativeEvidence, q.spec.Task, destination, reason)
	}
	if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(retirementEffectReadMessage,
			logger.Str(execution.ChoreographyRunLogField, q.identity.Run),
			logger.Str(execution.ChoreographyTaskLogField, q.spec.Task),
			logger.Str("destination", destination),
		)
	}
	if len(q.claims) > retainedReleaseSinglePublicationCount {
		return proof, report(retirementNativeAmbiguous)
	}
	accepted := len(q.claims) != retainedRunNoEntriesCount
	if accepted && hasExternalRetirementPublisher(pkg.Space) {
		return proof, fmt.Errorf(retirementMissingNativeEvidence, q.spec.Task,
			fmt.Sprintf("publisher of %s %s (tag %s) configured by the pinned release policy", pkg.Name, rel.Next, tag), retirementNativeOpaque)
	}
	if accepted && pkg.GitHub.IsRecorded(string(rel.Channel)) {
		return proof, fmt.Errorf(retirementMissingNativeEvidence, q.spec.Task,
			fmt.Sprintf("GitHub release %s/%s %s", pkg.GitHub.Owner, pkg.GitHub.Repo, tag), retirementNativeGitHub)
	}
	proof = retirementNativeProof{Task: q.spec.Task, Repository: pkg.Repository, Package: pkg.Name,
		Version: rel.Next.String(), Tag: tag}
	if accepted {
		key := q.claims[0]
		claim := q.stopped.claims[key]
		final, settled := q.stopped.final[key]
		if !settled {
			return proof, report(retirementNativeUnsettled)
		}
		if !final.Succeeded {
			return proof, report(retirementNativeFailed)
		}
		outcome, err := q.readOutcome(ctx, q.opened.bootstrap.ChoreographyRunBinding, final, q.spec)
		if err != nil {
			return proof, fmt.Errorf(retainedReleaseEffectUnauthenticErrorFormat, q.spec.Task, err)
		}
		effect := outcome.EffectEvidence
		if outcome.PackageOutcome == string(release.OutcomeRecordBlocked) {
			return proof, report(retirementNativeRecordMissing)
		}
		if outcome.ClaimOID != claim.TaskOID || effect.Repository != pkg.Repository ||
			effect.Package != pkg.Name || effect.Tag != tag || effect.Version != rel.Next.String() ||
			effect.PlanDigest != q.opened.bootstrap.PlanDigest ||
			effect.Operation != q.spec.Kind || effect.Attempt != key.attempt {
			return proof, report(retirementNativeIdentityMissing)
		}
		wantMode := releaseRecordingMode(commit)
		if q.opened.plan.app.workspace == nil && commit.IsEnabled() {
			wantMode = releaseEffectDeferredFinalizeMode
		}
		if effect.RecordingMode != wantMode {
			return proof, report(retirementNativeIdentityMissing)
		}
		proof.Claim, proof.Terminal = claim.TaskOID, final.TaskOID
		proof.Object, proof.Target = effect.TagObject, effect.TagTarget
		if wantMode == releaseEffectDeferredFinalizeMode {
			intent := q.identity.DeferredTags[tag]
			if intent.Tag != tag || intent.ReceiptObject != effect.ReceiptObject ||
				intent.ReceiptCommit != effect.ReceiptCommit ||
				(pushed && effect.ReceiptObject == retainedRunAbsentValueText) ||
				(effect.PreparedTarget != retainedRunAbsentValueText && effect.PreparedTarget != intent.Target) {
				return proof, report(retirementNativeRecordMissing)
			}
			proof.Object, proof.Target, proof.Deferred = intent.Object, intent.Target, true
		}
		if proof.Object == retainedRunAbsentValueText || proof.Target == retainedRunAbsentValueText ||
			(effect.PreparedTarget != retainedRunAbsentValueText && effect.PreparedTarget != proof.Target) {
			return proof, report(retirementNativeRecordMissing)
		}
	}

	// With the exact signed stop and full verified graph history, a task
	// with no accepted claim could never have issued its native request.
	// We still read its exact authoritative Git destination.
	path, pathErr := pinnedLiveRepositoryPath(a.root, q.opened.bootstrap.PinnedInputs.Repositories, pkg.Repository)
	if pathErr != nil {
		return proof, pathErr
	}
	git := &gitx.LocalGitx{Dir: path, Log: a.log}
	var object, target string
	if pushed {
		object, err = git.RemoteTagObject(ctx, prepared.Remote, tag)
		if err == nil && object != retainedRunAbsentValueText && accepted {
			target, err = git.RemoteTagCommit(ctx, prepared.Remote, tag)
		}
	} else {
		var exists bool
		exists, err = git.TagExists(ctx, tag)
		if err == nil && exists {
			object, err = git.TagObject(ctx, tag)
			if err == nil && accepted {
				target, err = git.ResolveCommit(ctx, tag)
			}
		}
	}
	if err != nil {
		return proof, fmt.Errorf("%w: %w", report(retirementNativeTagReadFailed), err)
	}
	if !accepted && object != retainedRunAbsentValueText {
		return proof, report(retirementNativeUnexpectedTag)
	}
	if accepted && (object != proof.Object || target != proof.Target) {
		return proof, report(retirementNativeTagChanged)
	}
	return proof, nil
}

func hasExternalRetirementPublisher(space *model.Space) bool {
	return len(space.PublishScript)+len(space.BeforePublishScript)+len(space.PostPublishScript)+len(space.LoginScript) > retainedRunNoEntriesCount
}
