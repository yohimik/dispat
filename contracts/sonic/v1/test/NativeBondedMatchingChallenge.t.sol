// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {NativeAdmissionVm, NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

interface NativeMatchingJuryVm {
    function setBlockhash(uint256 height, bytes32 hash) external;
    function getBlockTimestamp() external view returns (uint256);
}

contract NativeBondedMatchingChallengeTest is NativeBondedAdmissionFixture {
    NativeMatchingJuryVm private constant juryVm =
        NativeMatchingJuryVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint8 private constant PAIR = 2;
    uint8 private constant FIRST_ROUND = 0;
    uint256 private constant FIRST_TICKET = 0;
    uint256 private constant PANEL_SIZE = 5;
    uint256 private constant MAJORITY_SIZE = 3;
    uint256 private constant NO_MAJORITY_PAID_SEATS = 4;
    uint64 private constant FIRST_COMMIT_TICK = 230;
    uint64 private constant TIMEOUT_TICK = OPENING_LEAD + EXECUTION_SPAN;
    uint64 private constant FULL_COMMIT_TICK = TIMEOUT_TICK + 1;
    uint64 private constant REVEAL_TICK = FULL_COMMIT_TICK + QUORUM_CONFIRMATION;
    uint256 private constant JUROR_FEE = 0.1 ether;
    uint256 private constant SEAT_BOND = 11 * JUROR_FEE;
    uint256 private constant ABSENCE_FEE = 3 * JUROR_FEE;
    uint256 private constant CHALLENGE_BOND = PANEL_SIZE * JUROR_FEE;
    uint256 private constant PRECOMMIT_CHARGE = 0.05 ether;
    uint256 private constant COMMISSION = 0.7 ether;
    uint256 private constant FIRST_AWARD = 0.715 ether + 2 wei;
    uint256 private constant SECOND_AWARD = 0.585 ether;
    uint256 private constant SPONSOR_AMOUNT = 0.75 ether;
    uint256 private constant CLIENT_AMOUNT = REWARD - SPONSOR_AMOUNT;
    uint160 private constant FIRST_SEAT_ADDRESS = 0x3000;
    address private constant SPONSOR = address(0x5150);
    address private constant CHALLENGER = address(0xCA11);
    address private constant OBSERVER = address(0x105);
    bytes32 private constant DRAW_SEED = keccak256("matching challenged round");
    bytes32 private constant DIFFERENT_DIGEST = keccak256("jury found a different result");
    bytes32 private constant THIRD_DIGEST = keccak256("another jury result");
    bytes32 private constant ABSENT = bytes32(0);
    bytes32 private constant TIMEOUT_ALLOCATION_TOPIC = keccak256("ExecutionTimeoutAllocated(bytes32,uint256,uint256)");
    bytes32 private constant EXECUTION_RETIRED_TOPIC = keccak256("ExecutionRetired(bytes32,address,uint256,uint256)");

    function testNativeMatchingUnseatedChallengeReturnsBondAndPaysBothRanks() external {
        (bytes32 job,) = openMatchingChallenge(false);
        DispatJury jury = market.jury();
        seatPanel(job, 1);
        require(jury.getRound(job, FIRST_ROUND).isUnseated, "partial panel counted as seated");
        require(stake.seatLocked(seatAddress(0)) == 0, "unseated juror still locked");
        assertVerdict(job, DIGEST, true, false);
        assertStillHeld(job, DispatMarketplace.Status.Disputed, CHALLENGE_BOND);

        resolve(job, 0, 0);
        require(stake.credits(CHALLENGER) == CHALLENGE_BOND, "unseated challenge bond was not returned");
        assertSeat(seatAddress(0), 0, SEAT_BOND);
        assertPaid(job);
        assertResolved(job, PRECOMMIT_CHARGE, CHALLENGE_BOND);
    }

    function testNativeMatchingUpholdingPanelPaysRanksAndChargesDissent() external {
        (bytes32 job,) = openMatchingChallenge(false);
        DispatJury jury = market.jury();
        seatPanel(job, PANEL_SIZE);
        voteAndClose(job, [DIGEST, DIGEST, DIGEST, DIFFERENT_DIGEST, jury.NO_INPUTS()]);
        assertVerdict(job, DIGEST, false, true);

        resolve(job, 0, 0);
        assertWinningSeats();
        assertSeat(seatAddress(3), 0, SEAT_BOND - ABSENCE_FEE);
        assertSeat(seatAddress(4), 0, SEAT_BOND);
        require(stake.credits(CHALLENGER) == 0, "upheld challenge returned its bond");
        assertPaid(job);
        assertResolved(job, CHALLENGE_BOND + PRECOMMIT_CHARGE, MAJORITY_SIZE * JUROR_FEE);
    }

    function testNativeMatchingPanelWithoutMajorityPaysRanksAndReturnsUnusedBond() external {
        (bytes32 job,) = openMatchingChallenge(false);
        seatPanel(job, PANEL_SIZE);
        voteAndClose(job, [DIGEST, DIFFERENT_DIGEST, DIFFERENT_DIGEST, THIRD_DIGEST, ABSENT]);
        assertVerdict(job, DIGEST, false, false);

        resolve(job, 0, 0);
        for (uint256 index; index < NO_MAJORITY_PAID_SEATS; ++index) {
            assertSeat(seatAddress(index), JUROR_FEE, SEAT_BOND);
        }
        assertSeat(seatAddress(4), 0, SEAT_BOND - ABSENCE_FEE);
        require(
            stake.credits(CHALLENGER) == CHALLENGE_BOND - NO_MAJORITY_PAID_SEATS * JUROR_FEE, "wrong unused bond refund"
        );
        assertPaid(job);
        assertResolved(job, ABSENCE_FEE + PRECOMMIT_CHARGE, CHALLENGE_BOND);
    }

    function testNativeMatchingConvictionSlashesOnlyCaseTagsAndRefundsSponsors() external {
        (bytes32 job, bytes32 other) = openMatchingChallenge(true);
        DispatJury jury = market.jury();
        seatPanel(job, PANEL_SIZE);
        voteAndClose(job, [DIFFERENT_DIGEST, DIFFERENT_DIGEST, DIFFERENT_DIGEST, DIGEST, jury.NO_INPUTS()]);
        assertVerdict(job, DIFFERENT_DIGEST, false, false);
        uint256 otherReserve = jury.reservations(other);

        resolve(job, PAIR_FIRST_LOCK, PAIR_SECOND_LOCK);
        assertWinningSeats();
        assertSeat(seatAddress(3), 0, 0);
        assertSeat(seatAddress(4), 0, SEAT_BOND - ABSENCE_FEE);
        require(stake.credits(CHALLENGER) == 2 * CHALLENGE_BOND, "wrong conviction bond or bounty");
        require(stake.free(FIRST_MINER) == 0 && stake.free(REPLACEMENT_MINER) == 0, "conviction returned a case lock");
        require(stake.locked(FIRST_MINER) == PAIR_FIRST_LOCK, "conviction used another job's lock");
        position(other, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        require(market.locks(other, FIRST_MINER) == PAIR_FIRST_LOCK, "other market lock cleared");
        require(market.getAssignment(other, FIRST_MINER).phase == Verification.Phase.Committed, "other phase changed");
        assertTimeoutPool(other, 0, false);
        require(jury.reservations(other) == otherReserve && market.escrow().isFunded(other), "other job lost funding");
        assertRefunded(job);
        // Ordinary miner and seat slashes fund the verdict. The separately held timeout charge also burns.
        uint256 burn = PAIR_FIRST_LOCK + PAIR_SECOND_LOCK + SEAT_BOND + ABSENCE_FEE + PRECOMMIT_CHARGE - CHALLENGE_BOND
            - MAJORITY_SIZE * JUROR_FEE;
        assertResolved(job, burn, 2 * CHALLENGE_BOND + MAJORITY_SIZE * JUROR_FEE);
    }

    function openMatchingChallenge(bool keepsOtherLock) private returns (bytes32 job, bytes32 other) {
        bondSeats();
        job = openSponsored();
        deposit(FIRST_MINER, keepsOtherLock ? 2 * PAIR_FIRST_LOCK : PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        deposit(REPLACEMENT_MINER, PAIR_SECOND_LOCK);
        if (keepsOtherLock) {
            other = open(PAIR, LONG_LIFETIME);
            admit(other, FIRST_MINER, 0, false);
            commit(other, FIRST_MINER);
        }
        admit(job, FIRST_MINER, OPENING_LEAD, false);
        admit(job, SECOND_MINER, OPENING_LEAD, false);
        warp(FIRST_COMMIT_TICK);
        commit(job, FIRST_MINER);
        warp(TIMEOUT_TICK);
        vm.prank(OBSERVER);
        market.timeoutAssignment(job, SECOND_MINER);
        admit(job, REPLACEMENT_MINER, FULL_COMMIT_TICK, true);
        commit(job, REPLACEMENT_MINER);
        require(market.jurorFee(job) == JUROR_FEE, "fixture juror fee changed");

        warp(REVEAL_TICK);
        disclose(job, FIRST_MINER);
        disclose(job, REPLACEMENT_MINER);
        assertMatchingRoster(job);
        assertStillHeld(job, DispatMarketplace.Status.Open, 0);
        vm.prank(OBSERVER);
        market.accept(job, DIGEST);
        require(market.getJob(job).result == DIGEST && !market.silenced(job), "matching digest was not held");
        assertStillHeld(job, DispatMarketplace.Status.Challengeable, 0);

        vm.deal(CHALLENGER, CHALLENGE_BOND);
        vm.prank(CHALLENGER);
        market.challenge{value: CHALLENGE_BOND}(job);
        require(market.challengers(job) == CHALLENGER, "challenger was not recorded");
        DispatJury.Case memory opened = market.jury().getCase(job);
        require(opened.phase == DispatJury.Phase.Seeding && opened.paid == DIGEST, "wrong B jury case");
        assertStillHeld(job, DispatMarketplace.Status.Disputed, CHALLENGE_BOND);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.resolve(job);
    }

    function openSponsored() private returns (bytes32 job) {
        MarketTypes.JobSpec memory jobSpec = spec(PAIR, SHORTEST_LIFETIME);
        vm.prank(client);
        job = market.openJob{value: CLIENT_AMOUNT}(jobSpec);
        DispatEscrow escrow = market.escrow();
        vm.deal(SPONSOR, SPONSOR_AMOUNT);
        vm.prank(SPONSOR);
        escrow.fund{value: SPONSOR_AMOUNT}(job);
    }

    function admit(bytes32 job, address miner, uint64 tick, bool replacement) private {
        warp(tick);
        claim(job, miner, replacement);
        activate(job, miner, readiness(INITIAL_GENERATION, tick + 1, replacement));
    }

    function disclose(bytes32 job, address miner) private {
        vm.prank(miner);
        market.reveal(job, DIGEST, SALT);
        Verification.Assignment memory assignment = market.getAssignment(job, miner);
        require(assignment.phase == Verification.Phase.Revealed && assignment.digest == DIGEST, "wrong miner reveal");
    }

    function assertMatchingRoster(bytes32 job) private view {
        (address[] memory active, address[] memory committed, bool closed) = market.getRound(job);
        require(closed && active.length == PAIR && committed.length == PAIR, "round is not fully committed");
        require(committed[0] == FIRST_MINER && committed[1] == REPLACEMENT_MINER, "wrong commitment order");
        require(
            market.getBondedAdmission(job, FIRST_MINER).quorumAt == START_UTC + FULL_COMMIT_TICK, "wrong frozen quorum"
        );
    }

    function seatAddress(uint256 index) private pure returns (address) {
        return address(FIRST_SEAT_ADDRESS + uint160(index));
    }

    function bondSeats() private {
        for (uint256 index; index < PANEL_SIZE; ++index) {
            address juror = seatAddress(index);
            deposit(juror, SEAT_BOND);
            vm.prank(juror);
            stake.setJurorBond(SEAT_BOND);
        }
        vm.roll(102);
    }

    function seatPanel(bytes32 job, uint256 count) private {
        DispatJury jury = market.jury();
        uint64 drawBlock = jury.getRound(job, FIRST_ROUND).drawBlock;
        vm.roll(drawBlock + 1);
        juryVm.setBlockhash(drawBlock, DRAW_SEED);
        vm.prank(OBSERVER);
        jury.draw(job);
        for (uint256 index; index < count; ++index) {
            address juror = seatAddress(index);
            vm.prank(juror);
            jury.claimSeat(job, FIRST_TICKET);
            require(stake.seatLocked(juror) == SEAT_BOND, "seat did not lock full bond");
        }
        vm.warp(jury.getRound(job, FIRST_ROUND).claimEnd);
        vm.prank(OBSERVER);
        jury.seatJury(job);
        if (count == PANEL_SIZE) {
            require(jury.getCase(job).phase == DispatJury.Phase.Voting, "full panel did not enter voting");
            require(jury.seatedCount(job, FIRST_ROUND) == PANEL_SIZE, "full panel lost a seat");
        }
    }

    function voteAndClose(bytes32 job, bytes32[5] memory digests) private {
        DispatJury jury = market.jury();
        for (uint256 index; index < PANEL_SIZE; ++index) {
            if (digests[index] == ABSENT) continue;
            address juror = seatAddress(index);
            bytes32 commitment = jury.voteCommitment(job, FIRST_ROUND, juror, digests[index], SALT);
            vm.prank(juror);
            jury.commitVote(job, commitment);
        }
        DispatJury.Round memory round = jury.getRound(job, FIRST_ROUND);
        vm.warp(round.commitEnd);
        for (uint256 index; index < PANEL_SIZE; ++index) {
            if (digests[index] == ABSENT) continue;
            vm.prank(seatAddress(index));
            jury.revealVote(job, digests[index], SALT);
        }
        vm.warp(round.revealEnd);
        vm.prank(OBSERVER);
        jury.rule(job);
        assertStillHeld(job, DispatMarketplace.Status.Disputed, CHALLENGE_BOND);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.resolve(job);

        vm.warp(jury.getCase(job).appealEnd);
        vm.prank(OBSERVER);
        jury.close(job);
        assertStillHeld(job, DispatMarketplace.Status.Disputed, CHALLENGE_BOND);
    }

    function assertVerdict(bytes32 job, bytes32 expected, bool unseated, bool upheld) private view {
        (bool isFinal, bool hasMajority, bytes32 digest, bool isUnseated, bool isUpheld) = market.jury().verdict(job);
        require(isFinal && hasMajority && digest == expected, "wrong final digest");
        require(isUnseated == unseated && isUpheld == upheld, "wrong B challenge treatment");
    }

    function assertStillHeld(bytes32 job, DispatMarketplace.Status status, uint256 pot) private view {
        require(market.getJob(job).status == status && market.settledAt(job) == 0, "market paid before resolution");
        require(market.escrow().isFunded(job) && market.escrow().totalCredits() == 0, "escrow paid before resolution");
        require(market.jury().reservations(job) > 0, "jury reservation released early");
        require(stake.totalCredits() == 0 && stake.totalBurned() == 0 && stake.pots(job) == pot, "early stake effects");
        require(stake.totalTimeoutHeld() == PRECOMMIT_CHARGE, "timeout pool left the vault early");
        assertTimeoutPool(job, PRECOMMIT_CHARGE, false);
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_SECOND_LOCK);
        conservesVault();
    }

    function resolve(bytes32 job, uint256 firstSlash, uint256 secondSlash) private {
        vm.recordLogs();
        vm.prank(OBSERVER);
        market.resolve(job);
        NativeAdmissionVm.Log[] memory logs = vm.getRecordedLogs();
        uint256 allocations;
        bool firstRetired;
        bool secondRetired;
        for (uint256 index; index < logs.length; ++index) {
            NativeAdmissionVm.Log memory entry = logs[index];
            if (entry.emitter != address(stake) || entry.topics.length < 2 || entry.topics[1] != job) continue;
            if (entry.topics[0] == TIMEOUT_ALLOCATION_TOPIC) {
                (uint256 principal, uint256 burn) = abi.decode(entry.data, (uint256, uint256));
                require(principal == PRECOMMIT_CHARGE && burn == principal, "wrong timeout allocation");
                ++allocations;
            }
            if (entry.topics[0] == EXECUTION_RETIRED_TOPIC) {
                address miner = address(uint160(uint256(entry.topics[2])));
                (uint256 lock, uint256 charge) = abi.decode(entry.data, (uint256, uint256));
                if (miner == FIRST_MINER) {
                    require(!firstRetired && lock == PAIR_FIRST_LOCK && charge == firstSlash, "wrong first debit");
                    firstRetired = true;
                } else if (miner == REPLACEMENT_MINER) {
                    require(!secondRetired && lock == PAIR_SECOND_LOCK && charge == secondSlash, "wrong second debit");
                    secondRetired = true;
                } else {
                    revert("unrelated tag retired");
                }
            }
        }
        require(allocations == 1 && firstRetired && secondRetired, "settlement did not finalize exactly once");
    }

    function assertSeat(address juror, uint256 fee, uint256 bond) private view {
        require(stake.seatLocked(juror) == 0, "juror seat stayed locked");
        require(stake.jurorBond(juror) == bond && stake.credits(juror) == fee, "wrong seat penalty or fee");
    }

    function assertWinningSeats() private view {
        for (uint256 index; index < MAJORITY_SIZE; ++index) {
            assertSeat(seatAddress(index), JUROR_FEE, SEAT_BOND);
        }
    }

    function assertPaid(bytes32 job) private {
        require(market.getJob(job).status == DispatMarketplace.Status.Accepted, "upheld result was not accepted");
        require(market.getJob(job).result == DIGEST, "upheld digest changed");
        require(market.settledAt(job) == juryVm.getBlockTimestamp(), "wrong settlement time");
        require(stake.free(FIRST_MINER) == PAIR_FIRST_LOCK, "first lock was not released");
        require(stake.free(REPLACEMENT_MINER) == PAIR_SECOND_LOCK, "second lock was not released");
        DispatEscrow escrow = market.escrow();
        (,, uint256 balance, DispatEscrow.State state) = escrow.pools(job);
        require(balance == 0 && state == DispatEscrow.State.Settled, "wrong settled escrow");
        require(escrow.credits(FIRST_MINER) == FIRST_AWARD, "first rank award");
        require(escrow.credits(REPLACEMENT_MINER) == SECOND_AWARD, "second rank award");
        require(escrow.credits(TREASURY) == COMMISSION && escrow.totalCredits() == REWARD, "wrong ordinary commission");
        vm.prank(SPONSOR);
        vm.expectRevert(DispatEscrow.InvalidJob.selector);
        escrow.refund(job);
    }

    function assertRefunded(bytes32 job) private {
        require(market.getJob(job).status == DispatMarketplace.Status.Cancelled, "convicted result was not cancelled");
        require(market.settledAt(job) == 0, "convicted result recorded a payout time");
        DispatEscrow escrow = market.escrow();
        (,, uint256 balance, DispatEscrow.State state) = escrow.pools(job);
        require(balance == REWARD && state == DispatEscrow.State.Cancelled, "wrong refundable escrow");
        require(escrow.totalCredits() == 0, "convicted result paid someone");
        vm.prank(SPONSOR);
        escrow.refund(job);
        vm.prank(client);
        escrow.refund(job);
        require(escrow.credits(SPONSOR) == SPONSOR_AMOUNT && escrow.credits(client) == CLIENT_AMOUNT, "wrong refunds");
        require(escrow.totalCredits() == REWARD, "refunds do not exhaust the cancelled reward");
        vm.prank(SPONSOR);
        vm.expectRevert(DispatEscrow.NoCredit.selector);
        escrow.refund(job);
    }

    function assertResolved(bytes32 job, uint256 burn, uint256 credits) private {
        DispatJury jury = market.jury();
        require(jury.getCase(job).isSettled && jury.reservations(job) == 0, "jury case stayed reserved");
        require(stake.pots(job) == 0 && stake.totalPots() == 0 && stake.totalCredits() == credits, "wrong final pot");
        require(stake.totalBurned() == burn && NATIVE_BURN.balance == burn, "wrong native burn");
        require(stake.totalTimeoutHeld() == 0, "timeout pool still held");
        assertTimeoutPool(job, 0, true);
        assertMatchingRoster(job);
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        require(stake.free(SECOND_MINER) == PAIR_FIRST_LOCK - PRECOMMIT_CHARGE, "timeout charged twice");
        require(market.locks(job, FIRST_MINER) == 0 && market.locks(job, REPLACEMENT_MINER) == 0, "market lock stayed");
        require(stake.credits(FIRST_MINER) == 0 && stake.credits(REPLACEMENT_MINER) == 0, "unearned timeout credit");
        require(
            stake.credits(SPONSOR) == 0 && stake.credits(client) == 0 && stake.credits(TREASURY) == 0, "pool leaked"
        );
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.resolve(job);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.finalize(job);
        require(stake.totalBurned() == burn && stake.totalCredits() == credits, "terminal replay changed accounting");
        require(market.escrow().totalCredits() == REWARD, "terminal replay changed escrow credits");
        require(
            address(market.escrow()).balance == market.escrow().totalEscrowed() + market.escrow().totalCredits(),
            "escrow does not reconcile"
        );
        conservesVault();
    }

    function assertTimeoutPool(bytes32 job, uint256 principal, bool finalized) private view {
        (uint256 held, bool isFinal) = stake.timeoutPools(job);
        require(held == principal && isFinal == finalized, "wrong timeout pool state");
    }
}
