// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {ReputationHistory} from "./DispatMiners.sol";

abstract contract DispatProjects {
    using ReputationHistory for ReputationHistory.Account;

    mapping(address => ReputationHistory.Account) private clients;

    struct Activity {
        uint64 fundedJobs;
        uint64 cancelledJobs;
        uint64 disputes;
    }

    struct Job {
        bool funded;
        bool cancelled;
    }

    mapping(address => Activity) public clientActivity;
    mapping(bytes32 => Job) private jobs;

    event ClientFunded(bytes32 indexed jobId, address indexed client);
    event ClientCancelled(bytes32 indexed jobId, address indexed client);
    event ClientCompleted(bytes32 indexed groupId, address indexed client, address indexed miner, uint8 score);
    event ClientTimedOut(bytes32 indexed jobId, address indexed client, uint8 score);
    event ClientDisputed(bytes32 indexed jobId, address indexed client);

    function clientScore(address client) external view returns (uint8) {
        return clients[client].stats.score;
    }

    function clientHistory(address client) external view returns (ReputationHistory.Stats memory) {
        return clients[client].stats;
    }

    function recordFunding(bytes32 jobId, address client) internal {
        Job storage job = jobs[jobId];
        if (job.funded || job.cancelled) return;
        job.funded = true;
        ++clientActivity[client].fundedJobs;
        emit ClientFunded(jobId, client);
    }

    function recordCancellation(bytes32 jobId, address client) internal {
        if (jobs[jobId].cancelled) return;
        jobs[jobId].cancelled = true;
        ++clientActivity[client].cancelledJobs;
        emit ClientCancelled(jobId, client);
    }

    /// @dev Only the first credited miner of each logical task contributes to client diversity.
    function recordClientSuccess(bytes32 groupId, address client, address miner, uint8 points) internal {
        if (clients[client].recordCompletion(groupId, miner, points)) {
            emit ClientCompleted(groupId, client, miner, clients[client].stats.score);
        }
    }

    function recordDispute(bytes32 jobId, address client) internal {
        ++clientActivity[client].disputes;
        emit ClientDisputed(jobId, client);
    }

    function recordClientTimeout(bytes32 jobId, address client) internal {
        if (clients[client].recordTimeout(jobId)) emit ClientTimedOut(jobId, client, clients[client].stats.score);
    }
}
