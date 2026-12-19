// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";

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
        market = new Market(TREASURY);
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
            1 hours
        );
        for (uint256 i; i < JUROR_COUNT; ++i) {
            fundStake(juror(i), 10 ether);
            vm.prank(juror(i));
            stake.optInJuror();
        }
        fundStake(FIRST, 100 ether);
        fundStake(SECOND, 100 ether);
        vm.deal(address(this), 1000 ether);
        vm.deal(CHALLENGER, 100 ether);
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

    /// Draws the jury of the current round and has juror i vote `digests[i]` (zero: absent).
    function vote(bytes32 id, uint8 round, bytes32[] memory digests) private returns (address[] memory seated) {
        DispatJury.Case memory c = jury.getCase(id);
        vm.roll(c.drawBlock + 1);
        vm.setBlockhash(c.drawBlock, keccak256(abi.encode("seed", id, round)));
        vm.prank(OUTSIDER);
        jury.draw(id);
        seated = jury.getJurors(id, round);
        for (uint256 i; i < seated.length; ++i) {
            if (digests[i] == bytes32(0)) continue;
            bytes32 commitment = jury.voteCommitment(id, round, seated[i], digests[i], SALT);
            vm.prank(seated[i]);
            jury.commitVote(id, commitment);
        }
        c = jury.getCase(id);
        vm.warp(c.commitEnd);
        for (uint256 i; i < seated.length; ++i) {
            if (digests[i] == bytes32(0)) continue;
            vm.prank(seated[i]);
            jury.revealVote(id, digests[i], SALT);
        }
        vm.warp(c.revealEnd);
        vm.prank(OUTSIDER);
        jury.rule(id);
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

    function testInputsCanBeAnnouncedOnlyForBondedJobs() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        vm.prank(OUTSIDER);
        market.announceInputs(id, "https://example.org/project.git");
        vm.expectRevert(Market.InvalidJob.selector);
        market.announceInputs(id, "");
        MarketTypes.JobSpec memory pinned = spec;
        pinned.bonded = false;
        pinned.stakeMultiple = 0;
        pinned.challengeWindow = 0;
        pinned.run = keccak256("pinned");
        bytes32 other = market.openJob{value: REWARD}(pinned);
        vm.expectRevert(Market.InvalidJob.selector);
        market.announceInputs(other, "https://example.org/project.git");
    }

    function testCommitWithoutFreeStakeIsRefused() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        address poor = address(0x9999);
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
            require(stake.credits(seated[i]) == fee && stake.locked(seated[i]) == 0, "coherent jurors paid");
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
            stake.totalBurned() == (1 + jury.JUROR_LOCK_MULTIPLE()) * market.jurorFee(id),
            "the bond's rest and the incoherent juror's lock burned"
        );
        assertConserved();
    }

    function testNoJuryMajorityIsNeutralAndSlashesNobodyButAbsentJurors() public {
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
        require(market.getJob(id).status == Market.Status.Cancelled);
        require(
            stake.free(FIRST) == 100 ether && stake.free(SECOND) == 100 ether,
            "a quorum is never slashed without a majority"
        );
        require(
            stake.credits(seated[0]) == fee && stake.credits(seated[4]) == 0, "revealing jurors paid, absent slashed"
        );
        require(stake.credits(CHALLENGER) == fee, "the bond pays the revealing jurors and the rest comes back");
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
                stake.credits(cartel[i]) == 0 && stake.free(cartel[i]) == 10 ether - jury.JUROR_LOCK_MULTIPLE() * fee,
                "cartel slashed"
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

    /// Griefing trace: one of two committed miners never discloses. It loses one juror fee (burned); the job ends
    /// at expiry with the sponsors refunded in full and the disclosing miner unlocked and uncharged.
    function testASilentCommitterPaysOneFeeAndTheJobEndsCleanly() public {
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
        vm.warp(block.timestamp + market.DISCLOSURE_SECONDS());
        vm.prank(OUTSIDER);
        market.timeoutAssignment(id, SECOND);
        require(stake.free(SECOND) == 100 ether - fee && stake.locked(SECOND) == 0, "the silent miner pays one fee");
        require(stake.totalBurned() == fee, "burned, nobody gains");
        vm.expectRevert(Market.NotReady.selector);
        market.escalate(id);
        vm.warp(spec.expiresAt);
        vm.prank(OUTSIDER);
        market.expire(id);
        escrow.refund(id);
        require(escrow.credits(address(this)) == REWARD, "sponsors refunded in full");
        require(stake.free(FIRST) == 100 ether && stake.locked(FIRST) == 0, "the discloser is unlocked, not charged");
        assertConserved();
    }

    function testDustCannotFillTheJurorPool() public {
        address dust = address(0xD057);
        fundStake(dust, 0.5 ether);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vm.prank(dust);
        stake.optInJuror();
        uint256 filler = stake.MAXIMUM_JURORS() - stake.leafCount();
        for (uint256 i; i < filler; ++i) {
            address account = address(uint160(0x10000 + i));
            fundStake(account, 1 ether);
            vm.prank(account);
            stake.optInJuror();
        }
        address equal = address(0xE0A1);
        fundStake(equal, 1 ether);
        vm.expectRevert(DispatStake.JurorPoolFull.selector);
        vm.prank(equal);
        stake.optInJuror();
        address larger = address(0x1A26E);
        fundStake(larger, 2 ether);
        vm.prank(larger);
        stake.optInJuror();
        require(stake.leafOf(larger) != 0 && stake.leafCount() == stake.MAXIMUM_JURORS(), "replaces the smallest");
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
        (, bool hasMajority, bytes32 verdict) = jury.verdict(id);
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

    function joinOrLeave(uint256 i) external {
        DispatStake stake = market.stake();
        bool isJuror = stake.leafOf(account(i)) != 0;
        vm.prank(account(i));
        if (isJuror) {
            stake.optOutJuror();
            return;
        }
        try stake.optInJuror() {} catch {}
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
        uint256 reward = 1 ether + seed % 9 ether;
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
            1 hours
        );
        vm.deal(address(this), reward);
        ghostIn += reward;
        bytes32 id = market.openJob{value: reward}(spec);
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

    function decide(bytes32 id, uint256 seed) private {
        DispatJury jury = market.jury();
        for (uint8 round; round < 2; ++round) {
            DispatJury.Case memory c = jury.getCase(id);
            while (c.phase == DispatJury.Phase.Drawing) {
                vm.roll(c.drawBlock + 1);
                vm.setBlockhash(c.drawBlock, keccak256(abi.encode(seed, round, c.drawsLeft)));
                jury.draw(id);
                c = jury.getCase(id);
            }
            if (c.phase != DispatJury.Phase.Voting) break;
            address[] memory seated = jury.getJurors(id, round);
            for (uint256 i; i < seated.length; ++i) {
                uint256 choice = uint256(keccak256(abi.encode(seed, round, i))) % 4;
                if (choice == 3) continue;
                bytes32 digest = choice == 2 ? GARBAGE : TRUE_DIGEST;
                bytes32 commitment = jury.voteCommitment(id, round, seated[i], digest, SALT);
                vm.prank(seated[i]);
                jury.commitVote(id, commitment);
            }
            vm.warp(c.commitEnd);
            for (uint256 i; i < seated.length; ++i) {
                uint256 choice = uint256(keccak256(abi.encode(seed, round, i))) % 4;
                if (choice == 3) continue;
                vm.prank(seated[i]);
                jury.revealVote(id, choice == 2 ? GARBAGE : TRUE_DIGEST, SALT);
            }
            vm.warp(c.revealEnd);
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
        market.resolve(id);
    }
}

contract BondedInvariantTest {
    BondedVm private constant vm = BondedVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    BondedActions private actions;

    function setUp() public {
        vm.warp(1_800_000_000);
        vm.roll(100);
        actions = new BondedActions(new Market(address(0xb0b)));
        for (uint256 i; i < 16; ++i) {
            actions.deposit(i, 10 ether);
            actions.joinOrLeave(i);
        }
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
        require(
            address(stake).balance + address(escrow).balance + stake.totalBurned() + actions.ghostOut()
                == actions.ghostIn(),
            "value conserved"
        );
    }
}
