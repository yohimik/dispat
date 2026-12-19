// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace} from "../src/DispatMarketplace.sol";
import {DispatBondedSettlement} from "../src/DispatBondedSettlement.sol";

interface DeployVm {
    function envAddress(string calldata name) external view returns (address);
    function startBroadcast() external;
    function stopBroadcast() external;
}

/// @notice Deploys the bonded open market in the order it needs and refuses a deployment whose wiring is wrong.
/// Forge deploys the linked DispatBondedSettlement library before the first transaction of `run`; the jury
/// follows, then the marketplace, which creates its escrow, reputation and stake vault and attaches the jury.
/// The jury and the marketplace must come from the same account: the jury accepts only a marketplace deployed in
/// a transaction of its own deployer. Run with `DISPAT_TREASURY` set:
/// `forge script script/DeployBondedMarket.s.sol:DeployBondedMarket --rpc-url <url> --broadcast`.
contract DeployBondedMarket {
    DeployVm private constant vm = DeployVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    string private constant TREASURY_VARIABLE = "DISPAT_TREASURY";

    error WiringMismatch(string what);

    /// @notice The deployed addresses and the runtime code hashes a user compares before staking.
    event BondedMarketDeployed(
        address indexed marketplace,
        address jury,
        address stake,
        address escrow,
        address settlement,
        bytes32 marketplaceCodeHash,
        bytes32 juryCodeHash,
        bytes32 stakeCodeHash,
        bytes32 settlementCodeHash
    );

    function run() external returns (DispatMarketplace marketplace) {
        address treasury = vm.envAddress(TREASURY_VARIABLE);
        vm.startBroadcast();
        DispatJury jury = new DispatJury();
        marketplace = new DispatMarketplace(treasury, jury);
        vm.stopBroadcast();
        check(marketplace, treasury);
    }

    /// @notice Deploys without broadcasting, for tests and local chains.
    function deploy(address treasury) external returns (DispatMarketplace marketplace) {
        marketplace = new DispatMarketplace(treasury, new DispatJury());
        check(marketplace, treasury);
    }

    /// @notice Refuses a marketplace whose jury, stake vault, escrow or library are not the ones it was built
    /// with, and reports the code hashes to compare with a local build.
    function check(DispatMarketplace marketplace, address treasury) public {
        DispatJury jury = marketplace.jury();
        address stake = address(marketplace.stake());
        address settlement = address(DispatBondedSettlement);
        if (jury.marketplace() != address(marketplace)) revert WiringMismatch("jury.marketplace");
        if (address(jury.stake()) != stake) revert WiringMismatch("jury.stake");
        if (marketplace.stake().jury() != address(jury)) revert WiringMismatch("stake.jury");
        if (marketplace.stake().marketplace() != address(marketplace)) revert WiringMismatch("stake.marketplace");
        if (address(jury).codehash != marketplace.stake().JURY_CODE_HASH()) revert WiringMismatch("jury code");
        if (marketplace.escrow().marketplace() != address(marketplace)) revert WiringMismatch("escrow.marketplace");
        if (marketplace.escrow().treasury() != treasury) revert WiringMismatch("escrow.treasury");
        if (marketplace.reputation().marketplace() != address(marketplace)) revert WiringMismatch("reputation");
        if (settlement.code.length == 0) revert WiringMismatch("settlement library");
        emit BondedMarketDeployed(
            address(marketplace),
            address(jury),
            stake,
            address(marketplace.escrow()),
            settlement,
            address(marketplace).codehash,
            address(jury).codehash,
            stake.codehash,
            settlement.codehash
        );
    }
}
