// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {BondedFinalBase} from "./BondedFinalBase.sol";

/// Withdraws its stake credit and, while the vault is paying it, tries to settle other people's jobs.
contract BondedFinalReentrantRecipient {
    Market private immutable market;
    DispatStake private immutable stake;
    bytes32 public silencedJob;
    bool public finalizeWorkedInside;
    bool public secondWithdrawWorkedInside;

    constructor(Market m) {
        market = m;
        stake = m.stake();
    }

    function setJob(bytes32 id) external {
        silencedJob = id;
    }

    function deposit() external payable {
        stake.deposit{value: msg.value}();
    }

    function request(uint256 amount) external {
        stake.requestWithdraw(amount);
    }

    function pull() external {
        stake.withdraw(payable(address(this)));
    }

    receive() external payable {
        try market.finalize(silencedJob) {
            finalizeWorkedInside = true;
        } catch {}
        try stake.withdraw(payable(address(this))) {
            secondWithdrawWorkedInside = true;
        } catch {}
    }
}

/// A recipient that refuses value: only its own withdrawal can fail.
contract BondedFinalRefusingRecipient {
    receive() external payable {
        revert("no");
    }
}

/// The final security re-check's property checks (verify-sol-bonded-final, FinalChecks): seeds and deadlines, the
/// releasing bond, the seat table, the silent charge, status and phase refusals, withdrawal recipients, and n2.
contract BondedFinalChecksTest is BondedFinalBase {
    uint256 private constant REWARD = 10 ether;
    uint256 private constant FEE = 0.5 ether;
    uint256 private constant LOCK = 5.5 ether;
    bytes32 private constant SEED = keccak256("a block hash nobody chose");
    bytes32 private constant OTHER = keccak256("some other digest");
    address private constant WHALE = address(0x3A1E);
    address private constant LATE = address(0x1A7E);
    address private constant DEEP = address(0xDEE9);

    function setUp() public {
        deploy();
        fundStake(MINER_A, 200 ether);
        fundStake(MINER_B, 200 ether);
        fundStake(MINER_C, 200 ether);
    }

    function garbageJob() private returns (bytes32 id) {
        id = openBonded(REWARD, 2, 9);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
    }

    function setSeed(bytes32 id, bytes32 seed) private {
        vm.setBlockhash(jury.getRound(id, jury.getCase(id).round).drawBlock, seed);
    }

    /// The seed block is usable from the block after it for 256 blocks. A zero hash or an older block only
    /// reschedules, for anyone; inside the window any call records the seed, so nobody can delay a watched case.
    /// At the deadline the round lapses even when a usable seed block exists.
    function testSeedWindowAndDeadlineBoundaries() public {
        addHonestJurors(8, LOCK);
        bytes32 id = garbageJob();
        challenge(id);
        DispatJury.Round memory r = jury.getRound(id, 0);
        require(r.seedDeadline == time() + 1 days && r.drawBlock == vm.getBlockNumber() + 5, "opened");
        vm.roll(r.drawBlock);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.draw(id);
        // A zero hash one block later: rescheduled, by anyone.
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, bytes32(0));
        vm.prank(MINER_A);
        jury.draw(id);
        r = jury.getRound(id, 0);
        require(r.reschedules == 1 && r.drawBlock == vm.getBlockNumber() + 5, "rescheduled five blocks ahead");
        // The accomplice cannot reschedule again while the new seed block is fresh: its call would record the seed.
        vm.roll(r.drawBlock);
        vm.prank(MINER_A);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.draw(id);
        uint256 snapshot = vm.snapshotState();
        vm.roll(r.drawBlock + 257);
        vm.setBlockhash(r.drawBlock, SEED);
        vm.prank(MINER_A);
        jury.draw(id);
        require(jury.getRound(id, 0).reschedules == 2 && jury.getRound(id, 0).seed == bytes32(0), "257 blocks: stale");
        vm.revertToStateAndDelete(snapshot);
        vm.roll(r.drawBlock + 256);
        vm.setBlockhash(r.drawBlock, SEED);
        vm.prank(MINER_A);
        jury.draw(id);
        r = jury.getRound(id, 0);
        require(r.seed == SEED && r.claimEnd == time() + 1 hours, "256 blocks: the accomplice itself records it");
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.draw(id);
        // A second case: one second before the deadline a seed is recorded; at the deadline the round lapses.
        bytes32 other = garbageJob();
        challenge(other);
        r = jury.getRound(other, 0);
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, SEED);
        snapshot = vm.snapshotState();
        vm.warp(r.seedDeadline - 1);
        jury.draw(other);
        require(jury.getCase(other).phase == DispatJury.Phase.Claiming, "recorded in the last second");
        require(jury.getRound(other, 0).claimEnd == r.seedDeadline - 1 + 1 hours, "claims run a full hour");
        vm.revertToStateAndDelete(snapshot);
        vm.warp(r.seedDeadline);
        jury.draw(other);
        require(jury.getRound(other, 0).isLapsed, "at the deadline the round lapses, usable seed block or not");
        require(jury.getCase(other).phase == DispatJury.Phase.Final, "final");
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.draw(other);
    }

    /// Every deadline taken at its last second: the longest life of a bonded job ends four seconds before
    /// creation + LONGEST_BONDED_SECONDS, and a juror that cut its bond in the creation block is still lockable
    /// for the appeal's last claim and cannot release before it.
    function testTheLongestLifeEndsInsideTheReleaseDelay() public {
        addHonestJurors(15, LOCK);
        bondJuror(LATE, LOCK);
        pool.pop();
        nextBlock();
        uint256 created = time();
        bytes32 id = market.openJob{value: REWARD}(bondedSpec(REWARD, 2, 3, 1 days, 7 days, 3 days));
        vm.prank(LATE);
        stake.setJurorBond(0);
        require(stake.releaseAt(LATE) == created + stake.LONGEST_BONDED_SECONDS(), "release time");
        pair(id, GARBAGE, GARBAGE);
        vm.warp(created + 7 days);
        vm.prank(OUTSIDER);
        market.expire(id);
        require(market.disclosedAt(id) == created + 7 days, "disclosed at expiry");
        vm.warp(created + 10 days - 1);
        challenge(id);
        vm.warp(jury.getRound(id, 0).seedDeadline - 1);
        drawSeed(id, SEED);
        claimAll(id, 0);
        closeClaims(id, 0);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        require(jury.getRound(id, 0).revealEnd == created + 10 days - 1 + 1 days - 1 + 27 hours, "round 0");
        vm.warp(jury.getCase(id).appealEnd - 1);
        appealAs(MINER_A, id);
        vm.warp(jury.getRound(id, 1).seedDeadline - 1);
        drawSeed(id, keccak256("appeal"));
        require(claimAll(id, 1) == 10, "ten of the eleven seats from jurors that did not sit before");
        vm.warp(jury.getRound(id, 1).claimEnd - 1);
        vm.prank(LATE);
        vm.expectRevert(DispatStake.NotReady.selector);
        stake.releaseJurorBond();
        vm.prank(LATE);
        jury.claimSeat(id, 0);
        closeClaims(id, 1);
        require(seatedJurors(id, 1).length == 11, "the cut bond seats the appeal");
        voteAndRule(id, 1, uniform(11, TRUE_DIGEST));
        require(time() == created + stake.LONGEST_BONDED_SECONDS() - 4, "four deadlines taken one second early");
        require(time() < stake.releaseAt(LATE), "still before the cut bond's release");
        vm.prank(OUTSIDER);
        market.resolve(id);
        vm.warp(stake.releaseAt(LATE));
        vm.prank(LATE);
        stake.releaseJurorBond();
        require(stake.free(LATE) == LOCK && stake.credits(LATE) == FEE, "released whole, fee earned");
        assertVaults();
    }

    /// The releasing bond: lockable but not counted, not released under a seat lock, slashed first, timer restarted
    /// by a further cut, taken back first by a rise; nothing is counted twice.
    function testReleasingBondIsLockedSlashedFirstAndNeverCountedTwice() public {
        dropIdleReserve();
        bondJuror(WHALE, 2 * LOCK);
        addHonestJurors(14, LOCK);
        bytes32 id = garbageJob();
        vm.prank(WHALE);
        stake.setJurorBond(LOCK);
        nextBlock();
        require(stake.releasingBond(WHALE) == LOCK && stake.lockableBond(WHALE) == 2 * LOCK, "cut is releasing");
        require(stake.totalBonded() == 15 * LOCK && stake.totalReleasing() == LOCK + IDLE_RESERVE_BOND, "totals");
        require(ticketsOf(id, WHALE) == 2, "both tickets kept for the job created before the cut");
        vm.expectRevert(DispatJury.ShallowPool.selector);
        openBonded(REWARD, 2, 9);
        challenge(id);
        drawSeed(id, SEED);
        // Only the whale and three others claim: five seats.
        vm.startPrank(WHALE);
        jury.claimSeat(id, 0);
        jury.claimSeat(id, 1);
        vm.stopPrank();
        for (uint256 i = 1; i < 4; ++i) {
            vm.prank(pool[i]);
            jury.claimSeat(id, 0);
        }
        require(stake.seatLocked(WHALE) == 2 * LOCK, "the second seat locks the releasing bond");
        closeClaims(id, 0);
        uint64 releaseAt = stake.releaseAt(WHALE);
        vm.warp(releaseAt - 1);
        vm.prank(WHALE);
        vm.expectRevert(DispatStake.NotReady.selector);
        stake.releaseJurorBond();
        vm.warp(releaseAt);
        vm.prank(WHALE);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.releaseJurorBond();
        // A further cut restarts the delay for all of it.
        vm.prank(WHALE);
        stake.setJurorBond(0);
        require(stake.releaseAt(WHALE) == releaseAt + stake.JUROR_RELEASE_SECONDS(), "restarted");
        require(stake.releasingBond(WHALE) == 2 * LOCK && stake.jurorBond(WHALE) == 0, "all releasing");
        // Nobody voted: each seat loses three fees, taken from the releasing bond.
        vm.prank(OUTSIDER);
        jury.rule(id);
        vm.prank(OUTSIDER);
        jury.close(id);
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(stake.releasingBond(WHALE) == 2 * LOCK - 6 * FEE && stake.seatLocked(WHALE) == 0, "slashed twice");
        require(stake.totalReleasing() == 2 * LOCK - 6 * FEE + IDLE_RESERVE_BOND, "total follows");
        require(stake.jurorBond(pool[1]) == LOCK - 3 * FEE, "a bonded seat pays from its bond");
        require(stake.bondBefore(pool[1], vm.getBlockNumber() + 1) == LOCK - 3 * FEE, "and its history follows");
        // A rise takes the releasing bond back first: the whale has no free stake.
        require(stake.free(WHALE) == 0, "no free stake");
        vm.prank(WHALE);
        stake.setJurorBond(LOCK);
        require(stake.releasingBond(WHALE) == LOCK - 6 * FEE && stake.jurorBond(WHALE) == LOCK, "taken back");
        vm.prank(WHALE);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.setJurorBond(2 * LOCK);
        vm.warp(stake.releaseAt(WHALE));
        vm.prank(WHALE);
        stake.releaseJurorBond();
        require(stake.free(WHALE) == LOCK - 6 * FEE && stake.releasingBond(WHALE) == 0, "released");
        require(stake.free(WHALE) + stake.jurorBond(WHALE) == 2 * LOCK - 6 * FEE, "sum of the parts");
        vm.prank(WHALE);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.releaseJurorBond();
        assertVaults();
    }

    /// One case with a two-seat wallet and three one-seat jurors, voted as given; returns the seated order
    /// [whale, whale, a, b, c] by wallet (the whale's vote counts for both of its seats).
    function tableCase(bytes32 whaleVote, bytes32 a, bytes32 b, bytes32 c)
        private
        returns (bytes32 id, address[3] memory singles, uint256 bond)
    {
        bondJuror(WHALE, 2 * LOCK);
        addHonestJurors(3, LOCK);
        singles = [pool[1], pool[2], pool[3]];
        id = garbageJob();
        bond = challenge(id);
        address[] memory seated = seat(id, 0, SEED);
        require(seated.length == 5, "five seats");
        bytes32[] memory digests = new bytes32[](5);
        for (uint256 i; i < 5; ++i) {
            digests[i] = seated[i] == WHALE ? whaleVote : seated[i] == singles[0] ? a : seated[i] == singles[1] ? b : c;
        }
        voteAndRule(id, 0, digests);
        closeAndResolve(id);
    }

    /// Seat table, column "majority for the paid digest": the paid voters (the two-seat wallet twice) get lock and
    /// fee, another digest loses three fees, NO_INPUTS gets its lock and no fee; the challenger gets nothing.
    function testSeatTableMajorityForThePaidDigest() public {
        (bytes32 id, address[3] memory s, uint256 bond) = tableCase(GARBAGE, GARBAGE, OTHER, jury.NO_INPUTS());
        require(stake.credits(WHALE) == 2 * FEE && stake.jurorBond(WHALE) == 2 * LOCK, "two seats, two fees");
        require(stake.credits(s[0]) == FEE && stake.jurorBond(s[0]) == LOCK, "paid voter");
        require(stake.credits(s[1]) == 0 && stake.jurorBond(s[1]) == LOCK - 3 * FEE, "another digest: 3 fees");
        require(stake.credits(s[2]) == 0 && stake.jurorBond(s[2]) == LOCK, "NO_INPUTS: lock back, no fee");
        require(stake.credits(CHALLENGER) == 0, "upheld by a majority of seats");
        require(stake.totalBurned() == bond + 3 * FEE - 3 * FEE, "pot: bond + slash - three fees");
        require(escrow.credits(MINER_A) == 3.575 ether, "paid");
        require(
            stake.seatLocked(WHALE) + stake.seatLocked(s[0]) + stake.seatLocked(s[1]) + stake.seatLocked(s[2]) == 0,
            "unlocked"
        );
        id;
        assertVaults();
    }

    /// Same column, the absent seat: three fees.
    function testSeatTableAbsentUnderAMajorityForThePaidDigest() public {
        (, address[3] memory s,) = tableCase(GARBAGE, GARBAGE, bytes32(0), bytes32(0));
        require(stake.jurorBond(s[1]) == LOCK - 3 * FEE && stake.jurorBond(s[2]) == LOCK - 3 * FEE, "absent: 3 fees");
        require(stake.credits(WHALE) == 2 * FEE && stake.credits(s[0]) == FEE, "paid voters");
        assertVaults();
    }

    /// Column "majority for another digest": its voters get lock and fee; a seat for the paid digest loses its whole
    /// lock; NO_INPUTS loses three fees. The challenger gets bond and bounty, the client its reward.
    function testSeatTableMajorityForAnotherDigest() public {
        (bytes32 id, address[3] memory s, uint256 bond) = tableCase(TRUE_DIGEST, TRUE_DIGEST, GARBAGE, jury.NO_INPUTS());
        require(stake.credits(WHALE) == 2 * FEE && stake.credits(s[0]) == FEE, "verdict voters");
        require(stake.jurorBond(s[1]) == 0, "a seat for the convicted paid digest loses the whole lock");
        require(stake.jurorBond(s[2]) == LOCK - 3 * FEE, "NO_INPUTS under a conviction: 3 fees");
        require(stake.credits(CHALLENGER) == 2 * bond && clientRefund(id) == REWARD, "challenger and client");
        assertVaults();
    }

    /// Same column: a third digest and an absent seat lose three fees each; a two-seat wallet that voted the
    /// convicted paid digest loses both locks.
    function testSeatTableLosersUnderAConviction() public {
        uint256 snapshot = vm.snapshotState();
        (, address[3] memory s,) = tableCase(TRUE_DIGEST, TRUE_DIGEST, OTHER, bytes32(0));
        require(stake.jurorBond(s[1]) == LOCK - 3 * FEE && stake.jurorBond(s[2]) == LOCK - 3 * FEE, "3 fees each");
        vm.revertToStateAndDelete(snapshot);
        (, s,) = tableCase(GARBAGE, TRUE_DIGEST, TRUE_DIGEST, TRUE_DIGEST);
        require(stake.jurorBond(WHALE) == 0 && stake.credits(WHALE) == 0, "two seats, two whole locks");
        require(stake.credits(s[0]) == FEE && stake.credits(s[1]) == FEE && stake.credits(s[2]) == FEE, "verdict");
        assertVaults();
    }

    /// Column "no majority": every digest voter gets lock and fee, NO_INPUTS its lock, the absent seat loses three
    /// fees. NO_INPUTS counts as upholding for the challenger's bond: two paid seats and one NO_INPUTS are a
    /// majority of upholding seats, so the challenger gets nothing back although no digest had a majority.
    function testSeatTableWithoutAMajority() public {
        uint256 snapshot = vm.snapshotState();
        (, address[3] memory s, uint256 bond) = tableCase(GARBAGE, TRUE_DIGEST, OTHER, jury.NO_INPUTS());
        require(stake.credits(WHALE) == 2 * FEE && stake.credits(s[0]) == FEE && stake.credits(s[1]) == FEE, "fees");
        require(stake.credits(s[2]) == 0 && stake.jurorBond(s[2]) == LOCK, "NO_INPUTS: lock, no fee");
        require(stake.jurorBond(s[0]) == LOCK && stake.jurorBond(s[1]) == LOCK, "no dissent slash");
        require(stake.credits(CHALLENGER) == 0, "three upholding seats of five keep the whole bond from it");
        require(escrow.credits(MINER_A) == 3.575 ether, "the paid digest stands");
        vm.revertToStateAndDelete(snapshot);
        (, s, bond) = tableCase(TRUE_DIGEST, GARBAGE, OTHER, bytes32(0));
        require(stake.credits(WHALE) == 2 * FEE && stake.credits(s[0]) == FEE && stake.credits(s[1]) == FEE, "fees");
        require(stake.jurorBond(s[2]) == LOCK - 3 * FEE, "absent: 3 fees");
        require(stake.credits(CHALLENGER) == bond - 4 * FEE, "one upholding seat: the bond less the four fees");
        assertVaults();
    }

    function share(uint256 reward, uint8 matches, uint256 rank) private pure returns (uint256) {
        uint256 bps = matches == 2 ? (rank == 0 ? 5500 : 4500) : (rank == 0 ? 4000 : rank == 1 ? 3500 : 2500);
        return (reward * 6500 / 10000) * bps / 10000;
    }

    /// The grossed-up silent charge over the whole validated range: rewards 2 S to 1e9 S, two or three miners,
    /// every allowed multiple, one or two silent ranks, ended by finalize, by an upholding jury or by a
    /// conviction. The lock always covers the charge; disclosers get their rank shares, the treasury the
    /// commission on them, the silent get all but the fee back on a conviction; nothing is created or lost.
    function testFuzzSilentChargeAtEveryValidatedSpec(uint256 rewardSeed, uint8 kSeed, uint8 maskSeed, uint8 pathSeed)
        public
    {
        uint256 reward = 2 ether + rewardSeed % (1_000_000_000 ether);
        uint8 matches = maskSeed % 2 == 0 ? 2 : 3;
        uint8 k = matches == 2 ? 3 + kSeed % 17 : 5 + kSeed % 15;
        // Bits of `silentMask` name the silent ranks; at least one rank discloses and one stays silent.
        uint8 full = matches == 2 ? 3 : 7;
        uint8 silentMask = 1 + (maskSeed / 2) % (full - 1);
        uint8 path = pathSeed % 3;
        fundStake(DEEP, 16 * 11 * reward);
        vm.prank(DEEP);
        stake.setJurorBond(16 * 11 * reward);
        addHonestJurors(5, 11 * reward);
        address[3] memory miners = [MINER_A, MINER_B, MINER_C];
        for (uint256 i; i < matches; ++i) {
            fundStake(miners[i], 20 * reward);
        }
        uint256 treasuryBefore = escrow.credits(TREASURY);
        vm.deal(address(this), 2 * reward);
        bytes32 id = market.openJob{value: reward}(bondedSpec(reward, matches, k, 600, 1 days, 1 hours));
        uint256 fee = market.jurorFee(id);
        require(fee == reward * 500 / 10000, "5 % above the floor");
        uint256[3] memory before;
        for (uint256 i; i < matches; ++i) {
            admit(id, miners[i]);
            before[i] = stake.free(miners[i]);
        }
        uint256 owed;
        uint256 silent;
        for (uint256 i; i < matches; ++i) {
            commit(id, miners[i], GARBAGE);
            if (silentMask & (1 << i) != 0) ++silent;
            else owed += share(reward, matches, i);
        }
        for (uint256 i; i < matches; ++i) {
            if (silentMask & (1 << i) == 0) reveal(id, miners[i], GARBAGE);
        }
        vm.warp(time() + 10 minutes);
        vm.prank(OUTSIDER);
        market.escalate(id);
        require(market.getJob(id).status == Market.Status.Silenced, "silenced");
        uint256 gross = owed * 10000 / 6500;
        uint256 part = (gross + silent - 1) / silent;
        uint256 charged;
        for (uint256 i; i < matches; ++i) {
            if (silentMask & (1 << i) == 0) continue;
            require(fee + part <= k * share(reward, matches, i), "the lock covers the charge");
            require(stake.free(miners[i]) == before[i] - fee - part, "charged fee and its part of the gross");
            charged += fee + part;
        }
        require(stake.pots(id) == charged, "held in the pot");
        uint256 burnedBefore = stake.totalBurned();
        if (path == 0) {
            vm.warp(time() + 1 hours);
            vm.prank(OUTSIDER);
            market.finalize(id);
        } else {
            uint256 bond = challengeAs(CHALLENGER, id);
            seat(id, 0, SEED);
            voteAndRule(id, 0, uniform(5, path == 1 ? GARBAGE : TRUE_DIGEST));
            closeAndResolve(id);
            require(stake.credits(CHALLENGER) == (path == 1 ? 0 : 2 * bond), "challenger");
        }
        for (uint256 i; i < matches; ++i) {
            bool isSilent = silentMask & (1 << i) != 0;
            if (path == 2) {
                require(stake.credits(miners[i]) == (isSilent ? part : 0), "convicted: the silent get their part back");
                if (!isSilent) {
                    require(stake.free(miners[i]) == before[i] - k * share(reward, matches, i), "lock lost");
                }
            } else {
                require(stake.credits(miners[i]) == (isSilent ? 0 : share(reward, matches, i)), "upheld: shares paid");
                if (!isSilent) require(stake.free(miners[i]) == before[i], "lock back");
            }
            require(stake.locked(miners[i]) == 0 && market.locks(id, miners[i]) == 0, "no lock left");
        }
        require(escrow.credits(TREASURY) - treasuryBefore == (path == 2 ? 0 : gross - owed), "treasury");
        if (path == 0) require(stake.totalBurned() - burnedBefore == charged - gross, "fees and dust burned");
        require(stake.pots(id) == 0 && clientRefund(id) == reward, "pot empty, client refunded");
        assertVaults();
    }

    function mustFail(address caller, uint256 value, bytes memory data, string memory what) private {
        vm.deal(caller, caller.balance + value);
        vm.prank(caller);
        (bool success,) = address(market).call{value: value}(data);
        require(!success, what);
    }

    /// Every marketplace entry point that a status must refuse, tried now and thirty days later.
    function refuseAll(bytes32 id, bool finalizeAllowed, bool challengeAllowed, bool resolveAllowed) private {
        bytes32 commitment = market.computeCommitment(id, MINER_C, GARBAGE, SALT);
        mustFail(MINER_C, 0, abi.encodeCall(market.claim, (id)), "claim");
        mustFail(address(this), 0, abi.encodeCall(market.confirm, (id, MINER_C)), "confirm");
        mustFail(MINER_A, 0, abi.encodeCall(market.commitResult, (id, commitment)), "commit");
        mustFail(MINER_A, 0, abi.encodeCall(market.reveal, (id, GARBAGE, SALT)), "reveal A");
        mustFail(MINER_B, 0, abi.encodeCall(market.reveal, (id, GARBAGE, SALT)), "reveal B");
        mustFail(address(this), 0, abi.encodeCall(market.seal, (id)), "seal");
        mustFail(OUTSIDER, 0, abi.encodeCall(market.accept, (id, GARBAGE)), "accept");
        mustFail(OUTSIDER, 0, abi.encodeCall(market.escalate, (id)), "escalate");
        mustFail(OUTSIDER, 0, abi.encodeCall(market.timeoutAssignment, (id, MINER_A)), "timeout A");
        mustFail(OUTSIDER, 0, abi.encodeCall(market.timeoutAssignment, (id, MINER_B)), "timeout B");
        mustFail(address(this), 0, abi.encodeCall(market.cancel, (id)), "cancel");
        mustFail(address(this), 0, abi.encodeCall(market.withdrawFunding, (id)), "withdrawFunding");
        mustFail(OUTSIDER, 0, abi.encodeCall(market.expire, (id)), "expire");
        mustFail(address(this), 0, abi.encodeCall(market.dispute, (id, MINER_A, keccak256("e"))), "dispute");
        mustFail(MINER_A, 0, abi.encodeCall(market.reportFailure, (id, keccak256("e"))), "reportFailure");
        mustFail(address(this), 0, abi.encodeCall(market.excuseFailure, (id, MINER_A)), "excuseFailure");
        mustFail(address(this), 0, abi.encodeCall(market.recordDisagreement, (id)), "recordDisagreement");
        if (!challengeAllowed) mustFail(CHALLENGER, 5 * FEE, abi.encodeCall(market.challenge, (id)), "challenge");
        if (!finalizeAllowed) mustFail(OUTSIDER, 0, abi.encodeCall(market.finalize, (id)), "finalize");
        if (!resolveAllowed) mustFail(OUTSIDER, 0, abi.encodeCall(market.resolve, (id)), "resolve");
    }

    /// Status by function: what each state of a bonded job refuses, before and long after every deadline.
    function testEveryStatusRefusesWhatItShould() public {
        addHonestJurors(8, LOCK);
        // Challengeable: only challenge (inside the window) and finalize (after it).
        bytes32 id = garbageJob();
        refuseAll(id, false, true, false);
        uint256 snapshot = vm.snapshotState();
        vm.warp(time() + 30 days);
        refuseAll(id, true, false, false);
        vm.revertToStateAndDelete(snapshot);
        // Disputed: nothing but resolve, and that only once the case is final.
        challenge(id);
        refuseAll(id, false, false, false);
        snapshot = vm.snapshotState();
        vm.warp(time() + 30 days);
        refuseAll(id, false, false, false);
        jury.draw(id);
        require(jury.getRound(id, 0).isLapsed, "lapsed");
        refuseAll(id, false, false, true);
        // Accepted (resolved, paid digest stands): nothing at all.
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Accepted, "accepted");
        refuseAll(id, false, false, false);
        vm.revertToStateAndDelete(snapshot);
        // Cancelled by a conviction.
        seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "cancelled");
        refuseAll(id, false, false, false);
        vm.warp(time() + 30 days);
        refuseAll(id, false, false, false);
        // Silenced: challenge inside the window, finalize after it; then Expired refuses everything.
        bytes32 quiet = openBonded(REWARD, 2, 9);
        admit(quiet, MINER_A);
        admit(quiet, MINER_B);
        commit(quiet, MINER_A, GARBAGE);
        commit(quiet, MINER_B, GARBAGE);
        reveal(quiet, MINER_A, GARBAGE);
        vm.warp(time() + 10 minutes);
        market.timeoutAssignment(quiet, MINER_B);
        require(market.getJob(quiet).status == Market.Status.Silenced, "silenced");
        refuseAll(quiet, false, true, false);
        vm.warp(time() + 1 hours);
        refuseAll(quiet, true, false, false);
        market.finalize(quiet);
        require(market.getJob(quiet).status == Market.Status.Expired, "expired");
        refuseAll(quiet, false, false, false);
        vm.warp(time() + 30 days);
        refuseAll(quiet, false, false, false);
        assertVaults();
    }

    function juryFails(bytes32 id, address juror, bool[8] memory allowed) private {
        uint256 appealBond = 11 * FEE;
        bytes32 commitment = jury.voteCommitment(id, jury.getCase(id).round, juror, TRUE_DIGEST, SALT);
        bytes[8] memory calls = [
            abi.encodeCall(jury.draw, (id)),
            abi.encodeCall(jury.claimSeat, (id, 0)),
            abi.encodeCall(jury.seatJury, (id)),
            abi.encodeCall(jury.commitVote, (id, commitment)),
            abi.encodeCall(jury.revealVote, (id, TRUE_DIGEST, SALT)),
            abi.encodeCall(jury.rule, (id)),
            abi.encodeCall(jury.appeal, (id)),
            abi.encodeCall(jury.close, (id))
        ];
        for (uint256 i; i < 8; ++i) {
            if (allowed[i]) continue;
            uint256 value = i == 6 ? appealBond : 0;
            address caller = i == 6 ? APPELLANT : juror;
            vm.prank(caller);
            (bool success,) = address(jury).call{value: value}(calls[i]);
            require(!success, "a jury call the phase must refuse went through");
        }
        // Never open to anyone but the marketplace, in any phase.
        vm.prank(juror);
        (bool opened,) = address(jury).call(abi.encodeCall(jury.open, (id, FEE, 600, bytes32(0), 1, 1)));
        vm.prank(juror);
        (bool settled,) = address(jury).call(abi.encodeCall(jury.settleJurors, (id)));
        vm.prank(juror);
        (bool attached,) = address(jury).call(abi.encodeCall(jury.attach, (stake)));
        require(!opened && !settled && !attached, "marketplace-only entry points");
    }

    /// Phase by function for the jury: None, Seeding, Claiming (both sides of claimEnd), Voting (commit and reveal
    /// windows), Ruled (both sides of appealEnd), Final.
    function testEveryJuryPhaseRefusesWhatItShould() public {
        addHonestJurors(5, LOCK);
        address juror = pool[0];
        bytes32 id = garbageJob();
        bool[8] memory none;
        juryFails(id, juror, none);
        challenge(id);
        // Seeding: only draw (and that only after the seed block).
        juryFails(id, juror, none);
        juryFails(id, juror, [true, false, false, false, false, false, false, false]);
        drawSeed(id, SEED);
        // Claiming before claimEnd: only claimSeat.
        juryFails(id, juror, [false, true, false, false, false, false, false, false]);
        claimAll(id, 0);
        vm.warp(jury.getRound(id, 0).claimEnd);
        // Claiming after claimEnd: seatJury, or a seated juror's commit.
        juryFails(id, juror, [false, false, true, true, false, false, false, false]);
        jury.seatJury(id);
        // Voting, commit window: only commitVote.
        juryFails(id, juror, [false, false, false, true, false, false, false, false]);
        bytes32 commitment = jury.voteCommitment(id, 0, juror, TRUE_DIGEST, SALT);
        vm.prank(juror);
        jury.commitVote(id, commitment);
        juryFails(id, juror, none);
        vm.warp(jury.getRound(id, 0).commitEnd);
        // Reveal window: only revealVote.
        juryFails(id, juror, [false, false, false, false, true, false, false, false]);
        vm.prank(juror);
        jury.revealVote(id, TRUE_DIGEST, SALT);
        juryFails(id, juror, none);
        vm.warp(jury.getRound(id, 0).revealEnd);
        juryFails(id, juror, [false, false, false, false, false, true, false, false]);
        jury.rule(id);
        // Ruled: appeal before appealEnd, close from it.
        juryFails(id, juror, [false, false, false, false, false, false, true, false]);
        vm.warp(jury.getCase(id).appealEnd);
        juryFails(id, juror, [false, false, false, false, false, false, false, true]);
        jury.close(id);
        juryFails(id, juror, none);
        market.resolve(id);
        juryFails(id, juror, none);
    }

    /// A recipient of a stake withdrawal can re-enter, but the vault's guard only makes its own nested attempts
    /// fail; nothing stays blocked for others. A recipient that refuses value blocks only its own withdrawal.
    function testAWithdrawalRecipientCannotBlockOrReenterSettlement() public {
        bytes32 quiet = openBonded(REWARD, 2, 9);
        admit(quiet, MINER_A);
        admit(quiet, MINER_B);
        commit(quiet, MINER_A, TRUE_DIGEST);
        commit(quiet, MINER_B, GARBAGE);
        reveal(quiet, MINER_A, TRUE_DIGEST);
        vm.warp(time() + 10 minutes);
        market.timeoutAssignment(quiet, MINER_B);
        BondedFinalReentrantRecipient recipient = new BondedFinalReentrantRecipient(market);
        recipient.setJob(quiet);
        recipient.deposit{value: 7 ether}();
        recipient.request(7 ether);
        vm.warp(time() + 21 days);
        recipient.pull();
        require(address(recipient).balance == 7 ether, "paid once");
        require(!recipient.finalizeWorkedInside() && !recipient.secondWithdrawWorkedInside(), "nested calls refused");
        vm.prank(OUTSIDER);
        market.finalize(quiet);
        require(stake.credits(MINER_A) == 3.575 ether && escrow.credits(TREASURY) == 1.925 ether, "settled after");
        BondedFinalRefusingRecipient refusing = new BondedFinalRefusingRecipient();
        vm.prank(MINER_A);
        vm.expectRevert(DispatStake.TransferFailed.selector);
        stake.withdraw(payable(address(refusing)));
        vm.prank(MINER_A);
        stake.withdraw(payable(MINER_A));
        require(MINER_A.balance == 3.575 ether, "the same credit leaves to an address that takes it");
        assertVaults();
    }

    /// n2 (m5 residue): a miner that only reported a failure stored its evidence hash in its commitment word and
    /// could challenge a silenced job. The reviewer's setup can no longer be silenced: a silence needs every slot
    /// committed (e4 m4), and B never committed, so the job expires and nobody can challenge it.
    function testN2_TheReviewersSetupIsNoLongerSilencedSoTheReporterCannotChallenge() public {
        addHonestJurors(8, LOCK);
        bytes32 id = openBonded(REWARD, 3, 5);
        uint64 expiresAt = market.getJob(id).spec.expiresAt;
        admit(id, MINER_A);
        admit(id, MINER_B);
        admit(id, MINER_C);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_C, TRUE_DIGEST);
        vm.prank(MINER_B);
        market.reportFailure(id, keccak256("evidence"));
        vm.warp(time() + 600);
        market.timeoutAssignment(id, MINER_B);
        require(stake.free(MINER_B) == 200 ether, "never committed, never charged");
        vm.warp(expiresAt - 11 minutes);
        reveal(id, MINER_A, TRUE_DIGEST);
        vm.warp(expiresAt);
        market.expire(id);
        require(market.getJob(id).status == Market.Status.Expired, "two of three committed: no silence");
        uint256 bond = 5 * market.jurorFee(id);
        vm.deal(MINER_B, bond);
        vm.prank(MINER_B);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge{value: bond}(id);
    }

    /// n2 with every slot committed: a fourth miner takes the slot the failure freed and commits, so the job is
    /// silenced. The reporter's assignment is TimedOut with a non-zero commitment word, but the silence did not
    /// charge it, so its challenge is refused; the committer the silence charged may challenge.
    function testN2_AFailureReporterCannotChallengeAJobSilencedWithEverySlotCommitted() public {
        addHonestJurors(8, LOCK);
        address fourth = address(0x104);
        fundStake(fourth, 200 ether);
        bytes32 id = openBonded(REWARD, 3, 5);
        uint64 expiresAt = market.getJob(id).spec.expiresAt;
        admit(id, MINER_A);
        admit(id, MINER_B);
        admit(id, MINER_C);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_C, TRUE_DIGEST);
        vm.prank(MINER_B);
        market.reportFailure(id, keccak256("evidence"));
        vm.warp(time() + 600);
        market.timeoutAssignment(id, MINER_B);
        require(market.getAssignment(id, MINER_B).commitment != bytes32(0), "the evidence sits in the commitment word");
        admit(id, fourth);
        commit(id, fourth, TRUE_DIGEST);
        vm.warp(expiresAt - 11 minutes);
        reveal(id, MINER_A, TRUE_DIGEST);
        vm.warp(expiresAt);
        market.expire(id);
        require(market.getJob(id).status == Market.Status.Silenced, "every slot committed: silenced");
        uint256 bond = 5 * market.jurorFee(id);
        vm.deal(MINER_B, bond);
        vm.prank(MINER_B);
        vm.expectRevert(Market.Unauthorized.selector);
        market.challenge{value: bond}(id);
        challengeAs(MINER_C, id);
        require(market.challengers(id) == MINER_C, "a committer the silence charged holds the challenge");
    }
}
