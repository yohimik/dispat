// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {NativeAdmissionVm, NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

interface NativeMatchingVm {
    function etch(address account, bytes calldata code) external;
}

contract NativeMatchingRejectsBurn {
    receive() external payable {
        revert("timeout pool burn refused");
    }
}

contract NativeBondedMatchingTest is NativeBondedAdmissionFixture {
    NativeMatchingVm private constant matchingVm =
        NativeMatchingVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint8 private constant PAIR = 2;
    uint8 private constant TRIO = 3;
    uint64 private constant EARLY_QUORUM = 230;
    uint64 private constant EARLY_CUTOFF = EARLY_QUORUM + QUORUM_CONFIRMATION + TASK_DISCLOSURE;
    uint64 private constant CHALLENGE_WINDOW = 1 hours;
    uint64 private constant FIRST_COMMITMENT = OPENING_LEAD + EXECUTION_SPAN - 1;
    uint64 private constant ORIGINAL_ACTIVATION = FIRST_COMMITMENT + ORIGINAL_LAG;
    uint64 private constant ORIGINAL_DEADLINE = ORIGINAL_ACTIVATION + EXECUTION_SPAN;
    uint64 private constant REPLACEMENT_ACTIVATION = ORIGINAL_DEADLINE + REPLACEMENT_INCLUSION;
    uint64 private constant LATE_QUORUM = REPLACEMENT_ACTIVATION + EXECUTION_SPAN - 1;
    uint256 private constant PRECOMMIT_CHARGE = 0.05 ether;
    uint256 private constant CLIENT_CONTRIBUTION = 0.75 ether;
    uint256 private constant SPONSOR_CONTRIBUTION = REWARD - CLIENT_CONTRIBUTION;
    uint256 private constant PRIOR_CREDIT = 0.31 ether;
    uint256 private constant COMMISSION = 0.7 ether;
    uint256 private constant PAIR_FIRST_PAY = 0.715 ether + 2 wei;
    uint256 private constant PAIR_SECOND_PAY = 0.585 ether;
    uint256 private constant TRIO_FIRST_PAY = 0.52 ether + 2 wei;
    uint256 private constant TRIO_SECOND_PAY = 0.455 ether;
    uint256 private constant TRIO_THIRD_PAY = 0.325 ether;
    address private constant SPONSOR = address(0x5150);
    address private constant OBSERVER = address(0x106);
    bytes32 private constant OTHER_DIGEST = keccak256("different result");
    bytes32 private constant ALLOCATION_TOPIC = keccak256("ExecutionTimeoutAllocated(bytes32,uint256,uint256)");

    function testNativeMatchingAnyoneCanAcceptAndFinalizeAtTheChallengeBoundary() external {
        bytes32 job = open(TRIO, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, TRIO_FIRST_LOCK);
        deposit(SECOND_MINER, TRIO_FIRST_LOCK);
        deposit(THIRD_MINER, TRIO_FIRST_LOCK);
        admitAt(job, FIRST_MINER, OPENING_LEAD, false);
        admitAt(job, SECOND_MINER, OPENING_LEAD, false);
        admitAt(job, THIRD_MINER, OPENING_LEAD, false);
        warp(EARLY_QUORUM);
        commit(job, THIRD_MINER);
        commit(job, FIRST_MINER);
        commit(job, SECOND_MINER);
        revealAs(job, SECOND_MINER, DIGEST);
        revealAs(job, FIRST_MINER, DIGEST);
        assertCannotAccept(job, DIGEST);
        revealAs(job, THIRD_MINER, DIGEST);
        assertCannotAccept(job, OTHER_DIGEST);
        require(market.isAcceptable(job, DIGEST), "complete matching quorum unavailable");

        uint256 juryReserve = market.jury().reservations(job);
        vm.prank(OBSERVER);
        market.accept(job, DIGEST);
        assertHeld(job, EARLY_QUORUM, juryReserve);
        assertLockedReveal(job, THIRD_MINER, TRIO_FIRST_LOCK);
        assertLockedReveal(job, FIRST_MINER, TRIO_SECOND_LOCK);
        assertLockedReveal(job, SECOND_MINER, TRIO_THIRD_LOCK);
        assertTimeoutPool(job, 0, false);
        require(market.escrow().totalCredits() == 0, "hold paid the quorum");
        require(!market.isAcceptable(job, DIGEST), "hold remained acceptable");
        vm.expectRevert(Market.InvalidJob.selector);
        market.accept(job, DIGEST);

        uint64 deadline = EARLY_QUORUM + CHALLENGE_WINDOW;
        assertChallengeGuards(job, deadline);
        vm.prank(OBSERVER);
        market.finalize(job);
        assertPaid(job, deadline);
        assertReleased(job, THIRD_MINER, TRIO_FIRST_LOCK);
        assertReleased(job, FIRST_MINER, TRIO_FIRST_LOCK);
        assertReleased(job, SECOND_MINER, TRIO_FIRST_LOCK);
        DispatEscrow escrow = market.escrow();
        require(escrow.credits(THIRD_MINER) == TRIO_FIRST_PAY, "first commitment lost rank");
        require(escrow.credits(FIRST_MINER) == TRIO_SECOND_PAY, "second commitment lost rank");
        require(escrow.credits(SECOND_MINER) == TRIO_THIRD_PAY, "third commitment lost rank");
        require(escrow.credits(TREASURY) == COMMISSION && escrow.totalCredits() == REWARD, "wrong trio commission");
        assertNoReplay(job, 0, REWARD);
    }

    function testNativeMatchingExpiryAnchorsTheHoldAtExpiryEvenWhenCalledLate() external {
        bytes32 job = open(PAIR, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        commitEarlyPair(job, DIGEST);
        revealAs(job, FIRST_MINER, DIGEST);
        revealAs(job, SECOND_MINER, DIGEST);
        warp(SHORTEST_LIFETIME - 1);
        require(market.isAcceptable(job, DIGEST), "last acceptance tick missing");
        vm.expectRevert(Market.NotReady.selector);
        market.expire(job);
        warp(SHORTEST_LIFETIME + TASK_TIMEOUT);
        require(!market.isAcceptable(job, DIGEST), "expiry still accepts directly");
        vm.expectRevert(Market.InvalidJob.selector);
        market.accept(job, DIGEST);

        uint256 juryReserve = market.jury().reservations(job);
        vm.prank(OBSERVER);
        market.expire(job);
        assertHeld(job, SHORTEST_LIFETIME, juryReserve);
        assertLockedReveal(job, FIRST_MINER, PAIR_FIRST_LOCK);
        assertLockedReveal(job, SECOND_MINER, PAIR_SECOND_LOCK);
        assertTimeoutPool(job, 0, false);
        vm.expectRevert(Market.NotReady.selector);
        market.expire(job);
        uint64 deadline = SHORTEST_LIFETIME + CHALLENGE_WINDOW;
        warp(deadline - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        warp(deadline);
        vm.prank(OBSERVER);
        market.finalize(job);
        assertPaid(job, deadline);
        assertReleased(job, FIRST_MINER, PAIR_FIRST_LOCK);
        assertReleased(job, SECOND_MINER, PAIR_FIRST_LOCK);
        assertPairCredits(SECOND_MINER, 0);
        assertNoReplay(job, 0, REWARD);
    }

    function testNativeMatchingReplacementPoolSettlesAtomicallyAfterOrdinaryRankPayments() external {
        bytes32 job = openSponsored();
        bytes32 prior = createPriorCredit();
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_SECOND_LOCK);
        deposit(REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        admitAt(job, FIRST_MINER, OPENING_LEAD, false);
        warp(FIRST_COMMITMENT);
        commit(job, FIRST_MINER);
        admitAt(job, SECOND_MINER, ORIGINAL_ACTIVATION, false);
        warp(ORIGINAL_DEADLINE);
        market.timeoutAssignment(job, SECOND_MINER);
        assertTimeoutPool(job, PRECOMMIT_CHARGE, false);
        assertOriginalDebit(job);
        admitAt(job, REPLACEMENT_MINER, REPLACEMENT_ACTIVATION, true);
        warp(LATE_QUORUM);
        commit(job, REPLACEMENT_MINER);
        assertTimeoutPool(job, PRECOMMIT_CHARGE, false);
        revealAs(job, REPLACEMENT_MINER, DIGEST);
        revealAs(job, FIRST_MINER, DIGEST);

        uint256 beforeBurn = NATIVE_BURN.balance;
        uint256 juryReserve = market.jury().reservations(job);
        require(market.isAcceptable(job, DIGEST), "timely replacement was excluded");
        vm.prank(OBSERVER);
        market.accept(job, DIGEST);
        assertMatchingReplacementHold(job, juryReserve);
        assertPriorCredit(prior, 0);
        require(NATIVE_BURN.balance == beforeBurn, "hold burned precommit principal");

        uint64 deadline = LATE_QUORUM + CHALLENGE_WINDOW;
        warp(deadline - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        assertMatchingReplacementHold(job, juryReserve);

        warp(deadline);
        bytes memory originalBurnCode = NATIVE_BURN.code;
        matchingVm.etch(NATIVE_BURN, type(NativeMatchingRejectsBurn).runtimeCode);
        vm.expectRevert(DispatStake.TransferFailed.selector);
        market.finalize(job);
        matchingVm.etch(NATIVE_BURN, originalBurnCode);
        assertMatchingReplacementHold(job, juryReserve);
        assertPriorCredit(prior, 0);
        require(stake.totalBurned() == 0 && NATIVE_BURN.balance == beforeBurn, "failed payment spent principal");
        conservesVault();

        vm.recordLogs();
        vm.prank(OBSERVER);
        market.finalize(job);
        assertFullPoolBurn(job, vm.getRecordedLogs());
        assertPaid(job, deadline);
        assertReleased(job, FIRST_MINER, PAIR_FIRST_LOCK);
        assertReleased(job, REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        assertOriginalDebit(job);
        assertPairCredits(REPLACEMENT_MINER, PRIOR_CREDIT);
        assertPriorCredit(prior, PAIR_FIRST_PAY);
        require(NATIVE_BURN.balance == beforeBurn + PRECOMMIT_CHARGE, "full payment left a timeout shortfall");
        require(market.escrow().credits(SPONSOR) == 0 && market.escrow().credits(client) == 0, "paid sponsors refunded");
        assertNoReplay(job, PRECOMMIT_CHARGE, REWARD + PRIOR_CREDIT);
    }

    function testNativePartialAndDisagreeingRevealsCannotUseMatchingSettlement() external {
        bytes32 partialJob = open(PAIR, SHORTEST_LIFETIME);
        bytes32 splitJob = open(PAIR, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, 2 * PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, 2 * PAIR_FIRST_LOCK);
        admitAt(partialJob, FIRST_MINER, OPENING_LEAD, false);
        admitAt(partialJob, SECOND_MINER, OPENING_LEAD, false);
        admitAt(splitJob, FIRST_MINER, OPENING_LEAD, false);
        admitAt(splitJob, SECOND_MINER, OPENING_LEAD, false);
        warp(EARLY_QUORUM);
        commit(partialJob, FIRST_MINER);
        commit(partialJob, SECOND_MINER);
        commit(splitJob, FIRST_MINER);
        commitAs(splitJob, SECOND_MINER, OTHER_DIGEST);
        revealAs(partialJob, FIRST_MINER, DIGEST);
        revealAs(splitJob, FIRST_MINER, DIGEST);
        revealAs(splitJob, SECOND_MINER, OTHER_DIGEST);
        warp(EARLY_CUTOFF);
        assertCannotAccept(partialJob, DIGEST);
        assertCannotAccept(splitJob, DIGEST);
        assertCannotAccept(splitJob, OTHER_DIGEST);
        assertLockedReveal(partialJob, FIRST_MINER, PAIR_FIRST_LOCK);
        require(market.getAssignment(partialJob, SECOND_MINER).phase == Verification.Phase.Committed, "partial changed");
        require(market.locks(partialJob, SECOND_MINER) == PAIR_SECOND_LOCK, "silent lock changed");
        position(partialJob, SECOND_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_SECOND_LOCK);
        {
            DispatEscrow splitEscrow = market.escrow();
            uint256 splitBurnBefore = NATIVE_BURN.balance;
            require(
                stake.totalCredits() == 0 && splitEscrow.totalCredits() == 0 && stake.pots(splitJob) == 0,
                "split credited funds before timeout"
            );
            require(stake.totalBurned() == 0, "split burned funds before timeout");
            require(address(splitEscrow).balance == splitEscrow.totalEscrowed(), "escrow imbalance before timeout");
            conservesVault();

            vm.expectRevert(Market.NotReady.selector);
            market.timeoutAssignment(splitJob, SECOND_MINER);
            assertMatchingExpiryRefused(splitJob);
            require(
                stake.totalCredits() == 0 && splitEscrow.totalCredits() == 0 && stake.pots(splitJob) == 0,
                "refused timeout or settlement credited funds"
            );
            require(NATIVE_BURN.balance == splitBurnBefore && stake.totalBurned() == 0, "refused timeout burned funds");
            require(
                address(splitEscrow).balance == splitEscrow.totalEscrowed(), "escrow imbalance after refused timeout"
            );
            conservesVault();

            uint256 splitReserve = market.jury().reservations(splitJob);
            vm.prank(OBSERVER);
            market.escalate(splitJob);
            require(
                splitReserve != 0 && market.jury().reservations(splitJob) == splitReserve, "split jury reserve changed"
            );
            require(
                stake.totalCredits() == 0 && splitEscrow.totalCredits() == 0 && stake.pots(splitJob) == 0,
                "escalation credited funds before a verdict"
            );
            require(NATIVE_BURN.balance == splitBurnBefore && stake.totalBurned() == 0, "escalation burned funds");
            require(address(splitEscrow).balance == splitEscrow.totalEscrowed(), "escrow imbalance after escalation");
            conservesVault();
        }

        uint256 beforeBurn = NATIVE_BURN.balance;
        uint256 juryReserve = market.jury().reservations(partialJob);
        uint256 silenceDebit = 1.415 ether + 2 wei;
        warp(SHORTEST_LIFETIME);
        vm.prank(OBSERVER);
        market.expire(partialJob);
        require(
            market.getJob(partialJob).status == Market.Status.Silenced && market.silenced(partialJob),
            "partial expiry skipped hold"
        );
        require(market.getJob(partialJob).result == DIGEST, "wrong held result");
        require(
            market.disclosedAt(partialJob) == START_UTC + SHORTEST_LIFETIME - ACCEPTANCE,
            "wrong expiry challenge anchor"
        );
        require(
            juryReserve != 0 && market.jury().reservations(partialJob) == juryReserve, "held jury reservation changed"
        );
        require(
            market.jury().getCase(partialJob).phase == DispatJury.Phase.None
                && market.challengers(partialJob) == address(0),
            "case opened early"
        );
        assertLockedReveal(partialJob, FIRST_MINER, PAIR_FIRST_LOCK);
        Verification.Assignment memory silent = market.getAssignment(partialJob, SECOND_MINER);
        require(silent.phase == Verification.Phase.TimedOut && silent.deadline == 0, "silent challenge marker missing");
        require(
            market.locks(partialJob, SECOND_MINER) == 0 && stake.locked(SECOND_MINER) == PAIR_SECOND_LOCK,
            "wrong scoped silence unlock"
        );
        require(
            stake.free(SECOND_MINER) == 2 * PAIR_FIRST_LOCK - PAIR_SECOND_LOCK - silenceDebit, "wrong silence debit"
        );
        position(partialJob, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        assertTimeoutPool(partialJob, 0, false);

        DispatEscrow escrow = market.escrow();
        (,, uint256 balance, DispatEscrow.State state) = escrow.pools(partialJob);
        require(state == DispatEscrow.State.Cancelled && balance == REWARD, "expiry did not make escrow refundable");
        require(escrow.contributions(partialJob, client) == REWARD, "client refund changed");
        require(
            stake.pots(partialJob) == silenceDebit && stake.totalCredits() == 0 && escrow.totalCredits() == 0,
            "hold paid compensation early"
        );
        require(NATIVE_BURN.balance == beforeBurn && stake.totalBurned() == 0, "hold burned funds early");
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(partialJob);

        vm.expectRevert(Market.InvalidJob.selector);
        market.accept(splitJob, DIGEST);
        vm.expectRevert(Market.InvalidJob.selector);
        market.accept(splitJob, OTHER_DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        market.escalate(splitJob);
        vm.expectRevert(Market.NotReady.selector);
        market.expire(splitJob);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(splitJob);
        require(market.getJob(splitJob).status == Market.Status.Disputed, "split did not open a jury");
        require(market.getJob(splitJob).result == bytes32(0) && !market.silenced(splitJob), "split entered a hold");
        require(
            market.disclosedAt(splitJob) == 0 && market.challengers(splitJob) == address(0),
            "split case has a challenger"
        );
        DispatJury.Case memory splitCase = market.jury().getCase(splitJob);
        require(splitCase.phase == DispatJury.Phase.Seeding && splitCase.paid == bytes32(0), "wrong neutral jury case");
        require(
            splitCase.createdBlock == market.createdBlock(splitJob) && splitCase.fee == market.jurorFee(splitJob),
            "wrong split jury terms"
        );
        require(escrow.isFunded(splitJob) && escrow.contributions(splitJob, client) == REWARD, "split released funding");
        require(
            !market.isAcceptable(splitJob, DIGEST) && !market.isAcceptable(splitJob, OTHER_DIGEST),
            "split was acceptable"
        );
        assertTimeoutPool(splitJob, 0, false);
        assertLockedReveal(splitJob, FIRST_MINER, PAIR_FIRST_LOCK);
        position(splitJob, SECOND_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_SECOND_LOCK);
        require(market.getAssignment(splitJob, SECOND_MINER).digest == OTHER_DIGEST, "dissenting reveal was replaced");
        require(
            market.locks(splitJob, SECOND_MINER) == PAIR_SECOND_LOCK && stake.pots(splitJob) == 0,
            "split result moved funds"
        );
        require(stake.totalCredits() == 0 && escrow.totalCredits() == 0, "split settled before a verdict");
        require(stake.totalBurned() == 0 && NATIVE_BURN.balance == beforeBurn, "split settlement replay burned funds");
        require(address(escrow).balance == escrow.totalEscrowed(), "escrow imbalance after settlement refusals");
        conservesVault();

        uint256 bond = 5 * market.jurorFee(partialJob);
        uint64 deadline = SHORTEST_LIFETIME - ACCEPTANCE + market.getJob(partialJob).spec.challengeWindow;
        warp(deadline - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(partialJob);
        vm.deal(FIRST_MINER, bond);
        vm.prank(FIRST_MINER);
        vm.expectRevert(Market.Unauthorized.selector);
        market.challenge{value: bond}(partialJob);
        vm.deal(SECOND_MINER, bond);
        vm.prank(SECOND_MINER);
        vm.expectRevert(Market.Unfunded.selector);
        market.challenge{value: bond - 1}(partialJob);
        vm.deal(OBSERVER, bond);
        vm.prank(OBSERVER);
        vm.expectRevert(Market.Unfunded.selector);
        market.challenge{value: bond - 1}(partialJob);
        warp(deadline);
        vm.prank(SECOND_MINER);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge{value: bond}(partialJob);
        vm.prank(OBSERVER);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge{value: bond}(partialJob);
        require(stake.pots(partialJob) == silenceDebit && stake.totalCredits() == 0, "challenge moved held funds");
        require(NATIVE_BURN.balance == beforeBurn, "challenge burned funds");
        require(escrow.totalCredits() == 0 && stake.totalBurned() == 0, "blocked matching route spent funds");
        conservesVault();
    }

    function admitAt(bytes32 job, address miner, uint64 tick, bool replacement) private {
        warp(tick);
        claim(job, miner, replacement);
        activate(job, miner, readiness(INITIAL_GENERATION, tick + 1, replacement));
    }

    function commitEarlyPair(bytes32 job, bytes32 secondDigest) private {
        admitAt(job, FIRST_MINER, OPENING_LEAD, false);
        admitAt(job, SECOND_MINER, OPENING_LEAD, false);
        warp(EARLY_QUORUM);
        commit(job, FIRST_MINER);
        commitAs(job, SECOND_MINER, secondDigest);
    }

    function commitAs(bytes32 job, address miner, bytes32 digest) private {
        bytes32 commitment = market.computeCommitment(job, miner, digest, SALT);
        vm.prank(miner);
        market.commitResult(job, commitment);
    }

    function revealAs(bytes32 job, address miner, bytes32 digest) private {
        vm.prank(miner);
        market.reveal(job, digest, SALT);
    }

    function openSponsored() private returns (bytes32 job) {
        MarketTypes.JobSpec memory jobSpec = spec(PAIR, SHORTEST_LIFETIME);
        vm.prank(client);
        job = market.openJob{value: CLIENT_CONTRIBUTION}(jobSpec);
        DispatEscrow escrow = market.escrow();
        vm.deal(SPONSOR, SPONSOR_CONTRIBUTION);
        vm.prank(SPONSOR);
        escrow.fund{value: SPONSOR_CONTRIBUTION}(job);
    }

    function createPriorCredit() private returns (bytes32 prior) {
        MarketTypes.JobSpec memory jobSpec = spec(PAIR, LONG_LIFETIME);
        vm.prank(client);
        prior = market.openJob{value: REWARD - PRIOR_CREDIT}(jobSpec);
        DispatEscrow escrow = market.escrow();
        vm.deal(FIRST_MINER, PRIOR_CREDIT);
        vm.prank(FIRST_MINER);
        escrow.fund{value: PRIOR_CREDIT}(prior);
        vm.prank(FIRST_MINER);
        market.withdrawFunding(prior);
        assertPriorCredit(prior, 0);
    }

    function assertPriorCredit(bytes32 prior, uint256 newCredit) private view {
        DispatEscrow escrow = market.escrow();
        (,, uint256 balance, DispatEscrow.State state) = escrow.pools(prior);
        require(state == DispatEscrow.State.Open && balance == REWARD - PRIOR_CREDIT, "prior escrow changed");
        require(escrow.credits(FIRST_MINER) == PRIOR_CREDIT + newCredit, "wrong cross-attempt credit delta");
    }

    function assertCannotAccept(bytes32 job, bytes32 digest) private {
        require(!market.isAcceptable(job, digest), "inadmissible digest appeared acceptable");
        vm.prank(OBSERVER);
        vm.expectRevert(Market.NotReady.selector);
        market.accept(job, digest);
    }

    function assertMatchingExpiryRefused(bytes32 job) private {
        vm.expectRevert(Market.NotReady.selector);
        market.expire(job);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        require(market.getJob(job).status == Market.Status.Open && market.disclosedAt(job) == 0, "wrong matching hold");
        require(
            market.escrow().isFunded(job) && market.jury().reservations(job) > 0, "blocked route changed collateral"
        );
        assertTimeoutPool(job, 0, false);
    }

    function assertChallengeGuards(bytes32 job, uint64 deadline) private {
        uint256 bond = 5 * market.jurorFee(job);
        vm.deal(FIRST_MINER, bond);
        vm.deal(OBSERVER, bond);
        vm.prank(FIRST_MINER);
        vm.expectRevert(Market.Unauthorized.selector);
        market.challenge{value: bond}(job);
        warp(deadline - 1);
        vm.prank(OBSERVER);
        vm.expectRevert(Market.Unfunded.selector);
        market.challenge{value: bond - 1}(job);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        require(stake.pots(job) == 0 && market.challengers(job) == address(0), "refused challenge captured funds");
        warp(deadline);
        vm.prank(OBSERVER);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge{value: bond}(job);
    }

    function assertHeld(bytes32 job, uint64 anchor, uint256 juryReserve) private view {
        Market.Job memory current = market.getJob(job);
        require(current.status == Market.Status.Challengeable && current.result == DIGEST, "matching quorum not held");
        require(market.disclosedAt(job) == START_UTC + anchor && market.settledAt(job) == 0, "wrong hold anchor");
        require(market.escrow().isFunded(job) && stake.pots(job) == 0, "hold changed funds");
        require(juryReserve != 0 && market.jury().reservations(job) == juryReserve, "hold lost jury reservation");
        require(market.jury().getCase(job).phase == DispatJury.Phase.None && !market.silenced(job), "wrong hold route");
    }

    function assertMatchingReplacementHold(bytes32 job, uint256 juryReserve) private view {
        assertHeld(job, LATE_QUORUM, juryReserve);
        assertLockedReveal(job, FIRST_MINER, PAIR_FIRST_LOCK);
        assertLockedReveal(job, REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        assertOriginalDebit(job);
        assertTimeoutPool(job, PRECOMMIT_CHARGE, false);
        require(
            stake.totalTimeoutHeld() == PRECOMMIT_CHARGE && stake.totalCredits() == 0, "hold allocated timeout pool"
        );
        DispatEscrow escrow = market.escrow();
        require(escrow.totalCredits() == PRIOR_CREDIT, "hold disturbed escrow credits");
        require(escrow.contributions(job, client) == CLIENT_CONTRIBUTION, "client funding changed during hold");
        require(escrow.contributions(job, SPONSOR) == SPONSOR_CONTRIBUTION, "sponsor funding changed during hold");
    }

    function assertOriginalDebit(bytes32 job) private view {
        require(
            market.getAssignment(job, SECOND_MINER).phase == Verification.Phase.TimedOut, "missed original restored"
        );
        require(stake.free(SECOND_MINER) == PAIR_SECOND_LOCK - PRECOMMIT_CHARGE, "original was debited more than once");
        require(market.locks(job, SECOND_MINER) == 0, "original acquired a rank lock");
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
    }

    function assertLockedReveal(bytes32 job, address miner, uint256 amount) private view {
        Verification.Assignment memory row = market.getAssignment(job, miner);
        require(row.phase == Verification.Phase.Revealed && row.digest == DIGEST, "missing recorded reveal");
        require(market.locks(job, miner) == amount && stake.locked(miner) >= amount, "wrong market or wallet lock");
        position(job, miner, DispatStake.ExecutionPositionState.Committed, amount);
    }

    function assertReleased(bytes32 job, address miner, uint256 originalDeposit) private view {
        Verification.Assignment memory row = market.getAssignment(job, miner);
        require(row.phase == Verification.Phase.Revealed && row.digest == DIGEST, "payment overwrote reveal");
        require(market.locks(job, miner) == 0, "rank lock retained after payment");
        require(stake.free(miner) == originalDeposit && stake.locked(miner) == 0, "rank lock was charged");
        position(job, miner, DispatStake.ExecutionPositionState.Retired, 0);
    }

    function assertPaid(bytes32 job, uint64 paidAt) private view {
        Market.Job memory current = market.getJob(job);
        require(current.status == Market.Status.Accepted && current.result == DIGEST, "paid quorum not accepted");
        require(market.settledAt(job) == START_UTC + paidAt, "wrong ordinary payment time");
        require(market.jury().reservations(job) == 0 && stake.pots(job) == 0, "paid quorum retained collateral");
        (,, uint256 balance, DispatEscrow.State state) = market.escrow().pools(job);
        require(state == DispatEscrow.State.Settled && balance == 0, "ordinary escrow not paid in full");
        assertTimeoutPool(job, 0, true);
        require(
            stake.totalTimeoutHeld() == 0 && stake.totalCredits() == 0, "ordinary payout leaked into timeout credits"
        );
        conservesVault();
    }

    function assertPairCredits(address second, uint256 priorCredit) private view {
        DispatEscrow escrow = market.escrow();
        require(escrow.credits(FIRST_MINER) == PAIR_FIRST_PAY + priorCredit, "wrong pair first rank");
        require(escrow.credits(second) == PAIR_SECOND_PAY, "wrong pair second rank");
        require(escrow.credits(TREASURY) == COMMISSION, "wrong pair commission");
        require(escrow.totalCredits() == REWARD + priorCredit, "pair credits do not reconcile");
    }

    function assertTimeoutPool(bytes32 job, uint256 amount, bool finalized) private view {
        (uint256 outstanding, bool isFinal) = stake.timeoutPools(job);
        require(outstanding == amount && isFinal == finalized, "wrong timeout pool or finality");
    }

    function assertFullPoolBurn(bytes32 job, NativeAdmissionVm.Log[] memory logs) private view {
        bool allocated;
        for (uint256 i; i < logs.length; ++i) {
            NativeAdmissionVm.Log memory row = logs[i];
            if (row.emitter != address(stake) || row.topics.length < 2) continue;
            if (row.topics[0] != ALLOCATION_TOPIC || row.topics[1] != job) continue;
            (uint256 principal, uint256 burned) = abi.decode(row.data, (uint256, uint256));
            require(!allocated && principal == PRECOMMIT_CHARGE && burned == principal, "wrong timeout allocation");
            allocated = true;
        }
        require(allocated, "missing paid timeout allocation");
    }

    function assertNoReplay(bytes32 job, uint256 burn, uint256 escrowCredits) private {
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        vm.expectRevert(Market.NotReady.selector);
        market.expire(job);
        vm.expectRevert(Market.InvalidJob.selector);
        market.accept(job, DIGEST);
        assertTimeoutPool(job, 0, true);
        DispatEscrow escrow = market.escrow();
        require(
            stake.totalBurned() == burn && escrow.totalCredits() == escrowCredits, "payment replay changed balances"
        );
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "escrow does not reconcile");
    }
}
