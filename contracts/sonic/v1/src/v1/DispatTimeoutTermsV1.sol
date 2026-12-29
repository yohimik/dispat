// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatTimeoutChargeV1 as Charge} from "./DispatTimeoutChargeV1.sol";

abstract contract DispatTimeoutTermsV1 {
    uint16 public immutable timeoutChargeBps;
    uint16 public immutable timeoutCommitterShareBps;

    constructor(uint16 charge, uint16 share) {
        Charge.validateTerms(charge, share);
        timeoutChargeBps = charge;
        timeoutCommitterShareBps = share;
    }

    function _openTimeoutBook(
        Charge.Ledger storage ledger,
        bytes32 attempt,
        uint256 fee,
        uint8 quorum,
        uint64 expiresAt
    ) internal {
        Charge.open(ledger, attempt, fee, quorum, expiresAt, timeoutChargeBps, timeoutCommitterShareBps);
    }
}
