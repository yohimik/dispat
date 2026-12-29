// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatMarketplace} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatBondedAdmissionV1 as Admission} from "../src/v1/DispatBondedAdmissionV1.sol";
import {NativeAdmissionVm, NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

interface NativeCloseVm {
    function etch(address account, bytes calldata code) external;
}

contract NativeCloseRejectingBurn {
    receive() external payable {
        revert("native burn unavailable");
    }
}

contract NativeBondedPartialCloseTest is NativeBondedAdmissionFixture {
    NativeCloseVm private constant closeVm = NativeCloseVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint8 private constant PAIR = 2;
    uint8 private constant TRIO = 3;
    uint64 private constant FIRST_ACTIVATION_TICK = OPENING_LEAD;
    uint64 private constant FIRST_COMMITMENT_TICK = FIRST_ACTIVATION_TICK + EXECUTION_SPAN - 1;
    uint64 private constant LAST_ORIGINAL_TICK = FIRST_COMMITMENT_TICK + ORIGINAL_LAG;
    uint64 private constant ORIGINAL_DEADLINE_TICK = LAST_ORIGINAL_TICK + EXECUTION_SPAN;
    uint64 private constant REPLACEMENT_TICK = ORIGINAL_DEADLINE_TICK + REPLACEMENT_INCLUSION;
    uint64 private constant ADMISSION_CUTOFF_TICK = FIRST_COMMITMENT_TICK + PAIRING_SPAN;
    uint64 private constant REPLACEMENT_DEADLINE_TICK = REPLACEMENT_TICK + EXECUTION_SPAN;
    uint256 private constant TIMEOUT_DEBIT = 0.05 ether;
    uint256 private constant CLIENT_CONTRIBUTION = 0.75 ether;
    uint256 private constant SPONSOR_CONTRIBUTION = REWARD - CLIENT_CONTRIBUTION;
    address private constant SPONSOR = address(0x5150);
    address private constant OTHER_PAYER = address(0x105);
    address private constant OBSERVER = address(0x106);
    bytes32 private constant FAILURE_EVIDENCE = keccak256("execution reported a failure");
    bytes32 private constant POOL_FROZEN_TOPIC = keccak256("PoolFrozen(bytes32,uint256)");
    bytes32 private constant POOL_FINALIZED_TOPIC = keccak256("PoolFinalized(bytes32,uint256,uint256)");

    function testNativePartialExpiryWaitsForEveryHeldDeadlineAndSweepsOnlyItsAttempt() external {
        bytes32 job = openWithSponsor(TRIO, SHORTEST_LIFETIME, CLIENT_CONTRIBUTION);
        bytes32 other = open(PAIR, LONG_LIFETIME);
        uint256 otherJuryReserve = market.jury().reservations(other);
        deposit(FIRST_MINER, TRIO_FIRST_LOCK + PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, TRIO_SECOND_LOCK);
        deposit(THIRD_MINER, TRIO_SECOND_LOCK);
        deposit(REPLACEMENT_MINER, TRIO_SECOND_LOCK);
        deposit(OTHER_PAYER, PAIR_FIRST_LOCK);
        admitAt(other, FIRST_MINER, 0, false);
        admitAt(other, OTHER_PAYER, 0, false);
        commit(other, FIRST_MINER);

        admitAt(job, FIRST_MINER, FIRST_ACTIVATION_TICK, false);
        warp(EXECUTION_SPAN);
        market.timeoutAssignment(other, OTHER_PAYER);
        warp(FIRST_COMMITMENT_TICK);
        commit(job, FIRST_MINER);
        admitAt(job, SECOND_MINER, LAST_ORIGINAL_TICK, false);
        admitAt(job, THIRD_MINER, LAST_ORIGINAL_TICK, false);
        warp(ORIGINAL_DEADLINE_TICK);
        market.timeoutAssignment(job, SECOND_MINER);
        admitAt(job, REPLACEMENT_MINER, REPLACEMENT_TICK, true);
        require(
            market.getAssignment(job, THIRD_MINER).deadline == START_UTC + ORIGINAL_DEADLINE_TICK, "bad overdue fixture"
        );
        require(
            market.getAssignment(job, REPLACEMENT_MINER).deadline == START_UTC + REPLACEMENT_DEADLINE_TICK,
            "bad live fixture"
        );
        uint256 burnBefore = NATIVE_BURN.balance;
        uint256 vaultBefore = address(stake).balance;
        require(market.jury().reservations(job) > 0, "missing jury reservation");

        assertMixedCannotClose(job, ADMISSION_CUTOFF_TICK);
        assertMixedCannotClose(job, REPLACEMENT_DEADLINE_TICK - 1);
        require(NATIVE_BURN.balance == burnBefore, "early close burned stake");

        warp(REPLACEMENT_DEADLINE_TICK);
        assertBurnRefusalRollsBackMixedClose(job, burnBefore, vaultBefore);
        vm.recordLogs();
        vm.prank(OBSERVER);
        market.expire(job);
        assertTerminalPoolEvents(job, 3 * TIMEOUT_DEBIT, vm.getRecordedLogs());
        assertExpired(job, FIRST_MINER);
        assertFinalized(job, burnBefore, 3 * TIMEOUT_DEBIT);
        require(address(stake).balance == vaultBefore - 3 * TIMEOUT_DEBIT, "wrong native burn outflow");
        require(stake.free(SECOND_MINER) == TRIO_SECOND_LOCK - TIMEOUT_DEBIT, "prebooked miner debited twice");
        require(stake.free(THIRD_MINER) == TRIO_SECOND_LOCK - TIMEOUT_DEBIT, "sweep skipped overdue original");
        require(stake.free(REPLACEMENT_MINER) == TRIO_SECOND_LOCK - TIMEOUT_DEBIT, "sweep skipped replacement");
        require(
            stake.free(FIRST_MINER) == TRIO_FIRST_LOCK && stake.locked(FIRST_MINER) == PAIR_FIRST_LOCK,
            "wrong scoped lock release"
        );
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        require(
            market.getAssignment(job, THIRD_MINER).phase == Verification.Phase.TimedOut, "market left original active"
        );
        require(
            market.getAssignment(job, REPLACEMENT_MINER).phase == Verification.Phase.TimedOut,
            "market left replacement active"
        );

        position(other, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        require(market.locks(other, FIRST_MINER) == PAIR_FIRST_LOCK, "cross-attempt market lock changed");
        require(market.jury().reservations(other) == otherJuryReserve, "cross-attempt jury reservation changed");
        assertPool(other, TIMEOUT_DEBIT, false);
        require(stake.totalTimeoutHeld() == TIMEOUT_DEBIT, "foreign timeout principal consumed");
        assertRefunds(job, CLIENT_CONTRIBUTION, SPONSOR_CONTRIBUTION);
        assertNoReplay(job, FIRST_MINER, burnBefore + 3 * TIMEOUT_DEBIT);
        conservesVault();
    }

    function testNativeTimeoutEntryClosesAtTheCutoffWhenNoExecutionWindowRemains() external {
        bytes32 job = openWithSponsor(TRIO, SHORTEST_LIFETIME, CLIENT_CONTRIBUTION);
        deposit(FIRST_MINER, TRIO_FIRST_LOCK);
        deposit(SECOND_MINER, TRIO_FIRST_LOCK);
        deposit(THIRD_MINER, TRIO_FIRST_LOCK);
        admitAt(job, FIRST_MINER, FIRST_ACTIVATION_TICK, false);
        admitAt(job, SECOND_MINER, FIRST_ACTIVATION_TICK, false);
        admitAt(job, THIRD_MINER, FIRST_ACTIVATION_TICK, false);
        vm.prank(SECOND_MINER);
        market.reportFailure(job, FAILURE_EVIDENCE);
        vm.prank(client);
        market.excuseFailure(job, SECOND_MINER);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        require(stake.free(SECOND_MINER) == TRIO_FIRST_LOCK && stake.totalTimeoutHeld() == 0, "excusal charged stake");
        warp(FIRST_COMMITMENT_TICK);
        commit(job, FIRST_MINER);
        warp(FIRST_ACTIVATION_TICK + EXECUTION_SPAN);
        market.timeoutAssignment(job, THIRD_MINER);
        assertPool(job, TIMEOUT_DEBIT, false);
        warp(ADMISSION_CUTOFF_TICK - 1);
        vm.expectRevert();
        market.timeoutAssignment(job, FIRST_MINER);
        require(market.locks(job, FIRST_MINER) == TRIO_FIRST_LOCK, "early timeout touched committed lock");
        require(market.getJob(job).status == DispatMarketplace.Status.Open, "job closed before admission cutoff");

        uint256 burnBefore = NATIVE_BURN.balance;
        warp(ADMISSION_CUTOFF_TICK);
        vm.recordLogs();
        vm.prank(OBSERVER);
        market.timeoutAssignment(job, FIRST_MINER);
        assertTerminalPoolEvents(job, TIMEOUT_DEBIT, vm.getRecordedLogs());
        assertExpired(job, FIRST_MINER);
        assertFinalized(job, burnBefore, TIMEOUT_DEBIT);
        require(
            stake.free(FIRST_MINER) == TRIO_FIRST_LOCK && stake.locked(FIRST_MINER) == 0,
            "partial committer lost its lock"
        );
        require(stake.free(SECOND_MINER) == TRIO_FIRST_LOCK, "excused miner lost collateral at close");
        require(stake.free(THIRD_MINER) == TRIO_FIRST_LOCK - TIMEOUT_DEBIT, "prebooked debit changed at close");
        assertRefunds(job, CLIENT_CONTRIBUTION, SPONSOR_CONTRIBUTION);
        assertNoReplay(job, THIRD_MINER, burnBefore + TIMEOUT_DEBIT);
        conservesVault();
    }

    function testNativeNoCommitmentExpiresOnlyAtJobExpiryAndAReportedFailureCostsZero() external {
        bytes32 job = openWithSponsor(PAIR, SHORTEST_LIFETIME, CLIENT_CONTRIBUTION);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        admitAt(job, FIRST_MINER, 0, false);
        admitAt(job, SECOND_MINER, 0, false);
        vm.prank(SECOND_MINER);
        market.reportFailure(job, FAILURE_EVIDENCE);
        uint256 burnBefore = NATIVE_BURN.balance;
        warp(SHORTEST_LIFETIME - 1);
        vm.expectRevert();
        market.expire(job);
        vm.prank(client);
        vm.expectRevert();
        market.cancel(job);
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Reserved, PAIR_FIRST_LOCK);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Reserved, PAIR_FIRST_LOCK);
        assertPool(job, 0, false);

        warp(SHORTEST_LIFETIME);
        vm.recordLogs();
        market.expire(job);
        assertTerminalPoolEvents(job, TIMEOUT_DEBIT, vm.getRecordedLogs());
        assertExpired(job, address(0));
        assertFinalized(job, burnBefore, TIMEOUT_DEBIT);
        require(stake.free(FIRST_MINER) == PAIR_FIRST_LOCK - TIMEOUT_DEBIT, "unreported miss not charged");
        require(stake.free(SECOND_MINER) == PAIR_FIRST_LOCK, "reported failure was charged");
        require(market.getAssignment(job, SECOND_MINER).phase == Verification.Phase.TimedOut, "reported row not closed");
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        assertRefunds(job, CLIENT_CONTRIBUTION, SPONSOR_CONTRIBUTION);
        assertNoReplay(job, FIRST_MINER, burnBefore + TIMEOUT_DEBIT);
        conservesVault();
    }

    function testNativeEmptyCancellationBurnsPrebookedDebitAfterSponsorWithdraws() external {
        bytes32 job = openWithSponsor(PAIR, SHORTEST_LIFETIME, 0);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        admitAt(job, FIRST_MINER, 0, false);
        claim(job, SECOND_MINER, false);
        warp(EXECUTION_SPAN);
        market.timeoutAssignment(job, FIRST_MINER);
        assertPool(job, TIMEOUT_DEBIT, false);
        DispatEscrow escrow = market.escrow();
        vm.prank(SPONSOR);
        market.withdrawFunding(job);
        require(escrow.contributed(job) == 0 && escrow.totalEscrowed() == 0, "sponsor contribution retained");
        require(escrow.credits(SPONSOR) == REWARD, "sponsor withdrawal not exact");
        assertPool(job, TIMEOUT_DEBIT, false);

        uint256 burnBefore = NATIVE_BURN.balance;
        vm.prank(OBSERVER);
        vm.expectRevert();
        market.cancel(job);
        assertPool(job, TIMEOUT_DEBIT, false);
        vm.recordLogs();
        vm.prank(client);
        market.cancel(job);
        assertTerminalPoolEvents(job, TIMEOUT_DEBIT, vm.getRecordedLogs());
        require(market.getJob(job).status == DispatMarketplace.Status.Cancelled, "empty cancellation did not close");
        assertClosedUncommitted(job);
        assertFinalized(job, burnBefore, TIMEOUT_DEBIT);
        require(
            escrow.credits(client) == 0 && escrow.credits(SPONSOR) == REWARD, "cancellation changed sponsor credits"
        );
        require(stake.free(SECOND_MINER) == PAIR_FIRST_LOCK, "provisional miner charged at cancellation");
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Missing, 0);
        withdrawRefund(SPONSOR, REWARD);
        assertNoReplay(job, FIRST_MINER, burnBefore + TIMEOUT_DEBIT);
        conservesVault();
    }

    function testNativeFullQuorumKeepsLocksAndHeldPoolAtThePartialBoundary() external {
        bytes32 job = openWithSponsor(PAIR, SHORTEST_LIFETIME, CLIENT_CONTRIBUTION);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        deposit(REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        admitAt(job, FIRST_MINER, FIRST_ACTIVATION_TICK, false);
        admitAt(job, SECOND_MINER, FIRST_ACTIVATION_TICK, false);
        warp(FIRST_COMMITMENT_TICK);
        commit(job, FIRST_MINER);
        warp(FIRST_ACTIVATION_TICK + EXECUTION_SPAN);
        market.timeoutAssignment(job, SECOND_MINER);
        admitAt(job, REPLACEMENT_MINER, REPLACEMENT_TICK, true);
        commit(job, REPLACEMENT_MINER);
        require(
            market.getBondedAdmission(job, FIRST_MINER).quorumAt == START_UTC + REPLACEMENT_TICK,
            "missing canonical quorum"
        );
        uint256 burnBefore = NATIVE_BURN.balance;
        warp(ADMISSION_CUTOFF_TICK);
        vm.expectRevert();
        market.expire(job);
        vm.expectRevert();
        market.timeoutAssignment(job, FIRST_MINER);
        vm.prank(client);
        vm.expectRevert();
        market.cancel(job);
        require(market.getJob(job).status == DispatMarketplace.Status.Open, "full quorum reached partial abort");
        require(market.isDisclosable(job), "partial close changed the disclosure gate");
        require(market.getBondedAdmission(job, FIRST_MINER).quorumAt == START_UTC + REPLACEMENT_TICK, "quorum changed");
        require(market.escrow().isFunded(job) && market.jury().reservations(job) > 0, "quorum lost funded collateral");
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_SECOND_LOCK);
        assertPool(job, TIMEOUT_DEBIT, false);
        require(NATIVE_BURN.balance == burnBefore && stake.totalCredits() == 0, "quorum allocated timeout pool early");
        conservesVault();
    }

    function admitAt(bytes32 job, address miner, uint64 tick, bool replacement) private {
        warp(tick);
        claim(job, miner, replacement);
        activate(job, miner, readiness(INITIAL_GENERATION, tick + 1, replacement));
    }

    function openWithSponsor(uint8 quorum, uint64 lifetime, uint256 clientContribution) private returns (bytes32 job) {
        MarketTypes.JobSpec memory jobSpec = spec(quorum, lifetime);
        vm.prank(client);
        job = market.openJob{value: clientContribution}(jobSpec);
        uint256 sponsorContribution = REWARD - clientContribution;
        vm.deal(SPONSOR, sponsorContribution);
        DispatEscrow escrow = market.escrow();
        vm.prank(SPONSOR);
        escrow.fund{value: sponsorContribution}(job);
        require(escrow.isFunded(job), "sponsor did not fully fund job");
    }

    function assertMixedCannotClose(bytes32 job, uint64 tick) private {
        warp(tick);
        vm.expectRevert();
        market.expire(job);
        vm.expectRevert();
        market.timeoutAssignment(job, FIRST_MINER);
        assertMixedStillOpen(job);
    }

    function assertBurnRefusalRollsBackMixedClose(bytes32 job, uint256 burnBefore, uint256 vaultBefore) private {
        bytes memory originalCode = NATIVE_BURN.code;
        closeVm.etch(NATIVE_BURN, type(NativeCloseRejectingBurn).runtimeCode);
        vm.prank(OBSERVER);
        vm.expectRevert(DispatStake.TransferFailed.selector);
        market.expire(job);
        assertMixedStillOpen(job);
        require(
            address(stake).balance == vaultBefore && NATIVE_BURN.balance == burnBefore, "refused burn changed balances"
        );
        require(
            stake.totalTimeoutHeld() == 2 * TIMEOUT_DEBIT && stake.totalCredits() == 0,
            "refused burn changed liabilities"
        );
        closeVm.etch(NATIVE_BURN, originalCode);
    }

    function assertMixedStillOpen(bytes32 job) private view {
        require(market.getJob(job).status == DispatMarketplace.Status.Open, "partial close moved job before settlement");
        require(market.escrow().isFunded(job) && market.jury().reservations(job) > 0, "early close released funding");
        require(market.locks(job, FIRST_MINER) == TRIO_FIRST_LOCK, "early close reduced committed lock");
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Reserved, TRIO_SECOND_LOCK);
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Reserved, TRIO_SECOND_LOCK);
        assertPool(job, TIMEOUT_DEBIT, false);
    }

    function assertExpired(bytes32 job, address committer) private view {
        DispatMarketplace.Job memory closedJob = market.getJob(job);
        require(
            closedJob.status == DispatMarketplace.Status.Expired && closedJob.result == bytes32(0),
            "invalid partial expiry"
        );
        if (committer == address(0)) {
            assertClosedUncommitted(job);
            return;
        }
        (address[] memory active, address[] memory commitments, bool closed) = market.getRound(job);
        require(
            closed && active.length == 0 && commitments.length == 1 && commitments[0] == committer,
            "wrong closed roster"
        );
        Verification.Assignment memory assignment = market.getAssignment(job, committer);
        require(assignment.phase == Verification.Phase.Released, "committer marked as a timeout");
        require(
            assignment.commitment == market.computeCommitment(job, committer, DIGEST, SALT), "canonical commitment lost"
        );
        require(market.locks(job, committer) == 0 && !market.silenced(job), "partial expiry followed a silence route");
        assertNoQuorumOrJuryReservation(job);
    }

    function assertClosedUncommitted(bytes32 job) private view {
        (address[] memory active, address[] memory commitments, bool closed) = market.getRound(job);
        require(closed && active.length == 0 && commitments.length == 0, "terminal path left an active roster");
        assertNoQuorumOrJuryReservation(job);
    }

    function assertNoQuorumOrJuryReservation(bytes32 job) private view {
        Admission.State memory state = market.getBondedAdmission(job, FIRST_MINER);
        require(state.quorumAt == 0 && state.revealCutoff == 0, "partial close invented a quorum");
        require(!market.isDisclosable(job) && market.jury().reservations(job) == 0, "partial close left jury exposure");
    }

    function assertPool(bytes32 job, uint256 principal, bool finalized) private view {
        (uint256 outstanding, bool isFinal) = stake.timeoutPools(job);
        require(outstanding == principal && isFinal == finalized, "wrong timeout principal or finality");
    }

    function assertFinalized(bytes32 job, uint256 burnBefore, uint256 debit) private view {
        assertPool(job, 0, true);
        require(NATIVE_BURN.balance == burnBefore + debit && stake.totalBurned() == debit, "wrong complete native burn");
        require(stake.totalCredits() == 0 && stake.totalPots() == 0, "settlement gave an unearned credit or pot");
        require(
            market.escrow().credits(TREASURY) == 0 && market.escrow().credits(OBSERVER) == 0,
            "timeout paid treasury or caller"
        );
    }

    function assertRefunds(bytes32 job, uint256 clientAmount, uint256 sponsorAmount) private {
        DispatEscrow escrow = market.escrow();
        (,, uint256 balance, DispatEscrow.State state) = escrow.pools(job);
        require(
            state == DispatEscrow.State.Cancelled && balance == clientAmount + sponsorAmount, "wrong refundable escrow"
        );
        require(
            escrow.contributions(job, client) == clientAmount && escrow.contributions(job, SPONSOR) == sponsorAmount,
            "refund changed sponsor shares"
        );
        vm.prank(SPONSOR);
        escrow.refund(job);
        vm.prank(client);
        escrow.refund(job);
        require(escrow.contributed(job) == 0, "refund left contributed principal");
        withdrawRefund(SPONSOR, sponsorAmount);
        withdrawRefund(client, clientAmount);
        vm.prank(SPONSOR);
        vm.expectRevert(DispatEscrow.NoCredit.selector);
        escrow.refund(job);
    }

    function withdrawRefund(address account, uint256 amount) private {
        DispatEscrow escrow = market.escrow();
        require(escrow.credits(account) == amount, "pull refund differs from deposit");
        uint256 beforeBalance = account.balance;
        vm.prank(account);
        escrow.withdraw(payable(account));
        require(account.balance == beforeBalance + amount && escrow.credits(account) == 0, "wrong withdrawn refund");
    }

    function assertNoReplay(bytes32 job, address miner, uint256 burnedBalance) private {
        vm.expectRevert();
        market.expire(job);
        vm.expectRevert();
        market.timeoutAssignment(job, miner);
        vm.prank(client);
        vm.expectRevert();
        market.cancel(job);
        assertPool(job, 0, true);
        require(NATIVE_BURN.balance == burnedBalance && stake.totalCredits() == 0, "replayed terminal settlement");
    }

    function assertTerminalPoolEvents(bytes32 job, uint256 expected, NativeAdmissionVm.Log[] memory logs) private view {
        bool frozen;
        bool finalized;
        for (uint256 i; i < logs.length; ++i) {
            NativeAdmissionVm.Log memory row = logs[i];
            if (row.emitter != address(market) || row.topics.length < 2 || row.topics[1] != job) continue;
            if (row.topics[0] == POOL_FROZEN_TOPIC) {
                require(!frozen && !finalized && abi.decode(row.data, (uint256)) == expected, "wrong frozen principal");
                frozen = true;
            }
            if (row.topics[0] == POOL_FINALIZED_TOPIC) {
                (uint256 principal, uint256 burn) = abi.decode(row.data, (uint256, uint256));
                require(frozen && !finalized && principal == expected && burn == expected, "wrong terminal allocation");
                finalized = true;
            }
        }
        require(frozen && finalized, "missing terminal accounting events");
    }
}
