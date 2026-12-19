// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatVerification} from "./DispatVerification.sol";
import {DispatMarketplace} from "./DispatMarketplace.sol";
import {DispatEscrow} from "./DispatEscrow.sol";
import {DispatReputation} from "./DispatReputation.sol";
import {DispatStake} from "./DispatStake.sol";

/// @notice Settlement of bonded jobs' miner locks, linked into DispatMarketplace and run in its storage: it ends a
/// job a committed miner left silent and charges the miners once the jury is final. It holds no state of its own.
library DispatBondedSettlement {
    uint64 private constant ACCEPTANCE_SECONDS = 1 minutes;
    uint256 private constant NET_BPS = 6500;
    uint256 private constant FULL_BPS = 10000;

    event AssignmentTimedOut(bytes32 indexed jobId, address indexed miner);
    event JobExpired(bytes32 indexed jobId);

    /// @notice What the miner at `rank` earns from a full payout: its share of the reward net of commission.
    function rankShare(MarketTypesShare memory spec, uint256 rank) internal pure returns (uint256) {
        uint256 bps = spec.matches == 2 ? (rank == 0 ? 5500 : 4500) : (rank == 0 ? 4000 : rank == 1 ? 3500 : 2500);
        return (spec.reward * NET_BPS / FULL_BPS) * bps / FULL_BPS;
    }

    struct MarketTypesShare {
        uint8 matches;
        uint256 reward;
    }

    struct Contracts {
        DispatStake stake;
        DispatEscrow escrow;
        DispatReputation reputation;
    }

    /// @notice A bonded job whose disclosure window passed with a miner revealed and another silent ends at once.
    /// Each silent committer pays one juror fee, burned, and its part of the rank shares the disclosers would have
    /// earned, paid to them; the sponsors are refunded in full and the disclosers unlocked.
    function endSilence(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        uint256 fee,
        Contracts memory c
    ) external returns (bool) {
        if (!round.closed) return false;
        address[] storage order = round.commitmentOrder;
        MarketTypesShare memory spec = MarketTypesShare(job.spec.matches, job.spec.reward);
        uint64 deadline = round.closedAt + job.spec.disclosureWindow;
        uint64 forced = job.spec.expiresAt - ACCEPTANCE_SECONDS;
        deadline = deadline < forced ? deadline : forced;
        uint256 silent;
        uint256 owed;
        for (uint256 i; i < order.length; ++i) {
            DispatVerification.Phase phase = round.assignments[order[i]].phase;
            if (phase == DispatVerification.Phase.Revealed) owed += rankShare(spec, i);
            else if (phase == DispatVerification.Phase.Committed && block.timestamp >= deadline) ++silent;
        }
        if (silent == 0 || owed == 0) return false;
        for (uint256 i; i < order.length; ++i) {
            address miner = order[i];
            if (round.assignments[miner].phase != DispatVerification.Phase.Committed) continue;
            uint256 amount = locks[miner];
            uint256 charge = fee + owed / silent;
            charge = charge < amount ? charge : amount;
            delete locks[miner];
            c.stake.slash(miner, charge, jobId);
            c.stake.unlock(miner, amount - charge);
            round.assignments[miner].phase = DispatVerification.Phase.TimedOut;
            c.reputation.timeout(jobId, job.client, miner);
            emit AssignmentTimedOut(jobId, miner);
        }
        for (uint256 i; i < order.length; ++i) {
            address miner = order[i];
            if (round.assignments[miner].phase != DispatVerification.Phase.Revealed) continue;
            c.stake.payPot(jobId, miner, rankShare(spec, i));
            uint256 amount = locks[miner];
            delete locks[miner];
            if (amount != 0) c.stake.unlock(miner, amount);
        }
        c.stake.burnPot(jobId);
        delete round.active;
        job.status = DispatMarketplace.Status.Expired;
        c.escrow.cancel(jobId);
        emit JobExpired(jobId);
        return true;
    }

    /// @notice Charges the miners of a jury-resolved job: a majority for a digest slashes every miner that revealed
    /// another in full; a neutral escalation charges the disclosing miners pro rata the `fees` of the first-round
    /// seats that revealed. Every other lock is released.
    function chargeMiners(
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        address client,
        bool isEscalation,
        bool hasMajority,
        bytes32 verdict,
        uint256 fees,
        Contracts memory c
    ) external {
        address[] storage order = round.commitmentOrder;
        uint256 disclosed;
        for (uint256 i; i < order.length; ++i) {
            if (round.assignments[order[i]].digest != bytes32(0)) ++disclosed;
        }
        uint256 charge = isEscalation && !hasMajority && disclosed != 0 ? fees / disclosed : 0;
        for (uint256 i; i < order.length; ++i) {
            address miner = order[i];
            uint256 amount = locks[miner];
            if (amount == 0) continue;
            bytes32 digest = round.assignments[miner].digest;
            bool isConvicted = hasMajority && digest != verdict;
            uint256 slashed = isConvicted ? amount : (digest != bytes32(0) ? charge : 0);
            if (slashed > amount) slashed = amount;
            delete locks[miner];
            c.stake.slash(miner, slashed, jobId);
            c.stake.unlock(miner, amount - slashed);
            if (isConvicted) c.reputation.timeout(jobId, client, miner);
        }
    }
}
