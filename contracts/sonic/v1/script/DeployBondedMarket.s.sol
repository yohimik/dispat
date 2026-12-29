// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace} from "../src/DispatMarketplace.sol";
import {DispatBondedSettlement} from "../src/DispatBondedSettlement.sol";
import {DispatCommission} from "../src/DispatCommission.sol";

interface DeployVm {
    function envAddress(string calldata name) external view returns (address);
    function envOr(string calldata name, uint256 fallbackValue) external view returns (uint256);
    function startBroadcast() external;
    function stopBroadcast() external;
}

/// @notice Deploys the bonded open market in the order it needs and refuses a deployment whose wiring or code is wrong.
/// Forge deploys the linked DispatBondedSettlement library before the first transaction of `run`; the jury
/// follows, then the marketplace, which creates its escrow, reputation and stake vault and attaches the jury.
/// The jury and the marketplace must come from the same account: the jury accepts only a marketplace deployed in
/// a transaction of its own deployer. Run with `DISPAT_TREASURY` set, and optionally `DISPAT_COMMISSION_KIND`
/// (0 percent of the total, 1 extra relative, 2 extra absolute; default 0) and `DISPAT_COMMISSION_VALUE` (basis
/// points or wei; default 3500): `forge script script/DeployBondedMarket.s.sol:DeployBondedMarket --rpc-url <url>
/// --broadcast`.
contract DeployBondedMarket {
    DeployVm private constant vm = DeployVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    string private constant TREASURY_VARIABLE = "DISPAT_TREASURY";
    string private constant COMMISSION_KIND_VARIABLE = "DISPAT_COMMISSION_KIND";
    string private constant COMMISSION_VALUE_VARIABLE = "DISPAT_COMMISSION_VALUE";
    /// @dev The default commission: 35 % of the total, the rate the published figures are stated at.
    uint256 private constant DEFAULT_COMMISSION_BPS = 3500;
    /// @dev The library's place in checkCode's address lists.
    uint256 private constant LIBRARY_INDEX = 5;
    uint256 private constant ADDRESS_BITS = 160;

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
        DispatCommission.Kind kind = DispatCommission.Kind(vm.envOr(COMMISSION_KIND_VARIABLE, 0));
        uint256 value = vm.envOr(COMMISSION_VALUE_VARIABLE, DEFAULT_COMMISSION_BPS);
        vm.startBroadcast();
        DispatJury jury = new DispatJury();
        marketplace = new DispatMarketplace(treasury, jury, kind, value);
        vm.stopBroadcast();
        check(marketplace, treasury);
    }

    /// @notice Deploys at the default commission without broadcasting, for tests and local chains.
    function deploy(address treasury) external returns (DispatMarketplace marketplace) {
        marketplace = new DispatMarketplace(
            treasury, new DispatJury(), DispatCommission.Kind.PercentOfTotal, DEFAULT_COMMISSION_BPS
        );
        check(marketplace, treasury);
    }

    /// @notice Deploys with the given commission without broadcasting, for tests and local chains.
    function deploy(address treasury, DispatCommission.Kind kind, uint256 value)
        external
        returns (DispatMarketplace marketplace)
    {
        marketplace = new DispatMarketplace(treasury, new DispatJury(), kind, value);
        check(marketplace, treasury);
    }

    /// @notice Refuses a marketplace whose jury, stake vault, escrow, reputation or library are not the ones it was
    /// built with: their wiring and their runtime code, compared byte for byte with a fresh deployment of this
    /// build, and reports the code hashes to compare with a local build.
    function check(DispatMarketplace marketplace, address treasury) public {
        DispatJury jury = marketplace.jury();
        address stake = address(marketplace.stake());
        if (jury.marketplace() != address(marketplace)) revert WiringMismatch("jury.marketplace");
        if (address(jury.stake()) != stake) revert WiringMismatch("jury.stake");
        if (marketplace.stake().jury() != address(jury)) revert WiringMismatch("stake.jury");
        if (marketplace.stake().marketplace() != address(marketplace)) revert WiringMismatch("stake.marketplace");
        if (address(jury).codehash != marketplace.stake().JURY_CODE_HASH()) revert WiringMismatch("jury code");
        if (marketplace.escrow().marketplace() != address(marketplace)) revert WiringMismatch("escrow.marketplace");
        if (marketplace.escrow().treasury() != treasury) revert WiringMismatch("escrow.treasury");
        if (
            marketplace.commissionKind() != marketplace.escrow().commissionKind()
                || marketplace.commissionValue() != marketplace.escrow().commissionValue()
        ) revert WiringMismatch("commission");
        if (marketplace.reputation().marketplace() != address(marketplace)) revert WiringMismatch("reputation");
        address settlement = checkCode(marketplace, treasury);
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

    /// @dev The vault, the escrow and the reputation are created in the marketplace's constructor, which is not part
    /// of any runtime code, so each contract's code is compared, not only the marketplace's. A fresh market of
    /// this build is deployed in the simulation; in its runtime codes every word holding one of its addresses is
    /// replaced by the address the checked market holds there, and the results must equal the checked codes byte
    /// for byte. The library link is found where the fresh marketplace holds this script's library address.
    function checkCode(DispatMarketplace marketplace, address treasury) private returns (address settlement) {
        DispatMarketplace fresh = new DispatMarketplace(
            treasury, new DispatJury(), marketplace.escrow().commissionKind(), marketplace.escrow().commissionValue()
        );
        settlement = linkedLibrary(address(fresh).code, address(marketplace).code);
        address[6] memory from = [
            address(fresh),
            address(fresh.stake()),
            address(fresh.jury()),
            address(fresh.escrow()),
            address(fresh.reputation()),
            address(DispatBondedSettlement)
        ];
        address[6] memory to = [
            address(marketplace),
            address(marketplace.stake()),
            address(marketplace.jury()),
            address(marketplace.escrow()),
            address(marketplace.reputation()),
            settlement
        ];
        string[6] memory names =
            ["marketplace code", "stake code", "jury code", "escrow code", "reputation code", "settlement code"];
        for (uint256 i; i < from.length; ++i) {
            if (keccak256(substitute(from[i].code, from, to)) != to[i].codehash) revert WiringMismatch(names[i]);
        }
    }

    /// @dev The address the checked marketplace's code holds where the fresh marketplace holds this script's
    /// library; zero when the codes differ in length.
    function linkedLibrary(bytes memory freshCode, bytes memory checked) private pure returns (address linked) {
        if (freshCode.length != checked.length) return address(0);
        bytes20 own = bytes20(address(DispatBondedSettlement));
        for (uint256 i; i + 20 <= freshCode.length; ++i) {
            if (bytes20(slice(freshCode, i)) != own) continue;
            return address(bytes20(slice(checked, i)));
        }
    }

    /// @dev Replaces every 32-byte word that holds an address of `from` (an immutable) with the matching address of
    /// `to`, and every 20 bytes that hold the library's address (a link) with the matching address.
    function substitute(bytes memory code, address[6] memory from, address[6] memory to)
        private
        pure
        returns (bytes memory)
    {
        bytes20 linked = bytes20(from[LIBRARY_INDEX]);
        bytes20 replacement = bytes20(to[LIBRARY_INDEX]);
        for (uint256 i; i < code.length; ++i) {
            uint256 word = uint256(slice(code, i));
            if (i + 32 <= code.length && word >> ADDRESS_BITS == 0) {
                for (uint256 k; k < from.length; ++k) {
                    if (word != uint256(uint160(from[k]))) continue;
                    store(code, i, bytes32(uint256(uint160(to[k]))));
                }
            }
            if (i + 20 > code.length || bytes20(bytes32(word)) != linked) continue;
            for (uint256 j; j < 20; ++j) {
                code[i + j] = replacement[j];
            }
        }
        return code;
    }

    function slice(bytes memory code, uint256 offset) private pure returns (bytes32 word) {
        assembly {
            word := mload(add(add(code, 32), offset))
        }
    }

    function store(bytes memory code, uint256 offset, bytes32 word) private pure {
        assembly {
            mstore(add(add(code, 32), offset), word)
        }
    }
}
