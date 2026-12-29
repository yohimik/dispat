// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatTimeoutChargeV1 as Charge} from "../src/v1/DispatTimeoutChargeV1.sol";

interface NativeReserveVm {
    function deal(address account, uint256 balance) external;
    function prank(address sender) external;
    function expectRevert() external;
    function expectRevert(bytes4 selector) external;
    function warp(uint256 time) external;
    function etch(address target, bytes calldata code) external;
}

// The interface lets the unchanged baseline compile and fail the behavioral checks.
interface NativeExecutionVault {
    function reserveExecution(bytes32 attempt, address miner, uint256 amount) external;
    function convertExecutionReserve(bytes32 attempt, address miner, uint256 reserve, uint256 amount) external;
    function retireExecutionReserve(bytes32 attempt, address miner, uint256 reserve, uint256 debit) external;
    function settleExecutionLock(bytes32 attempt, address miner, uint256 slash) external;
    function allocateExecutionTimeouts(
        bytes32 attempt,
        address[] calldata miners,
        uint256[] calldata credits,
        uint256 burn
    ) external;
    function executionPositions(bytes32 attempt, address miner) external view returns (uint8, uint256);
    function timeoutPools(bytes32 attempt) external view returns (uint256, bool);
    function totalTimeoutHeld() external view returns (uint256);
}

contract NativeReserveMarketFixture {
    error OrdinarySettlementFailed();

    DispatStake public immutable stake = new DispatStake();
    NativeExecutionVault public immutable vault = NativeExecutionVault(address(stake));
    Charge.Ledger private ledger;
    mapping(bytes32 => uint256) public settlements;

    function attach(DispatJury jury) external {
        jury.attach(stake);
        stake.setJury(address(jury));
    }

    function open(bytes32 attempt) external {
        Charge.open(ledger, attempt, 100001, 3, 1000, 10000, 5000);
    }

    function activate(bytes32 attempt, address miner, uint64 deadline, uint256 reserve) external {
        Charge.activate(ledger, attempt, miner, deadline, reserve);
        vault.reserveExecution(attempt, miner, reserve);
    }

    function commit(bytes32 attempt, address miner, uint256 amount) external {
        uint256 reserve = Charge.commit(ledger, attempt, miner);
        vault.convertExecutionReserve(attempt, miner, reserve, amount);
    }

    function reportFailure(bytes32 attempt, address miner) external {
        Charge.reportFailure(ledger, attempt, miner);
    }

    function excuseFailure(bytes32 attempt, address miner) external {
        retire(attempt, Charge.excuseFailure(ledger, attempt, miner));
    }

    function timeout(bytes32 attempt, address miner) external {
        retire(attempt, Charge.timeout(ledger, attempt, miner));
    }

    function close(bytes32 attempt, Charge.FeeFact[] calldata facts, bool failOrdinary) external {
        Charge.Debit[] memory debits = Charge.freeze(ledger, attempt, Charge.CloseRoute.Pairing, 300);
        for (uint256 i; i < debits.length; ++i) {
            retire(attempt, debits[i]);
        }
        if (failOrdinary) revert OrdinarySettlementFailed();
        ++settlements[attempt];
        Charge.Allocation memory allocation = Charge.finalize(ledger, attempt, Charge.Outcome.Aborted, facts);
        vault.allocateExecutionTimeouts(attempt, allocation.miners, allocation.credits, allocation.burn);
    }

    function phase(bytes32 attempt, address miner) external view returns (Charge.Phase) {
        return ledger.books[attempt].assignments[miner].phase;
    }

    function journal(bytes32 attempt) external view returns (Charge.Stage, uint256, uint256) {
        Charge.Book storage book = ledger.books[attempt];
        return (book.stage, book.pool, book.commitments.length);
    }

    function retire(bytes32 attempt, Charge.Debit memory debit) private {
        vault.retireExecutionReserve(attempt, debit.miner, debit.reserve, debit.amount);
    }
}

contract NativeExecutionReserveTest {
    NativeReserveVm private constant vm = NativeReserveVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    bytes32 private constant FIRST = bytes32(uint256(1));
    bytes32 private constant SECOND = bytes32(uint256(2));
    address private constant PAYER = address(11);
    address private constant RECIPIENT = address(12);
    address private constant STRANGER = address(13);
    address private constant BURN = 0x000000000000000000000000000000000000dEaD;
    NativeReserveMarketFixture private market;
    DispatStake private stake;
    NativeExecutionVault private vault;

    function setUp() external {
        vm.warp(100);
        market = new NativeReserveMarketFixture();
        stake = market.stake();
        vault = market.vault();
    }

    function testConfirmedJobsConvertWithZeroFreeStake() external {
        deposit(PAYER, 4 ether);
        market.open(FIRST);
        market.open(SECOND);
        market.activate(FIRST, PAYER, 400, 2 ether);
        market.activate(SECOND, PAYER, 400, 2 ether);
        require(stake.free(PAYER) == 0, "funded assignments own all capacity");
        vm.prank(PAYER);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.requestWithdraw(1);
        vm.prank(PAYER);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.setJurorBond(1.1 ether);
        market.commit(SECOND, PAYER, 2 ether);
        require(stake.free(PAYER) == 0, "first conversion still leaves zero free");
        market.commit(FIRST, PAYER, 1 ether);
        require(stake.free(PAYER) == 1 ether && stake.locked(PAYER) == 3 ether, "actual rank and surplus");
        vm.expectRevert();
        market.commit(FIRST, PAYER, 1 ether);
        require(stake.locked(PAYER) == 3 ether, "duplicate cannot change lock");
        conserve();
    }

    function testCompetingActivationAndOversizedConversionRollback() external {
        deposit(PAYER, 2 ether);
        market.open(FIRST);
        market.open(SECOND);
        market.activate(FIRST, PAYER, 400, 2 ether);
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        market.activate(SECOND, PAYER, 400, 2 ether);
        require(market.phase(SECOND, PAYER) == Charge.Phase.Missing, "failed debit rolls back second activation");
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        market.commit(FIRST, PAYER, 2 ether + 1);
        require(market.phase(FIRST, PAYER) == Charge.Phase.Executing, "failed conversion rolls back commitment");
        (,, uint256 commitments) = market.journal(FIRST);
        require(commitments == 0 && stake.free(PAYER) == 0, "ledger and vault rolled back");
        market.commit(FIRST, PAYER, 2 ether);
        conserve();
    }

    function testOnlyMarketplaceCanOperateExecutionBuckets() external {
        DispatJury jury = new DispatJury();
        market.attach(jury);
        deposit(PAYER, 2 ether);
        market.open(FIRST);
        market.activate(FIRST, PAYER, 400, 2 ether);
        for (uint256 i; i < 2; ++i) {
            address caller = i == 0 ? address(jury) : STRANGER;
            vm.prank(caller);
            vm.expectRevert(DispatStake.Unauthorized.selector);
            vault.reserveExecution(SECOND, PAYER, 1);
            vm.prank(caller);
            vm.expectRevert(DispatStake.Unauthorized.selector);
            vault.convertExecutionReserve(FIRST, PAYER, 2 ether, 1 ether);
            vm.prank(caller);
            vm.expectRevert(DispatStake.Unauthorized.selector);
            vault.retireExecutionReserve(FIRST, PAYER, 2 ether, 1);
            vm.prank(caller);
            vm.expectRevert(DispatStake.Unauthorized.selector);
            vault.settleExecutionLock(FIRST, PAYER, 0);
            vm.prank(caller);
            vm.expectRevert(DispatStake.Unauthorized.selector);
            vault.allocateExecutionTimeouts(FIRST, new address[](0), new uint256[](0), 0);
        }
        market.commit(FIRST, PAYER, 2 ether);
        conserve();
    }

    function testCommittedTagCannotBeSpentThroughLegacyOrAnotherJob() external {
        deposit(PAYER, 3 ether);
        market.open(FIRST);
        market.activate(FIRST, PAYER, 400, 2 ether);
        market.commit(FIRST, PAYER, 2 ether);
        vm.prank(address(market));
        stake.lock(PAYER, 1 ether);
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.unlock(PAYER, 1 ether + 1);
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        stake.slash(PAYER, 1 ether + 1, SECOND);
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.settleExecutionLock(SECOND, PAYER, 1);
        vm.prank(address(market));
        vault.settleExecutionLock(FIRST, PAYER, 1);
        require(stake.locked(PAYER) == 1 ether && stake.pots(FIRST) == 1, "only exact tagged lock settled");
        require(stake.free(PAYER) == 2 ether - 1, "only its remaining principal released");
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.settleExecutionLock(FIRST, PAYER, 0);
        conserve();
    }

    function testReportedFailureReleasesOnlyItsTaggedReserveAndZeroDebitConsumesIt() external {
        deposit(PAYER, 3 ether);
        market.open(FIRST);
        market.open(SECOND);
        market.activate(FIRST, PAYER, 400, 2 ether);
        market.activate(SECOND, PAYER, 400, 1 ether);
        market.reportFailure(FIRST, PAYER);
        vm.warp(400);
        market.timeout(FIRST, PAYER);
        (uint256 held,) = vault.timeoutPools(FIRST);
        require(held == 0 && stake.free(PAYER) == 2 ether, "reported failure releases principal without charge");
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.reserveExecution(FIRST, PAYER, 1);
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.retireExecutionReserve(FIRST, PAYER, 2 ether, 0);
        (uint8 state, uint256 amount) = vault.executionPositions(SECOND, PAYER);
        require(state == 1 && amount == 1 ether, "unrelated execution remains reserved");
        conserve();
    }

    function testRealVaultRejectsInexactDebitsAndAllocationAndRollsBackBurn() external {
        deposit(PAYER, 200004);
        deposit(RECIPIENT, 10);
        market.open(FIRST);
        market.activate(FIRST, PAYER, 400, 200004);
        market.activate(FIRST, RECIPIENT, 400, 10);
        market.commit(FIRST, RECIPIENT, 10);
        vm.warp(400);
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.retireExecutionReserve(FIRST, PAYER, 200003, 1);
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.retireExecutionReserve(FIRST, PAYER, 200004, 200005);
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.allocateExecutionTimeouts(FIRST, new address[](0), new uint256[](0), 0);

        Charge.FeeFact[] memory facts = new Charge.FeeFact[](1);
        facts[0] = Charge.FeeFact(FIRST, RECIPIENT, 40001, 1);
        vm.expectRevert(NativeReserveMarketFixture.OrdinarySettlementFailed.selector);
        market.close(FIRST, facts, true);
        vm.etch(BURN, hex"60006000fd");
        vm.expectRevert(DispatStake.TransferFailed.selector);
        market.close(FIRST, facts, false);
        require(market.phase(FIRST, PAYER) == Charge.Phase.Executing, "failed burn restores due row");
        (uint8 state, uint256 amount) = vault.executionPositions(FIRST, PAYER);
        require(state == 1 && amount == 200004, "failed burn restores actual reserve");
        require(vault.totalTimeoutHeld() == 0 && stake.credits(RECIPIENT) == 0, "all accounting restored");
        require(stake.free(PAYER) == 0 && market.settlements(FIRST) == 0, "surplus and ordinary state rolled back");
        vm.etch(BURN, hex"");
        market.timeout(FIRST, PAYER);
        (uint256 held, bool closed) = vault.timeoutPools(FIRST);
        require(held == 100001 && !closed && stake.pots(FIRST) == 0, "timeout principal isolated from jury pots");
        address[] memory miners = new address[](1);
        miners[0] = RECIPIENT;
        uint256[] memory credits = new uint256[](1);
        credits[0] = 100000;
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.allocateExecutionTimeouts(FIRST, miners, credits, 0);
        uint256 burnBefore = BURN.balance;
        market.close(FIRST, facts, false);
        require(stake.credits(RECIPIENT) == 40000, "verified shortfall caps pooled allocation");
        require(BURN.balance - burnBefore == 60001 && stake.totalBurned() == 60001, "exact native burn");
        require(stake.free(PAYER) == 100003 && vault.totalTimeoutHeld() == 0, "unused reserve and held total");
        (, closed) = vault.timeoutPools(FIRST);
        require(closed, "zero balance is terminal");
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.allocateExecutionTimeouts(FIRST, new address[](0), new uint256[](0), 0);
        uint256 before = RECIPIENT.balance;
        vm.prank(RECIPIENT);
        stake.withdraw(payable(RECIPIENT));
        require(RECIPIENT.balance - before == 40000 && stake.totalCredits() == 0, "credit is withdrawable");
        conserve();
    }

    function testFuzzTwoConfirmedAssignmentsKeepCapacity(uint96 firstAmount, uint96 secondAmount, bool reverse)
        external
    {
        uint256 first = uint256(firstAmount) + 1;
        uint256 second = uint256(secondAmount) + 1;
        deposit(PAYER, first + second);
        market.open(FIRST);
        market.open(SECOND);
        market.activate(FIRST, PAYER, 400, first);
        market.activate(SECOND, PAYER, 400, second);
        if (reverse) {
            market.commit(SECOND, PAYER, second);
            market.commit(FIRST, PAYER, first);
        } else {
            market.commit(FIRST, PAYER, first);
            market.commit(SECOND, PAYER, second);
        }
        require(stake.free(PAYER) == 0 && stake.locked(PAYER) == first + second, "both confirmations remain funded");
        conserve();
    }

    function testConversionRequiresExactReserveAmount() external {
        deposit(PAYER, 180);
        market.open(FIRST);
        market.open(SECOND);
        market.activate(FIRST, PAYER, 400, 101);
        market.activate(SECOND, PAYER, 400, 79);

        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.convertExecutionReserve(FIRST, PAYER, 102, 61);
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.convertExecutionReserve(FIRST, PAYER, 100, 61);

        (uint8 firstState, uint256 firstHeld) = vault.executionPositions(FIRST, PAYER);
        (uint8 secondState, uint256 secondHeld) = vault.executionPositions(SECOND, PAYER);
        require(firstState == 1 && firstHeld == 101, "refusals preserve the exact first reserve");
        require(secondState == 1 && secondHeld == 79, "refusals preserve the second reserve");
        require(stake.free(PAYER) == 0 && stake.locked(PAYER) == 0, "refusals leave stake unchanged");
        conserve();

        market.commit(FIRST, PAYER, 61);
        require(stake.free(PAYER) == 40 && stake.locked(PAYER) == 61, "exact conversion moves only its principal");
        conserve();
    }

    function testFinalizedTimeoutPoolRejectsFreshMiner() external {
        deposit(PAYER, 7);
        deposit(RECIPIENT, 1);
        market.open(FIRST);
        market.activate(FIRST, PAYER, 400, 7);
        market.activate(FIRST, RECIPIENT, 400, 1);
        market.commit(FIRST, RECIPIENT, 1);
        vm.warp(400);
        market.timeout(FIRST, PAYER);
        Charge.FeeFact[] memory facts = new Charge.FeeFact[](1);
        facts[0] = Charge.FeeFact(FIRST, RECIPIENT, 1, 1);
        market.close(FIRST, facts, false);
        (uint256 principal, bool closed) = vault.timeoutPools(FIRST);
        require(principal == 0 && closed && stake.totalBurned() == 7, "first attempt finalized");

        deposit(STRANGER, 3);
        (uint8 state, uint256 amount) = vault.executionPositions(FIRST, STRANGER);
        require(state == 0 && amount == 0, "funded miner has no position on the closed attempt");
        vm.prank(address(market));
        vm.expectRevert(DispatStake.InvalidAmount.selector);
        vault.reserveExecution(FIRST, STRANGER, 1);
        (state, amount) = vault.executionPositions(FIRST, STRANGER);
        (principal, closed) = vault.timeoutPools(FIRST);
        require(state == 0 && amount == 0 && stake.free(STRANGER) == 3, "refusal leaves no reserve or debit");
        require(principal == 0 && closed, "refusal leaves the pool finalized");

        market.open(SECOND);
        market.activate(SECOND, STRANGER, 500, 1);
        require(stake.free(STRANGER) == 2, "same miner can reserve against a live attempt");
        conserve();
    }

    function testConcurrentTimeoutPoolsAllocateOnlyTheirOwnPrincipal() external {
        deposit(PAYER, 134);
        vm.prank(address(market));
        vault.reserveExecution(FIRST, PAYER, 61);
        vm.prank(address(market));
        vault.reserveExecution(SECOND, PAYER, 73);
        vm.prank(address(market));
        vault.retireExecutionReserve(FIRST, PAYER, 61, 43);
        vm.prank(address(market));
        vault.retireExecutionReserve(SECOND, PAYER, 73, 50);
        require(stake.free(PAYER) == 41 && vault.totalTimeoutHeld() == 93, "both debits simultaneously held");
        uint256 burnBefore = BURN.balance;
        address[] memory miners = new address[](1);
        miners[0] = RECIPIENT;
        uint256[] memory credits = new uint256[](1);
        credits[0] = 20;

        vm.prank(address(market));
        vault.allocateExecutionTimeouts(FIRST, miners, credits, 23);
        (uint256 firstHeld, bool firstClosed) = vault.timeoutPools(FIRST);
        (uint256 secondHeld, bool secondClosed) = vault.timeoutPools(SECOND);
        require(firstHeld == 0 && firstClosed, "first pool closed with its 43 wei allocated");
        require(secondHeld == 50 && !secondClosed && vault.totalTimeoutHeld() == 50, "second pool remains intact");
        require(stake.credits(RECIPIENT) == 20 && stake.totalCredits() == 20, "only the first credit booked");
        require(BURN.balance - burnBefore == 23 && stake.totalBurned() == 23, "only the first burn sent");
        conserve();

        vm.prank(address(market));
        vault.allocateExecutionTimeouts(SECOND, new address[](0), new uint256[](0), 50);
        (secondHeld, secondClosed) = vault.timeoutPools(SECOND);
        require(secondHeld == 0 && secondClosed && vault.totalTimeoutHeld() == 0, "second pool closed independently");
        require(BURN.balance - burnBefore == 73 && stake.totalBurned() == 73, "both exact native burns sent");
        require(stake.credits(RECIPIENT) == 20 && stake.totalCredits() == 20, "second burn preserves the first credit");
        conserve();
    }

    function deposit(address miner, uint256 amount) private {
        vm.deal(miner, amount);
        vm.prank(miner);
        stake.deposit{value: amount}();
    }

    function conserve() private view {
        require(
            address(stake).balance
                == stake.totalStaked() + stake.totalCredits() + stake.totalPots() + vault.totalTimeoutHeld(),
            "native vault conservation"
        );
    }
}
