// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

/// @dev Admission closes before the first disclosure. Only verified reveals participate in ranking.
abstract contract DispatVerification {
    uint8 internal constant MAXIMUM_ASSIGNMENTS = 3;
    bytes32 internal constant EMPTY_HASH = bytes32(0);

    enum Phase {
        Missing,
        Reserved,
        Executing,
        Committed,
        Revealed,
        TimedOut,
        Failed,
        Released
    }

    struct Assignment {
        Phase phase;
        uint64 deadline;
        bytes32 commitment;
        bytes32 digest;
    }

    struct Round {
        address[] active;
        address[] commitmentOrder;
        bool closed;
        uint64 closedAt;
        bool disagreement;
        mapping(address => Assignment) assignments;
    }

    error InvalidResult();
    error InvalidAssignment();

    event ResultCommitted(bytes32 indexed jobId, address indexed miner, bytes32 commitment);
    event ResultRevealed(bytes32 indexed jobId, address indexed miner, bytes32 digest);
    event AdmissionClosed(bytes32 indexed jobId);

    mapping(bytes32 => Round) internal rounds;

    function getAssignment(bytes32 jobId, address miner) external view returns (Assignment memory) {
        return rounds[jobId].assignments[miner];
    }

    function getRound(bytes32 jobId) external view returns (address[] memory, address[] memory, bool) {
        Round storage round = rounds[jobId];
        return (round.active, round.commitmentOrder, round.closed);
    }

    function computeCommitment(bytes32 jobId, address miner, bytes32 digest, bytes32 salt)
        public
        view
        returns (bytes32)
    {
        return keccak256(abi.encode(block.chainid, address(this), jobId, miner, digest, salt));
    }

    function commitResult(bytes32 jobId, bytes32 commitment) external {
        Round storage round = rounds[jobId];
        Assignment storage assignment = round.assignments[msg.sender];
        if (assignment.phase != Phase.Executing || block.timestamp >= assignment.deadline) revert InvalidAssignment();
        if (commitment == EMPTY_HASH) revert InvalidResult();

        assignment.phase = Phase.Committed;
        assignment.commitment = commitment;
        lockForCommitment(jobId, msg.sender, round.commitmentOrder.length);
        round.commitmentOrder.push(msg.sender);
        emit ResultCommitted(jobId, msg.sender, commitment);
    }

    /// @dev A bonded job locks the committing miner's stake for the share its rank can earn.
    function lockForCommitment(bytes32 jobId, address miner, uint256 rank) internal virtual;

    function closeAdmission(bytes32 jobId) internal {
        Round storage round = rounds[jobId];
        if (round.closed) return;
        round.closed = true;
        round.closedAt = uint64(block.timestamp);
        emit AdmissionClosed(jobId);
    }

    function disclose(bytes32 jobId, bytes32 digest, bytes32 salt) internal {
        Assignment storage assignment = rounds[jobId].assignments[msg.sender];
        if (assignment.phase != Phase.Committed) revert InvalidAssignment();
        if (
            digest == EMPTY_HASH || salt == EMPTY_HASH
                || computeCommitment(jobId, msg.sender, digest, salt) != assignment.commitment
        ) {
            revert InvalidResult();
        }
        assignment.phase = Phase.Revealed;
        assignment.digest = digest;
        emit ResultRevealed(jobId, msg.sender, digest);
    }

    /// @dev Iteration is bounded by the maximum of three commitments per job.
    function matching(Round storage round, bytes32 digest) internal view returns (address[] memory) {
        if (digest == EMPTY_HASH) revert InvalidResult();
        address[] memory ordered = round.commitmentOrder;
        uint256 count;
        for (uint256 i; i < ordered.length; ++i) {
            if (round.assignments[ordered[i]].digest == digest) ordered[count++] = ordered[i];
        }
        address[] memory ranked = new address[](count);
        for (uint256 i; i < count; ++i) {
            ranked[i] = ordered[i];
        }
        return ranked;
    }

    /// @dev A supported policy admits at most one digest with a quorum, because twice the matches exceeds the slots.
    function quorumDigest(Round storage round, uint8 requiredMatches) internal view returns (bytes32) {
        for (uint256 i; i < round.commitmentOrder.length; ++i) {
            bytes32 digest = round.assignments[round.commitmentOrder[i]].digest;
            if (digest != EMPTY_HASH && matching(round, digest).length >= requiredMatches) return digest;
        }
        return EMPTY_HASH;
    }
}
