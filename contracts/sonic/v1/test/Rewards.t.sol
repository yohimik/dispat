// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {CCMETypes as Types} from "../src/CCMETypes.sol";
import {DispatPlanner} from "../src/DispatPlanner.sol";
import {DispatExecution as Execution} from "../src/DispatExecution.sol";
import {DispatTaskGraph as TaskGraph} from "../src/DispatTaskGraph.sol";
import {DispatRewards as Rewards} from "../src/DispatRewards.sol";

interface RewardsVm {
    function deal(address account, uint256 balance) external;
    function prank(address caller) external;
    function warp(uint256 time) external;
}

contract RewardRejector {
    receive() external payable {
        revert("reject transfer");
    }
}

contract RewardReentrantRecipient {
    Rewards private immutable rewards;
    bool public blocked;

    constructor(Rewards rewardContract) {
        rewards = rewardContract;
    }

    receive() external payable {
        (bool success, bytes memory reason) =
            address(rewards).call(abi.encodeCall(rewards.withdraw, (payable(address(this)))));
        blocked =
            !success && keccak256(reason) == keccak256(abi.encodeWithSelector(Rewards.ReentrantWithdrawal.selector));
    }
}

contract RewardsTest {
    RewardsVm private constant vm = RewardsVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    address private constant GITHUB = address(0xA11CE);
    address private constant WORKER = address(0xB0B);
    address private constant OUTSIDER = address(0xCAFE);
    Execution private execution;
    Rewards private rewards;
    uint256 private runId;

    function setUp() public {
        execution = new Execution(new DispatPlanner());
        rewards = new Rewards(execution);
        vm.prank(GITHUB);
        execution.registerCapacity(1);
        vm.prank(WORKER);
        execution.registerCapacity(1);
        vm.deal(address(this), 100 ether);
        runId = _start("repository", true);
    }

    function testAcceptedBuildPaysOnlyItsExecutorAndCanBeSettledByAnyone() public {
        rewards.fund{value: 2 ether}(runId, 0);
        _completeCommand(WORKER, Execution.Outcome.Success);
        vm.prank(OUTSIDER);
        rewards.settle(runId, 0);
        require(rewards.credits(WORKER) == 2 ether && rewards.credits(OUTSIDER) == 0, "wrong beneficiary");
        require(rewards.getReward(runId, 0).state == Rewards.State.Settled, "not settled");
        require(rewards.totalEscrowed() == 0 && rewards.totalCredits() == 2 ether, "wrong accounting");
        vm.prank(WORKER);
        rewards.withdraw(payable(OUTSIDER));
        require(OUTSIDER.balance == 2 ether && rewards.credits(WORKER) == 0, "withdrawal failed");
        require(address(rewards).balance == 0 && rewards.totalCredits() == 0, "funds retained");
        _reject(abi.encodeCall(rewards.settle, (runId, uint16(0))), Rewards.InvalidReward.selector);
        _rejectValue(abi.encodeCall(rewards.fund, (runId, uint16(0))), 1 ether, Rewards.InvalidReward.selector);
    }

    function testGitHubSuccessReturnsFundingToSponsor() public {
        rewards.fund{value: 1 ether}(runId, 0);
        _completeCommand(GITHUB, Execution.Outcome.Success);
        vm.prank(OUTSIDER);
        rewards.settle(runId, 0);
        require(rewards.totalEscrowed() == 1 ether && rewards.totalCredits() == 0, "refund loop transferred funds");
        rewards.refund(runId, 0);
        require(rewards.credits(address(this)) == 1 ether && rewards.credits(GITHUB) == 0, "github charged");
        require(rewards.getReward(runId, 0).state == Rewards.State.Refundable, "sponsor refund missing");
        _assertSolvent();
    }

    function testDustContributionCannotBlockFundingAndEachSponsorGetsExactRefund() public {
        vm.deal(OUTSIDER, 1);
        vm.prank(OUTSIDER);
        rewards.fund{value: 1}(runId, 0);
        rewards.fund{value: 2 ether}(runId, 0);
        rewards.fund{value: 1 ether}(runId, 0);
        require(rewards.getReward(runId, 0).amount == 3 ether + 1, "front-run blocked funding");
        require(rewards.contributions(runId, 0, address(this)) == 3 ether, "topups not aggregated");
        require(rewards.contributions(runId, 0, OUTSIDER) == 1, "dust contribution lost");
        _completeCommand(GITHUB, Execution.Outcome.Success);
        // A sponsor can refund directly, without a separate settlement transaction or transfer loop.
        rewards.refund(runId, 0);
        require(rewards.credits(address(this)) == 3 ether && rewards.totalEscrowed() == 1, "refund attribution");
        vm.prank(OUTSIDER);
        rewards.refund(runId, 0);
        require(rewards.credits(OUTSIDER) == 1 && rewards.totalEscrowed() == 0, "dust refund wrong");
        require(rewards.contributions(runId, 0, address(this)) == 0, "refunded contribution retained");
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.Unauthorized.selector);
        _assertSolvent();
    }

    function testPaidWorkerReceivesEntireMultiSponsorPool() public {
        vm.deal(OUTSIDER, 1);
        vm.prank(OUTSIDER);
        rewards.fund{value: 1}(runId, 0);
        rewards.fund{value: 2 ether}(runId, 0);
        _completeCommand(WORKER, Execution.Outcome.Success);
        rewards.settle(runId, 0);
        require(rewards.credits(WORKER) == 2 ether + 1, "pool not paid in full");
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.InvalidReward.selector);
        _assertSolvent();
    }

    function testFundingRejectsZeroEffectsPrivateAndLateWork() public {
        _reject(abi.encodeCall(rewards.fund, (runId, uint16(0))), Rewards.InvalidReward.selector);
        _rejectValue(abi.encodeCall(rewards.fund, (runId, uint16(1))), 1 ether, Rewards.NotReady.selector);
        _rejectValue(abi.encodeCall(rewards.fund, (runId, uint16(2))), 1 ether, Rewards.NotReady.selector);
        uint256 privateRun = _start("private-repository", false);
        _rejectValue(abi.encodeCall(rewards.fund, (privateRun, uint16(0))), 1 ether, Rewards.NotReady.selector);
        rewards.fund{value: 1 ether}(runId, 0);
        rewards.fund{value: 2 ether}(runId, 0);
        require(rewards.getReward(runId, 0).amount == 3 ether, "topup missing");
        _completeCommand(WORKER, Execution.Outcome.Failure);
        execution.retryCommand(runId, 0);
        _rejectValue(abi.encodeCall(rewards.fund, (runId, uint16(0))), 1 ether, Rewards.NotReady.selector);
        uint256 lateRun = _start("late-repository", true);
        vm.prank(GITHUB);
        execution.claimCompiled(lateRun, 0);
        _rejectValue(abi.encodeCall(rewards.fund, (lateRun, uint16(0))), 1 ether, Rewards.NotReady.selector);
        _assertSolvent();
    }

    function testProposalsAndUnknownResultsDoNotPayOrRefund() public {
        rewards.fund{value: 1 ether}(runId, 0);
        vm.prank(WORKER);
        uint8 attempt = execution.claimCompiled(runId, 0);
        _reject(abi.encodeCall(rewards.settle, (runId, uint16(0))), Rewards.NotReady.selector);
        vm.prank(WORKER);
        execution.proposeResult(runId, 0, attempt, Execution.Outcome.Unknown, "unresolved");
        _reject(abi.encodeCall(rewards.settle, (runId, uint16(0))), Rewards.NotReady.selector);
        execution.acceptResult(runId, 0, attempt, "unresolved");
        execution.cancel(runId);
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.NotReady.selector);
        _reject(abi.encodeCall(rewards.settle, (runId, uint16(0))), Rewards.NotReady.selector);
        require(rewards.totalEscrowed() == 1 ether && rewards.totalCredits() == 0, "unresolved funds moved");
        execution.resolveUnknown(runId, 0, true, "verified-success");
        execution.finish(runId);
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.NotReady.selector);
        rewards.settle(runId, 0);
        require(rewards.credits(WORKER) == 1 ether, "reconciled worker unpaid");
        _assertSolvent();
    }

    function testCancelledPendingWorkRefundsOnlyAfterFinishAndOnlyToSponsor() public {
        rewards.fund{value: 1 ether}(runId, 0);
        execution.cancel(runId);
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.NotReady.selector);
        execution.finish(runId);
        vm.prank(OUTSIDER);
        (bool success, bytes memory reason) = address(rewards).call(abi.encodeCall(rewards.refund, (runId, uint16(0))));
        require(
            !success && keccak256(reason) == keccak256(abi.encodeWithSelector(Rewards.Unauthorized.selector)),
            "outsider refund"
        );
        rewards.refund(runId, 0);
        require(rewards.credits(address(this)) == 1 ether, "sponsor credit missing");
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.Unauthorized.selector);
        _rejectValue(abi.encodeCall(rewards.fund, (runId, uint16(0))), 1 ether, Rewards.InvalidReward.selector);
        _assertSolvent();
    }

    function testSponsorsLeaveAfterTheRefundDelayWithoutTheOrchestrator() public {
        rewards.fund{value: 1 ether}(runId, 0);
        uint64 deadline = rewards.refundableAfter(runId, 0);
        require(deadline == block.timestamp + rewards.REFUND_DELAY_SECONDS(), "delay starts at the first funding");
        vm.prank(WORKER);
        uint8 attempt = execution.claimCompiled(runId, 0);
        vm.prank(WORKER);
        execution.proposeResult(runId, 0, attempt, Execution.Outcome.Success, "build-result");
        vm.warp(deadline - 1);
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.NotReady.selector);
        vm.warp(deadline);
        rewards.refund(runId, 0);
        require(rewards.credits(address(this)) == 1 ether, "sponsor recovered an unresolved pool");
        execution.acceptResult(runId, 0, attempt, "build-result");
        rewards.settle(runId, 0);
        require(rewards.credits(WORKER) == 0 && rewards.totalEscrowed() == 0, "nothing left for a late result");
        _assertSolvent();
    }

    /// Regression for verify-sol re-verification R1: a 1 wei co-sponsor leaving after the delay must not lock
    /// the other sponsor and the worker once the orchestrator accepts the proposed result.
    function testEarlyRefundLeavesTheRestOfThePoolPayableToALateResult() public {
        address griefer = address(0xBAD);
        rewards.fund{value: 100 ether}(runId, 0);
        vm.deal(griefer, 1);
        vm.prank(griefer);
        rewards.fund{value: 1}(runId, 0);
        vm.prank(WORKER);
        uint8 attempt = execution.claimCompiled(runId, 0);
        vm.prank(WORKER);
        execution.proposeResult(runId, 0, attempt, Execution.Outcome.Success, "build-result");
        vm.warp(rewards.refundableAfter(runId, 0));
        vm.prank(griefer);
        rewards.refund(runId, 0);
        require(rewards.credits(griefer) == 1 && rewards.getReward(runId, 0).amount == 100 ether);
        execution.acceptResult(runId, 0, attempt, "build-result");
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.NotReady.selector);
        vm.prank(OUTSIDER);
        rewards.settle(runId, 0);
        require(rewards.credits(WORKER) == 100 ether && rewards.totalEscrowed() == 0, "worker paid the remainder");
        _assertSolvent();
    }

    /// Random funding, refunds, proposals, acceptance, settlement, cancellation and time; afterwards anyone can
    /// drain the pool: every deposited wei ends paid to the worker or refunded to the sponsor that paid it.
    function testFuzzEveryDepositEndsPaidOrRefunded(uint256 seed) public {
        address[3] memory sponsors = [address(0x5001), address(0x5002), address(0x5003)];
        uint256 deposited;
        uint8 attempt;
        bool proposed;
        for (uint256 step; step < 12; ++step) {
            uint256 action = uint256(keccak256(abi.encode(seed, step)));
            address sponsor = sponsors[action % 3];
            uint256 kind = (action >> 8) % 7;
            if (kind == 0) {
                uint256 amount = 1 + (action >> 16) % 5 ether;
                vm.deal(sponsor, amount);
                vm.prank(sponsor);
                (bool ok,) = address(rewards).call{value: amount}(abi.encodeCall(rewards.fund, (runId, uint16(0))));
                if (ok) deposited += amount;
            } else if (kind == 1) {
                vm.prank(sponsor);
                (bool ok,) = address(rewards).call(abi.encodeCall(rewards.refund, (runId, uint16(0))));
                ok;
            } else if (kind == 2 && !proposed) {
                vm.prank(WORKER);
                try execution.claimCompiled(runId, 0) returns (uint8 claimed) {
                    attempt = claimed;
                    vm.prank(WORKER);
                    execution.proposeResult(runId, 0, attempt, Execution.Outcome.Success, "build-result");
                    proposed = true;
                } catch {}
            } else if (kind == 3 && proposed) {
                try execution.acceptResult(runId, 0, attempt, "build-result") {} catch {}
            } else if (kind == 4) {
                (bool ok,) = address(rewards).call(abi.encodeCall(rewards.settle, (runId, uint16(0))));
                ok;
            } else if (kind == 5) {
                vm.warp(block.timestamp + 10 days);
            } else if (!proposed) {
                try execution.cancel(runId) {} catch {}
            }
            _assertSolvent();
        }
        // Drain: settle an accepted result, otherwise let the delay pass; then every sponsor leaves.
        if (proposed) try execution.acceptResult(runId, 0, attempt, "build-result") {} catch {}
        (bool settled,) = address(rewards).call(abi.encodeCall(rewards.settle, (runId, uint16(0))));
        settled;
        vm.warp(block.timestamp + rewards.REFUND_DELAY_SECONDS());
        uint256 refunded;
        bool paid = rewards.getReward(runId, 0).state == Rewards.State.Settled;
        for (uint256 i; i < 3; ++i) {
            if (paid || rewards.contributions(runId, 0, sponsors[i]) == 0) continue;
            vm.prank(sponsors[i]);
            rewards.refund(runId, 0);
        }
        for (uint256 i; i < 3; ++i) {
            refunded += rewards.credits(sponsors[i]);
        }
        require(rewards.totalEscrowed() == 0, "no wei stays escrowed");
        require(refunded + rewards.credits(WORKER) == deposited, "every wei is paid or refunded");
        _assertSolvent();
    }

    function testAcceptedExternalSuccessStaysPayableAfterTheRefundDelay() public {
        rewards.fund{value: 1 ether}(runId, 0);
        _completeCommand(WORKER, Execution.Outcome.Success);
        vm.warp(rewards.refundableAfter(runId, 0));
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.NotReady.selector);
        vm.prank(OUTSIDER);
        rewards.settle(runId, 0);
        require(rewards.credits(WORKER) == 1 ether, "executor paid without the orchestrator");
        _assertSolvent();
    }

    function testCommandFailureCanRetryWithoutLosingOrDuplicatingReward() public {
        rewards.fund{value: 1 ether}(runId, 0);
        _completeCommand(WORKER, Execution.Outcome.Failure);
        _reject(abi.encodeCall(rewards.settle, (runId, uint16(0))), Rewards.NotReady.selector);
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.NotReady.selector);
        execution.retryCommand(runId, 0);
        _completeCommand(WORKER, Execution.Outcome.Success);
        rewards.settle(runId, 0);
        require(execution.getTask(runId, 0).attempt == 2 && rewards.credits(WORKER) == 1 ether, "retry accounting");
        _assertSolvent();
    }

    function testGitHubFailureThenPaidWorkerRetryPaysEntireMultiSponsorPool() public {
        vm.deal(OUTSIDER, 1);
        vm.prank(OUTSIDER);
        rewards.fund{value: 1}(runId, 0);
        rewards.fund{value: 2 ether}(runId, 0);
        _completeCommand(GITHUB, Execution.Outcome.Failure);
        _reject(abi.encodeCall(rewards.refund, (runId, uint16(0))), Rewards.NotReady.selector);
        execution.retryCommand(runId, 0);
        _completeCommand(WORKER, Execution.Outcome.Success);
        rewards.settle(runId, 0);
        require(execution.getTask(runId, 0).attempt == 2, "missing paid retry");
        require(rewards.credits(WORKER) == 2 ether + 1, "paid retry did not receive entire pool");
        require(rewards.credits(GITHUB) == 0 && rewards.credits(address(this)) == 0, "failed github received reward");
        _assertSolvent();
    }

    function testReconciledCommandFailureCanRefundAfterFinish() public {
        rewards.fund{value: 1 ether}(runId, 0);
        _completeCommand(WORKER, Execution.Outcome.Unknown);
        execution.resolveUnknown(runId, 0, false, "verified-failure");
        execution.cancel(runId);
        execution.finish(runId);
        rewards.refund(runId, 0);
        require(rewards.credits(address(this)) == 1 ether && rewards.credits(WORKER) == 0, "failure reward");
        _assertSolvent();
    }

    function testWithdrawalFailurePreservesCreditAndReentrancyIsRejected() public {
        rewards.fund{value: 1 ether}(runId, 0);
        _completeCommand(WORKER, Execution.Outcome.Success);
        rewards.settle(runId, 0);
        RewardRejector rejector = new RewardRejector();
        vm.prank(WORKER);
        (bool success, bytes memory reason) =
            address(rewards).call(abi.encodeCall(rewards.withdraw, (payable(address(rejector)))));
        require(
            !success && keccak256(reason) == keccak256(abi.encodeWithSelector(Rewards.TransferFailed.selector)),
            "wrong failure"
        );
        require(rewards.credits(WORKER) == 1 ether && rewards.totalCredits() == 1 ether, "failed transfer lost credit");
        RewardReentrantRecipient recipient = new RewardReentrantRecipient(rewards);
        vm.prank(WORKER);
        rewards.withdraw(payable(address(recipient)));
        require(recipient.blocked() && address(recipient).balance == 1 ether, "reentrancy accepted");
        _assertSolvent();
    }

    function testZeroRecipientAndEmptyWithdrawAreRejected() public {
        _reject(abi.encodeCall(rewards.withdraw, (payable(OUTSIDER))), Rewards.InvalidReward.selector);
        rewards.fund{value: 1 ether}(runId, 0);
        _completeCommand(WORKER, Execution.Outcome.Success);
        rewards.settle(runId, 0);
        vm.prank(WORKER);
        (bool success, bytes memory reason) =
            address(rewards).call(abi.encodeCall(rewards.withdraw, (payable(address(0)))));
        require(
            !success && keccak256(reason) == keccak256(abi.encodeWithSelector(Rewards.InvalidRecipient.selector)),
            "zero recipient"
        );
        require(rewards.credits(WORKER) == 1 ether, "credit changed");
    }

    function testFuzzRewardConservation(uint96 rawAmount, bool githubBuild, bool successful) public {
        uint256 amount = uint256(rawAmount) + 1;
        vm.deal(address(this), amount);
        rewards.fund{value: amount}(runId, 0);
        _assertSolvent();
        _completeCommand(
            githubBuild ? GITHUB : WORKER, successful ? Execution.Outcome.Success : Execution.Outcome.Failure
        );
        address beneficiary;
        if (successful) {
            rewards.settle(runId, 0);
            beneficiary = githubBuild ? address(this) : WORKER;
            if (githubBuild) rewards.refund(runId, 0);
        } else {
            execution.cancel(runId);
            execution.finish(runId);
            rewards.refund(runId, 0);
            beneficiary = address(this);
        }
        _assertSolvent();
        require(rewards.credits(beneficiary) == amount, "credit not conserved");
        vm.prank(beneficiary);
        rewards.withdraw(payable(OUTSIDER));
        require(OUTSIDER.balance == amount, "withdraw not conserved");
        _assertSolvent();
    }

    function _start(bytes32 repository, bool openSource) private returns (uint256) {
        Execution.Start memory request;
        request.mode = Execution.Mode.Compilation;
        request.snapshot.packages = new Types.Package[](1);
        request.snapshot.packages[0] = Types.Package("core", Types.Version(0, 1, 0, 0, 0), true);
        request.snapshot.commits = new Types.Commit[](1);
        request.snapshot.commits[0] = Types.Commit("root", 0);
        request.snapshot.units = new Types.Unit[](1);
        request.snapshot.units[0].unitIndex = 1;
        request.snapshot.units[0].scope = 1;
        request.snapshot.units[0].bump = Types.Bump.Minor;
        request.tasks = new TaskGraph.Descriptor[](3);
        request.tasks[0] = TaskGraph.Descriptor(0, TaskGraph.Kind.Command, "build", 0);
        request.tasks[1] = TaskGraph.Descriptor(0, TaskGraph.Kind.Publish, "publish", 1);
        request.tasks[2] = TaskGraph.Descriptor(0, TaskGraph.Kind.Record, "record", 2);
        request.nodes = new address[](2);
        request.nodes[0] = GITHUB;
        request.nodes[1] = WORKER;
        request.repositories = new bytes32[](1);
        request.repositories[0] = repository;
        request.maxAttempts = 3;
        Execution.RunPolicy memory policy;
        policy.githubNode = GITHUB;
        if (openSource) policy.openSourceMetadataHash = keccak256("repository+revision+license");
        return execution.startWithPolicy(request, policy);
    }

    function _completeCommand(address node, Execution.Outcome outcome) private {
        vm.prank(node);
        uint8 attempt = execution.claimCompiled(runId, 0);
        vm.prank(node);
        execution.proposeResult(runId, 0, attempt, outcome, "build-result");
        execution.acceptResult(runId, 0, attempt, "build-result");
    }

    function _reject(bytes memory callData, bytes4 selector) private {
        _rejectValue(callData, 0, selector);
    }

    function _rejectValue(bytes memory callData, uint256 value, bytes4 selector) private {
        (bool success, bytes memory reason) = address(rewards).call{value: value}(callData);
        require(!success && keccak256(reason) == keccak256(abi.encodeWithSelector(selector)), "wrong reward rejection");
    }

    function _assertSolvent() private view {
        require(address(rewards).balance == rewards.totalEscrowed() + rewards.totalCredits(), "escrow insolvency");
    }
}
