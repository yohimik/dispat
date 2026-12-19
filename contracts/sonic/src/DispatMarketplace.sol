// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "./MarketTypes.sol";
import {DispatVerification} from "./DispatVerification.sol";
import {DispatEscrow} from "./DispatEscrow.sol";
import {DispatReputation} from "./DispatReputation.sol";

/// @notice Permissionless job offers. The opening client is the first node and attests the Git result off-chain.
contract DispatMarketplace is DispatVerification {
    uint64 public constant RESERVATION_SECONDS = 5 minutes;
    uint64 public constant DISCLOSURE_SECONDS = 1 minutes;
    uint64 public constant ACCEPTANCE_SECONDS = 1 minutes;
    uint64 private constant FINALIZATION_SECONDS = DISCLOSURE_SECONDS + ACCEPTANCE_SECONDS;
    // Bound how long a silent committed miner can hold escrow, and refuse durations given in milliseconds.
    uint64 public constant MAXIMUM_TIMEOUT_SECONDS = 1 days;
    uint64 public constant MAXIMUM_LIFETIME_SECONDS = 7 days;
    uint64 public constant DISPUTE_SECONDS = 7 days;
    uint8 private constant MAXIMUM_REPUTATION_POINTS = 100;
    uint8 private constant FIRST_ATTEMPT = 1;
    uint8 private constant MAXIMUM_ATTEMPTS = 64;
    uint8 private constant TRUSTED_MATCH_COUNT = 1;
    uint256 private constant MAXIMUM_BATCH_SIZE = 32;
    // At 32 wei even the smallest three-way payment has distinct nonzero ranked credits.
    uint256 public constant MINIMUM_REWARD_WEI = 32;

    enum Status {
        Missing,
        Open,
        Accepted,
        Cancelled,
        Expired
    }

    struct Job {
        MarketTypes.JobSpec spec;
        address client;
        bytes32 groupId;
        Status status;
        bytes32 result;
    }

    DispatEscrow public immutable escrow;
    DispatReputation public immutable reputation;
    mapping(bytes32 => Job) private jobs;
    mapping(bytes32 => bytes32) private lastAttempt;
    mapping(bytes32 => bool) private fundingRecorded;
    mapping(bytes32 => uint64) public settledAt;
    mapping(bytes32 => mapping(address => bool)) private disputed;

    error InvalidJob();
    error Unauthorized();
    error Unfunded();
    error Ineligible();
    error NotReady();

    event JobOpened(bytes32 indexed jobId, address indexed client, bytes32 indexed groupId);
    event Claimed(bytes32 indexed jobId, address indexed miner);
    event ClaimReleased(bytes32 indexed jobId, address indexed miner);
    event Assigned(bytes32 indexed jobId, address indexed miner, uint64 deadline);
    event AssignmentTimedOut(bytes32 indexed jobId, address indexed miner);
    event CommandFailed(bytes32 indexed jobId, address indexed miner, bytes32 evidenceHash);
    event FailureExcused(bytes32 indexed jobId, address indexed miner);
    event ResultOutvoted(bytes32 indexed jobId, address indexed miner);
    event ResultDisputed(bytes32 indexed jobId, address indexed miner, bytes32 evidenceHash);
    event DisagreementRecorded(bytes32 indexed jobId);
    event DisagreementRefuted(bytes32 indexed jobId);
    event JobAccepted(bytes32 indexed jobId, bytes32 indexed digest);
    event JobCancelled(bytes32 indexed jobId);
    event JobExpired(bytes32 indexed jobId);

    constructor(address treasury) {
        escrow = new DispatEscrow(treasury);
        reputation = new DispatReputation();
    }

    function getJob(bytes32 jobId) external view returns (Job memory) {
        return jobs[jobId];
    }

    function openJob(MarketTypes.JobSpec calldata spec) external payable returns (bytes32) {
        return open(spec, msg.value);
    }

    /// @notice Batches are fully funded by the client. A single offer can instead be funded by sponsors.
    function openJobs(MarketTypes.JobSpec[] calldata specs) external payable returns (bytes32[] memory ids) {
        if (specs.length == 0 || specs.length > MAXIMUM_BATCH_SIZE) revert InvalidJob();
        ids = new bytes32[](specs.length);
        uint256 total;
        for (uint256 i; i < specs.length; ++i) {
            total += specs[i].reward;
            if (total > msg.value) revert Unfunded();
            ids[i] = open(specs[i], specs[i].reward);
        }
        if (total != msg.value) revert InvalidJob();
    }

    function open(MarketTypes.JobSpec calldata spec, uint256 deposit) private returns (bytes32 jobId) {
        validateSpec(spec);
        bytes32 groupId = keccak256(abi.encode(msg.sender, spec.run, spec.task));
        bytes32 partition = keccak256(abi.encode(groupId, spec.partition));
        Job storage prior = jobs[lastAttempt[partition]];
        if (
            prior.status == Status.Open || prior.status == Status.Accepted
                || spec.attempt != prior.spec.attempt + FIRST_ATTEMPT
        ) {
            revert InvalidJob();
        }
        jobId = keccak256(abi.encode(block.chainid, address(this), msg.sender, spec));
        lastAttempt[partition] = jobId;
        jobs[jobId] = Job(spec, msg.sender, groupId, Status.Open, EMPTY_HASH);
        escrow.open{value: deposit}(jobId, groupId, spec.reward, msg.sender);
        if (deposit == spec.reward) recordFunding(jobId);
        emit JobOpened(jobId, msg.sender, groupId);
    }

    function validateSpec(MarketTypes.JobSpec calldata spec) private view {
        if (spec.run == EMPTY_HASH || spec.task == EMPTY_HASH || spec.recipe == EMPTY_HASH || spec.policy == EMPTY_HASH)
        {
            revert InvalidJob();
        }
        if (
            spec.timeout == 0 || spec.timeout > MAXIMUM_TIMEOUT_SECONDS
                || block.timestamp + spec.timeout + FINALIZATION_SECONDS >= spec.expiresAt
                || spec.expiresAt > block.timestamp + MAXIMUM_LIFETIME_SECONDS
        ) revert InvalidJob();
        if (spec.minimumReputation > MAXIMUM_REPUTATION_POINTS || spec.attempt > MAXIMUM_ATTEMPTS) revert InvalidJob();
        if (spec.reward != 0 && spec.reward < MINIMUM_REWARD_WEI) revert InvalidJob();
        if (spec.matches == 0 || spec.matches > spec.maximumMiners || spec.maximumMiners > MAXIMUM_ASSIGNMENTS) {
            revert InvalidJob();
        }
        if (spec.matches == TRUSTED_MATCH_COUNT && spec.maximumMiners != TRUSTED_MATCH_COUNT) revert InvalidJob();
    }

    function recordFunding(bytes32 jobId) private {
        Job storage job = jobs[jobId];
        if (fundingRecorded[jobId] || job.spec.reward == 0) return;
        fundingRecorded[jobId] = true;
        reputation.funded(jobId, job.client);
    }

    /// @dev Reservations consume no active slot. Unconfirmed applicants cannot block a different eligible operator.
    function claim(bytes32 jobId) external {
        Job storage job = requireAdmission(jobId, msg.sender);
        if (!escrow.isFunded(jobId)) revert Unfunded();
        recordFunding(jobId);
        Assignment storage assignment = rounds[jobId].assignments[msg.sender];
        if (
            assignment.phase != Phase.Missing
                && (assignment.phase != Phase.Reserved || block.timestamp < assignment.deadline)
        ) {
            revert InvalidAssignment();
        }
        assignment.phase = Phase.Reserved;
        uint64 lastStart = job.spec.expiresAt - FINALIZATION_SECONDS - job.spec.timeout;
        uint256 limit = block.timestamp + RESERVATION_SECONDS;
        assignment.deadline = limit < lastStart ? uint64(limit) : lastStart;
        emit Claimed(jobId, msg.sender);
    }

    function releaseClaim(bytes32 jobId) external {
        if (rounds[jobId].assignments[msg.sender].phase != Phase.Reserved) revert InvalidAssignment();
        delete rounds[jobId].assignments[msg.sender];
        emit ClaimReleased(jobId, msg.sender);
    }

    /// @notice Called after the client durably authorizes this exact Git pickup.
    function confirm(bytes32 jobId, address miner) external {
        Job storage job = requireAdmission(jobId, miner);
        if (job.client != msg.sender) revert Unauthorized();
        if (!escrow.isFunded(jobId)) revert Unfunded();
        Round storage round = rounds[jobId];
        Assignment storage assignment = round.assignments[miner];
        if (assignment.phase != Phase.Reserved || block.timestamp >= assignment.deadline) revert InvalidAssignment();
        round.active.push(miner);
        assignment.phase = Phase.Executing;
        assignment.deadline = uint64(block.timestamp) + job.spec.timeout;
        emit Assigned(jobId, miner, assignment.deadline);
    }

    function requireAdmission(bytes32 jobId, address miner) private view returns (Job storage job) {
        job = requireOpen(jobId);
        Round storage round = rounds[jobId];
        if (round.closed || round.active.length >= job.spec.maximumMiners) revert NotReady();
        // A slot beyond the quorum exists only to resolve a disagreement the client recorded.
        if (round.active.length >= job.spec.matches && !round.disagreement) revert NotReady();
        if (block.timestamp + job.spec.timeout + FINALIZATION_SECONDS >= job.spec.expiresAt) revert NotReady();
        // A sponsor of the job, like its client, cannot also be paid to mine it.
        if (
            job.client == miner || escrow.contributions(jobId, miner) != 0
                || reputation.minerScore(miner) < job.spec.minimumReputation
        ) revert Ineligible();
    }

    /// @notice The client records that the first committed results disagree, which opens the slot beyond the
    /// quorum. A claim the reveals refute pays only the first committers and costs the client two points.
    function recordDisagreement(bytes32 jobId) external {
        Job storage job = requireOpen(jobId);
        if (job.client != msg.sender) revert Unauthorized();
        Round storage round = rounds[jobId];
        if (
            round.closed || round.disagreement || job.spec.matches == job.spec.maximumMiners
                || round.active.length != job.spec.matches || round.commitmentOrder.length != job.spec.matches
        ) revert NotReady();
        round.disagreement = true;
        emit DisagreementRecorded(jobId);
    }

    function isRefuted(Round storage round, uint8 quorum, bytes32 digest) private view returns (bool) {
        if (round.commitmentOrder.length < quorum) return false;
        for (uint256 i; i < quorum; ++i) {
            if (round.assignments[round.commitmentOrder[i]].digest != digest) return false;
        }
        return true;
    }

    function firstRanks(address[] memory ranked, uint8 quorum) private pure returns (address[] memory first) {
        first = new address[](quorum);
        for (uint256 i; i < quorum; ++i) {
            first[i] = ranked[i];
        }
    }

    /// @notice Seal a complete matching pair early, or first invite a third miner on encrypted evidence of disagreement.
    function seal(bytes32 jobId) external {
        Job storage job = requireOpen(jobId);
        if (job.client != msg.sender) revert Unauthorized();
        Round storage round = rounds[jobId];
        if (round.commitmentOrder.length < job.spec.matches || round.active.length != round.commitmentOrder.length) {
            revert NotReady();
        }
        closeAdmission(jobId);
    }

    function reveal(bytes32 jobId, bytes32 digest, bytes32 salt) external {
        requireOpen(jobId);
        if (!isDisclosable(jobId)) revert NotReady();
        closeAdmission(jobId);
        disclose(jobId, digest, salt);
    }

    /// @notice A miner reveals once admission closed, every slot committed, or the forced window opened.
    function isDisclosable(bytes32 jobId) public view returns (bool) {
        Job storage job = jobs[jobId];
        if (job.status != Status.Open || block.timestamp >= job.spec.expiresAt - ACCEPTANCE_SECONDS) return false;
        Round storage round = rounds[jobId];
        return round.closed || round.commitmentOrder.length == job.spec.maximumMiners
            || block.timestamp >= job.spec.expiresAt - FINALIZATION_SECONDS;
    }

    /// @notice True when accept would settle now: a revealed quorum and no other miner still inside its window.
    function isAcceptable(bytes32 jobId, bytes32 digest) external view returns (bool) {
        Job storage job = jobs[jobId];
        if (job.status != Status.Open || block.timestamp >= job.spec.expiresAt) return false;
        Round storage round = rounds[jobId];
        if (matching(round, digest).length < job.spec.matches) return false;
        for (uint256 i; i < round.active.length; ++i) {
            Assignment storage assignment = round.assignments[round.active[i]];
            if (assignment.phase != Phase.Revealed && block.timestamp < timeoutAt(job, round, assignment)) {
                return false;
            }
        }
        return true;
    }

    /// @notice Anyone settles a disclosed quorum: once it is revealed, payment no longer depends on the client.
    function accept(bytes32 jobId, bytes32 digest) public {
        Job storage job = requireOpen(jobId);
        address[] memory ranked = matching(rounds[jobId], digest);
        if (ranked.length < job.spec.matches) revert NotReady();
        // A committed miner keeps its rank only by disclosing inside its window; after it, it is timed out.
        settleTimeouts(jobId, job);
        pay(jobId, job, digest, ranked);
    }

    function pay(bytes32 jobId, Job storage job, bytes32 digest, address[] memory ranked) private {
        Round storage round = rounds[jobId];
        if (round.disagreement && isRefuted(round, job.spec.matches, digest)) {
            // The first committers agreed after all: the extra slot was not needed. Pay only them, so a wallet of
            // the client's own admitted on a false claim recovers nothing, and charge the client for the claim.
            ranked = firstRanks(ranked, job.spec.matches);
            reputation.clientTimeout(jobId, job.client);
            emit DisagreementRefuted(jobId);
        }
        settledAt[jobId] = uint64(block.timestamp);
        job.status = Status.Accepted;
        job.result = digest;
        escrow.settle(jobId, ranked);
        for (uint256 i; i < ranked.length; ++i) {
            reputation.success(job.groupId, job.client, ranked[i], job.spec.reward);
        }
        // A disclosed result outvoted by the quorum costs what a missed deadline costs.
        for (uint256 i; i < round.active.length; ++i) {
            address miner = round.active[i];
            if (round.assignments[miner].digest == digest) continue;
            reputation.timeout(jobId, job.client, miner);
            emit ResultOutvoted(jobId, miner);
        }
        emit JobAccepted(jobId, digest);
    }

    function acceptJobs(bytes32[] calldata ids, bytes32[] calldata digests) external {
        if (ids.length == 0 || ids.length > MAXIMUM_BATCH_SIZE || ids.length != digests.length) revert InvalidJob();
        for (uint256 i; i < ids.length; ++i) {
            accept(ids[i], digests[i]);
        }
    }

    function cancel(bytes32 jobId) external {
        Job storage job = requireOpen(jobId);
        if (job.client != msg.sender) revert Unauthorized();
        if (rounds[jobId].active.length != 0) revert NotReady();
        job.status = Status.Cancelled;
        escrow.cancel(jobId);
        reputation.cancelled(jobId, job.client);
        emit JobCancelled(jobId);
    }

    /// @notice Anyone ends an elapsed job. A disclosed quorum is paid; otherwise the sponsors are refunded.
    function expire(bytes32 jobId) external {
        Job storage job = jobs[jobId];
        if (job.status != Status.Open || block.timestamp < job.spec.expiresAt) revert NotReady();
        settleTimeouts(jobId, job);
        Round storage round = rounds[jobId];
        bytes32 digest = quorumDigest(round, job.spec.matches);
        if (digest != EMPTY_HASH) return pay(jobId, job, digest, matching(round, digest));
        job.status = Status.Expired;
        escrow.cancel(jobId);
        emit JobExpired(jobId);
    }

    /// @notice The client disputes a paid miner whose delivered result does not match the accepted digest. A dispute
    /// moves no money: it costs the miner two points and is counted publicly against the client.
    function dispute(bytes32 jobId, address miner, bytes32 evidenceHash) external {
        Job storage job = jobs[jobId];
        if (job.client != msg.sender) revert Unauthorized();
        if (job.status != Status.Accepted || block.timestamp >= settledAt[jobId] + DISPUTE_SECONDS) revert NotReady();
        if (evidenceHash == EMPTY_HASH || rounds[jobId].assignments[miner].digest != job.result) {
            revert InvalidResult();
        }
        if (disputed[jobId][miner]) revert InvalidAssignment();
        disputed[jobId][miner] = true;
        reputation.disputed(jobId, job.client, miner);
        emit ResultDisputed(jobId, miner, evidenceHash);
    }

    /// @notice Reports a failed command with the hash of its signed evidence. The slot stays held: the evidence is
    /// verifiable only off-chain, so a failure the client does not excuse times out like a missed deadline.
    function reportFailure(bytes32 jobId, bytes32 evidenceHash) external {
        requireOpen(jobId);
        Assignment storage assignment = rounds[jobId].assignments[msg.sender];
        if (assignment.phase != Phase.Executing || block.timestamp >= assignment.deadline) revert InvalidAssignment();
        if (evidenceHash == EMPTY_HASH) revert InvalidResult();
        assignment.phase = Phase.Failed;
        assignment.commitment = evidenceHash;
        emit CommandFailed(jobId, msg.sender, evidenceHash);
    }

    /// @notice The client verified the reported failure: the miner leaves without payment or penalty.
    function excuseFailure(bytes32 jobId, address miner) external {
        Job storage job = requireOpen(jobId);
        if (job.client != msg.sender) revert Unauthorized();
        Round storage round = rounds[jobId];
        if (round.assignments[miner].phase != Phase.Failed) revert InvalidAssignment();
        for (uint256 i; i < round.active.length; ++i) {
            if (round.active[i] != miner) continue;
            removeActive(round, i);
            emit FailureExcused(jobId, miner);
            return;
        }
        revert InvalidAssignment();
    }

    /// @notice A sponsor, the client included, takes its deposit back while no miner holds a confirmed slot.
    function withdrawFunding(bytes32 jobId) external {
        requireOpen(jobId);
        if (rounds[jobId].active.length != 0) revert NotReady();
        escrow.release(jobId, msg.sender);
    }

    /// @dev Financial expiry is independent from the off-chain process and its physical capacity lease.
    function timeoutAssignment(bytes32 jobId, address miner) external {
        Job storage job = requireOpen(jobId);
        Round storage round = rounds[jobId];
        for (uint256 i; i < round.active.length; ++i) {
            if (round.active[i] != miner) continue;
            removeTimedOut(jobId, job, i);
            return;
        }
        revert InvalidAssignment();
    }

    function settleTimeouts(bytes32 jobId, Job storage job) private {
        Round storage round = rounds[jobId];
        for (uint256 i = round.active.length; i > 0;) {
            --i;
            if (round.assignments[round.active[i]].phase != Phase.Revealed) removeTimedOut(jobId, job, i);
        }
    }

    function removeTimedOut(bytes32 jobId, Job storage job, uint256 index) private {
        Round storage round = rounds[jobId];
        address miner = round.active[index];
        Assignment storage assignment = round.assignments[miner];
        if (block.timestamp < timeoutAt(job, round, assignment)) revert NotReady();
        assignment.phase = Phase.TimedOut;
        removeActive(round, index);
        reputation.timeout(jobId, job.client, miner);
        emit AssignmentTimedOut(jobId, miner);
    }

    /// @dev Once admission closes, a committed miner has one disclosure window instead of waiting for the forced one.
    function timeoutAt(Job storage job, Round storage round, Assignment storage assignment)
        private
        view
        returns (uint64)
    {
        if (assignment.phase == Phase.Executing || assignment.phase == Phase.Failed) return assignment.deadline;
        if (assignment.phase != Phase.Committed) revert InvalidAssignment();
        uint64 forced = job.spec.expiresAt - ACCEPTANCE_SECONDS;
        if (!round.closed) return forced;
        uint64 window = round.closedAt + DISCLOSURE_SECONDS;
        return window < forced ? window : forced;
    }

    function removeActive(Round storage round, uint256 index) private {
        round.active[index] = round.active[round.active.length - 1];
        round.active.pop();
    }

    function requireOpen(bytes32 jobId) private view returns (Job storage job) {
        job = jobs[jobId];
        if (job.status != Status.Open || block.timestamp >= job.spec.expiresAt) revert InvalidJob();
    }
}
