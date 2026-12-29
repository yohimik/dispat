// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatCommission as Commission} from "../src/DispatCommission.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatBondedAdmissionV1 as Admission} from "../src/v1/DispatBondedAdmissionV1.sol";
import {DispatMarketplaceV1 as Market} from "../src/v1/DispatMarketplaceV1.sol";

interface NativeAdmissionVm {
    struct Log {
        bytes32[] topics;
        bytes data;
        address emitter;
    }

    function recordLogs() external;
    function getRecordedLogs() external returns (Log[] memory);
    function addr(uint256 key) external returns (address);
    function sign(uint256 key, bytes32 digest) external returns (uint8 v, bytes32 r, bytes32 s);
    function deal(address account, uint256 balance) external;
    function prank(address sender) external;
    function expectRevert() external;
    function expectRevert(bytes4 selector) external;
    function warp(uint256 time) external;
    function roll(uint256 height) external;
}

abstract contract NativeBondedAdmissionFixture {
    NativeAdmissionVm internal constant vm = NativeAdmissionVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint256 internal constant CLIENT_KEY = 0xC11E17;
    uint256 internal constant FOREIGN_KEY = 0xF123;
    address internal constant FIRST_MINER = address(0x101);
    address internal constant SECOND_MINER = address(0x102);
    address internal constant THIRD_MINER = address(0x103);
    address internal constant REPLACEMENT_MINER = address(0x104);
    address internal constant IDLE_JUROR = address(0x1D1E);
    uint256 internal constant IDLE_JUROR_BOND = 16 * 55 ether;
    address internal constant TREASURY = address(0xB0B);
    address internal constant NATIVE_BURN = 0x000000000000000000000000000000000000dEaD;
    uint64 internal constant START_UTC = 1_800_000_000;
    uint64 internal constant ACTIVATION_CONFIRMATION = 10;
    uint64 internal constant COMMITMENT_INCLUSION = 5;
    uint64 internal constant QUORUM_CONFIRMATION = 10;
    uint64 internal constant ORIGINAL_LAG = 15;
    uint64 internal constant REPLACEMENT_INCLUSION = 45;
    uint64 internal constant OPENING_LEAD = 120;
    uint64 internal constant TASK_TIMEOUT = 120;
    uint64 internal constant TASK_DISCLOSURE = 600;
    uint64 internal constant ACCEPTANCE = 60;
    uint64 internal constant EXECUTION_SPAN = ACTIVATION_CONFIRMATION + TASK_TIMEOUT + COMMITMENT_INCLUSION + 1;
    uint64 internal constant PAIRING_SPAN = ORIGINAL_LAG + EXECUTION_SPAN + REPLACEMENT_INCLUSION + 1;
    uint64 internal constant FINALIZATION_SPAN = QUORUM_CONFIRMATION + TASK_DISCLOSURE + ACCEPTANCE;
    uint64 internal constant SHORTEST_LIFETIME =
        OPENING_LEAD + PAIRING_SPAN + 2 * EXECUTION_SPAN + FINALIZATION_SPAN - 3;
    uint64 internal constant LONG_LIFETIME = 1 days;
    uint64 internal constant INITIAL_GENERATION = 1;
    uint64 internal constant NEXT_GENERATION = 2;
    uint16 internal constant TIMEOUT_CHARGE_BPS = 5000;
    uint16 internal constant COMMITTER_SHARE_BPS = 2500;
    uint256 internal constant COMMISSION_BPS = 3500;
    uint256 internal constant REWARD = 2 ether + 2 wei;
    uint256 internal constant PAIR_FIRST_LOCK = 2.145 ether;
    uint256 internal constant PAIR_SECOND_LOCK = 1.755 ether;
    uint256 internal constant TRIO_FIRST_LOCK = 2.6 ether;
    uint256 internal constant TRIO_SECOND_LOCK = 2.275 ether;
    uint256 internal constant TRIO_THIRD_LOCK = 1.675 ether + 2 wei;
    bytes32 internal constant PROPOSAL = keccak256("proposal");
    bytes32 internal constant APPROVAL = keccak256("client approval");
    bytes32 internal constant INPUTS = keccak256("retained inputs");
    bytes32 internal constant DIGEST = keccak256("result");
    bytes32 internal constant SALT = keccak256("result salt");

    Market internal market;
    DispatStake internal stake;
    address internal client;
    uint256 private jobsOpened;

    function setUp() public {
        warp(0);
        vm.roll(100);
        client = vm.addr(CLIENT_KEY);
        market = new Market(
            TREASURY,
            new DispatJury(),
            Commission.Kind.PercentOfTotal,
            COMMISSION_BPS,
            TIMEOUT_CHARGE_BPS,
            COMMITTER_SHARE_BPS,
            Admission.Timing({
                activationConfirmation: ACTIVATION_CONFIRMATION,
                commitmentInclusion: COMMITMENT_INCLUSION,
                quorumConfirmation: QUORUM_CONFIRMATION,
                originalLag: ORIGINAL_LAG,
                replacementInclusion: REPLACEMENT_INCLUSION,
                openingLead: OPENING_LEAD
            })
        );
        stake = market.stake();
        vm.deal(client, 100 ether);
        deposit(IDLE_JUROR, IDLE_JUROR_BOND);
        vm.prank(IDLE_JUROR);
        stake.setJurorBond(IDLE_JUROR_BOND);
        vm.roll(101);
    }

    function warp(uint64 tick) internal {
        vm.warp(START_UTC + tick);
    }

    function spec(uint8 miners, uint64 lifetime) internal returns (MarketTypes.JobSpec memory) {
        return MarketTypes.JobSpec({
            run: keccak256(abi.encode("native admission", ++jobsOpened)),
            task: keccak256("build"),
            partition: 0,
            attempt: 1,
            recipe: keccak256("recipe"),
            policy: keccak256("policy"),
            timeout: TASK_TIMEOUT,
            expiresAt: START_UTC + lifetime,
            minimumReputation: 0,
            matches: miners,
            maximumMiners: miners,
            reward: REWARD,
            bonded: true,
            stakeMultiple: miners == 2 ? 3 : 5,
            challengeWindow: 1 hours,
            disclosureWindow: TASK_DISCLOSURE
        });
    }

    function open(uint8 miners, uint64 lifetime) internal returns (bytes32 job) {
        MarketTypes.JobSpec memory jobSpec = spec(miners, lifetime);
        vm.prank(client);
        return market.openJob{value: REWARD}(jobSpec);
    }

    function deposit(address miner, uint256 amount) internal {
        vm.deal(miner, miner.balance + amount);
        vm.prank(miner);
        stake.deposit{value: amount}();
    }

    function claim(bytes32 job, address miner, bool replacement) internal {
        vm.prank(miner);
        market.claimBonded(job, PROPOSAL, replacement);
    }

    function readiness(uint64 generation, uint64 expiryTick, bool replacement)
        internal
        pure
        returns (Admission.Readiness memory)
    {
        return Admission.Readiness({
            generation: generation,
            expiresAt: START_UTC + expiryTick,
            proposal: PROPOSAL,
            approval: APPROVAL,
            inputs: INPUTS,
            replacement: replacement
        });
    }

    function sign(bytes32 job, address miner, Admission.Readiness memory ready, uint256 key)
        internal
        returns (bytes memory)
    {
        (uint8 v, bytes32 r, bytes32 s) = vm.sign(key, market.bondedReadinessDigest(job, miner, ready));
        return abi.encodePacked(r, s, v);
    }

    function activate(bytes32 job, address miner, Admission.Readiness memory ready) internal {
        bytes memory signature = sign(job, miner, ready, CLIENT_KEY);
        vm.prank(miner);
        market.activateBonded(job, ready, signature);
    }

    function refuseActivation(bytes32 job, address miner, Admission.Readiness memory ready, bytes memory signature)
        internal
    {
        vm.prank(miner);
        vm.expectRevert();
        market.activateBonded(job, ready, signature);
    }

    function commit(bytes32 job, address miner) internal {
        bytes32 commitment = market.computeCommitment(job, miner, DIGEST, SALT);
        vm.prank(miner);
        market.commitResult(job, commitment);
    }

    function position(bytes32 job, address miner, DispatStake.ExecutionPositionState state, uint256 amount)
        internal
        view
    {
        (DispatStake.ExecutionPositionState actualState, uint256 actualAmount) = stake.executionPositions(job, miner);
        require(actualState == state && actualAmount == amount, "wrong tagged position");
    }

    function reservedWithoutSeat(bytes32 job, address miner) internal view {
        require(market.getAssignment(job, miner).phase == Verification.Phase.Reserved, "claim not retained");
        (address[] memory active, address[] memory committed, bool closed) = market.getRound(job);
        require(active.length == 0 && committed.length == 0 && !closed, "provisional claim took an active seat");
        position(job, miner, DispatStake.ExecutionPositionState.Missing, 0);
    }

    function conservesVault() internal view {
        require(
            address(stake).balance
                == stake.totalStaked() + stake.totalPots() + stake.totalCredits() + stake.totalTimeoutHeld(),
            "native vault does not reconcile"
        );
    }
}
