// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatEscrow as Escrow} from "../src/DispatEscrow.sol";
import {DispatTreasury as Treasury} from "../src/DispatTreasury.sol";
import {DispatCommission} from "../src/DispatCommission.sol";

interface EscrowVm {
    function deal(address account, uint256 balance) external;
    function prank(address caller) external;
    function expectRevert(bytes4 reason) external;
}

contract EscrowTest {
    EscrowVm private constant vm = EscrowVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    bytes32 private constant JOB = "partition A";
    bytes32 private constant OTHER = "partition B";
    bytes32 private constant GROUP = "run/task";
    address private constant FIRST = address(0xA11CE);
    address private constant SECOND = address(0xB0B);
    address private constant THIRD = address(0xCAFE);
    address private constant SPONSOR = address(0xF00D);

    Treasury private treasury;
    Escrow private escrow;
    bool private reentryBlocked;

    /// The escrow's marketplace hook: a funding completed (DispatMarketplace reserves a bonded job's jurors here).
    function funded(bytes32) external {}

    function setUp() public {
        treasury = new Treasury(address(this));
        escrow = new Escrow(address(treasury), DispatCommission.Kind.PercentOfTotal, 3500);
        vm.deal(address(this), 1000 ether);
        vm.deal(SPONSOR, 10 ether);
    }

    receive() external payable {
        (bool success, bytes memory reason) =
            address(escrow).call(abi.encodeCall(escrow.withdraw, (payable(address(this)))));
        reentryBlocked =
            !success && keccak256(reason) == keccak256(abi.encodeWithSelector(Escrow.ReentrantWithdrawal.selector));
    }

    function testOnlyMarketplaceOpensSettlesAndCancels() public {
        vm.expectRevert(Escrow.InvalidRecipient.selector);
        new Escrow(address(0), DispatCommission.Kind.PercentOfTotal, 3500);
        vm.expectRevert(Escrow.Unauthorized.selector);
        vm.prank(FIRST);
        escrow.open(JOB, GROUP, 0);
        vm.expectRevert(Escrow.InvalidJob.selector);
        escrow.open(bytes32(0), GROUP, 0);
        vm.expectRevert(Escrow.InvalidJob.selector);
        escrow.open(JOB, bytes32(0), 0);
        vm.expectRevert(Escrow.InvalidRecipient.selector);
        escrow.open(JOB, GROUP, 0, address(0));
        vm.expectRevert(Escrow.InvalidFunding.selector);
        escrow.open{value: 1}(JOB, GROUP, 0);
        require(!escrow.isFunded(JOB), "missing job funded");
        escrow.open(JOB, GROUP, 0);
        require(escrow.isFunded(JOB), "zero budget unavailable");
        vm.expectRevert(Escrow.InvalidJob.selector);
        escrow.open(JOB, GROUP, 0);
        vm.expectRevert(Escrow.Unauthorized.selector);
        vm.prank(FIRST);
        escrow.cancel(JOB);
        vm.expectRevert(Escrow.Unauthorized.selector);
        vm.prank(FIRST);
        escrow.settle(JOB, winners(1));
        escrow.settle(JOB, winners(1));
        vm.expectRevert(Escrow.InvalidJob.selector);
        escrow.cancel(JOB);
        require(!escrow.isFunded(JOB) && escrow.totalCredits() == 0, "zero job retained");
    }

    function testFundingIsBoundedAndExact() public {
        vm.expectRevert(Escrow.InvalidJob.selector);
        escrow.fund{value: 1}(JOB);
        escrow.open{value: 3 ether}(JOB, GROUP, 100 ether);
        vm.expectRevert(Escrow.InvalidFunding.selector);
        escrow.fund(JOB);
        vm.expectRevert(Escrow.InvalidJob.selector);
        escrow.settle(JOB, winners(1));
        vm.expectRevert(Escrow.InvalidJob.selector);
        escrow.refund(JOB);
        escrow.fund{value: 97 ether}(JOB);
        vm.expectRevert(Escrow.InvalidFunding.selector);
        escrow.fund{value: 1}(JOB);
        escrow.settle(JOB, winners(2));
        require(escrow.credits(FIRST) == 35.75 ether && escrow.credits(SECOND) == 29.25 ether, "pair split");
        require(escrow.credits(address(treasury)) == 35 ether, "commission");
        vm.expectRevert(Escrow.InvalidJob.selector);
        escrow.refund(JOB);
        vm.expectRevert(Escrow.InvalidJob.selector);
        escrow.settle(JOB, winners(1));
        assertSolvent();
    }

    function testTopUpRaceDepositsTheRemainderAndCreditsTheExcess() public {
        escrow.open(JOB, GROUP, 100 ether);
        vm.deal(THIRD, 1);
        vm.prank(THIRD);
        escrow.fund{value: 1}(JOB);
        vm.prank(SPONSOR);
        escrow.fund{value: 10 ether}(JOB);
        escrow.fund{value: 100 ether}(JOB);
        require(escrow.isFunded(JOB), "remainder deposited");
        require(escrow.contributions(JOB, address(this)) == 90 ether - 1, "only the missing amount escrowed");
        require(escrow.credits(address(this)) == 10 ether + 1, "excess credited to the sender");
        vm.expectRevert(Escrow.InvalidFunding.selector);
        escrow.fund{value: 1}(JOB);
        assertSolvent();
    }

    function testRefundOriginalClientAndAllSponsorsExactlyOnce() public {
        escrow.open{value: 12}(JOB, GROUP, 999, FIRST);
        vm.prank(SPONSOR);
        escrow.fund{value: 5}(JOB);
        vm.prank(SPONSOR);
        escrow.fund{value: 8}(JOB);
        escrow.cancel(JOB);
        vm.expectRevert(Escrow.InvalidJob.selector);
        escrow.fund{value: 1}(JOB);
        vm.expectRevert(Escrow.NoCredit.selector);
        escrow.refund(JOB);
        vm.prank(FIRST);
        escrow.refund(JOB);
        require(escrow.credits(FIRST) == 12 && escrow.totalEscrowed() == 13, "client refund");
        vm.prank(SPONSOR);
        escrow.refund(JOB);
        vm.expectRevert(Escrow.NoCredit.selector);
        vm.prank(SPONSOR);
        escrow.refund(JOB);
        require(escrow.credits(SPONSOR) == 13 && escrow.credits(address(treasury)) == 0, "sponsor refund");
        require(escrow.commissionRemainder(GROUP) == 0 && escrow.totalEscrowed() == 0, "refund charged");
        assertSolvent();
    }

    function testRejectInvalidRankingBeforeChangingPool() public {
        escrow.open{value: 100 ether}(JOB, GROUP, 100 ether);
        vm.expectRevert(Escrow.InvalidRanking.selector);
        escrow.settle(JOB, new address[](0));
        vm.expectRevert(Escrow.InvalidRanking.selector);
        escrow.settle(JOB, new address[](4));
        address[] memory invalid = winners(3);
        invalid[2] = FIRST;
        vm.expectRevert(Escrow.InvalidRanking.selector);
        escrow.settle(JOB, invalid);
        invalid[2] = address(0);
        vm.expectRevert(Escrow.InvalidRanking.selector);
        escrow.settle(JOB, invalid);
        require(escrow.totalEscrowed() == 100 ether, "invalid settlement");
        escrow.settle(JOB, winners(3));
        require(escrow.credits(FIRST) == 26 ether && escrow.credits(SECOND) == 22.75 ether, "top ranks");
        require(escrow.credits(THIRD) == 16.25 ether, "third rank");
        assertSolvent();
    }

    function testRejectedWithdrawalsRollbackAndReentryIsBlocked() public {
        escrow.open{value: 100 ether}(JOB, GROUP, 100 ether);
        escrow.settle(JOB, winners(1));
        vm.expectRevert(Escrow.NoCredit.selector);
        escrow.withdraw(payable(FIRST));
        vm.expectRevert(Escrow.InvalidRecipient.selector);
        vm.prank(FIRST);
        escrow.withdraw(payable(address(0)));
        vm.expectRevert(Escrow.TransferFailed.selector);
        vm.prank(FIRST);
        escrow.withdraw(payable(address(treasury)));
        require(escrow.credits(FIRST) == 65 ether, "failed transfer lost credit");
        vm.prank(FIRST);
        escrow.withdraw(payable(address(this)));
        require(reentryBlocked && escrow.credits(FIRST) == 0, "withdraw reentry");
        assertSolvent();
    }

    function testTreasuryRotatesWithoutAccessToUnsettledFunds() public {
        vm.expectRevert(Treasury.InvalidOwner.selector);
        new Treasury(address(0));
        vm.expectRevert(Treasury.InvalidOwner.selector);
        treasury.transferOwnership(address(0));
        vm.expectRevert(Treasury.Unauthorized.selector);
        vm.prank(FIRST);
        treasury.transferOwnership(FIRST);
        treasury.transferOwnership(SECOND);
        vm.expectRevert(Treasury.Unauthorized.selector);
        vm.prank(FIRST);
        treasury.acceptOwnership();
        vm.prank(SECOND);
        treasury.acceptOwnership();
        require(treasury.owner() == SECOND && treasury.pendingOwner() == address(0), "transfer incomplete");
        escrow.open{value: 100}(JOB, GROUP, 100);
        escrow.open{value: 500}(OTHER, GROUP, 500);
        escrow.settle(JOB, winners(2));
        vm.expectRevert(Treasury.Unauthorized.selector);
        treasury.withdraw(escrow, payable(THIRD));
        Escrow unrelated = new Escrow(FIRST, DispatCommission.Kind.PercentOfTotal, 3500);
        vm.expectRevert(Treasury.InvalidEscrow.selector);
        vm.prank(SECOND);
        treasury.withdraw(unrelated, payable(THIRD));
        vm.prank(SECOND);
        treasury.withdraw(escrow, payable(THIRD));
        require(THIRD.balance == 35 && escrow.totalEscrowed() == 500, "treasury exceeded commission");
        assertSolvent();
    }

    function testFuzzTwoPartitionsConserveCreditsAndFee(uint96 firstAmount, uint96 secondAmount, uint8 count) public {
        vm.deal(address(this), uint256(firstAmount) + secondAmount);
        uint256 matches = uint256(count) % 3 + 1;
        escrow.open{value: firstAmount}(JOB, GROUP, firstAmount);
        escrow.open{value: secondAmount}(OTHER, GROUP, secondAmount);
        escrow.settle(JOB, winners(matches));
        uint256 net = uint256(firstAmount) - uint256(firstAmount) * 35 / 100;
        uint256 second = matches == 1 ? 0 : net * (matches == 2 ? 45 : 35) / 100;
        uint256 third = matches == 3 ? net * 25 / 100 : 0;
        require(escrow.credits(FIRST) == net - second - third, "rounding remainder");
        require(escrow.credits(SECOND) == second && escrow.credits(THIRD) == third, "rank shares");
        assertSolvent();
        escrow.settle(OTHER, winners(matches));
        uint256 gross = uint256(firstAmount) + secondAmount;
        uint256 commission = gross * 35 / 100;
        require(escrow.credits(address(treasury)) == commission, "split fee loss");
        require(
            escrow.credits(FIRST) + escrow.credits(SECOND) + escrow.credits(THIRD) == gross - commission, "lost dust"
        );
        require(escrow.totalEscrowed() == 0 && escrow.totalCredits() == gross, "retained escrow");
        assertSolvent();
    }

    function assertSolvent() private view {
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "unbalanced escrow");
    }

    function winners(uint256 count) private pure returns (address[] memory ranked) {
        ranked = new address[](count);
        ranked[0] = FIRST;
        if (count >= 2) ranked[1] = SECOND;
        if (count == 3) ranked[2] = THIRD;
    }
}

/// @dev Exercise interleaved partitions, refunds and withdrawals with a shared commission remainder.
contract EscrowActions {
    bytes32 private constant GROUP = "run/task";
    address private constant TREASURY = address(0xFEE);
    Escrow private immutable escrow = new Escrow(TREASURY, DispatCommission.Kind.PercentOfTotal, 3500);
    bytes32[] private pending;
    uint256 private accepted;
    uint256 private opened;
    uint256 private deposited;
    uint256 private withdrawn;

    function fund(uint64 amount) external {
        bytes32 job = bytes32(++opened);
        pending.push(job);
        deposited += amount;
        escrow.open{value: amount}(job, GROUP, amount);
    }

    function finalize(uint256 seed, bool cancel) external {
        if (pending.length == 0) return;
        uint256 index = seed % pending.length;
        bytes32 job = pending[index];
        pending[index] = pending[pending.length - 1];
        pending.pop();
        (,, uint256 balance,) = escrow.pools(job);
        if (cancel) {
            escrow.cancel(job);
            if (balance != 0) escrow.refund(job);
        } else {
            accepted += balance;
            address[] memory ranked = new address[](1);
            ranked[0] = address(this);
            escrow.settle(job, ranked);
        }
    }

    function withdraw() external {
        uint256 amount = escrow.credits(address(this));
        if (amount == 0) return;
        withdrawn += amount;
        escrow.withdraw(payable(address(this)));
    }

    receive() external payable {}

    function checkAccounting() external view {
        require(escrow.credits(TREASURY) == accepted * 35 / 100, "cumulative commission mismatch");
        require(address(escrow).balance + withdrawn == deposited, "lost deposit");
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "unbalanced escrow");
        require(escrow.credits(TREASURY) + escrow.credits(address(this)) == escrow.totalCredits(), "lost credits");
    }
}

contract EscrowInvariantTest {
    EscrowVm private constant vm = EscrowVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    EscrowActions private actions;

    function setUp() public {
        actions = new EscrowActions();
        vm.deal(address(actions), type(uint128).max);
    }

    function targetContracts() external view returns (address[] memory targets) {
        targets = new address[](1);
        targets[0] = address(actions);
    }

    function invariantEscrowAlwaysCoversAllCreditsAndRefunds() public view {
        actions.checkAccounting();
    }
}
