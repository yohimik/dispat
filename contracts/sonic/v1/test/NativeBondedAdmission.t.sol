// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {DispatBondedAdmissionV1 as Admission} from "../src/v1/DispatBondedAdmissionV1.sol";
import {NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

contract NativeBondedAdmissionTest is NativeBondedAdmissionFixture {
    function testNativeReadinessBindsTheExactLiveClaimAndItsMiner() external {
        bytes32 job = open(2, LONG_LIFETIME);
        bytes32 foreignJob = open(2, LONG_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        claim(job, FIRST_MINER, false);
        claim(job, SECOND_MINER, false);
        claim(foreignJob, FIRST_MINER, false);
        Admission.Readiness memory ready = readiness(INITIAL_GENERATION, 100, false);
        bytes memory signature = sign(job, FIRST_MINER, ready, CLIENT_KEY);
        reservedWithoutSeat(job, FIRST_MINER);
        reservedWithoutSeat(foreignJob, FIRST_MINER);

        vm.prank(client);
        vm.expectRevert();
        market.confirm(job, FIRST_MINER);
        refuseActivation(job, client, ready, signature);
        refuseActivation(job, SECOND_MINER, ready, signature);
        refuseActivation(foreignJob, FIRST_MINER, ready, signature);
        refuseActivation(job, FIRST_MINER, ready, sign(job, FIRST_MINER, ready, FOREIGN_KEY));

        ready.approval = keccak256("other approval");
        refuseActivation(job, FIRST_MINER, ready, signature);
        ready.approval = APPROVAL;
        ready.inputs = keccak256("other inputs");
        refuseActivation(job, FIRST_MINER, ready, signature);
        ready.inputs = bytes32(0);
        refuseActivation(job, FIRST_MINER, ready, sign(job, FIRST_MINER, ready, CLIENT_KEY));
        ready.inputs = INPUTS;
        ready.proposal = keccak256("other proposal");
        refuseActivation(job, FIRST_MINER, ready, sign(job, FIRST_MINER, ready, CLIENT_KEY));
        ready.proposal = PROPOSAL;
        ready.replacement = true;
        refuseActivation(job, FIRST_MINER, ready, sign(job, FIRST_MINER, ready, CLIENT_KEY));
        ready.replacement = false;

        reservedWithoutSeat(job, FIRST_MINER);
        reservedWithoutSeat(job, SECOND_MINER);
        reservedWithoutSeat(foreignJob, FIRST_MINER);
        require(
            stake.free(FIRST_MINER) == PAIR_FIRST_LOCK && stake.free(SECOND_MINER) == PAIR_FIRST_LOCK,
            "readiness charged stake"
        );
        require(stake.totalTimeoutHeld() == 0, "claim booked a timeout");

        warp(42);
        vm.prank(FIRST_MINER);
        market.activateBonded(job, ready, signature);
        Verification.Assignment memory assignment = market.getAssignment(job, FIRST_MINER);
        require(assignment.phase == Verification.Phase.Executing, "signed readiness did not activate");
        require(assignment.deadline == START_UTC + 42 + EXECUTION_SPAN, "deadline did not start at inclusion");
        refuseActivation(job, FIRST_MINER, ready, signature);
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Reserved, PAIR_FIRST_LOCK);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Missing, 0);
        reservedWithoutSeat(foreignJob, FIRST_MINER);
        conservesVault();
    }

    function testNativeAuthorizationAndClaimExpireAtTheirExactTicks() external {
        bytes32 authJob = open(2, LONG_LIFETIME);
        bytes32 claimJob = open(2, LONG_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        claim(authJob, FIRST_MINER, false);
        claim(claimJob, SECOND_MINER, false);
        Admission.Readiness memory auth = readiness(INITIAL_GENERATION, 60, false);
        warp(60);
        refuseActivation(authJob, FIRST_MINER, auth, sign(authJob, FIRST_MINER, auth, CLIENT_KEY));
        reservedWithoutSeat(authJob, FIRST_MINER);
        activate(authJob, FIRST_MINER, readiness(INITIAL_GENERATION, 61, false));

        uint64 leaseTick = market.RESERVATION_SECONDS();
        Admission.Readiness memory prior = readiness(INITIAL_GENERATION, leaseTick + 100, false);
        bytes memory staleSignature = sign(claimJob, SECOND_MINER, prior, CLIENT_KEY);
        warp(leaseTick);
        refuseActivation(claimJob, SECOND_MINER, prior, staleSignature);
        reservedWithoutSeat(claimJob, SECOND_MINER);
        claim(claimJob, SECOND_MINER, false);
        refuseActivation(claimJob, SECOND_MINER, prior, staleSignature);
        require(stake.free(SECOND_MINER) == PAIR_FIRST_LOCK, "old claim consumed collateral");
        activate(claimJob, SECOND_MINER, readiness(NEXT_GENERATION, leaseTick + 100, false));
        position(claimJob, SECOND_MINER, DispatStake.ExecutionPositionState.Reserved, PAIR_FIRST_LOCK);
        conservesVault();
    }

    function testNativeReleasedClaimCannotStillActivateOrDebitTheReclaimedGeneration() external {
        bytes32 job = open(2, LONG_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        claim(job, FIRST_MINER, false);
        Admission.Readiness memory stale = readiness(INITIAL_GENERATION, 400, false);
        bytes memory staleSignature = sign(job, FIRST_MINER, stale, CLIENT_KEY);
        vm.prank(FIRST_MINER);
        market.releaseClaim(job);
        require(market.getAssignment(job, FIRST_MINER).phase == Verification.Phase.Missing, "release kept reservation");
        refuseActivation(job, FIRST_MINER, stale, staleSignature);
        warp(EXECUTION_SPAN);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        market.timeoutAssignment(job, FIRST_MINER);
        require(
            stake.free(FIRST_MINER) == PAIR_FIRST_LOCK && stake.totalTimeoutHeld() == 0,
            "claim without readiness charged stake"
        );

        claim(job, FIRST_MINER, false);
        require(
            market.getBondedAdmission(job, FIRST_MINER).claimGeneration == NEXT_GENERATION, "claim generation reused"
        );
        refuseActivation(job, FIRST_MINER, stale, staleSignature);
        reservedWithoutSeat(job, FIRST_MINER);
        activate(job, FIRST_MINER, readiness(NEXT_GENERATION, 400, false));
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Reserved, PAIR_FIRST_LOCK);
        vm.prank(FIRST_MINER);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.requestWithdraw(PAIR_FIRST_LOCK);
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Reserved, PAIR_FIRST_LOCK);
        conservesVault();
    }

    function testNativeClaimChecksHighestRemainingRankAndActivationRechecksFree() external {
        bytes32 first = open(2, LONG_LIFETIME);
        bytes32 second = open(2, LONG_LIFETIME);
        require(
            market.stakeFor(first, 0) == PAIR_FIRST_LOCK && market.stakeFor(first, 1) == PAIR_SECOND_LOCK, "pair floor"
        );
        deposit(FIRST_MINER, PAIR_SECOND_LOCK);
        vm.prank(FIRST_MINER);
        vm.expectRevert();
        market.claimBonded(first, PROPOSAL, false);
        require(
            market.getAssignment(first, FIRST_MINER).phase == Verification.Phase.Missing, "underfunded claim exists"
        );
        deposit(FIRST_MINER, PAIR_FIRST_LOCK - PAIR_SECOND_LOCK);
        claim(first, FIRST_MINER, false);
        claim(second, FIRST_MINER, false);
        reservedWithoutSeat(first, FIRST_MINER);
        reservedWithoutSeat(second, FIRST_MINER);
        require(stake.free(FIRST_MINER) == PAIR_FIRST_LOCK, "claims held funds");

        Admission.Readiness memory ready = readiness(INITIAL_GENERATION, 100, false);
        activate(second, FIRST_MINER, ready);
        refuseActivation(first, FIRST_MINER, ready, sign(first, FIRST_MINER, ready, CLIENT_KEY));
        reservedWithoutSeat(first, FIRST_MINER);
        position(second, FIRST_MINER, DispatStake.ExecutionPositionState.Reserved, PAIR_FIRST_LOCK);
        require(stake.free(FIRST_MINER) == 0 && stake.locked(FIRST_MINER) == 0, "activation double-counted stake");
        conservesVault();
    }

    function testNativeCommitConvertsTheExactTagAtItsAppendRankWithNoFreeStake() external {
        bytes32 first = open(2, LONG_LIFETIME);
        bytes32 second = open(2, LONG_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK * 2);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        Admission.Readiness memory ready = readiness(INITIAL_GENERATION, 100, false);
        claim(first, FIRST_MINER, false);
        activate(first, FIRST_MINER, ready);
        claim(second, FIRST_MINER, false);
        activate(second, FIRST_MINER, ready);
        claim(first, SECOND_MINER, false);
        activate(first, SECOND_MINER, ready);
        require(stake.free(FIRST_MINER) == 0, "first miner still has free stake");
        uint256 vaultBefore = address(stake).balance;
        uint256 burnBefore = NATIVE_BURN.balance;
        commit(first, SECOND_MINER);
        position(first, SECOND_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        position(first, FIRST_MINER, DispatStake.ExecutionPositionState.Reserved, PAIR_FIRST_LOCK);
        commit(first, FIRST_MINER);
        position(first, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_SECOND_LOCK);
        position(second, FIRST_MINER, DispatStake.ExecutionPositionState.Reserved, PAIR_FIRST_LOCK);
        require(stake.free(FIRST_MINER) == PAIR_FIRST_LOCK - PAIR_SECOND_LOCK, "rank surplus not returned");
        require(stake.locked(FIRST_MINER) == PAIR_SECOND_LOCK, "wrong first job lock");
        require(market.locks(first, FIRST_MINER) == PAIR_SECOND_LOCK, "market lock differs from vault");
        (, address[] memory order, bool closed) = market.getRound(first);
        require(
            closed && order.length == 2 && order[0] == SECOND_MINER && order[1] == FIRST_MINER, "wrong quorum order"
        );
        require(NATIVE_BURN.balance == burnBefore && stake.totalTimeoutHeld() == 0, "quorum moved timeout principal");

        commit(second, FIRST_MINER);
        position(second, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        position(first, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_SECOND_LOCK);
        require(stake.free(FIRST_MINER) == PAIR_FIRST_LOCK - PAIR_SECOND_LOCK, "second tag spent free collateral");
        require(stake.locked(FIRST_MINER) == PAIR_FIRST_LOCK + PAIR_SECOND_LOCK, "pooled miner locks differ");
        require(address(stake).balance == vaultBefore, "commitment changed vault principal");
        conservesVault();
    }
}
