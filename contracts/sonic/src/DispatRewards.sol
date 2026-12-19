// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatExecution as Execution} from "./DispatExecution.sol";
import {DispatTaskGraph as TaskGraph} from "./DispatTaskGraph.sol";

/// @notice Sponsor-funded native-token rewards for accepted open-source build commands.
/// @dev Repository/license eligibility and result verification remain the execution orchestrator's responsibility.
contract DispatRewards {
    enum State {
        None,
        Funded,
        Settled,
        Refundable
    }

    struct Reward {
        uint256 amount;
        State state;
    }

    error InvalidExecution();
    error InvalidReward();
    error NotReady();
    error Unauthorized();
    error InvalidRecipient();
    error TransferFailed();
    error ReentrantWithdrawal();

    /// @notice After this delay from the first funding, sponsors can leave work the orchestrator never resolved.
    uint64 public constant REFUND_DELAY_SECONDS = 30 days;

    Execution public immutable execution;
    mapping(uint256 => mapping(uint16 => Reward)) private rewards;
    mapping(uint256 => mapping(uint16 => uint64)) public refundableAfter;
    mapping(uint256 => mapping(uint16 => mapping(address => uint256))) public contributions;
    mapping(address => uint256) public credits;
    uint256 public totalEscrowed;
    uint256 public totalCredits;
    bool private withdrawing;

    event RewardFunded(uint256 indexed runId, uint16 indexed taskIndex, address indexed sponsor, uint256 amount);
    event RewardSettled(uint256 indexed runId, uint16 indexed taskIndex, address indexed executor, uint256 amount);
    event RewardRefundable(uint256 indexed runId, uint16 indexed taskIndex, uint256 amount);
    event RewardRefunded(uint256 indexed runId, uint16 indexed taskIndex, address indexed sponsor, uint256 amount);
    event Withdrawn(address indexed account, address indexed recipient, uint256 amount);

    constructor(Execution executionContract) {
        if (address(executionContract).code.length == 0) revert InvalidExecution();
        execution = executionContract;
    }

    /// @notice Adds sponsorship before a command's first claim. A retry keeps the same funded pool.
    function fund(uint256 runId, uint16 taskIndex) external payable {
        Reward storage reward = rewards[runId][taskIndex];
        if (msg.value == 0 || (reward.state != State.None && reward.state != State.Funded)) revert InvalidReward();
        Execution.Run memory run = execution.getRun(runId);
        Execution.Task memory task = execution.getTask(runId, taskIndex);
        if (
            run.isFinished || run.isCancelled || task.kind != TaskGraph.Kind.Command
                || task.status != Execution.Status.Pending || task.attempt != 0
                || execution.getRunPolicy(runId).openSourceMetadataHash == bytes32(0)
        ) revert NotReady();
        if (reward.state == State.None) {
            refundableAfter[runId][taskIndex] = uint64(block.timestamp) + REFUND_DELAY_SECONDS;
        }
        reward.amount += msg.value;
        reward.state = State.Funded;
        contributions[runId][taskIndex][msg.sender] += msg.value;
        totalEscrowed += msg.value;
        emit RewardFunded(runId, taskIndex, msg.sender, msg.value);
    }

    /// @notice Anyone can credit the recorded executor after the orchestrator accepts a successful command.
    /// @dev The first GitHub node is free: its success returns the bounty to the sponsor instead.
    function settle(uint256 runId, uint16 taskIndex) external {
        Reward storage reward = requireFunded(runId, taskIndex);
        Execution.Task memory task = execution.getTask(runId, taskIndex);
        if (task.status != Execution.Status.Succeeded) revert NotReady();
        if (task.executor == execution.getRunPolicy(runId).githubNode) {
            reward.state = State.Refundable;
            emit RewardRefundable(runId, taskIndex, reward.amount);
        } else {
            reward.state = State.Settled;
            credit(task.executor, reward.amount);
            emit RewardSettled(runId, taskIndex, task.executor, reward.amount);
        }
    }

    /// @notice Credits the caller's contribution after GitHub success, a finished unsuccessful run, or the refund
    /// delay. After the delay the remaining pool stays payable: a later accepted external success settles it.
    /// @dev Refunds are individual claims, so neither funding nor refunds require looping over contributors.
    function refund(uint256 runId, uint16 taskIndex) external {
        Reward storage reward = rewards[runId][taskIndex];
        if (reward.state == State.None || reward.state == State.Settled) revert InvalidReward();
        uint256 amount = contributions[runId][taskIndex][msg.sender];
        if (amount == 0) revert Unauthorized();
        Execution.Task memory task = execution.getTask(runId, taskIndex);
        if (isRefundableForAll(runId, task)) {
            reward.state = State.Refundable;
        } else if (task.status == Execution.Status.Succeeded || block.timestamp < refundableAfter[runId][taskIndex]) {
            revert NotReady();
        }
        // A refund before the outcome is known leaves the rest of the pool payable to a later accepted executor.
        reward.amount -= amount;
        delete contributions[runId][taskIndex][msg.sender];
        credit(msg.sender, amount);
        emit RewardRefunded(runId, taskIndex, msg.sender, amount);
    }

    /// @notice Withdraws the caller's entire credit to its chosen recipient; failed transfers preserve the credit.
    function withdraw(address payable recipient) external {
        if (withdrawing) revert ReentrantWithdrawal();
        if (recipient == address(0)) revert InvalidRecipient();
        uint256 amount = credits[msg.sender];
        if (amount == 0) revert InvalidReward();
        withdrawing = true;
        credits[msg.sender] = 0;
        totalCredits -= amount;
        (bool success,) = recipient.call{value: amount}("");
        if (!success) revert TransferFailed();
        withdrawing = false;
        emit Withdrawn(msg.sender, recipient, amount);
    }

    function getReward(uint256 runId, uint16 taskIndex) external view returns (Reward memory) {
        return rewards[runId][taskIndex];
    }

    /// @dev Nobody can be paid any more: the GitHub node succeeded, or the run finished without the command.
    function isRefundableForAll(uint256 runId, Execution.Task memory task) private view returns (bool) {
        if (task.status == Execution.Status.Succeeded) {
            return task.executor == execution.getRunPolicy(runId).githubNode;
        }
        return execution.getRun(runId).isFinished;
    }

    function requireFunded(uint256 runId, uint16 taskIndex) private view returns (Reward storage reward) {
        reward = rewards[runId][taskIndex];
        if (reward.state != State.Funded) revert InvalidReward();
    }

    function credit(address recipient, uint256 amount) private {
        totalEscrowed -= amount;
        credits[recipient] += amount;
        totalCredits += amount;
    }
}
