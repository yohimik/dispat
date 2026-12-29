// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
	"io"
	"net/http"
	"os"
)

// A continuation travels in HTTP headers of the Result submission, never in
// the Result document: that document is decoded strictly, and a first node
// that does not decide continuations must still read the Result (§28.3). Such
// a first node ignores the headers and answers the Result alone; the node
// then treats its continuation as not sent. The answer travels the same way,
// in response headers signed as a reply.
const (
	returnContinuationHeader                 = "X-Dispat-Continuation"
	returnContinuationSignatureHeader        = "X-Dispat-Continuation-Signature"
	returnContinuationReceiptHeader          = "X-Dispat-Continuation-Receipt"
	returnContinuationReceiptSignatureHeader = "X-Dispat-Continuation-Receipt-Signature"
	returnContinuationStatusHeader           = "X-Dispat-Continuation-Status"
	returnContinuationUnsettledStatus        = "unsettled"
	returnContinuationIgnoredMessage         = "continuation header ignored"
	returnContinuationReceiptInvalidError    = "execution: continuation answer is not a signed receipt of the continuation"
)

// choreographyContinuationBroker is a first node that decides continuations.
type choreographyContinuationBroker interface {
	AcceptResultWithContinuation(context.Context, ChoreographyResultProposal, *os.File,
		ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationAnswer, error)
}

// readContinuation answers the continuation the request's headers carry, or
// false where there is none or it is not one this run can read; an unreadable
// continuation is treated as not sent, never as a reason to refuse the Result.
func (h *choreographyReturnHandler) readContinuation(r *http.Request) (ChoreographyClaimProposal, bool) {
	encoded := r.Header.Get(returnContinuationHeader)
	if encoded == returnMissingIdentity {
		return ChoreographyClaimProposal{}, false
	}
	document, err := base64.RawURLEncoding.DecodeString(encoded)
	var proposal ChoreographyClaimProposal
	if err != nil || int64(len(document)) > h.opts.MaxClaimBytes ||
		!h.opts.Signer.IsSignatureValid(returnClaimKind, document, r.Header.Get(returnContinuationSignatureHeader)) ||
		strictJSON(document, &proposal) != nil || proposal.validate() != nil || !proposal.Continuation ||
		proposal.ChoreographyRunBinding != h.opts.Binding {
		if outputLog := executionLogger(h.opts.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(returnContinuationIgnoredMessage,
				logger.Err(err))
		}
		return ChoreographyClaimProposal{}, false
	}
	return proposal, true
}

// acceptResult accepts the Result and, where the first node decides
// continuations, the continuation; the continuation's answer is set in the
// response headers before the Result's receipt is written.
func (h *choreographyReturnHandler) acceptResult(ctx context.Context, w http.ResponseWriter, r *http.Request,
	proposal ChoreographyResultProposal, payload *os.File) (ChoreographyReceipt, error) {
	continuation, isSent := h.readContinuation(r)
	broker, decides := h.opts.Broker.(choreographyContinuationBroker)
	if !isSent || !decides {
		return h.opts.Broker.AcceptResult(ctx, proposal, payload)
	}
	receipt, answer, err := broker.AcceptResultWithContinuation(ctx, proposal, payload, continuation)
	if err != nil {
		return receipt, err
	}
	if answer.IsUndecided {
		return receipt, nil
	}
	if answer.IsUnsettled {
		w.Header().Set(returnContinuationStatusHeader, returnContinuationUnsettledStatus)
		return receipt, nil
	}
	data, err := json.Marshal(answer.Receipt)
	if err != nil {
		return ChoreographyReceipt{}, err
	}
	w.Header().Set(returnContinuationReceiptHeader, base64.RawURLEncoding.EncodeToString(data))
	w.Header().Set(returnContinuationReceiptSignatureHeader, h.opts.Signer.Sign(returnReplyKind, data))
	return receipt, nil
}

// ChoreographyContinuationReply is what the first node answered a
// continuation: its receipt, that its outcome is not yet known, or nothing
// (IsAnswered false) from a first node that does not decide continuations.
type ChoreographyContinuationReply struct {
	Receipt     ChoreographyReceipt
	IsAnswered  bool
	IsUnsettled bool
}

// readContinuationReply reads and verifies the continuation's answer from a
// Result response.
func (c *ChoreographyReturnClient) readContinuationReply(header http.Header,
	continuation ChoreographyClaimProposal) (ChoreographyContinuationReply, error) {
	if header.Get(returnContinuationStatusHeader) == returnContinuationUnsettledStatus {
		return ChoreographyContinuationReply{IsAnswered: true, IsUnsettled: true}, nil
	}
	encoded := header.Get(returnContinuationReceiptHeader)
	if encoded == returnMissingIdentity {
		return ChoreographyContinuationReply{}, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(data) > returnReplyLimit ||
		!c.signer.IsSignatureValid(returnReplyKind, data, header.Get(returnContinuationReceiptSignatureHeader)) {
		return ChoreographyContinuationReply{}, fmt.Errorf(returnContinuationReceiptInvalidError)
	}
	var receipt ChoreographyReceipt
	query, err := FormatClaimReceiptQuery(continuation)
	if err != nil {
		return ChoreographyContinuationReply{}, err
	}
	if err := strictJSON(data, &receipt); err != nil || !isContinuationReceiptOf(receipt, continuation, query) {
		return ChoreographyContinuationReply{}, fmt.Errorf(returnContinuationReceiptInvalidError)
	}
	return ChoreographyContinuationReply{Receipt: receipt, IsAnswered: true}, nil
}

// isContinuationReceiptOf answers whether a receipt answers exactly this
// continuation: a claim, or a refusal fenced by the ledger.
func isContinuationReceiptOf(receipt ChoreographyReceipt, continuation ChoreographyClaimProposal,
	query ChoreographyReceiptQuery) bool {
	return receipt.Kind == choreographyClaimKind && receipt.ChoreographyRunBinding == continuation.ChoreographyRunBinding &&
		receipt.Task == continuation.Task && receipt.Attempt == continuation.Attempt &&
		receipt.Node == continuation.Node && receipt.Branch == continuation.Branch &&
		receipt.ProposalID == continuation.ProposalID && receipt.ProposalDigest == query.ProposalDigest &&
		receipt.OID != returnMissingIdentity && receipt.Accepted != receipt.Refused &&
		(receipt.Accepted || receipt.FenceOID != returnMissingIdentity && receipt.RefusalReason != returnMissingIdentity)
}

// SubmitResultWithContinuation submits a prepared Result as SubmitResult
// does, with a continuation in its headers, and answers both.
func (c *ChoreographyReturnClient) SubmitResultWithContinuation(ctx context.Context, proposal ChoreographyResultProposal,
	payload io.ReadSeeker, continuation ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
	if err := continuation.validate(); err != nil || !continuation.Continuation ||
		continuation.ChoreographyRunBinding != c.binding {
		return ChoreographyReceipt{}, ChoreographyContinuationReply{}, fmt.Errorf(returnClaimRunMismatchError)
	}
	document, err := json.Marshal(continuation)
	if err != nil {
		return ChoreographyReceipt{}, ChoreographyContinuationReply{}, err
	}
	var header http.Header
	receipt, err := c.submitResult(ctx, proposal, payload, returnExtraHeaders{
		set: map[string]string{
			returnContinuationHeader:          base64.RawURLEncoding.EncodeToString(document),
			returnContinuationSignatureHeader: c.signer.Sign(returnClaimKind, document),
		},
		received: &header})
	if err != nil {
		return ChoreographyReceipt{}, ChoreographyContinuationReply{}, err
	}
	reply, err := c.readContinuationReply(header, continuation)
	return receipt, reply, err
}
