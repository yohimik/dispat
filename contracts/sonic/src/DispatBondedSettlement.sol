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

    /// @notice A bonded job whose disclosure window passed with miners revealed, all on one digest, and another
    /// committed miner silent ends at once for its sponsors, who are refunded in full. Each silent committer pays
    /// one juror fee and its part of the rank shares the disclosers would have earned into the job's pot. That
    /// compensation is held while the disclosers' digest, now the job's result, can be challenged like a paid one;
    /// the disclosers stay locked. Disclosers that disagree are left to the jury through `escalate`.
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
        bytes32 disclosed;
        for (uint256 i; i < order.length; ++i) {
            DispatVerification.Assignment storage assignment = round.assignments[order[i]];
            if (assignment.phase == DispatVerification.Phase.Revealed) {
                if (disclosed != bytes32(0) && assignment.digest != disclosed) return false;
                disclosed = assignment.digest;
                owed += rankShare(spec, i);
            } else if (assignment.phase == DispatVerification.Phase.Committed && block.timestamp >= deadline) {
                ++silent;
            }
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
        delete round.active;
        job.status = DispatMarketplace.Status.Silenced;
        job.result = disclosed;
        c.escrow.cancel(jobId);
        return true;
    }

    /// @notice Settles a silenced job's held compensation. Upheld: each discloser is paid its rank share and
    /// unlocked. Convicted: each silent committer gets back its part of the shares and keeps only its fee charge;
    /// the convicted disclosers are slashed by `chargeMiners`.
    function payHeld(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        bool isUpheld,
        Contracts memory c
    ) external {
        address[] storage order = round.commitmentOrder;
        MarketTypesShare memory spec = MarketTypesShare(job.spec.matches, job.spec.reward);
        uint256 silent;
        uint256 owed;
        for (uint256 i; i < order.length; ++i) {
            DispatVerification.Assignment storage assignment = round.assignments[order[i]];
            if (assignment.phase == DispatVerification.Phase.Revealed) owed += rankShare(spec, i);
            else if (isSilent(assignment)) ++silent;
        }
        for (uint256 i; i < order.length; ++i) {
            address miner = order[i];
            DispatVerification.Assignment storage assignment = round.assignments[miner];
            if (isUpheld && assignment.phase == DispatVerification.Phase.Revealed) {
                c.stake.payPot(jobId, miner, rankShare(spec, i));
                uint256 amount = locks[miner];
                delete locks[miner];
                if (amount != 0) c.stake.unlock(miner, amount);
            } else if (!isUpheld && isSilent(assignment)) {
                c.stake.payPot(jobId, miner, owed / silent);
            }
        }
    }

    /// @dev A committer the silence rule timed out: it committed and never disclosed.
    function isSilent(DispatVerification.Assignment storage assignment) private view returns (bool) {
        return assignment.phase == DispatVerification.Phase.TimedOut && assignment.commitment != bytes32(0)
            && assignment.digest == bytes32(0);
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
