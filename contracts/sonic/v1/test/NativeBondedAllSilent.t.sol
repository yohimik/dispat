// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {NativeAdmissionVm, NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

interface AllSilentVm {
    function etch(address account, bytes calldata code) external;
}

/// The ordinary silence fee may reach the burn address before terminal pre-commit allocation does.
contract AllSilentRejectsPoolBurn {
    uint256 private constant PRECOMMIT_CHARGE = 0.05 ether;

    receive() external payable {
        if (msg.value == PRECOMMIT_CHARGE) revert("pre-commit pool burn refused");
    }
}

contract NativeBondedAllSilentTest is NativeBondedAdmissionFixture {
    AllSilentVm private constant silenceVm = AllSilentVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint8 private constant PAIR = 2;
    uint64 private constant FIRST_ACTIVATION_TICK = OPENING_LEAD;
    uint64 private constant EARLY_QUORUM_TICK = 230;
    uint64 private constant EARLY_CUTOFF_TICK = EARLY_QUORUM_TICK + QUORUM_CONFIRMATION + TASK_DISCLOSURE;
    uint64 private constant FIRST_COMMITMENT_TICK = FIRST_ACTIVATION_TICK + EXECUTION_SPAN - 1;
    uint64 private constant LAST_ORIGINAL_TICK = FIRST_COMMITMENT_TICK + ORIGINAL_LAG;
    uint64 private constant ORIGINAL_DEADLINE_TICK = LAST_ORIGINAL_TICK + EXECUTION_SPAN;
    uint64 private constant LAST_REPLACEMENT_TICK = ORIGINAL_DEADLINE_TICK + REPLACEMENT_INCLUSION;
    uint64 private constant LAST_QUORUM_TICK = LAST_REPLACEMENT_TICK + EXECUTION_SPAN - 1;
    uint64 private constant LATEST_CUTOFF_TICK = SHORTEST_LIFETIME - ACCEPTANCE;
    uint256 private constant SILENCE_FEE = 0.1 ether;
    uint256 private constant PRECOMMIT_CHARGE = 0.05 ether;
    uint256 private constant CLIENT_CONTRIBUTION = 0.75 ether;
    uint256 private constant SPONSOR_CONTRIBUTION = REWARD - CLIENT_CONTRIBUTION;
    address private constant SPONSOR = address(0x5150);
    address private constant OBSERVER = address(0x106);
    address private constant OTHER_PAYER = address(0x105);
    bytes32 private constant ALLOCATION_TOPIC = keccak256("ExecutionTimeoutAllocated(bytes32,uint256,uint256)");
    bytes32 private constant RETIREMENT_TOPIC = keccak256("ExecutionRetired(bytes32,address,uint256,uint256)");

    function testNativeAllSilentTimeoutAtExactCutoffAndStaggeredFeesLeaveJobOpen() external {
        bytes32 job = earlyPair();
        uint256 beforeBurn = NATIVE_BURN.balance;
        require(market.jurorFee(job) == SILENCE_FEE, "fixture fee changed");
        require(
            market.getBondedAdmission(job, FIRST_MINER).revealCutoff == START_UTC + EARLY_CUTOFF_TICK, "early cutoff"
        );
        warp(EARLY_CUTOFF_TICK - 1);
        require(market.isDisclosable(job), "last reveal tick missing");
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.timeoutAssignment(job, FIRST_MINER);
        assertCommitted(job, FIRST_MINER, PAIR_FIRST_LOCK);

        warp(EARLY_CUTOFF_TICK);
        require(!market.isDisclosable(job), "cutoff still discloses");
        vm.prank(FIRST_MINER);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.reveal(job, DIGEST, SALT);
        vm.recordLogs();
        vm.prank(OBSERVER);
        market.timeoutAssignment(job, FIRST_MINER);
        assertStakeEvents(job, vm.getRecordedLogs(), 1, false, 0);
        assertRetired(job, FIRST_MINER, PAIR_FIRST_LOCK - SILENCE_FEE);
        assertCommitted(job, SECOND_MINER, PAIR_SECOND_LOCK);
        assertOpenQuorum(job, SECOND_MINER, EARLY_QUORUM_TICK, 1);
        assertTimeoutPool(job, 0, false);
        assertBurn(beforeBurn, SILENCE_FEE);

        vm.expectRevert(Verification.InvalidAssignment.selector);
        market.timeoutAssignment(job, FIRST_MINER);
        assertBurn(beforeBurn, SILENCE_FEE);
        warp(SHORTEST_LIFETIME - 1);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.expire(job);
        vm.prank(OBSERVER);
        market.timeoutAssignment(job, SECOND_MINER);
        assertRetired(job, SECOND_MINER, PAIR_FIRST_LOCK - SILENCE_FEE);
        assertOpenQuorum(job, SECOND_MINER, EARLY_QUORUM_TICK, 0);
        assertTimeoutPool(job, 0, false);
        assertBurn(beforeBurn, 2 * SILENCE_FEE);
        vm.prank(client);
        vm.expectRevert();
        market.cancel(job);

        warp(SHORTEST_LIFETIME);
        vm.recordLogs();
        market.expire(job);
        assertStakeEvents(job, vm.getRecordedLogs(), 0, true, 0);
        assertExpired(job, SECOND_MINER, EARLY_QUORUM_TICK);
        assertBurn(beforeBurn, 2 * SILENCE_FEE);
        refundSponsors(job);
        assertCannotReplay(job, beforeBurn, 2 * SILENCE_FEE);
    }

    function testNativeAllSilentDirectExpirySweepsEveryCommitmentExactlyOnce() external {
        bytes32 job = earlyPair();
        uint256 beforeBurn = NATIVE_BURN.balance;
        warp(SHORTEST_LIFETIME - 1);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.expire(job);
        assertCommitted(job, FIRST_MINER, PAIR_FIRST_LOCK);
        assertCommitted(job, SECOND_MINER, PAIR_SECOND_LOCK);
        require(stake.totalBurned() == 0, "early expiry charged a fee");

        warp(SHORTEST_LIFETIME);
        vm.recordLogs();
        vm.prank(OBSERVER);
        market.expire(job);
        assertStakeEvents(job, vm.getRecordedLogs(), 2, true, 0);
        assertExpired(job, SECOND_MINER, EARLY_QUORUM_TICK);
        assertRetired(job, FIRST_MINER, PAIR_FIRST_LOCK - SILENCE_FEE);
        assertRetired(job, SECOND_MINER, PAIR_FIRST_LOCK - SILENCE_FEE);
        assertBurn(beforeBurn, 2 * SILENCE_FEE);
        refundSponsors(job);
        assertCannotReplay(job, beforeBurn, 2 * SILENCE_FEE);
    }

    function testNativeReplacementQuorumHoldsPrecommitPoolUntilExpiryAndRetriesAtomically() external {
        bytes32 job = openWithSponsor();
        bytes32 other = open(PAIR, LONG_LIFETIME);
        uint256 otherJuryReserve = market.jury().reservations(other);
        deposit(FIRST_MINER, 2 * PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_SECOND_LOCK);
        deposit(REPLACEMENT_MINER, PAIR_SECOND_LOCK);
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
        warp(ORIGINAL_DEADLINE_TICK);
        market.timeoutAssignment(job, SECOND_MINER);
        admitAt(job, REPLACEMENT_MINER, LAST_REPLACEMENT_TICK, true);
        warp(LAST_QUORUM_TICK);
        commit(job, REPLACEMENT_MINER);

        uint256 beforeBurn = NATIVE_BURN.balance;
        require(LAST_QUORUM_TICK + QUORUM_CONFIRMATION + TASK_DISCLOSURE == LATEST_CUTOFF_TICK, "bad boundary fixture");
        require(
            market.getBondedAdmission(job, FIRST_MINER).revealCutoff == START_UTC + LATEST_CUTOFF_TICK, "latest cutoff"
        );
        require(stake.totalTimeoutHeld() == 2 * PRECOMMIT_CHARGE, "missing independent timeout pools");
        assertTimeoutPool(job, PRECOMMIT_CHARGE, false);
        assertTimeoutPool(other, PRECOMMIT_CHARGE, false);
        warp(LATEST_CUTOFF_TICK - 1);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.timeoutAssignment(job, FIRST_MINER);
        assertCommitted(job, FIRST_MINER, PAIR_FIRST_LOCK);

        warp(LATEST_CUTOFF_TICK);
        vm.recordLogs();
        vm.prank(OBSERVER);
        market.timeoutAssignment(job, FIRST_MINER);
        assertStakeEvents(job, vm.getRecordedLogs(), 1, false, 0);
        assertRetired(job, FIRST_MINER, PAIR_FIRST_LOCK - SILENCE_FEE);
        assertRetired(job, SECOND_MINER, PAIR_SECOND_LOCK - PRECOMMIT_CHARGE);
        assertCommitted(job, REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        assertOpenQuorum(job, REPLACEMENT_MINER, LAST_QUORUM_TICK, 1);
        assertTimeoutPool(job, PRECOMMIT_CHARGE, false);
        assertOtherAttempt(other, otherJuryReserve);
        assertBurn(beforeBurn, SILENCE_FEE);

        warp(SHORTEST_LIFETIME);
        vm.expectRevert(DispatMarketplace.InvalidJob.selector);
        market.timeoutAssignment(job, REPLACEMENT_MINER);
        assertFailedBurnRollsBackExpiry(job, beforeBurn);

        vm.recordLogs();
        vm.prank(OBSERVER);
        market.expire(job);
        assertStakeEvents(job, vm.getRecordedLogs(), 1, true, PRECOMMIT_CHARGE);
        assertExpired(job, REPLACEMENT_MINER, LAST_QUORUM_TICK);
        assertRetired(job, REPLACEMENT_MINER, PAIR_SECOND_LOCK - SILENCE_FEE);
        assertRetired(job, SECOND_MINER, PAIR_SECOND_LOCK - PRECOMMIT_CHARGE);
        assertOtherAttempt(other, otherJuryReserve);
        require(stake.totalTimeoutHeld() == PRECOMMIT_CHARGE, "wrong pool finalized");
        uint256 expectedBurn = 2 * SILENCE_FEE + PRECOMMIT_CHARGE;
        assertBurn(beforeBurn, expectedBurn);
        refundSponsors(job);
        assertCannotReplay(job, beforeBurn, expectedBurn);
    }

    function testNativeAnyRevealKeepsAllSilentFinancialRoutesBlocked() external {
        bytes32 job = earlyPair();
        uint256 beforeBurn = NATIVE_BURN.balance;
        uint256 juryReserve = market.jury().reservations(job);
        uint256 silenceDebit = 1.415 ether + 2 wei;
        warp(EARLY_CUTOFF_TICK - 1);
        vm.prank(FIRST_MINER);
        market.reveal(job, DIGEST, SALT);
        assertCommitted(job, SECOND_MINER, PAIR_SECOND_LOCK);
        assertOpenQuorum(job, SECOND_MINER, EARLY_QUORUM_TICK, 2);
        vm.prank(OBSERVER);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.timeoutAssignment(job, SECOND_MINER);
        assertBurn(beforeBurn, 0);

        warp(EARLY_CUTOFF_TICK);
        vm.prank(OBSERVER);
        market.timeoutAssignment(job, SECOND_MINER);
        require(market.getJob(job).status == DispatMarketplace.Status.Silenced, "partial reveal did not enter hold");
        vm.prank(OBSERVER);
        vm.expectRevert(DispatMarketplace.InvalidJob.selector);
        market.timeoutAssignment(job, SECOND_MINER);
        require(market.getJob(job).result == DIGEST && market.silenced(job), "wrong held result");
        require(market.disclosedAt(job) == START_UTC + EARLY_CUTOFF_TICK, "wrong held challenge anchor");
        {
            (address[] memory active, address[] memory committed, bool closed) = market.getRound(job);
            require(closed && active.length == 0 && committed.length == PAIR, "wrong held roster");
            require(committed[0] == FIRST_MINER && committed[1] == SECOND_MINER, "commitment order changed");
            require(
                market.getBondedAdmission(job, FIRST_MINER).quorumAt == START_UTC + EARLY_QUORUM_TICK,
                "quorum time changed"
            );
        }
        Verification.Assignment memory revealed = market.getAssignment(job, FIRST_MINER);
        require(revealed.phase == Verification.Phase.Revealed && revealed.digest == DIGEST, "reveal was overwritten");
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        require(market.locks(job, FIRST_MINER) == PAIR_FIRST_LOCK, "revealer market lock changed");
        assertRetired(job, SECOND_MINER, PAIR_FIRST_LOCK - silenceDebit);
        require(market.getAssignment(job, SECOND_MINER).deadline == 0, "silent miner has no challenge marker");
        require(juryReserve != 0 && market.jury().reservations(job) == juryReserve, "jury reservation changed");
        require(
            market.jury().getCase(job).phase == DispatJury.Phase.None && market.challengers(job) == address(0),
            "case opened early"
        );

        DispatEscrow escrow = market.escrow();
        (,, uint256 balance, DispatEscrow.State state) = escrow.pools(job);
        require(state == DispatEscrow.State.Cancelled && balance == REWARD, "sponsor funding is not refundable");
        require(
            escrow.contributions(job, client) == CLIENT_CONTRIBUTION
                && escrow.contributions(job, SPONSOR) == SPONSOR_CONTRIBUTION,
            "sponsor shares changed"
        );
        assertTimeoutPool(job, 0, false);
        require(
            stake.pots(job) == silenceDebit && stake.totalCredits() == 0 && escrow.totalCredits() == 0,
            "hold paid compensation early"
        );
        require(NATIVE_BURN.balance == beforeBurn && stake.totalBurned() == 0, "hold burned funds early");
        warp(SHORTEST_LIFETIME);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.expire(job);
        require(stake.pots(job) == silenceDebit, "expiry changed the existing hold");

        uint256 bond = 5 * market.jurorFee(job);
        uint64 deadline = EARLY_CUTOFF_TICK + market.getJob(job).spec.challengeWindow;
        warp(deadline - 1);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.finalize(job);
        vm.deal(FIRST_MINER, bond);
        vm.prank(FIRST_MINER);
        vm.expectRevert(DispatMarketplace.Unauthorized.selector);
        market.challenge{value: bond}(job);
        vm.deal(SECOND_MINER, bond);
        vm.prank(SECOND_MINER);
        vm.expectRevert(DispatMarketplace.Unfunded.selector);
        market.challenge{value: bond - 1}(job);
        vm.deal(OBSERVER, bond);
        vm.prank(OBSERVER);
        vm.expectRevert(DispatMarketplace.Unfunded.selector);
        market.challenge{value: bond - 1}(job);
        warp(deadline);
        vm.prank(SECOND_MINER);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.challenge{value: bond}(job);
        vm.prank(OBSERVER);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.challenge{value: bond}(job);
        require(
            stake.pots(job) == silenceDebit && stake.totalCredits() == 0 && escrow.totalCredits() == 0,
            "challenge moved held funds"
        );
        require(NATIVE_BURN.balance == beforeBurn && stake.totalBurned() == 0, "challenge burned funds");
        conservesVault();
    }

    function earlyPair() private returns (bytes32 job) {
        job = openWithSponsor();
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        admitAt(job, FIRST_MINER, FIRST_ACTIVATION_TICK, false);
        admitAt(job, SECOND_MINER, FIRST_ACTIVATION_TICK, false);
        warp(EARLY_QUORUM_TICK - 1);
        commit(job, FIRST_MINER);
        warp(EARLY_QUORUM_TICK);
        commit(job, SECOND_MINER);
    }

    function admitAt(bytes32 job, address miner, uint64 tick, bool replacement) private {
        warp(tick);
        claim(job, miner, replacement);
        activate(job, miner, readiness(INITIAL_GENERATION, tick + 1, replacement));
    }

    function openWithSponsor() private returns (bytes32 job) {
        MarketTypes.JobSpec memory jobSpec = spec(PAIR, SHORTEST_LIFETIME);
        vm.prank(client);
        job = market.openJob{value: CLIENT_CONTRIBUTION}(jobSpec);
        DispatEscrow escrow = market.escrow();
        vm.deal(SPONSOR, SPONSOR_CONTRIBUTION);
        vm.prank(SPONSOR);
        escrow.fund{value: SPONSOR_CONTRIBUTION}(job);
        require(escrow.isFunded(job), "sponsors did not fully fund job");
    }

    function assertCommitted(bytes32 job, address miner, uint256 amount) private view {
        require(market.getAssignment(job, miner).phase == Verification.Phase.Committed, "commitment phase changed");
        require(market.locks(job, miner) == amount, "commitment market lock changed");
        position(job, miner, DispatStake.ExecutionPositionState.Committed, amount);
    }

    function assertRetired(bytes32 job, address miner, uint256 expectedFree) private view {
        require(market.getAssignment(job, miner).phase == Verification.Phase.TimedOut, "assignment did not time out");
        require(market.locks(job, miner) == 0 && stake.free(miner) == expectedFree, "wrong lock retirement");
        position(job, miner, DispatStake.ExecutionPositionState.Retired, 0);
    }

    function assertOpenQuorum(bytes32 job, address second, uint64 quorumTick, uint256 activeCount) private view {
        require(market.getJob(job).status == DispatMarketplace.Status.Open, "individual timeout closed job");
        require(market.escrow().isFunded(job) && market.jury().reservations(job) > 0, "open job lost collateral");
        assertQuorumHistory(job, second, quorumTick, activeCount);
    }

    function assertExpired(bytes32 job, address second, uint64 quorumTick) private view {
        require(market.getJob(job).status == DispatMarketplace.Status.Expired, "job did not expire");
        require(market.jury().reservations(job) == 0, "expiry retained jury reservation");
        assertQuorumHistory(job, second, quorumTick, 0);
        assertTimeoutPool(job, 0, true);
    }

    function assertQuorumHistory(bytes32 job, address second, uint64 quorumTick, uint256 activeCount) private view {
        (address[] memory active, address[] memory committed, bool closed) = market.getRound(job);
        require(closed && active.length == activeCount && committed.length == PAIR, "wrong quorum roster size");
        require(committed[0] == FIRST_MINER && committed[1] == second, "commitment order changed");
        if (activeCount == 1) require(active[0] == second, "timeout removed the wrong active miner");
        require(market.getBondedAdmission(job, FIRST_MINER).quorumAt == START_UTC + quorumTick, "quorum time changed");
        require(market.getJob(job).result == bytes32(0) && !market.silenced(job), "unexpected silence settlement");
        require(market.jury().getCase(job).phase == DispatJury.Phase.None, "unexpected challenge case");
    }

    function assertTimeoutPool(bytes32 job, uint256 principal, bool finalized) private view {
        (uint256 outstanding, bool isFinal) = stake.timeoutPools(job);
        require(outstanding == principal && isFinal == finalized, "wrong timeout principal or finality");
    }

    function assertOtherAttempt(bytes32 other, uint256 otherJuryReserve) private view {
        assertCommitted(other, FIRST_MINER, PAIR_FIRST_LOCK);
        require(stake.locked(FIRST_MINER) == PAIR_FIRST_LOCK, "other attempt wallet lock changed");
        require(market.jury().reservations(other) == otherJuryReserve, "other attempt jury reserve changed");
        require(market.escrow().isFunded(other), "other attempt escrow changed");
        assertTimeoutPool(other, PRECOMMIT_CHARGE, false);
    }

    function assertFailedBurnRollsBackExpiry(bytes32 job, uint256 beforeBurn) private {
        uint256 vaultBefore = address(stake).balance;
        bytes memory originalBurnCode = NATIVE_BURN.code;
        silenceVm.etch(NATIVE_BURN, type(AllSilentRejectsPoolBurn).runtimeCode);
        vm.expectRevert(DispatStake.TransferFailed.selector);
        market.expire(job);
        silenceVm.etch(NATIVE_BURN, originalBurnCode);
        assertOpenQuorum(job, REPLACEMENT_MINER, LAST_QUORUM_TICK, 1);
        assertCommitted(job, REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        assertTimeoutPool(job, PRECOMMIT_CHARGE, false);
        require(stake.totalTimeoutHeld() == 2 * PRECOMMIT_CHARGE, "failed close consumed principal");
        require(address(stake).balance == vaultBefore, "failed close spent vault funds");
        assertBurn(beforeBurn, SILENCE_FEE);
    }

    function assertBurn(uint256 beforeBurn, uint256 amount) private view {
        require(NATIVE_BURN.balance == beforeBurn + amount && stake.totalBurned() == amount, "wrong native burn");
        require(stake.totalPots() == 0 && stake.totalCredits() == 0, "unexpected stake payment or held ordinary pot");
        require(market.escrow().totalCredits() == 0, "unexpected escrow payment");
        conservesVault();
    }

    function refundSponsors(bytes32 job) private {
        DispatEscrow escrow = market.escrow();
        (,, uint256 balance, DispatEscrow.State state) = escrow.pools(job);
        require(state == DispatEscrow.State.Cancelled && balance == REWARD, "wrong refundable escrow");
        require(escrow.contributions(job, SPONSOR) == SPONSOR_CONTRIBUTION, "sponsor deposit changed");
        require(escrow.contributions(job, client) == CLIENT_CONTRIBUTION, "client deposit changed");
        withdrawRefund(escrow, job, SPONSOR, SPONSOR_CONTRIBUTION);
        withdrawRefund(escrow, job, client, CLIENT_CONTRIBUTION);
        require(escrow.contributed(job) == 0, "refunded principal remains");
        vm.prank(SPONSOR);
        vm.expectRevert(DispatEscrow.NoCredit.selector);
        escrow.refund(job);
    }

    function withdrawRefund(DispatEscrow escrow, bytes32 job, address account, uint256 amount) private {
        vm.prank(account);
        escrow.refund(job);
        require(escrow.credits(account) == amount, "refund credit differs from deposit");
        uint256 beforeBalance = account.balance;
        vm.prank(account);
        escrow.withdraw(payable(account));
        require(account.balance == beforeBalance + amount && escrow.credits(account) == 0, "wrong withdrawn refund");
    }

    function assertCannotReplay(bytes32 job, uint256 beforeBurn, uint256 expected) private {
        vm.expectRevert();
        market.expire(job);
        vm.expectRevert();
        market.timeoutAssignment(job, FIRST_MINER);
        vm.prank(client);
        vm.expectRevert();
        market.cancel(job);
        assertTimeoutPool(job, 0, true);
        assertBurn(beforeBurn, expected);
    }

    function assertStakeEvents(
        bytes32 job,
        NativeAdmissionVm.Log[] memory logs,
        uint256 expectedRetirements,
        bool expectedAllocation,
        uint256 expectedPrincipal
    ) private view {
        uint256 retirements;
        bool allocated;
        for (uint256 i; i < logs.length; ++i) {
            NativeAdmissionVm.Log memory row = logs[i];
            if (row.emitter != address(stake) || row.topics.length < 2 || row.topics[1] != job) continue;
            if (row.topics[0] == RETIREMENT_TOPIC) {
                (uint256 gross, uint256 debit) = abi.decode(row.data, (uint256, uint256));
                require(
                    (gross == PAIR_FIRST_LOCK || gross == PAIR_SECOND_LOCK) && debit == SILENCE_FEE,
                    "wrong ordinary fee"
                );
                ++retirements;
            } else if (row.topics[0] == ALLOCATION_TOPIC) {
                (uint256 principal, uint256 burned) = abi.decode(row.data, (uint256, uint256));
                require(!allocated && principal == expectedPrincipal && burned == principal, "wrong pre-commit burn");
                allocated = true;
            }
        }
        require(retirements == expectedRetirements && allocated == expectedAllocation, "wrong scoped accounting events");
    }
}
