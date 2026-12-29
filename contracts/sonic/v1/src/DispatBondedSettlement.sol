// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatVerification} from "./DispatVerification.sol";
import {DispatMarketplace} from "./DispatMarketplace.sol";
import {DispatEscrow} from "./DispatEscrow.sol";
import {DispatReputation} from "./DispatReputation.sol";
import {DispatStake} from "./DispatStake.sol";
import {DispatJury} from "./DispatJury.sol";
import {DispatCommission as Commission} from "./DispatCommission.sol";
import {MarketTypes} from "./MarketTypes.sol";

/// @notice Settlement of bonded jobs, linked into DispatMarketplace and run in its storage: it ends a job a
/// committed miner left silent, pays or refunds the held compensation, and applies the jury's final verdict. It
/// holds no state of its own; its events are the marketplace's.
library DispatBondedSettlement {
    uint64 internal constant ACCEPTANCE_SECONDS = 1 minutes;
    uint64 internal constant DISCLOSURE_SECONDS = 1 minutes;
    uint64 internal constant MAXIMUM_TIMEOUT_SECONDS = 1 days;
    uint64 internal constant MAXIMUM_LIFETIME_SECONDS = 7 days;
    uint256 internal constant MINIMUM_REWARD_WEI = 32;
    uint8 internal constant MINIMUM_STAKE_MULTIPLE = 3;
    uint8 internal constant MINIMUM_TRIO_STAKE_MULTIPLE = 5;
    uint8 internal constant MAXIMUM_STAKE_MULTIPLE = 19;
    uint64 internal constant MINIMUM_CHALLENGE_SECONDS = 1 hours;
    uint64 internal constant MAXIMUM_CHALLENGE_SECONDS = 3 days;
    uint8 private constant MAXIMUM_ASSIGNMENTS = 3;
    uint64 private constant FINALIZATION_SECONDS = DISCLOSURE_SECONDS + ACCEPTANCE_SECONDS;
    uint8 private constant MAXIMUM_REPUTATION_POINTS = 100;
    uint8 private constant MAXIMUM_ATTEMPTS = 64;
    uint8 private constant TRUSTED_MATCH_COUNT = 1;
    uint256 private constant MINIMUM_BONDED_REWARD = 2 ether;
    uint64 private constant MINIMUM_BONDED_DISCLOSURE_SECONDS = 10 minutes;
    uint64 private constant MAXIMUM_BONDED_DISCLOSURE_SECONDS = 1 days;
    uint64 private constant JURY_MARGIN_SECONDS = 1 hours;
    uint256 private constant FULL_BPS = 10000;
    uint256 private constant JUROR_FEE_BPS = 500;
    uint256 private constant MINIMUM_JUROR_FEE_WEI = 0.1 ether;
    /// @dev DispatJury.JURY_SIZE.
    uint256 private constant JURY_SIZE = 5;

    error NotReady();
    error Unauthorized();
    error InvalidJob();
    error Unfunded();
    error InvalidResult();
    error InvalidAssignment();
    error InvalidClose();

    event AssignmentTimedOut(bytes32 indexed jobId, address indexed miner);
    event JobSilenced(bytes32 indexed jobId, bytes32 indexed digest, uint64 finalizableAt);
    event JobAccepted(bytes32 indexed jobId, bytes32 indexed digest);
    event JobCancelled(bytes32 indexed jobId);
    event JobExpired(bytes32 indexed jobId);
    event DisagreementRefuted(bytes32 indexed jobId);
    event ResultOutvoted(bytes32 indexed jobId, address indexed miner);
    event JobResolved(bytes32 indexed jobId, bool hasMajority, bytes32 verdict);
    event JobDisputed(bytes32 indexed jobId, address indexed challenger);
    event ResultDisputed(bytes32 indexed jobId, address indexed miner, bytes32 evidenceHash);

    /// @notice What the miner at `rank` earns from a full payout: its share of the reward net of commission.
    function rankShare(MarketTypesShare memory spec, uint256 rank) internal pure returns (uint256) {
        uint256 bps = spec.matches == 2 ? (rank == 0 ? 5500 : 4500) : (rank == 0 ? 4000 : rank == 1 ? 3500 : 2500);
        return Commission.netOf(spec.kind, spec.commission, spec.reward) * bps / FULL_BPS;
    }

    function stakeFor(MarketTypes.JobSpec storage job, uint256 rank, Commission.Kind kind, uint256 commission)
        external
        view
        returns (uint256)
    {
        return job.stakeMultiple * rankShare(MarketTypesShare(job.matches, job.reward, kind, commission), rank);
    }

    /// @dev A job's quorum and reward, with the deployment's commission they are paid under.
    struct MarketTypesShare {
        uint8 matches;
        uint256 reward;
        Commission.Kind kind;
        uint256 commission;
    }

    /// @dev V1 uses the exact full escrow award, including rank one's remainder and the incoming carry.
    function ordinaryAwards(MarketTypesShare memory spec, uint256 carry) internal pure returns (uint256[3] memory) {
        (uint256 commission,) = Commission.feeOf(spec.kind, spec.commission, spec.reward, carry);
        return splitOrdinaryAwards(spec.matches, spec.reward - commission);
    }

    function splitOrdinaryAwards(uint8 matches, uint256 net) private pure returns (uint256[3] memory) {
        uint256 second = Commission.mulDiv(net, matches == 2 ? 4500 : 3500, FULL_BPS);
        uint256 third = matches == 2 ? 0 : Commission.mulDiv(net, 2500, FULL_BPS);
        return [net - second - third, second, third];
    }

    /// @dev The fee changes by at most one unit across admissible carry. Rank one's remainder can
    /// decrease when both later floors increase, so each rank uses the smaller endpoint award.
    function nativeLocks(MarketTypesShare memory spec, uint8 multiple)
        internal
        pure
        returns (uint256[3] memory amounts)
    {
        uint256 lowNet = Commission.netOf(spec.kind, spec.commission, spec.reward);
        uint256[3] memory zeroCarry = ordinaryAwards(spec, 0);
        uint256[3] memory highCarry = splitOrdinaryAwards(spec.matches, lowNet);
        for (uint256 rank; rank < spec.matches; ++rank) {
            uint256 award = zeroCarry[rank] < highCarry[rank] ? zeroCarry[rank] : highCarry[rank];
            uint256 floor = spec.reward - award;
            // Later ranks have the same floors in escrow and stake accounting.
            uint256 oldShare =
                rank == 0 ? Commission.mulDiv(lowNet, spec.matches == 2 ? 5500 : 4000, FULL_BPS) : highCarry[rank];
            uint256 original = multiple * oldShare;
            amounts[rank] = original > floor ? original : floor;
        }
    }

    /// @dev Fold the fixed V1 lock rule into the existing stake quote and native admission paths.
    function nativeStakeFor(
        MarketTypes.JobSpec storage job,
        uint256 rank,
        Commission.Kind kind,
        uint256 commission,
        bool reserve
    ) external view returns (uint256 amount) {
        MarketTypesShare memory spec = MarketTypesShare(job.matches, job.reward, kind, commission);
        if (!job.bonded || rank >= job.matches) return job.stakeMultiple * rankShare(spec, rank);
        uint256[3] memory amounts = nativeLocks(spec, job.stakeMultiple);
        amount = amounts[rank];
        if (reserve) {
            for (uint256 later = rank + 1; later < job.matches; ++later) {
                if (amounts[later] > amount) amount = amounts[later];
            }
        }
    }

    function nativeDebit(uint256 reward, uint256 ordinaryAward, uint256 bCollected) internal pure returns (uint256) {
        uint256 honestCost = reward - ordinaryAward;
        return bCollected > honestCost ? bCollected : honestCost;
    }

    /// @dev The deployment's contracts and its commission (DispatCommission), passed by the marketplace.
    struct Contracts {
        DispatStake stake;
        DispatEscrow escrow;
        DispatReputation reputation;
        DispatJury jury;
        Commission.Kind kind;
        uint256 commission;
    }

    struct NativeFees {
        uint256[3] due;
        uint256[3] received;
    }

    struct Challenge {
        bytes32 jobId;
        uint64 disclosedAt;
        uint64 createdBlock;
        uint256 bond;
        DispatStake stake;
        DispatJury jury;
    }

    function challenge(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(bytes32 => address) storage challengers,
        Challenge calldata request
    ) external {
        bool isSilenced =
            job.status == DispatMarketplace.Status.Silenced;
        if (
            job.status != DispatMarketplace.Status.Challengeable && !isSilenced
                || block.timestamp >= request.disclosedAt + job.spec.challengeWindow
        ) revert NotReady();
        DispatVerification.Assignment storage assignment = round.assignments[msg.sender];
        if (
            assignment.phase != DispatVerification.Phase.Missing
                && !(isSilenced && assignment.phase == DispatVerification.Phase.TimedOut && assignment.deadline == 0)
        ) revert Unauthorized();
        if (request.bond != JURY_SIZE * jurorFee(job.spec.reward)) revert Unfunded();
        challengers[request.jobId] = msg.sender;
        request.stake.fundPot{value: request.bond}(request.jobId);
        openCase(job, request.jury, request.jobId, msg.sender, request.createdBlock);
    }

    function openCase(
        DispatMarketplace.Job storage job,
        DispatJury jury,
        bytes32 jobId,
        address challenger,
        uint64 createdBlock
    ) public {
        job.status = DispatMarketplace.Status.Disputed;
        bytes32 paid = challenger != address(0) ? job.result : bytes32(0);
        jury.open(
            jobId,
            jurorFee(job.spec.reward),
            job.spec.timeout + JURY_MARGIN_SECONDS,
            paid,
            createdBlock,
            job.spec.expiresAt + job.spec.challengeWindow
        );
        emit JobDisputed(jobId, challenger);
    }

    function validateSpec(MarketTypes.JobSpec calldata spec, Commission.Kind kind, uint256 commission) external view {
        if (spec.run == bytes32(0) || spec.task == bytes32(0) || spec.recipe == bytes32(0) || spec.policy == bytes32(0))
        {
            revert InvalidJob();
        }
        if (
            spec.timeout == 0 || spec.timeout > MAXIMUM_TIMEOUT_SECONDS
                || block.timestamp + spec.timeout + FINALIZATION_SECONDS >= spec.expiresAt
                || spec.expiresAt > block.timestamp + MAXIMUM_LIFETIME_SECONDS
        ) revert InvalidJob();
        if (spec.minimumReputation > MAXIMUM_REPUTATION_POINTS || spec.attempt > MAXIMUM_ATTEMPTS) revert InvalidJob();
        if (spec.reward != 0 && spec.reward < MINIMUM_REWARD_WEI) revert InvalidJob();
        if (!Commission.isPayable(kind, commission, spec.reward)) revert InvalidJob();
        if (spec.matches == 0 || spec.matches > spec.maximumMiners || spec.maximumMiners > MAXIMUM_ASSIGNMENTS) {
            revert InvalidJob();
        }
        if (spec.matches == TRUSTED_MATCH_COUNT && spec.maximumMiners != TRUSTED_MATCH_COUNT) revert InvalidJob();
        if (!spec.bonded) {
            if (spec.stakeMultiple != 0 || spec.challengeWindow != 0 || spec.disclosureWindow != 0) {
                revert InvalidJob();
            }
            return;
        }
        // Two independent runs must agree before a bonded payout, and the jury replaces the third slot.
        if (
            spec.matches == TRUSTED_MATCH_COUNT || spec.maximumMiners != spec.matches || spec.minimumReputation != 0
                || spec.reward < MINIMUM_BONDED_REWARD || Commission.exceedsBondedCap(kind, commission, spec.reward)
                || spec.stakeMultiple < MINIMUM_STAKE_MULTIPLE || spec.matches == MAXIMUM_ASSIGNMENTS
                && spec.stakeMultiple < MINIMUM_TRIO_STAKE_MULTIPLE || spec.stakeMultiple > MAXIMUM_STAKE_MULTIPLE
                || spec.challengeWindow < MINIMUM_CHALLENGE_SECONDS || spec.challengeWindow > MAXIMUM_CHALLENGE_SECONDS
                || spec.disclosureWindow < MINIMUM_BONDED_DISCLOSURE_SECONDS
                || spec.disclosureWindow > MAXIMUM_BONDED_DISCLOSURE_SECONDS
                || block.timestamp + spec.timeout + spec.disclosureWindow + ACCEPTANCE_SECONDS >= spec.expiresAt
        ) revert InvalidJob();
    }

    struct Payment {
        bytes32 jobId;
        bytes32 digest;
        DispatEscrow escrow;
        DispatReputation reputation;
    }

    function pay(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => DispatMarketplace.PinnedPayment) storage pinnedPayments,
        mapping(bytes32 => uint64) storage settledAt,
        address[] memory ranked,
        Payment calldata payment
    ) external {
        bytes32 jobId = payment.jobId;
        bytes32 digest = payment.digest;
        if (round.disagreement && isRefuted(round, job.spec.matches, digest)) {
            // The first committers agreed after all: the extra slot was not needed. Pay only them, so a wallet of
            // the client's own admitted on a false claim recovers nothing, and charge the client for the claim.
            ranked = firstRanks(ranked, job.spec.matches);
            payment.reputation.clientTimeout(jobId, job.client);
            emit DisagreementRefuted(jobId);
        }
        settledAt[jobId] = uint64(block.timestamp);
        job.status = DispatMarketplace.Status.Accepted;
        job.result = digest;
        payment.escrow.settle(jobId, ranked);
        bool opensDisputeWindow = !job.spec.bonded && job.spec.reward != 0;
        for (uint256 i; i < ranked.length; ++i) {
            address miner = ranked[i];
            if (opensDisputeWindow) pinnedPayments[miner] = DispatMarketplace.PinnedPayment.Paid;
            payment.reputation.success(job.groupId, job.client, miner, job.spec.reward);
        }
        // A disclosed result outvoted by the quorum costs what a missed deadline costs.
        for (uint256 i; i < round.active.length; ++i) {
            address miner = round.active[i];
            if (round.assignments[miner].digest == digest) continue;
            payment.reputation.timeout(jobId, job.client, miner);
            emit ResultOutvoted(jobId, miner);
        }
        emit JobAccepted(jobId, digest);
    }

    function disputePinned(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => DispatMarketplace.PinnedPayment) storage pinnedPayments,
        uint64 settledAt,
        uint64 disputeSeconds,
        DispatReputation reputation,
        bytes32 jobId,
        address miner,
        bytes32 evidenceHash
    ) external {
        if (job.client != msg.sender) revert Unauthorized();
        if (
            job.spec.bonded || job.status != DispatMarketplace.Status.Accepted
                || block.timestamp >= settledAt + disputeSeconds
        ) revert NotReady();
        if (evidenceHash == bytes32(0) || round.assignments[miner].digest != job.result) revert InvalidResult();

        DispatMarketplace.PinnedPayment payment = pinnedPayments[miner];
        if (payment == DispatMarketplace.PinnedPayment.Missing) revert InvalidResult();
        if (payment == DispatMarketplace.PinnedPayment.Disputed) revert InvalidAssignment();
        pinnedPayments[miner] = DispatMarketplace.PinnedPayment.Disputed;
        reputation.disputed(jobId, job.client, miner);
        emit ResultDisputed(jobId, miner, evidenceHash);
    }

    function isRefuted(DispatVerification.Round storage round, uint8 quorum, bytes32 digest)
        private
        view
        returns (bool)
    {
        if (round.commitmentOrder.length < quorum) return false;
        for (uint256 i; i < quorum; ++i) {
            if (round.assignments[round.commitmentOrder[i]].digest != digest) return false;
        }
        return true;
    }

    function firstRanks(address[] memory ranked, uint8 quorum) private pure returns (address[] memory first) {
        first = new address[](quorum);
        for (uint256 i; i < quorum; ++i) {
            first[i] = ranked[i];
        }
    }

    /// @notice Each juror's fee for a bonded job: 5% of the gross, at least 0.1 S.
    function jurorFee(uint256 reward) internal pure returns (uint256) {
        uint256 fee = reward * JUROR_FEE_BPS / FULL_BPS;
        return fee > MINIMUM_JUROR_FEE_WEI ? fee : MINIMUM_JUROR_FEE_WEI;
    }

    /// @dev The disclosers' shares grossed up by the commission the treasury would have taken on them.
    function grossOf(MarketTypesShare memory spec, uint256 owed) private pure returns (uint256) {
        return Commission.grossOf(spec.kind, spec.commission, spec.reward, owed);
    }

    /// @dev What one of `silent` committers at `rank` is charged: one fee, then its part of the disclosers' shares
    /// grossed up by the commission, capped by its lock. The validated stake multiple makes the lock cover it.
    function silentCharge(MarketTypesShare memory spec, uint8 multiple, uint256 rank, uint256 owed, uint256 silent)
        private
        pure
        returns (uint256)
    {
        uint256 charge = jurorFee(spec.reward) + (grossOf(spec, owed) + silent - 1) / silent;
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
        MarketTypesShare memory spec = MarketTypesShare(job.spec.matches, job.spec.reward, c.kind, c.commission);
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

    /// @dev The native admission ledger has already authenticated the frozen roster and the tagged locks.
    function holdNative(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        uint256[3] storage actualCharges,
        bytes32 jobId,
        bytes32 digest,
        uint256 silent,
        Contracts memory c
    ) external returns (uint64 disclosedAt) {
        MarketTypesShare memory spec = MarketTypesShare(job.spec.matches, job.spec.reward, c.kind, c.commission);
        address[] storage order = round.commitmentOrder;
        uint256 owed;
        for (uint256 i; i < order.length; ++i) {
            if (round.assignments[order[i]].phase == DispatVerification.Phase.Revealed) {
                owed += rankShare(spec, i);
            }
        }
        if (owed == 0 || c.stake.pots(jobId) != 0) revert NotReady();
        // Both admission and the verdict may see other carries. Quote once when the debit enters custody.
        uint256[3] memory awards = ordinaryAwards(spec, c.escrow.commissionRemainder(job.groupId));
        uint64 forced = job.spec.expiresAt - ACCEPTANCE_SECONDS;
        disclosedAt = block.timestamp < forced ? uint64(block.timestamp) : forced;
        job.status = DispatMarketplace.Status.Silenced;
        job.result = digest;
        delete round.active;
        for (uint256 i; i < order.length; ++i) {
            address miner = order[i];
            DispatVerification.Assignment storage assignment = round.assignments[miner];
            if (assignment.phase != DispatVerification.Phase.Committed) continue;
            uint256 bCollected = silentCharge(spec, job.spec.stakeMultiple, i, owed, silent);
            uint256 charge = nativeDebit(spec.reward, awards[i], bCollected);
            uint256 amount = locks[miner];
            if (charge > amount) charge = amount;
            actualCharges[i] = charge;
            delete locks[miner];
            assignment.phase = DispatVerification.Phase.TimedOut;
            assignment.deadline = 0;
            c.stake.settleExecutionLock(jobId, miner, charge);
            c.reputation.timeout(jobId, job.client, miner);
            emit AssignmentTimedOut(jobId, miner);
        }
        c.escrow.cancel(jobId);
        emit JobSilenced(jobId, digest, disclosedAt + job.spec.challengeWindow);
    }

    /// @dev Resolves the ordinary held pot before the native ledger allocates its separate timeout pool.
    function completeNativeHeld(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        uint256[3] storage actualCharges,
        bytes32 jobId,
        address challenger,
        Contracts memory c
    ) external returns (NativeFees memory receipts) {
        bool challenged = job.status == DispatMarketplace.Status.Disputed;
        if (challenged) {
            if (challenger == address(0)) revert NotReady();
        } else if (job.status != DispatMarketplace.Status.Silenced || challenger != address(0)) {
            revert NotReady();
        }
        bool hasMajority;
        bool isUnseated;
        bool isUpheld;
        bytes32 verdict = job.result;
        if (challenged) {
            bool isFinal;
            (isFinal, hasMajority, verdict, isUnseated, isUpheld) = c.jury.verdict(jobId);
            if (!isFinal) revert NotReady();
        } else {
            c.jury.release(jobId);
        }

        bool digestStands = verdict == job.result;
        job.status = DispatMarketplace.Status.Expired;
        receipts = payNativeHeld(job, round, locks, actualCharges, jobId, digestStands, hasMajority && !digestStands, c);
        if (challenged) {
            uint256 feesPaid = c.jury.settleJurors(jobId);
            payChallenger(job, jobId, challenger, verdict, isUnseated, isUpheld, feesPaid, c);
        }
        c.stake.burnPot(jobId);
        emit JobExpired(jobId);
        if (challenged) emit JobResolved(jobId, hasMajority, verdict);
    }

    function payNativeHeld(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        uint256[3] storage actualCharges,
        bytes32 jobId,
        bool digestStands,
        bool convicted,
        Contracts memory c
    ) private returns (NativeFees memory receipts) {
        MarketTypesShare memory spec = MarketTypesShare(job.spec.matches, job.spec.reward, c.kind, c.commission);
        uint256 owed;
        uint256 fee = jurorFee(job.spec.reward);
        address[] storage order = round.commitmentOrder;
        for (uint256 i; i < order.length; ++i) {
            address miner = order[i];
            if (round.assignments[miner].phase != DispatVerification.Phase.Revealed) continue;
            uint256 slash = convicted ? locks[miner] : 0;
            delete locks[miner];
            c.stake.settleExecutionLock(jobId, miner, slash);
            if (convicted) c.reputation.timeout(jobId, job.client, miner);
        }
        for (uint256 i; i < order.length; ++i) {
            address miner = order[i];
            if (digestStands && round.assignments[miner].phase == DispatVerification.Phase.Revealed) {
                uint256 due = rankShare(spec, i);
                receipts.due[i] = due;
                receipts.received[i] = c.stake.payPot(jobId, miner, due);
                owed += due;
            } else if (!digestStands && actualCharges[i] > fee) {
                c.stake.payPot(jobId, miner, actualCharges[i] - fee);
            }
        }
        if (owed != 0) {
            uint256 commission = c.stake.payPot(jobId, address(this), grossOf(spec, owed) - owed);
            if (commission != 0) {
                // Withdraw only this job's treasury credit, never any other marketplace balance.
                if (c.stake.credits(address(this)) != commission || c.stake.unbonding(address(this)) != 0) {
                    revert NotReady();
                }
                c.stake.withdraw(payable(address(c.escrow)));
            }
        }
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
        MarketTypesShare memory spec = MarketTypesShare(job.spec.matches, job.spec.reward, c.kind, c.commission);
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
        if (isUpheld && c.stake.payPot(jobId, address(this), grossOf(spec, owed) - owed) != 0) {
            // The vault pays the marketplace's credit to the escrow, which credits it to the treasury.
            c.stake.withdraw(payable(address(c.escrow)));
        }
    }

    /// @dev A committer the silence charged (endSilence cleared its deadline). A committer timed out before the
    /// silence paid at most the plain charge, which is burned, and takes no part in the held compensation.
    function isSilent(DispatVerification.Assignment storage assignment) private view returns (bool) {
        return assignment.phase == DispatVerification.Phase.TimedOut && assignment.deadline == 0;
    }

    /// @dev Retire ordinary silence from authenticated native assignment locks.
    function retireNativeSilent(
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        address client,
        bytes32 jobId,
        uint256 fee,
        DispatStake stake,
        DispatReputation reputation,
        address target,
        bool sweep
    ) external {
        // No other ordinary settlement is active. Burn only what this operation puts in the pot.
        if (stake.pots(jobId) != 0) revert InvalidClose();
        if (sweep) {
            uint256 retained;
            for (uint256 i; i < round.active.length; ++i) {
                address miner = round.active[i];
                if (round.assignments[miner].phase == DispatVerification.Phase.Committed) {
                    timeoutNativeSilent(round, locks, client, jobId, fee, stake, reputation, miner);
                } else {
                    if (retained != i) round.active[retained] = miner;
                    ++retained;
                }
            }
            while (round.active.length > retained) round.active.pop();
        } else {
            if (round.assignments[target].phase != DispatVerification.Phase.Committed) revert InvalidAssignment();
            for (uint256 i; i < round.active.length; ++i) {
                if (round.active[i] != target) continue;
                round.active[i] = round.active[round.active.length - 1];
                round.active.pop();
                timeoutNativeSilent(round, locks, client, jobId, fee, stake, reputation, target);
                stake.burnPot(jobId);
                return;
            }
            revert InvalidAssignment();
        }
        stake.burnPot(jobId);
    }

    function timeoutNativeSilent(
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        address client,
        bytes32 jobId,
        uint256 fee,
        DispatStake stake,
        DispatReputation reputation,
        address miner
    ) private {
        uint256 amount = locks[miner];
        uint256 charge = fee < amount ? fee : amount;
        round.assignments[miner].phase = DispatVerification.Phase.TimedOut;
        delete locks[miner];
        stake.settleExecutionLock(jobId, miner, charge);
        reputation.timeout(jobId, client, miner);
        emit AssignmentTimedOut(jobId, miner);
    }

    /// @dev The native admission ledger has authenticated the revealed tags and retired every silent committer.
    /// Apply B's unchallenged verdict and return fee receipts indexed by original commitment.
    function resolveNativeDisagreement(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        Contracts memory c
    ) external returns (bool paid, NativeFees memory receipts) {
        (bool isFinal, bool hasMajority, bytes32 verdict,,) = c.jury.verdict(jobId);
        if (!isFinal) revert NotReady();
        address[] memory winners = hasMajority ? matching(round, verdict) : new address[](0);
        paid = winners.length != 0;
        job.status = paid ? DispatMarketplace.Status.Accepted : DispatMarketplace.Status.Cancelled;
        chargeNativeDisclosers(job, round, locks, jobId, hasMajority, verdict, c);
        c.jury.settleJurors(jobId);
        if (paid) {
            job.result = verdict;
            uint256[3] memory credits = c.escrow.settleSharesWithReceipt(jobId, winners, job.spec.matches);
            uint256 winner;
            for (uint256 i; i < round.commitmentOrder.length; ++i) {
                address miner = round.commitmentOrder[i];
                if (round.assignments[miner].digest != verdict) continue;
                uint256 credit = credits[winner++];
                receipts.due[i] = credit;
                receipts.received[i] = credit;
                c.reputation.success(job.groupId, job.client, miner, job.spec.reward);
            }
            emit JobAccepted(jobId, verdict);
        } else {
            c.escrow.cancel(jobId);
            emit JobCancelled(jobId);
        }
        c.stake.burnPot(jobId);
        emit JobResolved(jobId, hasMajority, verdict);
    }

    function chargeNativeDisclosers(
        DispatMarketplace.Job storage job,
        DispatVerification.Round storage round,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        bool hasMajority,
        bytes32 verdict,
        Contracts memory c
    ) private {
        uint256 neutralCharge;
        uint256 remainder;
        if (!hasMajority) {
            uint256 due = jurorFee(job.spec.reward) * c.jury.seatedCount(jobId, 0);
            uint256 disclosers = round.active.length;
            neutralCharge = due / disclosers;
            remainder = due % disclosers;
        }
        for (uint256 i; i < round.commitmentOrder.length; ++i) {
            address miner = round.commitmentOrder[i];
            if (round.assignments[miner].phase != DispatVerification.Phase.Revealed) continue;
            uint256 amount = locks[miner];
            bool convicted = hasMajority && round.assignments[miner].digest != verdict;
            uint256 charge = neutralCharge;
            // Allocate the remainder in commitment order among disclosers.
            if (remainder != 0) {
                ++charge;
                --remainder;
            }
            if (convicted || charge > amount) charge = amount;
            delete locks[miner];
            c.stake.settleExecutionLock(jobId, miner, charge);
            if (convicted) c.reputation.timeout(jobId, job.client, miner);
        }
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
    ) internal {
        uint256 bond = JURY_SIZE * jurorFee(job.spec.reward);
        if (verdict != job.result) {
            bool isSponsor = challenger == job.client || c.escrow.hasSponsored(jobId, challenger);
            c.stake.payPot(jobId, challenger, isSponsor ? bond : 2 * bond);
        } else if (isUnseated) {
            c.stake.payPot(jobId, challenger, bond);
        } else if (!isUpheld && bond > feesPaid) {
            c.stake.payPot(jobId, challenger, bond - feesPaid);
        }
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
