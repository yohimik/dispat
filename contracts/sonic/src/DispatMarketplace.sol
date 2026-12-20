// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "./MarketTypes.sol";
import {DispatVerification} from "./DispatVerification.sol";
import {DispatEscrow} from "./DispatEscrow.sol";
import {DispatReputation} from "./DispatReputation.sol";
import {DispatStake} from "./DispatStake.sol";
import {DispatJury} from "./DispatJury.sol";
import {DispatBondedSettlement as Settlement} from "./DispatBondedSettlement.sol";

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
    uint8 public constant MINIMUM_STAKE_MULTIPLE = 3;
    /// @notice Three miners need a larger multiple: at 5 the last rank's lock covers one fee plus the two other
    /// ranks' shares grossed up by their commission, which a silent committer owes.
    uint8 public constant MINIMUM_TRIO_STAKE_MULTIPLE = 5;
    uint8 public constant MAXIMUM_STAKE_MULTIPLE = 19;
    uint64 public constant MINIMUM_CHALLENGE_SECONDS = 1 hours;
    uint64 public constant MAXIMUM_CHALLENGE_SECONDS = 3 days;
    uint256 public constant JUROR_FEE_BPS = 500;
    uint256 public constant MINIMUM_JUROR_FEE_WEI = 0.1 ether;
    uint256 private constant NET_BPS = 6500;
    uint256 private constant FULL_BPS = 10000;
    uint64 private constant JURY_MARGIN_SECONDS = 1 hours;
    /// @dev DispatJury.JURY_SIZE.
    uint256 private constant JURY_SIZE = 5;

    /// @dev Below 2 S the fee floor exceeds 5 % of the reward and the losers' stake does not fund the jury.
    uint256 private constant MINIMUM_BONDED_REWARD = 2 ether;
    uint64 private constant MINIMUM_BONDED_DISCLOSURE_SECONDS = 10 minutes;
    uint64 private constant MAXIMUM_BONDED_DISCLOSURE_SECONDS = 1 days;
    uint256 private constant MAXIMUM_LOCATION_BYTES = 16384;

    enum Status {
        Missing,
        Open,
        Accepted,
        Cancelled,
        Expired,
        Challengeable,
        Disputed,
        /// @dev A bonded job ended by a silent committer: sponsors refunded, the disclosers' compensation held for
        /// the challenge window while their digest can be challenged like a paid one.
        Silenced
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
    DispatStake public immutable stake;
    DispatJury public immutable jury;
    mapping(bytes32 => mapping(address => uint256)) public locks;
    mapping(bytes32 => uint64) public disclosedAt;
    mapping(bytes32 => address) public challengers;
    /// @notice The block a job was created in: its juries count juror bonds as they stood before it.
    mapping(bytes32 => uint64) public createdBlock;
    /// @notice Jobs ended by a silent committer, whose disclosers' compensation is held for the challenge window.
    mapping(bytes32 => bool) public silenced;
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
    event JobChallengeable(bytes32 indexed jobId, bytes32 indexed digest, uint64 finalizableAt);
    /// @notice Emitted by DispatBondedSettlement: the job became Silenced with `digest` held until `finalizableAt`.
    event JobSilenced(bytes32 indexed jobId, bytes32 indexed digest, uint64 finalizableAt);
    event JobDisputed(bytes32 indexed jobId, address indexed challenger);
    event JobResolved(bytes32 indexed jobId, bool hasMajority, bytes32 verdict);
    event InputsAnnounced(bytes32 indexed jobId, address indexed announcer, string location);

    /// @dev The jury is deployed first; only a marketplace deployed in a transaction of the jury's own deployer can
    /// attach it, once, and the vault accepts only a jury with the pinned code. A marketplace whose jury is already
    /// attached fails to deploy, so a deployed pair always points at each other.
    constructor(address treasury, DispatJury juryContract) {
        escrow = new DispatEscrow(treasury);
        reputation = new DispatReputation();
        stake = new DispatStake();
        jury = juryContract;
        juryContract.attach(stake);
        stake.setJury(address(juryContract));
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
        createdBlock[jobId] = uint64(block.number);
        jobs[jobId] = Job(spec, msg.sender, groupId, Status.Open, EMPTY_HASH);
        escrow.open{value: deposit}(jobId, groupId, spec.reward, msg.sender);
        if (deposit == spec.reward) {
            recordFunding(jobId);
            reserve(jobId);
        }
        emit JobOpened(jobId, msg.sender, groupId);
    }

    /// @notice The escrow reports that sponsors completed a job's funding.
    function funded(bytes32 jobId) external {
        if (msg.sender != address(escrow)) revert Unauthorized();
        requireOpen(jobId);
        reserve(jobId);
    }

    /// @dev A bonded job reserves juror bond for both of its rounds from the moment it is fully funded until it ends
    /// or its funding is withdrawn (DispatJury.admit): an unfunded job holds no reservation and admits no miner.
    function reserve(bytes32 jobId) private {
        Job storage job = jobs[jobId];
        if (job.spec.bonded) jury.admit(jobId, job.client, jurorFee(jobId), createdBlock[jobId]);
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
        if (!spec.bonded) {
            if (spec.stakeMultiple != 0 || spec.challengeWindow != 0 || spec.disclosureWindow != 0) {
                revert InvalidJob();
            }
            return;
        }
        // Two independent runs must agree before a bonded payout, and the jury replaces the third slot.
        if (
            spec.matches == TRUSTED_MATCH_COUNT || spec.maximumMiners != spec.matches || spec.minimumReputation != 0
                || spec.reward < MINIMUM_BONDED_REWARD || spec.stakeMultiple < MINIMUM_STAKE_MULTIPLE
                || spec.matches == MAXIMUM_ASSIGNMENTS && spec.stakeMultiple < MINIMUM_TRIO_STAKE_MULTIPLE
                || spec.stakeMultiple > MAXIMUM_STAKE_MULTIPLE || spec.challengeWindow < MINIMUM_CHALLENGE_SECONDS
                || spec.challengeWindow > MAXIMUM_CHALLENGE_SECONDS
                || spec.disclosureWindow < MINIMUM_BONDED_DISCLOSURE_SECONDS
                || spec.disclosureWindow > MAXIMUM_BONDED_DISCLOSURE_SECONDS
                || block.timestamp + spec.timeout + spec.disclosureWindow + ACCEPTANCE_SECONDS >= spec.expiresAt
        ) revert InvalidJob();
    }

    /// @notice Each juror's fee for a bonded job: 5% of the gross, at least 0.1 S.
    function jurorFee(bytes32 jobId) public view returns (uint256) {
        uint256 fee = jobs[jobId].spec.reward * JUROR_FEE_BPS / FULL_BPS;
        return fee > MINIMUM_JUROR_FEE_WEI ? fee : MINIMUM_JUROR_FEE_WEI;
    }

    /// @notice The stake a miner committing at `rank` locks: stakeMultiple times the share that rank can earn.
    function stakeFor(bytes32 jobId, uint256 rank) public view returns (uint256) {
        Job storage job = jobs[jobId];
        return job.spec.stakeMultiple * rankShare(job, rank);
    }

    /// @dev What the miner at `rank` earns from a full payout: its share of the reward net of commission.
    function rankShare(Job storage job, uint256 rank) private view returns (uint256) {
        uint256 bps = job.spec.matches == 2 ? (rank == 0 ? 5500 : 4500) : (rank == 0 ? 4000 : rank == 1 ? 3500 : 2500);
        return (job.spec.reward * NET_BPS / FULL_BPS) * bps / FULL_BPS;
    }

    function lockForCommitment(bytes32 jobId, address miner, uint256 rank) internal override {
        Job storage job = jobs[jobId];
        if (!job.spec.bonded) return;
        if (job.status != Status.Open) revert InvalidJob();
        uint256 amount = stakeFor(jobId, rank);
        stake.lock(miner, amount);
        locks[jobId][miner] = amount;
    }

    /// @dev A bonded committer that never discloses denies the whole job; it loses one juror fee, burned so that
    /// nobody gains from it, but only when every slot committed: a committer whose partner never came had no
    /// quorum to deny. Only a job's open phase times out, so the pot holds nothing else at this point.
    function chargeSilence(bytes32 jobId, address miner) private {
        uint256 amount = locks[jobId][miner];
        if (amount == 0) return;
        uint256 charge = jurorFee(jobId);
        if (charge > amount) charge = amount;
        locks[jobId][miner] = amount - charge;
        stake.slash(miner, charge, jobId);
        stake.burnPot(jobId);
    }

    /// @dev See DispatBondedSettlement.endSilence.
    function endSilence(bytes32 jobId, Job storage job) private returns (bool) {
        uint64 at = Settlement.endSilence(job, rounds[jobId], locks[jobId], jobId, settlement());
        if (at == 0) return false;
        silenced[jobId] = true;
        disclosedAt[jobId] = at;
        return true;
    }

    function settlement() private view returns (Settlement.Contracts memory) {
        return Settlement.Contracts(stake, escrow, reputation, jury);
    }

    function releaseLock(bytes32 jobId, address miner) private {
        uint256 amount = locks[jobId][miner];
        if (amount == 0) return;
        delete locks[jobId][miner];
        stake.unlock(miner, amount);
    }

    /// @notice The client, a sponsor or a miner of a challengeable, silenced or disputed bonded job points jurors to its
    /// signed offer and inputs. The location changes nothing: a juror accepts only an offer whose hash is the
    /// job's recipe.
    function announceInputs(bytes32 jobId, string calldata location) external {
        Job storage job = jobs[jobId];
        if (job.status < Status.Challengeable) revert NotReady();
        if (bytes(location).length == 0 || bytes(location).length > MAXIMUM_LOCATION_BYTES) revert InvalidJob();
        if (
            msg.sender != job.client && escrow.contributions(jobId, msg.sender) == 0
                && rounds[jobId].assignments[msg.sender].phase == Phase.Missing
        ) revert Unauthorized();
        emit InputsAnnounced(jobId, msg.sender, location);
    }

    /// @notice The job's client, its challenger or any miner that took part: never a juror for it. Other sponsors
    /// may sit: excluding an unbounded set would let a sponsor's idle bond starve the draw.
    function isParty(bytes32 jobId, address account) public view returns (bool) {
        return account == jobs[jobId].client || account == challengers[jobId]
            || rounds[jobId].assignments[account].phase != Phase.Missing;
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
        uint64 lastStart = job.spec.expiresAt - finalization(job) - job.spec.timeout;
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
        if (block.timestamp + job.spec.timeout + finalization(job) >= job.spec.expiresAt) revert NotReady();
        // A sponsor of the job, like its client, cannot also be paid to mine it; a bonded slot needs the stake for
        // at least the last rank's lock.
        if (
            job.client == miner || escrow.contributions(jobId, miner) != 0
                || reputation.minerScore(miner) < job.spec.minimumReputation || job.spec.bonded
                && stake.free(miner) < stakeFor(jobId, job.spec.matches - 1)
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
            || block.timestamp >= job.spec.expiresAt - finalization(job);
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
        if (job.spec.bonded) return hold(jobId, job, digest);
        pay(jobId, job, digest, ranked);
    }

    /// @dev A bonded quorum is paid only after its challenge window; its artifacts are delivered meanwhile.
    /// The window runs from the expiry at the latest, so a late `expire` cannot stretch the job's life.
    function hold(bytes32 jobId, Job storage job, bytes32 digest) private {
        job.status = Status.Challengeable;
        job.result = digest;
        uint64 at = block.timestamp < job.spec.expiresAt ? uint64(block.timestamp) : job.spec.expiresAt;
        disclosedAt[jobId] = at;
        emit JobChallengeable(jobId, digest, at + job.spec.challengeWindow);
    }

    /// @notice Anyone except the job's miners challenges a bonded payout inside its window, bonding the first
    /// jury's fees; on a silenced job a committer the silence charged may too. One challenge per job: every later
    /// step of the case is open to anyone. The bond comes back with a bounty of the bond when the jury convicts
    /// (see DispatBondedSettlement.resolve for every other outcome).
    function challenge(bytes32 jobId) external payable {
        Job storage job = jobs[jobId];
        bool isSilenced = job.status == Status.Silenced;
        if (
            job.status != Status.Challengeable && !isSilenced
                || block.timestamp >= disclosedAt[jobId] + job.spec.challengeWindow
        ) revert NotReady();
        // A committer the silence charged may challenge the disclosers it pays (the silence cleared its deadline); no
        // other miner of the job may.
        Assignment storage assignment = rounds[jobId].assignments[msg.sender];
        if (
            assignment.phase != Phase.Missing
                && !(isSilenced && assignment.phase == Phase.TimedOut && assignment.deadline == 0)
        ) revert Unauthorized();
        if (msg.value != JURY_SIZE * jurorFee(jobId)) revert Unfunded();
        challengers[jobId] = msg.sender;
        stake.fundPot{value: msg.value}(jobId);
        openCase(jobId, job);
    }

    /// @notice Anyone sends a bonded job whose disclosed results disagree to the jury; the losers' stake pays it.
    function escalate(bytes32 jobId) external {
        Job storage job = requireOpen(jobId);
        if (!job.spec.bonded || !isDisclosable(jobId)) revert NotReady();
        if (endSilence(jobId, job)) return;
        settleTimeouts(jobId, job);
        Round storage round = rounds[jobId];
        if (quorumDigest(round, job.spec.matches) != EMPTY_HASH || !hasDisagreement(round)) revert NotReady();
        openCase(jobId, job);
    }

    function hasDisagreement(Round storage round) private view returns (bool) {
        bytes32 first;
        for (uint256 i; i < round.commitmentOrder.length; ++i) {
            bytes32 digest = round.assignments[round.commitmentOrder[i]].digest;
            if (digest == EMPTY_HASH) continue;
            if (first == EMPTY_HASH) first = digest;
            else if (digest != first) return true;
        }
        return false;
    }

    function openCase(bytes32 jobId, Job storage job) private {
        job.status = Status.Disputed;
        address challenger = challengers[jobId];
        bytes32 paid = challenger != address(0) ? job.result : EMPTY_HASH;
        jury.open(
            jobId,
            jurorFee(jobId),
            job.spec.timeout + JURY_MARGIN_SECONDS,
            paid,
            createdBlock[jobId],
            job.spec.expiresAt + job.spec.challengeWindow
        );
        emit JobDisputed(jobId, challenger);
    }

    /// @notice Anyone pays an unchallenged bonded quorum once its window has passed.
    function finalize(bytes32 jobId) external {
        Job storage job = jobs[jobId];
        bool isSilenced = job.status == Status.Silenced;
        if (
            job.status != Status.Challengeable && !isSilenced
                || block.timestamp < disclosedAt[jobId] + job.spec.challengeWindow
        ) revert NotReady();
        jury.release(jobId);
        if (isSilenced) return endHeld(jobId, job, true);
        address[] memory ranked = matching(rounds[jobId], job.result);
        for (uint256 i; i < ranked.length; ++i) {
            releaseLock(jobId, ranked[i]);
        }
        pay(jobId, job, job.result, ranked);
    }

    /// @dev Pays a silenced job's held compensation to its disclosers after an unchallenged window, releases their
    /// locks, credits the treasury the commission on their shares and burns the silent committers' fees.
    function endHeld(bytes32 jobId, Job storage job, bool isUpheld) private {
        Settlement.payHeld(job, rounds[jobId], locks[jobId], jobId, isUpheld, settlement());
        stake.burnPot(jobId);
        job.status = Status.Expired;
        emit JobExpired(jobId);
    }

    /// @notice Anyone applies the jury's final verdict (DispatBondedSettlement.resolve).
    function resolve(bytes32 jobId) external {
        Job storage job = jobs[jobId];
        if (job.status != Status.Disputed) revert NotReady();
        if (Settlement.resolve(
                job, rounds[jobId], locks[jobId], jobId, challengers[jobId], silenced[jobId], settlement()
            )) {
            settledAt[jobId] = uint64(block.timestamp);
        }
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
        if (job.spec.bonded) jury.release(jobId);
        escrow.cancel(jobId);
        reputation.cancelled(jobId, job.client);
        emit JobCancelled(jobId);
    }

    /// @notice Anyone ends an elapsed job. A disclosed quorum is paid; otherwise the sponsors are refunded.
    function expire(bytes32 jobId) external {
        Job storage job = jobs[jobId];
        if (job.status != Status.Open || block.timestamp < job.spec.expiresAt) revert NotReady();
        if (job.spec.bonded && endSilence(jobId, job)) return;
        settleTimeouts(jobId, job);
        Round storage round = rounds[jobId];
        bytes32 digest = quorumDigest(round, job.spec.matches);
        if (job.spec.bonded) {
            if (digest != EMPTY_HASH) return hold(jobId, job, digest);
            if (hasDisagreement(round)) return openCase(jobId, job);
            for (uint256 i; i < round.commitmentOrder.length; ++i) {
                releaseLock(jobId, round.commitmentOrder[i]);
            }
            jury.release(jobId);
        }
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
        if (job.spec.bonded || job.status != Status.Accepted || block.timestamp >= settledAt[jobId] + DISPUTE_SECONDS) {
            revert NotReady();
        }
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
        Job storage job = requireOpen(jobId);
        if (rounds[jobId].active.length != 0) revert NotReady();
        escrow.release(jobId, msg.sender);
        if (job.spec.bonded && !escrow.isFunded(jobId)) jury.release(jobId);
    }

    /// @dev Financial expiry is independent from the off-chain process and its physical capacity lease.
    function timeoutAssignment(bytes32 jobId, address miner) external {
        Job storage job = requireOpen(jobId);
        if (job.spec.bonded && endSilence(jobId, job)) return;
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
        if (assignment.phase == Phase.Committed && round.commitmentOrder.length == job.spec.maximumMiners) {
            chargeSilence(jobId, miner);
        }
        assignment.phase = Phase.TimedOut;
        removeActive(round, index);
        releaseLock(jobId, miner);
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
        uint64 window = round.closedAt + finalization(job) - ACCEPTANCE_SECONDS;
        return window < forced ? window : forced;
    }

    /// @dev The disclosure window after admission closes, plus the acceptance minute.
    function finalization(Job storage job) private view returns (uint64) {
        return (job.spec.bonded ? job.spec.disclosureWindow : DISCLOSURE_SECONDS) + ACCEPTANCE_SECONDS;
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
