// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatBondedAdmissionV1 as Admission} from "../src/v1/DispatBondedAdmissionV1.sol";
import {NativeAdmissionVm, NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

contract NativeBondedTimelineTest is NativeBondedAdmissionFixture {
    uint64 private constant FIRST_ACTIVATION_TICK = OPENING_LEAD;
    uint64 private constant FIRST_COMMITMENT_TICK = FIRST_ACTIVATION_TICK + EXECUTION_SPAN - 1;
    uint64 private constant LAST_ORIGINAL_TICK = FIRST_COMMITMENT_TICK + ORIGINAL_LAG;
    uint64 private constant ORIGINAL_DEADLINE_TICK = LAST_ORIGINAL_TICK + EXECUTION_SPAN;
    uint64 private constant LAST_REPLACEMENT_TICK = ORIGINAL_DEADLINE_TICK + REPLACEMENT_INCLUSION;
    uint64 private constant ADMISSION_CUTOFF_TICK = FIRST_COMMITMENT_TICK + PAIRING_SPAN;
    uint64 private constant LAST_REPLACEMENT_COMMITMENT_TICK = LAST_REPLACEMENT_TICK + EXECUTION_SPAN - 1;
    uint64 private constant EARLY_QUORUM_TICK = 230;
    uint64 private constant EARLY_REVEAL_CUTOFF_TICK = EARLY_QUORUM_TICK + QUORUM_CONFIRMATION + TASK_DISCLOSURE;
    uint256 private constant TIMEOUT_DEBIT = 0.05 ether;
    bytes32 private constant POOL_FROZEN_TOPIC = keccak256("PoolFrozen(bytes32,uint256)");

    function testNativeOpeningAndFirstActivationRespectTheirDistinctExactBounds() external {
        MarketTypes.JobSpec memory tooShort = spec(2, SHORTEST_LIFETIME - 1);
        uint256 clientBefore = client.balance;
        vm.prank(client);
        vm.expectRevert(Admission.InvalidJob.selector);
        market.openJob{value: REWARD}(tooShort);
        require(client.balance == clientBefore, "refused opening retained funding");

        bytes32 exact = open(2, SHORTEST_LIFETIME);
        bytes32 late = open(2, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        claim(exact, FIRST_MINER, false);
        claim(late, SECOND_MINER, false);
        require(
            market.getAssignment(exact, FIRST_MINER).deadline == START_UTC + FIRST_ACTIVATION_TICK + 1,
            "claim excludes last start"
        );
        Admission.Readiness memory ready = readiness(INITIAL_GENERATION, FIRST_ACTIVATION_TICK + 100, false);
        warp(FIRST_ACTIVATION_TICK);
        activate(exact, FIRST_MINER, ready);
        require(
            market.getAssignment(exact, FIRST_MINER).deadline == START_UTC + FIRST_ACTIVATION_TICK + EXECUTION_SPAN,
            "inclusion shortened execution"
        );
        Admission.State memory terms = market.getBondedAdmission(exact, FIRST_MINER);
        require(
            terms.executionSeconds == EXECUTION_SPAN && terms.pairingSeconds == PAIRING_SPAN, "wrong derived durations"
        );
        warp(FIRST_ACTIVATION_TICK + 1);
        refuseActivation(late, SECOND_MINER, ready, sign(late, SECOND_MINER, ready, CLIENT_KEY));
        reservedWithoutSeat(late, SECOND_MINER);
        require(stake.free(SECOND_MINER) == PAIR_FIRST_LOCK, "late activation spent free stake");
        conservesVault();
    }

    function testNativeOriginalLagAndRemainingTrioRankAreRecomputedAtActivation() external {
        bytes32 job = open(3, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, TRIO_FIRST_LOCK);
        deposit(SECOND_MINER, TRIO_FIRST_LOCK);
        deposit(THIRD_MINER, TRIO_FIRST_LOCK);
        require(market.stakeFor(job, 0) == TRIO_FIRST_LOCK, "trio rank zero");
        require(
            market.stakeFor(job, 1) == TRIO_SECOND_LOCK && market.stakeFor(job, 2) == TRIO_THIRD_LOCK, "trio rank floor"
        );
        warp(FIRST_ACTIVATION_TICK);
        claim(job, FIRST_MINER, false);
        activate(job, FIRST_MINER, readiness(INITIAL_GENERATION, FIRST_ACTIVATION_TICK + 1, false));
        warp(FIRST_COMMITMENT_TICK);
        commit(job, FIRST_MINER);
        claim(job, SECOND_MINER, false);
        claim(job, THIRD_MINER, false);
        Admission.Readiness memory ready = readiness(INITIAL_GENERATION, LAST_ORIGINAL_TICK + 100, false);
        warp(LAST_ORIGINAL_TICK);
        activate(job, SECOND_MINER, ready);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Reserved, TRIO_SECOND_LOCK);
        require(stake.free(SECOND_MINER) == TRIO_FIRST_LOCK - TRIO_SECOND_LOCK, "reserved a rank already taken");
        warp(LAST_ORIGINAL_TICK + 1);
        refuseActivation(job, THIRD_MINER, ready, sign(job, THIRD_MINER, ready, CLIENT_KEY));
        require(
            market.getAssignment(job, THIRD_MINER).phase == Verification.Phase.Reserved,
            "late original took vacant seat"
        );
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Missing, 0);
        (address[] memory active, address[] memory order,) = market.getRound(job);
        require(active.length == 2 && order.length == 1, "original cutoff test needs a spare seat");
        conservesVault();
    }

    function testNativeReplacementRequiresCanonicalFirstCommitAfterPrecommitMiss() external {
        bytes32 job = open(2, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        deposit(REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        claim(job, SECOND_MINER, false);
        activate(job, SECOND_MINER, readiness(INITIAL_GENERATION, 100, false));
        warp(FIRST_ACTIVATION_TICK);
        claim(job, FIRST_MINER, false);
        activate(job, FIRST_MINER, readiness(INITIAL_GENERATION, FIRST_ACTIVATION_TICK + 1, false));
        warp(EXECUTION_SPAN);
        market.timeoutAssignment(job, SECOND_MINER);
        assertVacancyAndDebit(job, 1);
        warp(FIRST_COMMITMENT_TICK);
        vm.prank(REPLACEMENT_MINER);
        vm.expectRevert(Admission.NotReady.selector);
        market.claimBonded(job, PROPOSAL, true);
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Missing, 0);
        commit(job, FIRST_MINER);
        claim(job, REPLACEMENT_MINER, true);
        activate(job, REPLACEMENT_MINER, readiness(INITIAL_GENERATION, FIRST_COMMITMENT_TICK + 1, true));
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Reserved, PAIR_SECOND_LOCK);
        assertVacancyAndDebit(job, 0);
        conservesVault();
    }

    function testNativeLastReplacementKeepsItsFullWindowAndFreezesThePoolAtQuorum() external {
        bytes32 job = pairWithDueSecondMiner();
        deposit(REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        uint256 burnBefore = NATIVE_BURN.balance;
        uint256 creditBefore = stake.totalCredits();
        uint256 vaultBefore = address(stake).balance;
        warp(ORIGINAL_DEADLINE_TICK - 1);
        vm.expectRevert(Admission.NotReady.selector);
        market.timeoutAssignment(job, SECOND_MINER);
        warp(ORIGINAL_DEADLINE_TICK);
        vm.prank(REPLACEMENT_MINER);
        vm.expectRevert(Admission.NotReady.selector);
        market.claimBonded(job, PROPOSAL, true);
        require(market.getBondedAdmission(job, SECOND_MINER).vacancies == 0, "elapsed deadline invented vacancy");
        market.timeoutAssignment(job, SECOND_MINER);
        assertVacancyAndDebit(job, 1);
        require(stake.free(SECOND_MINER) == PAIR_SECOND_LOCK - TIMEOUT_DEBIT, "timeout returned wrong surplus");
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        vm.expectRevert();
        market.timeoutAssignment(job, SECOND_MINER);
        assertVacancyAndDebit(job, 1);

        warp(LAST_REPLACEMENT_TICK);
        claim(job, REPLACEMENT_MINER, true);
        activate(job, REPLACEMENT_MINER, readiness(INITIAL_GENERATION, LAST_REPLACEMENT_TICK + 1, true));
        require(
            market.getAssignment(job, REPLACEMENT_MINER).deadline == START_UTC + LAST_REPLACEMENT_COMMITMENT_TICK + 1,
            "pairing cutoff shortened replacement"
        );
        warp(ADMISSION_CUTOFF_TICK);
        require(!market.isDisclosable(job), "admission cutoff disclosed incomplete quorum");
        require(market.getBondedAdmission(job, REPLACEMENT_MINER).quorumAt == 0, "admission cutoff froze quorum");
        warp(LAST_REPLACEMENT_COMMITMENT_TICK);
        vm.recordLogs();
        commit(job, REPLACEMENT_MINER);
        requireSinglePoolFreeze(job, vm.getRecordedLogs());
        (, address[] memory order, bool closed) = market.getRound(job);
        require(
            closed && order.length == 2 && order[0] == FIRST_MINER && order[1] == REPLACEMENT_MINER,
            "wrong frozen quorum"
        );
        Admission.State memory state = market.getBondedAdmission(job, REPLACEMENT_MINER);
        require(state.firstCommitAt == START_UTC + FIRST_COMMITMENT_TICK, "first commitment moved");
        require(state.quorumAt == START_UTC + LAST_REPLACEMENT_COMMITMENT_TICK, "quorum did not freeze at append");
        require(
            state.revealCutoff == START_UTC + SHORTEST_LIFETIME - ACCEPTANCE,
            "latest reveal cutoff lost acceptance minute"
        );
        require(
            stake.totalCredits() == creditBefore && NATIVE_BURN.balance == burnBefore,
            "quorum settled timeout money early"
        );
        require(address(stake).balance == vaultBefore, "quorum moved vault principal");
        assertVacancyAndDebit(job, 0);
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_SECOND_LOCK);
        conservesVault();
    }

    function testNativeReplacementClaimExpiresAtAdmissionCutoff() external {
        bytes32 job = pairWithDueSecondMiner();
        deposit(REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        warp(ORIGINAL_DEADLINE_TICK);
        market.timeoutAssignment(job, SECOND_MINER);
        warp(LAST_REPLACEMENT_TICK);
        claim(job, REPLACEMENT_MINER, true);
        require(
            market.getAssignment(job, REPLACEMENT_MINER).deadline == START_UTC + ADMISSION_CUTOFF_TICK,
            "wrong replacement claim cutoff"
        );
        Admission.Readiness memory ready = readiness(INITIAL_GENERATION, ADMISSION_CUTOFF_TICK + 1, true);
        warp(ADMISSION_CUTOFF_TICK);
        refuseActivation(job, REPLACEMENT_MINER, ready, sign(job, REPLACEMENT_MINER, ready, CLIENT_KEY));
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Missing, 0);
        assertVacancyAndDebit(job, 1);
        require(stake.free(REPLACEMENT_MINER) == PAIR_SECOND_LOCK, "cutoff consumed reserve");
        conservesVault();
    }

    function testNativeEarlyQuorumAnchorsTheRevealCutoffToTheFinalCommitment() external {
        bytes32 job = open(2, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        warp(FIRST_ACTIVATION_TICK);
        claim(job, FIRST_MINER, false);
        claim(job, SECOND_MINER, false);
        Admission.Readiness memory ready = readiness(INITIAL_GENERATION, FIRST_ACTIVATION_TICK + 1, false);
        activate(job, FIRST_MINER, ready);
        activate(job, SECOND_MINER, ready);
        warp(EARLY_QUORUM_TICK - 1);
        commit(job, FIRST_MINER);
        require(!market.isDisclosable(job), "first commitment allowed disclosure");
        vm.prank(FIRST_MINER);
        vm.expectRevert(Admission.NotReady.selector);
        market.reveal(job, DIGEST, SALT);
        warp(EARLY_QUORUM_TICK);
        commit(job, SECOND_MINER);
        require(market.isDisclosable(job), "atomic quorum did not permit reveal");
        warp(EARLY_REVEAL_CUTOFF_TICK - 1);
        vm.prank(client);
        market.seal(job);
        require(
            market.getBondedAdmission(job, FIRST_MINER).revealCutoff == START_UTC + EARLY_REVEAL_CUTOFF_TICK,
            "later seal moved cutoff"
        );
        vm.expectRevert(Admission.NotReady.selector);
        market.timeoutAssignment(job, FIRST_MINER);
        vm.prank(FIRST_MINER);
        market.reveal(job, DIGEST, SALT);
        require(
            market.getAssignment(job, FIRST_MINER).phase == Verification.Phase.Revealed, "valid last-tick reveal failed"
        );
        warp(EARLY_REVEAL_CUTOFF_TICK);
        require(!market.isDisclosable(job), "cutoff still allows disclosure");
        vm.prank(SECOND_MINER);
        vm.expectRevert(Admission.NotReady.selector);
        market.reveal(job, DIGEST, SALT);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_SECOND_LOCK);
        conservesVault();
    }

    function pairWithDueSecondMiner() private returns (bytes32 job) {
        job = open(2, SHORTEST_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_SECOND_LOCK);
        warp(FIRST_ACTIVATION_TICK);
        claim(job, FIRST_MINER, false);
        activate(job, FIRST_MINER, readiness(INITIAL_GENERATION, FIRST_ACTIVATION_TICK + 1, false));
        warp(FIRST_COMMITMENT_TICK);
        commit(job, FIRST_MINER);
        warp(LAST_ORIGINAL_TICK);
        claim(job, SECOND_MINER, false);
        activate(job, SECOND_MINER, readiness(INITIAL_GENERATION, LAST_ORIGINAL_TICK + 1, false));
        require(
            market.getAssignment(job, SECOND_MINER).deadline == START_UTC + ORIGINAL_DEADLINE_TICK, "original deadline"
        );
    }

    function assertVacancyAndDebit(bytes32 job, uint8 count) private view {
        require(market.getBondedAdmission(job, SECOND_MINER).vacancies == count, "wrong original vacancy count");
        (uint256 pool, bool finalized) = stake.timeoutPools(job);
        require(
            pool == TIMEOUT_DEBIT && !finalized && stake.totalTimeoutHeld() == TIMEOUT_DEBIT,
            "wrong held pool principal"
        );
    }

    function requireSinglePoolFreeze(bytes32 job, NativeAdmissionVm.Log[] memory logs) private view {
        uint256 freezes;
        for (uint256 i; i < logs.length; ++i) {
            NativeAdmissionVm.Log memory row = logs[i];
            if (row.emitter == address(market) && row.topics.length > 1 && row.topics[0] == POOL_FROZEN_TOPIC) {
                require(row.topics[1] == job && abi.decode(row.data, (uint256)) == TIMEOUT_DEBIT, "wrong frozen pool");
                ++freezes;
            }
        }
        require(freezes == 1, "canonical final commitment did not emit one freeze");
    }
}
