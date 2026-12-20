// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {BondedBase} from "./BondedBase.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";

/// Re-enters the stake vault while it is paying out.
contract ReentrantStaker {
    DispatStake private immutable stake;
    bool public reentryBlocked;

    constructor(DispatStake stakeContract) {
        stake = stakeContract;
    }

    function join() external payable {
        stake.deposit{value: msg.value}();
    }

    function unbond(uint256 amount) external {
        stake.requestWithdraw(amount);
    }

    function pull() external {
        stake.withdraw(payable(address(this)));
    }

    receive() external payable {
        try stake.withdraw(payable(address(this))) {}
        catch {
            reentryBlocked = true;
        }
    }
}

/// Properties of the bonded market that held under attack, boundaries, and measurements. A PASS means it holds.
contract BondedChecksTest is BondedBase {
    uint256 private constant REWARD = 10 ether;
    bytes32 private constant SEED = keccak256("seed");
    bytes32 private constant THIRD = keccak256("a third digest");
    address private constant SPONSOR = address(0x5907);

    function setUp() public {
        deploy();
        fundStake(MINER_A, 200 ether);
        fundStake(MINER_B, 200 ether);
        fundStake(MINER_C, 200 ether);
    }

    function challenged(bytes32 digest) private returns (bytes32 id) {
        id = openBonded(REWARD, 2, 9);
        pair(id, digest, digest);
        market.accept(id, digest);
        challenge(id);
    }

    function appealAs(address appellant, bytes32 id) private returns (uint256 bond) {
        bond = jury.APPEAL_SIZE() * market.jurorFee(id);
        vm.deal(appellant, appellant.balance + bond);
        vm.prank(appellant);
        jury.appeal{value: bond}(id);
    }

    /// Pool members in ascending order of the key of their ticket 0 (each holds exactly one ticket here).
    function byKey(bytes32 id, uint8 round) private view returns (address[] memory order) {
        order = new address[](pool.length);
        for (uint256 i; i < pool.length; ++i) {
            order[i] = pool[i];
        }
        for (uint256 i = 1; i < order.length; ++i) {
            for (
                uint256 j = i;
                j > 0 && jury.ticketKey(id, round, order[j - 1], 0) > jury.ticketKey(id, round, order[j], 0);
                --j
            ) {
                (order[j - 1], order[j]) = (order[j], order[j - 1]);
            }
        }
    }

    function testOnlyTheMarketplaceAndItsJuryMoveStakeAndPots() public {
        addHonestJurors(2, 11 ether);
        bytes32 pot = keccak256("pot");
        address victim = pool[0];
        address[2] memory callers = [OUTSIDER, address(market)];
        vm.deal(OUTSIDER, 1 ether);
        for (uint256 i; i < 2; ++i) {
            // Seat functions belong to the jury alone: not even the marketplace may call them.
            vm.startPrank(callers[i]);
            vm.expectRevert(DispatStake.Unauthorized.selector);
            stake.lockSeat(victim, 1 ether, 0);
            vm.expectRevert(DispatStake.Unauthorized.selector);
            stake.unlockSeat(victim, 0);
            vm.expectRevert(DispatStake.Unauthorized.selector);
            stake.slashSeat(victim, 0, 0, pot);
            vm.expectRevert(DispatStake.Unauthorized.selector);
            stake.setJury(OUTSIDER);
            vm.stopPrank();
        }
        vm.startPrank(OUTSIDER);
        vm.expectRevert(DispatStake.Unauthorized.selector);
        stake.lock(victim, 1 ether);
        vm.expectRevert(DispatStake.Unauthorized.selector);
        stake.unlock(victim, 1 ether);
        vm.expectRevert(DispatStake.Unauthorized.selector);
        stake.slash(victim, 1 ether, pot);
        vm.expectRevert(DispatStake.Unauthorized.selector);
        stake.fundPot{value: 1 ether}(pot);
        vm.expectRevert(DispatStake.Unauthorized.selector);
        stake.payPot(pot, OUTSIDER, 1 ether);
        vm.expectRevert(DispatStake.Unauthorized.selector);
        stake.burnPot(pot);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.open(pot, 1 ether, 1 hours, bytes32(0), 1, 1);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.settleJurors(pot);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.attach(stake);
        vm.expectRevert(DispatEscrow.Unauthorized.selector);
        escrow.settleShares(pot, new address[](1), 2);
        vm.stopPrank();
        vm.prank(address(market));
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.attach(DispatStake(OUTSIDER));
        require(stake.jury() == address(jury) && stake.marketplace() == address(market), "wiring");
        require(jury.marketplace() == address(market) && address(jury.stake()) == address(stake), "wiring");
    }

    /// bondBefore sees a change only from the next block on, coalesces changes of one block, and finds the right
    /// checkpoint among many.
    function testBondCheckpointsAreReadAsOfTheBlockBefore() public {
        address account = honestJuror(0);
        fundStake(account, 5_000 ether);
        require(stake.bondBefore(account, 0) == 0 && stake.bondBefore(account, type(uint256).max) == 0, "no history");
        uint256 start = vm.getBlockNumber();
        for (uint256 i; i < 600; ++i) {
            vm.roll(start + 2 * i);
            vm.startPrank(account);
            stake.setJurorBond(1.5 ether);
            stake.setJurorBond(2 ether + i * 1 ether);
            vm.stopPrank();
        }
        require(stake.bondBefore(account, start) == 0, "the block of the first change does not see it");
        for (uint256 i; i < 600; i += 7) {
            uint256 at = start + 2 * i;
            require(stake.bondBefore(account, at + 1) == 2 ether + i * 1 ether, "the next block sees the last value");
            require(stake.bondBefore(account, at + 2) == 2 ether + i * 1 ether, "and it holds until the next change");
            if (i != 0) require(stake.bondBefore(account, at) == 1 ether + i * 1 ether, "not the same block");
        }
        uint256 gasBefore = gasleft();
        stake.bondBefore(account, start + 601);
        emit log_named_uint("gas: bondBefore over 600 checkpoints (warm slots)", gasBefore - gasleft());
        require(stake.totalBonded() == IDLE_RESERVE_BOND + 601 ether && stake.jurorBond(account) == 601 ether, "totals");
        require(stake.totalBondedBefore(start + 1) == IDLE_RESERVE_BOND + 2 ether, "the total is checkpointed too");
        require(stake.totalBondedBefore(start) == IDLE_RESERVE_BOND, "and read as of the block before");
    }

    /// A ticket is claimed once, only by its owner, only inside the window, and never by a party of the job or
    /// the appellant; a sponsor that is not the client may sit.
    function testTicketsAreClaimedOnceByTheirOwnerInsideTheWindowAndNeverByAParty() public {
        address[4] memory parties = [address(this), CHALLENGER, MINER_A, MINER_B];
        fundStake(address(this), 11 ether);
        stake.setJurorBond(11 ether);
        fundStake(CHALLENGER, 11 ether);
        vm.prank(CHALLENGER);
        stake.setJurorBond(11 ether);
        vm.prank(MINER_A);
        stake.setJurorBond(11 ether);
        vm.prank(MINER_B);
        stake.setJurorBond(11 ether);
        bondJuror(SPONSOR, 5.5 ether);
        fundStake(APPELLANT, 5.5 ether);
        vm.prank(APPELLANT);
        stake.setJurorBond(5.5 ether);
        addHonestJurors(6, 5.5 ether);
        bytes32 id = market.openJob{value: REWARD - 1 ether}(bondedSpec(REWARD, 2, 9, 600, 1 days, 1 hours));
        vm.deal(SPONSOR, 1 ether);
        vm.prank(SPONSOR);
        escrow.fund{value: 1 ether}(id);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        vm.prank(pool[2]);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.claimSeat(id, 0);
        drawSeed(id, SEED);
        for (uint256 i; i < 4; ++i) {
            vm.prank(parties[i]);
            vm.expectRevert(DispatJury.Unauthorized.selector);
            jury.claimSeat(id, 0);
        }
        vm.prank(SPONSOR);
        jury.claimSeat(id, 0);
        require(jury.isSeated(id, 0, SPONSOR), "a sponsor other than the client sits");
        vm.prank(pool[2]);
        vm.expectRevert(DispatJury.InvalidTicket.selector);
        jury.claimSeat(id, 1);
        vm.prank(pool[2]);
        jury.claimSeat(id, 0);
        vm.prank(pool[2]);
        vm.expectRevert(DispatJury.InvalidTicket.selector);
        jury.claimSeat(id, 0);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.seatJury(id);
        claimAll(id, 0);
        vm.warp(jury.getRound(id, 0).claimEnd);
        vm.prank(pool[6]);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.claimSeat(id, 0);
        jury.seatJury(id);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        appealAs(APPELLANT, id);
        drawSeed(id, SEED);
        vm.prank(APPELLANT);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.claimSeat(id, 0);
    }

    /// The jury is the five lowest claimed keys in order; a lower claim displaces the highest seat and releases
    /// its lock; a ticket above the highest seat cannot be claimed.
    function testLowerClaimsDisplaceTheHighestSeatAndReleaseItsLock() public {
        addHonestJurors(8, 5.5 ether);
        bytes32 id = challenged(TRUE_DIGEST);
        drawSeed(id, SEED);
        address[] memory order = byKey(id, 0);
        uint256 lock = seatLock(id);
        for (uint256 i = 7; i >= 3; --i) {
            vm.prank(order[i]);
            jury.claimSeat(id, 0);
        }
        require(stake.seatLocked(order[7]) == lock, "the five highest keys sit first");
        vm.prank(order[0]);
        jury.claimSeat(id, 0);
        vm.prank(order[2]);
        jury.claimSeat(id, 0);
        require(stake.seatLocked(order[7]) == 0 && stake.seatLocked(order[6]) == 0, "displaced seats are unlocked");
        vm.prank(order[5]);
        vm.expectRevert(DispatJury.InvalidTicket.selector);
        jury.claimSeat(id, 0);
        closeClaims(id, 0);
        address[] memory seated = seatedJurors(id, 0);
        uint256 locked;
        for (uint256 i; i < pool.length; ++i) {
            locked += stake.seatLocked(pool[i]);
        }
        require(seated.length == 5 && locked == 5 * lock, "five locks for five seats");
        require(seated[0] == order[0] && seated[1] == order[2] && seated[2] == order[3], "ascending keys");
        require(seated[3] == order[4] && seated[4] == order[5], "ascending keys");
        require(
            stake.seatLocked(order[1]) == 0 && stake.jurorBond(order[1]) == 5.5 ether,
            "a juror that stayed away pays nothing"
        );
        assertVaults();
    }

    /// A juror's tickets never exceed what it still bonds: stake that left the bond after the job was created,
    /// by choice or by a slash, cannot claim, and nothing is charged for staying away.
    /// R4-2: a bond cut after the job's creation stays lockable for it until the release time, and cannot be
    /// withdrawn meanwhile; a bond raised after the job's creation adds no ticket.
    function testTicketsAreCappedByTheBondThatIsStillThere() public {
        addHonestJurors(8, 11 ether);
        bytes32 id = challenged(TRUE_DIGEST);
        drawSeed(id, SEED);
        address runaway = pool[0];
        require(ticketsOf(id, runaway) == 2, "two tickets at creation");
        vm.startPrank(runaway);
        stake.setJurorBond(6 ether);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.requestWithdraw(5 ether);
        jury.claimSeat(id, 0);
        jury.claimSeat(id, 1);
        vm.expectRevert(DispatStake.NotReady.selector);
        stake.releaseJurorBond();
        vm.stopPrank();
        require(stake.lockableBond(runaway) == 11 ether && stake.releasingBond(runaway) == 5 ether, "still lockable");
        // A bond raised after the job was created adds no ticket either.
        fundStake(pool[1], 100 ether);
        vm.prank(pool[1]);
        stake.setJurorBond(111 ether);
        nextBlock();
        require(ticketsOf(id, pool[1]) == 2, "still two");
        vm.prank(pool[1]);
        vm.expectRevert(DispatJury.InvalidTicket.selector);
        jury.claimSeat(id, 2);
    }

    /// Where a seat's 11 fees go: all burned for upholding a paid digest the verdict rejects; three for another
    /// wrong vote or for absence, with the other eight back in the juror's bond; all back, plus a fee, otherwise.
    function testASeatLosesElevenFeesForUpholdingRejectedGarbageAndThreeOtherwise() public {
        addHonestJurors(8, 5.5 ether);
        bytes32 id = challenged(GARBAGE);
        drawSeed(id, SEED);
        claimAll(id, 0);
        closeClaims(id, 0);
        address[] memory seated = seatedJurors(id, 0);
        bytes32[] memory digests = uniform(5, TRUE_DIGEST);
        digests[0] = GARBAGE;
        digests[1] = THIRD;
        voteAndRule(id, 0, digests);
        uint256 fee = market.jurorFee(id);
        closeAndResolve(id);
        require(stake.jurorBond(seated[0]) == 0, "upheld the rejected paid digest: the whole lock");
        require(stake.jurorBond(seated[1]) == 5.5 ether - 3 * fee, "another wrong digest: three fees");
        require(stake.jurorBond(seated[2]) == 5.5 ether && stake.credits(seated[2]) == fee, "coherent: lock and fee");
        for (uint256 i; i < 5; ++i) {
            require(stake.seatLocked(seated[i]) == 0, "no lock outlives the case");
        }
        // Pot: bond 5f + miners 58.5 S + jurors 14f; out: 3 fees, challenger 2 x bond; the rest is burned.
        require(stake.totalBurned() == 58.5 ether + 14 * fee + 5 * fee - 3 * fee - 10 * fee, "burn");
        assertVaults();
    }

    /// A majority that could fetch no inputs upholds a challenged digest; if the appeal then convicts, those
    /// seats pay three fees and the appellant is repaid.
    function testNoInputsVotesAreTreatedAsUpholdingThePaidDigest() public {
        addHonestJurors(16, 5.5 ether);
        bytes32 id = challenged(GARBAGE);
        drawSeed(id, SEED);
        claimAll(id, 0);
        closeClaims(id, 0);
        address[] memory first = seatedJurors(id, 0);
        voteAndRule(id, 0, uniform(5, jury.NO_INPUTS()));
        DispatJury.Case memory c = jury.getCase(id);
        require(c.hasMajority && c.verdict == GARBAGE && c.isUpheld, "no inputs: the paid digest is upheld");
        appealAs(APPELLANT, id);
        drawSeed(id, keccak256("appeal"));
        claimAll(id, 1);
        closeClaims(id, 1);
        voteAndRule(id, 1, uniform(11, TRUE_DIGEST));
        market.resolve(id);
        require(stake.jurorBond(first[0]) == 5.5 ether - 3 * market.jurorFee(id), "a no-inputs seat pays three fees");
        require(stake.credits(APPELLANT) == 11 * market.jurorFee(id), "the appeal changed the verdict: bond back");
        require(escrow.credits(MINER_A) == 0 && stake.locked(MINER_A) == 0, "the quorum was convicted");
        assertVaults();
    }

    /// An appeal jury that cannot be seated leaves the first ruling in force, returns the appeal bond, and the
    /// case still ends by calls anyone can make.
    function testAnUnseatedAppealTerminatesWithTheFirstRuling() public {
        addHonestJurors(8, 5.5 ether);
        bytes32 id = challenged(TRUE_DIGEST);
        drawSeed(id, SEED);
        claimAll(id, 0);
        closeClaims(id, 0);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        uint256 appealBond = 11 * market.jurorFee(id);
        vm.prank(APPELLANT);
        jury.appeal{value: appealBond}(id);
        drawSeed(id, keccak256("appeal"));
        claimAll(id, 1);
        vm.warp(jury.getRound(id, 1).claimEnd);
        vm.prank(OUTSIDER);
        jury.seatJury(id);
        require(jury.getRound(id, 1).isUnseated, "three free tickets cannot fill eleven seats");
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(stake.credits(APPELLANT) == appealBond, "appeal bond back");
        require(escrow.credits(MINER_A) == 3.575 ether && stake.credits(CHALLENGER) == 0, "first ruling applied");
        uint256 locked;
        for (uint256 i; i < pool.length; ++i) {
            locked += stake.seatLocked(pool[i]);
        }
        require(locked == 0 && stake.totalPots() == 0, "nothing left behind");
        assertVaults();
    }

    /// Silent committers in a three-miner job: the sponsors are refunded at once, the disclosers stay locked while
    /// their digest can be challenged, and after the window they are paid their rank shares from the silent
    /// stake; the rest of the charge is burned, every lock is released once and value is conserved.
    function testFuzzSilentCommittersPayTheDisclosers(uint96 rewardSeed, uint8 multipleSeed, uint8 silentMask) public {
        uint256 reward = 2 ether + uint256(rewardSeed) % 40 ether;
        uint8 multiple = 5 + multipleSeed % 15;
        silentMask = 1 + silentMask % 6;
        address[3] memory miners = [MINER_A, MINER_B, MINER_C];
        for (uint256 i; i < 3; ++i) {
            fundStake(miners[i], 400 ether);
        }
        bytes32 id = market.openJob{value: reward}(bondedSpec(reward, 3, multiple, 600, 1 days, 1 hours));
        uint256 net = reward * 6500 / 10000;
        uint256[3] memory shares = [net * 4000 / 10000, net * 3500 / 10000, net * 2500 / 10000];
        uint256 owed;
        uint256 silent;
        for (uint256 i; i < 3; ++i) {
            admit(id, miners[i]);
        }
        for (uint256 i; i < 3; ++i) {
            commit(id, miners[i], TRUE_DIGEST);
        }
        for (uint256 i; i < 3; ++i) {
            if (silentMask & (1 << i) != 0) {
                ++silent;
                continue;
            }
            reveal(id, miners[i], TRUE_DIGEST);
            owed += shares[i];
        }
        vm.warp(time() + 10 minutes);
        vm.prank(OUTSIDER);
        market.timeoutAssignment(id, MINER_A);
        require(market.getJob(id).status == Market.Status.Silenced, "the job is silenced at once");
        require(clientRefund(id) == reward && escrow.credits(TREASURY) == 0, "sponsors refunded, nothing paid yet");
        uint256 fee = market.jurorFee(id);
        uint256 commission = owed * 10000 / 6500 - owed;
        uint256 charged;
        for (uint256 i; i < 3; ++i) {
            if (silentMask & (1 << i) == 0) {
                require(market.locks(id, miners[i]) == multiple * shares[i], "a discloser stays locked");
                continue;
            }
            uint256 charge = fee + (owed + commission + silent - 1) / silent;
            // R4-11: from a multiple of 5 for three miners, every silent lock covers one fee and the grossed shares.
            require(charge <= multiple * shares[i], "the lock covers the charge");
            require(stake.free(miners[i]) == 600 ether - charge && stake.locked(miners[i]) == 0, "silent charge");
            charged += charge;
        }
        require(stake.pots(id) == charged, "held in the pot");
        vm.warp(time() + 1 hours - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(id);
        vm.warp(time() + 1);
        vm.prank(CHALLENGER);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge{value: 5 * fee}(id);
        vm.prank(OUTSIDER);
        market.finalize(id);
        uint256 paid;
        for (uint256 i; i < 3; ++i) {
            require(stake.locked(miners[i]) == 0 && market.locks(id, miners[i]) == 0, "locks released");
            if (silentMask & (1 << i) == 0) {
                paid += stake.credits(miners[i]);
                require(stake.free(miners[i]) == 600 ether, "a discloser keeps its stake");
            }
        }
        require(paid == owed, "disclosers are paid what is owed");
        require(escrow.credits(TREASURY) == commission, "the treasury is paid the commission on those shares");
        require(stake.totalBurned() == charged - paid - commission && stake.totalPots() == 0, "the rest is burned");
        require(market.getJob(id).status == Market.Status.Expired, "ended");
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(id);
        assertVaults();
    }

    function testBondedSpecBounds() public {
        MarketTypes.JobSpec memory spec = bondedSpec(2 ether - 1, 2, 9, 600, 1 days, 1 hours);
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: 2 ether - 1}(spec);
        spec = bondedSpec(2 ether, 2, 9, 600, 1 days, 1 hours);
        spec.disclosureWindow = 10 minutes - 1;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: 2 ether}(spec);
        spec.disclosureWindow = 1 days + 1;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: 2 ether}(spec);
        spec.disclosureWindow = 10 minutes;
        spec.stakeMultiple = 2;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: 2 ether}(spec);
        spec.stakeMultiple = 20;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: 2 ether}(spec);
        spec.stakeMultiple = 19;
        spec.challengeWindow = 1 hours - 1;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: 2 ether}(spec);
        spec.challengeWindow = 3 days + 1;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: 2 ether}(spec);
        spec.challengeWindow = 3 days;
        spec.expiresAt = uint64(time() + 600 + 10 minutes + 60);
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: 2 ether}(spec);
        spec.expiresAt += 1;
        market.openJob{value: 2 ether}(spec);
        spec.run = keccak256("pinned");
        spec.bonded = false;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: 2 ether}(spec);
    }

    function testInputsAreAnnouncedByPartiesOfAJudgeableJobWithinTheCap() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        vm.expectRevert(Market.NotReady.selector);
        market.announceInputs(id, "too early");
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        bytes32 before = keccak256(abi.encode(market.getJob(id), address(stake).balance, address(escrow).balance));
        market.announceInputs(id, "https://client.invalid/offer");
        vm.prank(MINER_B);
        market.announceInputs(id, "https://miner.invalid/mirror");
        vm.prank(OUTSIDER);
        vm.expectRevert(Market.Unauthorized.selector);
        market.announceInputs(id, "https://attacker.invalid/false-pointer");
        vm.expectRevert(Market.InvalidJob.selector);
        market.announceInputs(id, "");
        market.announceInputs(id, string(new bytes(16384)));
        vm.expectRevert(Market.InvalidJob.selector);
        market.announceInputs(id, string(new bytes(16385)));
        require(
            before == keccak256(abi.encode(market.getJob(id), address(stake).balance, address(escrow).balance)),
            "no state"
        );
        vm.warp(time() + 1 hours);
        market.finalize(id);
        vm.expectRevert(Market.NotReady.selector);
        market.announceInputs(id, "too late");
    }

    /// Every jury window has one boundary second, without overlap, and a copied commitment cannot be revealed.
    function testJuryWindowBoundaries() public {
        addHonestJurors(8, 5.5 ether);
        bytes32 id = challenged(TRUE_DIGEST);
        drawSeed(id, SEED);
        claimAll(id, 0);
        closeClaims(id, 0);
        address[] memory seated = seatedJurors(id, 0);
        DispatJury.Round memory r = jury.getRound(id, 0);
        require(r.commitEnd == r.claimEnd + 600 + 1 hours && r.revealEnd == r.commitEnd + 1 hours, "windows");
        bytes32 commitment = jury.voteCommitment(id, 0, seated[0], TRUE_DIGEST, SALT);
        vm.prank(OUTSIDER);
        vm.expectRevert(DispatJury.InvalidVote.selector);
        jury.commitVote(id, commitment);
        for (uint256 i; i < 4; ++i) {
            // Seat 1 copies seat 0's commitment.
            bytes32 own = i == 1 ? commitment : jury.voteCommitment(id, 0, seated[i], TRUE_DIGEST, SALT);
            vm.prank(seated[i]);
            jury.commitVote(id, own);
        }
        bytes32 late = jury.voteCommitment(id, 0, seated[4], TRUE_DIGEST, SALT);
        vm.prank(seated[0]);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.revealVote(id, TRUE_DIGEST, SALT);
        vm.warp(r.commitEnd);
        vm.prank(seated[4]);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.commitVote(id, late);
        vm.prank(seated[1]);
        vm.expectRevert(DispatJury.InvalidVote.selector);
        jury.revealVote(id, TRUE_DIGEST, SALT);
        vm.prank(seated[0]);
        jury.revealVote(id, TRUE_DIGEST, SALT);
        vm.prank(seated[2]);
        jury.revealVote(id, TRUE_DIGEST, SALT);
        vm.warp(r.revealEnd - 1);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.rule(id);
        vm.warp(r.revealEnd);
        vm.prank(seated[3]);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.revealVote(id, TRUE_DIGEST, SALT);
        jury.rule(id);
        require(
            jury.getCase(id).verdict == TRUE_DIGEST && !jury.getCase(id).isUpheld,
            "two of five: upheld without a majority"
        );
        uint256 appealEnd = jury.getCase(id).appealEnd;
        uint256 appealBond = 11 * market.jurorFee(id);
        require(appealEnd == r.revealEnd + 1 days, "one day to appeal");
        vm.prank(APPELLANT);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.appeal{value: appealBond - 1}(id);
        vm.deal(seated[0], appealBond);
        vm.prank(seated[0]);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.appeal{value: appealBond}(id);
        vm.warp(appealEnd - 1);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.close(id);
        vm.warp(appealEnd);
        vm.prank(APPELLANT);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.appeal{value: appealBond}(id);
        jury.close(id);
        market.resolve(id);
        vm.expectRevert(Market.NotReady.selector);
        market.resolve(id);
        assertVaults();
    }

    /// Challenge and finalize share one boundary second without overlap; a miner of the job cannot challenge;
    /// nothing settles twice; `dispute` is refused for a bonded job.
    function testChallengeWindowBoundariesAndSingleSettlement() public {
        addHonestJurors(8, 5.5 ether);
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        uint256 bond = 5 * market.jurorFee(id);
        uint256 end = time() + 1 hours;
        vm.deal(MINER_A, bond);
        vm.prank(MINER_A);
        vm.expectRevert(Market.Unauthorized.selector);
        market.challenge{value: bond}(id);
        vm.prank(CHALLENGER);
        vm.expectRevert(Market.Unfunded.selector);
        market.challenge{value: bond - 1}(id);
        vm.warp(end - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(id);
        uint256 snapshot = vm.snapshotState();
        challenge(id);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(id);
        vm.expectRevert(Market.NotReady.selector);
        market.resolve(id);
        vm.prank(CHALLENGER);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge{value: bond}(id);
        vm.revertToStateAndDelete(snapshot);
        vm.warp(end);
        vm.prank(CHALLENGER);
        vm.expectRevert(Market.NotReady.selector);
        market.challenge{value: bond}(id);
        market.finalize(id);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(id);
        vm.expectRevert(Market.NotReady.selector);
        market.resolve(id);
        vm.expectRevert(Market.NotReady.selector);
        market.dispute(id, MINER_A, keccak256("evidence"));
        require(escrow.credits(MINER_A) == 3.575 ether && escrow.credits(MINER_B) == 2.925 ether, "paid once");
        require(escrow.credits(TREASURY) == 3.5 ether, "commission");
        require(stake.free(MINER_A) == 200 ether && stake.free(MINER_B) == 200 ether, "locks released");
    }

    /// The delay a false challenge and then an appeal buy at the suite's parameters (timeout 10 min, challenge
    /// window 1 h), to the second, and what each costs.
    function testDelayBoughtByAChallengeAndByAnAppeal() public {
        addHonestJurors(16, 5.5 ether);
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        uint256 disclosed = time();
        vm.warp(disclosed + 1 hours - 1);
        uint256 bond = challenge(id);
        drawSeed(id, SEED);
        claimAll(id, 0);
        closeClaims(id, 0);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        uint256 snapshot = vm.snapshotState();
        closeAndResolve(id);
        // window 1 h + claims 1 h + voting 70 min + reveal 1 h + appeal window 24 h
        require(time() - disclosed == 3599 + 3600 + 4200 + 3600 + 86400, "28 h 10 min after disclosure");
        require(stake.credits(CHALLENGER) == 0 && bond == 2.5 ether, "cost: the bond, 25% of the reward");
        vm.revertToStateAndDelete(snapshot);

        uint256 appealBond = 11 * market.jurorFee(id);
        vm.warp(jury.getCase(id).appealEnd - 1);
        vm.prank(APPELLANT);
        jury.appeal{value: appealBond}(id);
        drawSeed(id, keccak256("appeal"));
        claimAll(id, 1);
        closeClaims(id, 1);
        voteAndRule(id, 1, uniform(11, TRUE_DIGEST));
        market.resolve(id);
        require(time() - disclosed == 3599 + 3600 + 4200 + 3600 + 86399 + 3600 + 4200 + 3600, "31 h 20 min");
        require(appealBond == 5.5 ether && stake.credits(APPELLANT) == 0, "cost: 55% of the reward more");
        require(escrow.credits(MINER_A) == 3.575 ether, "paid in the end");
        assertVaults();
    }

    function testStakeWithdrawalIsNotReentrantAndWaitsTwentyOneDays() public {
        ReentrantStaker staker = new ReentrantStaker(stake);
        staker.join{value: 5 ether}();
        staker.unbond(5 ether);
        vm.warp(time() + 21 days - 1);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        staker.pull();
        vm.warp(time() + 1);
        staker.pull();
        require(staker.reentryBlocked() && address(staker).balance == 5 ether, "paid once");
        assertVaults();
    }

    /// A seat lock is a floor under the bond; a miner's lock is out of reach of unbonding.
    /// A seat lock and a miner lock never leave the vault: a juror may cut its bond, but the locked part stays
    /// until its seat is settled, even after the release time.
    function testLocksCannotBeUnbonded() public {
        addHonestJurors(8, 5.5 ether);
        bytes32 id = challenged(TRUE_DIGEST);
        drawSeed(id, SEED);
        claimAll(id, 0);
        address[] memory seated = seatedJurors(id, 0);
        vm.prank(seated[0]);
        stake.setJurorBond(0);
        vm.prank(seated[0]);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.requestWithdraw(1);
        vm.warp(time() + stake.JUROR_RELEASE_SECONDS());
        vm.prank(seated[0]);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.releaseJurorBond();
        require(stake.lockableBond(seated[0]) == stake.seatLocked(seated[0]), "the seat keeps its lock");
        dropIdleReserve();
        // The first job still reserves sixteen seat locks: the second needs sixteen more (R5-1(a)).
        addHonestJurors(32, 5.5 ether);
        bytes32 other = openBonded(REWARD, 2, 9);
        admit(other, MINER_C);
        commit(other, MINER_C, TRUE_DIGEST);
        uint256 lock = market.locks(other, MINER_C);
        vm.prank(MINER_C);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.requestWithdraw(200 ether - lock + 1);
        vm.prank(MINER_C);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.setJurorBond(200 ether - lock + 1);
    }

    /// Gas at the bounds of a case: the last of eleven claims with a displacement, and a resolve of sixteen seats.
    function testGasOfAFullAppeal() public {
        addHonestJurors(20, 11 ether);
        bytes32 id = challenged(TRUE_DIGEST);
        drawSeed(id, SEED);
        claimAll(id, 0);
        closeClaims(id, 0);
        voteAndRule(id, 0, uniform(5, GARBAGE));
        appealAs(APPELLANT, id);
        drawSeed(id, keccak256("appeal"));
        address[] memory order = byKey(id, 1);
        // First-round jurors may not sit on the appeal (R4-4): use the twelve lowest keys of the others.
        address[] memory eligible = new address[](order.length);
        uint256 count;
        for (uint256 i; i < order.length; ++i) {
            if (!jury.isSeated(id, 0, order[i])) eligible[count++] = order[i];
        }
        require(count >= 12, "enough jurors outside the first round");
        for (uint256 i = 11; i >= 1; --i) {
            vm.prank(eligible[i]);
            jury.claimSeat(id, 0);
        }
        vm.prank(eligible[0]);
        uint256 gasBefore = gasleft();
        jury.claimSeat(id, 0);
        emit log_named_uint("gas: claim that displaces and shifts eleven seats", gasBefore - gasleft());
        claimAll(id, 1);
        closeClaims(id, 1);
        voteAndRule(id, 1, uniform(11, TRUE_DIGEST));
        gasBefore = gasleft();
        market.resolve(id);
        emit log_named_uint("gas: resolve with sixteen seats", gasBefore - gasleft());
        assertVaults();
    }
}
