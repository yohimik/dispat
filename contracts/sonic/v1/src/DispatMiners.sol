// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

/// @dev The same address has independent histories in its client and miner roles.
library ReputationHistory {
    uint8 private constant MAXIMUM_SCORE_POINTS = 100;
    uint8 private constant SINGLE_PEER_LIMIT_POINTS = 20;
    uint8 private constant ESTABLISHED_LIMIT_POINTS = 50;
    uint8 private constant ESTABLISHED_PEER_COUNT = 2;
    uint8 private constant TRUSTED_PEER_COUNT = 5;
    uint8 private constant DAILY_PEER_LIMIT_POINTS = 5;
    uint8 private constant TIMEOUT_PENALTY_POINTS = 2;
    uint8 private constant EMPTY_COUNT = 0;
    uint256 private constant DAY_SECONDS = 1 days;
    /// @dev Points follow the settled reward, so a score costs the commission on real payments, not only gas.
    uint256 internal constant SCORE_UNIT_WEI = 1 ether;
    uint8 internal constant MAXIMUM_TASK_POINTS = 3;

    struct Stats {
        uint64 completedTasks;
        uint64 timedOutAssignments;
        uint64 distinctPeers;
        uint8 score;
    }

    struct Peer {
        uint64 day;
        uint8 points;
    }

    struct Account {
        Stats stats;
        mapping(address => Peer) peers;
        mapping(bytes32 => bool) completed;
        mapping(bytes32 => bool) penalized;
    }

    /// @notice One point per whole S of the settled reward, at most three per logical task.
    function taskPoints(uint256 rewardWei) internal pure returns (uint8) {
        uint256 points = rewardWei / SCORE_UNIT_WEI;
        return points < MAXIMUM_TASK_POINTS ? uint8(points) : MAXIMUM_TASK_POINTS;
    }

    /// @dev Mark even capped tasks complete so a later partition cannot score again tomorrow. A task paying less
    /// than one point is not recorded at all: unpaid work must not count as history.
    function recordCompletion(Account storage account, bytes32 groupId, address counterparty, uint8 points)
        internal
        returns (bool)
    {
        if (points == EMPTY_COUNT || account.completed[groupId]) return false;
        account.completed[groupId] = true;
        Stats storage stats = account.stats;
        ++stats.completedTasks;
        Peer storage peer = account.peers[counterparty];
        if (peer.points == EMPTY_COUNT) ++stats.distinctPeers;
        uint64 day = uint64(block.timestamp / DAY_SECONDS);
        if (day != peer.day) {
            peer.day = day;
            peer.points = EMPTY_COUNT;
        }
        uint8 earned = DAILY_PEER_LIMIT_POINTS - peer.points;
        if (points < earned) earned = points;
        peer.points += earned;
        uint8 limit = scoreLimit(stats.distinctPeers);
        if (stats.score < limit) stats.score = stats.score + earned < limit ? stats.score + earned : limit;
        return true;
    }

    function scoreLimit(uint64 distinctPeers) private pure returns (uint8) {
        if (distinctPeers < ESTABLISHED_PEER_COUNT) return SINGLE_PEER_LIMIT_POINTS;
        if (distinctPeers < TRUSTED_PEER_COUNT) return ESTABLISHED_LIMIT_POINTS;
        return MAXIMUM_SCORE_POINTS;
    }

    function recordTimeout(Account storage account, bytes32 jobId) internal returns (bool) {
        if (account.penalized[jobId]) return false;
        account.penalized[jobId] = true;
        Stats storage stats = account.stats;
        ++stats.timedOutAssignments;
        stats.score = stats.score > TIMEOUT_PENALTY_POINTS ? stats.score - TIMEOUT_PENALTY_POINTS : EMPTY_COUNT;
        return true;
    }
}

abstract contract DispatMiners {
    using ReputationHistory for ReputationHistory.Account;

    mapping(address => ReputationHistory.Account) private miners;

    event MinerCompleted(bytes32 indexed groupId, address indexed miner, address indexed client, uint8 score);
    event MinerTimedOut(bytes32 indexed jobId, address indexed miner, address indexed client, uint8 score);

    function minerScore(address miner) external view returns (uint8) {
        return miners[miner].stats.score;
    }

    function minerHistory(address miner) external view returns (ReputationHistory.Stats memory) {
        return miners[miner].stats;
    }

    function recordMinerSuccess(bytes32 groupId, address client, address miner, uint8 points) internal {
        if (miners[miner].recordCompletion(groupId, client, points)) {
            emit MinerCompleted(groupId, miner, client, miners[miner].stats.score);
        }
    }

    function recordMinerTimeout(bytes32 jobId, address client, address miner) internal {
        if (miners[miner].recordTimeout(jobId)) emit MinerTimedOut(jobId, miner, client, miners[miner].stats.score);
    }
}
