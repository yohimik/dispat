// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace} from "../src/DispatMarketplace.sol";
import {ReputationHistory} from "../src/DispatMiners.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {NativeAdmissionVm, NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

interface NativeDisagreementJuryVm {
    function setBlockhash(uint256 height, bytes32 hash) external;
    function getBlockTimestamp() external view returns (uint256);
}

contract NativeBondedDisagreementJuryTest is NativeBondedAdmissionFixture {
    NativeDisagreementJuryVm private constant juryVm =
        NativeDisagreementJuryVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint8 private constant PAIR = 2;
    uint8 private constant TRIO = 3;
    uint8 private constant ROUND = 0;
    uint256 private constant PANEL_SIZE = 5;
    uint256 private constant MAJORITY = 3;
    uint256 private constant NEUTRAL_VOTES = 4;
    uint64 private constant COMMIT_TICK = 230;
    uint64 private constant TIMEOUT_TICK = OPENING_LEAD + EXECUTION_SPAN;
    uint64 private constant REPLACEMENT_TICK = TIMEOUT_TICK + 1;
    uint256 private constant FEE = 0.1 ether;
    uint256 private constant ABSENCE_FEE = 3 * FEE;
    uint256 private constant SEAT_BOND = 11 * FEE;
    uint256 private constant NEUTRAL_CHARGE = 0.25 ether;
    uint256 private constant PRINCIPAL = 0.05 ether;
    uint256 private constant CLIENT_AMOUNT = 0.75 ether;
    uint256 private constant SPONSOR_AMOUNT = REWARD - CLIENT_AMOUNT;
    uint160 private constant FIRST_SEAT = 0x3000;
    address private constant SPONSOR = address(0x5150);
    address private constant OBSERVER = address(0x105);
    bytes32 private constant OTHER = keccak256("another disclosed result");
    bytes32 private constant UNCLAIMED = keccak256("no miner disclosed this verdict");
    bytes32 private constant SEED = keccak256("disagreement jury");
    bytes32 private constant NONE = bytes32(0);
    bytes32 private constant ALLOCATION_TOPIC = keccak256("ExecutionTimeoutAllocated(bytes32,uint256,uint256)");

    function testNativeDisagreementPairPaysVerdictAndBurnsOnlyTheCasePool() external {
        (bytes32 job, bytes32 other) = pairWithReplacement();
        startCase(job, PRINCIPAL);
        DispatJury jury = market.jury();
        seat(job, PANEL_SIZE);
        rule(job, [OTHER, OTHER, OTHER, DIGEST, jury.NO_INPUTS()], PRINCIPAL);
        resolve(job, OTHER, true, false, PRINCIPAL);

        requirePaid(job, OTHER);
        DispatEscrow escrow = market.escrow();
        require(escrow.credits(REPLACEMENT_MINER) == 0.715 ether + 2 wei, "winner did not take first rank");
        require(escrow.credits(FIRST_MINER) == 0 && escrow.credits(TREASURY) == 0.385 ether, "wrong partial payout");
        refund(job, 0.3375 ether - 1 wei, 0.5625 ether + 1 wei);
        requireRetired(job, FIRST_MINER, PAIR_FIRST_LOCK, 0);
        requireRetired(job, REPLACEMENT_MINER, 0, PAIR_SECOND_LOCK);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        require(stake.free(SECOND_MINER) == PAIR_FIRST_LOCK - PRINCIPAL, "original timeout debit changed");
        position(other, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        require(market.locks(other, FIRST_MINER) == PAIR_FIRST_LOCK, "other job lock cleared");
        require(escrow.isFunded(other) && jury.reservations(other) != 0, "other job funding changed");
        requireReputation(REPLACEMENT_MINER, 1, 0);
        requireReputation(FIRST_MINER, 0, 1);
        requireReputation(SECOND_MINER, 0, 1);
        requireJurorMajority();
        requireFinal(job, PAIR_FIRST_LOCK + 2 * ABSENCE_FEE - MAJORITY * FEE + PRINCIPAL, MAJORITY * FEE);
    }

    function testNativeDisagreementTrioCompactsWinnersInCommitmentOrderAndRefundsProRata() external {
        bytes32 job = conflictingTrio();
        startCase(job, 0);
        seat(job, PANEL_SIZE);
        rule(job, [DIGEST, DIGEST, DIGEST, DIGEST, DIGEST], 0);
        resolve(job, DIGEST, true, false, 0);

        requirePaid(job, DIGEST);
        DispatEscrow escrow = market.escrow();
        require(escrow.credits(THIRD_MINER) == 0.52 ether + 2 wei, "earlier commitment did not take first rank");
        require(escrow.credits(FIRST_MINER) == 0.455 ether, "later commitment did not take second rank");
        require(escrow.credits(SECOND_MINER) == 0 && escrow.credits(TREASURY) == 0.525 ether, "wrong third share");
        refund(job, 0.1875 ether - 1 wei, 0.3125 ether + 1 wei);
        requireRetired(job, SECOND_MINER, 0, 0);
        requireRetired(job, THIRD_MINER, 0, TRIO_FIRST_LOCK);
        requireRetired(job, FIRST_MINER, 0, TRIO_FIRST_LOCK);
        requireReputation(SECOND_MINER, 0, 1);
        requireReputation(THIRD_MINER, 1, 0);
        requireReputation(FIRST_MINER, 1, 0);
        for (uint256 index; index < PANEL_SIZE; ++index) {
            requireSeat(index, FEE, SEAT_BOND);
        }
        requireFinal(job, TRIO_FIRST_LOCK - PANEL_SIZE * FEE, PANEL_SIZE * FEE);
    }

    function testNativeDisagreementNoMajorityChargesDisclosersAndPaysOnlyRevealedJurors() external {
        bytes32 job = conflictingPair();
        startCase(job, 0);
        seat(job, PANEL_SIZE);
        rule(job, [DIGEST, DIGEST, OTHER, OTHER, NONE], 0);
        resolve(job, NONE, false, false, 0);

        requireCancelled(job);
        requireRetired(job, FIRST_MINER, 0, PAIR_FIRST_LOCK - NEUTRAL_CHARGE);
        requireRetired(job, SECOND_MINER, 0, PAIR_FIRST_LOCK - NEUTRAL_CHARGE);
        requireReputation(FIRST_MINER, 0, 0);
        requireReputation(SECOND_MINER, 0, 0);
        for (uint256 index; index < NEUTRAL_VOTES; ++index) {
            requireSeat(index, FEE, SEAT_BOND);
        }
        requireSeat(4, 0, SEAT_BOND - ABSENCE_FEE);
        requireFinal(job, PANEL_SIZE * FEE + ABSENCE_FEE - NEUTRAL_VOTES * FEE, NEUTRAL_VOTES * FEE);
    }

    function testNativeDisagreementUnseatedRefundsSponsorsAndReturnsEveryLock() external {
        bytes32 job = conflictingPair();
        startCase(job, 0);
        seat(job, 1);
        resolve(job, NONE, false, true, 0);

        requireCancelled(job);
        requireRetired(job, FIRST_MINER, 0, PAIR_FIRST_LOCK);
        requireRetired(job, SECOND_MINER, 0, PAIR_FIRST_LOCK);
        requireReputation(FIRST_MINER, 0, 0);
        requireReputation(SECOND_MINER, 0, 0);
        requireSeat(0, 0, SEAT_BOND);
        requireFinal(job, 0, 0);
    }

    function testNativeDisagreementVerdictNoMinerDisclosedSlashesBothAndRefundsSponsors() external {
        bytes32 job = conflictingPair();
        startCase(job, 0);
        seat(job, PANEL_SIZE);
        rule(job, [UNCLAIMED, UNCLAIMED, UNCLAIMED, DIGEST, NONE], 0);
        resolve(job, UNCLAIMED, true, false, 0);

        requireCancelled(job);
        requireRetired(job, FIRST_MINER, 0, 0);
        requireRetired(job, SECOND_MINER, 0, PAIR_FIRST_LOCK - PAIR_SECOND_LOCK);
        requireReputation(FIRST_MINER, 0, 1);
        requireReputation(SECOND_MINER, 0, 1);
        requireJurorMajority();
        uint256 burn = PAIR_FIRST_LOCK + PAIR_SECOND_LOCK + 2 * ABSENCE_FEE - MAJORITY * FEE;
        requireFinal(job, burn, MAJORITY * FEE);
    }

    function pairWithReplacement() private returns (bytes32 job, bytes32 other) {
        bondJurors();
        job = openSponsored(PAIR);
        other = open(PAIR, LONG_LIFETIME);
        deposit(FIRST_MINER, 2 * PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        deposit(REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        admit(other, FIRST_MINER, 0, false);
        commit(other, FIRST_MINER);

        admit(job, FIRST_MINER, OPENING_LEAD, false);
        admit(job, SECOND_MINER, OPENING_LEAD, false);
        warp(COMMIT_TICK);
        commit(job, FIRST_MINER);
        warp(TIMEOUT_TICK);
        market.timeoutAssignment(job, SECOND_MINER);
        admit(job, REPLACEMENT_MINER, REPLACEMENT_TICK, true);
        commitDigest(job, REPLACEMENT_MINER, OTHER);
        warp(REPLACEMENT_TICK + QUORUM_CONFIRMATION);
        disclose(job, REPLACEMENT_MINER, OTHER);
        disclose(job, FIRST_MINER, DIGEST);
    }

    function conflictingPair() private returns (bytes32 job) {
        bondJurors();
        job = openSponsored(PAIR);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        admit(job, FIRST_MINER, OPENING_LEAD, false);
        admit(job, SECOND_MINER, OPENING_LEAD, false);
        warp(COMMIT_TICK);
        commit(job, FIRST_MINER);
        commitDigest(job, SECOND_MINER, OTHER);
        warp(COMMIT_TICK + QUORUM_CONFIRMATION);
        disclose(job, SECOND_MINER, OTHER);
        disclose(job, FIRST_MINER, DIGEST);
    }

    function conflictingTrio() private returns (bytes32 job) {
        bondJurors();
        job = openSponsored(TRIO);
        address[3] memory miners = [FIRST_MINER, SECOND_MINER, THIRD_MINER];
        for (uint256 index; index < miners.length; ++index) {
            deposit(miners[index], TRIO_FIRST_LOCK);
            admit(job, miners[index], OPENING_LEAD, false);
        }
        warp(COMMIT_TICK);
        commitDigest(job, SECOND_MINER, OTHER);
        commit(job, THIRD_MINER);
        commit(job, FIRST_MINER);
        warp(COMMIT_TICK + QUORUM_CONFIRMATION);
        // Reveal the later winning commitment first.
        disclose(job, FIRST_MINER, DIGEST);
        disclose(job, SECOND_MINER, OTHER);
        disclose(job, THIRD_MINER, DIGEST);
    }

    function openSponsored(uint8 count) private returns (bytes32 job) {
        MarketTypes.JobSpec memory jobSpec = spec(count, SHORTEST_LIFETIME);
        vm.prank(client);
        job = market.openJob{value: CLIENT_AMOUNT}(jobSpec);
        DispatEscrow escrow = market.escrow();
        vm.deal(SPONSOR, SPONSOR_AMOUNT);
        vm.prank(SPONSOR);
        escrow.fund{value: SPONSOR_AMOUNT}(job);
        require(market.jurorFee(job) == FEE, "fixture juror fee changed");
    }

    function admit(bytes32 job, address miner, uint64 tick, bool replacement) private {
        warp(tick);
        claim(job, miner, replacement);
        activate(job, miner, readiness(INITIAL_GENERATION, tick + 1, replacement));
    }

    function commitDigest(bytes32 job, address miner, bytes32 digest) private {
        bytes32 commitment = market.computeCommitment(job, miner, digest, SALT);
        vm.prank(miner);
        market.commitResult(job, commitment);
    }

    function disclose(bytes32 job, address miner, bytes32 digest) private {
        vm.prank(miner);
        market.reveal(job, digest, SALT);
    }

    function startCase(bytes32 job, uint256 principal) private {
        vm.prank(OBSERVER);
        market.escalate(job);
        DispatJury.Case memory opened = market.jury().getCase(job);
        require(opened.phase == DispatJury.Phase.Seeding && opened.paid == NONE, "wrong escalation case");
        require(market.getJob(job).result == NONE && market.challengers(job) == address(0), "challenge state leaked");
        requireUnsettled(job, principal);
    }

    function juror(uint256 index) private pure returns (address) {
        return address(FIRST_SEAT + uint160(index));
    }

    function bondJurors() private {
        for (uint256 index; index < PANEL_SIZE; ++index) {
            address account = juror(index);
            deposit(account, SEAT_BOND);
            vm.prank(account);
            stake.setJurorBond(SEAT_BOND);
        }
        vm.roll(102);
    }

    function seat(bytes32 job, uint256 count) private {
        DispatJury jury = market.jury();
        uint64 drawBlock = jury.getRound(job, ROUND).drawBlock;
        vm.roll(drawBlock + 1);
        juryVm.setBlockhash(drawBlock, SEED);
        jury.draw(job);
        for (uint256 index; index < count; ++index) {
            vm.prank(juror(index));
            jury.claimSeat(job, 0);
        }
        vm.warp(jury.getRound(job, ROUND).claimEnd);
        jury.seatJury(job);
    }

    function rule(bytes32 job, bytes32[5] memory digests, uint256 principal) private {
        DispatJury jury = market.jury();
        require(jury.seatedCount(job, ROUND) == PANEL_SIZE, "full panel was not seated");
        for (uint256 index; index < PANEL_SIZE; ++index) {
            if (digests[index] == NONE) continue;
            bytes32 vote = jury.voteCommitment(job, ROUND, juror(index), digests[index], SALT);
            vm.prank(juror(index));
            jury.commitVote(job, vote);
        }
        DispatJury.Round memory round = jury.getRound(job, ROUND);
        vm.warp(round.commitEnd);
        for (uint256 index; index < PANEL_SIZE; ++index) {
            if (digests[index] == NONE) continue;
            vm.prank(juror(index));
            jury.revealVote(job, digests[index], SALT);
        }
        vm.warp(round.revealEnd);
        jury.rule(job);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.resolve(job);
        requireUnsettled(job, principal);
        vm.warp(jury.getCase(job).appealEnd);
        jury.close(job);
    }

    function requireUnsettled(bytes32 job, uint256 principal) private view {
        require(market.getJob(job).status == DispatMarketplace.Status.Disputed, "case did not stay disputed");
        require(market.escrow().isFunded(job) && market.escrow().totalCredits() == 0, "escrow paid early");
        require(stake.totalCredits() == 0 && stake.totalPots() == 0 && stake.totalBurned() == 0, "early stake effects");
        require(market.jury().reservations(job) != 0 && market.settledAt(job) == 0, "early finality");
        requirePool(job, principal, false);
        (, address[] memory committed, bool closed) = market.getRound(job);
        require(closed && committed.length == market.getJob(job).spec.matches, "quorum history lost");
        for (uint256 index; index < committed.length; ++index) {
            address miner = committed[index];
            uint256 amount = market.locks(job, miner);
            require(amount != 0, "commitment unlocked before resolution");
            position(job, miner, DispatStake.ExecutionPositionState.Committed, amount);
        }
        conservesVault();
    }

    function resolve(bytes32 job, bytes32 digest, bool majority, bool unseated, uint256 principal) private {
        (bool isFinal, bool hasMajority, bytes32 value, bool isUnseated, bool isUpheld) = market.jury().verdict(job);
        require(isFinal && value == digest && !isUpheld, "wrong final escalation verdict");
        require(hasMajority == majority && isUnseated == unseated, "wrong verdict classification");
        requireUnsettled(job, principal);

        vm.recordLogs();
        vm.prank(OBSERVER);
        market.resolve(job);
        NativeAdmissionVm.Log[] memory logs = vm.getRecordedLogs();
        uint256 allocations;
        for (uint256 index; index < logs.length; ++index) {
            NativeAdmissionVm.Log memory entry = logs[index];
            if (entry.emitter != address(stake) || entry.topics.length < 2 || entry.topics[0] != ALLOCATION_TOPIC) {
                continue;
            }
            require(entry.topics[1] == job, "resolved another attempt's timeout pool");
            (uint256 allocated, uint256 burned) = abi.decode(entry.data, (uint256, uint256));
            require(allocated == principal && burned == principal, "wrong timeout allocation");
            ++allocations;
        }
        require(allocations == 1, "wrong allocation count");
    }

    function requirePaid(bytes32 job, bytes32 digest) private view {
        DispatMarketplace.Job memory result = market.getJob(job);
        require(result.status == DispatMarketplace.Status.Accepted && result.result == digest, "verdict was not paid");
        require(market.settledAt(job) == juryVm.getBlockTimestamp(), "wrong settlement timestamp");
        require(market.reputation().clientHistory(client).completedTasks == 1, "client completion counted incorrectly");
    }

    function requireCancelled(bytes32 job) private {
        DispatMarketplace.Job memory result = market.getJob(job);
        require(result.status == DispatMarketplace.Status.Cancelled && result.result == NONE, "wrong cancellation");
        require(market.settledAt(job) == 0 && market.escrow().totalCredits() == 0, "cancelled case paid");
        require(market.reputation().clientHistory(client).completedTasks == 0, "cancelled case earned client credit");
        refund(job, CLIENT_AMOUNT, SPONSOR_AMOUNT);
    }

    function refund(bytes32 job, uint256 clientShare, uint256 sponsorShare) private {
        DispatEscrow escrow = market.escrow();
        (,, uint256 balance, DispatEscrow.State state) = escrow.pools(job);
        require(state == DispatEscrow.State.Cancelled && balance == clientShare + sponsorShare, "wrong escrow refund");
        vm.prank(client);
        escrow.refund(job);
        vm.prank(SPONSOR);
        escrow.refund(job);
        require(escrow.credits(client) == clientShare && escrow.credits(SPONSOR) == sponsorShare, "wrong pro rata");
        require(escrow.totalCredits() == REWARD, "wrong settled escrow total");
    }

    function requireRetired(bytes32 job, address miner, uint256 otherLocked, uint256 free) private view {
        position(job, miner, DispatStake.ExecutionPositionState.Retired, 0);
        require(market.locks(job, miner) == 0, "market did not clear exact lock");
        require(stake.locked(miner) == otherLocked && stake.free(miner) == free, "wrong lock release or slash");
        require(stake.credits(miner) == 0, "unearned precommit payout");
    }

    function requireReputation(address miner, uint64 completed, uint64 timedOut) private view {
        ReputationHistory.Stats memory history = market.reputation().minerHistory(miner);
        require(history.completedTasks == completed && history.timedOutAssignments == timedOut, "wrong miner history");
        require(history.score == completed * 2 && history.distinctPeers == completed, "wrong miner reputation");
    }

    function requireSeat(uint256 index, uint256 fee, uint256 bond) private view {
        address account = juror(index);
        require(stake.credits(account) == fee && stake.jurorBond(account) == bond, "wrong juror payment or sanction");
        require(stake.seatLocked(account) == 0, "seat still locked");
    }

    function requireJurorMajority() private view {
        for (uint256 index; index < MAJORITY; ++index) {
            requireSeat(index, FEE, SEAT_BOND);
        }
        requireSeat(3, 0, SEAT_BOND - ABSENCE_FEE);
        requireSeat(4, 0, SEAT_BOND - ABSENCE_FEE);
    }

    function requirePool(bytes32 job, uint256 amount, bool finalized) private view {
        (uint256 held, bool isFinal) = stake.timeoutPools(job);
        require(held == amount && isFinal == finalized && stake.totalTimeoutHeld() == amount, "wrong timeout pool");
    }

    function requireFinal(bytes32 job, uint256 burn, uint256 credits) private {
        DispatJury jury = market.jury();
        require(jury.getCase(job).isSettled && jury.reservations(job) == 0, "jury reservation survived");
        require(stake.pots(job) == 0 && stake.totalPots() == 0 && stake.totalCredits() == credits, "wrong jury pot");
        require(stake.totalBurned() == burn && NATIVE_BURN.balance == burn, "wrong native burn");
        requirePool(job, 0, true);

        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.resolve(job);
        require(stake.totalBurned() == burn && stake.totalCredits() == credits, "resolve replay changed stake");
        DispatEscrow escrow = market.escrow();
        require(escrow.totalCredits() == REWARD, "resolve replay changed escrow credits");
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "escrow does not reconcile");
        conservesVault();
    }
}
