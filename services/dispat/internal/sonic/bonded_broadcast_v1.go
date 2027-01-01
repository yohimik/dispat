//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package sonic

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/rpc"
)

const (
	bondedV1RPCMethodNotFound = -32601
	bondedV1RPCInvalidParams  = -32602
	bondedV1RPCServerError    = -32000

	bondedV1InvalidSender     = "invalid sender"
	bondedV1InvalidChainID    = "invalid chain id"
	bondedV1UnsupportedTxType = "transaction type not supported"
)

var errBondedV1BroadcastRejected = errors.New("Sonic V1 endpoint rejected transaction broadcast")

func bondedV1BroadcastOutcome(hash common.Hash, err error) error {
	if err == nil {
		return errBondedV1Unconfirmed
	}
	if reason := bondedV1BroadcastRefusal(err); reason != "" {
		return fmt.Errorf("%w for %s: %s (signed intent retained)", errBondedV1BroadcastRejected, hash.Hex(), reason)
	}
	return fmt.Errorf("%w: broadcast outcome for %s is unknown", errBondedV1Unconfirmed, hash.Hex())
}

// A refusal describes this endpoint response. The journal and spending
// reservation retain the original authority until canonical reconciliation.
func bondedV1BroadcastRefusal(err error) string {
	var response rpc.Error
	if !errors.As(err, &response) {
		return ""
	}
	switch response.ErrorCode() {
	case bondedV1RPCMethodNotFound:
		return "the endpoint does not support raw transaction submission"
	case bondedV1RPCInvalidParams:
		return "the endpoint rejected the raw transaction parameters"
	case bondedV1RPCServerError:
		return bondedV1InvalidBroadcastReason(response.Error())
	}
	return ""
}

func bondedV1InvalidBroadcastReason(message string) string {
	label, _, _ := strings.Cut(strings.TrimSpace(message), ":")
	for _, reason := range []string{bondedV1InvalidSender, bondedV1InvalidChainID, bondedV1UnsupportedTxType} {
		if strings.EqualFold(label, reason) {
			// Provider error text can carry endpoint details. Return the fixed reason.
			return reason
		}
	}
	return ""
}
