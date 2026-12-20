// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {BondedBase} from "./BondedBase.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";

/// Behaviours the mutation pass of round 5 found unasserted: lapsed appeals, ticket and seat-lock caps, partly
/// claimed appeals, absolute appeal windows, the creation gate's block, neutral escalations, sponsors and
/// unseated challenges, the silenced job's deadlines, and one wallet holding the whole pool.
contract BondedGapsTest is BondedBase {
    uint256 private constant REWARD = 10 ether;
    uint256 private constant FEE = 0.5 ether;
    uint256 private constant LOCK = 5.5 ether;
    bytes32 private constant SEED = keccak256("an honest seed");
    address private constant SPONSOR = address(0x5905);
    address private constant WHALE = address(0x3A1E);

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

    function appealBy(bytes32 id, address appellant) private returns (uint256 bond) {
        bond = jury.APPEAL_SIZE() * market.jurorFee(id);
        vm.deal(appellant, appellant.balance + bond);
        vm.prank(appellant);
        jury.appeal{value: bond}(id);
    }

    function lapse(bytes32 id, uint8 round) private {
        vm.warp(jury.getRound(id, round).seedDeadline);
        jury.draw(id);
        require(jury.getRound(id, round).isLapsed, "lapsed");
    }

    function onlyBond(address account, uint256 bond) private {
        dropIdleReserve();
        for (uint256 i; i < pool.length; ++i) {
            vm.prank(pool[i]);
            stake.setJurorBond(0);
        }
        delete pool;
        bondJuror(account, bond);
        nextBlock();
    }

    /// J08: an appeal of a ruling that upheld without a majority of upholding seats lapses; the first ruling stands
    /// with its own payout to the challenger, the bond less the fees the jurors earned (here one fee).
    function testALapsedAppealKeepsTheChallengersRefundOfAnUnconvincedRuling() public {
        bytes32 id = quorum(TRUE_DIGEST);
        uint256 bond = challenge(id);
        seat(id, 0, SEED);
        voteAndRule(id, 0, votes5(TRUE_DIGEST, TRUE_DIGEST, GARBAGE, GARBAGE, bytes32(0)));
        require(!jury.getCase(id).firstIsUpheld, "upheld without a majority of upholding seats");
        appealBy(id, CHALLENGER);
        lapse(id, 1);
        uint256 before = stake.credits(CHALLENGER);
        market.resolve(id);
        require(stake.credits(CHALLENGER) - before == bond - 4 * FEE, "bond less the four seats' fees");
        require(market.getJob(id).status == Market.Status.Accepted, "the quorum is paid");
        assertVaults();
    }

    /// J46: a lapsed appeal of a conviction settles the first round by its own majority: the seats that upheld the
    /// convicted digest lose their whole lock.
    function testALapsedAppealSettlesTheFirstRoundByItsMajority() public {
        bytes32 id = quorum(GARBAGE);
        challenge(id);
        address[] memory seated = seat(id, 0, SEED);
        voteAndRule(id, 0, votes5(TRUE_DIGEST, TRUE_DIGEST, TRUE_DIGEST, GARBAGE, GARBAGE));
        appealBy(id, APPELLANT);
        lapse(id, 1);
        market.resolve(id);
        require(stake.jurorBond(seated[3]) == 10 ether - LOCK, "eleven fees for the convicted digest");
        require(stake.jurorBond(seated[0]) == 10 ether && stake.credits(seated[0]) == FEE, "the majority is paid");
        require(stake.credits(APPELLANT) == 0, "the lapsed appeal is not repaid");
        assertVaults();
    }

    /// J17: tickets are capped by the bond that is still lockable. A juror slashed in one case after another job
    /// was created holds fewer tickets on that job than its bond at creation bought.
    function testASlashAfterCreationRemovesTicketsTheBondNoLongerBacks() public {
        address juror = address(0x7AB1);
        bondJuror(juror, 3 * LOCK);
        nextBlock();
        bytes32 first = quorum(GARBAGE);
        bytes32 later = market.openJob{value: REWARD}(bondedSpec(REWARD, 2, 9, 600, 7 days, 1 hours));
        challenge(first);
        drawSeed(first, SEED);
        for (uint256 t; t < 3; ++t) {
            vm.prank(juror);
            jury.claimSeat(first, t);
        }
        vm.prank(pool[0]);
        jury.claimSeat(first, 0);
        vm.prank(pool[1]);
        jury.claimSeat(first, 0);
        closeClaims(first, 0);
        address[] memory seated = seatedJurors(first, 0);
        bytes32[] memory digests = uniform(5, TRUE_DIGEST);
        for (uint256 i; i < 5; ++i) {
            if (seated[i] == juror) digests[i] = bytes32(0);
        }
        voteAndRule(first, 0, digests);
        closeAndResolve(first);
        require(stake.lockableBond(juror) == 3 * LOCK - 9 * FEE, "three absent seats cost nine fees");
        pair(later, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(later, TRUE_DIGEST);
        challenge(later);
        drawSeed(later, SEED);
        require(stake.bondBefore(juror, market.createdBlock(later)) == 3 * LOCK, "three tickets at creation");
        vm.prank(juror);
        vm.expectRevert(DispatJury.InvalidTicket.selector);
        jury.claimSeat(later, 2);
        vm.prank(juror);
        jury.claimSeat(later, 1);
    }

    /// J24: an appeal needs all eleven seats; seven claims leave it unseated and the first ruling final.
    function testAnAppealWithFewerClaimsThanElevenSeatsIsUnseated() public {
        bytes32 id = quorum(GARBAGE);
        challenge(id);
        seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        uint256 bond = appealBy(id, APPELLANT);
        drawSeed(id, keccak256("appeal seed"));
        uint256 claims;
        for (uint256 i; i < pool.length && claims < 7; ++i) {
            if (jury.isSeated(id, 0, pool[i])) continue;
            vm.prank(pool[i]);
            jury.claimSeat(id, 0);
            ++claims;
        }
        closeClaims(id, 1);
        require(jury.getRound(id, 1).isUnseated, "seven of eleven seats leave the appeal unseated");
        require(jury.getCase(id).phase == DispatJury.Phase.Final, "the first ruling is final");
        for (uint256 i; i < pool.length; ++i) {
            require(stake.seatLocked(pool[i]) == 0 || jury.isSeated(id, 0, pool[i]), "claims released");
        }
        market.resolve(id);
        require(stake.credits(APPELLANT) == bond, "the appeal bond is repaid");
        assertVaults();
    }

    /// J37: the appeal window runs from the end of the first round's reveals, however late the ruling.
    function testALateRulingDoesNotStretchTheAppealWindow() public {
        bytes32 id = quorum(GARBAGE);
        challenge(id);
        address[] memory seated = seat(id, 0, SEED);
        DispatJury.Round memory r = jury.getRound(id, 0);
        for (uint256 i; i < seated.length; ++i) {
            bytes32 commitment = jury.voteCommitment(id, 0, seated[i], TRUE_DIGEST, SALT);
            vm.prank(seated[i]);
            jury.commitVote(id, commitment);
        }
        vm.warp(r.commitEnd);
        for (uint256 i; i < seated.length; ++i) {
            vm.prank(seated[i]);
            jury.revealVote(id, TRUE_DIGEST, SALT);
        }
        vm.warp(r.revealEnd + 20 hours);
        jury.rule(id);
        require(jury.getCase(id).appealEnd == r.revealEnd + jury.APPEAL_SECONDS(), "anchored at the reveals' end");
        vm.warp(r.revealEnd + jury.APPEAL_SECONDS());
        uint256 bond = jury.APPEAL_SIZE() * FEE;
        vm.prank(APPELLANT);
        vm.expectRevert(DispatJury.NotReady.selector);
        jury.appeal{value: bond}(id);
        jury.close(id);
    }

    /// J56: bond placed in the creation block does not count towards the creation gate.
    function testBondPlacedInTheCreationBlockDoesNotAdmitTheJob() public {
        onlyBond(address(0x9001), 15 * LOCK);
        fundStake(address(0x9002), LOCK);
        vm.prank(address(0x9002));
        stake.setJurorBond(LOCK);
        vm.expectRevert(DispatJury.ShallowPool.selector);
        openBonded(REWARD, 2, 9);
        nextBlock();
        openBonded(REWARD, 2, 9);
    }

    /// J57: a client that cuts its own bond in the creation block still has it subtracted as it stood before.
    function testAClientCuttingItsBondInTheCreationBlockIsStillExcluded() public {
        onlyBond(address(0x9001), 15 * LOCK);
        fundStake(address(this), LOCK);
        stake.setJurorBond(LOCK);
        nextBlock();
        stake.setJurorBond(0);
        vm.expectRevert(DispatJury.ShallowPool.selector);
        openBonded(REWARD, 2, 9);
    }

    /// S16: a seat lock in one case takes that bond from every other case: a one-seat juror cannot sit twice.
    function testASeatLockedInOneCaseCannotBeLockedInAnother() public {
        address juror = address(0x7AB2);
        bondJuror(juror, LOCK);
        nextBlock();
        bytes32 first = quorum(GARBAGE);
        bytes32 second = quorum(GARBAGE);
        challenge(first);
        challenge(second);
        drawSeed(first, SEED);
        drawSeed(second, keccak256("second"));
        vm.prank(juror);
        jury.claimSeat(first, 0);
        require(stake.seatLocked(juror) == LOCK, "locked once");
        vm.prank(juror);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        jury.claimSeat(second, 0);
    }

    /// J34, J61, L13, L14, R5-1(b): a seated escalation with no majority is neutral: the client is refunded, each
    /// disclosing miner pays its part of one fee per SEATED seat, the seats that revealed a digest are paid and the
    /// rest is burned; a NO_INPUTS seat gets its lock back and no fee.
    function testANeutralEscalationChargesTheDisclosersEverySeatedSeatsFee() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, GARBAGE);
        market.escalate(id);
        address[] memory seated = seat(id, 0, SEED);
        voteAndRule(id, 0, votes5(TRUE_DIGEST, TRUE_DIGEST, GARBAGE, GARBAGE, jury.NO_INPUTS()));
        closeAndResolve(id);
        require(jury.revealedSeats(id, 0) == 4 && jury.seatedCount(id, 0) == 5, "four of five seats revealed");
        require(stake.free(MINER_A) == 200 ether - 5 * FEE / 2, "half of five fees");
        require(stake.free(MINER_B) == 200 ether - 5 * FEE / 2, "half of five fees");
        require(stake.totalBurned() == FEE, "the NO_INPUTS seat's fee is burned");
        require(stake.credits(seated[0]) == FEE && stake.credits(seated[2]) == FEE, "digest seats paid");
        require(stake.credits(seated[4]) == 0 && stake.jurorBond(seated[4]) == 10 ether, "NO_INPUTS: lock only");
        require(market.getJob(id).status == Market.Status.Cancelled && clientRefund(id) == REWARD, "neutral");
        assertVaults();
    }

    /// L02: a sponsor that is not the client gets its bond back but no bounty for a conviction.
    function testASponsorThatIsNotTheClientGetsNoBounty() public {
        bytes32 id = market.openJob{value: REWARD / 2}(bondedSpec(REWARD, 2, 9, 600, 1 days, 1 hours));
        vm.deal(SPONSOR, 100 ether);
        vm.prank(SPONSOR);
        escrow.fund{value: REWARD / 2}(id);
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        uint256 bond = 5 * FEE;
        vm.prank(SPONSOR);
        market.challenge{value: bond}(id);
        seat(id, 0, SEED);
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(id);
        require(stake.credits(SPONSOR) == bond, "the bond back, no bounty");
        assertVaults();
    }

    /// L03: a challenge whose jury nobody claims returns the challenger's bond; the paid digest stands.
    function testAnUnseatedChallengeReturnsTheBond() public {
        bytes32 id = quorum(TRUE_DIGEST);
        uint256 bond = challenge(id);
        drawSeed(id, SEED);
        closeClaims(id, 0);
        require(jury.getRound(id, 0).isUnseated, "unseated");
        resolveUnseated(id);
        require(stake.credits(CHALLENGER) == bond, "the bond back");
        require(market.getJob(id).status == Market.Status.Accepted, "the paid digest stands");
        assertVaults();
    }

    /// L18, L21: a disclosure made in the forced window gives the silent committer no time past the forced
    /// deadline, and a silenced job ended long after expiry counts its challenge window from the forced deadline.
    function testSilenceInTheForcedWindowIsBoundedByTheExpiry() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, TRUE_DIGEST);
        uint64 expiresAt = market.getJob(id).spec.expiresAt;
        vm.warp(expiresAt - 5 minutes);
        reveal(id, MINER_A, TRUE_DIGEST);
        vm.warp(expiresAt - 1 minutes);
        market.timeoutAssignment(id, MINER_B);
        require(market.getJob(id).status == Market.Status.Silenced, "silenced at the forced deadline");

        bytes32 late = openBonded(REWARD, 2, 9);
        admit(late, MINER_A);
        admit(late, MINER_B);
        commit(late, MINER_A, TRUE_DIGEST);
        commit(late, MINER_B, TRUE_DIGEST);
        uint64 lateExpiry = market.getJob(late).spec.expiresAt;
        vm.warp(lateExpiry - 5 minutes);
        reveal(late, MINER_A, TRUE_DIGEST);
        vm.warp(lateExpiry + 2 days);
        market.expire(late);
        require(market.getJob(late).status == Market.Status.Silenced, "silenced by expire");
        require(market.disclosedAt(late) == lateExpiry - 1 minutes, "no later than the forced deadline");
    }

    /// L20: disclosers that disagree are not silenced by a third committer's silence; the job goes to the jury.
    function testDisagreeingDisclosersAreEscalatedNotSilenced() public {
        bytes32 id = market.openJob{value: REWARD}(bondedSpec(REWARD, 3, 9, 600, 1 days, 1 hours));
        admit(id, MINER_A);
        admit(id, MINER_B);
        admit(id, MINER_C);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, GARBAGE);
        commit(id, MINER_C, TRUE_DIGEST);
        reveal(id, MINER_A, TRUE_DIGEST);
        reveal(id, MINER_B, GARBAGE);
        vm.warp(time() + 10 minutes);
        market.timeoutAssignment(id, MINER_C);
        require(market.getJob(id).status == Market.Status.Open && !market.silenced(id), "not silenced");
        market.escalate(id);
        require(market.getJob(id).status == Market.Status.Disputed, "the jury decides");
    }

    /// L25: when no committer disclosed, nothing is silenced: each silent committer pays one fee, burned.
    function testCommittersThatAllStaySilentPayOneFeeAndSilenceNothing() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, TRUE_DIGEST);
        market.seal(id);
        vm.warp(time() + 10 minutes);
        market.timeoutAssignment(id, MINER_A);
        require(market.getJob(id).status == Market.Status.Open && !market.silenced(id), "nothing to hold");
        require(stake.free(MINER_A) == 200 ether - FEE && stake.locked(MINER_A) == 0, "one fee");
        require(stake.totalBurned() == FEE, "burned");
    }

    /// K04, K19: the bonded disclosure window is at most a day; disagreeing reveals at expiry open a case.
    function testDisclosureWindowBoundAndExpiryEscalatesADisagreement() public {
        MarketTypes.JobSpec memory spec = bondedSpec(REWARD, 2, 9, 600, 7 days, 1 hours);
        spec.disclosureWindow = 1 days + 1;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(spec);
        spec.disclosureWindow = 1 days;
        market.openJob{value: REWARD}(spec);
        bytes32 id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, GARBAGE);
        vm.warp(market.getJob(id).spec.expiresAt);
        market.expire(id);
        require(market.getJob(id).status == Market.Status.Disputed, "expiry escalates");
        require(jury.getCase(id).phase == DispatJury.Phase.Seeding, "a case is open");
    }

    /// E01: only the stake vault pays the escrow directly (the commission of a silenced job).
    function testOnlyTheStakeVaultPaysTheEscrowDirectly() public {
        vm.deal(OUTSIDER, 1 ether);
        vm.prank(OUTSIDER);
        (bool success,) = address(escrow).call{value: 1 ether}("");
        require(!success && escrow.credits(TREASURY) == 0, "refused");
    }

    /// Design note gap (b), L2 after R5 (e4 M1): the gate counts bond by seat lock, not by wallet. One wallet holding
    /// sixteen seats passes it, takes every first-round seat and convicts an honest quorum. Only the tickets that sat
    /// are barred from the appeal: the wallet's other eleven seat the appeal alone and confirm the ruling. The
    /// appeal bond is lost; the honest miners lose their locks, the client is refunded, the challenger earns the
    /// bounty and the wallet sixteen fees.
    function testOneWalletHoldingTheWholePoolDecidesBothRounds() public {
        onlyBond(WHALE, 16 * LOCK);
        bytes32 id = quorum(TRUE_DIGEST);
        uint256 bond = challenge(id);
        drawSeed(id, SEED);
        for (uint256 t; t < 5; ++t) {
            vm.prank(WHALE);
            jury.claimSeat(id, t);
        }
        closeClaims(id, 0);
        voteAndRule(id, 0, uniform(5, GARBAGE));
        appealBy(id, MINER_A);
        drawSeed(id, keccak256("appeal seed"));
        vm.prank(WHALE);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        jury.claimSeat(id, 0);
        for (uint256 t = 5; t < 16; ++t) {
            vm.prank(WHALE);
            jury.claimSeat(id, t);
        }
        closeClaims(id, 1);
        require(jury.getSeats(id, 1).length == 11, "the wallet's other tickets seat the appeal");
        voteAndRule(id, 1, uniform(11, GARBAGE));
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "the honest quorum is convicted");
        require(clientRefund(id) == REWARD, "the client keeps the artifacts and its money");
        require(stake.free(MINER_A) == 200 ether - 9 * 3.575 ether, "the first miner's lock");
        require(stake.free(MINER_B) == 200 ether - 9 * 2.925 ether, "the second miner's lock");
        require(stake.credits(MINER_A) == 0, "the appeal bond is lost");
        require(stake.credits(CHALLENGER) == 2 * bond && stake.credits(WHALE) == 16 * FEE, "bounty and fees");
        assertVaults();
    }
}
