// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {BondedBase} from "./BondedBase.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";

interface SponsorHistoryVm {
    function revertToState(uint256 snapshot) external returns (bool);
}

contract BondedSponsorHistoryTest is BondedBase {
    SponsorHistoryVm private constant stateVm =
        SponsorHistoryVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint256 private constant REWARD = 20 ether;
    uint256 private constant CLIENT_CONTRIBUTION = 3 ether;
    uint256 private constant SPONSOR_CONTRIBUTION = REWARD - CLIENT_CONTRIBUTION;
    uint256 private constant CHALLENGE_BOND = 5 ether;
    uint256 private constant STRANGER_CREDIT = 2 * CHALLENGE_BOND;
    address private constant SECOND_WALLET = address(0x5151);
    bytes32 private constant DRAW_SEED = keccak256("sponsor history jury");

    enum RefundOrder {
        BeforeChallenge,
        BeforeResolution,
        AfterResolution
    }

    function setUp() external {
        deploy();
        addHonestJurors(20, 12 ether);
        fundStake(MINER_A, 100 ether);
        fundStake(MINER_B, 100 ether);
    }

    function testSponsorReceivesTwentyTwoInAllThreeRefundOrders() external {
        bytes32 job = openSponsored(CHALLENGER, CLIENT_CONTRIBUTION);
        holdCompensation(job);
        uint256 snapshot = vm.snapshotState();
        uint256 beforeChallenge = runRefundOrder(job, RefundOrder.BeforeChallenge);
        require(stateVm.revertToState(snapshot), "restore before second order");
        uint256 beforeResolution = runRefundOrder(job, RefundOrder.BeforeResolution);
        require(stateVm.revertToState(snapshot), "restore before third order");
        uint256 afterResolution = runRefundOrder(job, RefundOrder.AfterResolution);
        require(vm.revertToStateAndDelete(snapshot), "restore after all orders");

        require(beforeChallenge == 22 ether, "refund before challenge earned a bounty");
        require(beforeResolution == 22 ether, "refund before resolution earned a bounty");
        require(afterResolution == 22 ether, "refund after resolution changed gross credit");
    }

    function testStrangerCreditIsScopedToTheAddressAndJob() external {
        bytes32 otherJob = openSponsored(OUTSIDER, CLIENT_CONTRIBUTION);
        bytes32 job = openSponsored(CHALLENGER, CLIENT_CONTRIBUTION);
        vm.prank(CHALLENGER);
        (bool fundedSecondWallet,) = payable(SECOND_WALLET).call{value: CHALLENGE_BOND}("");
        require(fundedSecondWallet && SECOND_WALLET.balance == CHALLENGE_BOND, "second wallet funding failed");
        holdCompensation(job);
        uint256 snapshot = vm.snapshotState();

        challengeAndConvict(job, SECOND_WALLET);
        require(stake.credits(SECOND_WALLET) == STRANGER_CREDIT, "second address lost its bounty");
        require(stake.credits(CHALLENGER) == 0, "second address paid the contributor");
        assertVaults();
        require(vm.revertToStateAndDelete(snapshot), "restore for other-job sponsor");

        challengeAndConvict(job, OUTSIDER);
        require(stake.credits(OUTSIDER) == STRANGER_CREDIT, "other job's sponsor lost its bounty");
        require(escrow.contributions(otherJob, OUTSIDER) == SPONSOR_CONTRIBUTION, "other job's contribution changed");
        require(escrow.isFunded(otherJob), "other job lost funding");
        assertVaults();
    }

    function testSponsorKeepsClassificationAfterWithdrawingBeforeExecution() external {
        bytes32 job = openSponsored(CHALLENGER, CLIENT_CONTRIBUTION);
        vm.prank(CHALLENGER);
        market.withdrawFunding(job);
        require(escrow.contributions(job, CHALLENGER) == 0 && !escrow.isFunded(job), "contribution was not released");
        require(escrow.credits(CHALLENGER) == SPONSOR_CONTRIBUTION, "wrong funding refund");
        uint256 balance = CHALLENGER.balance;
        vm.prank(CHALLENGER);
        escrow.withdraw(payable(CHALLENGER));
        require(CHALLENGER.balance == balance + SPONSOR_CONTRIBUTION, "sponsor did not withdraw refund");
        require(escrow.credits(CHALLENGER) == 0, "refund credit remains");
        escrow.fund{value: SPONSOR_CONTRIBUTION}(job);
        require(escrow.isFunded(job) && escrow.contributions(job, CHALLENGER) == 0, "unexpected replacement funding");
        holdCompensation(job);

        challengeAndConvict(job, CHALLENGER);
        require(stake.credits(CHALLENGER) == CHALLENGE_BOND, "former sponsor earned a bounty");
        require(escrow.credits(CHALLENGER) == 0, "former sponsor received a second refund");
        assertVaults();
    }

    function testClientWithoutAnyContributionReceivesOnlyItsBond() external {
        bytes32 job = openSponsored(CHALLENGER, 0);
        require(escrow.contributions(job, address(this)) == 0, "client contributed funding");
        holdCompensation(job);
        challengeAndConvict(job, address(this));
        require(stake.credits(address(this)) == CHALLENGE_BOND, "client without contributions earned a bounty");
        require(escrow.credits(address(this)) == 0, "unfunded client received a refund");
        assertVaults();
    }

    function openSponsored(address sponsor, uint256 clientContribution) private returns (bytes32 job) {
        job = market.openJob{value: clientContribution}(bondedSpec(REWARD, 2, 5, 120, 1256, 1 hours));
        uint256 contribution = REWARD - clientContribution;
        vm.deal(sponsor, sponsor.balance + contribution + CHALLENGE_BOND);
        vm.prank(sponsor);
        escrow.fund{value: contribution}(job);
        require(escrow.isFunded(job), "fixture did not fund job");
    }

    function holdCompensation(bytes32 job) private {
        admit(job, MINER_A);
        admit(job, MINER_B);
        commit(job, MINER_A, TRUE_DIGEST);
        commit(job, MINER_B, TRUE_DIGEST);
        reveal(job, MINER_A, TRUE_DIGEST);
        vm.warp(time() + market.getJob(job).spec.disclosureWindow + 10);
        market.timeoutAssignment(job, MINER_B);
        require(market.getJob(job).status == Market.Status.Silenced, "fixture did not enter the hold");
    }

    function runRefundOrder(bytes32 job, RefundOrder order) private returns (uint256 grossCredit) {
        require(escrow.contributions(job, CHALLENGER) == SPONSOR_CONTRIBUTION, "contribution differs from snapshot");
        if (order == RefundOrder.BeforeChallenge) refund(job);
        postChallenge(job, CHALLENGER);
        if (order == RefundOrder.BeforeResolution) refund(job);
        convict(job);
        if (order == RefundOrder.AfterResolution) refund(job);
        require(escrow.credits(CHALLENGER) == SPONSOR_CONTRIBUTION, "sponsor lost its escrow refund");
        grossCredit = escrow.credits(CHALLENGER) + stake.credits(CHALLENGER);
        assertVaults();
    }

    function refund(bytes32 job) private {
        vm.prank(CHALLENGER);
        escrow.refund(job);
        require(escrow.contributions(job, CHALLENGER) == 0, "refund left active contribution");
    }

    function challengeAndConvict(bytes32 job, address challenger) private {
        postChallenge(job, challenger);
        convict(job);
    }

    function postChallenge(bytes32 job, address challenger) private {
        require(jury.JURY_SIZE() * market.jurorFee(job) == CHALLENGE_BOND, "wrong challenge bond fixture");
        vm.prank(challenger);
        market.challenge{value: CHALLENGE_BOND}(job);
        require(market.challengers(job) == challenger, "wrong recorded challenger");
    }

    function convict(bytes32 job) private {
        uint256 seats = jury.JURY_SIZE();
        require(seat(job, 0, DRAW_SEED).length == seats, "incomplete jury");
        voteAndRule(job, 0, uniform(seats, GARBAGE));
        closeAndResolve(job);
        require(market.getJob(job).status == Market.Status.Expired, "conviction did not end the hold");
    }
}
