// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatStake} from "./DispatStake.sol";

interface JobPartiesx {
    function isParty(bytes32 jobId, address account) external view returns (bool);
}

/// @notice Juries for the bonded open market. Jurors drawn by stake re-execute the signed offer and commit-reveal
/// a digest. A round rules for a digest only with a strict majority on it; otherwise it is neutral. One appeal to a
/// fresh, larger jury is open to anyone who bonds it; the appeal verdict is final and decides every payout.
contract DispatJury {
    uint8 public constant JURY_SIZE = 5;
    uint8 public constant APPEAL_SIZE = 2 * JURY_SIZE + 1;
    uint8 public constant MAXIMUM_DRAWS = 3;
    uint64 public constant DRAW_DELAY_BLOCKS = 5;
    uint64 public constant REVEAL_SECONDS = 1 hours;
    uint64 public constant APPEAL_SECONDS = 1 days;
    uint64 public constant MAXIMUM_VOTING_SECONDS = 1 days;
    /// @dev A juror risks this multiple of its fee: an incoherent or absent juror loses it.
    uint256 public constant JUROR_LOCK_MULTIPLE = 11;
    uint256 private constant BLOCKHASH_HORIZON = 256;
    uint256 private constant CANDIDATES_PER_SEAT = 8;

    enum Phase {
        None,
        Drawing,
        Voting,
        Ruled,
        Final
    }

    struct Case {
        Phase phase;
        uint8 round;
        uint8 drawsLeft;
        bool hasMajority;
        bool isSettled;
        uint64 drawBlock;
        uint64 commitEnd;
        uint64 revealEnd;
        uint64 appealEnd;
        uint64 votingSeconds;
        uint256 fee;
        bytes32 verdict;
        bytes32 firstVerdict;
        bool firstHasMajority;
        address appellant;
        bool isAppealUnseated;
    }

    struct Vote {
        bytes32 commitment;
        bytes32 digest;
    }

    DispatStake public immutable stake;
    address public immutable marketplace;
    mapping(bytes32 => Case) private cases;
    mapping(bytes32 => mapping(uint8 => address[])) private jurors;
    mapping(bytes32 => mapping(uint8 => mapping(address => Vote))) private votes;
    mapping(bytes32 => mapping(address => bool)) private excluded;

    error Unauthorized();
    error NotReady();
    error InvalidVote();

    event CaseOpened(bytes32 indexed jobId, uint64 drawBlock);
    event JurorDrawn(bytes32 indexed jobId, uint8 indexed round, address indexed juror);
    event DrawFailed(bytes32 indexed jobId, uint8 round, uint8 drawsLeft);
    event VoteCommitted(bytes32 indexed jobId, uint8 indexed round, address indexed juror);
    event VoteRevealed(bytes32 indexed jobId, uint8 indexed round, address indexed juror, bytes32 digest);
    event RoundRuled(bytes32 indexed jobId, uint8 round, bool hasMajority, bytes32 digest);
    event Appealed(bytes32 indexed jobId, address indexed appellant);

    constructor(DispatStake stakeContract) {
        stake = stakeContract;
        marketplace = msg.sender;
    }

    /// @notice Opens a case. The job's parties (client, sponsors, miners, challenger) and the appellant are never drawn.
    function open(bytes32 jobId, uint256 fee, uint64 votingSeconds) external {
        if (msg.sender != marketplace) revert Unauthorized();
        Case storage c = cases[jobId];
        if (c.phase != Phase.None) revert NotReady();
        c.fee = fee;
        c.votingSeconds = votingSeconds < MAXIMUM_VOTING_SECONDS ? votingSeconds : MAXIMUM_VOTING_SECONDS;
        startDraw(jobId, c);
    }

    function startDraw(bytes32 jobId, Case storage c) private {
        c.phase = Phase.Drawing;
        c.drawsLeft = MAXIMUM_DRAWS;
        c.drawBlock = uint64(block.number) + DRAW_DELAY_BLOCKS;
        emit CaseOpened(jobId, c.drawBlock);
    }

    /// @notice Anyone draws the jury once the seed block exists. The seed is that block's hash, unknown when the case
    /// opened; a missed horizon or too few eligible jurors schedules another draw, at most three per round.
    function draw(bytes32 jobId) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Drawing || block.number <= c.drawBlock) revert NotReady();
        bytes32 seed = block.number - c.drawBlock <= BLOCKHASH_HORIZON ? blockhash(c.drawBlock) : bytes32(0);
        uint8 size = c.round == 0 ? JURY_SIZE : APPEAL_SIZE;
        if (seed != bytes32(0) && seat(jobId, c, seed, size)) {
            c.phase = Phase.Voting;
            c.commitEnd = uint64(block.timestamp) + c.votingSeconds;
            c.revealEnd = c.commitEnd + REVEAL_SECONDS;
            return;
        }
        emit DrawFailed(jobId, c.round, c.drawsLeft - 1);
        if (--c.drawsLeft != 0) {
            c.drawBlock = uint64(block.number) + DRAW_DELAY_BLOCKS;
            return;
        }
        // No first jury: neutral. No appeal jury: the first ruling stands and the appellant gets its bond back.
        c.isAppealUnseated = c.round == 1;
        finish(c, c.round == 1 && c.firstHasMajority, c.round == 1 ? c.firstVerdict : bytes32(0));
    }

    function seat(bytes32 jobId, Case storage c, bytes32 seed, uint8 size) private returns (bool) {
        address[] storage seated = jurors[jobId][c.round];
        uint256 jurorLock = JUROR_LOCK_MULTIPLE * c.fee;
        for (uint256 i; i < size * CANDIDATES_PER_SEAT && seated.length < size; ++i) {
            address candidate = stake.pick(uint256(keccak256(abi.encode(seed, jobId, c.round, i))));
            if (!isEligible(jobId, candidate, jurorLock)) continue;
            stake.lock(candidate, jurorLock);
            seated.push(candidate);
            emit JurorDrawn(jobId, c.round, candidate);
        }
        if (seated.length == size) return true;
        for (uint256 i; i < seated.length; ++i) {
            stake.unlock(seated[i], jurorLock);
        }
        delete jurors[jobId][c.round];
        return false;
    }

    function isEligible(bytes32 jobId, address candidate, uint256 jurorLock) private view returns (bool) {
        if (candidate == address(0) || excluded[jobId][candidate] || stake.free(candidate) < jurorLock) return false;
        if (JobPartiesx(marketplace).isParty(jobId, candidate)) return false;
        if (isSeated(jobId, 0, candidate)) return false;
        return isSeated(jobId, 1, candidate) == false;
    }

    function isSeated(bytes32 jobId, uint8 round, address candidate) private view returns (bool) {
        address[] storage seated = jurors[jobId][round];
        for (uint256 i; i < seated.length; ++i) {
            if (seated[i] == candidate) return true;
        }
        return false;
    }

    function commitVote(bytes32 jobId, bytes32 commitment) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Voting || block.timestamp >= c.commitEnd) revert NotReady();
        if (!isSeated(jobId, c.round, msg.sender) || commitment == bytes32(0)) revert InvalidVote();
        Vote storage vote = votes[jobId][c.round][msg.sender];
        if (vote.commitment != bytes32(0)) revert InvalidVote();
        vote.commitment = commitment;
        emit VoteCommitted(jobId, c.round, msg.sender);
    }

    function voteCommitment(bytes32 jobId, uint8 round, address juror, bytes32 digest, bytes32 salt)
        public
        view
        returns (bytes32)
    {
        return keccak256(abi.encode(block.chainid, address(this), jobId, round, juror, digest, salt));
    }

    function revealVote(bytes32 jobId, bytes32 digest, bytes32 salt) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Voting || block.timestamp < c.commitEnd || block.timestamp >= c.revealEnd) {
            revert NotReady();
        }
        Vote storage vote = votes[jobId][c.round][msg.sender];
        if (
            digest == bytes32(0) || vote.digest != bytes32(0)
                || vote.commitment != voteCommitment(jobId, c.round, msg.sender, digest, salt)
        ) revert InvalidVote();
        vote.digest = digest;
        emit VoteRevealed(jobId, c.round, msg.sender, digest);
    }

    /// @notice Anyone rules a round after its reveal window: a strict majority on one digest, otherwise neutral.
    function rule(bytes32 jobId) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Voting || block.timestamp < c.revealEnd) revert NotReady();
        (bool hasMajority, bytes32 digest) = majority(jobId, c.round);
        emit RoundRuled(jobId, c.round, hasMajority, digest);
        if (c.round == 1) return finish(c, hasMajority, digest);
        c.phase = Phase.Ruled;
        c.firstHasMajority = hasMajority;
        c.firstVerdict = digest;
        c.hasMajority = hasMajority;
        c.verdict = digest;
        c.appealEnd = uint64(block.timestamp) + APPEAL_SECONDS;
    }

    function majority(bytes32 jobId, uint8 round) private view returns (bool, bytes32) {
        address[] storage seated = jurors[jobId][round];
        for (uint256 i; i < seated.length; ++i) {
            bytes32 digest = votes[jobId][round][seated[i]].digest;
            if (digest == bytes32(0)) continue;
            uint256 count;
            for (uint256 j; j < seated.length; ++j) {
                if (votes[jobId][round][seated[j]].digest == digest) ++count;
            }
            if (2 * count > seated.length) return (true, digest);
        }
        return (false, bytes32(0));
    }

    /// @notice Anyone may appeal a first-round ruling, bonding the appeal jury's fees; the bond comes back when
    /// the final verdict differs from the first one.
    function appeal(bytes32 jobId) external payable {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Ruled || block.timestamp >= c.appealEnd) revert NotReady();
        if (msg.value != APPEAL_SIZE * c.fee || isSeated(jobId, 0, msg.sender)) revert Unauthorized();
        c.appellant = msg.sender;
        excluded[jobId][msg.sender] = true;
        c.round = 1;
        stake.fundPot{value: msg.value}(jobId);
        emit Appealed(jobId, msg.sender);
        startDraw(jobId, c);
    }

    /// @notice Anyone closes a first-round ruling nobody appealed.
    function close(bytes32 jobId) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Ruled || block.timestamp < c.appealEnd) revert NotReady();
        finish(c, c.firstHasMajority, c.firstVerdict);
    }

    function finish(Case storage c, bool hasMajority, bytes32 digest) private {
        c.phase = Phase.Final;
        c.hasMajority = hasMajority;
        c.verdict = digest;
    }

    function verdict(bytes32 jobId) external view returns (bool isFinal, bool hasMajority, bytes32 digest) {
        Case storage c = cases[jobId];
        return (c.phase == Phase.Final, c.hasMajority, c.verdict);
    }

    function getCase(bytes32 jobId) external view returns (Case memory) {
        return cases[jobId];
    }

    function getJurors(bytes32 jobId, uint8 round) external view returns (address[] memory) {
        return jurors[jobId][round];
    }

    /// @notice Pays every juror that revealed the final verdict its fee from the pot and slashes the lock of every
    /// juror that did not: absent, or incoherent with the final verdict. Under a neutral final verdict every juror
    /// that revealed is paid. Returns whether the appellant's bond is owed back (the appeal changed the verdict)
    /// and the fees paid.
    function settleJurors(bytes32 jobId) external returns (bool isAppellantRight, uint256 feesPaid) {
        if (msg.sender != marketplace) revert Unauthorized();
        Case storage c = cases[jobId];
        if (c.phase != Phase.Final || c.isSettled) revert NotReady();
        c.isSettled = true;
        uint256 jurorLock = JUROR_LOCK_MULTIPLE * c.fee;
        for (uint8 round; round <= c.round; ++round) {
            address[] storage seated = jurors[jobId][round];
            for (uint256 i; i < seated.length; ++i) {
                bytes32 digest = votes[jobId][round][seated[i]].digest;
                bool isCoherent = digest != bytes32(0) && (!c.hasMajority || digest == c.verdict);
                if (!isCoherent) {
                    stake.slash(seated[i], jurorLock, jobId);
                    continue;
                }
                stake.unlock(seated[i], jurorLock);
                feesPaid += stake.payPot(jobId, seated[i], c.fee);
            }
        }
        isAppellantRight = c.appellant != address(0)
            && (c.isAppealUnseated || c.hasMajority != c.firstHasMajority || c.verdict != c.firstVerdict);
    }

    function appellant(bytes32 jobId) external view returns (address) {
        return cases[jobId].appellant;
    }
}
