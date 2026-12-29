// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	retirementFeedWriteRefused   = "execution: checkout retirement cannot write the stopped run feed"
	retirementInvalidIdentity    = "execution: no complete retained release identity for run %q"
	retirementMissingStop        = "execution: run %q has no signed run-stopping fence; retained release exclusion stays held"
	retirementPostStopClaim      = "execution: accepted claim follows the signed stop"
	retirementAlreadySealed      = "execution: run %q already has a signed run seal; use normal release reconciliation"
	retirementWrongActive        = "execution: run %q is not the active locator of this checkout"
	retirementHeadChanged        = "execution: the signed stopped ledger head changed during retirement"
	retirementEvidenceChanged    = "execution: retirement evidence differs from the durable proof"
	retirementOpenPickup         = "execution: peer or first-node pickup %q for task %q on node %q has no exact terminal or fenced stop"
	retirementPickupProofFailed  = "execution: cannot authenticate finality for pickup %q of task %q: %w"
	retirementJournalReadMessage = "checking protected stopped run journal"
	retirementProofReadMessage   = "checking protected checkout retirement proof"
	retirementReleaseReadMessage = "checking retained release identity and signed stopped head"
	retirementEffectReadMessage  = "checking exact native retirement evidence"
)

type retirementReplay struct {
	execution.ChoreographyPersistable
}

func (retirementReplay) StopClaims(context.Context) (execution.ChoreographyEventCursor, error) {
	return execution.ChoreographyEventCursor{}, errors.New(retirementFeedWriteRefused)
}

// RetireRun reconciles only the named stopped release in its original checkout.
// The ordinary first-node startup path still requires its normal signed seal.
func (a *App) RetireRun(ctx context.Context, run string) (err error) {
	if a.returnJournal != nil {
		return errors.New(priorFirstRunAlreadyActiveError)
	}
	gitDir, err := a.git.GitDir(ctx)
	if err != nil {
		return err
	}
	journal, err := openRetirementJournal(gitDir, run)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, journal.close())
	}()
	if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(retirementJournalReadMessage,
			logger.Str(execution.ChoreographyRunLogField, run),
		)
	}
	identity, err := journal.read()
	if err != nil {
		return err
	}
	if identity.Run != run || identity.BootstrapOID == retainedRunAbsentValueText ||
		identity.LedgerRootOID == retainedRunAbsentValueText || len(identity.PreparedLocks) == retainedRunNoEntriesCount {
		return fmt.Errorf(retirementInvalidIdentity, run)
	}
	if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(retirementProofReadMessage,
			logger.Str(execution.ChoreographyRunLogField, run),
		)
	}
	proof, err := readRetirementProof(journal)
	if err != nil {
		return err
	}
	active, err := retirementActiveRun(journal)
	if err != nil {
		return err
	}
	if active == identity.Run && proof != nil && proof.Stage == retirementCompleted {
		return errors.New(retirementEvidenceChanged)
	}
	if active != identity.Run {
		if proof != nil && (proof.Stage == retirementReady || proof.Stage == retirementCompleted) {
			return a.finishRetirement(ctx, journal, identity, proof.Evidence, nil)
		}
		return fmt.Errorf(retirementWrongActive, identity.Run)
	}

	if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(retirementReleaseReadMessage,
			logger.Str(execution.ChoreographyRunLogField, run),
		)
	}
	opened, err := a.openRetainedRelease(ctx, journal, identity, true)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, opened.plan.close())
	}()
	stopped, err := readRetirementLedger(ctx, opened.persist, identity.Run)
	if err != nil {
		return err
	}
	if proof != nil && proof.Evidence.Head != stopped.head.OID {
		return errors.New(retirementHeadChanged)
	}
	feed, err := execution.OpenRetainedChoreographyFeed(ctx, execution.RetainedChoreographyFeedOptions{
		Mailbox: opened.mailbox, Binding: opened.bootstrap.ChoreographyRunBinding,
		BootstrapOID: identity.BootstrapOID, MaxDocumentBytes: int64(opened.limits.MaxManifestBytes),
		MaxTagBytes: opened.limits.MaxPackBytes,
	})
	if err != nil {
		return err
	}
	peers, err := verifyRetirementPickups(ctx, opened.retained.Carrier.Tasks, stopped, feed)
	if err != nil {
		return err
	}
	native, err := a.verifyRetirementEffects(ctx, identity, opened, stopped)
	if err != nil {
		return err
	}
	if err := verifyRetirementLocalPolicy(opened, stopped); err != nil {
		return err
	}
	if err := verifyRetirementHead(ctx, opened.persist, stopped.head); err != nil {
		return err
	}
	slots, err := a.disposeRetirementSlots(ctx, retirementSlotQuery{
		journal: journal, identity: identity, opened: opened, stopped: stopped,
	})
	if err != nil {
		return err
	}
	body, err := json.Marshal(retirementEvidenceBody{
		Stop: stopped.stop, Graph: opened.retained.GraphRootOID, Peers: peers, Native: native, Slots: slots,
	})
	if err != nil {
		return err
	}
	evidence := retirementEvidence{Head: stopped.head.OID, Evidence: body}
	if proof != nil && !bytes.Equal(proof.Evidence.Evidence, evidence.Evidence) {
		return errors.New(retirementEvidenceChanged)
	}

	verify := func(ctx context.Context) error {
		if err := verifyRetirementJournal(journal, identity); err != nil {
			return err
		}
		if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(retirementReleaseReadMessage,
				logger.Str(execution.ChoreographyRunLogField, run),
			)
		}
		if err := verifyRetirementHead(ctx, opened.persist, stopped.head); err != nil {
			return err
		}
		current, err := a.verifyRetirementEffects(ctx, identity, opened, stopped)
		if err != nil {
			return err
		}
		if !slices.Equal(native, current) {
			return errors.New(retirementEvidenceChanged)
		}
		if err := verifyRetirementSlots(ctx, slots); err != nil {
			return err
		}
		return verifyRetirementHead(ctx, opened.persist, stopped.head)
	}
	return a.finishRetirement(ctx, journal, identity, evidence, verify)
}

func retirementActiveRun(journal *firstRunJournal) (string, error) {
	return readActiveRun(filepath.Join(filepath.Dir(journal.dir), firstRunJournalActiveLocatorFileName))
}

func verifyRetirementJournal(journal *firstRunJournal, identity firstRunIdentity) error {
	loaded, err := journal.read()
	if err != nil {
		return fmt.Errorf(retainedReleaseOwnershipLostErrorFormat, err)
	}
	active, err := retirementActiveRun(journal)
	if err != nil {
		return err
	}
	if journal.gate == nil || journal.lock == nil || active != identity.Run || !reflect.DeepEqual(loaded, identity) {
		return errors.New(retainedReleaseOwnershipLostError)
	}
	return nil
}

type retirementEvidenceBody struct {
	Stop   string                  `json:"stop"`
	Graph  string                  `json:"graph"`
	Peers  []retirementPickupProof `json:"peers"`
	Native []retirementNativeProof `json:"native"`
	Slots  retirementSlotProof     `json:"slots"`
}

type retirementPickupKey struct {
	task, node, pickup string
	attempt            int
}

type retirementLedger struct {
	head      execution.ChoreographyEventCursor
	stop      string
	claims    map[retirementPickupKey]execution.ChoreographyEvent
	final     map[retirementPickupKey]execution.ChoreographyEvent
	slotFinal map[string]execution.ChoreographyEvent
}

type retirementLedgerReader interface {
	LedgerHead(context.Context) (execution.ChoreographyEventCursor, error)
	ReadEvents(context.Context, execution.ChoreographyEventCursor, int) (execution.ChoreographyEventPage, error)
}

func readRetirementLedger(ctx context.Context, persist retirementLedgerReader, run string) (retirementLedger, error) {
	head, err := persist.LedgerHead(ctx)
	if err != nil {
		return retirementLedger{}, fmt.Errorf(retainedReleaseFinalityReadErrorFormat, err)
	}
	result := retirementLedger{head: head,
		claims:    make(map[retirementPickupKey]execution.ChoreographyEvent),
		final:     make(map[retirementPickupKey]execution.ChoreographyEvent),
		slotFinal: make(map[string]execution.ChoreographyEvent)}
	cursor := execution.ChoreographyEventCursor{}
	for {
		page, err := persist.ReadEvents(ctx, cursor, retainedRunEventPageSizeCount)
		if err != nil {
			return retirementLedger{}, fmt.Errorf(retainedReleaseFinalityReadErrorFormat, err)
		}
		if page.Head != head || page.Cursor.Sequence != cursor.Sequence+uint64(len(page.Events)) ||
			(page.More && len(page.Events) == retainedRunNoEntriesCount) {
			return retirementLedger{}, errors.New(retirementHeadChanged)
		}
		for _, event := range page.Events {
			key := retirementPickupKey{task: event.Task, node: event.Node, pickup: event.PickupID, attempt: event.Attempt}
			switch event.Kind {
			case execution.ChoreographyRunStopping:
				result.stop = event.LedgerOID
			case execution.ChoreographyRunSealed:
				return retirementLedger{}, fmt.Errorf(retirementAlreadySealed, run)
			case execution.ChoreographyClaimAccepted:
				if result.stop != retainedRunAbsentValueText {
					return retirementLedger{}, errors.New(retirementPostStopClaim)
				}
				result.claims[key] = event
			case execution.ChoreographyTerminal, execution.ChoreographyRetryReady, execution.ChoreographyPickupSettled:
				result.final[key] = event
				result.slotFinal[event.TaskOID] = event
			case execution.ChoreographyBlocked:
				result.slotFinal[event.TaskOID] = event
			}
		}
		cursor = page.Cursor
		if !page.More {
			break
		}
	}
	if cursor != head {
		return retirementLedger{}, errors.New(retirementHeadChanged)
	}
	if result.stop == retainedRunAbsentValueText {
		return retirementLedger{}, fmt.Errorf(retirementMissingStop, run)
	}
	return result, nil
}

func verifyRetirementHead(ctx context.Context, persist *execution.GitChoreographyPersist,
	expected execution.ChoreographyEventCursor) error {
	head, err := persist.LedgerHead(ctx)
	if err != nil {
		return fmt.Errorf(retainedReleaseFinalityReadErrorFormat, err)
	}
	if head != expected {
		return errors.New(retirementHeadChanged)
	}
	return nil
}

type retirementPickupProof struct {
	Claim   string `json:"claim"`
	Receipt string `json:"receipt"`
	Final   string `json:"final"`
}

type retirementPickupVerifier interface {
	VerifyAttemptFinality(context.Context, execution.ChoreographyAttemptFinalityProof) error
}

func verifyRetirementPickups(ctx context.Context, tasks []execution.ChoreographyTaskSpec,
	stopped retirementLedger, feed retirementPickupVerifier) ([]retirementPickupProof, error) {
	isLocalEffect := make(map[string]bool, len(tasks))
	for _, spec := range tasks {
		isLocalEffect[spec.Task] = spec.LocalAuthority
	}
	proofs := make([]retirementPickupProof, retainedRunNoEntriesCount, len(stopped.claims))
	keys := make([]retirementPickupKey, retainedRunNoEntriesCount, len(stopped.claims))
	for key := range stopped.claims {
		if !isLocalEffect[key.task] {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys, func(left, right retirementPickupKey) int {
		return strings.Compare(stopped.claims[left].LedgerOID, stopped.claims[right].LedgerOID)
	})
	for _, key := range keys {
		claim := stopped.claims[key]
		final, ok := stopped.final[key]
		if !ok {
			return nil, fmt.Errorf(retirementOpenPickup, key.pickup, key.task, key.node)
		}
		if err := feed.VerifyAttemptFinality(ctx, execution.ChoreographyAttemptFinalityProof{
			Event: final, ClaimOID: claim.TaskOID, AssignmentOID: claim.AssignmentOID,
			ReceiptOID: final.ResultReceiptOID,
		}); err != nil {
			return nil, fmt.Errorf(retirementPickupProofFailed, key.pickup, key.task, err)
		}
		proofs = append(proofs, retirementPickupProof{Claim: claim.TaskOID,
			Receipt: final.ResultReceiptOID, Final: final.LedgerOID})
	}
	return proofs, nil
}
