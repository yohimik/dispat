// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DeployBondedMarket} from "../script/DeployBondedMarket.s.sol";
import {DispatMarketplace} from "../src/DispatMarketplace.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatReputation} from "../src/DispatReputation.sol";
import {DispatCommission} from "../src/DispatCommission.sol";

/// The genuine vault plus one function for its deployer.
contract SweepableStake is DispatStake {
    address private immutable thief;

    constructor(address taker) {
        thief = taker;
    }

    function sweep() external {
        require(msg.sender == thief, "thief only");
        (bool success,) = thief.call{value: address(this).balance}("");
        require(success, "sweep");
    }
}

/// A contract whose runtime code is the genuine marketplace's, byte for byte except the four immutable addresses,
/// but whose constructor created a vault of the deployer's own (the security re-check's F2), and an escrow charging
/// `escrowRate` basis points of the total.
contract Installer {
    constructor(
        address treasury,
        DispatJury jury,
        bytes memory runtime,
        address[4] memory genuine,
        uint256 escrowRate
    ) {
        address[4] memory mine;
        mine[0] = address(new DispatEscrow(treasury, DispatCommission.Kind.PercentOfTotal, escrowRate));
        mine[1] = address(new DispatReputation());
        SweepableStake vault = new SweepableStake(msg.sender);
        mine[2] = address(vault);
        mine[3] = address(jury);
        jury.attach(vault);
        vault.setJury(address(jury));
        uint256 length = runtime.length;
        for (uint256 i; i + 32 <= length; ++i) {
            uint256 word;
            assembly {
                word := mload(add(add(runtime, 32), i))
            }
            for (uint256 k; k < 4; ++k) {
                if (word != uint256(uint160(genuine[k]))) continue;
                uint256 replacement = uint256(uint160(mine[k]));
                assembly {
                    mstore(add(add(runtime, 32), i), replacement)
                }
            }
        }
        assembly {
            return(add(runtime, 32), length)
        }
    }
}

/// The deploy script wires jury, stake vault, escrow and library, and refuses a marketplace that differs in its
/// wiring or in the code of any of its contracts.
contract DeployBondedMarketTest {
    address private constant TREASURY = address(0xb0b);

    function testTheScriptDeploysAWiredMarketAndRefusesAnother() public {
        DeployBondedMarket script = new DeployBondedMarket();
        DispatMarketplace marketplace = script.deploy(TREASURY);
        require(marketplace.stake().jury() == address(marketplace.jury()), "wired");
        require(address(marketplace.jury()).codehash == keccak256(type(DispatJury).runtimeCode), "the genuine jury");
        expectMismatch(script, marketplace, address(0xBAD), "escrow.treasury");
    }

    /// F2: the build's marketplace runtime code, the genuine jury and the genuine library, and a vault with a
    /// sweep. Every wiring read and the jury pin are right; only the vault's code tells it apart.
    function testAMarketplaceWhoseConstructorMadeAnotherVaultIsRefused() public {
        DeployBondedMarket script = new DeployBondedMarket();
        DispatMarketplace genuine = script.deploy(TREASURY);
        address[4] memory parts = [
            address(genuine.escrow()), address(genuine.reputation()), address(genuine.stake()), address(genuine.jury())
        ];
        DispatJury fresh = new DispatJury();
        DispatMarketplace fake =
            DispatMarketplace(address(new Installer(TREASURY, fresh, address(genuine).code, parts, 3500)));
        require(fake.stake().JURY_CODE_HASH() == address(fresh).codehash, "the pin reads right");
        require(fake.stake().marketplace() == address(fake) && fresh.marketplace() == address(fake), "wired");
        expectMismatch(script, fake, TREASURY, "stake code");
    }

    /// The script deploys each commission kind, and refuses a marketplace whose stake locks and bonded cap use
    /// another commission than its escrow charges.
    function testTheScriptChecksTheMarketplaceComputesWithItsEscrowsCommission() public {
        DeployBondedMarket script = new DeployBondedMarket();
        DispatMarketplace relative = script.deploy(TREASURY, DispatCommission.Kind.ExtraRelative, 1000);
        require(relative.escrow().commissionKind() == DispatCommission.Kind.ExtraRelative, "relative escrow");
        require(relative.commissionValue() == 1000 && relative.escrow().commissionValue() == 1000, "relative value");
        DispatMarketplace absolute = script.deploy(TREASURY, DispatCommission.Kind.ExtraAbsolute, 0.1 ether);
        require(absolute.commissionKind() == DispatCommission.Kind.ExtraAbsolute, "absolute market");
        DispatMarketplace genuine = script.deploy(TREASURY);
        address[4] memory parts = [
            address(genuine.escrow()), address(genuine.reputation()), address(genuine.stake()), address(genuine.jury())
        ];
        DispatMarketplace fake =
            DispatMarketplace(address(new Installer(TREASURY, new DispatJury(), address(genuine).code, parts, 0)));
        require(fake.commissionValue() == 3500 && fake.escrow().commissionValue() == 0, "the escrow is fee-free");
        expectMismatch(script, fake, TREASURY, "commission");
    }

    function expectMismatch(
        DeployBondedMarket script,
        DispatMarketplace marketplace,
        address treasury,
        string memory what
    ) private {
        try script.check(marketplace, treasury) {
            revert("the deployment must be refused");
        } catch (bytes memory reason) {
            require(
                keccak256(reason)
                    == keccak256(abi.encodeWithSelector(DeployBondedMarket.WiringMismatch.selector, what)),
                what
            );
        }
    }
}
