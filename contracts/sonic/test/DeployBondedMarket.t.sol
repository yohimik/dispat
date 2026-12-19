// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DeployBondedMarket} from "../script/DeployBondedMarket.s.sol";
import {DispatMarketplace} from "../src/DispatMarketplace.sol";
import {DispatJury} from "../src/DispatJury.sol";

/// The deploy script wires jury, stake vault, escrow and library, and refuses a marketplace that differs.
contract DeployBondedMarketTest {
    address private constant TREASURY = address(0xb0b);

    function testTheScriptDeploysAWiredMarketAndRefusesAnother() public {
        DeployBondedMarket script = new DeployBondedMarket();
        DispatMarketplace marketplace = script.deploy(TREASURY);
        require(marketplace.stake().jury() == address(marketplace.jury()), "wired");
        require(address(marketplace.jury()).codehash == keccak256(type(DispatJury).runtimeCode), "the genuine jury");
        try script.check(marketplace, address(0xBAD)) {
            revert("a different treasury must be refused");
        } catch (bytes memory reason) {
            require(bytes4(reason) == DeployBondedMarket.WiringMismatch.selector, "refused as a wiring mismatch");
        }
    }
}
