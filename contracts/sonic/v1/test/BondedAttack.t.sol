// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {BondedBase} from "./BondedBase.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatCommission} from "../src/DispatCommission.sol";

/// A contract with an `attach` function was all the marketplace asked of its jury. This one would use the jury's
/// rights over the stake vault to move a staker's bond to its owner; the vault now accepts only the pinned jury.
contract RoguJury {
    DispatStake public stake;
    address private immutable owner = msg.sender;

    function attach(DispatStake stakeContract) external {
        stake = stakeContract;
    }

    function take(address victim) external {
        bytes32 pot = keccak256("rogue pot");
        stake.slashSeat(victim, 0, stake.jurorBond(victim), pot);
        stake.payPot(pot, owner, stake.pots(pot));
    }
}

/// Regression traces of the post-verification of the bonded open market (findings/verify-sol-bonded.md). Each test
/// replays a reported trace; the finding id is the name prefix. Every trace now reverts or fails to profit.
contract BondedAttackTest is BondedBase {
    uint256 private constant REWARD = 10 ether;
    bytes32 private constant SEED = keccak256("a block hash nobody chose");
    address private constant WHALE = address(0xF1A5);

    function setUp() public {
        deploy();
        fundStake(MINER_A, 200 ether);
        fundStake(MINER_B, 200 ether);
    }

    function garbageQuorum() private returns (bytes32 id) {
        id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
    }

    function expectGarbageConvicted(bytes32 id, uint256 bond) private {
        require(stake.free(MINER_A) == 200 ether - 9 * 3.575 ether, "the garbage quorum loses its locks");
        require(stake.free(MINER_B) == 200 ether - 9 * 2.925 ether, "both of them");
        require(escrow.credits(MINER_A) == 0 && escrow.credits(MINER_B) == 0, "and is not paid");
        require(stake.credits(CHALLENGER) == 2 * bond && clientRefund(id) == REWARD, "challenger and client whole");
        assertVaults();
    }

    /// Fixed since revision R2: bond that holds no usable ticket - raised in the
    /// challenge block, split below one seat lock, or held by a wallet that reserved the job - no longer starves
    /// the jury. With all three at once the honest pool is seated and convicts.
    function testFixed_BondWithoutUsableTicketsNoLongerUnseatsTheJury() public {
        for (uint160 i; i < 200; ++i) {
            address dust = address(0xD00000 + i);
            fundStake(dust, 5.49 ether);
            vm.prank(dust);
            stake.setJurorBond(5.49 ether);
        }
        fundStake(WHALE, 30_000 ether);
        vm.prank(WHALE);
        stake.setJurorBond(2_640 ether);
        addHonestJurors(12, 11 ether);
        bytes32 id = openBonded(REWARD, 2, 9);
        vm.prank(WHALE);
        market.claim(id);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        nextBlock();
        vm.prank(WHALE);
        stake.setJurorBond(29_000 ether);
        uint256 bond = challenge(id);
        vm.prank(WHALE);
        stake.setJurorBond(2_640 ether);
        drawSeed(id, SEED);
        vm.prank(WHALE);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.claimSeat(id, 0);
        claimAll(id, 0);
        closeClaims(id, 0);
        require(seatedJurors(id, 0).length == 5, "seated");
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(id);
        expectGarbageConvicted(id, bond);
    }

    /// B1, fixed. The quorum's own wallet still takes the one challenge slot, but a lapsed seed block (or one whose
    /// hash reads as zero) only schedules a new one and never unseats the round. The honest client, alone, records
    /// the seed and carries the case through every step; the honest pool convicts.
    function testB1_LapsedSeedBlocksNoLongerVoidTheJuryAndAnyoneCarriesTheCase() public {
        addHonestJurors(24, 11 ether);
        bytes32 id = garbageQuorum();
        address accomplice = address(0xACC0);
        uint256 bond = 5 * market.jurorFee(id);
        vm.deal(accomplice, bond);
        vm.prank(accomplice);
        market.challenge{value: bond}(id);
        // One challenge per job: the honest client's is refused, so the case must run without the challenger.
        vm.prank(CHALLENGER);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge{value: bond}(id);
        for (uint256 i; i < 3; ++i) {
            vm.roll(jury.getRound(id, 0).drawBlock + 257);
            vm.prank(accomplice);
            jury.draw(id);
        }
        DispatJury.Round memory r = jury.getRound(id, 0);
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, bytes32(0));
        jury.draw(id);
        r = jury.getRound(id, 0);
        require(!r.isUnseated && !r.isLapsed, "lapses do not count towards unseating");
        require(jury.getCase(id).phase == DispatJury.Phase.Seeding, "still waiting for a recorded seed");
        // The client (this contract) records the seed; outsiders do the rest; the accomplice does nothing.
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, SEED);
        jury.draw(id);
        claimAll(id, 0);
        closeClaims(id, 0);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(id);
        require(stake.free(MINER_A) == 200 ether - 9 * 3.575 ether, "the garbage quorum loses its locks");
        require(stake.free(MINER_B) == 200 ether - 9 * 2.925 ether, "both of them");
        require(escrow.credits(MINER_A) == 0 && clientRefund(id) == REWARD, "unpaid, client refunded");
        require(stake.credits(accomplice) == 2 * bond, "the accomplice's bounty is far below the quorum's loss");
        assertVaults();
    }

    /// B1 / R4-1b. When nobody at all records a seed for a day, the round lapses: the paid digest stands, as it
    /// would have without the challenge, and the parked bond is burned. Parking the slot never pays.
    function testB1_ACaseNobodyDrawsLapsesAndTheParkedBondIsLost() public {
        addHonestJurors(24, 11 ether);
        bytes32 id = garbageQuorum();
        address accomplice = address(0xACC0);
        uint256 bond = 5 * market.jurorFee(id);
        vm.deal(accomplice, bond);
        vm.prank(accomplice);
        market.challenge{value: bond}(id);
        DispatJury.Round memory r = jury.getRound(id, 0);
        vm.warp(r.seedDeadline - 1);
        vm.roll(r.drawBlock + 300);
        vm.prank(OUTSIDER);
        jury.draw(id);
        require(!jury.getRound(id, 0).isLapsed, "before the deadline a lapse only reschedules");
        vm.warp(r.seedDeadline);
        vm.prank(OUTSIDER);
        jury.draw(id);
        require(jury.getRound(id, 0).isLapsed && !jury.getRound(id, 0).isUnseated, "lapsed, not unseated");
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(escrow.credits(MINER_A) == 3.575 ether, "every party stayed away: the paid digest stands");
        require(stake.credits(accomplice) == 0 && stake.totalBurned() == bond, "the parked bond is burned");
        assertVaults();
    }

    /// M5, fixed. The stake vault accepts only a jury whose runtime code hash is DispatJury's, so a deployer's own
    /// "jury" cannot be wired to the vault and the marketplace naming it fails to deploy.
    function testM5_AMarketplaceWithItsOwnJuryContractCannotBeDeployed() public {
        address deployer = address(0xD3B107E4);
        vm.startPrank(deployer);
        RoguJury rogue = new RoguJury();
        vm.expectRevert(DispatStake.Unauthorized.selector);
        new Market(TREASURY, DispatJury(address(rogue)), DispatCommission.Kind.PercentOfTotal, 3500);
        vm.stopPrank();
        require(address(jury).codehash == stake.JURY_CODE_HASH(), "the genuine jury carries the pinned hash");
        require(keccak256(type(DispatJury).runtimeCode) == stake.JURY_CODE_HASH(), "pinned to the compiled jury");
    }

    /// m1, fixed. Only a marketplace deployed in a transaction of the jury's own deployer attaches it, so nobody can
    /// take a fresh jury between the two deployments.
    function testm1_NobodyElseAttachesAFreshJury() public {
        DispatJury fresh = new DispatJury();
        vm.prank(OUTSIDER, OUTSIDER);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        fresh.attach(DispatStake(address(1)));
        Market other = new Market(TREASURY, fresh, DispatCommission.Kind.PercentOfTotal, 3500);
        require(fresh.marketplace() == address(other) && other.stake().jury() == address(fresh), "wired");
    }

    /// M1 / R4-2, fixed. A bonded job is refused unless bond standing before its creation block, outside its
    /// client, covers 16 seat locks. Jurors that bond afterwards make later jobs possible.
    function testM1_AJobWithAnEmptyJurorPoolIsRefused() public {
        dropIdleReserve();
        vm.expectRevert(DispatJury.ShallowPool.selector);
        openBonded(REWARD, 2, 9);
        addHonestJurors(15, 5.5 ether);
        vm.expectRevert(DispatJury.ShallowPool.selector);
        openBonded(REWARD, 2, 9);
        addHonestJurors(1, 5.5 ether);
        openBonded(REWARD, 2, 9);
    }

    /// M1 / R4-2, fixed. A bond cut after a job's creation stays lockable for that job, so the pool that admitted
    /// the job still judges it: every juror leaving the pool at once changes nothing for this challenge.
    function testM1_JurorsLeavingAfterCreationStillJudgeTheJob() public {
        addHonestJurors(24, 11 ether);
        bytes32 id = garbageQuorum();
        for (uint256 i; i < pool.length; ++i) {
            vm.prank(pool[i]);
            stake.setJurorBond(0);
        }
        require(stake.totalBonded() == IDLE_RESERVE_BOND, "no new job counts the leavers");
        vm.prank(pool[0]);
        vm.expectRevert(DispatStake.NotReady.selector);
        stake.releaseJurorBond();
        nextBlock();
        uint256 bond = challenge(id);
        drawSeed(id, SEED);
        claimAll(id, 0);
        closeClaims(id, 0);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(id);
        expectGarbageConvicted(id, bond);
    }

    /// M1, fixed: 24 jurors with 11 S each hold no ticket for a 100 S job, whose seat lock is 55 S; the job is
    /// refused instead of paying any quorum.
    function testM1_AJobWhoseSeatLockExceedsEveryBondIsRefused() public {
        dropIdleReserve();
        addHonestJurors(24, 11 ether);
        vm.expectRevert(DispatJury.ShallowPool.selector);
        market.openJob{value: 100 ether}(bondedSpec(100 ether, 2, 9, 600, 1 days, 1 hours));
    }

    /// M1, the original attack with the original pool: eight one-seat jurors admit no job; sixteen admit exactly one
    /// (R5-1(a): it reserves all sixteen seat locks), so a second job whose garbage the first case's jurors could
    /// not judge is refused at creation. Once the first job is resolved its reservation is free again, and the
    /// second job is admitted, challenged, seated and convicted.
    function testM1_JurorsServingOnOneCaseLeaveEnoughForTheNext() public {
        dropIdleReserve();
        addHonestJurors(8, 5.5 ether);
        vm.expectRevert(DispatJury.ShallowPool.selector);
        openBonded(REWARD, 2, 9);
        addHonestJurors(8, 5.5 ether);
        bytes32 first = openBonded(REWARD, 2, 9);
        require(jury.reserved() == 16 * 5.5 ether, "the first job reserves the whole pool");
        vm.expectRevert(DispatJury.ShallowPool.selector);
        market.openJob{value: REWARD}(bondedSpec(REWARD, 2, 9, 600, 1 days, 3 hours));
        pair(first, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(first, TRUE_DIGEST);
        challenge(first);
        require(seat(first, 0, SEED).length == 5, "the first jury is seated and voting");
        voteAndRule(first, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(first);
        require(jury.reserved() == 0, "released at resolve");
        uint256 paid = escrow.credits(MINER_A);
        bytes32 second = market.openJob{value: REWARD}(bondedSpec(REWARD, 2, 9, 600, 1 days, 3 hours));
        pair(second, GARBAGE, GARBAGE);
        market.accept(second, GARBAGE);
        uint256 bond = challenge(second);
        require(seat(second, 0, keccak256("other")).length == 5, "the second jury is seated");
        voteAndRule(second, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(second);
        require(stake.credits(CHALLENGER) == 2 * bond && escrow.credits(MINER_A) == paid, "the garbage is convicted");
    }

    /// M2 / R4-3, fixed. Two seats for the paid garbage, two for the true digest and one absentee still uphold the
    /// paid digest (conviction needs three of five seats on one digest), but no juror that voted is slashed: only
    /// the absentee pays, every voter is paid its fee, and the challenger pays only the fees.
    function testM2_WithoutAMajorityOnlyTheAbsentJurorIsSlashed() public {
        addHonestJurors(16, 5.5 ether);
        bytes32 id = garbageQuorum();
        uint256 bond = challenge(id);
        address[] memory seated = seat(id, 0, SEED);
        bytes32[] memory digests = new bytes32[](5);
        digests[0] = GARBAGE;
        digests[1] = GARBAGE;
        digests[2] = TRUE_DIGEST;
        digests[3] = TRUE_DIGEST;
        voteAndRule(id, 0, digests);
        closeAndResolve(id);
        uint256 fee = market.jurorFee(id);
        require(escrow.credits(MINER_A) == 3.575 ether, "the paid digest stands without a majority against it");
        require(stake.jurorBond(seated[2]) == 5.5 ether && stake.credits(seated[2]) == fee, "honest juror paid");
        require(stake.jurorBond(seated[3]) == 5.5 ether && stake.credits(seated[3]) == fee, "so is the other");
        require(stake.credits(seated[0]) == fee && stake.credits(seated[1]) == fee, "the other voters too");
        require(stake.jurorBond(seated[4]) == 5.5 ether - 3 * fee, "the absentee pays three fees");
        require(stake.credits(CHALLENGER) == bond - 4 * fee, "the challenger pays the four fees");
        assertVaults();
    }

    /// M3 / R4-4, fixed. A first-round juror cannot claim an appeal seat; the appeal is seated from the rest of the
    /// pool, which the creation gate requires to exist.
    function testM3_FirstRoundJurorsCannotSitOnTheAppeal() public {
        addHonestJurors(4, 22 ether);
        addHonestJurors(16, 5.5 ether);
        bytes32 id = garbageQuorum();
        challenge(id);
        address[] memory first = seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, GARBAGE));
        uint256 appealBond = jury.APPEAL_SIZE() * market.jurorFee(id);
        vm.prank(APPELLANT);
        jury.appeal{value: appealBond}(id);
        drawSeed(id, SEED);
        DispatJury.Seat[] memory sat = jury.getSeats(id, 0);
        (uint256 ticket,) = satTicket(id, sat[0].juror, sat);
        vm.prank(sat[0].juror);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.claimSeat(id, ticket);
        claimAll(id, 1);
        closeClaims(id, 1);
        DispatJury.Seat[] memory appeal = jury.getSeats(id, 1);
        require(appeal.length == 11, "the appeal is seated");
        // e4 M1: only the tickets that sat are barred, so a first-round wallet's other tickets may sit.
        for (uint256 i; i < appeal.length; ++i) {
            uint256 t;
            while (jury.ticketKey(id, 1, appeal[i].juror, t) != appeal[i].key) ++t;
            bytes32 key = jury.ticketKey(id, 0, appeal[i].juror, t);
            for (uint256 j; j < sat.length; ++j) {
                require(sat[j].key != key, "no first-round ticket on the appeal");
            }
        }
        first;
    }

    /// The ticket of `juror` that sat in the first round.
    function satTicket(bytes32 id, address juror, DispatJury.Seat[] memory sat)
        private
        view
        returns (uint256 ticket, bool found)
    {
        for (; ticket < 64; ++ticket) {
            bytes32 key = jury.ticketKey(id, 0, juror, ticket);
            for (uint256 j; j < sat.length; ++j) {
                if (sat[j].key == key) return (ticket, true);
            }
        }
    }

    /// M4 / R4-5, fixed. A client's silent second wallet now pays the discloser's share grossed up by its
    /// commission: the treasury gets 1.925 S, the commission on the 3.575 S share. The wallet's charge is 6.0 S
    /// (was 4.075 S); through finalize the client pays 7.075 S. What remains cheaper is the commission on the
    /// silent wallet's own share (1.575 S) less the burned fee, for a result nobody verified.
    function testM4_AClientsSilentSecondWalletPaysTheCommission() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, GARBAGE);
        reveal(id, MINER_A, TRUE_DIGEST);
        vm.warp(time() + 10 minutes);
        vm.prank(OUTSIDER);
        market.timeoutAssignment(id, MINER_B);
        require(market.getJob(id).status == Market.Status.Silenced, "silenced");
        require(clientRefund(id) == REWARD, "the whole reward is back with the client at once");
        vm.warp(time() + 1 hours);
        vm.prank(OUTSIDER);
        market.finalize(id);
        require(stake.credits(MINER_A) == 3.575 ether, "the honest miner has its whole rank share");
        require(escrow.credits(TREASURY) == 1.925 ether, "the commission on that share");
        uint256 clientCost = 200 ether - stake.free(MINER_B);
        require(clientCost == 6 ether && stake.totalBurned() == 0.5 ether, "grossed-up share plus one burned fee");
        assertVaults();
    }

    /// Fixed since revision R2: a discloser that revealed garbage is no longer paid
    /// unchecked from an honest miner's stake. The silent miner challenges inside the window, the jury convicts,
    /// and it gets back what it paid beyond one fee; missing the disclosure window still costs it that fee.
    function testFixed_ASilentMinerChallengesAGarbageDiscloserAndGetsItsShareBack() public {
        addHonestJurors(16, 5.5 ether);
        bytes32 id = openBonded(REWARD, 2, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, GARBAGE);
        commit(id, MINER_B, TRUE_DIGEST);
        reveal(id, MINER_A, GARBAGE);
        vm.warp(time() + 10 minutes - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.timeoutAssignment(id, MINER_B);
        vm.warp(time() + 1);
        market.timeoutAssignment(id, MINER_B);
        require(stake.free(MINER_B) == 200 ether - 6 ether, "grossed-up share and fee held");
        uint256 bond = 5 * market.jurorFee(id);
        vm.deal(MINER_A, bond);
        vm.prank(MINER_A);
        vm.expectRevert(Market.Unauthorized.selector);
        market.challenge{value: bond}(id);
        vm.deal(MINER_B, bond);
        vm.prank(MINER_B);
        market.challenge{value: bond}(id);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(id);
        seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(id);
        require(stake.credits(MINER_A) == 0 && stake.locked(MINER_A) == 0, "garbage unpaid and slashed");
        require(stake.free(MINER_A) == 200 ether - 9 * 3.575 ether, "its whole lock");
        require(stake.credits(MINER_B) == 5.5 ether + 2 * bond, "all but the fee back, bond back, bounty");
        require(escrow.credits(TREASURY) == 0, "no commission on a convicted result");
        require(market.getJob(id).status == Market.Status.Expired, "ended");
        vm.expectRevert(Market.NotReady.selector);
        market.resolve(id);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(id);
        assertVaults();
    }

    /// m2, fixed. A miner that committed while the other slot never filled denied no quorum: it is no longer
    /// charged a fee for missing the late window.
    function testm2_ALoneCommitterIsNoLongerCharged() public {
        bytes32 id = market.openJob{value: REWARD}(bondedSpec(REWARD, 2, 9, 600, 7 days, 1 hours));
        admit(id, MINER_A);
        commit(id, MINER_A, TRUE_DIGEST);
        uint256 expiresAt = time() + 7 days;
        vm.warp(expiresAt - 11 minutes - 1);
        vm.expectRevert(Market.NotReady.selector);
        vm.prank(MINER_A);
        market.reveal(id, TRUE_DIGEST, SALT);
        vm.warp(expiresAt);
        vm.prank(OUTSIDER);
        market.expire(id);
        require(stake.free(MINER_A) == 200 ether && stake.totalBurned() == 0, "nothing burned");
        require(clientRefund(id) == REWARD, "the client is refunded");
    }

    /// m3, fixed. A seated juror's first commit seats the jury itself, and the windows run from the end of the
    /// claims, so nobody needs `seatJury` to vote and the honest jury convicts.
    function testm3_JurorsVoteWithoutAnyoneCallingSeatJury() public {
        addHonestJurors(24, 11 ether);
        bytes32 id = garbageQuorum();
        uint256 bond = challenge(id);
        drawSeed(id, SEED);
        claimAll(id, 0);
        DispatJury.Round memory r = jury.getRound(id, 0);
        address[] memory seated = seatedJurors(id, 0);
        vm.warp(r.claimEnd + 600);
        bytes32 commitment = jury.voteCommitment(id, 0, seated[0], TRUE_DIGEST, SALT);
        vm.prank(seated[0]);
        jury.commitVote(id, commitment);
        require(jury.getCase(id).phase == DispatJury.Phase.Voting, "the first commit seated the jury");
        r = jury.getRound(id, 0);
        require(r.commitEnd == r.claimEnd + 600 + 1 hours, "windows from the end of the claims");
        for (uint256 i = 1; i < seated.length; ++i) {
            if (isRepeat(seated, i)) continue;
            commitment = jury.voteCommitment(id, 0, seated[i], TRUE_DIGEST, SALT);
            vm.prank(seated[i]);
            jury.commitVote(id, commitment);
        }
        vm.warp(r.commitEnd);
        for (uint256 i; i < seated.length; ++i) {
            if (isRepeat(seated, i)) continue;
            vm.prank(seated[i]);
            jury.revealVote(id, TRUE_DIGEST, SALT);
        }
        vm.warp(r.revealEnd);
        vm.prank(OUTSIDER);
        jury.rule(id);
        closeAndResolve(id);
        expectGarbageConvicted(id, bond);
    }
}
