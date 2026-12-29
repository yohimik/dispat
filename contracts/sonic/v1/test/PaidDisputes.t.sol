// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {BondedBase} from "./BondedBase.sol";

contract PaidDisputesTest is BondedBase {
    uint256 private constant REWARD = 3 ether;
    bytes32 private constant EVIDENCE = keccak256("different delivered artifacts");

    function setUp() public {
        deploy();
    }

    function testOnlyPaidRecipientsOfThisJobCanBeDisputedAfterRefutedDisagreement() public {
        bytes32 first = openPinned(REWARD, 1, 1);
        admit(first, MINER_C);
        commit(first, MINER_C, TRUE_DIGEST);
        reveal(first, MINER_C, TRUE_DIGEST);
        market.accept(first, TRUE_DIGEST);
        uint256 thirdCredit = escrow.credits(MINER_C);
        uint8 thirdScore = market.reputation().minerScore(MINER_C);
        require(thirdCredit != 0 && thirdScore == 3, "third miner has earned credit and reputation on another job");

        bytes32 id = openPinned(REWARD, 2, 3);
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, TRUE_DIGEST);
        market.recordDisagreement(id);
        admit(id, MINER_C);
        commit(id, MINER_C, TRUE_DIGEST);
        reveal(id, MINER_C, TRUE_DIGEST);
        reveal(id, MINER_B, TRUE_DIGEST);
        reveal(id, MINER_A, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);

        require(escrow.credits(MINER_A) == 1.0725 ether && escrow.credits(MINER_B) == 0.8775 ether, "pair paid");
        require(escrow.credits(MINER_C) == thirdCredit, "trimmed rank receives nothing");
        vm.expectRevert(Verification.InvalidResult.selector);
        market.dispute(id, MINER_C, EVIDENCE);
        require(market.reputation().minerScore(MINER_C) == thirdScore, "trimmed rank keeps its score");
        require(market.reputation().minerHistory(MINER_C).timedOutAssignments == 0, "trimmed rank keeps its history");

        disputeOnce(id, MINER_A);
        disputeOnce(id, MINER_B);
        (,, uint64 disputes) = market.reputation().clientActivity(address(this));
        require(disputes == 2, "only the two paid disputes are counted");
    }

    function testExpiryThatPaysAQuorumRegistersItsRecipients() public {
        bytes32 id = openPinned(REWARD, 2, 2);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        vm.warp(market.getJob(id).spec.expiresAt);
        market.expire(id);
        require(escrow.credits(MINER_A) != 0 && escrow.credits(MINER_B) != 0, "expiry paid both miners");
        disputeOnce(id, MINER_A);
        disputeOnce(id, MINER_B);
    }

    function testAZeroRewardDoesNotCreateADisputablePayment() public {
        bytes32 id = openPinned(0, 1, 1);
        admit(id, MINER_A);
        commit(id, MINER_A, TRUE_DIGEST);
        reveal(id, MINER_A, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        require(escrow.credits(MINER_A) == 0, "unpaid rank");
        vm.expectRevert(Verification.InvalidResult.selector);
        market.dispute(id, MINER_A, EVIDENCE);
    }

    function openPinned(uint256 reward, uint8 matches, uint8 maximumMiners) private returns (bytes32) {
        MarketTypes.JobSpec memory spec = bondedSpec(reward, matches, 0, 10 minutes, 1 days, 0);
        spec.bonded = false;
        spec.disclosureWindow = 0;
        spec.maximumMiners = maximumMiners;
        return market.openJob{value: reward}(spec);
    }

    function disputeOnce(bytes32 id, address miner) private {
        uint256 credit = escrow.credits(miner);
        market.dispute(id, miner, EVIDENCE);
        vm.expectRevert(Verification.InvalidAssignment.selector);
        market.dispute(id, miner, EVIDENCE);
        require(market.reputation().minerScore(miner) == 1, "exactly two points lost");
        require(market.reputation().minerHistory(miner).timedOutAssignments == 1, "one penalty per paid miner");
        require(escrow.credits(miner) == credit, "dispute moves no money");
    }
}
