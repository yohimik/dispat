// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatVerification} from "./DispatVerification.sol";
import {DispatMarketplace} from "./DispatMarketplace.sol";
import {DispatEscrow} from "./DispatEscrow.sol";
import {DispatReputation} from "./DispatReputation.sol";
import {DispatStake} from "./DispatStake.sol";
import {DispatJury} from "./DispatJury.sol";

/// @notice Settlement of bonded jobs, linked into DispatMarketplace and run in its storage: it ends a job a
/// committed miner left silent, pays or refunds the held compensation, and applies the jury's final verdict. It
/// holds no state of its own; its events are the marketplace's.
library DispatBondedSettlement {
    uint64 private constant ACCEPTANCE_SECONDS = 1 minutes;
    uint256 private constant NET_BPS = 6500;
    uint256 private constant FULL_BPS = 10000;
    uint256 private constant JUROR_FEE_BPS = 500;
    uint256 private constant MINIMUM_JUROR_FEE_WEI = 0.1 ether;
    /// @dev DispatJury.JURY_SIZE.
    uint256 private constant JURY_SIZE = 5;

    error NotReady();

    event AssignmentTimedOut(bytes32 indexed jobId, address indexed miner);
    event JobSilenced(bytes32 indexed jobId, bytes32 indexed digest, uint64 finalizableAt);
    event JobAccepted(bytes32 indexed jobId, bytes32 indexed digest);
    event JobCancelled(bytes32 indexed jobId);
    event JobExpired(bytes32 indexed jobId);
    event JobResolved(bytes32 indexed jobId, bool hasMajority, bytes32 verdict);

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
        DispatJury jury;
    }

    /// @notice Each juror's fee for a bonded job: 5% of the gross, at least 0.1 S.
    function jurorFee(uint256 reward) internal pure returns (uint256) {
        uint256 fee = reward * JUROR_FEE_BPS / FULL_BPS;
        return fee > MINIMUM_JUROR_FEE_WEI ? fee : MINIMUM_JUROR_FEE_WEI;
    }

    /// @dev The disclosers' shares grossed up by the commission the treasury would have taken on them.
    function grossOf(uint256 owed) private pure returns (uint256) {
        return owed * FULL_BPS / NET_BPS;
    }

    /// @dev What one of `silent` committers at `rank` is charged: one fee, then its part of the disclosers' shares
    /// grossed up by the commission, capped by its lock. The validated stake multiple makes the lock cover it.
    function silentCharge(MarketTypesShare memory spec, uint8 multiple, uint256 rank, uint256 owed, uint256 silent)
        private
        pure
        returns (uint256)
    {
        uint256 charge = jurorFee(spec.reward) + (grossOf(owed) + silent - 1) / silent;
        uint256 amount = multiple * rankShare(spec, rank);
        return charge < amount ? charge : amount;
    }

    /// @notice A bonded job whose every slot committed and whose disclosure window passed with miners revealed, all on
    /// one digest, and another committed miner silent ends at once for its sponsors, who are refunded in full. Each silent committer pays
    /// into the job's pot one juror fee and its part of the rank shares the disclosers would have earned, grossed
    /// up by the commission those shares would have carried, so a client's own silent wallet cannot buy the result
    /// without commission. That compensation is held while the disclosers' digest, now the job's result, can be
    /// challenged like a paid one; the disclosers stay locked. Disclosers that disagree are left to the jury through
    /// `escalate`. Returns the disclosure time the challenge window runs from (zero when the job goes on): no later
    /// than the job's expiry, so a late call cannot stretch the job's life.
    function endSilence(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        Contracts memory c
    ) external returns (uint64 disclosedAt) {
        address[] storage order = round.commitmentOrder;
        // Silence denies a quorum only when every slot committed; otherwise the silent committer had none to deny.
        if (!round.closed || order.length != job.spec.maximumMiners) return 0;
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
                if (disclosed != bytes32(0) && assignment.digest != disclosed) return 0;
                disclosed = assignment.digest;
                owed += rankShare(spec, i);
            } else if (assignment.phase == DispatVerification.Phase.Committed && block.timestamp >= deadline) {
                ++silent;
            }
        }
        if (silent == 0 || owed == 0) return 0;
        for (uint256 i; i < order.length; ++i) {
            address miner = order[i];
            if (round.assignments[miner].phase != DispatVerification.Phase.Committed) continue;
            uint256 amount = locks[miner];
            uint256 charge = silentCharge(spec, job.spec.stakeMultiple, i, owed, silent);
            delete locks[miner];
            c.stake.slash(miner, charge, jobId);
            c.stake.unlock(miner, amount - charge);
            round.assignments[miner].phase = DispatVerification.Phase.TimedOut;
            // Marks the committers this silence charged: only they are refunded on a conviction or may challenge.
            round.assignments[miner].deadline = 0;
            c.reputation.timeout(jobId, job.client, miner);
            emit AssignmentTimedOut(jobId, miner);
        }
        delete round.active;
        job.status = DispatMarketplace.Status.Silenced;
        job.result = disclosed;
        c.escrow.cancel(jobId);
        disclosedAt = block.timestamp < forced ? uint64(block.timestamp) : forced;
        emit JobSilenced(jobId, disclosed, disclosedAt + job.spec.challengeWindow);
    }

    /// @notice Settles a silenced job's held compensation. Upheld: each discloser is paid its rank share and
    /// unlocked, then the treasury is credited the commission on those shares; the silent committers' fees stay in
    /// the pot to be burned. Convicted: each silent committer gets back what it paid beyond one fee; the convicted
    /// disclosers are slashed by `chargeMiners`.
    function payHeld(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        bool isUpheld,
        Contracts memory c
    ) public {
        address[] storage order = round.commitmentOrder;
        MarketTypesShare memory spec = MarketTypesShare(job.spec.matches, job.spec.reward);
        uint256 silent;
        uint256 owed;
        for (uint256 i; i < order.length; ++i) {
            DispatVerification.Assignment storage assignment = round.assignments[order[i]];
            if (assignment.phase == DispatVerification.Phase.Revealed) owed += rankShare(spec, i);
            else if (isSilent(assignment)) ++silent;
        }
        uint256 fee = jurorFee(spec.reward);
        for (uint256 i; i < order.length; ++i) {
            address miner = order[i];
            DispatVerification.Assignment storage assignment = round.assignments[miner];
            if (isUpheld && assignment.phase == DispatVerification.Phase.Revealed) {
                c.stake.payPot(jobId, miner, rankShare(spec, i));
                uint256 amount = locks[miner];
                delete locks[miner];
                if (amount != 0) c.stake.unlock(miner, amount);
            } else if (!isUpheld && isSilent(assignment)) {
                uint256 charge = silentCharge(spec, job.spec.stakeMultiple, i, owed, silent);
                if (charge > fee) c.stake.payPot(jobId, miner, charge - fee);
            }
        }
        if (isUpheld && c.stake.payPot(jobId, address(this), grossOf(owed) - owed) != 0) {
            // The vault pays the marketplace's credit to the escrow, which credits it to the treasury.
            c.stake.withdraw(payable(address(c.escrow)));
        }
    }

    /// @dev A committer the silence charged (endSilence cleared its deadline). A committer timed out before the
    /// silence paid at most the plain charge, which is burned, and takes no part in the held compensation.
    function isSilent(DispatVerification.Assignment storage assignment) private view returns (bool) {
        return assignment.phase == DispatVerification.Phase.TimedOut && assignment.deadline == 0;
    }

    /// @notice Charges the miners of a jury-resolved job: a majority for a digest slashes every miner that revealed
    /// another in full; a neutral escalation charges the disclosing miners pro rata `fees`, one fee for every seat
    /// the first round seated, so a disagreement nobody can settle is never free. Every other lock is released.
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
    ) private {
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

    /// @notice Applies the jury's final verdict, in this order. (1) Miners: a majority for a digest slashes the whole
    /// lock of every miner that revealed another; a neutral escalation charges the disclosing miners, pro rata,
    /// one fee per seat the first round seated (the seats that revealed a digest are paid, the rest is burned);
    /// every other lock is released. (2) A silenced job's
    /// held compensation: to the disclosers when their digest stands, back to the silent committers beyond their
    /// fee when it is convicted. (3) Jurors (DispatJury.settleJurors): each seat by the jury's table, appeal
    /// seats first, then a right appellant's bond (every seat locked at least the absence charge, which keeps
    /// the pot able to repay it). (4) The challenger: convicted, the bond and a bounty of the bond (no bounty for
    /// the client or a sponsor); unseated, the bond; upheld without a majority of upholding seats, what the
    /// first-round fees left of the bond; otherwise nothing. (5) A majority for a digest some miner revealed pays those miners
    /// their rank shares (unfilled shares return to the sponsors); otherwise the sponsors are refunded; a silenced
    /// job just ends. What the pot still holds is burned. Returns whether the job was paid.
    function resolve(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        address challenger,
        bool isSilenced,
        Contracts memory c
    ) external returns (bool isPaid) {
        (bool isFinal, bool hasMajority, bytes32 verdict, bool isUnseated, bool isUpheld) = c.jury.verdict(jobId);
        if (!isFinal) revert NotReady();
        uint256 fee = jurorFee(job.spec.reward);
        chargeMiners(
            round,
            locks,
            jobId,
            job.client,
            challenger == address(0),
            hasMajority,
            verdict,
            fee * c.jury.seatedCount(jobId, 0),
            c
        );
        // The held compensation of a silenced job goes first: to the disclosers when their digest stands, back to
        // the silent committers when it is convicted.
        if (isSilenced) payHeld(job, round, locks, jobId, verdict == job.result, c);
        uint256 feesPaid = c.jury.settleJurors(jobId);
        if (challenger != address(0)) {
            payChallenger(job, jobId, challenger, verdict, isUnseated, isUpheld, feesPaid, c);
        }
        address[] memory winners = hasMajority && !isSilenced ? matching(round, verdict) : new address[](0);
        if (isSilenced) {
            job.status = DispatMarketplace.Status.Expired;
            emit JobExpired(jobId);
        } else if (winners.length != 0) {
            job.status = DispatMarketplace.Status.Accepted;
            job.result = verdict;
            c.escrow.settleShares(jobId, winners, job.spec.matches);
            for (uint256 i; i < winners.length; ++i) {
                c.reputation.success(job.groupId, job.client, winners[i], job.spec.reward);
            }
            isPaid = true;
            emit JobAccepted(jobId, verdict);
        } else {
            job.status = DispatMarketplace.Status.Cancelled;
            c.escrow.cancel(jobId);
            emit JobCancelled(jobId);
        }
        c.stake.burnPot(jobId);
        emit JobResolved(jobId, hasMajority, verdict);
    }

    /// @dev Convicted: the bond back, with a bounty of at most the bond unless the challenger funded the job.
    /// Unseated: the whole bond back. Upheld by a majority of upholding seats, or lapsed: nothing. Upheld without
    /// one: what the first-round seats' fees (`feesPaid`) left of the bond; an appeal's seats are its bond's.
    function payChallenger(
        DispatMarketplace.Job storage job,
        bytes32 jobId,
        address challenger,
        bytes32 verdict,
        bool isUnseated,
        bool isUpheld,
        uint256 feesPaid,
        Contracts memory c
    ) private {
        uint256 bond = JURY_SIZE * jurorFee(job.spec.reward);
        bool isSponsor = challenger == job.client || c.escrow.contributions(jobId, challenger) != 0;
        if (verdict != job.result) c.stake.payPot(jobId, challenger, isSponsor ? bond : 2 * bond);
        else if (isUnseated) c.stake.payPot(jobId, challenger, bond);
        else if (!isUpheld && bond > feesPaid) c.stake.payPot(jobId, challenger, bond - feesPaid);
    }

    /// @dev The miners that revealed `digest`, in commitment order (DispatVerification.matching).
    function matching(DispatVerification.Round storage round, bytes32 digest)
        private
        view
        returns (address[] memory ranked)
    {
        address[] storage order = round.commitmentOrder;
        uint256 count;
        for (uint256 i; i < order.length; ++i) {
            if (round.assignments[order[i]].digest == digest) ++count;
        }
        ranked = new address[](count);
        count = 0;
        for (uint256 i; i < order.length; ++i) {
            if (round.assignments[order[i]].digest == digest) ranked[count++] = order[i];
        }
    }
}
