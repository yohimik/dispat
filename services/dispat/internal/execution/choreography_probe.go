// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Preflight replies use the same direct HTTPS return channel. The peer never
// pushes its probe Claim or Result; the first node validates the exact signed
// assignment and persists both steps before admitting its NodeReport.

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
	"net/http"
	"reflect"
	"sync"
	"time"
)

const (
	choreographyUnknownWorkerPreflightErrorMessage = "execution: preflight reply names an unknown worker"
	choreographyProbeMissingIdentity               = ""
	choreographyProbeNoBytes                       = 0
	choreographyProbeFirstAttempt                  = 1
	choreographyProbeRefUnowned                    = false
	choreographyProbeRefOwned                      = true
	choreographyProbeAccepted                      = true
	choreographyProbeTerminal                      = true
	choreographyProbeTLSRequiredMessage            = "TLS required"
	choreographyProbeInvalidReplyMessage           = "invalid preflight reply"
	choreographyProbeIncompleteHandlerError        = "execution: incomplete choreography preflight handler"
	choreographyProbeWrongRunError                 = "execution: preflight reply belongs to another run"
	choreographyProbeUnownedRefError               = "execution: preflight reply names no owned probe ref"
	choreographyProbeUnreadableRefFormat           = "execution: preflight ref cannot be read: %w"
	choreographyProbeMissingRefError               = "execution: preflight ref cannot be read"
	choreographyProbeResultWithoutClaimError       = "execution: preflight result has no claim"
	choreographyProbeResultMismatchError           = "execution: preflight result differs from reply"
	choreographyProbeClaimMismatchError            = "execution: preflight claim answers another assignment"
	choreographyProbeClaimDocumentMismatchError    = "execution: preflight claim differs from reply"
	choreographyProbeAssignmentMismatchError       = "execution: preflight assignment differs from signed run"
	choreographyProbeNotOfferedError               = "execution: preflight ref is not the offered assignment"
	choreographyProbeReplyLockedMessage            = "a probe reply holds its node's probe branch; other nodes' replies go on"
	choreographyProbeClaimStep                     = 0
	choreographyProbeResultStep                    = 1
)

// probeProtocol binds the preflight capability to the run's selected
// transport. Legacy v2 probes remain v2; a v3 run refuses v2 peers before
// any task branch can be activated.
func (c *Coordinator) probeProtocol() int {
	if c != nil && c.Mode != choreographyProbeMissingIdentity {
		return ChoreographyProtocolVersion
	}
	return ProtocolVersion
}

type ProbeHandlerOptions struct {
	Coordinator *Coordinator
	Signer      *Signer
	Binding     ChoreographyRunBinding
	MaxBytes    int64
}

type choreographyProbeHandler struct{ opts ProbeHandlerOptions }

func NewChoreographyProbeHandler(opts ProbeHandlerOptions) (http.Handler, error) {
	if opts.Coordinator == nil || opts.Signer == nil || !opts.Binding.valid() || opts.MaxBytes <= choreographyProbeNoBytes {
		return nil, fmt.Errorf(choreographyProbeIncompleteHandlerError)
	}
	return &choreographyProbeHandler{opts: opts}, nil
}

func (h *choreographyProbeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil {
		http.Error(w, choreographyProbeTLSRequiredMessage, http.StatusUpgradeRequired)
		return
	}
	if r.Method != http.MethodPost || r.URL.Path != returnProbePath {
		http.NotFound(w, r)
		return
	}
	var reply ChoreographyProbeReply
	proxy := choreographyReturnHandler{opts: ReturnHandlerOptions{Signer: h.opts.Signer}}
	if err := proxy.readSignedJSON(choreographySignedJSONRead{Request: r, Kind: returnProbeKind, MaxBytes: h.opts.MaxBytes, Out: &reply}); err != nil ||
		reply.ChoreographyRunBinding != h.opts.Binding || reply.Node == choreographyProbeMissingIdentity || reply.Branch == choreographyProbeMissingIdentity || reply.AssignmentOID == choreographyProbeMissingIdentity {
		http.Error(w, choreographyProbeInvalidReplyMessage, http.StatusBadRequest)
		return
	}
	receipt, err := h.opts.Coordinator.AcceptProbeReply(r.Context(), reply)
	proxy.opts.Binding = h.opts.Binding
	proxy.writeReceipt(w, receipt, err)
}

func (c *Coordinator) AcceptProbeReply(ctx context.Context, reply ChoreographyProbeReply) (ChoreographyReceipt, error) {
	m := c.mailboxes[reply.Node]
	if m == nil {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyUnknownWorkerPreflightErrorMessage)
	}
	unlock := c.lockProbeReplies(reply.Node)
	defer unlock()
	if reply.Run != c.Run || reply.Generation != c.Generation || reply.PlanDigest != c.PlanDigest ||
		reply.GraphDigest != c.GraphDigest || reply.Report.Protocol != c.probeProtocol() {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyProbeWrongRunError)
	}
	if err := c.checkOwnership(ctx); err != nil {
		return ChoreographyReceipt{}, err
	}
	if err := c.checkReport(&reply.Report); err != nil {
		return ChoreographyReceipt{}, err
	}
	owner := c.ownerNode(reply.Node, reply.Branch)
	c.mu.Lock()
	owned := choreographyProbeRefUnowned
	for _, lease := range c.owned[owner] {
		if lease.Branch == reply.Branch && lease.ExpectedOld != choreographyProbeMissingIdentity {
			owned = choreographyProbeRefOwned
			break
		}
	}
	c.mu.Unlock()
	if !owned {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyProbeUnownedRefError)
	}
	head, err := m.Reread(ctx, reply.Branch)
	if err != nil {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyProbeUnreadableRefFormat, err)
	}
	if head.OID == choreographyProbeMissingIdentity {
		return ChoreographyReceipt{}, fmt.Errorf(choreographyProbeMissingRefError)
	}
	tip, err := m.Inspect(ctx, head)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	if tip.Kind == MessageResult {
		if tip.Previous != MessageClaim {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyProbeResultWithoutClaimError)
		}
		doc, err := m.Read(ctx, tip, c.Limits.MaxManifestBytes)
		if err != nil {
			return ChoreographyReceipt{}, err
		}
		var result Result
		if err := strictJSON(doc, &result); err != nil || c.checkResult(result, Link{Name: reply.Node}, tip, reply.AssignmentOID) != choreographyProbeMissingIdentity ||
			!reflect.DeepEqual(result.Report, &reply.Report) {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyProbeResultMismatchError)
		}
		c.notifyProbeReply(reply.Node, reply.Branch)
		return c.probeReceipt(reply, tip.OID), nil
	}
	var claimed string
	switch {
	case tip.Kind == MessageClaim:
		if tip.PreviousOID != reply.AssignmentOID {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyProbeClaimMismatchError)
		}
		doc, err := m.Read(ctx, tip, c.Limits.MaxManifestBytes)
		if err != nil {
			return ChoreographyReceipt{}, err
		}
		var claim Claim
		if err := strictJSON(doc, &claim); err != nil || claim.Assignment != reply.AssignmentOID || claim.Node != reply.Node ||
			claim.Run != c.Run || claim.PlanDigest != c.PlanDigest || claim.Generation != c.Generation ||
			claim.Task != PreflightTask || claim.Attempt != choreographyProbeFirstAttempt || claim.Branch != reply.Branch || claim.Kind != KindProbe {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyProbeClaimDocumentMismatchError)
		}
		claimed = tip.OID
	case tip.Kind == MessageAssignment && tip.OID == reply.AssignmentOID:
		doc, err := m.Read(ctx, tip, c.Limits.MaxManifestBytes)
		if err != nil {
			return ChoreographyReceipt{}, err
		}
		var assignment Assignment
		if err := strictJSON(doc, &assignment); err != nil || assignment.Kind != KindProbe ||
			assignment.Run != c.Run || assignment.Generation != c.Generation ||
			assignment.Node != reply.Node || assignment.Branch != reply.Branch ||
			assignment.ReturnEndpoint != c.ReturnEndpoint || assignment.ReturnCertSHA256 != c.ReturnCertSHA256 ||
			assignment.GraphDigest != c.GraphDigest {
			return ChoreographyReceipt{}, fmt.Errorf(choreographyProbeAssignmentMismatchError)
		}
		// The claim and the result go in one push: §28.4 asks the first
		// node to persist both on the owned probe ref, and no reader needs
		// the ref to hold the claim alone.
		claim := Claim{Header: c.probeHeader(reply), Assignment: reply.AssignmentOID}
		claimData, err := json.Marshal(claim)
		if err != nil {
			return ChoreographyReceipt{}, err
		}
		resultData, err := json.Marshal(c.probeResult(reply))
		if err != nil {
			return ChoreographyReceipt{}, err
		}
		oids, err := m.AdvanceChain(ctx, reply.Branch, reply.AssignmentOID, []MessageStep{
			{Kind: MessageClaim, Document: claimData}, {Kind: MessageResult, Document: resultData}})
		if err != nil {
			return ChoreographyReceipt{}, err
		}
		claimed, resultOID := oids[choreographyProbeClaimStep], oids[choreographyProbeResultStep]
		c.recordOwnedRef(ctx, ownedRefStep{node: reply.Node, branch: reply.Branch, oid: claimed, parent: reply.AssignmentOID})
		c.recordOwnedRef(ctx, ownedRefStep{node: reply.Node, branch: reply.Branch, oid: resultOID, parent: claimed})
		c.notifyProbeReply(reply.Node, reply.Branch)
		return c.probeReceipt(reply, resultOID), nil
	default:
		return ChoreographyReceipt{}, fmt.Errorf(choreographyProbeNotOfferedError)
	}
	// A probe ref whose claim landed alone, as the two pushes of an earlier
	// release left it, still gets its result.
	data, err := json.Marshal(c.probeResult(reply))
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	resultOID, err := m.Advance(ctx, reply.Branch, claimed, MessageResult, data, nil)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	c.recordOwnedRef(ctx, ownedRefStep{node: reply.Node, branch: reply.Branch, oid: resultOID, parent: claimed})
	c.notifyProbeReply(reply.Node, reply.Branch)
	return c.probeReceipt(reply, resultOID), nil
}

// lockProbeReplies holds the probe replies of one admitted node and answers
// the release. The caller has checked that the node is one of this run's, so
// the locks never outnumber the run's nodes.
func (c *Coordinator) lockProbeReplies(node string) func() {
	lock, _ := c.probeReplies.LoadOrStore(node, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	if outputLog := executionLogger(c.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(choreographyProbeReplyLockedMessage,
			logger.Str(ChoreographyWorkerLogField, node))
	}
	return mutex.Unlock
}

// probeResult is the result the first node persists for an accepted reply.
func (c *Coordinator) probeResult(reply ChoreographyProbeReply) Result {
	return Result{Header: c.probeHeader(reply), Assignment: reply.AssignmentOID,
		Status: StatusSucceeded, Platform: Platform{OS: reply.Report.OS, Arch: reply.Report.Arch, Dispat: reply.Report.Dispat},
		Report: &reply.Report}
}

func (c *Coordinator) probeHeader(reply ChoreographyProbeReply) Header {
	return Header{Protocol: c.probeProtocol(), Kind: KindProbe, Run: c.Run, PlanDigest: c.PlanDigest,
		Task: PreflightTask, Attempt: choreographyProbeFirstAttempt, Generation: c.Generation, Node: reply.Node, Branch: reply.Branch,
		IssuedAt: time.Now().UTC().Format(time.RFC3339)}
}

func (c *Coordinator) probeReceipt(reply ChoreographyProbeReply, oid string) ChoreographyReceipt {
	return ChoreographyReceipt{ChoreographyRunBinding: reply.ChoreographyRunBinding, Kind: MessageResult,
		Task: PreflightTask, Attempt: choreographyProbeFirstAttempt, Node: reply.Node, ProposalID: reply.AssignmentOID,
		Branch: reply.Branch, OID: oid, Accepted: choreographyProbeAccepted, Terminal: choreographyProbeTerminal}
}
