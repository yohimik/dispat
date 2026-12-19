// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatMiners, ReputationHistory} from "./DispatMiners.sol";
import {DispatProjects} from "./DispatProjects.sol";

/// @notice Settlement and missed deadlines reported by the deploying marketplace.
contract DispatReputation is DispatMiners, DispatProjects {
    address private constant EMPTY_ADDRESS = address(0);
    bytes32 private constant EMPTY_ID = bytes32(0);

    address public immutable marketplace;

    error Unauthorized();
    error InvalidOutcome();

    constructor() {
        marketplace = msg.sender;
    }

    modifier onlyMarketplace(bytes32 identity, address client) {
        if (msg.sender != marketplace) revert Unauthorized();
        if (identity == EMPTY_ID || client == EMPTY_ADDRESS) revert InvalidOutcome();
        _;
    }

    /// @param groupId Commits to client, run and task, excluding partition, replica and attempt.
    /// @param rewardWei The settled gross reward of the job; it sets the points both parties can earn.
    function success(bytes32 groupId, address client, address miner, uint256 rewardWei)
        external
        onlyMarketplace(groupId, client)
    {
        if (miner == EMPTY_ADDRESS || miner == client) revert InvalidOutcome();
        uint8 points = ReputationHistory.taskPoints(rewardWei);
        recordMinerSuccess(groupId, client, miner, points);
        recordClientSuccess(groupId, client, miner, points);
    }

    /// @param jobId Includes partition and attempt. Only a confirmed assignment can time out.
    function timeout(bytes32 jobId, address client, address miner) external onlyMarketplace(jobId, client) {
        if (miner == EMPTY_ADDRESS || miner == client) revert InvalidOutcome();
        recordMinerTimeout(jobId, client, miner);
    }

    /// @notice A dispute costs the paid miner what a timeout costs and is counted publicly against the client.
    function disputed(bytes32 jobId, address client, address miner) external onlyMarketplace(jobId, client) {
        if (miner == EMPTY_ADDRESS || miner == client) revert InvalidOutcome();
        recordMinerTimeout(jobId, client, miner);
        recordDispute(jobId, client);
    }

    function clientTimeout(bytes32 jobId, address client) external onlyMarketplace(jobId, client) {
        recordClientTimeout(jobId, client);
    }

    function funded(bytes32 jobId, address client) external onlyMarketplace(jobId, client) {
        recordFunding(jobId, client);
    }

    function cancelled(bytes32 jobId, address client) external onlyMarketplace(jobId, client) {
        recordCancellation(jobId, client);
    }
}
