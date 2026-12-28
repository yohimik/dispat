// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {BondedBase} from "./BondedBase.sol";
import {BondedFinalBase} from "./BondedFinalBase.sol";

/// K1 (a claim locks at least the absence charge, three fees), the economics review e5's money traces with their
/// outcomes after K1: parking one's own neutral escalation still costs nothing (a documented limit, K2 removes it),
/// but a parked hostile seat now has three fees at risk and the appellant that overturns its false conviction is
/// repaid in full; a round that cannot seat still holds its claims for the claim hour at no charge (n1).
contract BondedK1EconTest is BondedBase {
    address internal constant MINER_D = address(0x104);
    bytes32 internal constant D1 = keccak256("d1");
    bytes32 internal constant D2 = keccak256("d2");
    bytes32 internal constant D3 = keccak256("d3");
    /// One 55 S ticket of a 100 S target plus the parking job's 96.25 S seat lock: 15 S, three 5 S fees, stay free.
    uint256 internal constant HOSTILE_BOND = 111.25 ether;
    /// The economics review's wallet: 6.875 S, the old floor of an eighth of 55 S, stays free beside the parking.
    uint256 internal constant EIGHTH_BOND = 103.125 ether;

    function hostile(uint256 i) internal pure returns (address) {
        return address(uint160(0x6000 + i));
    }

    function worth(address a) internal view returns (uint256) {
        return stake.jurorBond(a) + stake.releasingBond(a) + stake.free(a) + stake.locked(a) + stake.credits(a)
            + escrow.credits(a);
    }

    function claimAs(address juror, bytes32 id) internal {
        vm.prank(juror);
        jury.claimSeat(id, 0);
    }

    function commitAs(address juror, bytes32 id, uint8 round, bytes32 digest) internal {
        bytes32 commitment = jury.voteCommitment(id, round, juror, digest, SALT);
        vm.prank(juror);
        jury.commitVote(id, commitment);
    }

    function quorum(bytes32 id, address a, address b, bytes32 da, bytes32 db) internal {
        admit(id, a);
        admit(id, b);
        commit(id, a, da);
        commit(id, b, db);
        reveal(id, a, da);
        reveal(id, b, db);
    }

    function attackerWorth() internal view returns (uint256 total) {
        total = address(this).balance + escrow.credits(address(this)) + worth(MINER_A) + worth(MINER_B);
        for (uint256 i; i < 5; ++i) {
            total += worth(hostile(i));
        }
    }

    /// Twenty honest 55 S wallets and five hostile ones of `hostileBond`; a 175 S parking job (seat lock 96.25 S)
    /// whose two miners are the attacker's and a 100 S target with an honest quorum, falsely challenged. With `park`
    /// the attacker escalates its own job and its five wallets take all five seats and commit a 2-2-1 split.
    function setUpPark(uint256 hostileBond, bool park)
        internal
        returns (bytes32 parking, bytes32 target, uint256 before)
    {
        deploy();
        for (uint256 i; i < 20; ++i) {
            bondJuror(honestJuror(i), 55 ether);
        }
        for (uint256 i; i < 5; ++i) {
            bondJuror(hostile(i), hostileBond);
        }
        nextBlock();
        fundStake(MINER_A, 200 ether);
        fundStake(MINER_B, 200 ether);
        fundStake(MINER_C, 330 ether);
        fundStake(MINER_D, 270 ether);
        parking = market.openJob{value: 175 ether}(bondedSpec(175 ether, 2, 3, 1 days, 3 days, 1 hours));
        target = openBonded(100 ether, 2, 9);
        before = 175 ether + attackerWorth();
        if (park) {
            quorum(parking, MINER_A, MINER_B, D1, D2);
            market.escalate(parking);
            drawSeed(parking, keccak256("seed p"));
            require(ticketsOf(parking, honestJuror(0)) == 0, "honest 55 S wallets hold no ticket for the parking job");
            for (uint256 i; i < 5; ++i) {
                claimAs(hostile(i), parking);
            }
            closeClaims(parking, 0);
            for (uint256 i; i < 5; ++i) {
                require(stake.seatLocked(hostile(i)) == 96.25 ether, "parked");
                commitAs(hostile(i), parking, 0, i < 2 ? D1 : i < 4 ? D2 : D3);
            }
        }
        quorum(target, MINER_C, MINER_D, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(target, TRUE_DIGEST);
        challenge(target);
        drawSeed(target, keccak256("seed t0"));
    }

    /// Three hostile seats and two honest ones convict the true digest; the honest miner appeals and eleven honest
    /// seats overturn. Returns what the three hostile seats lost and what the appellant got back of its 55 S.
    function convictAndAppeal(bytes32 target, uint256 hostileBond, uint256 hostileLock)
        internal
        returns (uint256 hostileLoss, uint256 repaid)
    {
        for (uint256 i; i < 3; ++i) {
            claimAs(hostile(i), target);
        }
        claimAs(honestJuror(0), target);
        claimAs(honestJuror(1), target);
        closeClaims(target, 0);
        DispatJury.Seat[] memory seats = jury.getSeats(target, 0);
        bytes32[] memory votes = new bytes32[](5);
        for (uint256 i; i < 5; ++i) {
            bool isHostile = uint160(seats[i].juror) < 0x7000;
            require(seats[i].locked == (isHostile ? hostileLock : 55 ether), "seat lock");
            votes[i] = isHostile ? GARBAGE : TRUE_DIGEST;
        }
        voteAndRule(target, 0, votes);
        require(jury.getCase(target).verdict == GARBAGE, "three hostile seats convict the true digest");
        vm.deal(MINER_C, 55 ether);
        vm.prank(MINER_C);
        jury.appeal{value: 55 ether}(target);
        drawSeed(target, keccak256("seed t1"));
        for (uint256 i = 2; i < 13; ++i) {
            claimAs(honestJuror(i), target);
        }
        closeClaims(target, 1);
        voteAndRule(target, 1, uniform(11, TRUE_DIGEST));
        vm.prank(OUTSIDER);
        market.resolve(target);
        require(escrow.credits(MINER_C) == 35.75 ether && escrow.credits(MINER_D) == 29.25 ether, "quorum paid");
        repaid = stake.credits(MINER_C);
        for (uint256 i; i < 3; ++i) {
            hostileLoss += hostileBond - stake.jurorBond(hostile(i)) - stake.releasingBond(hostile(i));
        }
        require(
            stake.credits(honestJuror(0)) == 5 ether && stake.credits(honestJuror(12)) == 5 ether, "honest seats paid"
        );
    }

    /// e5 N1 after K1: parking under seats of one's own neutral escalation is still free (documented limit), but a
    /// parked wallet sits on the target with three fees (15 S) locked, so the three losing hostile seats lose 45 S,
    /// as full seats do, and the appellant is repaid its whole 55 S.
    function testParkingIsFreeButAParkedHostileSeatRisksTheAbsenceCharge() public {
        (bytes32 parking, bytes32 target, uint256 before) = setUpPark(HOSTILE_BOND, true);
        (uint256 hostileLoss, uint256 repaid) = convictAndAppeal(target, HOSTILE_BOND, 15 ether);
        DispatJury.Round memory r = jury.getRound(parking, 0);
        vm.warp(r.commitEnd);
        for (uint256 i; i < 5; ++i) {
            vm.prank(hostile(i));
            jury.revealVote(parking, i < 2 ? D1 : i < 4 ? D2 : D3, SALT);
        }
        vm.warp(r.revealEnd);
        jury.rule(parking);
        closeAndResolve(parking);
        clientRefund(parking);
        int256 parkingCost = int256(before) - int256(attackerWorth()) - int256(hostileLoss);
        emit log_named_uint("three losing hostile seats lost (wei)", hostileLoss);
        emit log_named_uint("appellant repaid of 55 S (wei)", repaid);
        require(hostileLoss == 45 ether, "each hostile seat loses three 5 S fees");
        require(repaid == 55 ether, "the appellant is repaid in full");
        require(parkingCost == 0, "parking one's own neutral escalation is free (K2 removes it)");
        assertVaults();
    }

    /// e5 N1's wallet as the economics review built it: with only an eighth of the target's seat lock free beside the
    /// parking, the claim is refused (it was seated at 6.875 S under the 1/8 floor).
    function testAParkedWalletWithLessThanTheAbsenceChargeFreeCannotClaim() public {
        (, bytes32 target,) = setUpPark(EIGHTH_BOND, true);
        vm.prank(hostile(0));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        jury.claimSeat(target, 0);
    }

    /// Control: the same case without parking, full hostile locks.
    function testControlFullLocks() public {
        (, bytes32 target,) = setUpPark(HOSTILE_BOND, false);
        (uint256 hostileLoss, uint256 repaid) = convictAndAppeal(target, HOSTILE_BOND, 55 ether);
        require(hostileLoss == 45 ether && repaid == 55 ether, "full locks: 3 fees each, appellant whole");
        assertVaults();
    }

    /// e5 n1, unchanged by K1: a decoy whose first round cannot seat (four tickets exist for its seat lock) holds
    /// those wallets' bond through the claim hour at no charge; none of their 24 target tickets can claim meanwhile.
    function testAnUnseatedDecoyHoldsFourWalletsThroughTheClaimHourForFree() public {
        deploy();
        dropIdleReserve();
        for (uint256 i; i < 100; ++i) {
            bondJuror(honestJuror(i), 55 ether);
        }
        for (uint256 i; i < 4; ++i) {
            bondJuror(hostile(i), 330 ether);
        }
        nextBlock();
        fundStake(MINER_A, 700 ether);
        fundStake(MINER_B, 700 ether);
        fundStake(MINER_C, 330 ether);
        fundStake(MINER_D, 270 ether);
        bytes32 decoy = market.openJob{value: 600 ether}(bondedSpec(600 ether, 2, 3, 600, 1 days, 1 hours));
        bytes32 target = openBonded(100 ether, 2, 9);
        uint256 burned = stake.totalBurned();
        quorum(decoy, MINER_A, MINER_B, D1, D2);
        market.escalate(decoy);
        quorum(target, MINER_C, MINER_D, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(target, TRUE_DIGEST);
        challenge(target);
        drawSeed(decoy, keccak256("seed d"));
        for (uint256 i; i < 4; ++i) {
            claimAs(hostile(i), decoy);
            require(stake.seatLocked(hostile(i)) == 330 ether, "whole bond locked by the decoy claim");
        }
        drawSeed(target, keccak256("seed t"));
        uint256 accepted;
        for (uint256 i; i < 4; ++i) {
            require(ticketsOf(target, hostile(i)) == 6, "six tickets for the target");
            for (uint256 t; t < 6; ++t) {
                vm.prank(hostile(i));
                try jury.claimSeat(target, t) {
                    ++accepted;
                } catch {}
            }
        }
        require(accepted == 0, "none of the 24 tickets can claim during the decoy's claim hour");
        vm.warp(jury.getRound(target, 0).claimEnd);
        vm.prank(OUTSIDER);
        jury.seatJury(decoy);
        require(jury.getRound(decoy, 0).isUnseated, "four claims do not seat the decoy");
        vm.prank(OUTSIDER);
        market.resolve(decoy);
        require(clientRefund(decoy) == 600 ether, "decoy client refunded");
        require(stake.free(MINER_A) == 700 ether && stake.free(MINER_B) == 700 ether, "decoy miners not charged");
        require(stake.totalBurned() == burned, "nothing burned");
        for (uint256 i; i < 4; ++i) {
            require(stake.seatLocked(hostile(i)) == 0 && stake.credits(hostile(i)) == 0, "released, unpaid");
        }
        assertVaults();
    }
}

/// K1 against the security review's traces (verify-sol-bonded-r5: N1, N2) and the mutation pass's finding S1: three
/// first-round seats that locked only the floor convict a paid digest, eleven appeal seats overturn, and the right
/// appellant is repaid in full, for a challenged job and for a silenced one (the held compensation in full too).
contract BondedK1Test is BondedFinalBase {
    uint256 private constant REWARD = 10 ether;
    uint256 private constant FEE = 0.5 ether;
    uint256 private constant LOCK = 5.5 ether;
    uint256 private constant FLOOR = 3 * FEE;
    bytes32 private constant SEED = keccak256("seed");

    function setUp() public {
        deploy();
        dropIdleReserve();
        for (uint256 i; i < 16; ++i) {
            fundStake(juror(i), LOCK);
            vm.prank(juror(i));
            stake.setJurorBond(LOCK);
        }
        nextBlock();
        fundStake(MINER_A, 200 ether);
        fundStake(MINER_B, 200 ether);
    }

    function juror(uint256 i) private pure returns (address) {
        return address(uint160(0x5A700 + i));
    }

    function lockElsewhere(address account, uint256 amount) private {
        vm.prank(address(jury));
        stake.lockSeat(account, amount, 0);
    }

    function claimOne(bytes32 id, address who) private {
        vm.prank(who);
        jury.claimSeat(id, 0);
    }

    /// Round 0 of a challenged case: jurors 0-2 keep `free` of their bond free and vote `convicting`, jurors 3-4 sit
    /// with full locks and vote the paid digest `paid`.
    function convictWithShortSeats(bytes32 id, uint256 free, bytes32 paid, bytes32 convicting) private {
        for (uint256 i; i < 3; ++i) {
            lockElsewhere(juror(i), LOCK - free);
        }
        drawSeed(id, SEED);
        for (uint256 i; i < 5; ++i) {
            claimOne(id, juror(i));
        }
        closeClaims(id, 0);
        address[] memory seated = seatedJurors(id, 0);
        bytes32[] memory votes = new bytes32[](5);
        for (uint256 i; i < 5; ++i) {
            bool isShort = seated[i] == juror(0) || seated[i] == juror(1) || seated[i] == juror(2);
            votes[i] = isShort ? convicting : paid;
        }
        voteAndRule(id, 0, votes);
        require(jury.getCase(id).verdict == convicting, "three seats convict the paid digest");
    }

    /// The appellant appeals; jurors 5-15 take the eleven appeal seats and vote `upheld`.
    function appealUnanimously(bytes32 id, address appellant, bytes32 upheld) private returns (uint256 bond) {
        bond = appealAs(appellant, id);
        drawSeed(id, keccak256("appeal"));
        for (uint256 i = 5; i < 16; ++i) {
            claimOne(id, juror(i));
        }
        closeClaims(id, 1);
        voteAndRule(id, 1, uniform(11, upheld));
        (, bool hasMajority,,, bool isUpheld) = jury.verdict(id);
        require(hasMajority && isUpheld, "the appeal upholds the paid digest");
    }

    /// Every seat that voted the final verdict got its fee, the three convicting seats lost three fees each.
    function requireSeatsSettled() private view {
        for (uint256 i; i < 16; ++i) {
            bool isConvicting = i < 3;
            require(stake.credits(juror(i)) == (isConvicting ? 0 : FEE), "a seat that voted the verdict is paid");
            require(stake.jurorBond(juror(i)) == (isConvicting ? LOCK - 3 * FEE : LOCK), "three fees per loser");
        }
    }

    /// e5 N2 / review N2 with the K1 floor: a true result falsely challenged, convicted by three seats that locked
    /// only three fees each, overturned by a unanimous appeal: the miner that appealed is repaid its whole bond.
    function testN2_AMinerThatOverturnsAFalseConvictionIsRepaidInFull() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        convictWithShortSeats(id, FLOOR, TRUE_DIGEST, GARBAGE);
        uint256 bond = appealUnanimously(id, MINER_A, TRUE_DIGEST);
        uint256 before = stake.credits(MINER_A);
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Accepted, "the true result is paid");
        require(stake.credits(MINER_A) - before == bond, "the appeal bond comes back whole");
        requireSeatsSettled();
        require(stake.pots(id) == 0, "the pot ends empty");
        assertVaults();
    }

    /// The state of the review's N2 trace on rc (an eighth of the seat lock free) cannot be built any more: the claim
    /// of a wallet with less than three fees free is refused.
    function testN2_AClaimWithLessThanTheAbsenceChargeFreeIsRefused() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        lockElsewhere(juror(0), LOCK - LOCK / 8);
        drawSeed(id, SEED);
        vm.prank(juror(0));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        jury.claimSeat(id, 0);
    }

    /// Finding S1, challenged job: a garbage quorum is accepted and challenged; three floor seats convict, two vote
    /// the paid digest; an outside appellant's eleven seats uphold it. Payouts: the appeal seats 5.5 S, the two seats
    /// that voted the verdict 1 S, the appellant its 5.5 S bond (it got 3.5625 S under the 1/8 floor), the
    /// challenger nothing; the pot (2.5 S challenge bond, 5.5 S appeal bond, 4.5 S from the three losers) burns 0.5 S.
    function testS1_ARightAppellantIsRepaidInFullForAChallengedJob() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        convictWithShortSeats(id, FLOOR, GARBAGE, TRUE_DIGEST);
        uint256 bond = appealUnanimously(id, APPELLANT, GARBAGE);
        uint256 burned = stake.totalBurned();
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Accepted, "the paid digest stands");
        require(stake.credits(APPELLANT) == bond && bond == 11 * FEE, "the appellant is repaid in full");
        require(stake.credits(CHALLENGER) == 0, "the challenger loses its bond");
        require(stake.totalBurned() - burned == FEE, "the pot burns one fee");
        requireSeatsSettled();
        assertVaults();
    }

    /// Finding S1, silenced job: the discloser revealed the garbage digest, the other committer was silent; the
    /// silence is challenged, three floor seats convict, the appeal upholds the held digest. The discloser's rank
    /// share (3.575 S), the treasury's commission (1.925 S) and the appellant's 5.5 S bond are all paid in full
    /// (under the 1/8 floor the appellant got 4.0625 S).
    function testS1_ARightAppellantAndTheHeldCompensationArePaidInFullForASilencedJob() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, GARBAGE);
        commit(id, MINER_B, TRUE_DIGEST);
        reveal(id, MINER_A, GARBAGE);
        vm.warp(time() + 10 minutes);
        market.timeoutAssignment(id, MINER_B);
        require(market.getJob(id).status == Market.Status.Silenced, "silenced");
        challenge(id);
        convictWithShortSeats(id, FLOOR, GARBAGE, TRUE_DIGEST);
        uint256 bond = appealUnanimously(id, APPELLANT, GARBAGE);
        uint256 discloser = stake.credits(MINER_A);
        uint256 treasury = escrow.credits(TREASURY);
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(stake.credits(MINER_A) - discloser == 3.575 ether, "the discloser's share in full");
        require(escrow.credits(TREASURY) - treasury == 1.925 ether, "the commission in full");
        require(stake.credits(APPELLANT) == bond && bond == 11 * FEE, "the appellant is repaid in full");
        requireSeatsSettled();
        require(stake.pots(id) == 0, "the pot ends empty");
        assertVaults();
    }

    /// S1 over every lock a claim can take: three convicting wallets keep `free` of their bond free. A claim is
    /// refused below the absence charge; whatever it accepts, the right appellant is repaid in full (under the 1/8
    /// floor 0.6875 S was accepted and the appellant got 3.5625 S of 5.5 S).
    /// With the whole bond free nothing is locked elsewhere: the stake refuses a seat lock of zero.
    function testFuzzS1_EveryLockAClaimAcceptsRepaysTheAppellant(uint256 free) public {
        free = 1 + free % LOCK;
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        if (free < LOCK) lockElsewhere(juror(0), LOCK - free);
        drawSeed(id, SEED);
        vm.prank(juror(0));
        try jury.claimSeat(id, 0) {}
        catch {
            require(free < FLOOR, "a claim with the absence charge free is accepted");
            return;
        }
        require(free >= FLOOR, "a claim below the absence charge was accepted");
        for (uint256 i = 1; i < 3; ++i) {
            if (free < LOCK) lockElsewhere(juror(i), LOCK - free);
        }
        for (uint256 i = 1; i < 5; ++i) {
            claimOne(id, juror(i));
        }
        closeClaims(id, 0);
        address[] memory seated = seatedJurors(id, 0);
        bytes32[] memory votes = new bytes32[](5);
        for (uint256 i; i < 5; ++i) {
            votes[i] = seated[i] == juror(0) || seated[i] == juror(1) || seated[i] == juror(2) ? TRUE_DIGEST : GARBAGE;
        }
        voteAndRule(id, 0, votes);
        uint256 bond = appealUnanimously(id, APPELLANT, GARBAGE);
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(stake.credits(APPELLANT) == bond, "the appellant is repaid in full");
        requireSeatsSettled();
        assertVaults();
    }

    /// The fuzz above once drew the whole bond free (input `LOCK - 1`) and stopped on its own lock of zero before
    /// any claim was made. The case stays pinned: such a juror is seated and the appellant is repaid in full.
    function testS1_AClaimWithTheWholeBondFreeRepaysTheAppellant() public {
        testFuzzS1_EveryLockAClaimAcceptsRepaysTheAppellant(LOCK - 1);
    }

    /// e5 N1 / review N1, a documented limit K1 leaves (K2 removes it): the attacker owns the client, both miners
    /// and the five jurors of its own job; its miners disagree, it escalates, its jurors split 2-2-1. The miners'
    /// neutral charge (five fees) goes back to the attacker's own seats; nothing is burned.
    function testN1_ParkingYourOwnNeutralEscalationIsFree() public {
        uint256 burnedBefore = stake.totalBurned();
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, GARBAGE);
        vm.prank(OUTSIDER);
        market.escalate(id);
        drawSeed(id, SEED);
        for (uint256 i; i < 5; ++i) {
            claimOne(id, juror(i));
        }
        closeClaims(id, 0);
        bytes32[] memory digests = new bytes32[](5);
        digests[0] = TRUE_DIGEST;
        digests[1] = TRUE_DIGEST;
        digests[2] = GARBAGE;
        digests[3] = GARBAGE;
        digests[4] = keccak256("third");
        voteAndRule(id, 0, digests);
        require(!jury.getCase(id).hasMajority, "neutral: no strict majority");
        closeAndResolve(id);
        escrow.refund(id);
        require(stake.totalBurned() == burnedBefore, "a neutral escalation of your own burns nothing");
        uint256 jurorCredits;
        for (uint256 i; i < 5; ++i) {
            jurorCredits += stake.credits(juror(i));
        }
        require(jurorCredits == 5 * FEE, "the whole charge returns to the attacker's seats");
        require(stake.free(MINER_A) + stake.locked(MINER_A) == 200 ether - 5 * FEE / 2, "each miner lost 2.5 fees");
        require(escrow.credits(address(this)) == REWARD, "the client gets the full reward back");
        assertVaults();
    }
}
