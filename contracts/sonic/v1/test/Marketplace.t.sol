// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatCommission} from "../src/DispatCommission.sol";

interface MarketplaceVm {
    function prank(address sender) external;
    function warp(uint256 time) external;
    function deal(address account, uint256 balance) external;
    function expectRevert(bytes4 selector) external;
}

contract MarketplaceTest {
    MarketplaceVm private constant vm = MarketplaceVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    address private constant FIRST = address(0x101);
    address private constant SECOND = address(0x102);
    address private constant THIRD = address(0x103);
    address private constant TREASURY = address(0xb0b);
    bytes32 private constant DIGEST = keccak256("accepted");
    bytes32 private constant OTHER = keccak256("other");
    bytes32 private constant SALT = keccak256("unique result nonce");
    uint256 private constant REWARD = 100 ether;
    Market private market;
    DispatEscrow private escrow;
    MarketTypes.JobSpec private spec;

    function setUp() public {
        market = new Market(TREASURY, new DispatJury(), DispatCommission.Kind.PercentOfTotal, 3500);
        escrow = market.escrow();
        spec = MarketTypes.JobSpec(
            keccak256("run"),
            keccak256("build"),
            0,
            1,
            keccak256("recipe"),
            keccak256("policy"),
            60,
            uint64(block.timestamp + 1 hours),
            0,
            2,
            3,
            REWARD,
            false,
            0,
            0,
            0
        );
    }

    function assign(bytes32 job, address miner) private {
        vm.prank(miner);
        market.claim(job);
        market.confirm(job, miner);
    }

    function commit(bytes32 job, address miner, bytes32 digest) private {
        bytes32 commitment = market.computeCommitment(job, miner, digest, SALT);
        vm.prank(miner);
        market.commitResult(job, commitment);
    }

    function reveal(bytes32 job, address miner, bytes32 digest) private {
        vm.prank(miner);
        market.reveal(job, digest, SALT);
    }

    function testFuzzTwoMatchingMinersRankByCommitmentNotClaimOrDisclosure(bool swap) public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        assign(id, FIRST);
        assign(id, SECOND);
        address first = swap ? SECOND : FIRST;
        address second = swap ? FIRST : SECOND;
        commit(id, first, DIGEST);
        commit(id, second, DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        reveal(id, first, DIGEST);
        market.seal(id);
        vm.expectRevert(Verification.InvalidResult.selector);
        reveal(id, first, OTHER);
        reveal(id, second, DIGEST);
        reveal(id, first, DIGEST);
        // A disclosed quorum is settled by anyone, a paid miner included.
        vm.prank(FIRST);
        market.accept(id, DIGEST);
        require(
            escrow.credits(first) == 35.75 ether && escrow.credits(second) == 29.25 ether
                && escrow.credits(TREASURY) == 35 ether
        );
        vm.expectRevert(Market.InvalidJob.selector);
        market.accept(id, DIGEST);
        spec.attempt = 2;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob(spec);
    }

    function testThirdMinerResolvesDisagreementWithoutLeakingPriorDigests() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        assign(id, FIRST);
        assign(id, SECOND);
        commit(id, FIRST, OTHER);
        commit(id, SECOND, DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        vm.prank(THIRD);
        market.claim(id);
        vm.expectRevert(Market.Unauthorized.selector);
        vm.prank(THIRD);
        market.recordDisagreement(id);
        market.recordDisagreement(id);
        vm.expectRevert(Market.NotReady.selector);
        market.recordDisagreement(id);
        assign(id, THIRD);
        vm.expectRevert(Market.NotReady.selector);
        market.seal(id);
        commit(id, THIRD, DIGEST);
        reveal(id, THIRD, DIGEST);
        reveal(id, SECOND, DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        market.accept(id, DIGEST);
        reveal(id, FIRST, OTHER);
        vm.expectRevert(Market.NotReady.selector);
        market.accept(id, OTHER);
        market.accept(id, DIGEST);
        require(
            escrow.credits(FIRST) == 0 && escrow.credits(SECOND) == 35.75 ether && escrow.credits(THIRD) == 29.25 ether
        );
    }

    function testThreeWayRanking() public {
        spec.matches = 3;
        bytes32 id = market.openJob{value: REWARD}(spec);
        address[3] memory miners = [SECOND, FIRST, THIRD];
        for (uint256 i; i < miners.length; ++i) {
            assign(id, miners[i]);
            commit(id, miners[i], DIGEST);
        }
        for (uint256 i; i < miners.length; ++i) {
            reveal(id, miners[i], DIGEST);
        }
        market.accept(id, DIGEST);
        require(
            escrow.credits(SECOND) == 26 ether && escrow.credits(FIRST) == 22.75 ether
                && escrow.credits(THIRD) == 16.25 ether
        );
    }

    function testConcurrentStarterPartitionsScoreOnceAndQualifyForPaidWork() public {
        spec.reward = 1 ether;
        spec.matches = 1;
        spec.maximumMiners = 1;
        MarketTypes.JobSpec[] memory specs = new MarketTypes.JobSpec[](2);
        specs[0] = spec;
        spec.partition = 1;
        specs[1] = spec;
        bytes32[] memory ids = market.openJobs{value: 2 ether}(specs);
        bytes32[] memory results = new bytes32[](2);
        for (uint256 i; i < ids.length; ++i) {
            assign(ids[i], FIRST);
            commit(ids[i], FIRST, DIGEST);
            reveal(ids[i], FIRST, DIGEST);
            results[i] = DIGEST;
        }
        market.acceptJobs(ids, results);
        require(market.reputation().minerScore(FIRST) == 1 && market.reputation().clientScore(address(this)) == 1);
        spec.task = keccak256("paid");
        spec.minimumReputation = 1;
        spec.reward = REWARD;
        bytes32 paid = market.openJob{value: REWARD}(spec);
        vm.expectRevert(Market.Ineligible.selector);
        vm.prank(SECOND);
        market.claim(paid);
        assign(paid, FIRST);
        vm.warp(market.getAssignment(paid, FIRST).deadline);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        vm.prank(FIRST);
        market.commitResult(paid, OTHER);
        market.timeoutAssignment(paid, FIRST);
        require(
            market.reputation().minerScore(FIRST) == 0
                && market.reputation().minerHistory(FIRST).timedOutAssignments == 1
        );
        market.cancel(paid);
    }

    function testReservationCannotSuppressAnotherMinerOrBeConfirmedAfterExpiry() public {
        bytes32 id = market.openJob(spec);
        vm.expectRevert(Market.Unfunded.selector);
        vm.prank(FIRST);
        market.claim(id);
        escrow.fund{value: REWARD}(id);
        vm.expectRevert(Market.Ineligible.selector);
        market.claim(id);
        vm.prank(FIRST);
        market.claim(id);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        vm.prank(FIRST);
        market.claim(id);
        vm.prank(FIRST);
        market.releaseClaim(id);
        vm.prank(FIRST);
        market.claim(id);
        vm.warp(market.getAssignment(id, FIRST).deadline);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        market.confirm(id, FIRST);
        assign(id, SECOND);
        vm.expectRevert(Market.NotReady.selector);
        market.cancel(id);
        vm.expectRevert(Market.NotReady.selector);
        market.timeoutAssignment(id, SECOND);
        vm.warp(market.getAssignment(id, SECOND).deadline);
        market.timeoutAssignment(id, SECOND);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        vm.prank(SECOND);
        market.claim(id);
        market.cancel(id);
        escrow.refund(id);
        require(escrow.credits(address(this)) == REWARD);
        spec.attempt = 2;
        bytes32 retry = market.openJob(spec);
        require(retry != id);
    }

    function testExpiryPaysADisclosedQuorumTheClientWithheld() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        assign(id, FIRST);
        assign(id, SECOND);
        commit(id, FIRST, DIGEST);
        commit(id, SECOND, DIGEST);
        vm.warp(spec.expiresAt - 120);
        reveal(id, FIRST, DIGEST);
        reveal(id, SECOND, DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        market.expire(id);
        vm.warp(spec.expiresAt);
        vm.prank(THIRD);
        market.expire(id);
        require(market.getJob(id).status == Market.Status.Accepted, "expiry settles the quorum");
        require(escrow.credits(FIRST) == 35.75 ether && escrow.credits(SECOND) == 29.25 ether);
        require(escrow.credits(TREASURY) == 35 ether, "the commission is not voluntary");
        require(market.reputation().clientHistory(address(this)).timedOutAssignments == 0);
        vm.expectRevert(DispatEscrow.InvalidJob.selector);
        escrow.refund(id);
    }

    function testClientDisputesAPaidMinerOnceWithinTheWindow() public {
        spec.maximumMiners = 2;
        bytes32 id = market.openJob{value: REWARD}(spec);
        assign(id, FIRST);
        assign(id, SECOND);
        commit(id, FIRST, DIGEST);
        commit(id, SECOND, DIGEST);
        reveal(id, FIRST, DIGEST);
        reveal(id, SECOND, DIGEST);
        vm.expectRevert(Market.NotReady.selector);
        market.dispute(id, FIRST, OTHER);
        vm.prank(THIRD);
        market.accept(id, DIGEST);
        vm.expectRevert(Market.Unauthorized.selector);
        vm.prank(SECOND);
        market.dispute(id, FIRST, OTHER);
        vm.expectRevert(Verification.InvalidResult.selector);
        market.dispute(id, FIRST, bytes32(0));
        vm.expectRevert(Verification.InvalidResult.selector);
        market.dispute(id, THIRD, OTHER);
        market.dispute(id, FIRST, OTHER);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        market.dispute(id, FIRST, OTHER);
        require(market.reputation().minerHistory(FIRST).timedOutAssignments == 1, "a disputed miner loses points");
        (,, uint64 disputes) = market.reputation().clientActivity(address(this));
        require(disputes == 1, "disputes are counted against the client");
        require(escrow.credits(FIRST) == 35.75 ether, "a dispute moves no money");
        vm.warp(market.settledAt(id) + market.DISPUTE_SECONDS());
        vm.expectRevert(Market.NotReady.selector);
        market.dispute(id, SECOND, OTHER);
    }

    function testNoRevealPenalizesLateMinerOnly() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        assign(id, FIRST);
        assign(id, SECOND);
        commit(id, FIRST, DIGEST);
        commit(id, SECOND, DIGEST);
        market.seal(id);
        reveal(id, FIRST, DIGEST);
        vm.warp(spec.expiresAt - 60);
        vm.expectRevert(Market.NotReady.selector);
        reveal(id, SECOND, DIGEST);
        vm.warp(spec.expiresAt);
        market.expire(id);
        require(market.reputation().minerHistory(SECOND).timedOutAssignments == 1);
        require(market.reputation().minerHistory(FIRST).timedOutAssignments == 0);
        require(market.reputation().clientHistory(address(this)).timedOutAssignments == 0);
    }

    function testRejectInvalidJobAndPartialBatch() public {
        MarketTypes.JobSpec[] memory specs = new MarketTypes.JobSpec[](1);
        specs[0] = spec;
        vm.expectRevert(Market.Unfunded.selector);
        market.openJobs(specs);
        spec.reward = 31;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob(spec);
        spec.reward = 0;
        spec.maximumMiners = 4;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob(spec);
        spec.maximumMiners = 3;
        spec.timeout = spec.expiresAt;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob(spec);
    }

    function testRejectMalformedOffersAndBatchOverpayments() public {
        MarketTypes.JobSpec[] memory jobs = new MarketTypes.JobSpec[](0);
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJobs(jobs);
        vm.expectRevert(Market.InvalidJob.selector);
        market.acceptJobs(new bytes32[](0), new bytes32[](0));
        jobs = new MarketTypes.JobSpec[](1);
        jobs[0] = spec;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJobs{value: REWARD + 1}(jobs);
        spec.matches = 1;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob(spec);
        spec.minimumReputation = 101;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob(spec);
        spec.policy = bytes32(0);
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob(spec);
    }

    function testUnauthorizedActionsCannotChangeReservationsOrFunds() public {
        bytes32 job = market.openJob{value: REWARD}(spec);
        vm.prank(FIRST);
        market.claim(job);
        vm.prank(FIRST);
        market.releaseClaim(job);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        market.releaseClaim(job);
        vm.expectRevert(Market.Unauthorized.selector);
        vm.prank(SECOND);
        market.confirm(job, FIRST);
        vm.expectRevert(Market.Unauthorized.selector);
        vm.prank(FIRST);
        market.cancel(job);
        vm.expectRevert(Market.Unauthorized.selector);
        vm.prank(FIRST);
        market.seal(job);
        vm.warp(spec.expiresAt - 1);
        vm.expectRevert(Market.NotReady.selector);
        vm.prank(THIRD);
        market.claim(job);
    }

    function testMaximumAdmissionAndDisclosureBounds() public {
        spec.maximumMiners = 2;
        bytes32 job = market.openJob{value: REWARD}(spec);
        assign(job, FIRST);
        assign(job, SECOND);
        vm.expectRevert(Market.NotReady.selector);
        vm.prank(THIRD);
        market.claim(job);
        vm.expectRevert(Verification.InvalidResult.selector);
        vm.prank(FIRST);
        market.commitResult(job, bytes32(0));
        vm.expectRevert(Verification.InvalidResult.selector);
        market.accept(job, bytes32(0));
        vm.expectRevert(Verification.InvalidAssignment.selector);
        market.timeoutAssignment(job, THIRD);
        commit(job, FIRST, DIGEST);
        commit(job, SECOND, DIGEST);
        reveal(job, SECOND, DIGEST);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        reveal(job, SECOND, DIGEST);
        reveal(job, FIRST, DIGEST);
        market.accept(job, DIGEST);
    }

    function testRejectedThirdClaimCannotAlterSealedDispute() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        require(market.getJob(id).client == address(this));
        assign(id, FIRST);
        assign(id, SECOND);
        commit(id, FIRST, DIGEST);
        commit(id, SECOND, OTHER);
        market.seal(id);
        (address[] memory active, address[] memory order, bool closed) = market.getRound(id);
        require(active.length == 2 && order[0] == FIRST && closed);
        vm.expectRevert(Market.NotReady.selector);
        vm.prank(THIRD);
        market.claim(id);
        reveal(id, FIRST, DIGEST);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        market.timeoutAssignment(id, FIRST);
        reveal(id, SECOND, OTHER);
        vm.warp(spec.expiresAt);
        market.expire(id);
        require(market.getJob(id).status == Market.Status.Expired);
    }

    function testExcusedFailureIsNeutralAndUnexcusedFailureTimesOut() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        assign(id, FIRST);
        assign(id, SECOND);
        vm.expectRevert(Verification.InvalidResult.selector);
        vm.prank(FIRST);
        market.reportFailure(id, bytes32(0));
        vm.prank(FIRST);
        market.reportFailure(id, OTHER);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        vm.prank(FIRST);
        market.reportFailure(id, OTHER);
        vm.expectRevert(Market.NotReady.selector);
        vm.prank(FIRST);
        market.claim(id);
        require(market.getAssignment(id, FIRST).commitment == OTHER, "evidence recorded");
        vm.prank(SECOND);
        market.reportFailure(id, OTHER);
        vm.expectRevert(Market.Unauthorized.selector);
        vm.prank(SECOND);
        market.excuseFailure(id, FIRST);
        // A reported failure keeps its slot until the client verifies the evidence.
        vm.expectRevert(Market.NotReady.selector);
        market.cancel(id);
        market.excuseFailure(id, FIRST);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        market.excuseFailure(id, FIRST);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        market.timeoutAssignment(id, FIRST);
        uint64 deadline = market.getAssignment(id, SECOND).deadline;
        vm.warp(deadline - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.timeoutAssignment(id, SECOND);
        vm.warp(deadline);
        vm.prank(THIRD);
        market.timeoutAssignment(id, SECOND);
        require(market.reputation().minerHistory(FIRST).timedOutAssignments == 0, "excused failure is neutral");
        require(market.reputation().minerHistory(SECOND).timedOutAssignments == 1, "unexcused failure costs points");
        market.cancel(id);
        escrow.refund(id);
        require(escrow.credits(address(this)) == REWARD && escrow.credits(FIRST) == 0);
    }

    function testSilentCommitterDelaysAQuorumByOneDisclosureWindowOnly() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        assign(id, FIRST);
        assign(id, SECOND);
        commit(id, FIRST, DIGEST);
        commit(id, SECOND, DIGEST);
        market.recordDisagreement(id);
        assign(id, THIRD);
        commit(id, THIRD, DIGEST);
        require(market.isDisclosable(id), "every slot committed");
        reveal(id, FIRST, DIGEST);
        reveal(id, THIRD, DIGEST);
        uint256 closedAt = block.timestamp;
        require(!market.isAcceptable(id, DIGEST), "the earlier committer keeps one window to disclose");
        vm.expectRevert(Market.NotReady.selector);
        market.accept(id, DIGEST);
        vm.warp(closedAt + market.DISCLOSURE_SECONDS() - 1);
        vm.expectRevert(Market.NotReady.selector);
        market.timeoutAssignment(id, SECOND);
        vm.warp(closedAt + market.DISCLOSURE_SECONDS());
        require(market.isAcceptable(id, DIGEST) && !market.isAcceptable(id, OTHER));
        market.accept(id, DIGEST);
        require(escrow.credits(FIRST) == 35.75 ether && escrow.credits(THIRD) == 29.25 ether, "quorum paid");
        require(escrow.credits(SECOND) == 0 && escrow.credits(TREASURY) == 35 ether);
        require(market.reputation().minerHistory(SECOND).timedOutAssignments == 1, "only the silent miner pays");
        require(market.reputation().clientHistory(address(this)).timedOutAssignments == 0);
    }

    function testOutvotedRevealDoesNotDelayAQuorumAndCostsItsMiner() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        assign(id, FIRST);
        assign(id, THIRD);
        commit(id, FIRST, DIGEST);
        commit(id, THIRD, OTHER);
        market.recordDisagreement(id);
        assign(id, SECOND);
        commit(id, SECOND, DIGEST);
        reveal(id, THIRD, OTHER);
        reveal(id, FIRST, DIGEST);
        reveal(id, SECOND, DIGEST);
        require(market.isAcceptable(id, DIGEST) && !market.isAcceptable(id, OTHER));
        market.accept(id, DIGEST);
        require(escrow.credits(FIRST) == 35.75 ether && escrow.credits(SECOND) == 29.25 ether);
        require(market.reputation().minerHistory(THIRD).timedOutAssignments == 1, "an outvoted result costs points");
        require(market.reputation().minerHistory(FIRST).timedOutAssignments == 0);
    }

    function testMinersThatDiscloseInTheForcedWindowAreNotPenalisedForASilentClient() public {
        spec.reward = 0;
        bytes32 id = market.openJob(spec);
        assign(id, FIRST);
        assign(id, SECOND);
        commit(id, FIRST, DIGEST);
        commit(id, SECOND, DIGEST);
        require(!market.isDisclosable(id), "two of three slots committed and no seal");
        vm.warp(spec.expiresAt - 120);
        require(market.isDisclosable(id));
        reveal(id, FIRST, DIGEST);
        reveal(id, SECOND, DIGEST);
        vm.warp(spec.expiresAt - 60);
        require(!market.isDisclosable(id), "the final minute belongs to acceptance");
        vm.warp(spec.expiresAt);
        market.expire(id);
        require(market.getJob(id).status == Market.Status.Accepted, "a silent client cannot keep the result unpaid");
        require(market.reputation().minerHistory(FIRST).timedOutAssignments == 0);
        require(market.reputation().minerHistory(SECOND).timedOutAssignments == 0);
    }

    function testTimeoutAndLifetimeAreBounded() public {
        spec.timeout = market.MAXIMUM_TIMEOUT_SECONDS() + 1;
        spec.expiresAt = uint64(block.timestamp + 3 days);
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob(spec);
        spec.timeout = market.MAXIMUM_TIMEOUT_SECONDS();
        market.openJob(spec);
        spec.attempt = 2;
        spec.timeout = 60;
        spec.expiresAt = uint64(block.timestamp + market.MAXIMUM_LIFETIME_SECONDS() + 1);
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob(spec);
        spec.expiresAt = uint64(block.timestamp + 1 hours) * 1000;
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob(spec);
        spec.partition = 1;
        spec.attempt = 1;
        spec.expiresAt = uint64(block.timestamp + market.MAXIMUM_LIFETIME_SECONDS());
        market.openJob(spec);
    }

    function testSponsorsWithdrawWhileNoMinerHoldsASlot() public {
        address sponsor = address(0x501);
        bytes32 id = market.openJob{value: REWARD - 1 ether}(spec);
        vm.deal(sponsor, 1 ether);
        vm.prank(sponsor);
        escrow.fund{value: 1 ether}(id);
        vm.prank(FIRST);
        market.claim(id);
        vm.prank(sponsor);
        market.withdrawFunding(id);
        require(escrow.credits(sponsor) == 1 ether && !escrow.isFunded(id), "sponsor left an unstarted offer");
        vm.expectRevert(Market.Unfunded.selector);
        market.confirm(id, FIRST);
        vm.expectRevert(DispatEscrow.NoCredit.selector);
        vm.prank(sponsor);
        market.withdrawFunding(id);
        escrow.fund{value: 1 ether}(id);
        market.confirm(id, FIRST);
        vm.expectRevert(Market.NotReady.selector);
        market.withdrawFunding(id);
    }

    function testFalseDisagreementPaysOnlyTheFirstCommittersAndCostsTheClient() public {
        bytes32 id = market.openJob{value: REWARD}(spec);
        assign(id, FIRST);
        assign(id, SECOND);
        commit(id, FIRST, DIGEST);
        commit(id, SECOND, DIGEST);
        market.recordDisagreement(id);
        address ownWallet = address(0xC11E);
        assign(id, ownWallet);
        commit(id, ownWallet, DIGEST);
        reveal(id, FIRST, DIGEST);
        reveal(id, SECOND, DIGEST);
        reveal(id, ownWallet, DIGEST);
        market.accept(id, DIGEST);
        require(escrow.credits(FIRST) == 35.75 ether && escrow.credits(SECOND) == 29.25 ether, "pair split kept");
        require(escrow.credits(ownWallet) == 0, "the wallet admitted on a false claim recovers nothing");
        require(market.reputation().clientHistory(address(this)).timedOutAssignments == 1, "the claim costs the client");
        require(market.reputation().minerHistory(ownWallet).timedOutAssignments == 0);
    }

    function testSponsorOfAJobCannotMineIt() public {
        address sponsor = address(0x501);
        bytes32 id = market.openJob{value: REWARD - 1 ether}(spec);
        vm.deal(sponsor, 1 ether);
        vm.prank(sponsor);
        escrow.fund{value: 1 ether}(id);
        vm.expectRevert(Market.Ineligible.selector);
        vm.prank(sponsor);
        market.claim(id);
    }
}
