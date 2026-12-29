// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {NativeAdmissionVm, NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

interface NativeDecisionGVerdictVm {
    function etch(address account, bytes calldata code) external;
    function setBlockhash(uint256 height, bytes32 hash) external;
}

contract NativeDecisionGV6RejectsPayout {
    receive() external payable {
        if (msg.value == 21 ether || msg.value == 2.5 ether) revert("refused native payout");
    }
}

contract NativeDecisionGV6VerdictsTest is NativeBondedAdmissionFixture {
    NativeDecisionGVerdictVm private constant verdictVm =
        NativeDecisionGVerdictVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint256 private constant GROSS = 100 ether;
    uint256 private constant CLIENT_AMOUNT = 60 ether;
    uint256 private constant SPONSOR_AMOUNT = GROSS - CLIENT_AMOUNT;
    uint256 private constant FIRST_LOCK = 130 ether;
    uint256 private constant SECOND_LOCK = 113.75 ether;
    uint256 private constant THIRD_LOCK = 83.75 ether;
    uint256 private constant SECOND_DUE = 22.75 ether;
    uint256 private constant THIRD_DUE = 16.25 ether;
    uint256 private constant TREASURY_DUE = 21 ether;
    uint256 private constant FEE = 5 ether;
    uint256 private constant BOND = 5 * FEE;
    uint256 private constant SEAT_LOCK = 11 * FEE;
    uint256 private constant ABSENCE_FEE = 3 * FEE;
    uint256 private constant PRECOMMIT_CHARGE = 2.5 ether;
    uint256 private constant SILENCE_CHARGE = 74 ether;
    uint256 private constant UPHELD_RESIDUE = SILENCE_CHARGE - SECOND_DUE - THIRD_DUE - TREASURY_DUE;
    uint64 private constant COMMIT_TICK = 230;
    uint64 private constant TIMEOUT_TICK = OPENING_LEAD + EXECUTION_SPAN;
    uint64 private constant QUORUM_TICK = TIMEOUT_TICK + 1;
    uint64 private constant CUTOFF_TICK = QUORUM_TICK + QUORUM_CONFIRMATION + TASK_DISCLOSURE;
    address private constant SPONSOR = address(0x5150);
    bytes32 private constant OTHER = keccak256("verdict G rejects held digest");
    bytes32 private constant ALT = keccak256("verdict G another view");
    bytes32 private constant DRAW_SEED = keccak256("native V6 held verdicts");
    bytes32 private constant RETIRED = keccak256("ExecutionRetired(bytes32,address,uint256,uint256)");
    bytes32 private constant ALLOCATED = keccak256("ExecutionTimeoutAllocated(bytes32,uint256,uint256)");
    bytes32 private constant POT_BURNED = keccak256("PotBurned(bytes32,uint256)");

    struct Held {
        bytes32 job;
        bytes32 other;
        uint256 beforeBurn;
        uint256 reservation;
    }

    function testNativeV6ConvictionSlashesRaisedDiscloserTagAndPreservesOtherAttempt() external {
        Held memory held = openHold(true);
        challenge(held);
        seat(held.job, 5);
        rule(held.job, [OTHER, OTHER, OTHER, DIGEST, market.jury().NO_INPUTS()]);
        assertVerdict(held.job, OTHER, false, false);
        uint256 staked = stake.totalStaked();
        uint256 otherReservation = market.jury().reservations(held.other);
        uint256 silentCredit = SILENCE_CHARGE - FEE + 2 * BOND;
        uint256 slash = SECOND_LOCK + THIRD_LOCK;
        uint256 ordinaryBurn = SILENCE_CHARGE + BOND + slash + SEAT_LOCK + ABSENCE_FEE - silentCredit - 3 * FEE;

        vm.recordLogs();
        market.resolve(held.job);
        NativeAdmissionVm.Log[] memory logs = vm.getRecordedLogs();
        assertRetiredLog(logs, held.job, REPLACEMENT_MINER, THIRD_LOCK, THIRD_LOCK);
        assertRetiredLog(logs, held.job, SECOND_MINER, SECOND_LOCK, SECOND_LOCK);
        assertBurnLogs(logs, held.job, ordinaryBurn);
        require(stake.totalStaked() == staked - slash - SEAT_LOCK - ABSENCE_FEE, "conviction debited wrong stake");
        require(stake.credits(FIRST_MINER) == silentCredit, "wrong saved charge refund, bond or bounty");
        require(stake.credits(SECOND_MINER) == 0 && stake.credits(REPLACEMENT_MINER) == 0, "conviction paid a revealer");
        require(stake.free(SECOND_MINER) == FIRST_LOCK - SECOND_LOCK, "conviction spent free stake");
        require(
            stake.free(REPLACEMENT_MINER) == 0 && stake.locked(REPLACEMENT_MINER) == PAIR_FIRST_LOCK,
            "wrong tag slashed"
        );
        position(held.other, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        require(market.locks(held.other, REPLACEMENT_MINER) == PAIR_FIRST_LOCK, "other market tag changed");
        require(
            market.jury().reservations(held.other) == otherReservation && market.escrow().isFunded(held.other),
            "other job changed"
        );
        assertSeat(0, FEE, SEAT_LOCK);
        assertSeat(1, FEE, SEAT_LOCK);
        assertSeat(2, FEE, SEAT_LOCK);
        assertSeat(3, 0, 0);
        assertSeat(4, 0, SEAT_LOCK - ABSENCE_FEE);
        assertTerminal(held, ordinaryBurn, silentCredit + 3 * FEE, 0);
    }

    function testNativeV6UnseatedVerdictReleasesRaisedTagAndReturnsChallengeBond() external {
        Held memory held = openHold(false);
        challenge(held);
        seat(held.job, 1);
        assertVerdict(held.job, DIGEST, true, false);
        assertSeat(0, 0, SEAT_LOCK);

        vm.recordLogs();
        market.resolve(held.job);
        NativeAdmissionVm.Log[] memory logs = vm.getRecordedLogs();
        assertRetiredLog(logs, held.job, REPLACEMENT_MINER, THIRD_LOCK, 0);
        assertBurnLogs(logs, held.job, UPHELD_RESIDUE);
        require(stake.credits(FIRST_MINER) == BOND, "unseated verdict lost challenge bond");
        assertPaidRanks();
        assertTerminal(held, UPHELD_RESIDUE, SECOND_DUE + THIRD_DUE + BOND, TREASURY_DUE);
    }

    function testNativeV6UpheldVerdictRollsBackTreasuryAndTimeoutBurnRefusalsBeforeRetry() external {
        Held memory held = openHold(false);
        challenge(held);
        seat(held.job, 5);
        rule(held.job, [DIGEST, DIGEST, DIGEST, OTHER, market.jury().NO_INPUTS()]);
        assertVerdict(held.job, DIGEST, false, true);

        refusePayout(held, address(market.escrow()));
        refusePayout(held, NATIVE_BURN);

        uint256 ordinaryBurn = UPHELD_RESIDUE + BOND + ABSENCE_FEE - 3 * FEE;
        vm.recordLogs();
        market.resolve(held.job);
        NativeAdmissionVm.Log[] memory logs = vm.getRecordedLogs();
        assertRetiredLog(logs, held.job, REPLACEMENT_MINER, THIRD_LOCK, 0);
        assertBurnLogs(logs, held.job, ordinaryBurn);
        require(stake.credits(FIRST_MINER) == 0, "upheld verdict repaid losing challenge");
        assertSeat(0, FEE, SEAT_LOCK);
        assertSeat(1, FEE, SEAT_LOCK);
        assertSeat(2, FEE, SEAT_LOCK);
        assertSeat(3, 0, SEAT_LOCK - ABSENCE_FEE);
        assertSeat(4, 0, SEAT_LOCK);
        assertPaidRanks();
        assertTerminal(held, ordinaryBurn, SECOND_DUE + THIRD_DUE + 3 * FEE, TREASURY_DUE);
    }

    function testNativeV6NoMajorityPaysEachRevealedSeatAndReturnsOnlyUnusedBond() external {
        Held memory held = openHold(false);
        challenge(held);
        seat(held.job, 5);
        rule(held.job, [DIGEST, OTHER, OTHER, ALT, bytes32(0)]);
        assertVerdict(held.job, DIGEST, false, false);
        uint256 returnedBond = BOND - 4 * FEE;
        uint256 ordinaryBurn = UPHELD_RESIDUE + ABSENCE_FEE;

        vm.recordLogs();
        market.resolve(held.job);
        NativeAdmissionVm.Log[] memory logs = vm.getRecordedLogs();
        assertRetiredLog(logs, held.job, REPLACEMENT_MINER, THIRD_LOCK, 0);
        assertBurnLogs(logs, held.job, ordinaryBurn);
        require(stake.credits(FIRST_MINER) == returnedBond, "neutral verdict returned wrong unused bond");
        for (uint256 i; i < 4; ++i) {
            assertSeat(i, FEE, SEAT_LOCK);
        }
        assertSeat(4, 0, SEAT_LOCK - ABSENCE_FEE);
        assertPaidRanks();
        assertTerminal(held, ordinaryBurn, SECOND_DUE + THIRD_DUE + BOND, TREASURY_DUE);
    }

    function openHold(bool retainOtherTag) private returns (Held memory held) {
        for (uint256 i; i < 5; ++i) {
            deposit(juror(i), SEAT_LOCK);
            vm.prank(juror(i));
            stake.setJurorBond(SEAT_LOCK);
        }
        vm.roll(102);
        deposit(FIRST_MINER, FIRST_LOCK);
        deposit(SECOND_MINER, FIRST_LOCK);
        deposit(THIRD_MINER, FIRST_LOCK);
        deposit(REPLACEMENT_MINER, THIRD_LOCK + (retainOtherTag ? PAIR_FIRST_LOCK : 0));
        if (retainOtherTag) {
            held.other = open(2, LONG_LIFETIME);
            admitAt(held.other, REPLACEMENT_MINER, 0, false);
            commit(held.other, REPLACEMENT_MINER);
            position(held.other, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        }

        MarketTypes.JobSpec memory offer = spec(3, LONG_LIFETIME);
        offer.reward = GROSS;
        vm.prank(client);
        held.job = market.openJob{value: CLIENT_AMOUNT}(offer);
        DispatEscrow escrow = market.escrow();
        vm.deal(SPONSOR, SPONSOR_AMOUNT);
        vm.prank(SPONSOR);
        escrow.fund{value: SPONSOR_AMOUNT}(held.job);
        held.beforeBurn = NATIVE_BURN.balance;
        held.reservation = market.jury().reservations(held.job);
        require(held.reservation == 16 * SEAT_LOCK && market.jurorFee(held.job) == FEE, "unexpected jury terms");

        admitAt(held.job, FIRST_MINER, OPENING_LEAD, false);
        admitAt(held.job, SECOND_MINER, OPENING_LEAD, false);
        admitAt(held.job, THIRD_MINER, OPENING_LEAD, false);
        warp(COMMIT_TICK);
        commit(held.job, FIRST_MINER);
        commit(held.job, SECOND_MINER);
        warp(TIMEOUT_TICK);
        market.timeoutAssignment(held.job, THIRD_MINER);
        assertPool(held.job, PRECOMMIT_CHARGE, false);
        admitAt(held.job, REPLACEMENT_MINER, QUORUM_TICK, true);
        position(held.job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Reserved, THIRD_LOCK);
        require(stake.free(REPLACEMENT_MINER) == 0, "replacement used more than its exact reserve");
        commit(held.job, REPLACEMENT_MINER);
        warp(QUORUM_TICK + QUORUM_CONFIRMATION);
        vm.prank(SECOND_MINER);
        market.reveal(held.job, DIGEST, SALT);
        vm.prank(REPLACEMENT_MINER);
        market.reveal(held.job, DIGEST, SALT);
        warp(CUTOFF_TICK);
        market.timeoutAssignment(held.job, FIRST_MINER);
        require(market.getJob(held.job).status == Market.Status.Silenced, "no consistent hold opened");
        require(market.disclosedAt(held.job) == START_UTC + CUTOFF_TICK, "wrong hold anchor");
        require(stake.pots(held.job) == SILENCE_CHARGE && stake.totalCredits() == 0, "wrong frozen V6 hold");
        require(NATIVE_BURN.balance == held.beforeBurn && stake.totalBurned() == 0, "hold burned early");
        require(stake.free(FIRST_MINER) == FIRST_LOCK - SILENCE_CHARGE, "wrong first-rank silence debit");
        Verification.Assignment memory silent = market.getAssignment(held.job, FIRST_MINER);
        require(silent.phase == Verification.Phase.TimedOut && silent.deadline == 0, "wrong charged-silence marker");
        require(market.getAssignment(held.job, THIRD_MINER).deadline != 0, "precommit miss marked as silence");
        assertDiscloserTags(held.job);
        assertPool(held.job, PRECOMMIT_CHARGE, false);

        vm.prank(SPONSOR);
        escrow.refund(held.job);
        vm.prank(client);
        escrow.refund(held.job);
        assertSponsorRefunds();
        conservesVault();
    }

    function admitAt(bytes32 job, address miner, uint64 tick, bool replacement) private {
        warp(tick);
        claim(job, miner, replacement);
        activate(job, miner, readiness(INITIAL_GENERATION, tick + 1, replacement));
    }

    function challenge(Held memory held) private {
        vm.deal(FIRST_MINER, BOND);
        vm.prank(FIRST_MINER);
        market.challenge{value: BOND}(held.job);
        require(market.challengers(held.job) == FIRST_MINER, "charged silent miner could not challenge");
        require(market.jury().getCase(held.job).paid == DIGEST, "case did not bind held digest");
        assertDisputed(held);
    }

    function juror(uint256 index) private pure returns (address) {
        return address(uint160(0x4300 + index));
    }

    function seat(bytes32 job, uint256 count) private {
        DispatJury jury = market.jury();
        uint64 drawBlock = jury.getRound(job, 0).drawBlock;
        vm.roll(drawBlock + 1);
        verdictVm.setBlockhash(drawBlock, DRAW_SEED);
        jury.draw(job);
        for (uint256 i; i < count; ++i) {
            vm.prank(juror(i));
            jury.claimSeat(job, 0);
            require(stake.seatLocked(juror(i)) == SEAT_LOCK, "wrong seat tag");
        }
        vm.warp(jury.getRound(job, 0).claimEnd);
        jury.seatJury(job);
    }

    function rule(bytes32 job, bytes32[5] memory votes) private {
        DispatJury jury = market.jury();
        require(jury.seatedCount(job, 0) == 5, "jury did not seat all five");
        for (uint256 i; i < votes.length; ++i) {
            if (votes[i] == bytes32(0)) continue;
            bytes32 vote = jury.voteCommitment(job, 0, juror(i), votes[i], SALT);
            vm.prank(juror(i));
            jury.commitVote(job, vote);
        }
        vm.warp(jury.getRound(job, 0).commitEnd);
        for (uint256 i; i < votes.length; ++i) {
            if (votes[i] == bytes32(0)) continue;
            vm.prank(juror(i));
            jury.revealVote(job, votes[i], SALT);
        }
        vm.warp(jury.getRound(job, 0).revealEnd);
        jury.rule(job);
        vm.warp(jury.getCase(job).appealEnd);
        jury.close(job);
    }

    function assertVerdict(bytes32 job, bytes32 expected, bool unseated, bool upheld) private view {
        (bool isFinal, bool hasDigest, bytes32 digest, bool isUnseated, bool isUpheld) = market.jury().verdict(job);
        require(isFinal && hasDigest && digest == expected, "wrong final verdict");
        require(isUnseated == unseated && isUpheld == upheld, "wrong verdict treatment");
    }

    function refusePayout(Held memory held, address rejecting) private {
        uint256 vaultBefore = address(stake).balance;
        uint256 escrowBefore = address(market.escrow()).balance;
        uint256 staked = stake.totalStaked();
        bytes memory original = rejecting.code;
        verdictVm.etch(rejecting, type(NativeDecisionGV6RejectsPayout).runtimeCode);
        vm.expectRevert(DispatStake.TransferFailed.selector);
        market.resolve(held.job);
        verdictVm.etch(rejecting, original);

        require(
            address(stake).balance == vaultBefore && address(market.escrow()).balance == escrowBefore,
            "payout moved balances"
        );
        require(stake.totalStaked() == staked, "payout moved principal");
        require(market.jury().getCase(held.job).phase == DispatJury.Phase.Final, "payout changed verdict phase");
        require(!market.jury().getCase(held.job).isSettled, "payout consumed verdict");
        require(market.escrow().credits(TREASURY) == 0, "payout left treasury credit");
        for (uint256 i; i < 5; ++i) {
            require(stake.seatLocked(juror(i)) == SEAT_LOCK && stake.credits(juror(i)) == 0, "payout moved jury funds");
        }
        assertDiscloserTags(held.job);
        assertDisputed(held);
        assertSponsorRefunds();
    }

    function assertDisputed(Held memory held) private view {
        require(market.getJob(held.job).status == Market.Status.Disputed, "case did not stay disputed");
        require(market.jury().reservations(held.job) == held.reservation, "case released jury reserve early");
        require(stake.pots(held.job) == SILENCE_CHARGE + BOND, "case spent hold early");
        require(stake.totalCredits() == 0 && stake.totalBurned() == 0, "case credited or burned early");
        require(NATIVE_BURN.balance == held.beforeBurn, "case moved native burn early");
        assertPool(held.job, PRECOMMIT_CHARGE, false);
        conservesVault();
    }

    function assertDiscloserTags(bytes32 job) private view {
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Committed, SECOND_LOCK);
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Committed, THIRD_LOCK);
        require(
            market.getAssignment(job, SECOND_MINER).phase == Verification.Phase.Revealed, "second disclosure changed"
        );
        require(
            market.getAssignment(job, REPLACEMENT_MINER).phase == Verification.Phase.Revealed,
            "third disclosure changed"
        );
        require(market.locks(job, SECOND_MINER) == SECOND_LOCK, "wrong second market lock");
        require(market.locks(job, REPLACEMENT_MINER) == THIRD_LOCK, "wrong raised market lock");
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Retired, 0);
    }

    function assertPaidRanks() private view {
        require(
            stake.free(SECOND_MINER) == FIRST_LOCK && stake.free(REPLACEMENT_MINER) == THIRD_LOCK,
            "wrong released locks"
        );
        require(stake.credits(SECOND_MINER) == SECOND_DUE, "wrong second-rank B due");
        require(stake.credits(REPLACEMENT_MINER) == THIRD_DUE, "third-rank B due came from raised lock");
    }

    function assertSeat(uint256 index, uint256 credit, uint256 bond) private view {
        address account = juror(index);
        require(stake.seatLocked(account) == 0 && stake.jurorBond(account) == bond, "wrong seat release or penalty");
        require(stake.credits(account) == credit, "wrong juror credit");
    }

    function assertTerminal(Held memory held, uint256 ordinaryBurn, uint256 credits, uint256 treasury) private {
        require(
            market.getJob(held.job).status == Market.Status.Expired && market.settledAt(held.job) == 0,
            "wrong terminal state"
        );
        require(
            market.jury().getCase(held.job).isSettled && market.jury().reservations(held.job) == 0,
            "verdict not consumed"
        );
        position(held.job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        position(held.job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        require(
            market.locks(held.job, SECOND_MINER) == 0 && market.locks(held.job, REPLACEMENT_MINER) == 0,
            "tag survived verdict"
        );
        require(stake.free(FIRST_MINER) == FIRST_LOCK - SILENCE_CHARGE, "silence debit replayed");
        require(stake.free(THIRD_MINER) == FIRST_LOCK - PRECOMMIT_CHARGE, "precommit debit replayed");
        assertPool(held.job, 0, true);

        vm.expectRevert(Market.NotReady.selector);
        market.resolve(held.job);
        require(
            stake.pots(held.job) == 0 && stake.totalPots() == 0 && stake.totalCredits() == credits,
            "wrong final balances"
        );
        uint256 burned = ordinaryBurn + PRECOMMIT_CHARGE;
        require(stake.totalBurned() == burned && NATIVE_BURN.balance == held.beforeBurn + burned, "wrong native burn");
        DispatEscrow escrow = market.escrow();
        require(escrow.credits(TREASURY) == treasury, "wrong treasury proceeds");
        require(address(escrow).balance == escrow.totalCredits() + escrow.totalEscrowed(), "escrow does not reconcile");
        assertSponsorRefunds();
        conservesVault();
    }

    function assertSponsorRefunds() private view {
        DispatEscrow escrow = market.escrow();
        require(
            escrow.credits(client) == CLIENT_AMOUNT && escrow.credits(SPONSOR) == SPONSOR_AMOUNT,
            "wrong sponsor refunds"
        );
    }

    function assertPool(bytes32 job, uint256 outstanding, bool finalized) private view {
        (uint256 principal, bool isFinal) = stake.timeoutPools(job);
        require(principal == outstanding && isFinal == finalized, "wrong precommit pool");
        require(stake.totalTimeoutHeld() == outstanding, "precommit principal was mixed with verdict");
    }

    function assertRetiredLog(
        NativeAdmissionVm.Log[] memory logs,
        bytes32 job,
        address miner,
        uint256 expectedLock,
        uint256 expectedDebit
    ) private view {
        uint256 matches;
        bytes32 account = bytes32(uint256(uint160(miner)));
        for (uint256 i; i < logs.length; ++i) {
            NativeAdmissionVm.Log memory row = logs[i];
            if (
                row.emitter != address(stake) || row.topics.length != 3 || row.topics[0] != RETIRED
                    || row.topics[1] != job || row.topics[2] != account
            ) continue;
            (uint256 amount, uint256 debit) = abi.decode(row.data, (uint256, uint256));
            require(amount == expectedLock && debit == expectedDebit, "wrong actual tag retirement receipt");
            ++matches;
        }
        require(matches == 1, "missing or duplicate tag retirement receipt");
    }

    function assertBurnLogs(NativeAdmissionVm.Log[] memory logs, bytes32 job, uint256 ordinaryBurn) private view {
        uint256 ordinaryEvents;
        uint256 timeoutEvents;
        for (uint256 i; i < logs.length; ++i) {
            NativeAdmissionVm.Log memory row = logs[i];
            if (row.emitter != address(stake) || row.topics.length != 2 || row.topics[1] != job) continue;
            if (row.topics[0] == POT_BURNED) {
                require(abi.decode(row.data, (uint256)) == ordinaryBurn, "wrong ordinary verdict burn receipt");
                ++ordinaryEvents;
            } else if (row.topics[0] == ALLOCATED) {
                (uint256 principal, uint256 burned) = abi.decode(row.data, (uint256, uint256));
                require(principal == PRECOMMIT_CHARGE && burned == principal, "wrong isolated timeout burn receipt");
                ++timeoutEvents;
            }
        }
        require(ordinaryEvents == 1 && timeoutEvents == 1, "missing or duplicate burn receipt");
    }
}
