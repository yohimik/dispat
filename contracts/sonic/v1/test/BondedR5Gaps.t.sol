// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {BondedFinalBase} from "./BondedFinalBase.sol";

/// Forge's log recorder, which BondedBase's cheat-code interface leaves out.
interface LogRecorder {
    struct Log {
        bytes32[] topics;
        bytes data;
        address emitter;
    }

    function recordLogs() external;
    function getRecordedLogs() external returns (Log[] memory);
}

/// Behaviours of R5 and its follow-up that the package suite and the walks left unexercised (partial seats on every
/// settlement path, the claim floor, a stale job holding a release back) and the mutants of the R5 mutation pass
/// (work/soltests) that no other test killed; plus a fuzz of the settlement over votes, partial locks, case types and
/// appeals that every named payee is paid in full (K1: a claim locks at least the absence charge).
contract BondedR5GapsTest is BondedFinalBase {
    uint256 private constant REWARD = 10 ether;
    uint256 private constant FEE = 0.5 ether;
    uint256 private constant LOCK = 5.5 ether;
    uint256 private constant FLOOR = 3 * FEE;
    uint256 private constant DUST_WEI = 2;
    uint256 private constant RESERVATION = 16 * LOCK;
    bytes32 private constant SEED = keccak256("a block hash nobody chose");
    bytes32 private constant THIRD = keccak256("a third digest");
    address private constant SHORT = address(0x5407);

    function setUp() public {
        deploy();
        fundStake(MINER_A, 200 ether);
        fundStake(MINER_B, 200 ether);
        fundStake(MINER_C, 200 ether);
    }

    /// Locks `amount` of `account`'s bond as a seat on another case would.
    function lockElsewhere(address account, uint256 amount) private {
        vm.prank(address(jury));
        stake.lockSeat(account, amount, 0);
    }

    /// Four one-seat jurors and SHORT, a one-seat wallet whose bond is partly locked elsewhere so that `free` is left.
    /// Opens a challenged garbage job and records its seed. Returns the job.
    function shortWalletCase(uint256 free) private returns (bytes32 id) {
        addHonestJurors(4, LOCK);
        bondJuror(SHORT, LOCK);
        nextBlock();
        id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        if (free < LOCK) lockElsewhere(SHORT, LOCK - free);
        drawSeed(id, SEED);
    }

    function lockedBy(bytes32 id, uint8 round, address juror) private view returns (uint256 locked) {
        DispatJury.Seat[] memory seats = jury.getSeats(id, round);
        for (uint256 i; i < seats.length; ++i) {
            if (seats[i].juror == juror) return seats[i].locked;
        }
    }

    /// The claim floor (K1): one wei below the absence charge (three fees) free is refused, exactly three fees is
    /// taken.
    function testPartialClaimJustBelowAndExactlyAtTheFloor() public {
        bytes32 id = shortWalletCase(FLOOR - 1);
        vm.prank(SHORT);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        jury.claimSeat(id, 0);
        vm.prank(address(jury));
        stake.unlockSeat(SHORT, 1);
        vm.prank(SHORT);
        jury.claimSeat(id, 0);
        require(lockedBy(id, 0, SHORT) == FLOOR, "the floor exactly is locked");
        require(stake.seatLocked(SHORT) == LOCK, "the wallet's whole bond is now locked");
    }

    /// A partial seat that votes with the majority gets back exactly what it locked, and its fee.
    function testAPartialSeatIsUnlockedByWhatItLockedAndPaid() public {
        uint256 free = 2 ether;
        bytes32 id = shortWalletCase(free);
        claimAll(id, 0);
        closeClaims(id, 0);
        require(lockedBy(id, 0, SHORT) == free, "partial");
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(id);
        require(stake.seatLocked(SHORT) == LOCK - free, "only the lock elsewhere is left");
        require(stake.credits(SHORT) == FEE && stake.jurorBond(SHORT) == LOCK, "fee, nothing lost");
        assertVaults();
    }

    /// A lower claim evicts a partial seat and unlocks exactly what it locked.
    function testAnEvictedPartialSeatIsUnlockedByWhatItLocked() public {
        uint256 free = 2 ether;
        addHonestJurors(8, LOCK);
        bondJuror(SHORT, LOCK);
        nextBlock();
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        lockElsewhere(SHORT, LOCK - free);
        // A seed under which five of the eight others hold lower keys than SHORT, so its seat is evicted.
        for (uint256 n;; ++n) {
            uint256 snapshot = vm.snapshotState();
            drawSeed(id, keccak256(abi.encode("eviction seed", n)));
            bytes32 own = jury.ticketKey(id, 0, SHORT, 0);
            uint256 lower;
            for (uint256 i; i < 8; ++i) {
                if (jury.ticketKey(id, 0, pool[i], 0) < own) ++lower;
            }
            if (lower >= 5) break;
            vm.revertToStateAndDelete(snapshot);
        }
        vm.prank(SHORT);
        jury.claimSeat(id, 0);
        require(lockedBy(id, 0, SHORT) == free && stake.seatLocked(SHORT) == LOCK, "claimed with what was free");
        claimAll(id, 0);
        require(lockedBy(id, 0, SHORT) == 0, "evicted");
        require(stake.seatLocked(SHORT) == LOCK - free, "exactly the partial lock released");
        closeClaims(id, 0);
        require(jury.getSeats(id, 0).length == 5, "seated without it");
    }

    /// The pot after round 0 of a case where SHORT voted `vote` with `free` locked; returns burned and SHORT's loss.
    function settleShort(uint256 free, bytes32 shortVote, bytes32 others)
        private
        returns (uint256 burned, uint256 lost)
    {
        bytes32 id = shortWalletCase(free);
        claimAll(id, 0);
        closeClaims(id, 0);
        require(lockedBy(id, 0, SHORT) == free, "partial");
        address[] memory seated = seatedJurors(id, 0);
        bytes32[] memory votes = uniform(5, others);
        for (uint256 i; i < 5; ++i) {
            if (seated[i] == SHORT) votes[i] = shortVote;
        }
        uint256 burnedBefore = stake.totalBurned();
        voteAndRule(id, 0, votes);
        closeAndResolve(id);
        burned = stake.totalBurned() - burnedBefore;
        lost = LOCK - stake.jurorBond(SHORT);
        for (uint256 i; i < 5; ++i) {
            if (seated[i] != SHORT) require(stake.credits(seated[i]) == FEE, "every other seat is paid its fee");
        }
        require(stake.seatLocked(SHORT) == LOCK - free, "the seat's lock is gone, the lock elsewhere stays");
        assertVaults();
    }

    /// Absence on a seat that locked only the floor: it loses the whole absence charge, as a full seat does, and the
    /// pot pays and burns exactly what it would with a full seat (K1; at the 1/8 floor the burn carried a shortfall).
    function testAnAbsentSeatAtTheFloorPaysTheAbsenceChargeInFull() public {
        uint256 snapshot = vm.snapshotState();
        (uint256 burnedFull, uint256 lostFull) = settleShort(LOCK, bytes32(0), TRUE_DIGEST);
        vm.revertToStateAndDelete(snapshot);
        (uint256 burnedFloor, uint256 lostFloor) = settleShort(FLOOR, bytes32(0), TRUE_DIGEST);
        require(lostFull == 3 * FEE && lostFloor == 3 * FEE, "three fees, all of the floor it locked");
        require(burnedFull == burnedFloor, "the burn is a full seat's");
    }

    /// A losing vote (another digest under a conviction) on a seat at the floor loses the three fees in full.
    function testALosingVoteOnASeatAtTheFloorPaysThreeFeesInFull() public {
        uint256 snapshot = vm.snapshotState();
        (uint256 burnedFull, uint256 lostFull) = settleShort(LOCK, THIRD, TRUE_DIGEST);
        vm.revertToStateAndDelete(snapshot);
        (uint256 burnedFloor, uint256 lostFloor) = settleShort(FLOOR, THIRD, TRUE_DIGEST);
        require(lostFull == 3 * FEE && lostFloor == 3 * FEE, "three fees, all of the floor it locked");
        require(burnedFull == burnedFloor, "the burn is a full seat's");
    }

    /// Voting the convicted paid digest on a partial seat loses what it locked, not the whole seat lock.
    function testVotingTheConvictedPaidDigestOnAPartialSeatLosesWhatItLocked() public {
        uint256 snapshot = vm.snapshotState();
        (uint256 burnedFull, uint256 lostFull) = settleShort(LOCK, GARBAGE, TRUE_DIGEST);
        vm.revertToStateAndDelete(snapshot);
        (uint256 burnedPartial, uint256 lostPartial) = settleShort(2 ether, GARBAGE, TRUE_DIGEST);
        require(lostFull == LOCK && lostPartial == 2 ether, "the whole seat lock, capped at the 2 S it locked");
        require(burnedFull - burnedPartial == lostFull - lostPartial, "the shortfall reduces the burn only");
    }

    /// A partial seat above three fees pays the full absence charge.
    function testAnAbsentPartialSeatAboveThreeFeesPaysThemInFull() public {
        (, uint256 lost) = settleShort(2 ether, bytes32(0), TRUE_DIGEST);
        require(lost == 3 * FEE, "three fees, all covered by its 2 S");
    }

    /// The vault's cap holds a leaving juror's release back only while a job nobody ended keeps its reservation past
    /// its longest life; the permissionless call that ends the job frees the release.
    function testAStaleJobHoldsAReleaseBackUntilAnyoneEndsIt() public {
        dropIdleReserve();
        addHonestJurors(15, LOCK);
        bondJuror(SHORT, LOCK);
        nextBlock();
        uint256 created = time();
        bytes32 stale = openBonded(REWARD, 2, 9);
        require(jury.reserved() == RESERVATION && stake.totalBonded() == RESERVATION, "the pool is reserved whole");
        vm.prank(SHORT);
        stake.setJurorBond(0);
        vm.warp(stake.releaseAt(SHORT));
        // The idle reserve's own release, which the cap also counts, goes first.
        vm.prank(IDLE_RESERVE);
        stake.releaseJurorBond();
        require(time() >= created + stake.LONGEST_BONDED_SECONDS(), "the job can no longer seat");
        require(market.getJob(stale).status == Market.Status.Open, "nobody ended it");
        vm.prank(SHORT);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.releaseJurorBond();
        vm.prank(OUTSIDER);
        market.expire(stale);
        require(jury.reserved() == 0, "the ending call released the reservation");
        vm.prank(SHORT);
        stake.releaseJurorBond();
        require(stake.free(SHORT) == LOCK && stake.releasingBond(SHORT) == 0, "released whole");
    }

    // ---- Mutants of the R5 pass that no other test killed (findings/soltests-mutants.tsv) --------------------------

    /// A06, A09, F07: bond bonded after a job's creation block does not back its reservation when the job is funded
    /// later, even though the bond held now would cover it.
    function testBondAddedAfterAJobsCreationDoesNotBackItsReservation() public {
        dropIdleReserve();
        addHonestJurors(16, LOCK);
        openBonded(REWARD, 2, 9);
        bytes32 later = market.openJob{value: REWARD / 2}(bondedSpec(REWARD, 2, 9, 600, 1 days, 1 hours));
        addHonestJurors(16, LOCK);
        require(stake.totalBonded() == 2 * RESERVATION, "the bond held now covers both");
        vm.expectRevert(DispatJury.ShallowPool.selector);
        escrow.fund{value: REWARD / 2}(later);
    }

    /// A07: the bond held now must cover every reservation, not only the new one: a cut after the creation block
    /// leaves the creation-block count covering both jobs and the bond held now covering one.
    function testTheBondHeldNowMustCoverEveryReservation() public {
        dropIdleReserve();
        addHonestJurors(32, LOCK);
        openBonded(REWARD, 2, 9);
        bytes32 later = market.openJob{value: REWARD / 2}(bondedSpec(REWARD, 2, 9, 600, 1 days, 1 hours));
        for (uint256 i = 16; i < 32; ++i) {
            vm.prank(pool[i]);
            stake.setJurorBond(0);
        }
        require(stake.totalBonded() == RESERVATION, "half the pool asked to leave");
        vm.expectRevert(DispatJury.ShallowPool.selector);
        escrow.fund{value: REWARD / 2}(later);
    }

    /// R01, F03: only the marketplace releases a reservation, and only the escrow reports a completed funding.
    function testOnlyTheMarketplaceReleasesAndOnlyTheEscrowReportsFunding() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        vm.prank(OUTSIDER);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.release(id);
        vm.prank(OUTSIDER);
        vm.expectRevert(Market.Unauthorized.selector);
        market.funded(id);
        require(jury.reserved() == RESERVATION && jury.reservations(id) == RESERVATION, "reserved once");
    }

    /// R02: ending a bonded job that never reserved emits no SeatsReleased (the duty loops read the event).
    function testEndingAJobThatNeverReservedReleasesNothing() public {
        bytes32 id = market.openJob{value: REWARD / 2}(bondedSpec(REWARD, 2, 9, 600, 1 days, 1 hours));
        LogRecorder recorder = LogRecorder(address(vm));
        recorder.recordLogs();
        market.cancel(id);
        LogRecorder.Log[] memory logs = recorder.getRecordedLogs();
        for (uint256 i; i < logs.length; ++i) {
            require(logs[i].topics[0] != DispatJury.SeatsReleased.selector, "nothing was reserved, nothing released");
        }
    }

    /// C04: the vault's cap releases what the reservations leave spare, not nothing: a leaving juror with two seat
    /// locks behind one stale job gets one back at once and the other when anyone ends the job.
    function testTheCapReleasesWhatIsSpareAndTheRestOnceTheStaleJobEnds() public {
        dropIdleReserve();
        addHonestJurors(15, LOCK);
        bondJuror(SHORT, 2 * LOCK);
        nextBlock();
        bytes32 stale = openBonded(REWARD, 2, 9);
        vm.prank(SHORT);
        stake.setJurorBond(0);
        vm.warp(stake.releaseAt(SHORT));
        vm.prank(IDLE_RESERVE);
        stake.releaseJurorBond();
        vm.prank(SHORT);
        stake.releaseJurorBond();
        require(stake.free(SHORT) == LOCK && stake.releasingBond(SHORT) == LOCK, "the spare seat lock is released");
        vm.prank(OUTSIDER);
        market.expire(stale);
        vm.prank(SHORT);
        stake.releaseJurorBond();
        require(stake.free(SHORT) == 2 * LOCK && stake.releasingBond(SHORT) == 0, "the rest once the job ended");
    }

    /// P08: an unseated round gives a partial seat back exactly what it locked.
    function testAnUnseatedRoundUnlocksAPartialSeatByWhatItLocked() public {
        uint256 free = 2 ether;
        bytes32 id = shortWalletCase(free);
        vm.prank(SHORT);
        jury.claimSeat(id, 0);
        closeClaims(id, 0);
        require(jury.getRound(id, 0).isUnseated, "one claim: unseated");
        require(stake.seatLocked(SHORT) == LOCK - free, "exactly the partial lock released");
    }

    /// H01, H08: a hung appeal leaves the first round's upholding count in force, and the challenger's refund
    /// counts the first round's fees only. Round 0: two for the paid digest, two others, one absent: upheld
    /// without an upholding majority, so the challenger gets the bond less four fees. The appeal hangs with seven
    /// upholding seats (five paid, two NO_INPUTS) and nine digest votes paid from its bond.
    function testAHungAppealKeepsTheFirstUpholdingCountAndTheChallengersRefund() public {
        addHonestJurors(24, LOCK);
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        seat(id, 0, SEED);
        bytes32[] memory first = new bytes32[](5);
        first[0] = GARBAGE;
        first[1] = GARBAGE;
        first[2] = TRUE_DIGEST;
        first[3] = THIRD;
        voteAndRule(id, 0, first);
        require(!jury.getCase(id).firstIsUpheld, "upheld without an upholding majority");
        appealAs(APPELLANT, id);
        seat(id, 1, keccak256("appeal seed"));
        bytes32[] memory second = new bytes32[](11);
        for (uint256 i; i < 11; ++i) {
            second[i] = i < 5 ? GARBAGE : i < 7 ? jury.NO_INPUTS() : i < 9 ? TRUE_DIGEST : THIRD;
        }
        voteAndRule(id, 1, second);
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Accepted, "the first ruling stands");
        require(stake.credits(CHALLENGER) == 5 * FEE - 4 * FEE, "bond less the first round's four fees");
        assertVaults();
    }

    // ---- Settlement order fuzz -------------------------------------------------------------------------------------

    uint256 private constant CHALLENGED = 0;
    uint256 private constant ESCALATED = 1;
    uint256 private constant SILENCED = 2;
    uint256 private constant NO_APPEAL = 0;
    uint256 private constant APPEAL_CHANGED = 1;
    uint256 private constant APPEAL_CONFIRMED = 2;
    uint256 private constant APPEAL_HUNG = 3;
    uint256 private constant APPEAL_UNSEATED = 4;

    struct Payee {
        address account;
        bool isEscrow;
        uint256 entitled;
        uint256 before;
    }

    uint256 private rng;

    function draw(uint256 n) private returns (uint256) {
        rng = uint256(keccak256(abi.encode(rng)));
        return rng % n;
    }

    function juror(uint256 i) private pure returns (address) {
        return address(uint160(0x9000 + i));
    }

    /// One seat's vote: the paid or first digest, a second, a third, NO_INPUTS or absent.
    function anyVote() private returns (bytes32) {
        uint256 pick = draw(5);
        if (pick == 0) return GARBAGE;
        if (pick == 1) return TRUE_DIGEST;
        if (pick == 2) return THIRD;
        if (pick == 3) return jury.NO_INPUTS();
        return bytes32(0);
    }

    function strictWinner(bytes32[] memory votes) private view returns (bytes32) {
        for (uint256 i; i < votes.length; ++i) {
            if (votes[i] == bytes32(0) || votes[i] == jury.NO_INPUTS()) continue;
            uint256 count;
            for (uint256 j; j < votes.length; ++j) {
                if (votes[j] == votes[i]) ++count;
            }
            if (2 * count > votes.length) return votes[i];
        }
        return bytes32(0);
    }

    /// Appeal votes for the mode: six or more for a digest other than the first ruling's (changed), for the first
    /// ruling's digest (confirmed), or no strict majority (hung); the rest any vote.
    function appealVotes(uint256 mode, bytes32 first) private returns (bytes32[] memory votes) {
        votes = new bytes32[](11);
        bytes32 target = first == GARBAGE ? TRUE_DIGEST : GARBAGE;
        if (mode == APPEAL_CONFIRMED) target = first == bytes32(0) ? THIRD : first;
        // Half the seated appeals are unanimous: a round of eleven with no losing seat adds nothing to the pot.
        uint256 majority = mode == APPEAL_HUNG ? 0 : draw(2) == 0 ? 11 : 6 + draw(6);
        for (uint256 i; i < 11; ++i) {
            votes[i] = i < majority ? target : anyVote();
        }
        if (mode == APPEAL_HUNG) {
            // Break any accidental strict majority: at most five seats per digest.
            for (uint256 i = 5; i < 11; ++i) {
                if (strictWinner(votes) != bytes32(0)) votes[i] = jury.NO_INPUTS();
            }
        }
    }

    /// The seats of a round, each first locked elsewhere down to a random share between the floor and the lock.
    function seatRound(bytes32 id, uint8 round, uint256 first, uint256 count, bytes32 seed) private {
        drawSeed(id, seed);
        for (uint256 i = first; i < first + count; ++i) {
            uint256 kept = FLOOR + draw(LOCK - FLOOR + 1);
            if (kept < LOCK) lockElsewhere(juror(i), LOCK - kept);
            vm.prank(juror(i));
            jury.claimSeat(id, 0);
        }
        closeClaims(id, round);
    }

    function openCase(uint256 kind) private returns (bytes32 id) {
        id = openBonded(REWARD, 2, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        if (kind == SILENCED) {
            commit(id, MINER_A, GARBAGE);
            commit(id, MINER_B, TRUE_DIGEST);
            reveal(id, MINER_A, GARBAGE);
            vm.warp(time() + 10 minutes);
            market.timeoutAssignment(id, MINER_B);
            require(market.getJob(id).status == Market.Status.Silenced, "silenced");
            challenge(id);
            return id;
        }
        bytes32 second = kind == ESCALATED ? TRUE_DIGEST : GARBAGE;
        commit(id, MINER_A, GARBAGE);
        commit(id, MINER_B, second);
        reveal(id, MINER_A, GARBAGE);
        reveal(id, MINER_B, second);
        if (kind == ESCALATED) {
            market.escalate(id);
            return id;
        }
        market.accept(id, GARBAGE);
        challenge(id);
    }

    function credited(Payee memory payee) private view returns (uint256) {
        return payee.isEscrow ? escrow.credits(payee.account) : stake.credits(payee.account);
    }

    /// e4 / design note "Who pays whom", fuzzed: votes of every kind (the paid or first digest, a second, a third,
    /// NO_INPUTS, absent) on seats whose locks lie anywhere between the floor (three fees) and the full seat lock, for
    /// a challenged, an escalated and a silenced-then-challenged job, with no appeal or an appeal that changes,
    /// confirms, hangs or is not seated. Conservation: what the pot held plus every slash equals every credit it paid
    /// plus the burn, and the pot ends empty. Every named payee (the held compensation: disclosers' shares and
    /// commission, or the silent refund; the appeal's seats; the first round's seats; the appellant; the challenger)
    /// is paid exactly what the rules name, within DUST_WEI (K1; at the 1/8 floor the appellant could be short).
    /// forge-config: default.fuzz.runs = 1024
    function testFuzzSettlementOrderAndConservation(uint256 seed, uint8 kindSeed, uint8 appealSeed) public {
        rng = seed;
        uint256 kind = kindSeed % 3;
        uint256 mode = appealSeed % 5;
        dropIdleReserve();
        for (uint256 i; i < 16; ++i) {
            fundStake(juror(i), LOCK);
            vm.prank(juror(i));
            stake.setJurorBond(LOCK);
        }
        nextBlock();
        bytes32 id = openCase(kind);
        seatRound(id, 0, 0, 5, SEED);
        bytes32[] memory first = new bytes32[](5);
        // Half the first rounds convict with three seats against two for the paid digest (finding S1's corner, where
        // the convicting seats' locks decide whether a right appellant can be repaid); the rest are any votes.
        bool isConviction = draw(2) == 0;
        for (uint256 i; i < 5; ++i) {
            first[i] = isConviction ? (i < 3 ? TRUE_DIGEST : GARBAGE) : anyVote();
        }
        voteAndRule(id, 0, first);
        bytes32[] memory second = new bytes32[](11);
        if (mode != NO_APPEAL) {
            appealAs(APPELLANT, id);
            if (mode == APPEAL_UNSEATED) {
                drawSeed(id, keccak256("appeal seed"));
                closeClaims(id, 1);
            } else {
                seatRound(id, 1, 5, 11, keccak256("appeal seed"));
                second = appealVotes(mode, jury.getCase(id).firstVerdict);
                voteAndRule(id, 1, second);
            }
        } else {
            vm.warp(jury.getCase(id).appealEnd);
            jury.close(id);
        }
        require(jury.getCase(id).phase == DispatJury.Phase.Final, "final");
        settleAndCheck(id, kind, mode, first, second);
    }

    function settleAndCheck(bytes32 id, uint256 kind, uint256 mode, bytes32[] memory first, bytes32[] memory second)
        private
    {
        Payee[] memory payees = new Payee[](24);
        uint256 count;
        // Held compensation (silenced only): rank 0's share and the commission when upheld, else the silent refund.
        if (kind == SILENCED) {
            payees[count++] = Payee(MINER_A, false, 0, 0);
            payees[count++] = Payee(TREASURY, true, 0, 0);
            payees[count++] = Payee(MINER_B, false, 0, 0);
        }
        uint256 seats0 = count;
        // Seats in the order settleJurors pays them: the appeal's, then the first round's, each by seat.
        address[] memory appealSeats = seatedJurors(id, 1);
        for (uint256 i; i < appealSeats.length; ++i) {
            payees[count++] = Payee(appealSeats[i], false, 0, 0);
        }
        uint256 firstSeats = count;
        address[] memory firstRound = seatedJurors(id, 0);
        for (uint256 i; i < 5; ++i) {
            payees[count++] = Payee(firstRound[i], false, 0, 0);
        }
        uint256 appellant = count;
        payees[count++] = Payee(APPELLANT, false, 0, 0);
        uint256 challengerAt = count;
        payees[count++] = Payee(CHALLENGER, false, 0, 0);
        for (uint256 i; i < count; ++i) {
            payees[i].before = credited(payees[i]);
        }
        uint256 inflow = stake.pots(id);
        uint256 held = stake.free(MINER_A) + stake.locked(MINER_A) + stake.free(MINER_B) + stake.locked(MINER_B);
        for (uint256 i; i < 16; ++i) {
            held += stake.jurorBond(juror(i)) + stake.releasingBond(juror(i));
        }
        uint256 burned = stake.totalBurned();
        vm.prank(OUTSIDER);
        market.resolve(id);
        uint256 after_ = stake.free(MINER_A) + stake.locked(MINER_A) + stake.free(MINER_B) + stake.locked(MINER_B);
        for (uint256 i; i < 16; ++i) {
            after_ += stake.jurorBond(juror(i)) + stake.releasingBond(juror(i));
        }
        inflow += held - after_;
        uint256 outflow = stake.totalBurned() - burned;
        for (uint256 i; i < count; ++i) {
            outflow += credited(payees[i]) - payees[i].before;
        }
        require(stake.pots(id) == 0, "the pot ends empty");
        require(inflow == outflow, "pot in = credits out + burn");
        assertVaults();

        DispatJury.Case memory c = jury.getCase(id);
        bool isSeatedAppeal = mode != NO_APPEAL && mode != APPEAL_UNSEATED;
        bytes32 strict1 = isSeatedAppeal ? strictWinner(second) : bytes32(0);
        bytes32 strict0 = strict1 != bytes32(0) ? strict1 : strictWinner(first);
        if (kind == SILENCED) {
            bool isUpheld = c.verdict == GARBAGE;
            payees[0].entitled = isUpheld ? 3.575 ether : 0;
            payees[1].entitled = isUpheld ? 1.925 ether : 0;
            payees[2].entitled = isUpheld ? 0 : 5.5 ether;
        }
        for (uint256 i; i < firstSeats - seats0; ++i) {
            payees[seats0 + i].entitled = isPaidVote(second[i], strict1) ? FEE : 0;
        }
        uint256 feesPaid;
        for (uint256 i; i < 5; ++i) {
            payees[firstSeats + i].entitled = isPaidVote(first[i], strict0) ? FEE : 0;
            feesPaid += credited(payees[firstSeats + i]) - payees[firstSeats + i].before;
        }
        bool isChanged =
            jury.getRound(id, 1).isUnseated || c.hasMajority && (!c.firstHasMajority || c.verdict != c.firstVerdict);
        payees[appellant].entitled = mode != NO_APPEAL && isChanged ? 11 * FEE : 0;
        if (kind != ESCALATED) {
            uint256 bond = 5 * FEE;
            if (c.verdict != GARBAGE) payees[challengerAt].entitled = 2 * bond;
            else if (!c.isUpheld && bond > feesPaid) payees[challengerAt].entitled = bond - feesPaid;
        }
        for (uint256 i; i < count; ++i) {
            requirePaidInFull(payees[i], i);
        }
    }

    /// A payee is paid what the rules name, within DUST_WEI, and never more.
    function requirePaidInFull(Payee memory payee, uint256 index) private {
        uint256 paid = credited(payee) - payee.before;
        require(paid <= payee.entitled, "a payee was paid more than the rules name");
        if (paid + DUST_WEI < payee.entitled) {
            emit log_named_uint("short payee index", index);
            emit log_named_uint("short by (wei)", payee.entitled - paid);
        }
        require(paid + DUST_WEI >= payee.entitled, "a named payee was paid less than the rules name");
    }

    function isPaidVote(bytes32 vote, bytes32 strict) private view returns (bool) {
        if (vote == bytes32(0) || vote == jury.NO_INPUTS()) return false;
        return strict == bytes32(0) || vote == strict;
    }
}
