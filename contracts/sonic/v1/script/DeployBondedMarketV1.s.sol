// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatBondedSettlement as Settlement} from "../src/DispatBondedSettlement.sol";
import {DispatCommission as Commission} from "../src/DispatCommission.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplaceV1 as Market} from "../src/v1/DispatMarketplaceV1.sol";
import {DispatBondedAdmissionV1 as Admission} from "../src/v1/DispatBondedAdmissionV1.sol";
import {DispatTimeoutChargeV1 as Charge} from "../src/v1/DispatTimeoutChargeV1.sol";

interface NativeV1DeployScriptVm {
    function startBroadcast(address deployer) external;
    function stopBroadcast() external;
}

/// @notice Native V1 deployment script with explicit terms and three explicit linked runtime hashes.
/// @dev Forge simulations use the standard V1 build and its linked libraries. The jury and marketplace
/// creations use the same transaction origin required by the byte-pinned jury.
contract DeployBondedMarketV1 {
    NativeV1DeployScriptVm private constant vm =
        NativeV1DeployScriptVm(address(uint160(uint256(keccak256("hevm cheat code")))));

    struct Terms {
        address treasury;
        Commission.Kind commissionKind;
        uint256 commissionValue;
        uint16 chargeBps;
        uint16 committerShareBps;
        Admission.Timing timing;
    }

    struct LibraryHashes {
        bytes32 settlement;
        bytes32 admission;
        bytes32 timeoutCharge;
    }

    error InvalidDeployer(address deployer);
    error LibraryMismatch(address libraryAddress);
    error DeploymentMismatch(string field);

    event NativeV1Checked(
        address indexed marketplace,
        address jury,
        address stake,
        address escrow,
        address reputation,
        address settlement,
        address admission,
        address timeoutCharge,
        bytes32 terms
    );

    /// @notice Inspect the links in the offline simulation before supplying the independently checked hashes.
    function linkedLibraries() external view returns (address[3] memory linked, LibraryHashes memory hashes) {
        linked = [address(Settlement), address(Admission), address(Charge)];
        hashes = LibraryHashes(linked[0].codehash, linked[1].codehash, linked[2].codehash);
    }

    /// @dev The pinned Jury records tx.origin at creation and checks it on attachment. Use the same
    /// ordinary transaction sender for both recorded creations. Check the exact address Forge will use.
    function run(address deployer, Terms calldata terms, LibraryHashes calldata hashes)
        external
        returns (Market market)
    {
        if (deployer == address(0) || deployer.code.length != 0) revert InvalidDeployer(deployer);
        checkLibraries(hashes);
        vm.startBroadcast(deployer);
        market = createMarket(terms);
        vm.stopBroadcast();
        check(market, terms);
    }

    /// @notice Deploy and check the same build inside a disposable test transaction.
    function deploy(Terms calldata terms, LibraryHashes calldata hashes) external returns (Market market) {
        checkLibraries(hashes);
        market = createMarket(terms);
        check(market, terms);
    }

    function createMarket(Terms calldata terms) private returns (Market) {
        return new Market(
            terms.treasury,
            new DispatJury(),
            terms.commissionKind,
            terms.commissionValue,
            terms.chargeBps,
            terms.committerShareBps,
            terms.timing
        );
    }

    function checkLibraries(LibraryHashes calldata hashes) private view {
        checkLibrary(address(Settlement), hashes.settlement);
        checkLibrary(address(Admission), hashes.admission);
        checkLibrary(address(Charge), hashes.timeoutCharge);
    }

    function report(Market market) private {
        emit NativeV1Checked(
            address(market),
            address(market.jury()),
            address(market.stake()),
            address(market.escrow()),
            address(market.reputation()),
            address(Settlement),
            address(Admission),
            address(Charge),
            market.bondedTerms()
        );
    }

    function checkLibrary(address linked, bytes32 expected) private view {
        if (linked.code.length == 0 || linked.codehash != expected) revert LibraryMismatch(linked);
    }

    function check(Market market, Terms calldata terms) private {
        DispatJury jury = market.jury();
        address stake = address(market.stake());
        if (jury.marketplace() != address(market) || address(jury.stake()) != stake) {
            revert DeploymentMismatch("jury wiring");
        }
        if (market.stake().jury() != address(jury) || market.stake().marketplace() != address(market)) {
            revert DeploymentMismatch("stake wiring");
        }
        if (address(jury).codehash != market.stake().JURY_CODE_HASH()) revert DeploymentMismatch("jury pin");
        if (
            market.escrow().marketplace() != address(market) || market.reputation().marketplace() != address(market)
                || market.escrow().treasury() != terms.treasury
        ) revert DeploymentMismatch("escrow or reputation wiring");
        if (
            market.commissionKind() != terms.commissionKind || market.escrow().commissionKind() != terms.commissionKind
                || market.commissionValue() != terms.commissionValue
                || market.escrow().commissionValue() != terms.commissionValue
        ) revert DeploymentMismatch("commission");

        uint256 timing = Admission.packTiming(terms.timing);
        bytes32 digest = keccak256(
            abi.encode(
                uint16(1),
                terms.treasury,
                terms.commissionKind,
                terms.commissionValue,
                terms.chargeBps,
                terms.committerShareBps,
                timing
            )
        );
        if (
            market.protocolVersion() != 1 || market.timeoutChargeBps() != terms.chargeBps
                || market.timeoutCommitterShareBps() != terms.committerShareBps || market.bondedTiming() != timing
                || market.bondedTerms() != digest
        ) revert DeploymentMismatch("native V1 terms");
        report(market);
    }
}
