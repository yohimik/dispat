// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatCommission as Commission} from "../src/DispatCommission.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatBondedAdmissionV1 as Admission} from "../src/v1/DispatBondedAdmissionV1.sol";
import {DispatMarketplaceV1 as NativeMarket} from "../src/v1/DispatMarketplaceV1.sol";
import {NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

interface NativeDecisionGVm {
    function setBlockhash(uint256 height, bytes32 hash) external;
}

contract NativeDecisionGV6Test is NativeBondedAdmissionFixture {
    NativeDecisionGVm private constant juryVm =
        NativeDecisionGVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint256 private constant GROSS = 100 ether;
    uint256 private constant FIRST_LOCK = 130 ether;
    uint256 private constant SECOND_LOCK = 113.75 ether;
    uint256 private constant THIRD_LOCK = 83.75 ether;
    uint256 private constant FEE = 5 ether;
    uint256 private constant SEAT_BOND = 11 * FEE;
    uint256 private constant BOND = 5 * FEE;
    uint64 private constant COMMIT_TICK = 230;
    uint64 private constant REVEAL_TICK = COMMIT_TICK + QUORUM_CONFIRMATION;
    uint64 private constant CUTOFF_TICK = REVEAL_TICK + TASK_DISCLOSURE;
    uint64 private constant CHALLENGE_WINDOW = 1 hours;
    bytes32 private constant OTHER = keccak256("decision G contrary verdict");
    bytes32 private constant DRAW_SEED = keccak256("decision G fixed jury seed");
    address private constant SPONSOR = address(0x5150);

    function testNativeV6RankThreeClaimAndActivationRefuseOneWeiShort() external {
        bytes32 job = openFunded(spec(3, LONG_LIFETIME), GROSS, 0);
        deposit(FIRST_MINER, FIRST_LOCK);
        deposit(SECOND_MINER, FIRST_LOCK);
        deposit(THIRD_MINER, THIRD_LOCK - 1);
        warp(OPENING_LEAD);
        admit(job, FIRST_MINER, OPENING_LEAD);
        admit(job, SECOND_MINER, OPENING_LEAD);
        warp(COMMIT_TICK);
        commit(job, FIRST_MINER);
        commit(job, SECOND_MINER);
        require(market.stakeFor(job, 0) == FIRST_LOCK && market.stakeFor(job, 1) == SECOND_LOCK, "wrong earlier locks");
        require(market.stakeFor(job, 2) == THIRD_LOCK, "third rank did not quote V6 lock");

        vm.prank(THIRD_MINER);
        vm.expectRevert(Admission.Ineligible.selector);
        market.claimBonded(job, PROPOSAL, false);
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Missing, 0);
        require(market.getAssignment(job, THIRD_MINER).phase == Verification.Phase.Missing, "short claim was stored");

        deposit(THIRD_MINER, 1);
        claim(job, THIRD_MINER, false);
        vm.prank(THIRD_MINER);
        stake.requestWithdraw(1);
        Admission.Readiness memory ready = readiness(INITIAL_GENERATION, COMMIT_TICK + 1, false);
        bytes memory signature = sign(job, THIRD_MINER, ready, CLIENT_KEY);
        vm.prank(THIRD_MINER);
        vm.expectRevert(Admission.Ineligible.selector);
        market.activateBonded(job, ready, signature);
        require(
            market.getAssignment(job, THIRD_MINER).phase == Verification.Phase.Reserved,
            "failed activation changed claim"
        );
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Missing, 0);

        deposit(THIRD_MINER, 1);
        activate(job, THIRD_MINER, ready);
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Reserved, THIRD_LOCK);
        require(stake.free(THIRD_MINER) == 0, "activation left rank-three collateral free");
        commit(job, THIRD_MINER);
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Committed, THIRD_LOCK);
        require(market.locks(job, THIRD_MINER) == THIRD_LOCK && stake.free(THIRD_MINER) == 0, "wrong exact conversion");
        conservesVault();
    }

    function testNativeV6RankThreeDiscloserKeepsBDuesAfterLargerLockConversion() external {
        bytes32 job = openFunded(spec(3, LONG_LIFETIME), GROSS, 40 ether);
        commitTrio(job, FIRST_LOCK, THIRD_LOCK);
        warp(REVEAL_TICK);
        revealAs(job, SECOND_MINER);
        revealAs(job, THIRD_MINER);
        warp(CUTOFF_TICK - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.timeoutAssignment(job, FIRST_MINER);
        require(stake.pots(job) == 0, "hold opened ahead of cutoff");

        warp(CUTOFF_TICK);
        market.timeoutAssignment(job, FIRST_MINER);
        require(market.getJob(job).status == Market.Status.Silenced, "rank-three disclosure did not create hold");
        require(stake.free(FIRST_MINER) == FIRST_LOCK - 74 ether, "wrong first-rank debit");
        require(stake.pots(job) == 74 ether && stake.totalCredits() == 0, "wrong hold or early payout");
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Committed, THIRD_LOCK);
        assertSponsorRefunds(job, 40 ether, 60 ether);

        warp(CUTOFF_TICK + CHALLENGE_WINDOW);
        market.finalize(job);
        require(stake.credits(THIRD_MINER) == 16.25 ether, "held due derived from the raised lock");
        require(stake.credits(SECOND_MINER) == 22.75 ether, "wrong second-rank held due");
        require(market.escrow().credits(TREASURY) == 21 ether, "held B treasury credit changed");
        require(stake.pots(job) == 0 && stake.free(THIRD_MINER) == FIRST_LOCK, "held lock or pot remained");
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        vm.expectRevert(Market.NotReady.selector);
        market.finalize(job);
        require(stake.credits(THIRD_MINER) == 16.25 ether, "held due paid twice");
        conservesVault();
    }

    function testNativeV6HeldDebitUsesSiblingCarryAndConvictionRefundsSavedCharge() external {
        bondJury();
        MarketTypes.JobSpec memory offer = spec(3, LONG_LIFETIME);
        bytes32 job = openFunded(offer, GROSS + 5 wei, 40 ether);
        uint256 charged = THIRD_LOCK + 5 wei;
        commitTrio(job, FIRST_LOCK + 5 wei, charged);
        warp(REVEAL_TICK);
        revealAs(job, FIRST_MINER);
        revealAs(job, SECOND_MINER);
        bytes32 group = market.getJob(job).groupId;
        require(market.escrow().commissionRemainder(group) == 0, "fixture began with carry");
        paySibling(offer, group, 1, 5_000);

        warp(CUTOFF_TICK);
        market.timeoutAssignment(job, THIRD_MINER);
        require(stake.pots(job) == charged, "hold ignored sibling carry or rounded debit down");
        require(stake.free(THIRD_MINER) == FIRST_LOCK + 5 wei - charged, "retired tag used wrong charge");
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        assertSponsorRefunds(job, 40 ether, 60 ether + 5 wei);
        paySibling(offer, group, 2, 0);
        require(stake.pots(job) == charged, "sibling changed charge in hold");
        uint256 treasuryBefore = market.escrow().credits(TREASURY);

        vm.deal(THIRD_MINER, BOND);
        vm.prank(THIRD_MINER);
        market.challenge{value: BOND}(job);
        convict(job);
        require(stake.pots(job) == charged + BOND, "ruling spent unclaimed hold");
        market.resolve(job);
        require(stake.credits(THIRD_MINER) == charged - FEE + 2 * BOND, "conviction recalculated saved charge");
        require(stake.credits(FIRST_MINER) == 0 && stake.credits(SECOND_MINER) == 0, "conviction paid disclosers");
        require(market.escrow().credits(TREASURY) == treasuryBefore, "conviction paid held treasury");
        require(stake.pots(job) == 0 && market.jury().reservations(job) == 0, "conviction left the case open");
        position(job, FIRST_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        position(job, SECOND_MINER, DispatStake.ExecutionPositionState.Retired, 0);
        vm.expectRevert(Market.NotReady.selector);
        market.resolve(job);
        conservesVault();
    }

    function testNativeV6FiftyPercentTermsStillRefuseBondedOffersInAllModes() external {
        assertFiftyPercentRefused(Commission.Kind.PercentOfTotal, 5_000);
        assertFiftyPercentRefused(Commission.Kind.ExtraRelative, 10_000);
        assertFiftyPercentRefused(Commission.Kind.ExtraAbsolute, 50 ether);
    }

    function assertFiftyPercentRefused(Commission.Kind kind, uint256 value) private {
        NativeMarket highFee = new NativeMarket(
            TREASURY,
            new DispatJury(),
            kind,
            value,
            TIMEOUT_CHARGE_BPS,
            COMMITTER_SHARE_BPS,
            Admission.Timing({
                activationConfirmation: ACTIVATION_CONFIRMATION,
                commitmentInclusion: COMMITMENT_INCLUSION,
                quorumConfirmation: QUORUM_CONFIRMATION,
                originalLag: ORIGINAL_LAG,
                replacementInclusion: REPLACEMENT_INCLUSION,
                openingLead: OPENING_LEAD
            })
        );
        MarketTypes.JobSpec memory offer = spec(2, LONG_LIFETIME);
        offer.reward = GROSS;
        vm.prank(client);
        vm.expectRevert(Market.InvalidJob.selector);
        highFee.openJob(offer);
        offer.matches = 3;
        offer.maximumMiners = 3;
        offer.stakeMultiple = 5;
        vm.prank(client);
        vm.expectRevert(Market.InvalidJob.selector);
        highFee.openJob(offer);
    }

    function openFunded(MarketTypes.JobSpec memory offer, uint256 gross, uint256 sponsored)
        private
        returns (bytes32 job)
    {
        offer.reward = gross;
        uint256 clientAmount = gross - sponsored;
        vm.deal(client, client.balance + clientAmount);
        vm.prank(client);
        job = market.openJob{value: clientAmount}(offer);
        if (sponsored == 0) return job;
        DispatEscrow escrow = market.escrow();
        vm.deal(SPONSOR, sponsored);
        vm.prank(SPONSOR);
        escrow.fund{value: sponsored}(job);
    }

    function admit(bytes32 job, address miner, uint64 tick) private {
        claim(job, miner, false);
        activate(job, miner, readiness(INITIAL_GENERATION, tick + 1, false));
    }

    function commitTrio(bytes32 job, uint256 firstLock, uint256 thirdLock) private {
        require(market.stakeFor(job, 0) == firstLock && market.stakeFor(job, 2) == thirdLock, "wrong rank quote");
        deposit(FIRST_MINER, firstLock);
        deposit(SECOND_MINER, firstLock);
        deposit(THIRD_MINER, firstLock);
        warp(OPENING_LEAD);
        admit(job, FIRST_MINER, OPENING_LEAD);
        admit(job, SECOND_MINER, OPENING_LEAD);
        admit(job, THIRD_MINER, OPENING_LEAD);
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Reserved, firstLock);
        require(stake.free(THIRD_MINER) == 0, "highest reachable rank was not reserved");
        warp(COMMIT_TICK);
        commit(job, FIRST_MINER);
        commit(job, SECOND_MINER);
        commit(job, THIRD_MINER);
        position(job, THIRD_MINER, DispatStake.ExecutionPositionState.Committed, thirdLock);
        require(stake.free(THIRD_MINER) == firstLock - thirdLock, "conversion failed to return exact surplus");
        require(market.locks(job, THIRD_MINER) == thirdLock && stake.totalTimeoutHeld() == 0, "conversion moved pool");
    }

    function revealAs(bytes32 job, address miner) private {
        vm.prank(miner);
        market.reveal(job, DIGEST, SALT);
    }

    function assertSponsorRefunds(bytes32 job, uint256 sponsorAmount, uint256 clientAmount) private {
        DispatEscrow escrow = market.escrow();
        vm.prank(SPONSOR);
        escrow.refund(job);
        vm.prank(client);
        escrow.refund(job);
        require(escrow.credits(SPONSOR) == sponsorAmount, "sponsor refund changed");
        require(escrow.credits(client) == clientAmount, "client refund changed");
    }

    function paySibling(MarketTypes.JobSpec memory held, bytes32 group, uint32 partition, uint256 expectedCarry)
        private
    {
        MarketTypes.JobSpec memory sibling = spec(2, LONG_LIFETIME);
        sibling.run = held.run;
        sibling.task = held.task;
        sibling.partition = partition;
        sibling.bonded = false;
        sibling.stakeMultiple = 0;
        sibling.challengeWindow = 0;
        sibling.disclosureWindow = 0;
        bytes32 job = openFunded(sibling, 1 ether + 10 wei, 0);
        require(market.getJob(job).groupId == group, "wrong sibling group");
        legacyAssign(job, FIRST_MINER);
        legacyAssign(job, SECOND_MINER);
        commit(job, FIRST_MINER);
        commit(job, SECOND_MINER);
        vm.prank(client);
        market.seal(job);
        revealAs(job, FIRST_MINER);
        revealAs(job, SECOND_MINER);
        market.accept(job, DIGEST);
        require(market.escrow().commissionRemainder(group) == expectedCarry, "sibling did not rotate carry");
    }

    function legacyAssign(bytes32 job, address miner) private {
        vm.prank(miner);
        market.claim(job);
        vm.prank(client);
        market.confirm(job, miner);
    }

    function bondJury() private {
        for (uint256 i; i < 5; ++i) {
            deposit(juror(i), SEAT_BOND);
            vm.prank(juror(i));
            stake.setJurorBond(SEAT_BOND);
        }
        vm.roll(102);
    }

    function juror(uint256 index) private pure returns (address) {
        return address(uint160(0x3000 + index));
    }

    function convict(bytes32 job) private {
        DispatJury jury = market.jury();
        uint64 drawBlock = jury.getRound(job, 0).drawBlock;
        vm.roll(drawBlock + 1);
        juryVm.setBlockhash(drawBlock, DRAW_SEED);
        jury.draw(job);
        for (uint256 i; i < 5; ++i) {
            vm.prank(juror(i));
            jury.claimSeat(job, 0);
        }
        vm.warp(jury.getRound(job, 0).claimEnd);
        jury.seatJury(job);
        require(jury.seatedCount(job, 0) == 5, "jury did not seat all five");
        for (uint256 i; i < 5; ++i) {
            bytes32 vote = jury.voteCommitment(job, 0, juror(i), OTHER, SALT);
            vm.prank(juror(i));
            jury.commitVote(job, vote);
        }
        vm.warp(jury.getRound(job, 0).commitEnd);
        for (uint256 i; i < 5; ++i) {
            vm.prank(juror(i));
            jury.revealVote(job, OTHER, SALT);
        }
        vm.warp(jury.getRound(job, 0).revealEnd);
        jury.rule(job);
        vm.warp(jury.getCase(job).appealEnd);
        jury.close(job);
        (bool isFinal, bool hasDigest, bytes32 digest,,) = jury.verdict(job);
        require(isFinal && hasDigest && digest == OTHER, "jury did not convict the disclosers");
    }
}
