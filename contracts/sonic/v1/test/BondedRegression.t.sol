// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {BondedBase} from "./BondedBase.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";

/// Regressions of the economics re-check R3 (EconR3.t.sol) and of the round-4 rules: seed deadlines, the creation
/// gate, the delayed bond cut, the seat table, the silent committer's grossed-up charge, the three-miner stake
/// multiple, and the events a client needs to recover every state.
contract BondedRegressionTest is BondedBase {
    uint256 private constant REWARD = 10 ether;
    bytes32 private constant SEED = keccak256("an honest seed");

    event JobSilenced(bytes32 indexed jobId, bytes32 indexed digest, uint64 finalizableAt);
    event JobChallengeable(bytes32 indexed jobId, bytes32 indexed digest, uint64 finalizableAt);
    event CaseFinal(bytes32 indexed jobId, bool hasMajority, bytes32 verdict);
    event SeedLapsed(bytes32 indexed jobId, uint8 indexed round);
    event SeedRescheduled(bytes32 indexed jobId, uint8 indexed round, uint64 drawBlock, uint16 reschedules);

    function setUp() public {
        deploy();
        addHonestJurors(24, 10 ether);
        fundStake(MINER_A, 200 ether);
        fundStake(MINER_B, 200 ether);
        fundStake(MINER_C, 200 ether);
    }

    function quorum(bytes32 digest) private returns (bytes32 id) {
        id = openBonded(REWARD, 2, 9);
        pair(id, digest, digest);
        market.accept(id, digest);
    }

    function votes5(bytes32 a, bytes32 b, bytes32 c, bytes32 d, bytes32 e) private pure returns (bytes32[] memory v) {
        v = new bytes32[](5);
        (v[0], v[1], v[2], v[3], v[4]) = (a, b, c, d, e);
    }

    function seatOf(bytes32 id, uint256 i) private view returns (address) {
        return jury.getSeats(id, 0)[i].juror;
    }

    /// EconR3 P1 / R4-9. NO_INPUTS was the cheap lazy vote: paid whenever the digest stood. Under a conviction it
    /// still costs 3 fees and a vote for the paid digest the whole lock; when every seat votes NO_INPUTS the
    /// digest stands but no seat earns a fee, so laziness earns nothing.
    function testR3Poc1NoInputsNoLongerEarnsAFee() public {
        bytes32 id = quorum(GARBAGE);
        uint256 fee = market.jurorFee(id);
        challenge(id);
        seat(id, 0, SEED);
        bytes32 none = jury.NO_INPUTS();
        voteAndRule(id, 0, votes5(TRUE_DIGEST, TRUE_DIGEST, TRUE_DIGEST, none, GARBAGE));
        address[] memory seated = seatedJurors(id, 0);
        closeAndResolve(id);
        if (!isRepeat(seated, 3)) {
            require(stake.jurorBond(seated[3]) == 10 ether - 3 * fee, "NO_INPUTS under a conviction: 3 fees");
        }
        if (!isRepeat(seated, 4)) {
            require(stake.jurorBond(seated[4]) == 10 ether - 11 * fee, "paid digest under a conviction: 11 fees");
        }
        bytes32 second = quorum(GARBAGE);
        uint256 challengerBefore = stake.credits(CHALLENGER);
        challenge(second);
        seat(second, 0, keccak256("second"));
        voteAndRule(second, 0, uniform(5, none));
        seated = seatedJurors(second, 0);
        uint256 before = stake.credits(seated[0]);
        closeAndResolve(second);
        require(stake.credits(seated[0]) == before, "a NO_INPUTS seat earns no fee");
        require(stake.seatLocked(seated[0]) == 0 && stake.jurorBond(seated[0]) >= 10 ether - 3 * fee, "lock back");
        require(stake.credits(CHALLENGER) == challengerBefore, "upholding seats are a majority: the bond is lost");
        assertVaults();
    }

    /// EconR3 P2. The job's creator can still place bond one block before its job, but a cut after creation no
    /// longer frees it: the bond stays lockable and in the vault until the release time, so positioning costs
    /// capital for the whole life of the job. Bond made in the creation block or later holds no ticket.
    function testR3Poc2PositionedBondStaysInTheVaultForTheJobsLife() public {
        address friend = address(0x8001);
        address late = address(0x8002);
        fundStake(friend, 10 ether);
        fundStake(late, 10 ether);
        vm.prank(friend);
        stake.setJurorBond(10 ether);
        nextBlock();
        bytes32 id = openBonded(REWARD, 2, 9);
        vm.prank(late);
        stake.setJurorBond(10 ether);
        vm.prank(friend);
        stake.setJurorBond(0);
        vm.prank(friend);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.requestWithdraw(1);
        nextBlock();
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        drawSeed(id, SEED);
        vm.prank(friend);
        jury.claimSeat(id, 0);
        vm.prank(late);
        vm.expectRevert(DispatJury.InvalidTicket.selector);
        jury.claimSeat(id, 0);
        vm.warp(time() + stake.JUROR_RELEASE_SECONDS() - 1);
        vm.prank(friend);
        vm.expectRevert(DispatStake.NotReady.selector);
        stake.releaseJurorBond();
    }

    /// EconR3 P3 with the round-4 charge: the silent partner of a garbage discloser pays one fee plus the share
    /// grossed up by its commission (6 S); the jury convicts and it gets back all but the fee.
    function testR3Poc3SilencedGarbageDiscloserIsConvicted() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, GARBAGE);
        commit(id, MINER_B, TRUE_DIGEST);
        reveal(id, MINER_A, GARBAGE);
        vm.warp(time() + 10 minutes);
        market.timeoutAssignment(id, MINER_B);
        uint256 fee = market.jurorFee(id);
        require(clientRefund(id) == REWARD, "client refunded at once");
        vm.deal(MINER_B, 5 * fee);
        vm.prank(MINER_B);
        market.challenge{value: 5 * fee}(id);
        seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(id);
        require(stake.free(MINER_A) == 200 ether - 9 * 3.575 ether && stake.credits(MINER_A) == 0, "slashed");
        require(stake.credits(MINER_B) == 5.5 ether + 10 * fee, "all but the fee back, bond back, bounty");
        require(stake.free(MINER_B) == 200 ether - fee - 5.5 ether, "the partner keeps only the fee charge");
        assertVaults();
    }

    /// R4-12 with the economics figures: 100 S, k = 9, the client's own wallet silent at rank 2. The discloser
    /// gets its 35.75 S, the treasury the 19.25 S commission on it, 5 S are burned: the wallet pays 60 S.
    function testR4_12ASilentClientWalletPaysTheCommissionOnAHundredSonicJob() public {
        fundStake(MINER_A, 600 ether);
        fundStake(MINER_B, 600 ether);
        bytes32 id = market.openJob{value: 100 ether}(bondedSpec(100 ether, 2, 9, 600, 1 days, 1 hours));
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, TRUE_DIGEST);
        reveal(id, MINER_A, TRUE_DIGEST);
        vm.warp(time() + 10 minutes);
        market.timeoutAssignment(id, MINER_B);
        vm.warp(time() + 1 hours);
        market.finalize(id);
        require(stake.credits(MINER_A) == 35.75 ether, "the discloser's share");
        require(escrow.credits(TREASURY) == 19.25 ether, "the commission on it");
        require(stake.free(MINER_B) == 800 ether - 60 ether && stake.totalBurned() == 5 ether, "60 S, 5 S burned");
        assertVaults();
    }

    /// R4-11: three miners need a stake multiple of at least 5, at which the last rank's lock covers one fee and
    /// the two other ranks' shares grossed up by their commission. Two silent ranks of a trio at k = 5.
    function testR4_11ThreeMinersNeedAMultipleOfFiveAndTheSmallestLockCoversTheCharge() public {
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(bondedSpec(REWARD, 3, 4, 600, 1 days, 1 hours));
        bytes32 id = market.openJob{value: REWARD}(bondedSpec(REWARD, 3, 5, 600, 1 days, 1 hours));
        admit(id, MINER_A);
        admit(id, MINER_B);
        admit(id, MINER_C);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, TRUE_DIGEST);
        commit(id, MINER_C, TRUE_DIGEST);
        reveal(id, MINER_A, TRUE_DIGEST);
        reveal(id, MINER_B, TRUE_DIGEST);
        uint256 lock = market.locks(id, MINER_C);
        vm.warp(time() + 10 minutes);
        market.timeoutAssignment(id, MINER_C);
        // Shares 2.6 S + 2.275 S, grossed up 7.5 S, plus a 0.5 S fee: 8 S against a lock of 5 x 1.625 S.
        require(lock == 8.125 ether && stake.free(MINER_C) == 200 ether - 8 ether, "the lock covers the charge");
        vm.warp(time() + 1 hours);
        market.finalize(id);
        require(stake.credits(MINER_A) == 2.6 ether && stake.credits(MINER_B) == 2.275 ether, "shares paid");
        require(escrow.credits(TREASURY) == 2.625 ether && stake.totalBurned() == 0.5 ether, "commission, fee");
        assertVaults();
    }

    /// R4-1b: an escalation whose seed nobody records in a day ends neutral; a lapsed appeal leaves the first
    /// ruling and its bond is not repaid.
    function testR4_1LapsedEscalationIsNeutralAndALapsedAppealKeepsTheFirstRuling() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, GARBAGE);
        market.escalate(id);
        vm.warp(jury.getRound(id, 0).seedDeadline);
        vm.expectEmit();
        emit SeedLapsed(id, 0);
        vm.expectEmit();
        emit CaseFinal(id, false, bytes32(0));
        jury.draw(id);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "neutral");
        require(stake.free(MINER_A) == 200 ether && stake.free(MINER_B) == 200 ether, "nobody charged");

        bytes32 second = quorum(GARBAGE);
        uint256 bond = challenge(second);
        seat(second, 0, SEED);
        voteAndRule(second, 0, uniform(5, TRUE_DIGEST));
        uint256 appealBond = jury.APPEAL_SIZE() * market.jurorFee(second);
        vm.prank(APPELLANT);
        jury.appeal{value: appealBond}(second);
        vm.warp(jury.getRound(second, 1).seedDeadline);
        jury.draw(second);
        require(jury.getRound(second, 1).isLapsed, "the appeal lapsed");
        uint256 burned = stake.totalBurned();
        market.resolve(second);
        require(market.getJob(second).status == Market.Status.Cancelled, "the first ruling (conviction) stands");
        require(stake.credits(APPELLANT) == 0, "the appeal bond is not repaid");
        require(stake.credits(CHALLENGER) == 2 * bond, "the challenger is paid as the first ruling says");
        require(stake.totalBurned() > burned + appealBond - 5 * market.jurorFee(second), "the bond is burned");
        assertVaults();
    }

    /// R4-1b: a case cannot outlive the bonds. A quorum held by a late `expire` has its challenge window counted
    /// from the expiry, and a case opened late by `expire` takes its seed deadline from the latest moment the job
    /// could have opened one.
    function testR4_1ALateExpiryCannotStretchTheJobsLife() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        uint64 expiresAt = market.getJob(id).spec.expiresAt;
        vm.warp(expiresAt + 30 days);
        vm.expectEmit();
        emit JobChallengeable(id, TRUE_DIGEST, expiresAt + 1 hours);
        market.expire(id);
        require(market.disclosedAt(id) == expiresAt, "disclosure no later than the expiry");
        market.finalize(id);

        bytes32 second = openBonded(REWARD, 2, 9);
        pair(second, TRUE_DIGEST, GARBAGE);
        uint64 secondExpiry = market.getJob(second).spec.expiresAt;
        vm.warp(secondExpiry + 30 days);
        market.expire(second);
        require(
            jury.getRound(second, 0).seedDeadline == secondExpiry + 1 hours + jury.SEED_SECONDS(), "deadline anchored"
        );
        vm.roll(vm.getBlockNumber() + 10);
        jury.draw(second);
        require(jury.getRound(second, 0).isLapsed, "the late case lapses at once: neutral");
        market.resolve(second);
        require(market.getJob(second).status == Market.Status.Cancelled, "neutral");
    }

    /// R4-2(b): the client's own bond does not count towards the creation gate.
    function testR4_2TheClientsOwnBondDoesNotAdmitItsJob() public {
        dropIdleReserve();
        for (uint256 i; i < pool.length; ++i) {
            vm.prank(pool[i]);
            stake.setJurorBond(0);
        }
        fundStake(address(this), 16 * 5.5 ether);
        stake.setJurorBond(16 * 5.5 ether);
        nextBlock();
        vm.expectRevert(DispatJury.ShallowPool.selector);
        openBonded(REWARD, 2, 9);
        uint256 fee = 0.5 ether;
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.admit(keccak256("probe"), OUTSIDER, fee, uint64(vm.getBlockNumber()));
        vm.prank(address(market));
        vm.expectRevert(DispatJury.ShallowPool.selector);
        jury.admit(keccak256("probe"), OUTSIDER, fee + 1, uint64(vm.getBlockNumber()));
        vm.prank(address(market));
        jury.admit(keccak256("probe"), OUTSIDER, fee, uint64(vm.getBlockNumber()));
        require(jury.reserved() == 16 * 5.5 ether, "the whole pool is reserved for the probe");
    }

    /// R4-2(a): a cut bond is released only after JUROR_RELEASE_SECONDS, and a rise takes it back first.
    function testR4_2ACutBondIsReleasedAfterTheLongestJobAndARiseTakesItBackFirst() public {
        address juror = pool[0];
        vm.prank(juror);
        stake.setJurorBond(4 ether);
        require(stake.jurorBond(juror) == 4 ether && stake.releasingBond(juror) == 6 ether, "cut counts at once");
        require(stake.lockableBond(juror) == 10 ether, "but stays lockable");
        vm.prank(juror);
        stake.setJurorBond(7 ether);
        require(stake.releasingBond(juror) == 3 ether && stake.free(juror) == 0, "a rise takes the cut back first");
        uint64 releaseAt = stake.releaseAt(juror);
        require(releaseAt == time() + stake.JUROR_RELEASE_SECONDS(), "release after the longest bonded job");
        require(stake.JUROR_RELEASE_SECONDS() == 15 days + 6 hours, "15 d 6 h");
        vm.warp(releaseAt - 1);
        vm.prank(juror);
        vm.expectRevert(DispatStake.NotReady.selector);
        stake.releaseJurorBond();
        vm.warp(releaseAt);
        vm.prank(juror);
        stake.releaseJurorBond();
        require(stake.free(juror) == 3 ether && stake.releasingBond(juror) == 0, "released to free stake");
        require(stake.totalReleasing() == 0 && stake.totalBonded() == IDLE_RESERVE_BOND + 23 * 10 ether + 7 ether);
    }

    /// m5, n2, e4 m4: a silence needs every slot committed, and on a silenced job only a committer the silence
    /// charged may challenge: not a miner that reported a failure and was excused (its evidence hash sits where a
    /// commitment would). m10: inputs can be announced while the job is silenced. m11: the silencing is an event.
    function testm5m10m11OnlyASilentCommitterChallengesASilencedJob() public {
        bytes32 id = market.openJob{value: REWARD}(bondedSpec(REWARD, 3, 9, 600, 1 days, 1 hours));
        address failed = address(0xFA11);
        fundStake(failed, 200 ether);
        admit(id, MINER_A);
        admit(id, MINER_B);
        admit(id, failed);
        vm.prank(failed);
        market.reportFailure(id, keccak256("evidence"));
        market.excuseFailure(id, failed);
        admit(id, MINER_C);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, TRUE_DIGEST);
        commit(id, MINER_C, TRUE_DIGEST);
        reveal(id, MINER_A, TRUE_DIGEST);
        vm.warp(time() + 10 minutes);
        vm.expectEmit();
        emit JobSilenced(id, TRUE_DIGEST, uint64(time()) + 1 hours);
        market.timeoutAssignment(id, MINER_B);
        require(market.getJob(id).status == Market.Status.Silenced, "silenced once every slot committed");
        vm.prank(MINER_A);
        market.announceInputs(id, "https://example.org/offer");
        uint256 bond = 5 * market.jurorFee(id);
        vm.deal(failed, bond);
        vm.prank(failed);
        vm.expectRevert(Market.Unauthorized.selector);
        market.challenge{value: bond}(id);
        vm.deal(MINER_B, bond);
        vm.prank(MINER_B);
        market.challenge{value: bond}(id);
    }

    /// R4-1: a seed block whose hash reads as zero, or one past the horizon, only schedules another.
    function testR4_1AZeroOrLapsedSeedBlockIsRescheduled() public {
        bytes32 id = quorum(GARBAGE);
        challenge(id);
        DispatJury.Round memory r = jury.getRound(id, 0);
        vm.roll(r.drawBlock);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.draw(id);
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, bytes32(0));
        vm.expectEmit();
        emit SeedRescheduled(id, 0, uint64(r.drawBlock + 1 + jury.DRAW_DELAY_BLOCKS()), 1);
        jury.draw(id);
        r = jury.getRound(id, 0);
        require(r.reschedules == 1, "the reschedule is counted");
        vm.roll(r.drawBlock + 256);
        vm.setBlockhash(r.drawBlock, SEED);
        jury.draw(id);
        require(jury.getRound(id, 0).seed == SEED, "the last block inside the horizon records the seed");
    }
}
