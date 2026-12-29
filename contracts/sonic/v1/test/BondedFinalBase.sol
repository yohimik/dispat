// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "../src/MarketTypes.sol";
import {BondedBase} from "./BondedBase.sol";

/// Helpers of the final security re-check's tests (verify-sol-bonded-final) on top of BondedBase: jobs opened by a
/// client other than the test contract, and miners admitted by that client.
abstract contract BondedFinalBase is BondedBase {
    function specFor(uint256 reward, uint8 matches, uint8 multiple, uint64 timeout, uint64 lifetime, uint64 window)
        internal
        returns (MarketTypes.JobSpec memory)
    {
        return MarketTypes.JobSpec(
            keccak256(abi.encode("final-run", ++jobCount)),
            keccak256("build"),
            0,
            1,
            keccak256("recipe"),
            keccak256("policy"),
            timeout,
            uint64(vm.getBlockTimestamp() + lifetime),
            0,
            matches,
            matches,
            reward,
            true,
            multiple,
            window,
            10 minutes
        );
    }

    function openAs(address client, uint256 reward, uint8 matches, uint8 multiple) internal returns (bytes32 id) {
        MarketTypes.JobSpec memory spec = specFor(reward, matches, multiple, 600, 1 days, 1 hours);
        vm.deal(client, client.balance + reward);
        vm.prank(client);
        id = market.openJob{value: reward}(spec);
    }

    function admitAs(address client, bytes32 id, address miner) internal {
        vm.prank(miner);
        market.claim(id);
        vm.prank(client);
        market.confirm(id, miner);
    }

    function challengeAs(address who, bytes32 id) internal returns (uint256 bond) {
        bond = jury.JURY_SIZE() * market.jurorFee(id);
        vm.deal(who, who.balance + bond);
        vm.prank(who);
        market.challenge{value: bond}(id);
    }

    function appealAs(address who, bytes32 id) internal returns (uint256 bond) {
        bond = jury.APPEAL_SIZE() * market.jurorFee(id);
        vm.deal(who, who.balance + bond);
        vm.prank(who);
        jury.appeal{value: bond}(id);
    }
}
