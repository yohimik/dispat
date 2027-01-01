// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DeployBondedMarketV1 as Deploy} from "../script/DeployBondedMarketV1.s.sol";
import {DispatBondedSettlement as Settlement} from "../src/DispatBondedSettlement.sol";
import {DispatCommission as Commission} from "../src/DispatCommission.sol";
import {DispatMarketplaceV1 as Market} from "../src/v1/DispatMarketplaceV1.sol";
import {DispatBondedAdmissionV1 as Admission} from "../src/v1/DispatBondedAdmissionV1.sol";
import {DispatTimeoutChargeV1 as Charge} from "../src/v1/DispatTimeoutChargeV1.sol";

interface NativeV1DeployVm {
    function expectRevert(bytes calldata data) external;
    function expectRevert(bytes4 selector) external;
}

contract DeployBondedMarketV1Test {
    NativeV1DeployVm private constant vm = NativeV1DeployVm(address(uint160(uint256(keccak256("hevm cheat code")))));

    function testRehearsalUsesSuppliedTermsAndConnectsComponents() external {
        Deploy deploy = new Deploy();
        Deploy.Terms memory terms = suppliedTerms();
        Market market = deploy.deploy(terms, linkedHashes());
        require(market.protocolVersion() == 1, "wrong protocol version");
        require(market.escrow().treasury() == terms.treasury, "wrong treasury");
        require(market.commissionKind() == terms.commissionKind, "wrong commission kind");
        require(market.commissionValue() == terms.commissionValue, "wrong commission value");
        require(market.timeoutChargeBps() == terms.chargeBps, "wrong timeout charge");
        require(market.timeoutCommitterShareBps() == terms.committerShareBps, "wrong share");
        require(market.bondedTiming() == Admission.packTiming(terms.timing), "wrong timing");
        require(market.jury().marketplace() == address(market), "jury not attached");
        require(address(market.jury().stake()) == address(market.stake()), "wrong jury vault");
    }

    function testScriptRejectsContractAndZeroTransactionSendersBeforeRecording() external {
        Deploy deploy = new Deploy();
        Deploy.Terms memory terms = suppliedTerms();
        Deploy.LibraryHashes memory hashes = linkedHashes();

        vm.expectRevert(abi.encodeWithSelector(Deploy.InvalidDeployer.selector, address(this)));
        deploy.run(address(this), terms, hashes);

        vm.expectRevert(abi.encodeWithSelector(Deploy.InvalidDeployer.selector, address(0)));
        deploy.run(address(0), terms, hashes);
    }

    function testRehearsalRejectsEachWrongLibraryHash() external {
        Deploy deploy = new Deploy();
        Deploy.Terms memory terms = suppliedTerms();

        Deploy.LibraryHashes memory hashes = linkedHashes();
        hashes.settlement = bytes32(0);
        vm.expectRevert(abi.encodeWithSelector(Deploy.LibraryMismatch.selector, address(Settlement)));
        deploy.deploy(terms, hashes);

        hashes = linkedHashes();
        hashes.admission = bytes32(0);
        vm.expectRevert(abi.encodeWithSelector(Deploy.LibraryMismatch.selector, address(Admission)));
        deploy.deploy(terms, hashes);

        hashes = linkedHashes();
        hashes.timeoutCharge = bytes32(0);
        vm.expectRevert(abi.encodeWithSelector(Deploy.LibraryMismatch.selector, address(Charge)));
        deploy.deploy(terms, hashes);
    }

    function testRehearsalRejectsOutOfRangeTiming() external {
        Deploy deploy = new Deploy();
        Deploy.Terms memory terms = suppliedTerms();
        terms.timing.openingLead = type(uint64).max;
        Deploy.LibraryHashes memory hashes = linkedHashes();
        vm.expectRevert(Admission.InvalidJob.selector);
        deploy.deploy(terms, hashes);
    }

    function suppliedTerms() private pure returns (Deploy.Terms memory) {
        return Deploy.Terms(
            address(0xB0B), Commission.Kind.ExtraAbsolute, 3 wei, 7500, 6300, Admission.Timing(2, 3, 5, 7, 11, 13)
        );
    }

    function linkedHashes() private view returns (Deploy.LibraryHashes memory) {
        return Deploy.LibraryHashes(address(Settlement).codehash, address(Admission).codehash, address(Charge).codehash);
    }
}
