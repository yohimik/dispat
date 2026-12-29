// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {NativeAdmissionVm, NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

interface NativeHeldVm {
    function etch(address account, bytes calldata code) external;
}

contract NativeHeldRejectsPrecommitBurn {
    receive() external payable {
        if (msg.value == 0.05 ether) revert("precommit burn refused");
    }
}

contract NativeBondedHeldTest is NativeBondedAdmissionFixture {
    NativeHeldVm private constant heldVm = NativeHeldVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint8 private constant PAIR = 2;
    uint8 private constant TRIO = 3;
    uint64 private constant QUORUM_TICK = 230;
    uint64 private constant REVEAL_CUTOFF = QUORUM_TICK + QUORUM_CONFIRMATION + TASK_DISCLOSURE;
    uint64 private constant EXPIRY_HOLD_ANCHOR = SHORTEST_LIFETIME - ACCEPTANCE;
    uint64 private constant CHALLENGE_WINDOW = 1 hours;
    uint64 private constant FIRST_COMMITMENT = OPENING_LEAD + EXECUTION_SPAN - 1;
    uint64 private constant LAST_ORIGINAL = FIRST_COMMITMENT + ORIGINAL_LAG;
    uint64 private constant ORIGINAL_DEADLINE = LAST_ORIGINAL + EXECUTION_SPAN;
    uint64 private constant LAST_REPLACEMENT = ORIGINAL_DEADLINE + REPLACEMENT_INCLUSION;
    uint64 private constant LATE_QUORUM = LAST_REPLACEMENT + EXECUTION_SPAN - 1;
    uint256 private constant ORDINARY_FEE = 0.1 ether;
    uint256 private constant PRECOMMIT_CHARGE = 0.05 ether;
    uint256 private constant QUORUM_BOND = 5 * ORDINARY_FEE;
    uint256 private constant PAIR_FIRST_PAY = 0.715 ether;
    uint256 private constant PAIR_FIRST_COMMISSION = 0.385 ether;
    uint256 private constant PAIR_SILENT_DEBIT = 1.415 ether + 2 wei;
    uint256 private constant ROUNDING_REWARD = REWARD + 5 wei;
    uint256 private constant ROUNDING_SECOND_PAY = 0.455 ether + 1 wei;
    uint256 private constant ROUNDING_COMMISSION = 0.245 ether;
    uint256 private constant ROUNDING_FIRST_DEBIT = 1.48 ether + 4 wei;
    uint256 private constant ROUNDING_THIRD_DEBIT = 1.675 ether + 6 wei;
    uint256 private constant ROUNDING_FIRST_LOCK = TRIO_FIRST_LOCK + 5 wei;
    uint256 private constant ROUNDING_SECOND_LOCK = TRIO_SECOND_LOCK + 5 wei;
    uint256 private constant ROUNDING_THIRD_LOCK = TRIO_THIRD_LOCK + 4 wei;
    uint256 private constant CLIENT_CONTRIBUTION = 0.75 ether;
    uint256 private constant SPONSOR_CONTRIBUTION = REWARD - CLIENT_CONTRIBUTION;
    address private constant OBSERVER = address(0x106);
    address private constant SPONSOR = address(0x5150);
    bytes32 private constant OTHER_DIGEST = keccak256("different result");
    bytes32 private constant POOL_ALLOCATION = keccak256("ExecutionTimeoutAllocated(bytes32,uint256,uint256)");

    function testNativeHeldUsesExactRevealCutoffRankAndRoundedUpSilentDebits() external {
        bytes32 job = openRoundedTrio();
        uint256 beforeBurn = NATIVE_BURN.balance;
        uint256 juryReserve = market.jury().reservations(job);
        uint64 cutoff = market.getBondedAdmission(job, FIRST_MINER).revealCutoff;
        require(cutoff == START_UTC + REVEAL_CUTOFF && REVEAL_CUTOFF < EXPIRY_HOLD_ANCHOR, "bad cutoff fixture");
        warp(REVEAL_CUTOFF - 1);
        revealAs(job, SECOND_MINER, DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        market.timeoutAssignment(job, FIRST_MINER);
        assertOpen(job, SECOND_MINER, 3);
        require(market.locks(job, FIRST_MINER) == ROUNDING_FIRST_LOCK, "early call moved the first lock");
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Committed, ROUNDING_THIRD_LOCK);

        warp(REVEAL_CUTOFF);
        vm.prank(THIRD_MINER);
        vm.expectRevert(Market.NotReady.selector);
        market.reveal(job, DIGEST, SALT);
        vm.prank(OBSERVER);
        market.timeoutAssignment(job, OBSERVER);
        assertHeld(job, REVEAL_CUTOFF, ROUNDING_FIRST_DEBIT + ROUNDING_THIRD_DEBIT, juryReserve);
        assertSilent(job, FIRST_MINER, ROUNDING_FIRST_LOCK - ROUNDING_FIRST_DEBIT);
        assertSilent(job, THIRD_MINER, ROUNDING_FIRST_LOCK - ROUNDING_THIRD_DEBIT);
        assertRevealedLocked(job, SECOND_MINER, ROUNDING_SECOND_LOCK);
        assertPool(job, 0, false);
        require(stake.totalCredits() == 0 && stake.totalBurned() == 0, "hold spent compensation");
        require(market.escrow().credits(TREASURY) == 0, "hold paid commission");

        uint64 finish = REVEAL_CUTOFF + CHALLENGE_WINDOW;
        warp(finish - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        warp(finish);
        vm.deal(THIRD_MINER, QUORUM_BOND);
        vm.prank(THIRD_MINER);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge{value: QUORUM_BOND}(job);
        vm.prank(OBSERVER);
        market.finalize(job);
        assertFinished(job, SECOND_MINER, ROUNDING_FIRST_LOCK, ROUNDING_SECOND_PAY, ROUNDING_COMMISSION);
        require(stake.credits(FIRST_MINER) == 0 && stake.credits(THIRD_MINER) == 0, "paid a silent rank");
        require(NATIVE_BURN.balance == beforeBurn + 2.455 ether + 9 wei, "missing split rounding residue");
        assertNoReplay(job, 2.455 ether + 9 wei, ROUNDING_SECOND_PAY, ROUNDING_COMMISSION);
    }

    function testNativeHeldLateExpiryPaysTwoDisclosersAndAllowsSponsorRefunds() external {
        bytes32 job = openSponsored(TRIO);
        deposit(FIRST_MINER, TRIO_FIRST_LOCK);
        deposit(SECOND_MINER, TRIO_FIRST_LOCK);
        deposit(THIRD_MINER, TRIO_FIRST_LOCK);
        commitTrio(job, DIGEST);
        uint256 juryReserve = market.jury().reservations(job);
        uint256 beforeBurn = NATIVE_BURN.balance;
        revealAs(job, SECOND_MINER, DIGEST);
        revealAs(job, FIRST_MINER, DIGEST);
        warp(SHORTEST_LIFETIME - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.expire(job);
        assertOpen(job, FIRST_MINER, TRIO);

        warp(SHORTEST_LIFETIME + TASK_TIMEOUT);
        vm.expectRevert(Market.InvalidJob.selector);
        market.timeoutAssignment(job, THIRD_MINER);
        vm.prank(OBSERVER);
        market.expire(job);
        assertHeld(job, EXPIRY_HOLD_ANCHOR, 1.675 ether + 2 wei, juryReserve);
        assertSilent(job, THIRD_MINER, TRIO_FIRST_LOCK - (1.675 ether + 2 wei));
        assertRevealedLocked(job, FIRST_MINER, TRIO_FIRST_LOCK);
        assertRevealedLocked(job, SECOND_MINER, TRIO_SECOND_LOCK);
        refundSponsors(job);
        uint64 finish = EXPIRY_HOLD_ANCHOR + CHALLENGE_WINDOW;
        warp(finish - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        warp(finish);
        vm.prank(OBSERVER);
        market.finalize(job);
        assertFinished(job, FIRST_MINER, TRIO_FIRST_LOCK, 0.52 ether, 0.525 ether);
        assertFinished(job, SECOND_MINER, TRIO_FIRST_LOCK, 0.455 ether, 0.525 ether);
        require(NATIVE_BURN.balance == beforeBurn + 0.175 ether + 2 wei, "bad ordinary fee burn");
        assertNoReplay(job, 0.175 ether + 2 wei, 0.975 ether, 0.525 ether);
    }

    function testNativeHeldReplacementKeepsPriorPoolSeparateAndRetriesFailedFinalization() external {
        bytes32 job = openSponsored(PAIR);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_SECOND_LOCK);
        deposit(REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        admitAt(job, FIRST_MINER, OPENING_LEAD, false);
        warp(FIRST_COMMITMENT);
        commit(job, FIRST_MINER);
        admitAt(job, SECOND_MINER, LAST_ORIGINAL, false);
        warp(ORIGINAL_DEADLINE);
        market.timeoutAssignment(job, SECOND_MINER);
        assertPool(job, PRECOMMIT_CHARGE, false);
        admitAt(job, REPLACEMENT_MINER, LAST_REPLACEMENT, true);
        warp(LATE_QUORUM);
        commit(job, REPLACEMENT_MINER);
        require(LATE_QUORUM + QUORUM_CONFIRMATION + TASK_DISCLOSURE == EXPIRY_HOLD_ANCHOR, "bad latest quorum");
        warp(EXPIRY_HOLD_ANCHOR - 1);
        revealAs(job, FIRST_MINER, DIGEST);

        uint256 beforeBurn = NATIVE_BURN.balance;
        uint256 juryReserve = market.jury().reservations(job);
        warp(EXPIRY_HOLD_ANCHOR);
        vm.prank(OBSERVER);
        market.timeoutAssignment(job, REPLACEMENT_MINER);
        assertHeldWithReplacement(job, juryReserve);
        vm.deal(SECOND_MINER, QUORUM_BOND);
        vm.prank(SECOND_MINER);
        vm.expectRevert(Market.Unauthorized.selector);
        market.challenge{value: QUORUM_BOND}(job);
        refundSponsors(job);

        uint64 finish = EXPIRY_HOLD_ANCHOR + CHALLENGE_WINDOW;
        warp(finish - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        warp(finish);
        uint256 vaultBefore = address(stake).balance;
        bytes memory originalBurnCode = NATIVE_BURN.code;
        heldVm.etch(NATIVE_BURN, type(NativeHeldRejectsPrecommitBurn).runtimeCode);
        vm.expectRevert(DispatStake.TransferFailed.selector);
        market.finalize(job);
        heldVm.etch(NATIVE_BURN, originalBurnCode);
        assertHeldWithReplacement(job, juryReserve);
        require(address(stake).balance == vaultBefore && NATIVE_BURN.balance == beforeBurn, "failed close spent funds");
        require(stake.totalCredits() == 0 && market.escrow().totalCredits() == 0, "failed close paid credits");

        vm.recordLogs();
        vm.prank(OBSERVER);
        market.finalize(job);
        assertPrecommitAllocation(job, vm.getRecordedLogs());
        assertFinished(job, FIRST_MINER, PAIR_FIRST_LOCK, PAIR_FIRST_PAY, PAIR_FIRST_COMMISSION);
        assertSilent(job, REPLACEMENT_MINER, PAIR_SECOND_LOCK - PAIR_SILENT_DEBIT);
        assertPrecommitMiss(job);
        uint256 expectedBurn = 0.315 ether + 2 wei + PRECOMMIT_CHARGE;
        require(NATIVE_BURN.balance == beforeBurn + expectedBurn, "wrong distinct burns");
        assertNoReplay(job, expectedBurn, PAIR_FIRST_PAY, PAIR_FIRST_COMMISSION);
    }

    function testNativeHeldOnlyTheChargedMinerCanChallengeFromTheRoster() external {
        bytes32 job = open(PAIR, SHORTEST_LIFETIME);
        readyEarlyPair(job);
        revealAs(job, FIRST_MINER, DIGEST);
        warp(REVEAL_CUTOFF);
        vm.prank(OBSERVER);
        market.timeoutAssignment(job, address(0));
        assertSilent(job, SECOND_MINER, PAIR_FIRST_LOCK - PAIR_SILENT_DEBIT);
        require(market.getAssignment(job, SECOND_MINER).deadline == 0, "missing charged silence marker");

        vm.deal(FIRST_MINER, QUORUM_BOND);
        vm.prank(FIRST_MINER);
        vm.expectRevert(Market.Unauthorized.selector);
        market.challenge{value: QUORUM_BOND}(job);
        vm.deal(OBSERVER, QUORUM_BOND);
        vm.prank(OBSERVER);
        vm.expectRevert(Market.Unfunded.selector);
        market.challenge{value: QUORUM_BOND - 1}(job);
        warp(REVEAL_CUTOFF + CHALLENGE_WINDOW - 1);
        vm.deal(SECOND_MINER, QUORUM_BOND);
        vm.prank(SECOND_MINER);
        market.challenge{value: QUORUM_BOND}(job);
        require(market.getJob(job).status == Market.Status.Disputed, "charged silent miner could not challenge");
        require(market.challengers(job) == SECOND_MINER, "wrong claimant");
        require(market.jury().getCase(job).phase == DispatJury.Phase.Seeding, "challenge did not open a jury");
        require(stake.pots(job) == PAIR_SILENT_DEBIT + QUORUM_BOND, "challenge consumed compensation");
        assertRevealedLocked(job, FIRST_MINER, PAIR_FIRST_LOCK);
        assertPool(job, 0, false);
        warp(REVEAL_CUTOFF + CHALLENGE_WINDOW);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        require(stake.totalCredits() == 0 && stake.totalBurned() == 0, "pending jury settled funds");
        conservesVault();
    }

    function testNativeHeldDisagreeingRevealsCannotOpenTheCompensationHold() external {
        bytes32 job = open(TRIO, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, TRIO_FIRST_LOCK);
        deposit(SECOND_MINER, TRIO_FIRST_LOCK);
        deposit(THIRD_MINER, TRIO_FIRST_LOCK);
        commitTrio(job, OTHER_DIGEST);
        revealAs(job, FIRST_MINER, DIGEST);
        revealAs(job, SECOND_MINER, OTHER_DIGEST);
        uint256 beforeBurn = NATIVE_BURN.balance;
        uint256 juryReserve = market.jury().reservations(job);
        DispatEscrow escrow = market.escrow();
        warp(REVEAL_CUTOFF - 1);
        require(stake.totalCredits() == 0 && escrow.totalCredits() == 0, "paid before the reveal cutoff");
        require(address(escrow).balance == escrow.totalEscrowed(), "escrow imbalance before the reveal cutoff");
        conservesVault();
        vm.expectRevert(Market.NotReady.selector);
        market.escalate(job);
        require(stake.totalCredits() == 0 && escrow.totalCredits() == 0, "early escalation paid funds");
        require(address(escrow).balance == escrow.totalEscrowed(), "escrow imbalance after refused escalation");
        conservesVault();
        assertOpen(job, FIRST_MINER, TRIO);
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Committed, TRIO_THIRD_LOCK);
        warp(REVEAL_CUTOFF);
        require(!market.isAcceptable(job, DIGEST), "disagreement counts as matching");
        require(!market.isAcceptable(job, OTHER_DIGEST), "second digest counts as matching");
        vm.expectRevert(Market.NotReady.selector);
        market.accept(job, DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        market.accept(job, OTHER_DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        market.expire(job);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        require(stake.totalCredits() == 0 && escrow.totalCredits() == 0 && stake.pots(job) == 0, "paid before timeout");
        require(stake.totalBurned() == 0 && NATIVE_BURN.balance == beforeBurn, "burned before timeout");
        require(escrow.isFunded(job) && escrow.contributions(job, client) == REWARD, "sponsor funding changed");
        require(address(escrow).balance == escrow.totalEscrowed(), "escrow imbalance before timeout");
        conservesVault();

        vm.prank(OBSERVER);
        market.timeoutAssignment(job, THIRD_MINER);
        require(market.getJob(job).status == Market.Status.Open && !market.silenced(job), "timeout opened a hold");
        require(market.jury().getCase(job).phase == DispatJury.Phase.None, "timeout opened a jury");
        require(
            stake.totalBurned() == ORDINARY_FEE && NATIVE_BURN.balance == beforeBurn + ORDINARY_FEE,
            "wrong silence debit"
        );
        require(stake.free(THIRD_MINER) == TRIO_FIRST_LOCK - ORDINARY_FEE, "wrong silent lock remainder");
        require(market.locks(job, THIRD_MINER) == 0 && stake.locked(THIRD_MINER) == 0, "silent lock retained");
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        Verification.Assignment memory silent = market.getAssignment(job, THIRD_MINER);
        require(silent.phase == Verification.Phase.TimedOut && silent.deadline != 0, "wrong ordinary timeout marker");
        assertPool(job, 0, false);
        vm.expectRevert(Market.NotReady.selector);
        market.accept(job, DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        market.accept(job, OTHER_DIGEST);
        require(stake.totalCredits() == 0 && escrow.totalCredits() == 0 && stake.pots(job) == 0, "timeout paid funds");
        require(escrow.isFunded(job) && escrow.contributions(job, client) == REWARD, "timeout released sponsor funding");
        require(address(escrow).balance == escrow.totalEscrowed(), "escrow imbalance after timeout");
        conservesVault();

        vm.prank(OBSERVER);
        market.escalate(job);
        require(
            stake.totalCredits() == 0 && escrow.totalCredits() == 0 && stake.pots(job) == 0, "escalation paid funds"
        );
        require(
            stake.totalBurned() == ORDINARY_FEE && NATIVE_BURN.balance == beforeBurn + ORDINARY_FEE,
            "escalation burned funds"
        );
        require(address(escrow).balance == escrow.totalEscrowed(), "escrow imbalance after escalation");
        conservesVault();
        require(market.getJob(job).status == Market.Status.Disputed, "disagreement did not open a jury");
        require(market.getJob(job).result == bytes32(0) && !market.silenced(job), "disagreement opened a hold");
        require(market.disclosedAt(job) == 0 && market.challengers(job) == address(0), "dispute acquired a challenger");
        DispatJury.Case memory c = market.jury().getCase(job);
        require(c.phase == DispatJury.Phase.Seeding && c.paid == bytes32(0), "wrong neutral jury case");
        require(c.fee == ORDINARY_FEE && c.createdBlock == market.createdBlock(job), "wrong jury terms");
        require(juryReserve != 0 && market.jury().reservations(job) == juryReserve, "jury reservation changed");
        require(market.escrow().isFunded(job), "disagreement released sponsor funds");
        (address[] memory active, address[] memory committed, bool closed) = market.getRound(job);
        require(closed && active.length == PAIR && committed.length == TRIO, "wrong disagreement roster");
        require(active[0] == FIRST_MINER && active[1] == SECOND_MINER, "wrong remaining revealers");
        assertRevealedLocked(job, FIRST_MINER, TRIO_FIRST_LOCK);
        Verification.Assignment memory other = market.getAssignment(job, SECOND_MINER);
        require(other.phase == Verification.Phase.Revealed && other.digest == OTHER_DIGEST, "dissenting reveal changed");
        require(
            market.locks(job, SECOND_MINER) == TRIO_SECOND_LOCK && stake.locked(SECOND_MINER) == TRIO_SECOND_LOCK,
            "wrong dissenting lock"
        );
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Committed, TRIO_SECOND_LOCK);
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        assertPool(job, 0, false);

        vm.expectRevert(Market.InvalidJob.selector);
        market.accept(job, DIGEST);
        vm.expectRevert(Market.InvalidJob.selector);
        market.accept(job, OTHER_DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        market.escalate(job);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        warp(SHORTEST_LIFETIME);
        vm.expectRevert(Market.NotReady.selector);
        market.expire(job);
        require(
            stake.totalBurned() == ORDINARY_FEE && NATIVE_BURN.balance == beforeBurn + ORDINARY_FEE,
            "duplicate silence burn"
        );
        require(
            stake.pots(job) == 0 && stake.totalCredits() == 0 && escrow.totalCredits() == 0, "disagreement paid funds"
        );
        require(escrow.isFunded(job) && escrow.contributions(job, client) == REWARD, "ordinary route released funding");
        require(address(escrow).balance == escrow.totalEscrowed(), "escrow imbalance after settlement refusals");
        conservesVault();
    }

    function openRoundedTrio() private returns (bytes32 job) {
        MarketTypes.JobSpec memory jobSpec = spec(TRIO, SHORTEST_LIFETIME);
        jobSpec.reward = ROUNDING_REWARD;
        vm.prank(client);
        job = market.openJob{value: ROUNDING_REWARD}(jobSpec);
        deposit(FIRST_MINER, ROUNDING_FIRST_LOCK);
        deposit(SECOND_MINER, ROUNDING_FIRST_LOCK);
        deposit(THIRD_MINER, ROUNDING_FIRST_LOCK);
        commitTrio(job, DIGEST);
    }

    function commitTrio(bytes32 job, bytes32 secondDigest) private {
        admitAt(job, FIRST_MINER, OPENING_LEAD, false);
        admitAt(job, SECOND_MINER, OPENING_LEAD, false);
        admitAt(job, THIRD_MINER, OPENING_LEAD, false);
        warp(QUORUM_TICK);
        commit(job, FIRST_MINER);
        bytes32 secondCommitment = market.computeCommitment(job, SECOND_MINER, secondDigest, SALT);
        vm.prank(SECOND_MINER);
        market.commitResult(job, secondCommitment);
        commit(job, THIRD_MINER);
    }

    function openSponsored(uint8 seats) private returns (bytes32 job) {
        MarketTypes.JobSpec memory jobSpec = spec(seats, SHORTEST_LIFETIME);
        vm.prank(client);
        job = market.openJob{value: CLIENT_CONTRIBUTION}(jobSpec);
        DispatEscrow escrow = market.escrow();
        vm.deal(SPONSOR, SPONSOR_CONTRIBUTION);
        vm.prank(SPONSOR);
        escrow.fund{value: SPONSOR_CONTRIBUTION}(job);
    }

    function readyEarlyPair(bytes32 job) private {
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        admitAt(job, FIRST_MINER, OPENING_LEAD, false);
        admitAt(job, SECOND_MINER, OPENING_LEAD, false);
        warp(QUORUM_TICK);
        commit(job, FIRST_MINER);
        commit(job, SECOND_MINER);
    }

    function admitAt(bytes32 job, address miner, uint64 tick, bool replacement) private {
        warp(tick);
        claim(job, miner, replacement);
        activate(job, miner, readiness(INITIAL_GENERATION, tick + 1, replacement));
    }

    function revealAs(bytes32 job, address miner, bytes32 digest) private {
        vm.prank(miner);
        market.reveal(job, digest, SALT);
    }

    function assertOpen(bytes32 job, address revealer, uint256 seats) private view {
        Market.Job memory current = market.getJob(job);
        require(current.status == Market.Status.Open && current.result == bytes32(0), "early hold or payment");
        require(!market.silenced(job) && market.disclosedAt(job) == 0, "silence marked early");
        require(market.getAssignment(job, revealer).digest == DIGEST, "reveal was overwritten");
        (address[] memory active, address[] memory committed, bool closed) = market.getRound(job);
        require(closed && active.length == seats && committed.length == seats, "wrong open quorum");
        require(market.escrow().isFunded(job) && stake.pots(job) == 0, "open hold changed escrow or pot");
    }

    function assertHeld(bytes32 job, uint64 anchor, uint256 pot, uint256 juryReserve) private view {
        Market.Job memory current = market.getJob(job);
        require(current.status == Market.Status.Silenced && current.result == DIGEST, "wrong held state");
        require(market.silenced(job) && market.disclosedAt(job) == START_UTC + anchor, "wrong silence anchor");
        require(market.settledAt(job) == 0 && stake.pots(job) == pot, "held compensation moved early");
        require(juryReserve != 0 && market.jury().reservations(job) == juryReserve, "jury reservation changed");
        require(market.jury().getCase(job).phase == DispatJury.Phase.None, "silence opened a jury case");
        (address[] memory active, address[] memory committed, bool closed) = market.getRound(job);
        require(closed && active.length == 0 && committed.length == current.spec.matches, "wrong held roster");
        (,,, DispatEscrow.State state) = market.escrow().pools(job);
        require(state == DispatEscrow.State.Cancelled, "hold did not open sponsor refunds");
        conservesVault();
    }

    function assertHeldWithReplacement(bytes32 job, uint256 juryReserve) private view {
        assertHeld(job, EXPIRY_HOLD_ANCHOR, PAIR_SILENT_DEBIT, juryReserve);
        assertRevealedLocked(job, FIRST_MINER, PAIR_FIRST_LOCK);
        assertSilent(job, REPLACEMENT_MINER, PAIR_SECOND_LOCK - PAIR_SILENT_DEBIT);
        assertPrecommitMiss(job);
        assertPool(job, PRECOMMIT_CHARGE, false);
        require(stake.totalTimeoutHeld() == PRECOMMIT_CHARGE, "hold moved the booked timeout principal");
    }

    function assertSilent(bytes32 job, address miner, uint256 freeAfter) private view {
        Verification.Assignment memory row = market.getAssignment(job, miner);
        require(row.phase == Verification.Phase.TimedOut && row.deadline == 0, "silence charge not recorded");
        require(row.digest == bytes32(0) && row.commitment != bytes32(0), "silent commitment history changed");
        require(market.locks(job, miner) == 0 && stake.locked(miner) == 0, "silent lock retained");
        require(stake.free(miner) == freeAfter, "wrong silent debit or remainder");
        position(job, miner, DispatStake.ExecutionPositionState.Retired, 0);
    }

    function assertPrecommitMiss(bytes32 job) private view {
        Verification.Assignment memory row = market.getAssignment(job, SECOND_MINER);
        require(row.phase == Verification.Phase.TimedOut && row.deadline != 0, "prior miss marked as charged silence");
        require(stake.free(SECOND_MINER) == PAIR_SECOND_LOCK - PRECOMMIT_CHARGE, "prior miss debited twice");
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
    }

    function assertRevealedLocked(bytes32 job, address miner, uint256 amount) private view {
        Verification.Assignment memory row = market.getAssignment(job, miner);
        require(row.phase == Verification.Phase.Revealed && row.digest == DIGEST, "valid revealer lost its rank");
        require(market.locks(job, miner) == amount && stake.locked(miner) == amount, "held revealer lock changed");
        position(job, miner, DispatStake.ExecutionPositionState.Committed, amount);
    }

    function assertFinished(bytes32 job, address miner, uint256 depositAmount, uint256 compensation, uint256 fee)
        private
        view
    {
        Market.Job memory current = market.getJob(job);
        require(current.status == Market.Status.Expired && current.result == DIGEST, "wrong silence finality");
        require(market.jury().reservations(job) == 0 && stake.pots(job) == 0, "terminal hold retained funds");
        require(market.locks(job, miner) == 0 && stake.locked(miner) == 0, "discloser still locked");
        require(stake.free(miner) == depositAmount && stake.credits(miner) == compensation, "wrong discloser payment");
        require(
            stake.credits(address(market)) == 0 && market.escrow().credits(TREASURY) == fee, "bad silence commission"
        );
        position(job, miner, DispatStake.ExecutionPositionState.Retired, 0);
        assertPool(job, 0, true);
        require(stake.totalTimeoutHeld() == 0, "terminal hold retained timeout principal");
        conservesVault();
    }

    function assertPool(bytes32 job, uint256 principal, bool finalized) private view {
        (uint256 outstanding, bool isFinal) = stake.timeoutPools(job);
        require(outstanding == principal && isFinal == finalized, "wrong timeout pool or finality");
    }

    function assertPrecommitAllocation(bytes32 job, NativeAdmissionVm.Log[] memory logs) private view {
        bool allocated;
        for (uint256 i; i < logs.length; ++i) {
            NativeAdmissionVm.Log memory row = logs[i];
            if (row.emitter != address(stake) || row.topics.length < 2) continue;
            if (row.topics[0] != POOL_ALLOCATION || row.topics[1] != job) continue;
            (uint256 principal, uint256 burned) = abi.decode(row.data, (uint256, uint256));
            require(!allocated && principal == PRECOMMIT_CHARGE && burned == principal, "wrong precommit allocation");
            allocated = true;
        }
        require(allocated, "missing separate precommit allocation");
    }

    function refundSponsors(bytes32 job) private {
        DispatEscrow escrow = market.escrow();
        (,, uint256 balance, DispatEscrow.State state) = escrow.pools(job);
        require(state == DispatEscrow.State.Cancelled && balance == REWARD, "wrong sponsor refund pool");
        withdrawRefund(escrow, job, client, CLIENT_CONTRIBUTION);
        withdrawRefund(escrow, job, SPONSOR, SPONSOR_CONTRIBUTION);
        require(escrow.contributed(job) == 0, "refund left principal");
        vm.prank(SPONSOR);
        vm.expectRevert(DispatEscrow.NoCredit.selector);
        escrow.refund(job);
    }

    function withdrawRefund(DispatEscrow escrow, bytes32 job, address sponsor, uint256 amount) private {
        require(escrow.contributions(job, sponsor) == amount, "sponsor deposit changed");
        vm.prank(sponsor);
        escrow.refund(job);
        require(escrow.credits(sponsor) == amount, "wrong sponsor pull credit");
        uint256 beforeBalance = sponsor.balance;
        vm.prank(sponsor);
        escrow.withdraw(payable(sponsor));
        require(sponsor.balance == beforeBalance + amount && escrow.credits(sponsor) == 0, "wrong refund payout");
    }

    function assertNoReplay(bytes32 job, uint256 burn, uint256 credit, uint256 commission) private {
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        vm.expectRevert(Market.NotReady.selector);
        market.expire(job);
        vm.expectRevert(Market.InvalidJob.selector);
        market.timeoutAssignment(job, SECOND_MINER);
        assertPool(job, 0, true);
        require(stake.totalBurned() == burn && stake.totalCredits() == credit, "replayed settlement changed stake");
        DispatEscrow escrow = market.escrow();
        require(escrow.totalCredits() == commission, "replayed settlement changed commission");
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "escrow does not reconcile");
        conservesVault();
    }
}
