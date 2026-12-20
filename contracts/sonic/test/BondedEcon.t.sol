// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {BondedFinalBase} from "./BondedFinalBase.sol";

/// The economics re-check's (e4, "R5 as ruled") rules that test/BondedR5.t.sol does not already trace: a deposit
/// of nothing reserves nothing (R5-2), a hung appeal is paid from its lost bond only and its seats take the
/// no-majority row (R5-4), a first-round conviction stands unless six of eleven appeal seats vote the paid digest,
/// and only the tickets that sat in round 0 are barred from the appeal (M1).
contract BondedEconTest is BondedFinalBase {
    uint256 private constant REWARD = 10 ether;
    uint256 private constant FEE = 0.5 ether;
    uint256 private constant LOCK = 5.5 ether;
    uint256 private constant RESERVATION = 16 * LOCK;
    uint256 private constant LOCK_A = 9 * 3.575 ether;
    uint256 private constant LOCK_B = 9 * 2.925 ether;
    bytes32 private constant SEED = keccak256("a block hash nobody chose");
    bytes32 private constant APPEAL_SEED = keccak256("appeal seed");
    address private constant WHALE = address(0x3A1E6);

    function setUp() public {
        deploy();
        fundStake(MINER_A, 200 ether);
        fundStake(MINER_B, 200 ether);
    }

    /// R5-2: a job opened with no deposit reserves nothing and admits no miner, so zero deposits cannot fill the
    /// reservation for gas; completing such a job's funding is checked like any reservation.
    function testR5_2_AZeroDepositJobReservesNothing() public {
        dropIdleReserve();
        addHonestJurors(16, LOCK);
        bytes32[5] memory empty;
        for (uint256 i; i < 5; ++i) {
            empty[i] = market.openJob(bondedSpec(REWARD, 2, 9, 600, 1 days, 1 hours));
            require(jury.reservations(empty[i]) == 0, "no deposit, no reservation");
        }
        require(jury.reserved() == 0, "nothing reserved by five empty jobs");
        vm.prank(MINER_A);
        vm.expectRevert(Market.Unfunded.selector);
        market.claim(empty[0]);
        bytes32 funded = openBonded(REWARD, 2, 9);
        require(jury.reservations(funded) == RESERVATION && jury.reserved() == RESERVATION, "the funded job fits");
        vm.expectRevert(DispatJury.ShallowPool.selector);
        escrow.fund{value: REWARD}(empty[0]);
        market.cancel(funded);
        escrow.fund{value: REWARD}(empty[0]);
        require(jury.reserved() == RESERVATION, "reserved once funded and the pool has room");
    }

    /// A garbage quorum accepted, challenged and convicted by five honest seats; the convicted miner appeals and the
    /// appeal is seated. Returns the job and the appeal bond.
    function convictedAndAppealed() private returns (bytes32 id, uint256 appealBond) {
        addHonestJurors(24, LOCK);
        id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        require(seat(id, 0, SEED).length == 5, "seated");
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        require(jury.getCase(id).firstVerdict == TRUE_DIGEST, "round 0 convicts the paid digest");
        appealBond = appealAs(MINER_A, id);
        require(seat(id, 1, APPEAL_SEED).length == 11, "appeal seated");
    }

    function appealVotes(uint256 paid, uint256 truth, uint256 noInputs) private view returns (bytes32[] memory votes) {
        votes = new bytes32[](11);
        for (uint256 i; i < 11; ++i) {
            if (i < paid) votes[i] = GARBAGE;
            else if (i < paid + truth) votes[i] = TRUE_DIGEST;
            else if (i < paid + truth + noInputs) votes[i] = jury.NO_INPUTS();
        }
    }

    struct Outcome {
        uint256 freeA;
        uint256 freeB;
        uint256 challenger;
        uint256 appellant;
        uint256 burned;
        uint256 firstSeats;
        Market.Status status;
    }

    function outcome(bytes32 id) private view returns (Outcome memory o) {
        o.freeA = stake.free(MINER_A);
        o.freeB = stake.free(MINER_B);
        o.challenger = stake.credits(CHALLENGER);
        o.appellant = stake.credits(MINER_A);
        o.burned = stake.totalBurned();
        address[] memory first = seatedJurors(id, 0);
        for (uint256 i; i < first.length; ++i) {
            o.firstSeats += stake.credits(first[i]);
        }
        o.status = market.getJob(id).status;
    }

    /// R5-4: a hung appeal (five for the paid digest, four for another, one NO_INPUTS, one absent) leaves the
    /// conviction in force. Against the same case left unappealed, the miners, the challenger and the first-round
    /// seats come out exactly alike: the appeal seats are paid from the lost bond only, by the no-majority row (a
    /// fee for every digest vote, the paid digest included; NO_INPUTS its lock; absent three fees), and the
    /// appellant gets nothing back.
    function testR5_4_AHungAppealIsPaidFromTheLostBondOnlyByTheNoMajorityRow() public {
        (bytes32 id, uint256 appealBond) = convictedAndAppealed();
        address[] memory second = seatedJurors(id, 1);
        voteAndRule(id, 1, appealVotes(5, 4, 1));
        vm.prank(OUTSIDER);
        market.resolve(id);
        Outcome memory hung = outcome(id);
        require(hung.status == Market.Status.Cancelled, "the conviction stands");
        require(hung.freeA == 200 ether - LOCK_A && hung.freeB == 200 ether - LOCK_B, "each miner loses its lock once");
        require(hung.appellant == 0, "the lost bond is not repaid");
        require(hung.challenger == 2 * 5 * FEE, "the challenger gets bond and bounty, as without the appeal");
        require(hung.firstSeats == 5 * FEE, "the first-round seats are paid their fees");
        for (uint256 i; i < 10; ++i) {
            if (i == 9) {
                require(stake.credits(second[i]) == 0 && stake.jurorBond(second[i]) == LOCK, "NO_INPUTS: lock, no fee");
                continue;
            }
            require(
                stake.credits(second[i]) == FEE && stake.jurorBond(second[i]) == LOCK, "a digest vote: lock and fee"
            );
        }
        require(stake.jurorBond(second[10]) == LOCK - 3 * FEE, "absent: three fees");
        require(appealBond == 11 * FEE, "the appeal bond is eleven fees");
        assertVaults();
    }

    /// The twin of the hung appeal: the same conviction, never appealed. Its miners, challenger, first-round seats and
    /// burn are the baseline the hung appeal must equal, the appeal's own bond and seats aside.
    function testR5_4_TheHungAppealChangesNothingButItsOwnBondAgainstTheUnappealedCase() public {
        addHonestJurors(24, LOCK);
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        uint256 snapshot = vm.snapshotState();
        closeAndResolve(id);
        Outcome memory alone = outcome(id);
        vm.revertToStateAndDelete(snapshot);
        uint256 appealBond = appealAs(MINER_A, id);
        seat(id, 1, APPEAL_SEED);
        address[] memory second = seatedJurors(id, 1);
        voteAndRule(id, 1, appealVotes(5, 4, 1));
        vm.prank(OUTSIDER);
        market.resolve(id);
        Outcome memory hung = outcome(id);
        require(hung.status == alone.status && hung.freeA == alone.freeA && hung.freeB == alone.freeB, "miners alike");
        require(
            hung.challenger == alone.challenger && hung.firstSeats == alone.firstSeats, "challenger and seats alike"
        );
        uint256 appealPaid;
        for (uint256 i; i < second.length; ++i) {
            appealPaid += stake.credits(second[i]);
        }
        require(appealPaid == 9 * FEE, "nine digest votes paid");
        require(hung.burned == alone.burned + appealBond + 3 * FEE - appealPaid, "the rest of the bond is burned");
        assertVaults();
    }

    /// e4 "R5 as ruled": a first-round conviction stands unless six of the eleven appeal seats vote the paid digest.
    /// Five for it and six NO_INPUTS leave it in force.
    function testFiveVotesForThePaidDigestAndSixNoInputsLeaveTheConvictionInForce() public {
        (bytes32 id,) = convictedAndAppealed();
        voteAndRule(id, 1, appealVotes(5, 0, 6));
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "the conviction stands");
        require(stake.free(MINER_A) == 200 ether - LOCK_A && stake.credits(MINER_A) == 0, "convicted, bond lost");
        assertVaults();
    }

    /// Six of eleven for the paid digest overturn the conviction: the garbage quorum is paid, the appellant is repaid,
    /// and the challenger loses its bond.
    function testSixVotesForThePaidDigestOverturnTheConviction() public {
        (bytes32 id, uint256 appealBond) = convictedAndAppealed();
        voteAndRule(id, 1, appealVotes(6, 5, 0));
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Accepted, "the paid digest stands");
        require(escrow.credits(MINER_A) == 3.575 ether && escrow.credits(MINER_B) == 2.925 ether, "paid");
        require(stake.credits(MINER_A) >= appealBond, "the appellant is repaid");
        require(stake.credits(CHALLENGER) == 0, "the challenger loses its bond");
        assertVaults();
    }

    /// e4 M1 / A5: a wallet with six tickets that sat in round 0 is barred from the appeal only for the tickets
    /// that sat; its other tickets claim appeal seats.
    function testM1_OnlyTheTicketsThatSatAreBarredFromTheAppeal() public {
        dropIdleReserve();
        bondJuror(WHALE, 6 * LOCK);
        addHonestJurors(15, LOCK);
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        require(seat(id, 0, SEED).length == 5, "seated");
        DispatJury.Seat[] memory first = jury.getSeats(id, 0);
        bool[6] memory sat;
        uint256 satCount;
        for (uint256 t; t < 6; ++t) {
            bytes32 key = jury.ticketKey(id, 0, WHALE, t);
            for (uint256 i; i < first.length; ++i) {
                if (first[i].key == key) sat[t] = true;
            }
            if (sat[t]) ++satCount;
        }
        require(satCount != 0 && satCount < 6, "the six-ticket wallet sat with some of its tickets");
        voteAndRule(id, 0, uniform(5, GARBAGE));
        appealAs(APPELLANT, id);
        drawSeed(id, APPEAL_SEED);
        for (uint256 t; t < 6; ++t) {
            vm.prank(WHALE);
            if (sat[t]) vm.expectRevert(DispatJury.Unauthorized.selector);
            jury.claimSeat(id, t);
        }
        require(jury.getSeats(id, 1).length == 6 - satCount, "every ticket that did not sit claimed a seat");
        claimAll(id, 1);
        closeClaims(id, 1);
        require(jury.getSeats(id, 1).length == 11, "the appeal is seated");
        assertVaults();
    }
}
