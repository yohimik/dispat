// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {DispatBondedAdmissionV1 as Admission} from "../src/v1/DispatBondedAdmissionV1.sol";
import {DispatMarketplaceV1 as Market} from "../src/v1/DispatMarketplaceV1.sol";
import {NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

contract NativeV1ReadinessWallet {
    bytes32 private approvedDigest;
    bytes32 private approvedSignature;
    bool private refuseCall;

    function approve(bytes32 digest, bytes calldata signature, bool shouldRevert) external {
        approvedDigest = digest;
        approvedSignature = keccak256(signature);
        refuseCall = shouldRevert;
    }

    function isValidSignature(bytes32 digest, bytes calldata signature) external view returns (bytes4) {
        if (refuseCall) revert();
        if (digest == approvedDigest && keccak256(signature) == approvedSignature) {
            return this.isValidSignature.selector;
        }
        return 0xffffffff;
    }
}

contract NativeV1IntegrityTest is NativeBondedAdmissionFixture {
    function testERC1271ReadinessChecksExactDigestAndOpaqueSignature() external {
        NativeV1ReadinessWallet wallet = new NativeV1ReadinessWallet();
        client = address(wallet);
        vm.deal(client, REWARD);
        bytes32 job = open(2, LONG_LIFETIME);
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        warp(OPENING_LEAD);
        claim(job, FIRST_MINER, false);

        Admission.Readiness memory ready = readiness(INITIAL_GENERATION, OPENING_LEAD + 1, false);
        bytes32 digest = market.bondedReadinessDigest(job, FIRST_MINER, ready);
        bytes memory signature = hex"010203";
        wallet.approve(bytes32(uint256(digest) ^ 1), signature, false);
        assertUnauthorized(job, ready, signature);

        wallet.approve(digest, hex"020103", false);
        assertUnauthorized(job, ready, signature);

        wallet.approve(digest, signature, true);
        assertUnauthorized(job, ready, signature);

        wallet.approve(digest, signature, false);
        vm.prank(FIRST_MINER);
        market.activateBonded(job, ready, signature);
        require(market.getAssignment(job, FIRST_MINER).phase == Verification.Phase.Executing, "activation missing");
        (DispatStake.ExecutionPositionState state, uint256 reserve) = stake.executionPositions(job, FIRST_MINER);
        require(state == DispatStake.ExecutionPositionState.Reserved && reserve != 0, "execution reserve missing");
        conservesVault();
    }

    function assertUnauthorized(bytes32 job, Admission.Readiness memory ready, bytes memory signature) private {
        vm.prank(FIRST_MINER);
        vm.expectRevert(Admission.Unauthorized.selector);
        market.activateBonded(job, ready, signature);
        reservedWithoutSeat(job, FIRST_MINER);
        conservesVault();
    }
}

contract NativeV1SilenceHandler is NativeBondedAdmissionFixture {
    uint64 private constant FIRST_COMMITMENT_TICK = 229;
    uint64 private constant QUORUM_TICK = 230;
    uint64 private constant REVEAL_CUTOFF = QUORUM_TICK + QUORUM_CONFIRMATION + TASK_DISCLOSURE;

    bytes32 private job;
    uint256 private burnAtOpen;
    uint256 private fee;
    uint8 private retired;
    bool private started;
    bool private expired;
    mapping(address => bool) private retiredMiner;

    function step(uint8 action) external {
        if (!started) {
            start();
        } else if (expired) {
            (bool ok,) = address(market).call(abi.encodeCall(market.expire, (job)));
            require(!ok, "accepted repeated expiry");
        } else if (action % 3 == 2) {
            warp(SHORTEST_LIFETIME);
            market.expire(job);
            expired = true;
            retired = 2;
        } else {
            address miner = action % 3 == 0 ? FIRST_MINER : SECOND_MINER;
            if (retiredMiner[miner]) {
                (bool ok,) = address(market).call(abi.encodeCall(market.timeoutAssignment, (job, miner)));
                require(!ok, "accepted repeated timeout");
            } else {
                warp(REVEAL_CUTOFF);
                market.timeoutAssignment(job, miner);
                retiredMiner[miner] = true;
                ++retired;
            }
        }
        check();
    }

    function check() public view {
        conservesVault();
        if (!started) return;
        require(NATIVE_BURN.balance - burnAtOpen == retired * fee, "incorrect silence fee");
        (uint256 pool, bool allocated) = stake.timeoutPools(job);
        require(pool == 0 && allocated == expired, "unreconciled timeout pool");
    }

    function start() private {
        job = open(2, SHORTEST_LIFETIME);
        fee = market.jurorFee(job);
        burnAtOpen = NATIVE_BURN.balance;
        deposit(FIRST_MINER, PAIR_FIRST_LOCK);
        deposit(SECOND_MINER, PAIR_FIRST_LOCK);
        warp(OPENING_LEAD);
        claim(job, FIRST_MINER, false);
        activate(job, FIRST_MINER, readiness(INITIAL_GENERATION, OPENING_LEAD + 1, false));
        claim(job, SECOND_MINER, false);
        activate(job, SECOND_MINER, readiness(INITIAL_GENERATION, OPENING_LEAD + 1, false));
        warp(FIRST_COMMITMENT_TICK);
        commit(job, FIRST_MINER);
        warp(QUORUM_TICK);
        commit(job, SECOND_MINER);
        started = true;
    }
}

contract NativeV1InvariantTest {
    struct FuzzSelector {
        address addr;
        bytes4[] selectors;
    }

    NativeV1SilenceHandler private handler;

    function setUp() external {
        handler = new NativeV1SilenceHandler();
        handler.setUp();
    }

    function targetContracts() external view returns (address[] memory targets) {
        targets = new address[](1);
        targets[0] = address(handler);
    }

    function targetSelectors() external view returns (FuzzSelector[] memory targets) {
        bytes4[] memory selectors = new bytes4[](1);
        selectors[0] = NativeV1SilenceHandler.step.selector;
        targets = new FuzzSelector[](1);
        targets[0] = FuzzSelector(address(handler), selectors);
    }

    /// forge-config: default.invariant.runs = 64
    /// forge-config: default.invariant.depth = 24
    /// forge-config: default.invariant.fail-on-revert = true
    function invariantNativeSilenceConservesVaultAndNeverChargesTwice() external view {
        handler.check();
    }
}
