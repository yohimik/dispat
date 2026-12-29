// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {BondedBase} from "./BondedBase.sol";

contract AttemptLifecycleTest is BondedBase {
    uint256 private constant REWARD = 2 ether;
    uint64 private constant LIFETIME = 1 days;

    function setUp() public {
        deploy();
        fundStake(MINER_A, 20 ether);
        fundStake(MINER_B, 20 ether);
    }

    function testOnlyAttemptOneCanOpenWithoutAPredecessor() public {
        MarketTypes.JobSpec memory spec = offer();
        spec.attempt = 0;
        expectRefusal(spec);
        spec.attempt = 2;
        expectRefusal(spec);
        spec.attempt = 1;
        require(market.getJob(market.openJob{value: REWARD}(spec)).status == Market.Status.Open);
    }

    function testAnOpenAttemptBlocksItsSuccessor() public {
        MarketTypes.JobSpec memory spec = offer();
        market.openJob{value: REWARD}(spec);
        spec.attempt = 2;
        expectRefusal(spec);
    }

    function testAnAcceptedAttemptBlocksItsSuccessor() public {
        MarketTypes.JobSpec memory spec = offer();
        bytes32 id = challengeable(spec);
        vm.warp(market.disclosedAt(id) + spec.challengeWindow);
        market.finalize(id);
        require(market.getJob(id).status == Market.Status.Accepted);
        spec.attempt = 2;
        expectRefusal(spec);
    }

    function testAChallengeableAttemptBlocksItsSuccessor() public {
        MarketTypes.JobSpec memory spec = offer();
        challengeable(spec);
        spec.attempt = 2;
        expectRefusal(spec);
    }

    function testADisputedAttemptBlocksItsSuccessor() public {
        MarketTypes.JobSpec memory spec = offer();
        bytes32 id = challengeable(spec);
        challenge(id);
        require(market.getJob(id).status == Market.Status.Disputed);
        spec.attempt = 2;
        expectRefusal(spec);
    }

    function testASilencedAttemptBlocksItsSuccessor() public {
        MarketTypes.JobSpec memory spec = offer();
        bytes32 id = market.openJob{value: REWARD}(spec);
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, TRUE_DIGEST);
        reveal(id, MINER_A, TRUE_DIGEST);
        vm.warp(time() + spec.disclosureWindow);
        market.timeoutAssignment(id, MINER_B);
        require(market.getJob(id).status == Market.Status.Silenced);
        spec.attempt = 2;
        expectRefusal(spec);
    }

    function testACancelledAttemptAllowsOnlyTheNextAttempt() public {
        MarketTypes.JobSpec memory spec = offer();
        market.cancel(market.openJob{value: REWARD}(spec));
        expectRefusal(spec);
        spec.attempt = 3;
        expectRefusal(spec);
        spec.attempt = 2;
        require(market.getJob(market.openJob{value: REWARD}(spec)).status == Market.Status.Open);
    }

    function testAnExpiredAttemptAllowsTheNextAttempt() public {
        MarketTypes.JobSpec memory spec = offer();
        bytes32 id = market.openJob{value: REWARD}(spec);
        vm.warp(spec.expiresAt);
        market.expire(id);
        require(market.getJob(id).status == Market.Status.Expired);
        spec.expiresAt = uint64(time() + LIFETIME);
        spec.attempt = 2;
        require(market.getJob(market.openJob{value: REWARD}(spec)).status == Market.Status.Open);
    }

    function challengeable(MarketTypes.JobSpec memory spec) private returns (bytes32 id) {
        id = market.openJob{value: REWARD}(spec);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        require(market.getJob(id).status == Market.Status.Challengeable);
    }

    function offer() private returns (MarketTypes.JobSpec memory) {
        return bondedSpec(REWARD, 2, 9, 10 minutes, LIFETIME, 1 hours);
    }

    function expectRefusal(MarketTypes.JobSpec memory spec) private {
        spec.expiresAt = uint64(time() + LIFETIME);
        vm.expectRevert(Market.InvalidJob.selector);
        market.openJob{value: REWARD}(spec);
    }
}
