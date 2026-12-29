// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "./MarketTypes.sol";
import {DispatVerification} from "./DispatVerification.sol";
import {DispatEscrow} from "./DispatEscrow.sol";
import {DispatReputation} from "./DispatReputation.sol";
import {DispatStake} from "./DispatStake.sol";
import {DispatJury} from "./DispatJury.sol";
import {DispatBondedSettlement as Settlement} from "./DispatBondedSettlement.sol";
import {DispatCommission as Commission} from "./DispatCommission.sol";

/// @notice Permissionless job offers. The opening client is the first node and attests the Git result off-chain.
contract DispatMarketplace is DispatVerification {
    uint64 public constant RESERVATION_SECONDS = 5 minutes;
    uint64 public constant DISCLOSURE_SECONDS = Settlement.DISCLOSURE_SECONDS;
    uint64 public constant ACCEPTANCE_SECONDS = Settlement.ACCEPTANCE_SECONDS;
    // Bound how long a silent committed miner can hold escrow, and refuse durations given in milliseconds.
    uint64 public constant MAXIMUM_TIMEOUT_SECONDS = Settlement.MAXIMUM_TIMEOUT_SECONDS;
    uint64 public constant MAXIMUM_LIFETIME_SECONDS = Settlement.MAXIMUM_LIFETIME_SECONDS;
    uint64 public constant DISPUTE_SECONDS = 7 days;
    uint8 private constant FIRST_ATTEMPT = 1;
    uint256 private constant MAXIMUM_BATCH_SIZE = 32;
    // At 32 wei even the smallest three-way payment has distinct nonzero ranked credits.
    uint256 public constant MINIMUM_REWARD_WEI = Settlement.MINIMUM_REWARD_WEI;
    uint8 public constant MINIMUM_STAKE_MULTIPLE = Settlement.MINIMUM_STAKE_MULTIPLE;
    /// @notice Three miners need a larger multiple: at 5 the last rank's lock covers one fee plus the two other
    /// ranks' shares grossed up by their commission, which a silent committer owes.
    uint8 public constant MINIMUM_TRIO_STAKE_MULTIPLE = Settlement.MINIMUM_TRIO_STAKE_MULTIPLE;
    uint8 public constant MAXIMUM_STAKE_MULTIPLE = Settlement.MAXIMUM_STAKE_MULTIPLE;
    uint64 public constant MINIMUM_CHALLENGE_SECONDS = Settlement.MINIMUM_CHALLENGE_SECONDS;
    uint64 public constant MAXIMUM_CHALLENGE_SECONDS = Settlement.MAXIMUM_CHALLENGE_SECONDS;
    uint256 public constant JUROR_FEE_BPS = 500;
    uint256 public constant MINIMUM_JUROR_FEE_WEI = 0.1 ether;
    uint256 private constant FULL_BPS = 10000;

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

    enum PinnedPayment {
        Missing,
        Paid,
        Disputed
    }

    enum NativeExit {
        Expiry,
        Cancellation,
        AssignmentTimeout,
        Escalation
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
    /// @notice The escrow's commission (DispatCommission), kept here for the stake locks and the bonded cap. Public so a
    /// deployment check can see them: the code-hash check masks immutables.
    Commission.Kind public immutable commissionKind;
    uint256 public immutable commissionValue;
    mapping(bytes32 => mapping(address => uint256)) public locks;
    mapping(bytes32 => uint64) public disclosedAt;
    mapping(bytes32 => address) public challengers;
    /// @notice The block a job was created in: its juries count juror bonds as they stood before it.
    mapping(bytes32 => uint64) public createdBlock;
    /// @notice Jobs ended by a silent committer, whose disclosers' compensation is held for the challenge window.
    mapping(bytes32 => bool) public silenced;
    mapping(bytes32 => Job) internal jobs;
    mapping(bytes32 => bytes32) private lastAttempt;
    mapping(bytes32 => bool) private fundingRecorded;
    mapping(bytes32 => uint64) public settledAt;
    mapping(bytes32 => mapping(address => PinnedPayment)) private pinnedPayments;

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
    /// @param feeKind and feeValue set the escrow's commission for the deployment's lifetime (DispatCommission).
    constructor(address treasury, DispatJury juryContract, Commission.Kind feeKind, uint256 feeValue) {
        escrow = new DispatEscrow(treasury, feeKind, feeValue);
        commissionKind = feeKind;
        commissionValue = feeValue;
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
        Settlement.validateSpec(spec, commissionKind, commissionValue);
        bytes32 groupId = keccak256(abi.encode(msg.sender, spec.run, spec.task));
        bytes32 partition = keccak256(abi.encode(groupId, spec.partition));
        Job storage prior = jobs[lastAttempt[partition]];
        if (
            (prior.status != Status.Missing && prior.status != Status.Cancelled && prior.status != Status.Expired)
                || spec.attempt != prior.spec.attempt + FIRST_ATTEMPT
        ) {
            revert InvalidJob();
        }
        jobId = keccak256(abi.encode(block.chainid, address(this), msg.sender, spec));
        lastAttempt[partition] = jobId;
        createdBlock[jobId] = uint64(block.number);
        jobs[jobId] = Job(spec, msg.sender, groupId, Status.Open, EMPTY_HASH);
        openBondedAdmission(jobId, jobs[jobId]);
        escrow.open{value: deposit}(jobId, groupId, spec.reward, msg.sender);
        if (deposit == spec.reward) {
            recordFunding(jobId);
            reserve(jobId);
        }
        emit JobOpened(jobId, msg.sender, groupId);
    }

    function openBondedAdmission(bytes32, Job storage) internal virtual {}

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

    /// @notice Each juror's fee for a bonded job: 5% of the gross, at least 0.1 S.
    function jurorFee(bytes32 jobId) public view returns (uint256) {
        uint256 fee = jobs[jobId].spec.reward * JUROR_FEE_BPS / FULL_BPS;
        return fee > MINIMUM_JUROR_FEE_WEI ? fee : MINIMUM_JUROR_FEE_WEI;
    }

    /// @notice The stake a miner committing at `rank` locks: stakeMultiple times the share that rank can earn.
    function stakeFor(bytes32 jobId, uint256 rank) public view virtual returns (uint256) {
        return Settlement.stakeFor(jobs[jobId].spec, rank, commissionKind, commissionValue);
    }

    function lockForCommitment(bytes32 jobId, address miner, uint256 rank) internal virtual override {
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

    function settlement() internal view returns (Settlement.Contracts memory) {
        return Settlement.Contracts(stake, escrow, reputation, jury, commissionKind, commissionValue);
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

    function recordFunding(bytes32 jobId) internal {
        Job storage job = jobs[jobId];
        if (fundingRecorded[jobId] || job.spec.reward == 0) return;
        fundingRecorded[jobId] = true;
        reputation.funded(jobId, job.client);
    }

    /// @dev Reservations consume no active slot. Unconfirmed applicants cannot block a different eligible operator.
    function claim(bytes32 jobId) external {
        requireLegacyAdmission(jobs[jobId]);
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
        requireLegacyAdmission(jobs[jobId]);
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

    function requireLegacyAdmission(Job storage) internal view virtual {}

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
    function isDisclosable(bytes32 jobId) public view virtual returns (bool) {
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
        if (!isLegacySettlementSupported(job)) {
            return digest != EMPTY_HASH && digest == nativeMatchingDigest(jobId, job);
        }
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
        if (!isLegacySettlementSupported(job)) {
            if (digest == EMPTY_HASH || digest != nativeMatchingDigest(jobId, job)) revert NotReady();
            return hold(jobId, job, digest);
        }
        address[] memory ranked = matching(rounds[jobId], digest);
        if (ranked.length < job.spec.matches) revert NotReady();
        // A committed miner keeps its rank only by disclosing inside its window; after it, it is timed out.
        settleTimeouts(jobId, job);
        if (isBondedSettlementImplemented() && job.spec.bonded) return hold(jobId, job, digest);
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
        Settlement.challenge(
            jobs[jobId],
            rounds[jobId],
            challengers,
            Settlement.Challenge(jobId, disclosedAt[jobId], createdBlock[jobId], msg.value, stake, jury)
        );
    }

    /// @notice Anyone sends a bonded job whose disclosed results disagree to the jury; the losers' stake pays it.
    function escalate(bytes32 jobId) external {
        if (!isBondedSettlementImplemented()) {
            Job storage nativeJob = jobs[jobId];
            if (!closeNativeBonded(jobId, nativeJob, NativeExit.Escalation, address(0))) revert NotReady();
            return;
        }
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
        Settlement.openCase(job, jury, jobId, challengers[jobId], createdBlock[jobId]);
    }

    /// @notice Anyone pays an unchallenged bonded quorum once its window has passed.
    function finalize(bytes32 jobId) external {
        Job storage job = jobs[jobId];
        bool isSilenced = job.status == Status.Silenced;
        if (
            job.status != Status.Challengeable && !isSilenced
                || block.timestamp < disclosedAt[jobId] + job.spec.challengeWindow
        ) revert NotReady();
        if (!isBondedSettlementImplemented()) {
            if (completeNativeBonded(jobId, job)) settledAt[jobId] = uint64(block.timestamp);
            return;
        }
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
        bool isPaid = isBondedSettlementImplemented()
            ? Settlement.resolve(
                job, rounds[jobId], locks[jobId], jobId, challengers[jobId], silenced[jobId], settlement()
            )
            : completeNativeBonded(jobId, job);
        if (isPaid) settledAt[jobId] = uint64(block.timestamp);
    }

    function nativeMatchingDigest(bytes32, Job storage) internal view virtual returns (bytes32) {
        return EMPTY_HASH;
    }

    function completeNativeBonded(bytes32, Job storage) internal virtual returns (bool) {
        revert NotReady();
    }

    function pay(bytes32 jobId, Job storage job, bytes32 digest, address[] memory ranked) private {
        Settlement.pay(
            job,
            rounds[jobId],
            pinnedPayments[jobId],
            settledAt,
            ranked,
            Settlement.Payment(jobId, digest, escrow, reputation)
        );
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
        if (closeNativeBonded(jobId, job, NativeExit.Cancellation, address(0))) return;
        requireLegacySettlement(job);
        job.status = Status.Cancelled;
        if (isBondedSettlementImplemented() && job.spec.bonded) jury.release(jobId);
        escrow.cancel(jobId);
        reputation.cancelled(jobId, job.client);
        emit JobCancelled(jobId);
    }

    /// @notice Anyone ends an elapsed job or an incomplete native pairing whose execution windows have ended.
    function expire(bytes32 jobId) external {
        Job storage job = jobs[jobId];
        if (closeNativeBonded(jobId, job, NativeExit.Expiry, address(0))) return;
        if (job.status != Status.Open || block.timestamp < job.spec.expiresAt) revert NotReady();
        if (!isLegacySettlementSupported(job)) {
            bytes32 result = nativeMatchingDigest(jobId, job);
            if (result == EMPTY_HASH) revert NotReady();
            return hold(jobId, job, result);
        }
        if (isBondedSettlementImplemented() && job.spec.bonded && endSilence(jobId, job)) return;
        settleTimeouts(jobId, job);
        Round storage round = rounds[jobId];
        bytes32 digest = quorumDigest(round, job.spec.matches);
        if (isBondedSettlementImplemented() && job.spec.bonded) {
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
        Settlement.disputePinned(
            jobs[jobId],
            rounds[jobId],
            pinnedPayments[jobId],
            settledAt[jobId],
            DISPUTE_SECONDS,
            reputation,
            jobId,
            miner,
            evidenceHash
        );
    }

    /// @notice Reports a failed command with the hash of its signed evidence. The slot stays held: the evidence is
    /// verifiable only off-chain, so a failure the client does not excuse times out like a missed deadline.
    function reportFailure(bytes32 jobId, bytes32 evidenceHash) external {
        Job storage job = requireOpen(jobId);
        Assignment storage assignment = rounds[jobId].assignments[msg.sender];
        if (assignment.phase != Phase.Executing || block.timestamp >= assignment.deadline) revert InvalidAssignment();
        if (evidenceHash == EMPTY_HASH) revert InvalidResult();
        assignment.phase = Phase.Failed;
        assignment.commitment = evidenceHash;
        recordBondedFailure(jobId, job, msg.sender);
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
            retireExcusedBondedAssignment(jobId, job, miner);
            emit FailureExcused(jobId, miner);
            return;
        }
        revert InvalidAssignment();
    }

    function recordBondedFailure(bytes32, Job storage, address) internal virtual {}

    function retireExcusedBondedAssignment(bytes32, Job storage, address) internal virtual {}

    /// @notice A sponsor, the client included, takes its deposit back while no miner holds a confirmed slot.
    function withdrawFunding(bytes32 jobId) external {
        Job storage job = requireOpen(jobId);
        if (rounds[jobId].active.length != 0) revert NotReady();
        escrow.release(jobId, msg.sender);
        if (job.spec.bonded && !escrow.isFunded(jobId)) jury.release(jobId);
    }

    /// @dev Financial expiry is independent from the off-chain process and its physical capacity lease.
    function timeoutAssignment(bytes32 jobId, address miner) external {
        Job storage job = jobs[jobId];
        if (closeNativeBonded(jobId, job, NativeExit.AssignmentTimeout, miner)) return;
        requireOpen(jobId);
        if (isBondedSettlementImplemented() && job.spec.bonded && endSilence(jobId, job)) return;
        Round storage round = rounds[jobId];
        for (uint256 i; i < round.active.length; ++i) {
            if (round.active[i] != miner) continue;
            removeTimedOut(jobId, job, i);
            return;
        }
        revert InvalidAssignment();
    }

    function closeNativeBonded(bytes32, Job storage, NativeExit, address) internal virtual returns (bool) {
        return false;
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
        Phase phase = assignment.phase;
        if (
            isBondedSettlementImplemented() && phase == Phase.Committed
                && round.commitmentOrder.length == job.spec.maximumMiners
        ) {
            chargeSilence(jobId, miner);
        }
        assignment.phase = Phase.TimedOut;
        removeActive(round, index);
        if (!retireTimedOutBondedAssignment(jobId, job, miner, phase)) releaseLock(jobId, miner);
        reputation.timeout(jobId, job.client, miner);
        emit AssignmentTimedOut(jobId, miner);
    }

    function retireTimedOutBondedAssignment(bytes32, Job storage, address, Phase) internal virtual returns (bool) {
        return false;
    }

    /// @dev Once admission closes, a committed miner has one disclosure window instead of waiting for the forced one.
    function timeoutAt(Job storage job, Round storage round, Assignment storage assignment)
        internal
        view
        virtual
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

    function isBondedSettlementImplemented() internal pure virtual returns (bool) {
        return true;
    }

    function isLegacySettlementSupported(Job storage job) private view returns (bool) {
        return isBondedSettlementImplemented() || !job.spec.bonded;
    }

    function requireLegacySettlement(Job storage job) private view {
        if (!isLegacySettlementSupported(job)) revert NotReady();
    }

    function requireOpen(bytes32 jobId) internal view returns (Job storage job) {
        job = jobs[jobId];
        if (job.status != Status.Open || block.timestamp >= job.spec.expiresAt) revert InvalidJob();
    }
}
