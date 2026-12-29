// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatCommission} from "../src/DispatCommission.sol";

interface BondedVm {
    function prank(address sender) external;
    function warp(uint256 time) external;
    function roll(uint256 height) external;
    function deal(address account, uint256 balance) external;
    function setBlockhash(uint256 height, bytes32 hash) external;
    function expectRevert(bytes4 selector) external;
}

/// The bonded open market: stake locked at commit, payment after a challenge window, challenges decided by a
/// jury drawn by stake with one appeal, and every exit open to anyone.
contract BondedTest {
    BondedVm private constant vm = BondedVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    address private constant FIRST = address(0x101);
    address private constant SECOND = address(0x102);
    address private constant CHALLENGER = address(0xC4A1);
    address private constant TREASURY = address(0xb0b);
    address private constant OUTSIDER = address(0x0517);
    uint256 private constant JUROR_COUNT = 24;
    uint256 private constant REWARD = 10 ether;
    bytes32 private constant TRUE_DIGEST = keccak256("true artifacts");
    bytes32 private constant GARBAGE = keccak256("garbage");
    bytes32 private constant SALT = keccak256("salt");
    Market private market;
    DispatEscrow private escrow;
    DispatStake private stake;
    DispatJury private jury;
    MarketTypes.JobSpec private spec;
    uint256 private deposited;

    function setUp() public {
        vm.warp(1_800_000_000);
        vm.roll(100);
        market = new Market(TREASURY, new DispatJury(), DispatCommission.Kind.PercentOfTotal, 3500);
        escrow = market.escrow();
        stake = market.stake();
        jury = market.jury();
        spec = MarketTypes.JobSpec(
            keccak256("run"),
            keccak256("build"),
            0,
            1,
            keccak256("recipe"),
            keccak256("policy"),
            600,
            uint64(block.timestamp + 1 days),
            0,
            2,
            2,
            REWARD,
            true,
            9,
            1 hours,
            10 minutes
        );
        for (uint256 i; i < JUROR_COUNT; ++i) {
            fundStake(juror(i), 10 ether);
            vm.prank(juror(i));
            stake.setJurorBond(10 ether);
        }
        fundStake(FIRST, 100 ether);
        fundStake(SECOND, 100 ether);
        vm.deal(address(this), 1000 ether);
        vm.deal(CHALLENGER, 100 ether);
        // A case counts only bonds that stood before the block it opened in.
        vm.roll(101);
    }

    receive() external payable {}

    function juror(uint256 i) private pure returns (address) {
        return address(uint160(0x7000 + i));
    }

    function fundStake(address account, uint256 amount) private {
        vm.deal(account, amount);
        vm.prank(account);
        stake.deposit{value: amount}();
        deposited += amount;
    }

    function commitAndReveal(bytes32 id, bytes32 firstDigest, bytes32 secondDigest) private {
        address[2] memory miners = [FIRST, SECOND];
        bytes32[2] memory digests = [firstDigest, secondDigest];
        for (uint256 i; i < 2; ++i) {
            vm.prank(miners[i]);
            market.claim(id);
            market.confirm(id, miners[i]);
        }
        for (uint256 i; i < 2; ++i) {
            bytes32 commitment = market.computeCommitment(id, miners[i], digests[i], SALT);
            vm.prank(miners[i]);
            market.commitResult(id, commitment);
        }
        for (uint256 i; i < 2; ++i) {
            vm.prank(miners[i]);
            market.reveal(id, digests[i], SALT);
        }
    }

    /// Seats the jury of the current round from every juror's winning tickets and has seat i vote `digests[i]`
    /// (zero: absent). A wallet holding several seats votes once, with its first seat's digest.
    function vote(bytes32 id, uint8 round, bytes32[] memory digests) private returns (address[] memory seated) {
        seated = seat(id, round, JUROR_COUNT);
        DispatJury.Round memory r = jury.getRound(id, round);
        for (uint256 i; i < seated.length; ++i) {
            if (digests[i] == bytes32(0) || isRepeat(seated, i)) continue;
            bytes32 commitment = jury.voteCommitment(id, round, seated[i], digests[i], SALT);
            vm.prank(seated[i]);
            jury.commitVote(id, commitment);
        }
        vm.warp(r.commitEnd);
        for (uint256 i; i < seated.length; ++i) {
            if (digests[i] == bytes32(0) || isRepeat(seated, i)) continue;
            vm.prank(seated[i]);
            jury.revealVote(id, digests[i], SALT);
        }
        vm.warp(r.revealEnd);
        vm.prank(OUTSIDER);
        jury.rule(id);
    }

    function isRepeat(address[] memory seated, uint256 i) private pure returns (bool) {
        for (uint256 j; j < i; ++j) {
            if (seated[j] == seated[i]) return true;
        }
        return false;
    }

    /// Records the seed, claims every winning ticket of the first `count` jurors and seats the jury.
    function seat(bytes32 id, uint8 round, uint256 count) private returns (address[] memory seated) {
        DispatJury.Round memory r = jury.getRound(id, round);
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, keccak256(abi.encode("seed", id, round)));
        vm.prank(OUTSIDER);
        jury.draw(id);
        claimWinning(id, round, count);
        vm.warp(jury.getRound(id, round).claimEnd);
        vm.prank(OUTSIDER);
        jury.seatJury(id);
        DispatJury.Seat[] memory seats = jury.getSeats(id, round);
        seated = new address[](seats.length);
        for (uint256 i; i < seats.length; ++i) {
            seated[i] = seats[i].juror;
        }
    }

    /// A juror's tickets: its bond before the job was created, never more than it still bonds, per seat lock.
    function ticketsOf(bytes32 id, address account, uint256 lock) private view returns (uint256) {
        uint256 frozen = stake.bondBefore(account, market.createdBlock(id));
        uint256 current = stake.jurorBond(account);
        return (current < frozen ? current : frozen) / lock;
    }

    function claimWinning(bytes32 id, uint8, uint256 count) private {
        uint256 lock = jury.JUROR_LOCK_MULTIPLE() * market.jurorFee(id);
        for (uint256 i; i < count; ++i) {
            address account = juror(i);
            uint256 tickets = ticketsOf(id, account, lock);
            for (uint256 t; t < tickets; ++t) {
                vm.prank(account);
                try jury.claimSeat(id, t) {} catch {}
            }
        }
    }

    function votes(uint256 size, uint256 agreeing, bytes32 majorityDigest, bytes32 otherDigest)
        private
        pure
        returns (bytes32[] memory digests)
    {
        digests = new bytes32[](size);
        for (uint256 i; i < size; ++i) {
            digests[i] = i < agreeing ? majorityDigest : otherDigest;
        }
    }

    function closeAndResolve(bytes32 id) private {
        vm.warp(jury.getCase(id).appealEnd);
        vm.prank(OUTSIDER);
        jury.close(id);
        vm.prank(OUTSIDER);
        market.resolve(id);
    }

    function challenge(bytes32 id) private {
        uint256 bond = jury.JURY_SIZE() * market.jurorFee(id);
        vm.prank(CHALLENGER);
        market.challenge{value: bond}(id);
    }

    function assertConserved() private view {
        require(address(stake).balance == stake.totalStaked() + stake.totalCredits() + stake.totalPots(), "stake vault");
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "escrow vault");
    }

    function testBondedSpecRequiresTwoIndependentRunsAndBoundedParameters() public {
        MarketTypes.JobSpec memory bad = spec;
        bad.matches = 1;
        bad.maximumMiners = 1;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(bad);
        bad = spec;
        bad.maximumMiners = 3;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(bad);
        bad = spec;
        bad.stakeMultiple = 20;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(bad);
        bad = spec;
        bad.challengeWindow = 4 days;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(bad);
        bad = spec;
        bad.bonded = false;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(bad);
    }

    function testCommitLocksTheRankShareAndAnUnchallengedQuorumIsPaidAfterTheWindow() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        require(market.locks(id, FIRST) == 9 * 3.575 ether && market.locks(id, SECOND) == 9 * 2.925 ether);
        vm.prank(OUTSIDER);
        market.accept(id, TRUE_DIGEST);
        require(market.getJob(id).status == Market.Status.Challengeable, "held for the window");
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(id);
        vm.warp(block.timestamp + spec.challengeWindow);
        vm.prank(OUTSIDER);
        market.finalize(id);
        require(escrow.credits(FIRST) == 3.575 ether && escrow.credits(SECOND) == 2.925 ether, "paid by rank");
        require(stake.locked(FIRST) == 0 && stake.free(FIRST) == 100 ether, "lock released");
        vm.expectRevert(Market.NotReady.selector);
        market.dispute(id, FIRST, GARBAGE);
        assertConserved();
    }

    function testInputsAreAnnouncedOnlyByTheJobsPartiesOnceItCanBeJudged() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        vm.expectRevert(Market.NotReady.selector);
        market.announceInputs(id, "dispat-offer:e30");
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        market.announceInputs(id, "dispat-offer:e30");
        vm.prank(FIRST);
        market.announceInputs(id, "dispat-offer:e30");
        vm.expectRevert(Market.Unauthorized.selector);
        vm.prank(OUTSIDER);
        market.announceInputs(id, "dispat-offer:e30");
        vm.expectRevert(Market.InvalidJob.selector);
        market.announceInputs(id, "");
        vm.expectRevert(Market.InvalidJob.selector);
        market.announceInputs(id, string(new bytes(16385)));
    }

    /// m8: a wallet without the stake for the last rank's lock cannot take a bonded slot; one that holds that much
    /// but not the first rank's lock cannot commit first.
    function testCommitWithoutFreeStakeIsRefused() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        address stakeless = address(0x9998);
        vm.expectRevert(Market.Ineligible.selector);
        vm.prank(stakeless);
        market.claim(id);
        address poor = address(0x9999);
        fundStake(poor, market.stakeFor(id, 1));
        vm.prank(poor);
        market.claim(id);
        market.confirm(id, poor);
        bytes32 commitment = market.computeCommitment(id, poor, TRUE_DIGEST, SALT);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vm.prank(poor);
        market.commitResult(id, commitment);
    }

    function testAChallengeConvictsAColludingGarbageQuorum() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        address[] memory seated = vote(id, 0, votes(5, 5, TRUE_DIGEST, TRUE_DIGEST));
        closeAndResolve(id);
        uint256 fee = market.jurorFee(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "garbage is not paid");
        require(escrow.credits(FIRST) == 0 && escrow.credits(SECOND) == 0 && escrow.credits(TREASURY) == 0);
        escrow.refund(id);
        require(escrow.credits(address(this)) == REWARD, "the client is refunded");
        require(stake.locked(FIRST) == 0 && stake.free(FIRST) == 100 ether - 9 * 3.575 ether, "quorum slashed");
        require(stake.credits(CHALLENGER) == 2 * 5 * fee, "bond back and a bounty of one bond");
        for (uint256 i; i < seated.length; ++i) {
            require(stake.credits(seated[i]) == fee && stake.seatLocked(seated[i]) == 0, "coherent jurors paid");
        }
        require(stake.totalBurned() == 9 * 6.5 ether - 5 * fee - 2 * 5 * fee + 5 * fee, "the rest is burned");
        require(stake.pots(id) == 0);
        assertConserved();
    }

    function testAFalseChallengeLosesItsBondAndTheQuorumIsPaid() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        vote(id, 0, votes(5, 4, TRUE_DIGEST, GARBAGE));
        closeAndResolve(id);
        require(escrow.credits(FIRST) == 3.575 ether && escrow.credits(SECOND) == 2.925 ether, "quorum paid");
        require(stake.credits(CHALLENGER) == 0, "the false challenger loses its bond");
        require(stake.free(FIRST) == 100 ether && stake.free(SECOND) == 100 ether, "no slash");
        require(
            stake.totalBurned() == (1 + jury.ABSENCE_MULTIPLE()) * market.jurorFee(id),
            "the bond's rest and three fees of the juror against the verdict burned"
        );
        assertConserved();
    }

    /// R3-2: a challenge convicts only on a majority for another digest. A split upholds the paid digest; with no
    /// majority upholding it either, the challenger gets back what the jurors' fees leave of its bond.
    function testASplitChallengeUpholdsThePaidDigest() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        bytes32[] memory split = new bytes32[](5);
        split[0] = TRUE_DIGEST;
        split[1] = TRUE_DIGEST;
        split[2] = GARBAGE;
        split[3] = GARBAGE;
        address[] memory seated = vote(id, 0, split);
        closeAndResolve(id);
        uint256 fee = market.jurorFee(id);
        require(market.getJob(id).status == Market.Status.Accepted, "the paid digest is upheld");
        require(escrow.credits(FIRST) == 3.575 ether && escrow.credits(SECOND) == 2.925 ether, "the quorum is paid");
        // R4-3: no digest has a strict majority, so every seat that voted a digest is paid and only absence pays.
        require(stake.credits(seated[0]) == fee && stake.credits(seated[2]) == fee, "every voting seat paid");
        require(stake.jurorBond(seated[2]) == 10 ether, "a vote for another digest costs nothing without a majority");
        require(stake.jurorBond(seated[4]) == 10 ether - jury.ABSENCE_MULTIPLE() * fee, "absent: three fees");
        require(stake.credits(CHALLENGER) == fee, "the bond less the four fees paid comes back");
        assertConserved();
    }

    /// Trace e3 R2-P3: upholding votes split between the paid digest and NO_INPUTS used to end neutral and refund
    /// the client. They now uphold the paid digest together, and the challenger loses its bond to that majority.
    function testUpholdingVotesCountTogether() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        bytes32[] memory split = new bytes32[](5);
        split[0] = TRUE_DIGEST;
        split[1] = TRUE_DIGEST;
        split[2] = jury.NO_INPUTS();
        split[3] = jury.NO_INPUTS();
        address[] memory seated = vote(id, 0, split);
        closeAndResolve(id);
        uint256 fee = market.jurorFee(id);
        require(market.getJob(id).status == Market.Status.Accepted, "upheld");
        require(escrow.credits(FIRST) == 3.575 ether, "the quorum is paid");
        // R4-9: a NO_INPUTS seat gets its lock back and no fee.
        require(stake.credits(seated[0]) == fee, "a seat that voted the paid digest is paid");
        require(stake.credits(seated[2]) == 0 && stake.jurorBond(seated[2]) == 10 ether, "NO_INPUTS: lock, no fee");
        require(stake.seatLocked(seated[2]) == 0, "NO_INPUTS: the lock is released");
        require(stake.credits(CHALLENGER) == 0, "a majority upheld: the bond is lost");
        assertConserved();
    }

    function testAnAppealOverturnsACartelAndSlashesItsJurors() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        address[] memory cartel = vote(id, 0, votes(5, 3, GARBAGE, TRUE_DIGEST));
        uint256 fee = market.jurorFee(id);
        vm.deal(FIRST, 11 * fee);
        vm.prank(FIRST);
        jury.appeal{value: 11 * fee}(id);
        vote(id, 1, votes(11, 11, TRUE_DIGEST, TRUE_DIGEST));
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(escrow.credits(FIRST) == 3.575 ether && escrow.credits(SECOND) == 2.925 ether, "appeal pays the quorum");
        require(stake.credits(FIRST) == 11 * fee, "the right appellant gets its bond back");
        for (uint256 i; i < 3; ++i) {
            require(
                stake.jurorBond(cartel[i]) == 10 ether - jury.ABSENCE_MULTIPLE() * fee,
                "a vote against an upheld paid digest costs three fees"
            );
        }
        assertConserved();
    }

    function testEscalationPaysTheSideTheJuryConfirmsAndSlashesTheOther() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, GARBAGE);
        vm.expectRevert(Market.NotReady.selector);
        market.accept(id, TRUE_DIGEST);
        vm.prank(OUTSIDER);
        market.escalate(id);
        vote(id, 0, votes(5, 5, TRUE_DIGEST, TRUE_DIGEST));
        closeAndResolve(id);
        require(escrow.credits(FIRST) == 3.575 ether, "the confirmed miner gets its rank share");
        require(escrow.credits(TREASURY) == 1.925 ether, "commission only on the paid share: 35% of 5.5 S");
        escrow.refund(id);
        require(escrow.credits(address(this)) == 4.5 ether, "the unfilled share and its commission return");
        require(stake.free(SECOND) == 100 ether - 9 * 2.925 ether, "the contradicted miner is slashed");
        assertConserved();
    }

    /// Griefing trace: one of two committed miners never discloses. At the disclosure deadline the job ends at
    /// once: the silent miner pays one fee, burned, and the discloser's rank share, paid to it; the sponsors are
    /// refunded in full and the discloser unlocked.
    function testASilentCommitterPaysTheDiscloserAndTheJobEndsAtOnce() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        address[2] memory miners = [FIRST, SECOND];
        for (uint256 i; i < 2; ++i) {
            vm.prank(miners[i]);
            market.claim(id);
            market.confirm(id, miners[i]);
            bytes32 commitment = market.computeCommitment(id, miners[i], TRUE_DIGEST, SALT);
            vm.prank(miners[i]);
            market.commitResult(id, commitment);
        }
        vm.prank(FIRST);
        market.reveal(id, TRUE_DIGEST, SALT);
        uint256 fee = market.jurorFee(id);
        vm.warp(block.timestamp + spec.disclosureWindow - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.timeoutAssignment(id, SECOND);
        vm.warp(block.timestamp + 1);
        vm.prank(OUTSIDER);
        market.timeoutAssignment(id, SECOND);
        require(market.getJob(id).status == Market.Status.Silenced, "the job ends at once for its sponsors");
        // R4-5: the share grossed up by its commission, 3.575 S / 0.65 = 5.5 S, plus one fee.
        require(stake.free(SECOND) == 100 ether - fee - 5.5 ether && stake.locked(SECOND) == 0, "fee and share");
        require(stake.credits(FIRST) == 0 && stake.locked(FIRST) != 0, "compensation held, discloser locked");
        escrow.refund(id);
        require(escrow.credits(address(this)) == REWARD, "sponsors refunded in full");
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(id);
        vm.warp(block.timestamp + spec.challengeWindow);
        vm.prank(OUTSIDER);
        market.finalize(id);
        require(market.getJob(id).status == Market.Status.Expired);
        require(
            stake.credits(FIRST) == 3.575 ether, "after the window the discloser gets the share it would have earned"
        );
        require(stake.totalBurned() == fee, "the fee is burned");
        require(escrow.credits(TREASURY) == 1.925 ether, "the treasury gets the commission on the discloser's share");
        require(stake.credits(address(market)) == 0, "the commission leaves the stake vault");
        require(stake.free(FIRST) == 100 ether && stake.locked(FIRST) == 0, "the discloser is unlocked");
        assertConserved();
    }

    /// Trace e3 R2-P4: a garbage discloser was paid its rank share from a silent honest partner's lock. The share is
    /// now held for the challenge window; the partner challenges when it comes back, the jury convicts, the
    /// discloser is slashed and the partner gets its share back, keeping only the one-fee charge for its silence.
    function testTraceR2P4AGarbageDiscloserNoLongerProfitsFromASilentPartner() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        address[2] memory miners = [FIRST, SECOND];
        bytes32[2] memory digests = [GARBAGE, TRUE_DIGEST];
        for (uint256 i; i < 2; ++i) {
            vm.prank(miners[i]);
            market.claim(id);
            market.confirm(id, miners[i]);
            bytes32 commitment = market.computeCommitment(id, miners[i], digests[i], SALT);
            vm.prank(miners[i]);
            market.commitResult(id, commitment);
        }
        vm.prank(FIRST);
        market.reveal(id, GARBAGE, SALT);
        vm.warp(block.timestamp + spec.disclosureWindow);
        market.timeoutAssignment(id, SECOND);
        uint256 fee = market.jurorFee(id);
        vm.deal(SECOND, 5 * fee);
        vm.prank(SECOND);
        market.challenge{value: 5 * fee}(id);
        vote(id, 0, votes(5, 5, TRUE_DIGEST, TRUE_DIGEST));
        closeAndResolve(id);
        require(market.getJob(id).status == Market.Status.Expired);
        require(
            stake.free(FIRST) == 100 ether - 9 * 3.575 ether && stake.credits(FIRST) == 0,
            "the garbage discloser is slashed, unpaid"
        );
        require(stake.free(SECOND) == 100 ether - fee - 5.5 ether, "the partner was charged");
        require(stake.credits(SECOND) == 5.5 ether + 2 * 5 * fee, "its charge beyond the fee, its bond and a bounty");
        require(escrow.credits(TREASURY) == 0, "no commission on a convicted share");
        escrow.refund(id);
        require(escrow.credits(address(this)) == REWARD, "sponsors refunded");
        assertConserved();
    }

    function testTheOpenMarketTracesNoLongerProfit() public {
        // A sole miner cannot be the whole quorum, and no third slot exists for a client's second wallet.
        MarketTypes.JobSpec memory sole = spec;
        sole.matches = 1;
        sole.maximumMiners = 1;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(sole);
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, GARBAGE, GARBAGE);
        vm.expectRevert(Market.NotReady.selector);
        market.recordDisagreement(id);
        // Expiry no longer pays a bonded quorum: it opens the challenge window.
        vm.warp(spec.expiresAt);
        market.expire(id);
        require(market.getJob(id).status == Market.Status.Challengeable);
        require(escrow.credits(FIRST) == 0, "no payment before the window");
    }

    function testBondedJobsNeedTwoSonicAndABoundedDisclosureWindow() public {
        MarketTypes.JobSpec memory bad = spec;
        bad.reward = 1.99 ether;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: bad.reward}(bad);
        bad = spec;
        bad.disclosureWindow = 9 minutes;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(bad);
        bad.disclosureWindow = 1 days + 1;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(bad);
    }

    function testAJurorBondBelowTheSmallestSeatLockIsRefused() public {
        address dust = address(0xD057);
        fundStake(dust, 2 ether);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vm.prank(dust);
        stake.setJurorBond(1 ether);
        vm.prank(dust);
        stake.setJurorBond(1.1 ether);
        require(stake.free(dust) == 0.9 ether && stake.totalBonded() == 241.1 ether);
    }

    /// Trace B1 and R3-4: tickets count bonds as they stood before the job was created. A bond added after the job,
    /// or a 1-wei move after the seed, gives no ticket; a bond reduced since gives fewer.
    function testTicketsAreFrozenAtTheJobsCreation() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        address late = address(0x1A7E);
        fundStake(late, 100 ether);
        vm.prank(late);
        stake.setJurorBond(100 ether);
        vm.roll(block.number + 1);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        DispatJury.Round memory r = jury.getRound(id, 0);
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, keccak256("seed"));
        jury.draw(id);
        vm.expectRevert(DispatJury.InvalidTicket.selector);
        vm.prank(late);
        jury.claimSeat(id, 0);
        // R4-2: a lowered bond that counted at the job's creation stays lockable for that job.
        vm.prank(juror(0));
        stake.setJurorBond(5 ether);
        vm.prank(juror(0));
        jury.claimSeat(id, 0);
        vm.prank(juror(1));
        jury.claimSeat(id, 0);
        vm.expectRevert(DispatJury.InvalidTicket.selector);
        vm.prank(juror(1));
        jury.claimSeat(id, 0);
    }

    /// A wallet holds one seat per seat lock of its bond, so seats follow stake however it is split.
    function testAWalletHoldsOneSeatPerLockAndVotesForEach() public {
        address whale = address(0x3A1E);
        fundStake(whale, 600 ether);
        vm.prank(whale);
        stake.setJurorBond(600 ether);
        vm.roll(block.number + 1);
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        DispatJury.Round memory r = jury.getRound(id, 0);
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, keccak256("multi"));
        jury.draw(id);
        r = jury.getRound(id, 0);
        uint256 lock = jury.JUROR_LOCK_MULTIPLE() * market.jurorFee(id);
        for (uint256 t; t < 600 ether / lock; ++t) {
            vm.prank(whale);
            try jury.claimSeat(id, t) {} catch {}
        }
        claimWinning(id, 0, JUROR_COUNT);
        vm.warp(r.claimEnd);
        jury.seatJury(id);
        DispatJury.Seat[] memory seats = jury.getSeats(id, 0);
        uint256 whaleSeats;
        for (uint256 i; i < seats.length; ++i) {
            if (seats[i].juror == whale) ++whaleSeats;
            if (i > 0) require(seats[i - 1].key < seats[i].key, "the lowest keys sit, in order");
        }
        require(whaleSeats >= 2 && stake.seatLocked(whale) == whaleSeats * lock, "several seats, one lock each");
    }

    /// R3-1: there is no threshold. The lowest claimed keys sit, so a cartel that stays away only gives its seats to
    /// the next claimed keys, and a round is unseated only when fewer tickets than seats were claimed.
    function testTheLowestClaimedKeysSitWhoeverStaysAway() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        address[] memory seated = seat(id, 0, 5);
        require(seated.length == 5, "five claims seat five jurors");
        id = market.openJob{value: REWARD}(otherRun("absent"));
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        seated = seat(id, 0, 4);
        require(seated.length == 0 && jury.getRound(id, 0).isUnseated, "four claims leave it unseated");
    }

    function otherRun(string memory name) private view returns (MarketTypes.JobSpec memory other) {
        other = spec;
        other.run = keccak256(bytes(name));
    }

    /// Trace B2: a jury that cannot be seated used to end neutral, giving the client the work for gas. An unseated
    /// challenge now leaves the paid digest in force and returns the bond.
    function testAnUnseatedChallengeLeavesThePaidDigestInForce() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        uint256 fee = market.jurorFee(id);
        DispatJury.Round memory r = jury.getRound(id, 0);
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, keccak256("empty"));
        jury.draw(id);
        vm.warp(jury.getRound(id, 0).claimEnd);
        jury.seatJury(id);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Accepted, "the paid digest stands");
        require(escrow.credits(FIRST) == 3.575 ether && escrow.credits(SECOND) == 2.925 ether, "quorum paid");
        require(stake.credits(CHALLENGER) == 5 * fee, "the whole bond comes back");
        require(stake.free(FIRST) == 100 ether && stake.free(SECOND) == 100 ether, "nobody slashed");
        assertConserved();
    }

    function testAnUnseatedEscalationIsNeutralAndChargesNobody() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, GARBAGE);
        market.escalate(id);
        seat(id, 0, 0);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "neutral");
        require(stake.free(FIRST) == 100 ether && stake.free(SECOND) == 100 ether, "no jury, no charge");
        escrow.refund(id);
        require(escrow.credits(address(this)) == REWARD);
        assertConserved();
    }

    function testAnUnseatedAppealLeavesTheFirstRulingAndReturnsItsBond() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        vote(id, 0, votes(5, 5, TRUE_DIGEST, TRUE_DIGEST));
        uint256 fee = market.jurorFee(id);
        vm.deal(OUTSIDER, 11 * fee);
        vm.prank(OUTSIDER);
        jury.appeal{value: 11 * fee}(id);
        DispatJury.Round memory r = jury.getRound(id, 1);
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, keccak256("appeal"));
        jury.draw(id);
        vm.warp(jury.getRound(id, 1).claimEnd);
        jury.seatJury(id);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Accepted, "the first ruling stands");
        require(stake.credits(OUTSIDER) == 11 * fee, "the appeal bond comes back");
        assertConserved();
    }

    /// M1: upholding a paid digest the final verdict rejects costs the whole seat lock; absence three fees.
    function testUpholdingRejectedGarbageCostsTheWholeLockAndAbsenceThreeFees() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        bytes32[] memory digests = votes(5, 3, TRUE_DIGEST, GARBAGE);
        digests[4] = bytes32(0);
        address[] memory seated = vote(id, 0, digests);
        closeAndResolve(id);
        uint256 fee = market.jurorFee(id);
        require(stake.jurorBond(seated[3]) == 10 ether - jury.JUROR_LOCK_MULTIPLE() * fee, "confirmed garbage: 11 fees");
        require(stake.jurorBond(seated[4]) == 10 ether - jury.ABSENCE_MULTIPLE() * fee, "absent: 3 fees");
        require(stake.credits(seated[0]) == fee && stake.jurorBond(seated[0]) == 10 ether, "coherent: paid");
        assertConserved();
    }

    /// A majority that could fetch no inputs upholds the challenged paid digest: the challenger carries the burden.
    function testAMajorityWithoutInputsUpholdsTheChallengedDigest() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        address[] memory seated = vote(id, 0, votes(5, 3, jury.NO_INPUTS(), GARBAGE));
        closeAndResolve(id);
        uint256 fee = market.jurorFee(id);
        require(market.getJob(id).status == Market.Status.Accepted, "the paid digest stands");
        // R4-9/R4-10: NO_INPUTS is no digest, so nothing has a strict majority: NO_INPUTS seats get their locks
        // back and no fee, the seats that voted a digest are paid.
        require(stake.credits(seated[0]) == 0 && stake.jurorBond(seated[0]) == 10 ether, "NO_INPUTS: lock, no fee");
        require(stake.credits(seated[3]) == fee && stake.jurorBond(seated[3]) == 10 ether, "a voted digest is paid");
        require(stake.credits(CHALLENGER) == 0, "upholding seats are a majority: the bond is lost");
        assertConserved();
    }

    /// B3 (2): the client or a sponsor convicting garbage gets its bond back but no bounty.
    function testASponsorChallengerGetsNoBounty() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        uint256 fee = market.jurorFee(id);
        market.challenge{value: 5 * fee}(id);
        vote(id, 0, votes(5, 5, TRUE_DIGEST, TRUE_DIGEST));
        closeAndResolve(id);
        require(stake.credits(address(this)) == 5 * fee, "the bond back, no bounty");
        assertConserved();
    }

    /// Verifier trace e3 P1/P1b: a pool member re-rolled the jury with 1-wei deposits after the seed was known. Keys
    /// depend only on the seed and frozen tickets: bond moves after the seed change no key and add no ticket.
    function testTraceP1BondMovesAfterTheSeedLeaveTheKeysUnchanged() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        DispatJury.Round memory r = jury.getRound(id, 0);
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, keccak256("honest seed"));
        jury.draw(id);
        bytes32[24] memory before;
        for (uint256 i; i < JUROR_COUNT; ++i) {
            before[i] = jury.ticketKey(id, 0, juror(i), 0);
        }
        for (uint256 i; i < 8; ++i) {
            fundStake(juror(i), 1);
            vm.prank(juror(i));
            stake.setJurorBond(10 ether + 1);
        }
        for (uint256 i; i < JUROR_COUNT; ++i) {
            require(before[i] == jury.ticketKey(id, 0, juror(i), 0), "same keys");
        }
        vm.expectRevert(DispatJury.InvalidTicket.selector);
        vm.prank(juror(0));
        jury.claimSeat(id, 1);
    }

    /// Verifier trace e3 P2: a reward whose seat lock exceeds every juror's bond made the jury unseatable, which
    /// ended neutral and gave the client the work for gas. Now the paid digest stands and the miners are paid.
    /// M1 / R4-2: a job whose seat lock exceeds every bond could not be judged and paid any quorum. It is now
    /// refused at creation unless the pool can seat both rounds.
    function testTraceP2AnUnseatableJuryNoLongerGivesFreeWork() public {
        MarketTypes.JobSpec memory big = spec;
        big.reward = 100 ether;
        vm.expectRevert(DispatJury.ShallowPool.selector);
        market.openJob{value: 100 ether}(big);
    }

    /// Verifier trace e3 P3: a 32-wei bonded job left the jury unpaid and absent jurors slashed. Bonded jobs now
    /// need 2 S, where 5 % of the reward reaches the fee floor.
    function testTraceP3DustBondedJobsAreRefused() public {
        MarketTypes.JobSpec memory dust = spec;
        dust.reward = 32;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: 32}(dust);
    }

    /// Verifier trace e3 P4, under the R5 ruling: an appeal changes a ruling only by a strict majority for a digest.
    /// An appeal jury split 5 / 5 / 1 leaves the first-round conviction in force; the appellant's bond is not
    /// repaid but pays the appeal's digest voters, and the convicted quorum loses its locks.
    function testTraceP4AnAppealWithoutAMajorityLeavesTheConvictionAndPaysItsSeats() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        vote(id, 0, votes(5, 5, GARBAGE, GARBAGE));
        uint256 fee = market.jurorFee(id);
        vm.deal(FIRST, 11 * fee);
        vm.prank(FIRST);
        jury.appeal{value: 11 * fee}(id);
        bytes32[] memory split = votes(11, 5, TRUE_DIGEST, GARBAGE);
        split[10] = keccak256("other");
        vote(id, 1, split);
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "the first ruling stands: convicted");
        require(stake.credits(FIRST) == 0 && escrow.credits(FIRST) == 0, "the appeal bond is lost, nothing is paid");
        require(stake.free(FIRST) == 100 ether - 9 * 3.575 ether, "the convicted quorum loses its lock");
        assertConserved();
    }

    /// Trace e3 R2-P1: a garbage quorum's own wallet bonded idle stake for one transaction and challenged itself,
    /// so the ticket threshold left the round unseated and the garbage was paid. With no threshold, idle bond only
    /// adds keys it must claim: the honest jurors seat and convict.
    function testTraceR2P1FlashBondNoLongerStarvesTheJury() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        address diluter = address(0xD1);
        fundStake(diluter, 1000 ether);
        vm.prank(diluter);
        stake.setJurorBond(1000 ether);
        uint256 fee = market.jurorFee(id);
        vm.deal(diluter, 5 * fee);
        vm.prank(diluter);
        market.challenge{value: 5 * fee}(id);
        vm.prank(diluter);
        stake.setJurorBond(0);
        vote(id, 0, votes(5, 5, TRUE_DIGEST, TRUE_DIGEST));
        closeAndResolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "garbage convicted");
        require(stake.free(FIRST) == 100 ether - 9 * 3.575 ether, "the garbage quorum is slashed");
        assertConserved();
    }

    /// Trace e3 R2-P1c: a wallet with a large bond reserved a slot on the job, became a party and inflated the
    /// ticket count. Parties' bonds no longer matter: the honest jurors seat and convict.
    function testTraceR2P1cAReservedClaimantNoLongerStarvesTheJury() public {
        address whale = address(0xD11);
        fundStake(whale, 1100 ether);
        vm.prank(whale);
        stake.setJurorBond(1000 ether);
        vm.roll(block.number + 1);
        bytes32 id = market.openJob{value: REWARD}(spec);
        vm.prank(whale);
        market.claim(id);
        commitAndReveal(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        challenge(id);
        vote(id, 0, votes(5, 5, TRUE_DIGEST, TRUE_DIGEST));
        closeAndResolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "garbage convicted");
        assertConserved();
    }

    /// Trace e3 R2-P2: the winner of a false conviction appealed through its own wallet with a flash bond so the appeal
    /// could not be seated and the miners could not appeal. Appeal tickets are frozen at the job's creation, so the
    /// flash bond adds nothing; the honest appeal jury upholds the paid digest and the quorum is paid.
    function testTraceR2P2TheWinnerCannotBlockTheAppeal() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        vote(id, 0, votes(5, 5, GARBAGE, GARBAGE));
        uint256 fee = market.jurorFee(id);
        address winner = address(0xD2);
        fundStake(winner, 1000 ether);
        vm.prank(winner);
        stake.setJurorBond(1000 ether);
        vm.deal(winner, 11 * fee);
        vm.prank(winner);
        jury.appeal{value: 11 * fee}(id);
        vote(id, 1, votes(11, 11, TRUE_DIGEST, TRUE_DIGEST));
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Accepted, "upheld: the honest quorum is paid");
        require(stake.free(FIRST) == 100 ether && stake.free(SECOND) == 100 ether, "nobody slashed");
        require(stake.credits(CHALLENGER) == 0, "the false challenger loses its bond");
        assertConserved();
    }

    function testFuzzEveryBondedOutcomeConservesValueAndSlashesOnlyOnAMajority(
        uint8 garbage,
        uint8 agreeing,
        bool appeal
    ) public {
        bytes32 paid = garbage % 2 == 0 ? TRUE_DIGEST : GARBAGE;
        uint256 count = agreeing % 6;
        bytes32 id = market.openJob{value: REWARD}(spec);
        commitAndReveal(id, paid, paid);
        market.accept(id, paid);
        challenge(id);
        vote(id, 0, votes(5, count, TRUE_DIGEST, bytes32(0)));
        uint256 fee = market.jurorFee(id);
        if (appeal) {
            vm.deal(OUTSIDER, 11 * fee);
            vm.prank(OUTSIDER);
            jury.appeal{value: 11 * fee}(id);
            vote(id, 1, votes(11, 11, TRUE_DIGEST, TRUE_DIGEST));
            vm.prank(OUTSIDER);
            market.resolve(id);
        } else {
            closeAndResolve(id);
        }
        (, bool hasMajority, bytes32 verdict,,) = jury.verdict(id);
        bool convicted = hasMajority && verdict != paid;
        uint256 slashedMiners = 100 ether * 2 - stake.free(FIRST) - stake.free(SECOND);
        require(convicted == (slashedMiners != 0), "a quorum is slashed exactly when a majority convicts it");
        require(stake.pots(id) == 0 && stake.locked(FIRST) == 0 && stake.locked(SECOND) == 0, "nothing left locked");
        assertConserved();
    }
}

/// Random stake moves and whole bonded jobs with random verdicts, appeals and missing jurors.
contract BondedActions {
    BondedVm private constant vm = BondedVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    bytes32 private constant TRUE_DIGEST = keccak256("true artifacts");
    bytes32 private constant GARBAGE = keccak256("garbage");
    bytes32 private constant SALT = keccak256("salt");
    address private constant MINER_A = address(0x101);
    address private constant MINER_B = address(0x102);
    Market public market;
    uint256 public ghostIn;
    uint256 public ghostOut;
    /// Branch counters: silent endings, unseated rounds 0 and 1, wallets holding several seats, whole-lock slashes
    /// and unseated challenges.
    uint256[6] public reached;
    uint256 private jobs;

    constructor(Market marketplace) {
        market = marketplace;
    }

    receive() external payable {}

    function account(uint256 i) private pure returns (address) {
        return address(uint160(0x8000 + i % 16));
    }

    function deposit(uint256 i, uint96 amount) external {
        uint256 value = 1 ether + amount % 20 ether;
        DispatStake stake = market.stake();
        vm.deal(account(i), value);
        vm.prank(account(i));
        stake.deposit{value: value}();
        ghostIn += value;
    }

    /// Bonds all free stake, or as little as the seats allow, so pools of every depth and split occur; a lowered
    /// bond is released once its time has come.
    function joinOrLeave(uint256 i) external {
        DispatStake stake = market.stake();
        address juror = account(i);
        vm.prank(juror);
        try stake.releaseJurorBond() {} catch {}
        uint256 bond = stake.jurorBond(juror);
        uint256 target = bond > stake.seatLocked(juror) ? stake.seatLocked(juror) : bond + stake.free(juror);
        if (target != 0 && target < stake.MINIMUM_JUROR_BOND()) target = stake.MINIMUM_JUROR_BOND();
        vm.prank(juror);
        try stake.setJurorBond(target) {} catch {}
        vm.roll(block.number + 1);
    }

    function unbond(uint256 i, uint96 amount) external {
        DispatStake stake = market.stake();
        uint256 free = stake.free(account(i));
        if (free == 0) return;
        uint256 value = 1 + amount % free;
        vm.prank(account(i));
        stake.requestWithdraw(value);
    }

    function withdraw(uint256 i) external {
        DispatStake stake = market.stake();
        vm.warp(block.timestamp + 22 days);
        uint256 before = account(i).balance;
        vm.prank(account(i));
        try stake.withdraw(payable(account(i))) {
            ghostOut += account(i).balance - before;
        } catch {}
    }

    function bondedJob(uint256 seed) external {
        DispatStake stake = market.stake();
        uint256 reward = 2 ether + seed % 8 ether;
        for (uint256 m; m < 2; ++m) {
            address miner = m == 0 ? MINER_A : MINER_B;
            vm.deal(miner, 20 * reward);
            vm.prank(miner);
            stake.deposit{value: 20 * reward}();
            ghostIn += 20 * reward;
        }
        MarketTypes.JobSpec memory spec = MarketTypes.JobSpec(
            keccak256(abi.encode(++jobs)),
            keccak256("task"),
            0,
            1,
            keccak256("recipe"),
            keccak256("policy"),
            600,
            uint64(block.timestamp + 1 days),
            0,
            2,
            2,
            reward,
            true,
            uint8(3 + seed % 17),
            1 hours,
            10 minutes
        );
        vm.deal(address(this), reward);
        bytes32 id;
        // A pool too shallow for this reward refuses the job (DispatJury.admit).
        try market.openJob{value: reward}(spec) returns (bytes32 opened) {
            id = opened;
        } catch {
            return;
        }
        ghostIn += reward;
        bytes32 paid = seed % 3 == 0 ? GARBAGE : TRUE_DIGEST;
        bytes32 second = seed % 7 == 0 ? GARBAGE : paid;
        address[2] memory miners = [MINER_A, MINER_B];
        bytes32[2] memory digests = [paid, second];
        for (uint256 m; m < 2; ++m) {
            vm.prank(miners[m]);
            market.claim(id);
            market.confirm(id, miners[m]);
        }
        for (uint256 m; m < 2; ++m) {
            bytes32 commitment = market.computeCommitment(id, miners[m], digests[m], SALT);
            vm.prank(miners[m]);
            market.commitResult(id, commitment);
        }
        if (seed % 11 == 0) {
            // The second miner stays silent: it pays the discloser and the job ends at the deadline.
            vm.prank(MINER_A);
            market.reveal(id, paid, SALT);
            vm.warp(block.timestamp + 10 minutes);
            market.timeoutAssignment(id, MINER_B);
            ++reached[0];
            if (seed % 2 == 0) {
                vm.warp(block.timestamp + 1 hours);
                market.finalize(id);
                return;
            }
            // The silent partner challenges the discloser's digest; the jury decides who keeps the held shares.
            uint256 bond = market.jury().JURY_SIZE() * market.jurorFee(id);
            vm.deal(MINER_B, bond);
            ghostIn += bond;
            vm.prank(MINER_B);
            market.challenge{value: bond}(id);
            decide(id, seed);
            return;
        }
        for (uint256 m; m < 2; ++m) {
            vm.prank(miners[m]);
            market.reveal(id, digests[m], SALT);
        }
        if (paid == second) {
            market.accept(id, paid);
            if (seed % 5 == 0) {
                vm.warp(block.timestamp + 1 hours);
                market.finalize(id);
                return;
            }
            uint256 bond = market.jury().JURY_SIZE() * market.jurorFee(id);
            vm.deal(address(0xC4A1), bond);
            ghostIn += bond;
            vm.prank(address(0xC4A1));
            market.challenge{value: bond}(id);
        } else {
            market.escalate(id);
        }
        decide(id, seed);
    }

    /// Seeds, claims (some winners withhold and are reported), votes (some absent, some without inputs), rules,
    /// appeals or closes, and resolves; unseated rounds take their own path.
    function decide(bytes32 id, uint256 seed) private {
        DispatJury jury = market.jury();
        for (uint8 round; round < 2; ++round) {
            DispatJury.Case memory c = jury.getCase(id);
            while (c.phase == DispatJury.Phase.Seeding) {
                DispatJury.Round memory pending = jury.getRound(id, round);
                vm.roll(pending.drawBlock + 1);
                vm.setBlockhash(pending.drawBlock, keccak256(abi.encode(seed, round, pending.drawBlock)));
                jury.draw(id);
                c = jury.getCase(id);
            }
            if (c.phase != DispatJury.Phase.Claiming) break;
            claim(jury, id, round, seed);
            c = jury.getCase(id);
            if (c.phase != DispatJury.Phase.Voting) {
                ++reached[1 + round];
                break;
            }
            DispatJury.Round memory r = jury.getRound(id, round);
            DispatJury.Seat[] memory seats = jury.getSeats(id, round);
            for (uint256 i; i < seats.length; ++i) {
                bytes32 digest = choice(jury, seed, round, i);
                if (digest == bytes32(0) || jury.getCase(id).phase != DispatJury.Phase.Voting) continue;
                bytes32 commitment = jury.voteCommitment(id, round, seats[i].juror, digest, SALT);
                vm.prank(seats[i].juror);
                try jury.commitVote(id, commitment) {} catch {}
            }
            vm.warp(r.commitEnd);
            for (uint256 i; i < seats.length; ++i) {
                bytes32 digest = choice(jury, seed, round, i);
                if (digest == bytes32(0)) continue;
                vm.prank(seats[i].juror);
                try jury.revealVote(id, digest, SALT) {} catch {}
            }
            vm.warp(r.revealEnd);
            jury.rule(id);
            c = jury.getCase(id);
            if (c.phase != DispatJury.Phase.Ruled) break;
            if (round == 0 && seed % 2 == 0) {
                uint256 bond = jury.APPEAL_SIZE() * market.jurorFee(id);
                vm.deal(address(0xA99E), bond);
                ghostIn += bond;
                vm.prank(address(0xA99E));
                jury.appeal{value: bond}(id);
                continue;
            }
            vm.warp(c.appealEnd);
            jury.close(id);
            break;
        }
        vm.warp(block.timestamp + jury.REVEAL_SECONDS());
        DispatStake stake = market.stake();
        uint256 lock = jury.JUROR_LOCK_MULTIPLE() * market.jurorFee(id);
        uint256[16] memory bonds;
        for (uint256 i; i < 16; ++i) {
            bonds[i] = stake.jurorBond(account(i));
        }
        market.resolve(id);
        for (uint256 i; i < 16; ++i) {
            if (bonds[i] - stake.jurorBond(account(i)) >= lock) ++reached[4];
        }
    }

    function choice(DispatJury jury, uint256 seed, uint8 round, uint256 i) private view returns (bytes32) {
        uint256 pick = uint256(keccak256(abi.encode(seed, round, i))) % 5;
        if (pick == 3) return bytes32(0);
        if (pick == 4) return jury.NO_INPUTS();
        return pick == 2 ? GARBAGE : TRUE_DIGEST;
    }

    function claim(DispatJury jury, bytes32 id, uint8 round, uint256 seed) private {
        DispatJury.Round memory r = jury.getRound(id, round);
        DispatStake stake = market.stake();
        uint256 lock = jury.JUROR_LOCK_MULTIPLE() * market.jurorFee(id);
        // Some rounds nobody claims, so unseated challenges, escalations and appeals occur.
        bool isEmpty = uint256(keccak256(abi.encode(seed, round, "empty"))) % 6 == 0;
        for (uint256 i; i < 16 && !isEmpty; ++i) {
            address juror = account(i);
            uint256 frozen = stake.bondBefore(juror, market.createdBlock(id));
            uint256 current = stake.lockableBond(juror);
            uint256 tickets = (current < frozen ? current : frozen) / lock;
            for (uint256 t; t < tickets && t < 8; ++t) {
                if (uint256(keccak256(abi.encode(seed, round, i, t))) % 7 == 0) continue;
                vm.prank(juror);
                try jury.claimSeat(id, t) {} catch {}
            }
        }
        vm.warp(r.claimEnd);
        jury.seatJury(id);
        DispatJury.Seat[] memory seats = jury.getSeats(id, round);
        for (uint256 i; i < seats.length; ++i) {
            for (uint256 j; j < i; ++j) {
                if (seats[i].juror == seats[j].juror) ++reached[3];
            }
        }
        if (jury.getCase(id).paid != bytes32(0) && seats.length == 0) ++reached[5];
    }
}

contract BondedInvariantTest {
    BondedVm private constant vm = BondedVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    BondedActions private actions;

    function setUp() public {
        vm.warp(1_800_000_000);
        vm.roll(100);
        actions =
            new BondedActions(new Market(address(0xb0b), new DispatJury(), DispatCommission.Kind.PercentOfTotal, 3500));
        for (uint256 i; i < 16; ++i) {
            actions.deposit(i, uint96(i * 3 ether));
            actions.joinOrLeave(i);
        }
    }

    /// The handler reaches every new branch: silent endings, unseated rounds, multi-seat wallets, whole-lock
    /// slashes and absence reports.
    function testTheHandlerReachesEveryBondedBranch() public {
        for (uint256 seed = 1; seed < 120; ++seed) {
            actions.bondedJob(seed);
        }
        for (uint256 i; i < 6; ++i) {
            require(actions.reached(i) != 0, string(abi.encodePacked("branch ", bytes1(uint8(48 + i)), " not reached")));
        }
        invariantValueIsConservedAcrossStakeEscrowBondsAndBurn();
    }

    function testFuzzWholeBondedJobsComplete(uint256 seed) public {
        actions.bondedJob(seed);
        invariantValueIsConservedAcrossStakeEscrowBondsAndBurn();
    }

    function targetContracts() external view returns (address[] memory targets) {
        targets = new address[](1);
        targets[0] = address(actions);
    }

    /// Every wei that entered is held by the stake vault, the escrow, a withdrawn account or the burn address.
    function invariantValueIsConservedAcrossStakeEscrowBondsAndBurn() public view {
        Market market = actions.market();
        DispatStake stake = market.stake();
        DispatEscrow escrow = market.escrow();
        require(address(stake).balance == stake.totalStaked() + stake.totalCredits() + stake.totalPots(), "stake vault");
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "escrow vault");
        require(stake.totalPots() == 0, "no pot outlives its resolution");
        // Every handler call runs its jobs to their end: no reservation outlives them (R5-1(a)).
        require(market.jury().reserved() == 0, "no bonded job is open: nothing is reserved");
        require(
            address(stake).balance + address(escrow).balance + stake.totalBurned() + actions.ghostOut()
                == actions.ghostIn(),
            "value conserved"
        );
    }
}
