// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatReputation} from "../src/DispatReputation.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {BondedFinalBase} from "./BondedFinalBase.sol";
import {DispatCommission} from "../src/DispatCommission.sol";

/// The genuine vault plus one function for its deployer.
contract BondedFinalSweepableStake is DispatStake {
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

/// Deploys a contract whose runtime code is the genuine marketplace's, byte for byte except the four immutable
/// addresses, but whose constructor created a vault of the deployer's own.
contract BondedFinalInstaller {
    constructor(address treasury, DispatJury jury, bytes memory runtime, address[4] memory genuine) {
        address[4] memory mine;
        mine[0] = address(new DispatEscrow(treasury, DispatCommission.Kind.PercentOfTotal, 3500));
        mine[1] = address(new DispatReputation());
        BondedFinalSweepableStake vault = new BondedFinalSweepableStake(msg.sender);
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

/// The final security re-check's deployment tests (verify-sol-bonded-final, FinalDeploy, F2), stated as what the
/// chain itself can and cannot tell about a deployment. The vault, escrow and reputation are created by the
/// marketplace's constructor and nothing on chain pins their code, so a rogue vault behind a marketplace with the
/// build's runtime code passes every on-chain reading. What catches it is the off-chain `verify-deployment`, which
/// compares each contract's runtime code, immutables masked, with the build; this file shows that comparison tells
/// the two vaults apart and claims nothing about any on-chain check. It does not call the deploy script's `check`.
contract BondedFinalDeployTest is BondedFinalBase {
    address private constant THIEF = address(0x7417EF);
    address private constant STAKER = address(0x57A4E);

    function setUp() public {
        deploy();
    }

    /// keccak256 of `code` with every 32-byte word equal to one of `words` (an immutable address) set to zero.
    function maskedHash(bytes memory code, address[] memory words) private pure returns (bytes32) {
        uint256 replaced;
        for (uint256 i; i + 32 <= code.length; ++i) {
            uint256 word;
            assembly {
                word := mload(add(add(code, 32), i))
            }
            for (uint256 k; k < words.length; ++k) {
                if (word != uint256(uint160(words[k]))) continue;
                ++replaced;
                assembly {
                    mstore(add(add(code, 32), i), 0)
                }
            }
        }
        require(replaced >= words.length, "immutables found");
        return keccak256(code);
    }

    function marketplaceHash(Market m) private view returns (bytes32) {
        address[] memory parts = new address[](4);
        parts[0] = address(m.escrow());
        parts[1] = address(m.reputation());
        parts[2] = address(m.stake());
        parts[3] = address(m.jury());
        return maskedHash(address(m).code, parts);
    }

    function vaultHash(DispatStake vault) private view returns (bytes32) {
        address[] memory parts = new address[](1);
        parts[0] = vault.marketplace();
        return maskedHash(address(vault).code, parts);
    }

    /// F2: a deployment passes every reading the chain offers (the marketplace's runtime code equals the build's with
    /// immutables masked, the library is the build's, the wiring reads right, the jury is the genuine one and the
    /// vault reports the genuine pin), and its vault still belongs to the deployer. Only the vault's own code tells
    /// it apart, which is the comparison the off-chain `verify-deployment` makes and nothing on chain makes.
    function testF2_OnChainReadingsCannotTellADeployersOwnVaultOnlyItsCodeComparedWithTheBuildCan() public {
        address[4] memory genuine =
            [address(market.escrow()), address(market.reputation()), address(market.stake()), address(market.jury())];
        vm.prank(THIEF, THIEF);
        DispatJury fresh = new DispatJury();
        bytes memory runtime = address(market).code;
        vm.prank(THIEF, THIEF);
        Market fake = Market(address(new BondedFinalInstaller(TREASURY, fresh, runtime, genuine)));
        DispatStake vault = fake.stake();
        require(marketplaceHash(fake) == marketplaceHash(market), "runtime code equal to the genuine marketplace's");
        require(vault.marketplace() == address(fake) && fresh.marketplace() == address(fake), "both name the market");
        require(vault.jury() == address(fresh) && address(fresh.stake()) == address(vault), "jury and vault wired");
        require(fake.escrow().treasury() == TREASURY && fake.escrow().marketplace() == address(fake), "escrow");
        require(address(fresh).codehash == vault.JURY_CODE_HASH(), "pin as the vault reports it");
        require(address(fresh).codehash == keccak256(type(DispatJury).runtimeCode), "the build's jury");
        vm.deal(STAKER, 100 ether);
        vm.startPrank(STAKER);
        vault.deposit{value: 100 ether}();
        vault.setJurorBond(50 ether);
        vm.stopPrank();
        vm.prank(THIEF);
        BondedFinalSweepableStake(address(vault)).sweep();
        require(THIEF.balance == 100 ether && address(vault).balance == 0, "the deployer took every stake");
        // The off-chain comparison, with a second genuine deployment standing in for the build: genuine vaults are
        // equal once their one immutable is masked, the rogue one is not.
        vm.prank(OUTSIDER, OUTSIDER);
        DispatJury otherJury = new DispatJury();
        vm.prank(OUTSIDER, OUTSIDER);
        Market other = new Market(TREASURY, otherJury, DispatCommission.Kind.PercentOfTotal, 3500);
        require(vaultHash(other.stake()) == vaultHash(market.stake()), "genuine vaults agree with masked immutables");
        require(vaultHash(vault) != vaultHash(market.stake()), "the rogue vault's code differs from the build's");
    }

    /// The jury's runtime code holds no deployment-specific word: two juries from different deployers hash alike,
    /// and the pinned constant is that hash.
    function testM5_TheJurysCodeHashIsTheSameForEveryDeployer() public {
        vm.prank(address(0xA1), address(0xA1));
        DispatJury a = new DispatJury();
        vm.prank(address(0xB2), address(0xB2));
        DispatJury b = new DispatJury();
        require(address(a).codehash == address(b).codehash, "same code");
        require(address(a).codehash == stake.JURY_CODE_HASH(), "the pin");
    }

    /// A marketplace cannot attach a jury that another marketplace already holds, nor a second time.
    function testM5_AJuryAttachesOnceAndAVaultTakesOneJury() public {
        DispatJury taken = market.jury();
        vm.expectRevert(DispatJury.Unauthorized.selector);
        new Market(TREASURY, taken, DispatCommission.Kind.PercentOfTotal, 3500);
        vm.prank(address(market));
        vm.expectRevert(DispatStake.Unauthorized.selector);
        stake.setJury(address(taken));
        vm.expectRevert(DispatStake.Unauthorized.selector);
        stake.setJury(address(taken));
    }
}
