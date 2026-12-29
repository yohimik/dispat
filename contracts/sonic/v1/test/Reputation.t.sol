// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatReputation as Reputation} from "../src/DispatReputation.sol";
import {ReputationHistory} from "../src/DispatMiners.sol";

interface ReputationVm {
    function prank(address sender) external;
    function expectRevert(bytes4 selector) external;
    function warp(uint256 timestamp) external;
}

contract ReputationTest {
    ReputationVm private constant vm = ReputationVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    address private constant CLIENT = address(0xCAFE);
    address private constant MINER = address(0xB0B);
    address private constant PEER = address(0xA11CE);
    bytes32 private constant TASK = "run/task";
    bytes32 private constant JOB = "run/task/partition/attempt";
    Reputation private reputation;

    function setUp() public {
        reputation = new Reputation();
    }

    function testOnlyMarketplaceCanReportOutcomes() public {
        require(reputation.marketplace() == address(this));
        vm.expectRevert(Reputation.Unauthorized.selector);
        vm.prank(MINER);
        reputation.success(TASK, CLIENT, MINER, 1 ether);
        vm.expectRevert(Reputation.Unauthorized.selector);
        vm.prank(CLIENT);
        reputation.timeout(JOB, CLIENT, MINER);
        vm.expectRevert(Reputation.Unauthorized.selector);
        vm.prank(MINER);
        reputation.clientTimeout(JOB, CLIENT);
        vm.expectRevert(Reputation.Unauthorized.selector);
        vm.prank(CLIENT);
        reputation.funded(JOB, CLIENT);
        vm.expectRevert(Reputation.Unauthorized.selector);
        vm.prank(MINER);
        reputation.cancelled(JOB, CLIENT);
    }

    function testCannotScoreSelfDealingOrMissingParticipants() public {
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.success(TASK, CLIENT, CLIENT, 1 ether);
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.success(TASK, CLIENT, address(0), 1 ether);
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.timeout(JOB, CLIENT, CLIENT);
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.timeout(JOB, CLIENT, address(0));
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.timeout(bytes32(0), CLIENT, MINER);
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.clientTimeout(JOB, address(0));
    }

    function testEveryOutcomeRejectsMissingIdentity() public {
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.success(bytes32(0), CLIENT, MINER, 1 ether);
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.success(TASK, address(0), MINER, 1 ether);
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.timeout(JOB, address(0), MINER);
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.clientTimeout(bytes32(0), CLIENT);
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.funded(bytes32(0), CLIENT);
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.funded(JOB, address(0));
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.cancelled(bytes32(0), CLIENT);
        vm.expectRevert(Reputation.InvalidOutcome.selector);
        reputation.cancelled(JOB, address(0));
        require(reputation.minerScore(MINER) == 0 && reputation.clientScore(CLIENT) == 0);
    }

    function testFirstUnpaidTaskQualifiesMinerAndKeepsRolesSeparate() public {
        require(reputation.minerScore(MINER) == 0 && reputation.clientScore(CLIENT) == 0);
        reputation.success(TASK, CLIENT, MINER, 1 ether);
        reputation.success(TASK, CLIENT, MINER, 1 ether);
        reputation.success(TASK, CLIENT, PEER, 1 ether);
        require(reputation.minerScore(MINER) == 1 && reputation.minerScore(PEER) == 1);
        require(reputation.clientScore(CLIENT) == 1);
        require(reputation.clientScore(MINER) == 0 && reputation.minerScore(CLIENT) == 0);
        require(reputation.clientHistory(CLIENT).completedTasks == 1);
        require(reputation.minerHistory(MINER).completedTasks == 1);
    }

    function testFundingAndCancellationNeverBuyPoints() public {
        reputation.funded(JOB, CLIENT);
        reputation.funded(JOB, CLIENT);
        reputation.cancelled(JOB, CLIENT);
        reputation.cancelled(JOB, CLIENT);
        reputation.cancelled(TASK, CLIENT);
        reputation.funded(TASK, CLIENT);
        (uint64 funded, uint64 cancelled,) = reputation.clientActivity(CLIENT);
        require(funded == 1 && cancelled == 2);
        require(reputation.clientScore(CLIENT) == 0);
    }

    function testDailyRateLimitDoesNotCountRepeatedWorkAfterMidnight() public {
        vm.warp(1 days - 1);
        for (uint256 i = 1; i <= 7; ++i) {
            reputation.success(bytes32(i), CLIENT, MINER, 1 ether);
        }
        reputation.success(TASK, PEER, MINER, 1 ether);
        require(reputation.minerScore(MINER) == 6);
        require(reputation.clientScore(CLIENT) == 5);
        vm.warp(1 days);
        reputation.success(bytes32(uint256(7)), CLIENT, MINER, 1 ether);
        require(reputation.minerScore(MINER) == 6);
        reputation.success(bytes32(uint256(8)), CLIENT, MINER, 1 ether);
        ReputationHistory.Stats memory stats = reputation.minerHistory(MINER);
        require(stats.score == 7 && stats.distinctPeers == 2 && stats.completedTasks == 9);
        require(reputation.clientHistory(CLIENT).distinctPeers == 1);
    }

    function testHighScoresRequireIndependentCounterpartiesAndSaturate() public {
        for (uint256 i = 1; i <= 112; ++i) {
            vm.warp(i * 1 days);
            address peer = i <= 25 ? CLIENT : address(uint160(1 + i % (i <= 60 ? 2 : 5)));
            reputation.success(bytes32(i), peer, MINER, 1 ether);
            if (i == 25) require(reputation.minerScore(MINER) == 20);
            if (i == 60) require(reputation.minerScore(MINER) == 50);
        }
        require(reputation.minerScore(MINER) == 100);
        reputation.timeout(JOB, CLIENT, MINER);
        require(reputation.minerScore(MINER) == 98);
    }

    function testFuzzTimeoutsAreIdempotentAndSaturate(uint8 tasks, uint8 misses) public {
        uint256 taskCount = tasks % 6;
        uint256 missedCount = misses % 5;
        for (uint256 i = 1; i <= taskCount; ++i) {
            reputation.success(bytes32(i), CLIENT, MINER, 1 ether);
        }
        for (uint256 i = 1; i <= missedCount; ++i) {
            bytes32 job = keccak256(abi.encode(JOB, i));
            reputation.timeout(job, CLIENT, MINER);
            reputation.timeout(job, CLIENT, MINER);
        }
        require(reputation.clientScore(CLIENT) == taskCount);
        uint256 penalty = 2 * missedCount;
        uint256 expected = taskCount > penalty ? taskCount - penalty : 0;
        require(reputation.minerScore(MINER) == expected);
        require(reputation.minerHistory(MINER).timedOutAssignments == missedCount);
        reputation.clientTimeout(JOB, CLIENT);
        reputation.clientTimeout(JOB, CLIENT);
        require(reputation.clientScore(CLIENT) == (taskCount > 2 ? taskCount - 2 : 0));
        require(reputation.clientHistory(CLIENT).timedOutAssignments == 1);
        require(reputation.minerScore(MINER) == expected);
    }

    function testPointsFollowTheSettledRewardAndTheDailyPeerCap() public {
        reputation.success(keccak256("unpaid"), CLIENT, MINER, 0);
        reputation.success(keccak256("cheap"), CLIENT, MINER, 0.99 ether);
        require(reputation.minerHistory(MINER).completedTasks == 0, "work under one S is not history");
        require(reputation.minerScore(MINER) == 0 && reputation.clientScore(CLIENT) == 0);
        reputation.success(keccak256("two"), CLIENT, MINER, 2.5 ether);
        require(reputation.minerScore(MINER) == 2 && reputation.clientScore(CLIENT) == 2);
        reputation.success(keccak256("large"), CLIENT, MINER, 100 ether);
        require(reputation.minerScore(MINER) == 5, "three points at most per task, five per peer and day");
        reputation.success(keccak256("capped"), CLIENT, MINER, 100 ether);
        require(reputation.minerScore(MINER) == 5 && reputation.minerHistory(MINER).completedTasks == 3);
    }
}
