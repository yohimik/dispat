// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

contract NativeBondedDisagreementTest is NativeBondedAdmissionFixture {
    uint8 private constant PAIR = 2;
    uint8 private constant TRIO = 3;
    uint64 private constant EARLY_QUORUM = 230;
    uint64 private constant EARLY_CUTOFF = EARLY_QUORUM + QUORUM_CONFIRMATION + TASK_DISCLOSURE;
    uint64 private constant FIRST_COMMITMENT = OPENING_LEAD + EXECUTION_SPAN - 1;
    uint64 private constant LAST_ORIGINAL = FIRST_COMMITMENT + ORIGINAL_LAG;
    uint64 private constant ORIGINAL_DEADLINE = LAST_ORIGINAL + EXECUTION_SPAN;
    uint64 private constant LAST_REPLACEMENT = ORIGINAL_DEADLINE + REPLACEMENT_INCLUSION;
    uint64 private constant LATE_QUORUM = LAST_REPLACEMENT + EXECUTION_SPAN - 1;
    uint256 private constant ORDINARY_FEE = 0.1 ether;
    uint256 private constant PRECOMMIT_CHARGE = 0.05 ether;
    address private constant OBSERVER = address(0x106);
    bytes32 private constant OTHER_DIGEST = keccak256("conflicting result");

    function testNativeDisagreementPairEscalatesAsSoonAsBothReveal() external {
        bytes32 job = open(PAIR, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        admit(job, FIRST_MINER, OPENING_LEAD, false);
        admit(job, SECOND_MINER, OPENING_LEAD, false);
        warp(EARLY_QUORUM);
        commit(job, FIRST_MINER);
        commitSecond(job, OTHER_DIGEST);
        revealAs(job, FIRST_MINER, DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        market.escalate(job);
        assertOpen(job);

        revealAs(job, SECOND_MINER, OTHER_DIGEST);
        require(market.isDisclosable(job), "all reveals happened after the cutoff");
        uint256 juryReserve = market.jury().reservations(job);
        uint256 beforeBurn = NATIVE_BURN.balance;
        escalateAsObserver(job);
        assertDisputed(job, PAIR, EARLY_QUORUM, juryReserve);
        assertRevealedLocked(job, FIRST_MINER, DIGEST, PAIR_FIRST_LOCK);
        assertRevealedLocked(job, SECOND_MINER, OTHER_DIGEST, PAIR_SECOND_LOCK);
        assertUnpaid(job, beforeBurn, 0, 0);
    }

    function testNativeDisagreementWithSilentThirdEscalatesAtTheExactRevealCutoff() external {
        bytes32 job = openEarlyTrio(false);
        uint256 juryReserve = market.jury().reservations(job);
        uint256 beforeBurn = NATIVE_BURN.balance;
        require(market.getBondedAdmission(job, THIRD_MINER).revealCutoff == START_UTC + EARLY_CUTOFF, "wrong cutoff");
        warp(EARLY_CUTOFF - 1);
        require(market.isDisclosable(job), "last reveal tick missing");
        vm.expectRevert(Market.NotReady.selector);
        market.escalate(job);
        vm.expectRevert(Market.NotReady.selector);
        market.timeoutAssignment(job, THIRD_MINER);
        assertOpen(job);
        assertCommittedSilent(job, THIRD_MINER);
        assertUnpaid(job, beforeBurn, 0, 0);

        warp(EARLY_CUTOFF);
        require(!market.isDisclosable(job), "third can reveal at the cutoff");
        vm.prank(THIRD_MINER);
        vm.expectRevert(Market.NotReady.selector);
        market.reveal(job, DIGEST, SALT);
        escalateAsObserver(job);
        assertDisputed(job, TRIO, EARLY_QUORUM, juryReserve);
        assertRevealedLocked(job, FIRST_MINER, DIGEST, TRIO_FIRST_LOCK);
        assertRevealedLocked(job, SECOND_MINER, OTHER_DIGEST, TRIO_SECOND_LOCK);
        assertRetiredSilent(job, THIRD_MINER, TRIO_FIRST_LOCK - ORDINARY_FEE);
        assertUnpaid(job, beforeBurn, ORDINARY_FEE, 0);
    }

    function testNativeDisagreementAfterIndividualTimeoutKeepsTheOtherAttemptsLock() external {
        bytes32 job = open(TRIO, SHORTEST_LIFETIME);
        bytes32 other = open(PAIR, LONG_LIFETIME);
        deposit(THIRD_MINER, PAIR_FIRST_LOCK);
        admit(other, THIRD_MINER, OPENING_LEAD, false);
        prepareEarlyTrio(job, OTHER_DIGEST);
        commit(other, THIRD_MINER);
        uint256 juryReserve = market.jury().reservations(job);
        uint256 otherReserve = market.jury().reservations(other);
        uint256 beforeBurn = NATIVE_BURN.balance;
        warp(EARLY_CUTOFF);
        vm.prank(OBSERVER);
        market.timeoutAssignment(job, THIRD_MINER);
        assertOpen(job);
        assertRetiredSilent(job, THIRD_MINER, TRIO_FIRST_LOCK - ORDINARY_FEE);
        require(stake.locked(THIRD_MINER) == PAIR_FIRST_LOCK, "timeout touched the other wallet lock");
        assertUnpaid(job, beforeBurn, ORDINARY_FEE, 0);

        escalateAsObserver(job);
        assertDisputed(job, TRIO, EARLY_QUORUM, juryReserve);
        assertRevealedLocked(job, FIRST_MINER, DIGEST, TRIO_FIRST_LOCK);
        assertRevealedLocked(job, SECOND_MINER, OTHER_DIGEST, TRIO_SECOND_LOCK);
        assertRetiredSilent(job, THIRD_MINER, TRIO_FIRST_LOCK - ORDINARY_FEE);
        require(stake.locked(THIRD_MINER) == PAIR_FIRST_LOCK, "escalation touched the other wallet lock");
        assertOpen(other);
        require(market.locks(other, THIRD_MINER) == PAIR_FIRST_LOCK, "wrong other attempt market lock");
        position(other, THIRD_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        require(market.jury().reservations(other) == otherReserve, "changed other jury reservation");
        assertUnpaid(job, beforeBurn, ORDINARY_FEE, 0);
    }

    function testNativeDisagreementExpiryOpensJuryAndPreservesFrozenPrecommitPool() external {
        bytes32 job = open(TRIO, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, TRIO_FIRST_LOCK);
        deposit(SECOND_MINER, TRIO_SECOND_LOCK);
        deposit(THIRD_MINER, TRIO_SECOND_LOCK);
        deposit(REPLACEMENT_MINER, TRIO_THIRD_LOCK);
        admit(job, FIRST_MINER, OPENING_LEAD, false);
        warp(FIRST_COMMITMENT);
        commit(job, FIRST_MINER);
        admit(job, SECOND_MINER, LAST_ORIGINAL, false);
        admit(job, THIRD_MINER, LAST_ORIGINAL, false);
        warp(LAST_ORIGINAL + 1);
        commitSecond(job, OTHER_DIGEST);
        warp(ORIGINAL_DEADLINE);
        market.timeoutAssignment(job, THIRD_MINER);
        admit(job, REPLACEMENT_MINER, LAST_REPLACEMENT, true);
        warp(LATE_QUORUM);
        commit(job, REPLACEMENT_MINER);
        revealAs(job, SECOND_MINER, OTHER_DIGEST);
        revealAs(job, FIRST_MINER, DIGEST);
        uint256 juryReserve = market.jury().reservations(job);
        uint256 beforeBurn = NATIVE_BURN.balance;
        assertUnpaid(job, beforeBurn, 0, PRECOMMIT_CHARGE);

        warp(SHORTEST_LIFETIME - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.expire(job);
        assertCommittedSilent(job, REPLACEMENT_MINER);
        warp(SHORTEST_LIFETIME);
        vm.prank(OBSERVER);
        market.expire(job);
        assertDisputed(job, TRIO, LATE_QUORUM, juryReserve);
        assertRevealedLocked(job, FIRST_MINER, DIGEST, TRIO_FIRST_LOCK);
        assertRevealedLocked(job, SECOND_MINER, OTHER_DIGEST, TRIO_SECOND_LOCK);
        assertRetiredSilent(job, REPLACEMENT_MINER, TRIO_THIRD_LOCK - ORDINARY_FEE);
        require(stake.free(THIRD_MINER) == TRIO_SECOND_LOCK - PRECOMMIT_CHARGE, "prior miss was debited twice");
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        assertUnpaid(job, beforeBurn, ORDINARY_FEE, PRECOMMIT_CHARGE);
    }

    function testNativeConsistentPartialRevealsStillOpenTheSilenceHold() external {
        bytes32 job = openEarlyTrio(true);
        uint256 beforeBurn = NATIVE_BURN.balance;
        warp(EARLY_CUTOFF);
        escalateAsObserver(job);
        require(market.getJob(job).status == Market.Status.Silenced && market.silenced(job), "wrong hold state");
        require(market.getJob(job).result == DIGEST, "hold lost the revealed result");
        require(market.jury().getCase(job).phase == DispatJury.Phase.None, "silence opened a disagreement jury");
        require(!market.escrow().isFunded(job), "silence did not release sponsor funding");
        require(stake.pots(job) == 1.675 ether + 2 wei, "silence compensation was not held");
        require(NATIVE_BURN.balance == beforeBurn && stake.totalCredits() == 0, "silence spent the hold");
        conservesVault();
    }

    function openEarlyTrio(bool consistent) private returns (bytes32 job) {
        job = open(TRIO, SHORTEST_LIFETIME);
        prepareEarlyTrio(job, consistent ? DIGEST : OTHER_DIGEST);
    }

    function prepareEarlyTrio(bytes32 job, bytes32 secondDigest) private {
        deposit(FIRST_MINER, TRIO_FIRST_LOCK);
        deposit(SECOND_MINER, TRIO_FIRST_LOCK);
        deposit(THIRD_MINER, TRIO_FIRST_LOCK);
        admit(job, FIRST_MINER, OPENING_LEAD, false);
        admit(job, SECOND_MINER, OPENING_LEAD, false);
        admit(job, THIRD_MINER, OPENING_LEAD, false);
        warp(EARLY_QUORUM);
        commit(job, FIRST_MINER);
        commitSecond(job, secondDigest);
        commit(job, THIRD_MINER);
        revealAs(job, FIRST_MINER, DIGEST);
        revealAs(job, SECOND_MINER, secondDigest);
    }

    function admit(bytes32 job, address miner, uint64 tick, bool replacement) private {
        warp(tick);
        claim(job, miner, replacement);
        activate(job, miner, readiness(INITIAL_GENERATION, tick + 1, replacement));
    }

    function commitSecond(bytes32 job, bytes32 digest) private {
        bytes32 commitment = market.computeCommitment(job, SECOND_MINER, digest, SALT);
        vm.prank(SECOND_MINER);
        market.commitResult(job, commitment);
    }

    function revealAs(bytes32 job, address miner, bytes32 digest) private {
        vm.prank(miner);
        market.reveal(job, digest, SALT);
    }

    function escalateAsObserver(bytes32 job) private {
        vm.prank(OBSERVER);
        market.escalate(job);
    }

    function assertOpen(bytes32 job) private view {
        require(market.getJob(job).status == Market.Status.Open && !market.silenced(job), "round is not open");
        require(market.escrow().isFunded(job), "open job lost escrow funding");
        require(market.jury().getCase(job).phase == DispatJury.Phase.None, "jury opened before escalation");
    }

    function assertDisputed(bytes32 job, uint8 committedCount, uint64 quorumTick, uint256 juryReserve) private {
        Market.Job memory current = market.getJob(job);
        require(current.status == Market.Status.Disputed && current.result == bytes32(0), "expected neutral dispute");
        require(!market.silenced(job) && market.disclosedAt(job) == 0 && market.settledAt(job) == 0, "opened paid hold");
        require(!market.isAcceptable(job, DIGEST) && !market.isAcceptable(job, OTHER_DIGEST), "dispute was acceptable");
        require(market.escrow().isFunded(job), "dispute released sponsor escrow");
        require(juryReserve != 0 && market.jury().reservations(job) == juryReserve, "jury collateral changed");
        DispatJury.Case memory c = market.jury().getCase(job);
        require(c.phase == DispatJury.Phase.Seeding && c.round == 0 && c.paid == bytes32(0), "wrong jury case");
        require(c.fee == ORDINARY_FEE && c.createdBlock == market.createdBlock(job), "wrong jury case terms");
        require(market.challengers(job) == address(0), "disagreement acquired a challenger");
        (address[] memory active, address[] memory committed, bool closed) = market.getRound(job);
        require(closed && active.length == PAIR && committed.length == committedCount, "wrong dispute roster");
        require(active[0] == FIRST_MINER && active[1] == SECOND_MINER, "wrong retained revealers");
        require(committed[0] == FIRST_MINER && committed[1] == SECOND_MINER, "commitment order changed");
        require(market.getBondedAdmission(job, FIRST_MINER).quorumAt == START_UTC + quorumTick, "quorum time changed");

        vm.expectRevert(Market.NotReady.selector);
        market.escalate(job);
        vm.expectRevert(Market.NotReady.selector);
        market.expire(job);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge(job);
    }

    function assertRevealedLocked(bytes32 job, address miner, bytes32 digest, uint256 amount) private view {
        Verification.Assignment memory row = market.getAssignment(job, miner);
        require(row.phase == Verification.Phase.Revealed && row.digest == digest, "reveal changed");
        require(market.locks(job, miner) == amount && stake.locked(miner) == amount, "wrong revealer lock");
        position(job, miner, DispatStake.ExecutionPositionState.Committed, amount);
    }

    function assertCommittedSilent(bytes32 job, address miner) private view {
        require(market.getAssignment(job, miner).phase == Verification.Phase.Committed, "retired before eligible");
        require(market.locks(job, miner) == TRIO_THIRD_LOCK, "wrong silent lock");
        position(job, miner, DispatStake.ExecutionPositionState.Committed, TRIO_THIRD_LOCK);
    }

    function assertRetiredSilent(bytes32 job, address miner, uint256 remainingFree) private view {
        Verification.Assignment memory row = market.getAssignment(job, miner);
        require(row.phase == Verification.Phase.TimedOut && row.deadline != 0, "wrong ordinary timeout marker");
        require(row.digest == bytes32(0) && row.commitment != bytes32(0), "silent commitment history changed");
        require(market.locks(job, miner) == 0 && stake.free(miner) == remainingFree, "wrong ordinary silence debit");
        position(job, miner, DispatStake.ExecutionPositionState.Retired, 0);
    }

    function assertUnpaid(bytes32 job, uint256 beforeBurn, uint256 ordinaryBurn, uint256 timeoutPrincipal)
        private
        view
    {
        require(stake.totalBurned() == ordinaryBurn && NATIVE_BURN.balance == beforeBurn + ordinaryBurn, "wrong burn");
        require(stake.totalCredits() == 0 && stake.pots(job) == 0, "disagreement moved ordinary funds");
        require(market.escrow().totalCredits() == 0, "disagreement paid or refunded escrow");
        (uint256 outstanding, bool finalized) = stake.timeoutPools(job);
        require(!finalized && outstanding == timeoutPrincipal, "disagreement allocated the timeout pool");
        require(stake.totalTimeoutHeld() == timeoutPrincipal, "timeout principal left the vault");
        conservesVault();
    }
}
