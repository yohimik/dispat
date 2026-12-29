// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	retirementProofFile     = "retirement.json"
	retirementProofVersion  = 1
	retirementProofLimit    = 16 << 20
	retirementPrepared      = "prepared"
	retirementReady         = "ready"
	retirementCompleted     = "completed"
	retirementReceiptPrefix = "refs/dispat/retirement-locks/"
	retirementReleaseRef    = "refs/tags/" + release.LockTagName
)

type retirementEvidence struct {
	Head     string          `json:"head"`
	Evidence json.RawMessage `json:"proof"`
}

type retirementLock struct {
	Repository        string `json:"repository"`
	Directory         string `json:"directory"`
	DestinationDigest string `json:"destinationDigest"`
	Ref               string `json:"ref"`
	Object            string `json:"object"`
}

type retirementProof struct {
	Version        int                `json:"version"`
	Action         string             `json:"action"`
	Nonce          string             `json:"nonce"`
	Stage          string             `json:"stage"`
	Checkout       string             `json:"checkout"`
	CheckoutID     string             `json:"checkoutId"`
	Run            string             `json:"run"`
	Generation     string             `json:"generation"`
	BootstrapOID   string             `json:"bootstrapOid"`
	LedgerRootOID  string             `json:"ledgerRootOid"`
	IdentityDigest string             `json:"identityDigest"`
	Evidence       retirementEvidence `json:"evidence"`
	Locks          []retirementLock   `json:"locks"`
}

// openRetirementJournal holds the normal checkout and run gates without
// creating an active locator, including when a successful retry finds a
// newer active run or a locator removal whose acknowledgement was lost.
func openRetirementJournal(gitDir, run string) (*firstRunJournal, error) {
	if !validJournalRun(run) || !filepath.IsAbs(gitDir) {
		return nil, fmt.Errorf("execution: invalid checkout retirement identity")
	}
	gitDir, err := filepath.EvalSymlinks(gitDir)
	if err != nil {
		return nil, err
	}
	application := filepath.Join(gitDir, firstRunJournalApplicationDirectoryName)
	base := filepath.Join(application, firstRunJournalRunsDirectoryName)
	dir := filepath.Join(base, run)
	for _, path := range []string{application, base, dir} {
		if err := requirePrivateDirectory(path); err != nil {
			return nil, fmt.Errorf("execution: retained run %s is unavailable in this checkout: %w", run, err)
		}
	}
	gate, err := openPrivateRunLock(filepath.Join(base, firstRunJournalCheckoutLockFileName))
	if err != nil {
		return nil, fmt.Errorf(firstRunJournalCheckoutAlreadyOwnedErrorFormat, err)
	}
	lock, err := openPrivateRunLock(filepath.Join(dir, firstRunJournalOwnerLockFileName))
	if err != nil {
		return nil, errors.Join(fmt.Errorf(firstRunJournalRunAlreadyOwnedErrorFormat, run, err), gate.Close())
	}
	return &firstRunJournal{dir: dir, run: run, lock: lock, gate: gate}, nil
}

func readRetirementProof(j *firstRunJournal) (*retirementProof, error) {
	path := filepath.Join(j.dir, retirementProofFile)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > retirementProofLimit {
		return nil, fmt.Errorf("execution: retirement proof is not a private bounded file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) {
		return nil, fmt.Errorf("execution: retirement proof was replaced while opening it")
	}
	data, err := io.ReadAll(io.LimitReader(file, retirementProofLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > retirementProofLimit {
		return nil, fmt.Errorf("execution: retirement proof exceeds its read limit")
	}
	var proof retirementProof
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&proof); err != nil {
		return nil, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("execution: retirement proof contains trailing content")
	}
	checkout, checkoutID, err := retirementCheckout(j)
	if err != nil {
		return nil, err
	}
	if proof.Version != retirementProofVersion || proof.Run != j.run || proof.Checkout != checkout || proof.CheckoutID != checkoutID ||
		(proof.Stage != retirementPrepared && proof.Stage != retirementReady && proof.Stage != retirementCompleted) ||
		!validJournalObjectOID(proof.Evidence.Head) || !json.Valid(proof.Evidence.Evidence) || proof.Action != retirementAction(proof) {
		return nil, fmt.Errorf("execution: retirement proof identity differs from this retained checkout")
	}
	return &proof, nil
}

func retirementCheckout(j *firstRunJournal) (string, string, error) {
	base := filepath.Dir(j.dir)
	checkout := filepath.Dir(filepath.Dir(base))
	// Verify the locked descriptors still name the protected paths. The old
	// descriptor alone cannot authorize an unlink after a path replacement.
	for _, binding := range []struct {
		file *os.File
		path string
	}{
		{j.gate, filepath.Join(base, firstRunJournalCheckoutLockFileName)},
		{j.lock, filepath.Join(j.dir, firstRunJournalOwnerLockFileName)},
	} {
		if binding.file == nil {
			return "", "", fmt.Errorf("execution: retirement requires the checkout and retained run gates")
		}
		opened, err := binding.file.Stat()
		if err != nil {
			return "", "", err
		}
		current, err := os.Lstat(binding.path)
		if err != nil || !os.SameFile(opened, current) {
			return "", "", fmt.Errorf("execution: a protected retirement gate was replaced")
		}
	}
	identity, err := retirementDirectoryID(checkout)
	return checkout, identity, err
}

func retirementHash(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func retirementAction(proof retirementProof) string {
	proof.Action, proof.Stage = "", ""
	data, err := json.Marshal(proof)
	if err != nil {
		return ""
	}
	return retirementHash(data)
}

func retirementIdentityDigest(identity firstRunIdentity) string {
	data, _ := json.Marshal(identity)
	return retirementHash(data)
}

func writeRetirementProof(j *firstRunJournal, proof retirementProof) error {
	data, err := json.Marshal(proof)
	if err != nil {
		return err
	}
	if len(data) > retirementProofLimit {
		return fmt.Errorf("execution: retirement proof exceeds its write limit")
	}
	path := filepath.Join(j.dir, retirementProofFile)
	if err := fsx.WriteFileAtomic(path, data, firstRunJournalPrivateFileMode); err != nil {
		return err
	}
	return syncRetirementProof(j)
}

func syncRetirementProof(j *firstRunJournal) error {
	file, err := os.Open(filepath.Join(j.dir, retirementProofFile))
	if err != nil {
		return err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	return syncRunDirectory(j.dir)
}

type retirementLockTransport interface {
	RetirementLockRefs(context.Context, string, string) (lock, receipt string, err error)
	ReturnRetirementLock(context.Context, string, string, string) error
}

type retirementLockTarget struct {
	retirementLock
	remote string
	git    retirementLockTransport
}

func (a *App) retirementTargets(ctx context.Context, identity firstRunIdentity) ([]retirementLockTarget, error) {
	var keys []string
	for repository := range identity.PreparedLocks {
		keys = append(keys, repository)
	}
	slices.Sort(keys)
	targets := make([]retirementLockTarget, 0, len(keys))
	destinations := make(map[string]string, len(keys))
	for _, repository := range keys {
		prepared := identity.PreparedLocks[repository]
		if (a.workspace == nil && repository != "") || (a.workspace != nil && a.workspace.RepositoryByName(repository) == nil) {
			return nil, fmt.Errorf("execution: retirement repository %q is absent from the checkout", repository)
		}
		git := a.openRepositoryGit(repository)
		dir, err := git.GitDir(ctx)
		if err != nil {
			return nil, fmt.Errorf("execution: locating retirement repository %q: %w", repository, err)
		}
		remote, err := lockDestination(ctx, git, prepared.Remote, a.log)
		if err != nil {
			return nil, fmt.Errorf("execution: resolving retirement lock destination for %q: %w", repository, err)
		}
		if prior, exists := destinations[remote]; exists {
			return nil, fmt.Errorf("execution: retirement repositories %q and %q share a lock destination", prior, repository)
		}
		destinations[remote] = repository
		targets = append(targets, retirementLockTarget{retirementLock: retirementLock{
			Repository: repository, Directory: dir, DestinationDigest: retirementHash([]byte(remote)),
			Ref: retirementReleaseRef, Object: prepared.Object}, remote: remote, git: git})
	}
	return targets, nil
}

func retirementReceiptRef(proof retirementProof, repository string) string {
	return retirementReceiptPrefix + proof.Run + "/" + proof.Action + "/" + retirementHash([]byte(repository))
}

func (a *App) retirementLockReturned(ctx context.Context, proof retirementProof, target retirementLockTarget) (bool, error) {
	read, cancel := context.WithTimeout(ctx, retainedRunLockReadTimeoutSeconds*time.Second)
	defer cancel()
	ref := retirementReceiptRef(proof, target.Repository)
	lock, receipt, err := target.git.RetirementLockRefs(read, target.remote, ref)
	if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug("read retirement lock and receipt",
			logger.Str("run", proof.Run),
			logger.Str("repository", target.Repository),
			logger.Str("remote", gitx.RedactURL(target.remote)),
		)
	}
	if err != nil {
		return false, fmt.Errorf("execution: reading retirement lock for repository %q: %w", target.Repository, err)
	}
	switch {
	case lock != "" && lock != target.Object:
		return false, fmt.Errorf("execution: retirement lock for repository %q was replaced", target.Repository)
	case receipt != "" && (receipt != target.Object || lock != ""):
		return false, fmt.Errorf("execution: retirement lock for repository %q conflicts with its return receipt", target.Repository)
	case lock == "" && receipt == "":
		return false, fmt.Errorf("execution: retirement lock for repository %q is absent without its exact return receipt", target.Repository)
	case receipt == target.Object:
		return true, nil
	default:
		return false, nil
	}
}

func (a *App) finishRetirement(ctx context.Context, j *firstRunJournal, identity firstRunIdentity,
	evidence retirementEvidence, verify func(context.Context) error) error {
	proof, err := readRetirementProof(j)
	if err != nil {
		return err
	}
	active, err := readActiveRun(filepath.Join(filepath.Dir(j.dir), firstRunJournalActiveLocatorFileName))
	if err != nil {
		return err
	}
	identityDigest := retirementIdentityDigest(identity)
	if proof != nil && (proof.IdentityDigest != identityDigest || proof.Run != identity.Run || proof.Generation != identity.Generation ||
		proof.BootstrapOID != identity.BootstrapOID || proof.LedgerRootOID != identity.LedgerRootOID) {
		return fmt.Errorf("execution: retirement proof differs from the retained run identity")
	}
	if proof != nil {
		if err := syncRetirementProof(j); err != nil {
			return a.retirementWriteFailure(identity.Run, "synchronizing retained retirement proof", err)
		}
	}
	if active != identity.Run {
		if proof == nil || (proof.Stage != retirementReady && proof.Stage != retirementCompleted) {
			return fmt.Errorf("execution: no completed retirement proof for the inactive run %s", identity.Run)
		}
		if err := syncRunDirectory(filepath.Dir(j.dir)); err != nil {
			return a.retirementWriteFailure(identity.Run, "synchronizing the retired checkout locator", err)
		}
		return a.markRetirementComplete(j, proof)
	}
	if verify == nil || !validJournalObjectOID(evidence.Head) || !json.Valid(evidence.Evidence) {
		return fmt.Errorf("execution: retirement requires the authenticated stopped head and evidence")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, evidence.Evidence); err != nil {
		return err
	}
	evidence.Evidence = compact.Bytes()
	targets, err := a.retirementTargets(ctx, identity)
	if err != nil {
		return err
	}
	locks := make([]retirementLock, 0, len(targets))
	for _, target := range targets {
		locks = append(locks, target.retirementLock)
	}
	if proof != nil {
		if proof.Stage == retirementCompleted || proof.Evidence.Head != evidence.Head ||
			!bytes.Equal(proof.Evidence.Evidence, evidence.Evidence) || !slices.Equal(proof.Locks, locks) {
			return fmt.Errorf("execution: retirement evidence or prepared locks differ from the durable proof")
		}
	} else {
		checkout, checkoutID, err := retirementCheckout(j)
		if err != nil {
			return err
		}
		var nonce [32]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return err
		}
		proof = &retirementProof{Version: retirementProofVersion, Nonce: hex.EncodeToString(nonce[:]), Stage: retirementPrepared,
			Checkout: checkout, CheckoutID: checkoutID, Run: identity.Run, Generation: identity.Generation,
			BootstrapOID: identity.BootstrapOID, LedgerRootOID: identity.LedgerRootOID,
			IdentityDigest: identityDigest, Evidence: evidence, Locks: locks}
		proof.Action = retirementAction(*proof)
		for _, target := range targets {
			returned, err := a.retirementLockReturned(ctx, *proof, target)
			if err != nil {
				return err
			}
			if returned {
				return fmt.Errorf("execution: a retirement receipt exists before its proof")
			}
		}
		if err := a.verifyRetirementMutation(ctx, j, *proof, verify); err != nil {
			return err
		}
		if err := writeRetirementProof(j, *proof); err != nil {
			return a.retirementWriteFailure(identity.Run, "storing retirement proof", err)
		}
		logbridge.FromZerolog(a.log).Info("stored the retirement proof",
			logger.Str("run", identity.Run),
			logger.Str("action", proof.Action),
		)
	}
	return a.returnRetirementLocks(ctx, j, proof, targets, verify)
}

func (a *App) verifyRetirementMutation(ctx context.Context, j *firstRunJournal, proof retirementProof,
	verify func(context.Context) error) error {
	if err := verify(ctx); err != nil {
		return err
	}
	checkout, checkoutID, err := retirementCheckout(j)
	if err != nil {
		return err
	}
	if checkout != proof.Checkout || checkoutID != proof.CheckoutID {
		return fmt.Errorf("execution: checkout identity changed during retirement")
	}
	active, err := readActiveRun(filepath.Join(filepath.Dir(j.dir), firstRunJournalActiveLocatorFileName))
	if err != nil {
		return err
	}
	identity, err := j.read()
	if err != nil {
		return err
	}
	if active != proof.Run || retirementIdentityDigest(identity) != proof.IdentityDigest {
		return fmt.Errorf("execution: retained run ownership changed during retirement")
	}
	return ctx.Err()
}

func (a *App) returnRetirementLocks(ctx context.Context, j *firstRunJournal, proof *retirementProof,
	targets []retirementLockTarget, verify func(context.Context) error) error {
	for index, target := range targets {
		if err := a.verifyRetirementMutation(ctx, j, *proof, verify); err != nil {
			return err
		}
		// Reread the complete set on every return. A replacement in any
		// repository stops outstanding mutations, including after a cut.
		states, err := a.retirementLockStates(ctx, *proof, targets)
		if err != nil {
			return err
		}
		if states[index] {
			continue
		}
		if err := checkRetirementProof(j, *proof); err != nil {
			return err
		}
		write, cancel := context.WithTimeout(ctx, retainedRunLockDeleteTimeoutSeconds*time.Second)
		writeErr := target.git.ReturnRetirementLock(write, target.remote, retirementReceiptRef(*proof, target.Repository), target.Object)
		cancel()
		returned, err := a.retirementLockReturned(context.WithoutCancel(ctx), *proof, target)
		if err != nil || !returned {
			return a.retirementWriteFailure(proof.Run, fmt.Sprintf("returning the release lock for repository %q", target.Repository),
				errors.Join(writeErr, err, fmt.Errorf("exact lock return was not established")))
		}
		logbridge.FromZerolog(a.log).Info("returned the prepared release lock",
			logger.Str("run", proof.Run),
			logger.Str("repository", target.Repository),
		)
	}
	if err := a.verifyRetirementMutation(ctx, j, *proof, verify); err != nil {
		return err
	}
	if err := a.requireReturnedRetirementLocks(ctx, *proof, targets); err != nil {
		return err
	}
	if err := checkRetirementProof(j, *proof); err != nil {
		return err
	}
	if proof.Stage != retirementReady {
		proof.Stage = retirementReady
		if err := writeRetirementProof(j, *proof); err != nil {
			return a.retirementWriteFailure(proof.Run, "storing verified lock returns", err)
		}
		logbridge.FromZerolog(a.log).Info("recorded the verified retirement lock returns",
			logger.Str("run", proof.Run),
		)
	}
	if err := a.verifyRetirementMutation(ctx, j, *proof, verify); err != nil {
		return err
	}
	if err := a.requireReturnedRetirementLocks(ctx, *proof, targets); err != nil {
		return err
	}
	if err := checkRetirementProof(j, *proof); err != nil {
		return err
	}
	if err := j.markCompleted(); err != nil {
		return a.retirementWriteFailure(proof.Run, "retiring the checkout locator", err)
	}
	logbridge.FromZerolog(a.log).Info("retired the checkout locator",
		logger.Str("run", proof.Run),
	)
	return a.markRetirementComplete(j, proof)
}

func (a *App) retirementLockStates(ctx context.Context, proof retirementProof, targets []retirementLockTarget) ([]bool, error) {
	states := make([]bool, len(targets))
	for index, target := range targets {
		returned, err := a.retirementLockReturned(ctx, proof, target)
		if err != nil {
			return nil, err
		}
		states[index] = returned
	}
	return states, nil
}

func (a *App) requireReturnedRetirementLocks(ctx context.Context, proof retirementProof, targets []retirementLockTarget) error {
	states, err := a.retirementLockStates(ctx, proof, targets)
	if err != nil {
		return err
	}
	for index, returned := range states {
		if !returned {
			return fmt.Errorf("execution: retirement lock return for repository %q is no longer established", targets[index].Repository)
		}
	}
	return nil
}

func checkRetirementProof(j *firstRunJournal, expected retirementProof) error {
	current, err := readRetirementProof(j)
	if err != nil {
		return err
	}
	if current == nil || current.Action != expected.Action || current.Stage != expected.Stage {
		return fmt.Errorf("execution: durable retirement proof changed during recovery")
	}
	return nil
}

func (a *App) markRetirementComplete(j *firstRunJournal, proof *retirementProof) error {
	if proof.Stage == retirementCompleted {
		return nil
	}
	proof.Stage = retirementCompleted
	if err := writeRetirementProof(j, *proof); err != nil {
		return a.retirementWriteFailure(proof.Run, "recording completed retirement", err)
	}
	logbridge.FromZerolog(a.log).Info("recorded completed checkout retirement",
		logger.Str("run", proof.Run),
	)
	return nil
}

func (a *App) retirementWriteFailure(run, operation string, err error) error {
	logbridge.FromZerolog(a.log).Error(operation,
		logger.Str("run", run),
		logger.Err(err),
	)
	return fmt.Errorf("execution: %s: %w", operation, err)
}
