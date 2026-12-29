// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

interface NativeHeldChallengeVm {
    function setBlockhash(uint256 height, bytes32 hash) external;
}

contract NativeBondedHeldChallengeTest is NativeBondedAdmissionFixture {
    NativeHeldChallengeVm private constant juryVm =
        NativeHeldChallengeVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint8 private constant PAIR = 2;
    uint8 private constant FIRST_ROUND = 0;
    uint8 private constant APPEAL_ROUND = 1;
    uint256 private constant FIRST_TICKET = 0;
    uint256 private constant PANEL_SIZE = 5;
    uint256 private constant APPEAL_SIZE = 11;
    uint256 private constant MAJORITY = 3;
    uint256 private constant NEUTRAL_PAID_SEATS = 4;
    uint256 private constant PARTIAL_PANEL = 1;
    uint256 private constant FEE = 0.1 ether;
    uint256 private constant SEAT_BOND = 11 * FEE;
    uint256 private constant ABSENCE_FEE = 3 * FEE;
    uint256 private constant CHALLENGE_BOND = PANEL_SIZE * FEE;
    uint256 private constant APPEAL_BOND = APPEAL_SIZE * FEE;
    uint256 private constant TIMEOUT_PRINCIPAL = 0.05 ether;
    uint256 private constant NET_COMPENSATION = 0.715 ether;
    uint256 private constant GROSS_COMPENSATION = 1.1 ether;
    uint256 private constant COMMISSION = GROSS_COMPENSATION - NET_COMPENSATION;
    uint256 private constant SILENCE_POT = 1.415 ether + 2 wei;
    uint256 private constant SILENCE_BURN = SILENCE_POT - GROSS_COMPENSATION;
    uint256 private constant CLIENT_AMOUNT = 0.75 ether;
    uint256 private constant SPONSOR_AMOUNT = REWARD - CLIENT_AMOUNT;
    uint64 private constant FIRST_COMMIT_TICK = 230;
    uint64 private constant TIMEOUT_TICK = OPENING_LEAD + EXECUTION_SPAN;
    uint64 private constant QUORUM_TICK = TIMEOUT_TICK + 1;
    uint64 private constant REVEAL_TICK = QUORUM_TICK + QUORUM_CONFIRMATION;
    uint64 private constant CUTOFF_TICK = QUORUM_TICK + QUORUM_CONFIRMATION + TASK_DISCLOSURE;
    uint160 private constant FIRST_SEAT = 0x3000;
    address private constant SPONSOR = address(0x5150);
    address private constant CHALLENGER = address(0xCA11);
    address private constant OBSERVER = address(0x105);
    bytes32 private constant DRAW_SEED = keccak256("held compensation jury");
    bytes32 private constant DIFFERENT = keccak256("jury found a different result");
    bytes32 private constant THIRD = keccak256("other jury result");
    bytes32 private constant ABSENT = bytes32(0);

    function testNativeHeldUnseatedReturnsChargedSilentChallengersBond() external {
        (bytes32 job,) = holdCompensation(false, false);
        refuseChallenge(job, FIRST_MINER);
        refuseChallenge(job, SECOND_MINER);
        challenge(job, REPLACEMENT_MINER);

        seat(job, FIRST_ROUND, PARTIAL_PANEL);
        assertVerdict(job, DIGEST, true, false);
        assertJuror(juror(0), 0, SEAT_BOND);
        assertDisputed(job, 0);
        resolve(job);

        require(stake.credits(REPLACEMENT_MINER) == CHALLENGE_BOND, "unseated bond was not returned");
        assertUpheld();
        assertFinal(job, SILENCE_BURN + TIMEOUT_PRINCIPAL, NET_COMPENSATION + CHALLENGE_BOND);
    }

    function testNativeHeldExpiryThenUpholdPaysExactRankAndCommission() external {
        (bytes32 job,) = holdCompensation(true, false);
        challenge(job, CHALLENGER);
        seat(job, FIRST_ROUND, PANEL_SIZE);
        rule(job, [DIGEST, DIGEST, DIGEST, DIFFERENT, market.jury().NO_INPUTS()]);
        closeFirstRound(job);
        assertVerdict(job, DIGEST, false, true);
        resolve(job);

        assertWinningJurors();
        assertJuror(juror(3), 0, SEAT_BOND - ABSENCE_FEE);
        assertJuror(juror(4), 0, SEAT_BOND);
        require(stake.credits(CHALLENGER) == 0 && stake.credits(REPLACEMENT_MINER) == 0, "upheld paid losing parties");
        assertUpheld();
        assertFinal(job, SILENCE_BURN + CHALLENGE_BOND + TIMEOUT_PRINCIPAL, NET_COMPENSATION + MAJORITY * FEE);
    }

    function testNativeHeldNoMajoritySurvivesUnseatedAppealAndReturnsUnusedBond() external {
        (bytes32 job,) = holdCompensation(false, false);
        challenge(job, REPLACEMENT_MINER);
        seat(job, FIRST_ROUND, PANEL_SIZE);
        rule(job, [DIGEST, DIFFERENT, DIFFERENT, THIRD, ABSENT]);

        DispatJury jury = market.jury();
        vm.deal(REPLACEMENT_MINER, APPEAL_BOND);
        vm.prank(REPLACEMENT_MINER);
        jury.appeal{value: APPEAL_BOND}(job);
        assertDisputed(job, APPEAL_BOND);
        seat(job, APPEAL_ROUND, 0);
        require(jury.getRound(job, APPEAL_ROUND).isUnseated, "appeal unexpectedly seated");
        assertVerdict(job, DIGEST, false, false);
        assertDisputed(job, APPEAL_BOND);
        resolve(job);

        for (uint256 index; index < NEUTRAL_PAID_SEATS; ++index) {
            assertJuror(juror(index), FEE, SEAT_BOND);
        }
        assertJuror(juror(4), 0, SEAT_BOND - ABSENCE_FEE);
        require(
            stake.credits(REPLACEMENT_MINER) == APPEAL_BOND + CHALLENGE_BOND - NEUTRAL_PAID_SEATS * FEE,
            "wrong appeal refund or unused challenge bond"
        );
        assertUpheld();
        assertFinal(
            job, SILENCE_BURN + ABSENCE_FEE + TIMEOUT_PRINCIPAL, NET_COMPENSATION + APPEAL_BOND + CHALLENGE_BOND
        );
    }

    function testNativeHeldConvictionRefundsSilentCompensationAndSlashesOnlyCaseTag() external {
        (bytes32 job, bytes32 other) = holdCompensation(true, true);
        challenge(job, REPLACEMENT_MINER);
        seat(job, FIRST_ROUND, PANEL_SIZE);
        rule(job, [DIFFERENT, DIFFERENT, DIFFERENT, DIGEST, market.jury().NO_INPUTS()]);
        closeFirstRound(job);
        assertVerdict(job, DIFFERENT, false, false);
        uint256 otherReserve = market.jury().reservations(other);
        resolve(job);

        assertWinningJurors();
        assertJuror(juror(3), 0, 0);
        assertJuror(juror(4), 0, SEAT_BOND - ABSENCE_FEE);
        uint256 silentCredit = 2 * CHALLENGE_BOND + SILENCE_POT - FEE;
        require(stake.credits(REPLACEMENT_MINER) == silentCredit, "wrong silent refund, bond or bounty");
        require(stake.free(FIRST_MINER) == 0 && stake.credits(FIRST_MINER) == 0, "conviction paid discloser");
        require(market.escrow().credits(TREASURY) == 0, "conviction paid commission");
        position(other, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        require(stake.locked(FIRST_MINER) == PAIR_FIRST_LOCK, "wrong wallet tag slashed");
        require(market.locks(other, FIRST_MINER) == PAIR_FIRST_LOCK, "other market lock cleared");
        require(
            market.escrow().isFunded(other) && market.jury().reservations(other) == otherReserve, "other job changed"
        );
        uint256 credits = silentCredit + MAJORITY * FEE;
        uint256 burn =
            SILENCE_POT + CHALLENGE_BOND + PAIR_FIRST_LOCK + SEAT_BOND + ABSENCE_FEE + TIMEOUT_PRINCIPAL - credits;
        assertFinal(job, burn, credits);
    }

    function holdCompensation(bool viaExpiry, bool keepsOtherLock) private returns (bytes32 job, bytes32 other) {
        bondJurors();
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
        market.timeoutAssignment(job, SECOND_MINER);
        admit(job, REPLACEMENT_MINER, QUORUM_TICK, true);
        commit(job, REPLACEMENT_MINER);

        warp(REVEAL_TICK);
        vm.prank(FIRST_MINER);
        market.reveal(job, DIGEST, SALT);
        require(market.getAssignment(job, FIRST_MINER).phase == Verification.Phase.Revealed, "missing first reveal");
        require(
            market.getAssignment(job, REPLACEMENT_MINER).phase == Verification.Phase.Committed, "replacement revealed"
        );
        require(
            market.getBondedAdmission(job, FIRST_MINER).revealCutoff == START_UTC + CUTOFF_TICK, "wrong native cutoff"
        );
        assertPool(job, TIMEOUT_PRINCIPAL, false);
        require(stake.pots(job) == 0 && stake.totalCredits() == 0, "early compensation");

        if (viaExpiry) {
            warp(SHORTEST_LIFETIME);
            vm.prank(OBSERVER);
            market.expire(job);
        } else {
            warp(CUTOFF_TICK - 1);
            vm.expectRevert(DispatMarketplace.NotReady.selector);
            market.timeoutAssignment(job, REPLACEMENT_MINER);
            warp(CUTOFF_TICK);
            vm.prank(OBSERVER);
            market.timeoutAssignment(job, REPLACEMENT_MINER);
        }
        require(market.getJob(job).status == DispatMarketplace.Status.Silenced, "consistent silence did not hold");
        require(market.silenced(job) && market.getJob(job).result == DIGEST, "wrong held digest");
        Verification.Assignment memory silent = market.getAssignment(job, REPLACEMENT_MINER);
        require(silent.phase == Verification.Phase.TimedOut && silent.deadline == 0, "charged silence not marked");
        require(market.getAssignment(job, SECOND_MINER).deadline != 0, "precommit timeout marked as silence");
        assertHeldPositions(job);
        require(stake.pots(job) == SILENCE_POT && stake.totalCredits() == 0, "wrong held pot or early payment");
        refundSponsors(job);
    }

    function openSponsored() private returns (bytes32 job) {
        MarketTypes.JobSpec memory jobSpec = spec(PAIR, SHORTEST_LIFETIME);
        vm.prank(client);
        job = market.openJob{value: CLIENT_AMOUNT}(jobSpec);
        DispatEscrow escrow = market.escrow();
        vm.deal(SPONSOR, SPONSOR_AMOUNT);
        vm.prank(SPONSOR);
        escrow.fund{value: SPONSOR_AMOUNT}(job);
        require(market.jurorFee(job) == FEE, "fixture fee changed");
    }

    function admit(bytes32 job, address miner, uint64 tick, bool replacement) private {
        warp(tick);
        claim(job, miner, replacement);
        activate(job, miner, readiness(INITIAL_GENERATION, tick + 1, replacement));
    }

    function refundSponsors(bytes32 job) private {
        DispatEscrow escrow = market.escrow();
        (,, uint256 balance, DispatEscrow.State state) = escrow.pools(job);
        require(state == DispatEscrow.State.Cancelled && balance == REWARD, "sponsor reward was not fully refundable");
        vm.prank(SPONSOR);
        escrow.refund(job);
        vm.prank(client);
        escrow.refund(job);
        require(escrow.credits(SPONSOR) == SPONSOR_AMOUNT && escrow.credits(client) == CLIENT_AMOUNT, "wrong refunds");
    }

    function refuseChallenge(bytes32 job, address miner) private {
        vm.deal(miner, CHALLENGE_BOND);
        vm.prank(miner);
        vm.expectRevert(DispatMarketplace.Unauthorized.selector);
        market.challenge{value: CHALLENGE_BOND}(job);
        require(stake.pots(job) == SILENCE_POT && market.challengers(job) == address(0), "refusal changed case");
    }

    function challenge(bytes32 job, address account) private {
        vm.deal(account, CHALLENGE_BOND);
        vm.prank(account);
        market.challenge{value: CHALLENGE_BOND}(job);
        require(market.challengers(job) == account, "wrong challenger");
        require(market.jury().getCase(job).paid == DIGEST, "jury did not bind held digest");
        assertDisputed(job, 0);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.resolve(job);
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

    function seat(bytes32 job, uint8 round, uint256 count) private {
        DispatJury jury = market.jury();
        uint64 drawBlock = jury.getRound(job, round).drawBlock;
        vm.roll(drawBlock + 1);
        juryVm.setBlockhash(drawBlock, DRAW_SEED);
        jury.draw(job);
        for (uint256 index; index < count; ++index) {
            vm.prank(juror(index));
            jury.claimSeat(job, FIRST_TICKET);
            require(stake.seatLocked(juror(index)) == SEAT_BOND, "seat did not lock full bond");
        }
        vm.warp(jury.getRound(job, round).claimEnd);
        jury.seatJury(job);
    }

    function rule(bytes32 job, bytes32[5] memory digests) private {
        DispatJury jury = market.jury();
        require(jury.seatedCount(job, FIRST_ROUND) == PANEL_SIZE, "full panel was not seated");
        for (uint256 index; index < PANEL_SIZE; ++index) {
            if (digests[index] == ABSENT) continue;
            bytes32 vote = jury.voteCommitment(job, FIRST_ROUND, juror(index), digests[index], SALT);
            vm.prank(juror(index));
            jury.commitVote(job, vote);
        }
        DispatJury.Round memory round = jury.getRound(job, FIRST_ROUND);
        vm.warp(round.commitEnd);
        for (uint256 index; index < PANEL_SIZE; ++index) {
            if (digests[index] == ABSENT) continue;
            vm.prank(juror(index));
            jury.revealVote(job, digests[index], SALT);
        }
        vm.warp(round.revealEnd);
        jury.rule(job);
        assertDisputed(job, 0);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.resolve(job);
    }

    function closeFirstRound(bytes32 job) private {
        DispatJury jury = market.jury();
        vm.warp(jury.getCase(job).appealEnd);
        jury.close(job);
        assertDisputed(job, 0);
    }

    function assertVerdict(bytes32 job, bytes32 expected, bool unseated, bool majorityUpheld) private view {
        (bool isFinal, bool hasDigest, bytes32 digest, bool isUnseated, bool isUpheld) = market.jury().verdict(job);
        require(isFinal && hasDigest && digest == expected, "wrong final digest");
        require(isUnseated == unseated && isUpheld == majorityUpheld, "wrong B challenge treatment");
    }

    function assertJuror(address account, uint256 credit, uint256 bond) private view {
        require(stake.credits(account) == credit && stake.jurorBond(account) == bond, "wrong jury fee or penalty");
        require(stake.seatLocked(account) == 0, "seat still locked");
    }

    function assertWinningJurors() private view {
        for (uint256 index; index < MAJORITY; ++index) {
            assertJuror(juror(index), FEE, SEAT_BOND);
        }
    }

    function assertDisputed(bytes32 job, uint256 appealBond) private view {
        require(market.getJob(job).status == DispatMarketplace.Status.Disputed, "case did not remain disputed");
        require(stake.pots(job) == SILENCE_POT + CHALLENGE_BOND + appealBond, "case pot spent early");
        require(stake.totalCredits() == 0 && stake.totalBurned() == 0, "case paid or burned early");
        require(market.escrow().totalCredits() == REWARD, "escrow credited more than sponsor refunds");
        require(market.jury().reservations(job) > 0, "case released active reservation");
        assertHeldPositions(job);
        conservesVault();
    }

    function assertHeldPositions(bytes32 job) private view {
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Committed, PAIR_FIRST_LOCK);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        position(job, REPLACEMENT_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        require(market.locks(job, FIRST_MINER) == PAIR_FIRST_LOCK, "revealer market lock changed");
        require(market.locks(job, REPLACEMENT_MINER) == 0, "silent market lock stayed");
        require(stake.free(REPLACEMENT_MINER) == PAIR_SECOND_LOCK - SILENCE_POT, "wrong silence debit");
        require(stake.free(SECOND_MINER) == PAIR_FIRST_LOCK - TIMEOUT_PRINCIPAL, "wrong precommit debit");
        assertPool(job, TIMEOUT_PRINCIPAL, false);
    }

    function assertUpheld() private view {
        require(stake.free(FIRST_MINER) == PAIR_FIRST_LOCK, "upheld result kept discloser lock");
        require(stake.credits(FIRST_MINER) == NET_COMPENSATION, "wrong compensation at committed rank");
        require(market.escrow().credits(TREASURY) == COMMISSION, "wrong compensation commission");
    }

    function resolve(bytes32 job) private {
        vm.prank(OBSERVER);
        market.resolve(job);
    }

    function assertFinal(bytes32 job, uint256 expectedBurn, uint256 expectedCredits) private {
        require(market.getJob(job).status == DispatMarketplace.Status.Expired, "resolved silence did not expire");
        require(market.settledAt(job) == 0, "held compensation recorded an ordinary payout");
        require(market.jury().getCase(job).isSettled && market.jury().reservations(job) == 0, "case still reserved");
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        require(market.locks(job, FIRST_MINER) == 0, "settled discloser still locked");
        require(stake.free(REPLACEMENT_MINER) == PAIR_SECOND_LOCK - SILENCE_POT, "silence debit replayed");
        require(stake.free(SECOND_MINER) == PAIR_FIRST_LOCK - TIMEOUT_PRINCIPAL, "precommit debit replayed");
        assertPool(job, 0, true);
        require(stake.pots(job) == 0 && stake.totalPots() == 0 && stake.totalCredits() == expectedCredits, "wrong pot");
        require(stake.totalBurned() == expectedBurn && NATIVE_BURN.balance == expectedBurn, "wrong native burn");
        require(stake.credits(SECOND_MINER) == 0 && stake.credits(SPONSOR) == 0 && stake.credits(client) == 0, "leak");

        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.resolve(job);
        vm.expectRevert(DispatMarketplace.NotReady.selector);
        market.finalize(job);
        require(stake.totalBurned() == expectedBurn && stake.totalCredits() == expectedCredits, "terminal replay spent");
        DispatEscrow escrow = market.escrow();
        require(escrow.credits(SPONSOR) == SPONSOR_AMOUNT && escrow.credits(client) == CLIENT_AMOUNT, "refund drift");
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "escrow does not reconcile");
        conservesVault();
    }

    function assertPool(bytes32 job, uint256 outstanding, bool finalized) private view {
        (uint256 principal, bool isFinal) = stake.timeoutPools(job);
        require(principal == outstanding && isFinal == finalized, "wrong precommit pool state");
        require(stake.totalTimeoutHeld() == outstanding, "wrong held principal");
    }
}
