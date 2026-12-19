// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatStake} from "./DispatStake.sol";

interface JobPartiesx {
    function isParty(bytes32 jobId, address account) external view returns (bool);
}

/// @notice Juries for the bonded open market, seated by stake tickets. A juror's bond as it stood before the block
/// the job was created buys one ticket per seat lock; ticket i's key is keccak(seed, job, round, juror, i), where
/// the seed is the hash of a block mined after the round opened. Jurors claim tickets during a claim window and the
/// lowest claimed keys sit, so once the seed exists nothing but jurors showing up changes the jury, and a cartel
/// that stays away only gives its seats to the next claimed keys. A wallet may hold several seats, each with its own
/// lock, so seats follow stake however it is split. A challenge convicts only on a strict majority of seats for one
/// digest other than the paid one; every other outcome upholds the paid digest. An escalation rules for a digest on a
/// strict majority and is otherwise neutral. One appeal to a larger jury is open to anyone who bonds it.
contract DispatJury {
    uint8 public constant JURY_SIZE = 5;
    uint8 public constant APPEAL_SIZE = 2 * JURY_SIZE + 1;
    uint8 public constant MAXIMUM_DRAWS = 3;
    uint64 public constant DRAW_DELAY_BLOCKS = 5;
    uint64 public constant CLAIM_SECONDS = 1 hours;
    uint64 public constant REVEAL_SECONDS = 1 hours;
    uint64 public constant APPEAL_SECONDS = 1 days;
    uint64 public constant MAXIMUM_VOTING_SECONDS = 1 days + 1 hours;
    /// @dev A seat locks 11 fees: all of it is lost for voting a paid digest the jury convicts, 3 fees for absence or
    /// any other vote against the final verdict.
    uint256 public constant JUROR_LOCK_MULTIPLE = 11;
    uint256 public constant ABSENCE_MULTIPLE = 3;
    /// @notice The vote of a juror that could fetch no offer hashing to the recipe: it upholds a challenged paid
    /// digest, since a challenge convicts only on a majority for another digest, and is neutral in an escalation.
    bytes32 public constant NO_INPUTS = keccak256("dispat.jury.no-inputs");
    uint256 private constant BLOCKHASH_HORIZON = 256;

    enum Phase {
        None,
        Seeding,
        Claiming,
        Voting,
        Ruled,
        Final
    }

    struct Seat {
        address juror;
        bytes32 key;
    }

    struct Round {
        bytes32 seed;
        uint64 drawBlock;
        uint64 claimEnd;
        uint64 commitEnd;
        uint64 revealEnd;
        uint8 drawsLeft;
        bool isUnseated;
    }

    struct Case {
        Phase phase;
        uint8 round;
        bool hasMajority;
        bool isUpheld;
        bool isSettled;
        bool firstHasMajority;
        bool firstIsUpheld;
        uint64 createdBlock;
        uint64 appealEnd;
        uint64 votingSeconds;
        uint256 fee;
        bytes32 paid;
        bytes32 verdict;
        bytes32 firstVerdict;
        address appellant;
    }

    struct Vote {
        bytes32 commitment;
        bytes32 digest;
    }

    DispatStake public stake;
    address public marketplace;
    mapping(bytes32 => Case) private cases;
    mapping(bytes32 => Round[2]) private rounds;
    mapping(bytes32 => mapping(uint8 => Seat[])) private seats;
    mapping(bytes32 => mapping(uint8 => mapping(address => Vote))) private votes;
    /// @dev Tickets claimed, by keccak(job, round, juror, ticket).
    mapping(bytes32 => bool) private claimed;

    error Unauthorized();
    error NotReady();
    error InvalidVote();
    error InvalidTicket();

    event CaseOpened(bytes32 indexed jobId, uint8 round, uint64 drawBlock);
    event SeedDrawn(bytes32 indexed jobId, uint8 indexed round, bytes32 seed, uint64 claimEnd);
    event DrawFailed(bytes32 indexed jobId, uint8 round, uint8 drawsLeft);
    event SeatClaimed(bytes32 indexed jobId, uint8 indexed round, address indexed juror, uint256 ticket);
    event JurorDrawn(bytes32 indexed jobId, uint8 indexed round, address indexed juror);
    event JuryUnseated(bytes32 indexed jobId, uint8 round);
    event VoteCommitted(bytes32 indexed jobId, uint8 indexed round, address indexed juror);
    event VoteRevealed(bytes32 indexed jobId, uint8 indexed round, address indexed juror, bytes32 digest);
    event RoundRuled(bytes32 indexed jobId, uint8 round, bool hasMajority, bytes32 digest);
    event Appealed(bytes32 indexed jobId, address indexed appellant);

    /// @notice Binds the jury, once, to the marketplace deploying it and that marketplace's stake vault.
    function attach(DispatStake stakeContract) external {
        if (marketplace != address(0)) revert Unauthorized();
        marketplace = msg.sender;
        stake = stakeContract;
    }

    /// @notice Opens a case on a challenged paid digest, or on disagreeing reveals when `paid` is zero. Every round
    /// counts bonds as they stood before `createdBlock`, the block the job was created in, so nobody can bond in
    /// reaction to a job, a challenge or a ruling.
    function open(bytes32 jobId, uint256 fee, uint64 votingSeconds, bytes32 paid, uint64 createdBlock) external {
        if (msg.sender != marketplace) revert Unauthorized();
        Case storage c = cases[jobId];
        if (c.phase != Phase.None) revert NotReady();
        c.fee = fee;
        c.paid = paid;
        c.createdBlock = createdBlock;
        c.votingSeconds = votingSeconds < MAXIMUM_VOTING_SECONDS ? votingSeconds : MAXIMUM_VOTING_SECONDS;
        startRound(jobId, c);
    }

    function startRound(bytes32 jobId, Case storage c) private {
        Round storage r = rounds[jobId][c.round];
        r.drawsLeft = MAXIMUM_DRAWS;
        r.drawBlock = uint64(block.number) + DRAW_DELAY_BLOCKS;
        c.phase = Phase.Seeding;
        emit CaseOpened(jobId, c.round, r.drawBlock);
    }

    /// @notice Anyone records the seed once its block exists and opens the claims. A missed blockhash horizon
    /// schedules another seed block, at most three per round.
    function draw(bytes32 jobId) external {
        Case storage c = cases[jobId];
        Round storage r = rounds[jobId][c.round];
        if (c.phase != Phase.Seeding || block.number <= r.drawBlock) revert NotReady();
        if (block.number - r.drawBlock <= BLOCKHASH_HORIZON) {
            r.seed = blockhash(r.drawBlock);
            r.claimEnd = uint64(block.timestamp) + CLAIM_SECONDS;
            c.phase = Phase.Claiming;
            emit SeedDrawn(jobId, c.round, r.seed, r.claimEnd);
            return;
        }
        emit DrawFailed(jobId, c.round, r.drawsLeft - 1);
        if (--r.drawsLeft != 0) {
            r.drawBlock = uint64(block.number) + DRAW_DELAY_BLOCKS;
            return;
        }
        unseat(jobId, c, r);
    }

    function ticketKey(bytes32 jobId, uint8 round, address juror, uint256 ticket) public view returns (bytes32) {
        return keccak256(abi.encode(rounds[jobId][round].seed, jobId, round, juror, ticket));
    }

    /// @notice A juror claims one of its tickets during the claim window and locks one seat for it. The lowest claimed
    /// keys sit; a lower claim unseats the highest one and releases its lock.
    function claimSeat(bytes32 jobId, uint256 ticket) external {
        Case storage c = cases[jobId];
        Round storage r = rounds[jobId][c.round];
        if (c.phase != Phase.Claiming || block.timestamp >= r.claimEnd) revert NotReady();
        if (msg.sender == c.appellant && c.round == 1 || JobPartiesx(marketplace).isParty(jobId, msg.sender)) {
            revert Unauthorized();
        }
        uint256 lock = seatLock(c);
        bytes32 id = keccak256(abi.encode(jobId, c.round, msg.sender, ticket));
        // Tickets come from the bond before the job existed, and never from more than the juror still bonds.
        uint256 bond = stake.bondBefore(msg.sender, c.createdBlock);
        uint256 current = stake.jurorBond(msg.sender);
        if (ticket >= (current < bond ? current : bond) / lock || claimed[id]) revert InvalidTicket();
        claimed[id] = true;
        bytes32 key = ticketKey(jobId, c.round, msg.sender, ticket);
        Seat[] storage seated = seats[jobId][c.round];
        uint256 count = seated.length;
        if (count == size(c)) {
            Seat memory last = seated[count - 1];
            if (key >= last.key) revert InvalidTicket();
            stake.unlockSeat(last.juror, lock);
            seated.pop();
            --count;
        }
        stake.lockSeat(msg.sender, lock);
        seated.push(Seat(msg.sender, key));
        for (uint256 i = count; i > 0 && seated[i - 1].key > key; --i) {
            seated[i] = seated[i - 1];
            seated[i - 1] = Seat(msg.sender, key);
        }
        emit SeatClaimed(jobId, c.round, msg.sender, ticket);
    }

    /// @notice Anyone seats the claimed jury after the claim window. Fewer claims than seats leave the round unseated.
    function seatJury(bytes32 jobId) external {
        Case storage c = cases[jobId];
        Round storage r = rounds[jobId][c.round];
        if (c.phase != Phase.Claiming || block.timestamp < r.claimEnd) revert NotReady();
        Seat[] storage seated = seats[jobId][c.round];
        if (seated.length < size(c)) return unseat(jobId, c, r);
        for (uint256 i; i < seated.length; ++i) {
            emit JurorDrawn(jobId, c.round, seated[i].juror);
        }
        c.phase = Phase.Voting;
        r.commitEnd = r.claimEnd + c.votingSeconds;
        r.revealEnd = r.commitEnd + REVEAL_SECONDS;
    }

    function isSeated(bytes32 jobId, uint8 round, address juror) public view returns (bool) {
        Seat[] storage seated = seats[jobId][round];
        for (uint256 i; i < seated.length; ++i) {
            if (seated[i].juror == juror) return true;
        }
        return false;
    }

    function commitVote(bytes32 jobId, bytes32 commitment) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Voting || block.timestamp >= rounds[jobId][c.round].commitEnd) revert NotReady();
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

    /// @notice A juror's one vote counts for every seat it holds.
    function revealVote(bytes32 jobId, bytes32 digest, bytes32 salt) external {
        Case storage c = cases[jobId];
        Round storage r = rounds[jobId][c.round];
        if (c.phase != Phase.Voting || block.timestamp < r.commitEnd || block.timestamp >= r.revealEnd) {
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

    /// @notice Anyone rules a round after its reveal window. A challenge convicts only on a strict majority of seats
    /// for one digest other than the paid one and NO_INPUTS; otherwise the paid digest is upheld. An escalation rules
    /// for a digest with a strict majority (NO_INPUTS rules for nothing) and is otherwise neutral.
    function rule(bytes32 jobId) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Voting || block.timestamp < rounds[jobId][c.round].revealEnd) revert NotReady();
        (bool hasMajority, bytes32 digest, bool isUpheld) = tally(jobId, c, c.round);
        emit RoundRuled(jobId, c.round, hasMajority, digest);
        c.isUpheld = isUpheld;
        if (c.round == 1) return finish(c, hasMajority, digest);
        c.phase = Phase.Ruled;
        c.firstHasMajority = hasMajority;
        c.firstVerdict = digest;
        c.firstIsUpheld = isUpheld;
        c.hasMajority = hasMajority;
        c.verdict = digest;
        c.appealEnd = uint64(block.timestamp) + APPEAL_SECONDS;
    }

    /// @dev Returns the round's ruling and, for a challenge, whether a strict majority of seats voted to uphold
    /// (the paid digest or NO_INPUTS).
    function tally(bytes32 jobId, Case storage c, uint8 round)
        private
        view
        returns (bool hasMajority, bytes32 digest, bool isUpheld)
    {
        Seat[] storage seated = seats[jobId][round];
        uint256 upholding;
        for (uint256 i; i < seated.length; ++i) {
            bytes32 vote = votes[jobId][round][seated[i].juror].digest;
            if (c.paid != bytes32(0) && (vote == c.paid || vote == NO_INPUTS)) ++upholding;
            if (vote == bytes32(0) || hasMajority) continue;
            uint256 count;
            for (uint256 j; j < seated.length; ++j) {
                if (votes[jobId][round][seated[j].juror].digest == vote) ++count;
            }
            if (2 * count > seated.length && vote != NO_INPUTS && vote != c.paid) (hasMajority, digest) = (true, vote);
            if (2 * count > seated.length && vote == c.paid) (hasMajority, digest) = (true, vote);
        }
        if (c.paid == bytes32(0)) return (hasMajority, digest, false);
        if (hasMajority && digest != c.paid) return (true, digest, false);
        return (true, c.paid, 2 * upholding > seated.length);
    }

    /// @notice Anyone except a first-round juror may appeal a first-round ruling, bonding the appeal jury's fees: the
    /// challenger an upheld digest, the miners a conviction, anyone a neutral escalation. The bond is repaid first
    /// from the pot whenever the appeal changes the verdict or cannot be seated; an appeal that changes nothing
    /// pays its jurors.
    function appeal(bytes32 jobId) external payable {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Ruled || block.timestamp >= c.appealEnd) revert NotReady();
        if (msg.value != APPEAL_SIZE * c.fee || isSeated(jobId, 0, msg.sender)) revert Unauthorized();
        c.appellant = msg.sender;
        c.round = 1;
        c.appealEnd = uint64(block.timestamp);
        stake.fundPot{value: msg.value}(jobId);
        emit Appealed(jobId, msg.sender);
        startRound(jobId, c);
    }

    /// @notice Anyone closes a first-round ruling nobody appealed.
    function close(bytes32 jobId) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Ruled || block.timestamp < c.appealEnd) revert NotReady();
        finish(c, c.firstHasMajority, c.firstVerdict);
    }

    /// @dev An unseated first round upholds a challenged paid digest (the bond goes back) and makes an escalation
    /// neutral; an unseated appeal leaves the first ruling in force and returns the appeal bond.
    function unseat(bytes32 jobId, Case storage c, Round storage r) private {
        r.isUnseated = true;
        Seat[] storage seated = seats[jobId][c.round];
        uint256 lock = seatLock(c);
        for (uint256 i; i < seated.length; ++i) {
            stake.unlockSeat(seated[i].juror, lock);
        }
        delete seats[jobId][c.round];
        emit JuryUnseated(jobId, c.round);
        if (c.round == 1) {
            c.isUpheld = c.firstIsUpheld;
            return finish(c, c.firstHasMajority, c.firstVerdict);
        }
        finish(c, c.paid != bytes32(0), c.paid);
    }

    function finish(Case storage c, bool hasMajority, bytes32 digest) private {
        c.phase = Phase.Final;
        c.hasMajority = hasMajority;
        c.verdict = digest;
    }

    /// @notice The final verdict; whether the first round was never seated (then nobody was judged); and, for a
    /// challenge, whether a strict majority of the deciding round voted to uphold the paid digest.
    function verdict(bytes32 jobId)
        external
        view
        returns (bool isFinal, bool hasMajority, bytes32 digest, bool isUnseated, bool isUpheld)
    {
        Case storage c = cases[jobId];
        return (c.phase == Phase.Final, c.hasMajority, c.verdict, rounds[jobId][0].isUnseated, c.isUpheld);
    }

    /// @notice How many seats of a round revealed a vote.
    function revealedSeats(bytes32 jobId, uint8 round) external view returns (uint256 count) {
        Seat[] storage seated = seats[jobId][round];
        for (uint256 i; i < seated.length; ++i) {
            if (votes[jobId][round][seated[i].juror].digest != bytes32(0)) ++count;
        }
    }

    function getCase(bytes32 jobId) external view returns (Case memory) {
        return cases[jobId];
    }

    function getRound(bytes32 jobId, uint8 round) external view returns (Round memory) {
        return rounds[jobId][round];
    }

    function getSeats(bytes32 jobId, uint8 round) external view returns (Seat[] memory) {
        return seats[jobId][round];
    }

    /// @notice Repays a right appellant first, then pays each seat coherent with the final verdict its fee and
    /// charges every other seat: all of its lock for voting a paid digest the jury convicted, three fees for
    /// absence or any other vote against the verdict. Under a challenge an upheld digest makes the paid digest and
    /// NO_INPUTS coherent; under a neutral escalation every seat that revealed is. Returns the fees paid.
    function settleJurors(bytes32 jobId) external returns (uint256 feesPaid) {
        if (msg.sender != marketplace) revert Unauthorized();
        Case storage c = cases[jobId];
        if (c.phase != Phase.Final || c.isSettled) revert NotReady();
        c.isSettled = true;
        // An appeal ending neutral changed nothing a payout depends on in the appellant's favour: its bond pays jurors.
        bool isChanged =
            rounds[jobId][1].isUnseated || c.hasMajority && (!c.firstHasMajority || c.verdict != c.firstVerdict);
        if (c.appellant != address(0) && isChanged) stake.payPot(jobId, c.appellant, APPEAL_SIZE * c.fee);
        uint256 lock = seatLock(c);
        bool isConviction = c.paid != bytes32(0) && c.verdict != c.paid;
        for (uint8 round; round <= c.round; ++round) {
            Seat[] storage seated = seats[jobId][round];
            for (uint256 i; i < seated.length; ++i) {
                address juror = seated[i].juror;
                bytes32 digest = votes[jobId][round][juror].digest;
                bool isCoherent = digest != bytes32(0)
                    && (c.paid == bytes32(0)
                        && !c.hasMajority
                        || digest == c.verdict
                        || digest == NO_INPUTS
                        && c.paid != bytes32(0)
                        && !isConviction);
                if (isCoherent) {
                    stake.unlockSeat(juror, lock);
                    feesPaid += stake.payPot(jobId, juror, c.fee);
                } else {
                    stake.slashSeat(
                        juror, lock, isConviction && digest == c.paid ? lock : ABSENCE_MULTIPLE * c.fee, jobId
                    );
                }
            }
        }
    }

    function seatLock(Case storage c) private view returns (uint256) {
        return JUROR_LOCK_MULTIPLE * c.fee;
    }

    function size(Case storage c) private view returns (uint8) {
        return c.round == 0 ? JURY_SIZE : APPEAL_SIZE;
    }
}
