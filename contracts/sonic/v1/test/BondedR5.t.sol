// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {BondedBase} from "./BondedBase.sol";
import {DispatCommission} from "../src/DispatCommission.sol";

/// A contract the jury's deployer is tricked into calling between its two deployments.
contract AttachTrap {
    function poke(DispatJury fresh) external {
        fresh.attach(DispatStake(address(0xBAD)));
    }
}

/// Round R5: the security re-check's traces (findings/verify-sol-bonded-final.md F1, n1 to n7, L24) and the
/// economics re-check's (e4: EconR4, fragmentation) as regressions, with the pools they were found with. A pass
/// means the attack no longer pays or no longer happens.
contract BondedR5Test is BondedBase {
    uint256 private constant REWARD = 10 ether;
    uint256 private constant FEE = 0.5 ether;
    uint256 private constant LOCK = 5.5 ether;
    uint256 private constant RESERVATION = 16 * LOCK;
    bytes32 private constant SEED = keccak256("a block hash nobody chose");
    address private constant DECOY_CLIENT = address(0xDEC0);
    address private constant DECOY_X = address(0xDEC1);
    address private constant DECOY_Y = address(0xDEC2);
    address private constant ATTACKER_BOND = address(0xA77B);

    function setUp() public {
        deploy();
        fundStake(MINER_A, 200 ether);
        fundStake(MINER_B, 200 ether);
        fundStake(MINER_C, 200 ether);
    }

    function specAt(uint256 reward, uint8 matches, uint8 multiple) private returns (MarketTypes.JobSpec memory) {
        return bondedSpec(reward, matches, multiple, 600, 1 days, 1 hours);
    }

    function openAs(address client, uint256 reward, uint8 matches, uint8 multiple) private returns (bytes32 id) {
        vm.deal(client, client.balance + reward);
        vm.prank(client);
        id = market.openJob{value: reward}(specAt(reward, matches, multiple));
    }

    function admitAs(address client, bytes32 id, address miner) private {
        vm.prank(miner);
        market.claim(id);
        vm.prank(client);
        market.confirm(id, miner);
    }

    function challengeAs(address who, bytes32 id) private returns (uint256 bond) {
        bond = 5 * market.jurorFee(id);
        vm.deal(who, who.balance + bond);
        vm.prank(who);
        market.challenge{value: bond}(id);
    }

    function appealAs(address who, bytes32 id) private returns (uint256 bond) {
        bond = 11 * market.jurorFee(id);
        vm.deal(who, who.balance + bond);
        vm.prank(who);
        jury.appeal{value: bond}(id);
    }

    /// Bond that never claims, placed by the attacker after the victim's job exists, so that its decoys are admitted.
    function attackerBond(uint256 bond) private {
        fundStake(ATTACKER_BOND, bond);
        vm.prank(ATTACKER_BOND);
        stake.setJurorBond(bond);
        nextBlock();
    }

    /// One decoy: the attacker's client and two miner wallets reveal different digests and escalate; no inputs.
    function decoy(uint256 reward) private returns (bytes32 id) {
        id = openAs(DECOY_CLIENT, reward, 2, 3);
        admitAs(DECOY_CLIENT, id, DECOY_X);
        admitAs(DECOY_CLIENT, id, DECOY_Y);
        commit(id, DECOY_X, keccak256("x"));
        commit(id, DECOY_Y, keccak256("y"));
        reveal(id, DECOY_X, keccak256("x"));
        reveal(id, DECOY_Y, keccak256("y"));
        vm.prank(OUTSIDER);
        market.escalate(id);
    }

    function decoyStake() private view returns (uint256) {
        return stake.free(DECOY_X) + stake.free(DECOY_Y);
    }

    /// F1 trace A, the reviewer's pool: twenty one-seat honest jurors (110 S). The victim's job reserves 88 S of it,
    /// so the attacker's decoys are refused at creation and cannot occupy the seats the victim's case needs.
    function testF1_DecoysAreRefusedWhileTheVictimsReservationHoldsThePool() public {
        dropIdleReserve();
        addHonestJurors(20, LOCK);
        fundStake(DECOY_X, 100 ether);
        fundStake(DECOY_Y, 100 ether);
        bytes32 victim = openBonded(REWARD, 2, 9);
        require(jury.reservations(victim) == RESERVATION && jury.reserved() == RESERVATION, "reserved");
        pair(victim, GARBAGE, GARBAGE);
        market.accept(victim, GARBAGE);
        vm.deal(DECOY_CLIENT, REWARD);
        vm.prank(DECOY_CLIENT);
        vm.expectRevert(DispatJury.ShallowPool.selector);
        market.openJob{value: REWARD}(specAt(REWARD, 2, 3));
        uint256 bond = challenge(victim);
        require(seat(victim, 0, SEED).length == 5, "the victim's case is seated");
        voteAndRule(victim, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(victim);
        require(stake.credits(CHALLENGER) == 2 * bond && escrow.credits(MINER_A) == 0, "the garbage is convicted");
        require(jury.reserved() == 0, "released");
        assertVaults();
    }

    /// F1 trace A with the attacker's own idle bond behind four decoys (352 S, placed after the victim's job). The
    /// honest jurors claim every decoy and vote NO_INPUTS; the victim's challenge goes unseated and the garbage is
    /// paid 6.5 S, but each seated neutral decoy costs its miners five fees, burned: 10 S. The attack loses money.
    function testF1_DecoysBackedByTheAttackersOwnBondCostMoreThanTheGarbageEarns() public {
        dropIdleReserve();
        addHonestJurors(20, LOCK);
        fundStake(DECOY_X, 100 ether);
        fundStake(DECOY_Y, 100 ether);
        bytes32 victim = openBonded(REWARD, 2, 9);
        pair(victim, GARBAGE, GARBAGE);
        market.accept(victim, GARBAGE);
        attackerBond(4 * RESERVATION);
        bytes32[4] memory decoys;
        for (uint256 i; i < 4; ++i) {
            decoys[i] = decoy(REWARD);
            drawSeed(decoys[i], keccak256(abi.encode("decoy", i)));
            claimAll(decoys[i], 0);
        }
        challenge(victim);
        drawSeed(victim, SEED);
        require(claimAll(victim, 0) == 0, "every honest wallet is locked by a decoy");
        closeClaims(victim, 0);
        resolveUnseated(victim);
        uint256 garbagePaid = escrow.credits(MINER_A) + escrow.credits(MINER_B);
        require(garbagePaid == 6.5 ether, "the garbage is paid");
        for (uint256 i; i < 4; ++i) {
            closeClaims(decoys[i], 0);
            voteAndRule(decoys[i], 0, uniform(5, jury.NO_INPUTS()));
            closeAndResolve(decoys[i]);
        }
        uint256 decoyCost = 200 ether - decoyStake();
        require(decoyCost == 4 * 5 * FEE, "each seated neutral decoy costs five fees");
        require(stake.totalBurned() == decoyCost, "burned: no seat revealed a digest");
        require(decoyCost > garbagePaid, "the attack does not pay");
        assertVaults();
    }

    /// F1 trace B under R5: an exhausted pool still gives a client an honest miner's result without paying it, but
    /// the four decoys that exhaust it cost the client 10 S, the whole reward it saved.
    function testF1_AnExhaustedPoolCostsTheClientAtLeastTheRewardItSaves() public {
        dropIdleReserve();
        addHonestJurors(20, LOCK);
        fundStake(DECOY_X, 100 ether);
        fundStake(DECOY_Y, 100 ether);
        bytes32 job = openAs(DECOY_CLIENT, REWARD, 2, 9);
        admitAs(DECOY_CLIENT, job, MINER_A);
        admitAs(DECOY_CLIENT, job, MINER_B);
        commit(job, MINER_A, TRUE_DIGEST);
        commit(job, MINER_B, GARBAGE);
        attackerBond(4 * RESERVATION);
        bytes32[4] memory decoys;
        for (uint256 i; i < 4; ++i) {
            decoys[i] = decoy(REWARD);
            drawSeed(decoys[i], keccak256(abi.encode("decoy", i)));
            claimAll(decoys[i], 0);
        }
        reveal(job, MINER_A, TRUE_DIGEST);
        reveal(job, MINER_B, GARBAGE);
        vm.prank(MINER_A);
        market.escalate(job);
        drawSeed(job, SEED);
        require(claimAll(job, 0) == 0, "no seat can be locked");
        closeClaims(job, 0);
        resolveUnseated(job);
        require(market.getJob(job).status == Market.Status.Cancelled, "unseated: neutral, nobody charged for it");
        for (uint256 i; i < 4; ++i) {
            closeClaims(decoys[i], 0);
            voteAndRule(decoys[i], 0, uniform(5, jury.NO_INPUTS()));
            closeAndResolve(decoys[i]);
        }
        require(200 ether - decoyStake() == 4 * 5 * FEE && 4 * 5 * FEE >= REWARD, "the decoys cost the reward");
        assertVaults();
    }

    /// F1 trace C and the reservation limit: twenty one-seat jurors admit one 10 S job; eighty admit five, which
    /// all overlap, are all seated, and are all appealed and seated again; the sixth is refused at creation.
    function testF1_OverlappingCasesUpToTheReservationLimitAreAllSeatedWithTheirAppeals() public {
        dropIdleReserve();
        addHonestJurors(80, LOCK);
        bytes32[5] memory ids;
        for (uint256 i; i < 5; ++i) {
            ids[i] = openBonded(REWARD, 2, 9);
        }
        vm.expectRevert(DispatJury.ShallowPool.selector);
        openBonded(REWARD, 2, 9);
        require(jury.reserved() == 5 * RESERVATION, "five reservations fill the pool");
        for (uint256 i; i < 5; ++i) {
            vm.prank(MINER_A);
            market.claim(ids[i]);
            market.confirm(ids[i], MINER_A);
            vm.prank(MINER_B);
            market.claim(ids[i]);
            market.confirm(ids[i], MINER_B);
            commit(ids[i], MINER_A, GARBAGE);
            commit(ids[i], MINER_B, GARBAGE);
            reveal(ids[i], MINER_A, GARBAGE);
            reveal(ids[i], MINER_B, GARBAGE);
            market.accept(ids[i], GARBAGE);
            challenge(ids[i]);
        }
        for (uint256 i; i < 5; ++i) {
            drawSeed(ids[i], keccak256(abi.encode("case", i)));
            claimAll(ids[i], 0);
        }
        for (uint256 i; i < 5; ++i) {
            closeClaims(ids[i], 0);
            require(jury.getSeats(ids[i], 0).length == 5, "every overlapping case is seated");
            voteAndRule(ids[i], 0, uniform(5, GARBAGE));
            appealAs(APPELLANT, ids[i]);
        }
        for (uint256 i; i < 5; ++i) {
            drawSeed(ids[i], keccak256(abi.encode("appeal", i)));
            claimAll(ids[i], 1);
        }
        for (uint256 i; i < 5; ++i) {
            closeClaims(ids[i], 1);
            require(jury.getSeats(ids[i], 1).length == 11, "every overlapping appeal is seated");
            voteAndRule(ids[i], 1, uniform(11, TRUE_DIGEST));
            vm.prank(OUTSIDER);
            market.resolve(ids[i]);
            require(market.getJob(ids[i]).status == Market.Status.Cancelled, "convicted on appeal");
        }
        require(jury.reserved() == 0, "every reservation released");
        assertVaults();
    }

    /// The reservation is released exactly once on every path a bonded job ends by, and an unfunded job holds none.
    function testReservationIsReleasedOnEveryTerminalPath() public {
        // finalize of an unchallenged quorum
        bytes32 a = openBonded(REWARD, 2, 9);
        pair(a, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(a, TRUE_DIGEST);
        vm.warp(time() + 1 hours);
        market.finalize(a);
        require(jury.reservations(a) == 0, "finalize releases");
        // finalize of a silenced job
        bytes32 b = openBonded(REWARD, 2, 9);
        admit(b, MINER_A);
        admit(b, MINER_B);
        commit(b, MINER_A, TRUE_DIGEST);
        commit(b, MINER_B, TRUE_DIGEST);
        reveal(b, MINER_A, TRUE_DIGEST);
        vm.warp(time() + 10 minutes);
        market.timeoutAssignment(b, MINER_B);
        require(jury.reservations(b) == RESERVATION, "a silenced job can still be challenged: kept");
        vm.warp(time() + 1 hours);
        market.finalize(b);
        require(jury.reservations(b) == 0, "finalize of a silenced job releases");
        // expire without a quorum
        bytes32 c = openBonded(REWARD, 2, 9);
        vm.warp(market.getJob(c).spec.expiresAt);
        market.expire(c);
        require(jury.reservations(c) == 0, "expire releases");
        // cancel
        bytes32 d = openBonded(REWARD, 2, 9);
        market.cancel(d);
        require(jury.reservations(d) == 0, "cancel releases");
        // resolve
        bytes32 e = openBonded(REWARD, 2, 9);
        pair(e, TRUE_DIGEST, GARBAGE);
        market.escalate(e);
        addHonestJurors(5, LOCK);
        require(jury.reservations(e) == RESERVATION, "kept while a case is open");
        drawSeed(e, SEED);
        require(claimAll(e, 0) == 0, "jurors bonded after the job hold no ticket for it");
        closeClaims(e, 0);
        market.resolve(e);
        require(jury.reservations(e) == 0, "resolve releases");
        require(jury.reserved() == 0, "nothing left reserved");
        vm.prank(address(market));
        jury.release(e);
        require(jury.reserved() == 0, "a second release changes nothing");
    }

    /// e4 A2: a job reserves when it is fully funded, a funding that cannot reserve reverts with ShallowPool, and a
    /// withdrawal before work releases; an unfunded job admits no miner.
    function testFundingReservesAndWithdrawingReleases() public {
        address sponsor = address(0x5905);
        vm.deal(sponsor, 1000 ether);
        bytes32 id = market.openJob{value: REWARD / 2}(specAt(REWARD, 2, 9));
        require(jury.reservations(id) == 0, "half funded: nothing reserved");
        vm.prank(MINER_A);
        vm.expectRevert(Market.Unfunded.selector);
        market.claim(id);
        vm.prank(sponsor);
        escrow.fund{value: REWARD / 2}(id);
        require(jury.reservations(id) == RESERVATION, "funding completed: reserved");
        vm.prank(sponsor);
        market.withdrawFunding(id);
        require(jury.reservations(id) == 0 && jury.reserved() == 0, "withdrawn before work: released");
        // A pool that holds one reservation: the second job's funding is refused.
        dropIdleReserve();
        addHonestJurors(16, LOCK);
        bytes32 first = openBonded(REWARD, 2, 9);
        bytes32 second = market.openJob{value: REWARD / 2}(specAt(REWARD, 2, 9));
        vm.prank(sponsor);
        vm.expectRevert(DispatJury.ShallowPool.selector);
        escrow.fund{value: REWARD / 2}(second);
        market.cancel(first);
        vm.prank(sponsor);
        escrow.fund{value: REWARD / 2}(second);
        require(jury.reservations(second) == RESERVATION, "reserved once the pool has room");
    }

    /// R5-1(b): a seated neutral escalation in which no seat revealed a digest is no longer free: the disclosers pay
    /// one fee per seated seat, burned, and the NO_INPUTS seats get their locks back.
    function testANeutralEscalationWithoutAnyDigestCostsTheDisclosersFiveFees() public {
        addHonestJurors(24, LOCK);
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, GARBAGE);
        market.escalate(id);
        address[] memory seated = seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, jury.NO_INPUTS()));
        closeAndResolve(id);
        require(stake.free(MINER_A) == 200 ether - 2.5 * 0.5 ether, "half of five fees");
        require(stake.free(MINER_B) == 200 ether - 2.5 * 0.5 ether, "half of five fees");
        require(stake.totalBurned() == 5 * FEE, "burned");
        for (uint256 i; i < 5; ++i) {
            require(stake.credits(seated[i]) == 0 && stake.seatLocked(seated[i]) == 0, "lock back, no fee");
        }
        require(clientRefund(id) == REWARD, "neutral: refunded");
        assertVaults();
    }

    /// R5-3 / e4 A4: an appeal of a neutral escalation that ends without a strict majority leaves it neutral; its
    /// seats take the no-majority row and are paid from the lost appeal bond only; the miners pay round 0 alone.
    function testAHungAppealOfANeutralEscalationIsPaidByItsBondOnly() public {
        addHonestJurors(24, LOCK);
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, GARBAGE);
        market.escalate(id);
        seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, jury.NO_INPUTS()));
        appealAs(APPELLANT, id);
        address[] memory second = seat(id, 1, keccak256("appeal seed"));
        bytes32[] memory digests = new bytes32[](11);
        for (uint256 i; i < 5; ++i) {
            digests[i] = TRUE_DIGEST;
            digests[5 + i] = GARBAGE;
        }
        voteAndRule(id, 1, digests);
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "still neutral");
        require(stake.free(MINER_A) == 200 ether - 1.25 ether, "the miners pay round 0 only");
        require(stake.free(MINER_B) == 200 ether - 1.25 ether, "the miners pay round 0 only");
        require(stake.credits(APPELLANT) == 0, "the appeal bond is lost");
        for (uint256 i; i < 10; ++i) {
            require(stake.credits(second[i]) == FEE, "every digest-voting appeal seat is paid");
        }
        require(stake.jurorBond(second[10]) == LOCK - 3 * FEE, "the absent appeal seat pays three fees");
        assertVaults();
    }

    /// Economics fact 4, ruled: a hung appeal leaves an escalation's first-round majority in force. The miner the
    /// first round convicted loses its lock and its appeal bond; the honest miner is paid.
    function testAHungAppealLeavesAnEscalationMajorityInForce() public {
        addHonestJurors(24, LOCK);
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, GARBAGE);
        market.escalate(id);
        seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        appealAs(MINER_B, id);
        require(seat(id, 1, keccak256("appeal seed")).length == 11, "appeal seated");
        bytes32[] memory digests = new bytes32[](11);
        for (uint256 i; i < 5; ++i) {
            digests[i] = TRUE_DIGEST;
            digests[5 + i] = keccak256("another digest");
        }
        voteAndRule(id, 1, digests);
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Accepted, "the first majority stands: paid");
        require(escrow.credits(MINER_A) == 3.575 ether && stake.free(MINER_A) == 200 ether, "honest miner paid");
        require(stake.free(MINER_B) == 200 ether - 9 * 2.925 ether, "the convicted miner loses its lock");
        require(stake.credits(MINER_B) == 0, "and its appeal bond");
        assertVaults();
    }

    /// L24 under R5 (the reviewer's trace): a silenced job, a challenge, a first-round conviction, the discloser's
    /// appeal, a hung appeal. The conviction stands; the appeal bond pays every digest-voting appeal seat; the
    /// silent challenger gets its charge back beyond one fee, its bond and the bounty.
    function testL24_AHungAppealOfASilencedConvictionPaysEveryAppealSeat() public {
        addHonestJurors(24, LOCK);
        bytes32 id = openBonded(REWARD, 2, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, GARBAGE);
        commit(id, MINER_B, TRUE_DIGEST);
        reveal(id, MINER_A, GARBAGE);
        vm.warp(time() + 10 minutes);
        vm.prank(OUTSIDER);
        market.timeoutAssignment(id, MINER_B);
        require(market.getJob(id).status == Market.Status.Silenced, "silenced");
        uint256 bond = challengeAs(MINER_B, id);
        address[] memory first = seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        appealAs(MINER_A, id);
        address[] memory second = seat(id, 1, keccak256("appeal seed"));
        require(second.length == 11, "appeal seated");
        bytes32[] memory digests = new bytes32[](11);
        for (uint256 i; i < 5; ++i) {
            digests[i] = TRUE_DIGEST;
            digests[5 + i] = GARBAGE;
        }
        voteAndRule(id, 1, digests);
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(stake.credits(MINER_A) == 0 && stake.free(MINER_A) == 200 ether - 9 * 3.575 ether, "convicted");
        require(escrow.credits(TREASURY) == 0, "no commission: the held compensation is refunded");
        require(stake.credits(MINER_B) == 5.5 ether + 2 * bond, "charge beyond one fee, bond and bounty");
        for (uint256 i; i < 5; ++i) {
            require(stake.credits(first[i]) == FEE, "every first-round seat is paid");
        }
        for (uint256 i; i < 10; ++i) {
            require(stake.credits(second[i]) == FEE, "every digest-voting appeal seat is paid");
        }
        assertVaults();
    }

    /// n1: the refund of a convicted silenced job goes only to the committer the silence charged; a committer timed
    /// out earlier paid the plain fee, which is burned, and gets nothing.
    function testn1_TheSilentRefundGoesOnlyToTheCommitterTheSilenceCharged() public {
        addHonestJurors(24, LOCK);
        bytes32 id = openBonded(REWARD, 3, 5);
        admit(id, MINER_A);
        admit(id, MINER_B);
        admit(id, MINER_C);
        commit(id, MINER_A, GARBAGE);
        commit(id, MINER_B, TRUE_DIGEST);
        commit(id, MINER_C, TRUE_DIGEST);
        market.seal(id);
        vm.warp(time() + 10 minutes);
        vm.prank(OUTSIDER);
        market.timeoutAssignment(id, MINER_C);
        require(stake.free(MINER_C) == 200 ether - FEE, "C paid one fee");
        reveal(id, MINER_A, GARBAGE);
        vm.prank(OUTSIDER);
        market.timeoutAssignment(id, MINER_B);
        require(market.getJob(id).status == Market.Status.Silenced, "silenced on A's late reveal");
        require(stake.free(MINER_B) == 200 ether - 4.5 ether, "B paid one fee and A's grossed-up share");
        vm.deal(MINER_C, 10 ether);
        vm.prank(MINER_C);
        vm.expectRevert(Market.Unauthorized.selector);
        market.challenge{value: 5 * FEE}(id);
        uint256 bond = challengeAs(MINER_B, id);
        seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(id);
        require(stake.credits(MINER_C) == 0, "C, which the silence never charged, gets nothing");
        require(stake.credits(MINER_B) == 4 ether + 2 * bond, "B gets back all it paid beyond one fee");
        assertVaults();
    }

    /// n3, bounded and documented: the challenge window of a quorum nobody accepted runs from the expiry, so a late
    /// `expire` cannot stretch the job's life; the client must accept or expire the job itself.
    function testn3_ALateExpireLeavesNoSecondToChallenge() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        uint64 expiresAt = market.getJob(id).spec.expiresAt;
        vm.warp(expiresAt + 1 hours);
        vm.prank(MINER_A);
        market.expire(id);
        require(market.disclosedAt(id) == expiresAt, "the window ran from the expiry");
        vm.prank(CHALLENGER);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge{value: 5 * FEE}(id);
        market.finalize(id);
    }

    /// n5 under e4 A5: eight honest wallets with two seats each pass the gate; only the tickets that sat in the
    /// first round are barred from the appeal, so the wallets' other tickets seat it.
    function testn5_TwoSeatWalletsSeatTheAppealWithTheirOtherTickets() public {
        dropIdleReserve();
        addHonestJurors(8, 2 * LOCK);
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        require(seat(id, 0, SEED).length == 5, "first round seated");
        voteAndRule(id, 0, uniform(5, GARBAGE));
        appealAs(APPELLANT, id);
        require(seat(id, 1, keccak256("appeal seed")).length == 11, "the appeal is seated");
        voteAndRule(id, 1, uniform(11, TRUE_DIGEST));
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "the appeal convicts the garbage");
        require(stake.credits(APPELLANT) >= 11 * FEE, "the appeal bond is repaid");
        assertVaults();
    }

    /// n6, documented: a deployer that calls another contract between deploying the jury and the marketplace lets it
    /// take the jury; the marketplace then fails to deploy and nothing can be stolen. The two deployments cannot be
    /// one transaction: a factory's creation code would hold both (about 54 KB, above the 49,152 B limit).
    function testn6_ADeployerTrickedBetweenTheTwoDeploymentsLosesTheJuryNotTheFunds() public {
        address deployer = address(0xD3B107E4);
        AttachTrap trap = new AttachTrap();
        vm.prank(deployer, deployer);
        DispatJury fresh = new DispatJury();
        vm.prank(deployer, deployer);
        trap.poke(fresh);
        require(fresh.marketplace() == address(trap), "the trap holds the jury");
        vm.prank(deployer, deployer);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        new Market(TREASURY, fresh, DispatCommission.Kind.PercentOfTotal, 3500);
    }

    /// n7: stake can leave after `confirm`. The miner then cannot commit (the lock is taken at commit and refused),
    /// holds its slot until its deadline like any miner that went offline after confirming, and is timed out
    /// without a charge, as such a miner is. Nothing stays locked.
    function testn7_AConfirmedMinerThatWithdrawsItsStakeCannotCommitAndTimesOutLikeAnOfflineOne() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        vm.prank(MINER_B);
        stake.requestWithdraw(200 ether);
        bytes32 commitment = market.computeCommitment(id, MINER_B, TRUE_DIGEST, SALT);
        vm.prank(MINER_B);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        market.commitResult(id, commitment);
        vm.prank(OUTSIDER);
        vm.expectRevert(Market.NotReady.selector);
        market.timeoutAssignment(id, MINER_B);
        vm.warp(time() + 600);
        vm.prank(OUTSIDER);
        market.timeoutAssignment(id, MINER_B);
        require(stake.locked(MINER_B) == 0 && stake.unbonding(MINER_B) == 200 ether, "no lock, nothing charged");
    }

    /// e4 m4: a silence needs every slot committed. A trio with two committers, one revealing in the forced window
    /// and one silent: no silence, no charge beyond a timeout, the sponsors are refunded at expiry.
    function teste4m4_NoSilenceWithoutEveryCommitment() public {
        bytes32 id = openBonded(REWARD, 3, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        admit(id, MINER_C);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, TRUE_DIGEST);
        uint64 expiresAt = market.getJob(id).spec.expiresAt;
        vm.warp(expiresAt - 11 minutes);
        reveal(id, MINER_A, TRUE_DIGEST);
        vm.warp(expiresAt - 1 minutes);
        market.timeoutAssignment(id, MINER_B);
        require(market.getJob(id).status == Market.Status.Open, "not silenced");
        require(stake.free(MINER_B) == 200 ether, "the silent committer is not charged");
        vm.warp(expiresAt);
        market.expire(id);
        require(market.getJob(id).status == Market.Status.Expired && clientRefund(id) == REWARD, "refunded");
    }

    /// e4 A1 fragmentation trace: 64 honest wallets each hold exactly one 55 S seat lock of a 100 S target; 33 decoys
    /// of 2 S each lock 1.1 S in up to 165 of them. A claim locks what is free above the floor (three fees), so every
    /// ticket can still be claimed and the target's challenge is seated and convicts the garbage.
    function testFragmentation_SmallDecoysDoNotStarveTheTarget() public {
        dropIdleReserve();
        addHonestJurors(64, 55 ether);
        fundStake(DECOY_X, 1000 ether);
        fundStake(DECOY_Y, 1000 ether);
        fundStake(MINER_A, 2000 ether);
        fundStake(MINER_B, 2000 ether);
        bytes32 target = openBonded(100 ether, 2, 9);
        pair(target, GARBAGE, GARBAGE);
        market.accept(target, GARBAGE);
        uint256 fragmented;
        for (uint256 i; i < 33; ++i) {
            bytes32 d = decoy(2 ether);
            drawSeed(d, keccak256(abi.encode("decoy", i)));
            // Every honest wallet claims one ticket of each decoy, as a juror that judges every case would.
            for (uint256 w; w < pool.length; ++w) {
                vm.prank(pool[w]);
                try jury.claimSeat(d, 0) {} catch {}
            }
        }
        for (uint256 i; i < pool.length; ++i) {
            if (stake.seatLocked(pool[i]) != 0) ++fragmented;
        }
        emit log_named_uint("honest wallets holding a decoy seat", fragmented);
        require(fragmented >= 48, "most honest wallets hold a small lock");
        uint256 bond = challenge(target);
        address[] memory seated = seat(target, 0, SEED);
        require(seated.length == 5, "the target is seated");
        DispatJury.Seat[] memory seats = jury.getSeats(target, 0);
        uint256 partials;
        for (uint256 i; i < seats.length; ++i) {
            require(seats[i].locked >= 15 ether, "every seat locks at least the floor, three 5 S fees");
            if (seats[i].locked < 55 ether) ++partials;
        }
        require(partials != 0, "a wallet a decoy fragmented sits with what it had free");
        voteAndRule(target, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(target);
        require(stake.credits(CHALLENGER) == 2 * bond, "the garbage is convicted");
        assertVaults();
    }

    /// e4 A1, K1: a claim locks what is free when that is at least the floor (the absence charge, three fees), and a
    /// seat that locked less than the seat lock loses at most what it locked; at the floor that is the absence charge.
    function testAPartialSeatLosesAtMostWhatItLocked() public {
        addHonestJurors(4, LOCK);
        address short = address(0xAA17);
        fundStake(short, 100 ether);
        vm.prank(short);
        stake.setJurorBond(LOCK);
        pool.push(short);
        nextBlock();
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        // A seat elsewhere takes 5 S of the wallet's 5.5 S: 0.5 S is free, below the 1.5 S floor.
        vm.prank(address(jury));
        stake.lockSeat(short, 5 ether, 0);
        drawSeed(id, SEED);
        vm.prank(short);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        jury.claimSeat(id, 0);
        vm.prank(address(jury));
        stake.unlockSeat(short, 1 ether);
        vm.prank(short);
        jury.claimSeat(id, 0);
        require(stake.seatLocked(short) == LOCK, "the claim locked the 1.5 S that was free");
        claimAll(id, 0);
        closeClaims(id, 0);
        address[] memory seated = seatedJurors(id, 0);
        bytes32[] memory digests = uniform(5, TRUE_DIGEST);
        for (uint256 i; i < 5; ++i) {
            if (seated[i] == short) digests[i] = bytes32(0);
        }
        voteAndRule(id, 0, digests);
        closeAndResolve(id);
        require(stake.jurorBond(short) == LOCK - 1.5 ether, "absent: three fees, all of the 1.5 S it locked");
    }

    address private constant JUNK_A = address(0x901);
    address private constant JUNK_B = address(0x902);
    address private constant CARTEL = address(0xCA47E1);

    /// The economics re-check's pool: twenty honest wallets of 220 S and a hostile one of 275 S (five 55 S tickets).
    function econPool() private {
        dropIdleReserve();
        addHonestJurors(20, 220 ether);
        fundStake(CARTEL, 275 ether);
        vm.prank(CARTEL);
        stake.setJurorBond(275 ether);
        nextBlock();
        fundStake(MINER_A, 400 ether);
        fundStake(MINER_B, 400 ether);
        fundStake(JUNK_A, 2000 ether);
        fundStake(JUNK_B, 2000 ether);
    }

    /// A 400 S junk escalation without inputs, claimed by the honest pool, every seat NO_INPUTS.
    function junk(uint256 n) private returns (bytes32 id) {
        id = openAs(DECOY_CLIENT, 400 ether, 2, 3);
        admitAs(DECOY_CLIENT, id, JUNK_A);
        admitAs(DECOY_CLIENT, id, JUNK_B);
        commit(id, JUNK_A, keccak256("a"));
        commit(id, JUNK_B, keccak256("b"));
        reveal(id, JUNK_A, keccak256("a"));
        reveal(id, JUNK_B, keccak256("b"));
        market.escalate(id);
        drawSeed(id, keccak256(abi.encode("junk seed", n)));
        claimAll(id, 0);
        closeClaims(id, 0);
        voteAndRule(id, 0, uniform(5, jury.NO_INPUTS()));
    }

    /// EconR4 PoC 1 under R5: one 400 S junk job reserves 3,520 S of the 4,675 S pool, so a second is refused and the
    /// junk locks only five honest wallets. The target's false challenge meets an honest jury and loses.
    function testEconR4Poc1_OneJunkJobFitsAndTheFalseChallengeMeetsAnHonestJury() public {
        econPool();
        bytes32 first = junk(0);
        vm.deal(DECOY_CLIENT, 400 ether);
        vm.prank(DECOY_CLIENT);
        vm.expectRevert(DispatJury.ShallowPool.selector);
        market.openJob{value: 400 ether}(specAt(400 ether, 2, 3));
        bytes32 id = openBonded(100 ether, 2, 9);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        drawSeed(id, keccak256("target seed"));
        require(claimAll(id, 0) >= 5, "honest tickets claim the target");
        for (uint256 t; t < 5; ++t) {
            vm.prank(CARTEL);
            try jury.claimSeat(id, t) {} catch {}
        }
        closeClaims(id, 0);
        address[] memory seated = seatedJurors(id, 0);
        bytes32[] memory digests = new bytes32[](5);
        for (uint256 i; i < 5; ++i) {
            digests[i] = seated[i] == CARTEL ? GARBAGE : TRUE_DIGEST;
        }
        voteAndRule(id, 0, digests);
        closeAndResolve(id);
        require(market.getJob(id).status == Market.Status.Accepted, "the honest quorum is paid");
        require(stake.credits(CHALLENGER) == 0, "the false challenge loses its bond");
        closeAndResolve(first);
        require(4000 ether - stake.free(JUNK_A) - stake.free(JUNK_B) == 5 * 20 ether, "the junk cost five fees");
        assertVaults();
    }

    /// EconR4 PoC 1 with the attacker's own idle bond behind four junk jobs: the honest pool is locked out and the
    /// five hostile tickets convict the honest quorum (+25 S bounty, +25 S fees), but the four seated junk cases
    /// cost their miners 400 S, burned. The attack loses 350 S.
    function testEconR4Poc1_JunkBackedByOwnBondCostsMoreThanTheFalseChallengeEarns() public {
        econPool();
        attackerBond(4 * 3520 ether);
        bytes32[4] memory junks;
        for (uint256 n; n < 4; ++n) {
            junks[n] = junk(n);
        }
        bytes32 id = openBonded(100 ether, 2, 9);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        uint256 bond = challenge(id);
        drawSeed(id, keccak256("target seed"));
        require(claimAll(id, 0) == 0, "no honest ticket can lock a seat: every honest bond is locked whole");
        for (uint256 t; t < 5; ++t) {
            vm.prank(CARTEL);
            jury.claimSeat(id, t);
        }
        closeClaims(id, 0);
        voteAndRule(id, 0, uniform(5, GARBAGE));
        closeAndResolve(id);
        uint256 gain = 2 * bond - bond + stake.credits(CARTEL);
        require(gain == 50 ether, "bounty and five fees");
        for (uint256 n; n < 4; ++n) {
            closeAndResolve(junks[n]);
        }
        uint256 cost = 4000 ether - stake.free(JUNK_A) - stake.free(JUNK_B);
        require(cost == 4 * 5 * 20 ether && cost > gain, "the junk costs more than the attack earns");
        assertVaults();
    }

    /// EconR4 PoC 2 under R5: the junk cannot be admitted beside a target's reservation without the attacker's own
    /// bond, so the honest challenge of a garbage quorum is seated and convicts.
    function testEconR4Poc2_GarbageIsConvicted() public {
        econPool();
        bytes32 first = junk(0);
        bytes32 id = openBonded(100 ether, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        uint256 bond = challenge(id);
        require(seat(id, 0, keccak256("target seed")).length == 5, "seated");
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(id);
        require(stake.credits(CHALLENGER) == 2 * bond && escrow.credits(MINER_A) == 0, "the garbage is convicted");
        closeAndResolve(first);
        assertVaults();
    }

    address private constant LEAVER = address(0x1EAF);

    /// Sixteen one-seat jurors (88 S) and a leaving juror with sixteen seats of its own (88 S) outside the pool array.
    function leaverPool() private {
        dropIdleReserve();
        addHonestJurors(16, LOCK);
        fundStake(LEAVER, RESERVATION);
        vm.prank(LEAVER);
        stake.setJurorBond(RESERVATION);
        nextBlock();
    }

    /// Item 1 of R5 (captive bond): a juror asks to leave; for forty days a client keeps as many fully funded bonded
    /// jobs open as the pool admits, rolling them daily. Bond that asked to leave backs no new reservation, so only
    /// one job fits at a time and the juror's release at JUROR_RELEASE_SECONDS takes its whole bond, while a job
    /// that can still seat is reserved.
    function testALeavingJurorIsReleasedOnTimeWhileJobsKeepRolling() public {
        leaverPool();
        vm.prank(LEAVER);
        stake.setJurorBond(0);
        uint64 releaseAt = stake.releaseAt(LEAVER);
        nextBlock();
        bytes32 live = openBonded(REWARD, 2, 9);
        bool released;
        for (uint256 day; day < 40; ++day) {
            vm.expectRevert(DispatJury.ShallowPool.selector);
            openBonded(REWARD, 2, 9);
            require(jury.reserved() == RESERVATION, "one reservation, backed by the bond that stays");
            if (!released && time() >= releaseAt) {
                vm.prank(LEAVER);
                stake.releaseJurorBond();
                require(stake.free(LEAVER) == RESERVATION && stake.releasingBond(LEAVER) == 0, "released whole");
                require(jury.reservations(live) == RESERVATION, "while a live job is reserved");
                released = true;
            }
            vm.warp(market.getJob(live).spec.expiresAt);
            market.expire(live);
            nextBlock();
            live = openBonded(REWARD, 2, 9);
        }
        require(released, "the release came at JUROR_RELEASE_SECONDS");
    }

    /// Item 1: a job created after the request counts no ticket of the releasing bond, and its reservation is not
    /// backed by it: with only that bond beyond the pool's own reservation, its funding is refused.
    function testAJobCreatedAfterTheRequestHasNoTicketOrReservationFromTheLeavingBond() public {
        leaverPool();
        bytes32 first = openBonded(REWARD, 2, 9);
        vm.prank(LEAVER);
        stake.setJurorBond(0);
        nextBlock();
        bytes32 after_ = market.openJob{value: REWARD / 2}(specAt(REWARD, 2, 9));
        require(ticketsOf(after_, LEAVER) == 0, "no ticket from bond that asked to leave");
        vm.expectRevert(DispatJury.ShallowPool.selector);
        escrow.fund{value: REWARD / 2}(after_);
        market.cancel(first);
        escrow.fund{value: REWARD / 2}(after_);
        require(jury.reservations(after_) == RESERVATION, "reserved against the bond that stays");
    }

    /// Item 1: a job created before the request can still seat the leaving bond and slash it.
    function testAJobCreatedBeforeTheRequestStillSeatsAndSlashesTheLeavingBond() public {
        leaverPool();
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        vm.prank(LEAVER);
        stake.setJurorBond(0);
        drawSeed(id, SEED);
        for (uint256 t; t < 5; ++t) {
            vm.prank(LEAVER);
            jury.claimSeat(id, t);
        }
        closeClaims(id, 0);
        require(jury.getSeats(id, 0).length == 5, "the leaving bond seats the case");
        voteAndRule(id, 0, new bytes32[](5));
        closeAndResolve(id);
        require(stake.releasingBond(LEAVER) == RESERVATION - 5 * 3 * FEE, "absent: slashed from the leaving bond");
    }

    /// Item 1, the case the creation-block check alone misses: slashes after a job's creation block shrink the bond
    /// that stays, so that block's count overstates it. Its funding must not lean on the bond that asked to leave,
    /// or that job, which can seat past the juror's release time, would hold the release back.
    function testSlashesAfterCreationDoNotLetALaterJobLeanOnTheLeavingBond() public {
        leaverPool();
        bytes32 slashed = openBonded(REWARD, 2, 9);
        pair(slashed, TRUE_DIGEST, GARBAGE);
        market.escalate(slashed);
        drawSeed(slashed, SEED);
        claimAll(slashed, 0);
        closeClaims(slashed, 0);
        voteAndRule(slashed, 0, new bytes32[](5));
        vm.prank(LEAVER);
        stake.setJurorBond(0);
        uint64 releaseAt = stake.releaseAt(LEAVER);
        nextBlock();
        bytes32 later = market.openJob{value: REWARD / 2}(bondedSpec(REWARD, 2, 9, 600, 7 days, 1 hours));
        closeAndResolve(slashed);
        require(stake.totalBonded() == RESERVATION - 5 * 3 * FEE, "five absent seats were slashed");
        vm.expectRevert(DispatJury.ShallowPool.selector);
        escrow.fund{value: REWARD / 2}(later);
        vm.warp(releaseAt);
        vm.prank(LEAVER);
        stake.releaseJurorBond();
        require(stake.free(LEAVER) == RESERVATION, "the leaving juror's whole bond is released on time");
    }
}
