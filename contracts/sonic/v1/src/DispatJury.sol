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
/// strict majority and is otherwise neutral. One appeal to a larger jury is open to anyone who bonds it. Every step
/// after the opening is open to anyone, so one honest party can carry a case to its end alone.
contract DispatJury {
    uint8 public constant JURY_SIZE = 5;
    uint8 public constant APPEAL_SIZE = 2 * JURY_SIZE + 1;
    uint64 public constant DRAW_DELAY_BLOCKS = 5;
    /// @notice A round must record a seed within a day of opening. A lapsed seed block only schedules another, so
    /// a party cannot void a round by staying away; a round that records no seed in time ends as if nobody judged
    /// it and the side that opened it pays (see lapse).
    uint64 public constant SEED_SECONDS = 1 days;
    /// @notice Each open bonded job reserves this many seat locks of juror bond, the five first-round seats plus the
    /// eleven appeal seats; a job is refused unless the bond held before its creation block outside its client, and
    /// the bond seats can lock now, both cover every open job's reservation and its own (see admit).
    uint256 public constant POOL_SEATS = 16;
    uint64 public constant CLAIM_SECONDS = 1 hours;
    uint64 public constant REVEAL_SECONDS = 1 hours;
    uint64 public constant APPEAL_SECONDS = 1 days;
    uint64 public constant MAXIMUM_VOTING_SECONDS = 1 days + 1 hours;
    /// @dev A seat locks 11 fees: all of it is lost for voting a paid digest the jury convicts, 3 fees for absence or
    /// any other vote against the final verdict.
    uint256 public constant JUROR_LOCK_MULTIPLE = 11;
    /// @notice The absence charge in fees, and the least a claim locks: a claim locks the seat lock, or the wallet's
    /// whole free bond when less is free, so locks on other jobs never take a ticket away; it is refused when less
    /// than this many fees is free, so every seat pays the absence charge in full. Every charge against a seat is
    /// capped at what it locked.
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
        /// @dev What the claim locked: the seat lock, or less when the wallet had less free (ABSENCE_MULTIPLE).
        uint96 locked;
        bytes32 key;
    }

    struct Round {
        bytes32 seed;
        uint64 drawBlock;
        uint64 seedDeadline;
        uint64 claimEnd;
        uint64 commitEnd;
        uint64 revealEnd;
        uint16 reschedules;
        bool isUnseated;
        bool isLapsed;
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
    /// @dev The account whose transaction deployed the jury; only a marketplace deployed by it may attach. Kept in
    /// storage, not as an immutable, so the runtime code and its pinned hash are the same for every deployment.
    address private deployer;
    mapping(bytes32 => Case) private cases;
    mapping(bytes32 => Round[2]) private rounds;
    mapping(bytes32 => mapping(uint8 => Seat[])) private seats;
    mapping(bytes32 => mapping(uint8 => mapping(address => Vote))) private votes;
    /// @dev Tickets claimed, by keccak(job, round, juror, ticket).
    mapping(bytes32 => bool) private claimed;
    /// @notice Juror bond reserved for each open bonded job (POOL_SEATS seat locks), and their sum.
    mapping(bytes32 => uint256) public reservations;
    uint256 public reserved;

    error Unauthorized();
    error NotReady();
    error InvalidVote();
    error InvalidTicket();
    error ShallowPool();

    event CaseOpened(bytes32 indexed jobId, uint8 round, uint64 drawBlock);
    event SeedDrawn(bytes32 indexed jobId, uint8 indexed round, bytes32 seed, uint64 claimEnd);
    /// @notice A seed block lapsed or read as zero; `reschedules` counts them for the round, so a watcher sees a
    /// case whose seed was re-rolled.
    event SeedRescheduled(bytes32 indexed jobId, uint8 indexed round, uint64 drawBlock, uint16 reschedules);
    event SeedLapsed(bytes32 indexed jobId, uint8 indexed round);
    event SeatClaimed(bytes32 indexed jobId, uint8 indexed round, address indexed juror, uint256 ticket);
    event JurorDrawn(bytes32 indexed jobId, uint8 indexed round, address indexed juror);
    event JuryUnseated(bytes32 indexed jobId, uint8 round);
    event VoteCommitted(bytes32 indexed jobId, uint8 indexed round, address indexed juror);
    event VoteRevealed(bytes32 indexed jobId, uint8 indexed round, address indexed juror, bytes32 digest);
    event RoundRuled(bytes32 indexed jobId, uint8 round, bool hasMajority, bytes32 digest);
    event Appealed(bytes32 indexed jobId, address indexed appellant);
    event CaseFinal(bytes32 indexed jobId, bool hasMajority, bytes32 verdict);
    event SeatsReserved(bytes32 indexed jobId, uint256 amount, uint256 reserved);
    event SeatsReleased(bytes32 indexed jobId, uint256 amount, uint256 reserved);
    event Attached(address indexed marketplace, address indexed stake);
    event SeatEvicted(bytes32 indexed jobId, uint8 indexed round, address indexed juror, bytes32 key, uint256 amount);

    constructor() {
        // forge-lint: disable-next-line(tx-origin)
        deployer = tx.origin;
    }

    /// @notice Binds the jury, once, to the marketplace deploying it and that marketplace's stake vault. Only a
    /// marketplace deployed in a transaction of the jury's own deployer may attach, so nobody else can take the
    /// jury between the two deployments.
    function attach(DispatStake stakeContract) external {
        // forge-lint: disable-next-line(tx-origin)
        if (marketplace != address(0) || tx.origin != deployer) revert Unauthorized();
        marketplace = msg.sender;
        stake = stakeContract;
        emit Attached(msg.sender, address(stakeContract));
    }

    /// @notice Reserves, for a bonded job that became fully funded, POOL_SEATS seat locks of 11 `fee`s until it can no
    /// longer open or continue a case. Refused unless both cover every open job's reservation plus this one: the
    /// bond held before the job's creation block outside `client` (the bond its tickets count), and the bond held
    /// now. Neither counts bond whose owner asked to leave: a job reserved after that request never relies on it,
    /// so the request's release time, which outlasts every job reserved before it, is never held up by a job that
    /// can still seat. A case's seats never lock more than its reservation and the reservations never exceed the
    /// lockable bond, so the free lockable bond always covers what an open case may still lock, whatever other
    /// cases hold. Counted over the pool, not per wallet: the client software applies a stricter check per wallet.
    function admit(bytes32 jobId, address client, uint256 fee, uint64 createdBlock) external {
        if (msg.sender != marketplace) revert Unauthorized();
        uint256 need = POOL_SEATS * JUROR_LOCK_MULTIPLE * fee;
        uint256 total = reserved + need;
        uint256 frozen = stake.totalBondedBefore(createdBlock) - stake.bondBefore(client, createdBlock);
        if (frozen < total || stake.totalBonded() < total) revert ShallowPool();
        reserved = total;
        reservations[jobId] = need;
        emit SeatsReserved(jobId, need, total);
    }

    /// @notice Releases a bonded job's reservation once its funding was withdrawn or it ended without a case
    /// (marketplace only). A case releases it when it is settled.
    function release(bytes32 jobId) external {
        if (msg.sender != marketplace) revert Unauthorized();
        unreserve(jobId);
    }

    function unreserve(bytes32 jobId) private {
        uint256 amount = reservations[jobId];
        if (amount == 0) return;
        delete reservations[jobId];
        reserved -= amount;
        emit SeatsReleased(jobId, amount, reserved);
    }

    /// @notice Opens a case on a challenged paid digest, or on disagreeing reveals when `paid` is zero. Every round
    /// counts bonds as they stood before `createdBlock`, the block the job was created in, so nobody can bond in
    /// reaction to a job, a challenge or a ruling. The seed deadline runs from `openBy` at the latest, the last
    /// moment the job could open a case while its parties act, so a case opened late cannot outlive the bonds.
    function open(bytes32 jobId, uint256 fee, uint64 votingSeconds, bytes32 paid, uint64 createdBlock, uint64 openBy)
        external
    {
        if (msg.sender != marketplace) revert Unauthorized();
        Case storage c = cases[jobId];
        if (c.phase != Phase.None) revert NotReady();
        c.fee = fee;
        c.paid = paid;
        c.createdBlock = createdBlock;
        c.votingSeconds = votingSeconds < MAXIMUM_VOTING_SECONDS ? votingSeconds : MAXIMUM_VOTING_SECONDS;
        startRound(jobId, c, block.timestamp < openBy ? uint64(block.timestamp) : openBy);
    }

    function startRound(bytes32 jobId, Case storage c, uint64 openedAt) private {
        Round storage r = rounds[jobId][c.round];
        r.drawBlock = uint64(block.number) + DRAW_DELAY_BLOCKS;
        r.seedDeadline = openedAt + SEED_SECONDS;
        c.phase = Phase.Seeding;
        emit CaseOpened(jobId, c.round, r.drawBlock);
    }

    /// @notice Anyone records the seed once its block exists and opens the claims. A seed block past the blockhash
    /// horizon, or one whose hash reads as zero, is not a failed draw: it only schedules a new seed block, as often
    /// as needed, until the round's seed deadline. A round with no seed by then lapses. Recording the seed is the
    /// duty of every ticket holder and party: a party that alone watches can let seed blocks lapse until one
    /// suits it, which only helps when no honest ticket holder is watching either.
    function draw(bytes32 jobId) external {
        Case storage c = cases[jobId];
        Round storage r = rounds[jobId][c.round];
        if (c.phase != Phase.Seeding) revert NotReady();
        if (block.timestamp >= r.seedDeadline) return lapse(jobId, c, r);
        if (block.number <= r.drawBlock) revert NotReady();
        bytes32 seed = block.number - r.drawBlock <= BLOCKHASH_HORIZON ? blockhash(r.drawBlock) : bytes32(0);
        if (seed == bytes32(0)) {
            r.drawBlock = uint64(block.number) + DRAW_DELAY_BLOCKS;
            emit SeedRescheduled(jobId, c.round, r.drawBlock, ++r.reschedules);
            return;
        }
        r.seed = seed;
        r.claimEnd = uint64(block.timestamp) + CLAIM_SECONDS;
        c.phase = Phase.Claiming;
        emit SeedDrawn(jobId, c.round, seed, r.claimEnd);
    }

    /// @dev Nobody recorded a seed in a day: every party stayed away, and whoever opened the round pays for parking
    /// it. A challenge: the paid digest stands and the bond is lost, as under a majority that upholds. An escalation:
    /// neutral. An appeal: the first ruling stands and the appeal bond is not repaid.
    function lapse(bytes32 jobId, Case storage c, Round storage r) private {
        r.isLapsed = true;
        emit SeedLapsed(jobId, c.round);
        if (c.round == 1) {
            c.isUpheld = c.firstIsUpheld;
            return finish(jobId, c, c.firstHasMajority, c.firstVerdict);
        }
        c.isUpheld = c.paid != bytes32(0);
        finish(jobId, c, c.isUpheld, c.paid);
    }

    function ticketKey(bytes32 jobId, uint8 round, address juror, uint256 ticket) public view returns (bytes32) {
        return keccak256(abi.encode(rounds[jobId][round].seed, jobId, round, juror, ticket));
    }

    /// @notice A juror claims one of its tickets during the claim window and locks one seat for it: the seat lock, or
    /// all its free bond when less is free but at least the absence charge (ABSENCE_MULTIPLE fees). The lowest
    /// claimed keys sit; a lower claim unseats the highest one and releases its lock.
    function claimSeat(bytes32 jobId, uint256 ticket) external {
        Case storage c = cases[jobId];
        Round storage r = rounds[jobId][c.round];
        if (c.phase != Phase.Claiming || block.timestamp >= r.claimEnd) revert NotReady();
        // No ticket that sat in the first round sits on the appeal of its ruling; the wallet's other tickets may.
        if (
            c.round == 1 && (msg.sender == c.appellant || hasSat(jobId, ticketKey(jobId, 0, msg.sender, ticket)))
                || JobPartiesx(marketplace).isParty(jobId, msg.sender)
        ) revert Unauthorized();
        uint256 lock = seatLock(c);
        bytes32 id = keccak256(abi.encode(jobId, c.round, msg.sender, ticket));
        // Tickets come from the bond before the job existed, and never from more than seats can still lock.
        uint256 bond = stake.bondBefore(msg.sender, c.createdBlock);
        uint256 current = stake.lockableBond(msg.sender);
        if (ticket >= (current < bond ? current : bond) / lock || claimed[id]) revert InvalidTicket();
        claimed[id] = true;
        bytes32 key = ticketKey(jobId, c.round, msg.sender, ticket);
        Seat[] storage seated = seats[jobId][c.round];
        uint256 count = seated.length;
        if (count == size(c)) {
            Seat memory last = seated[count - 1];
            if (key >= last.key) revert InvalidTicket();
            stake.unlockSeat(last.juror, last.locked);
            seated.pop();
            emit SeatEvicted(jobId, c.round, last.juror, last.key, last.locked);
            --count;
        }
        // The floor is the absence charge, three fees: the seat lock is JUROR_LOCK_MULTIPLE fees, so the division is
        // exact. It is computed from `lock` because `ABSENCE_MULTIPLE * c.fee` made the jury's bytecode depend on
        // which files one compiler run holds; scripts/check-jury-pin.mjs holds the standard build to the pin.
        Seat memory claim = Seat(
            msg.sender, uint96(stake.lockSeat(msg.sender, lock, lock / JUROR_LOCK_MULTIPLE * ABSENCE_MULTIPLE)), key
        );
        seated.push(claim);
        for (uint256 i = count; i > 0 && seated[i - 1].key > key; --i) {
            seated[i] = seated[i - 1];
            seated[i - 1] = claim;
        }
        emit SeatClaimed(jobId, c.round, msg.sender, ticket);
    }

    /// @notice Anyone seats the claimed jury after the claim window. Fewer claims than seats leave the round
    /// unseated. The windows run from the end of the claims, and a seated juror's first commit seats the jury
    /// itself, so a late call leaves no juror without time to vote.
    function seatJury(bytes32 jobId) external {
        Case storage c = cases[jobId];
        Round storage r = rounds[jobId][c.round];
        if (c.phase != Phase.Claiming || block.timestamp < r.claimEnd) revert NotReady();
        if (seats[jobId][c.round].length < size(c)) return unseat(jobId, c, r);
        seat(jobId, c, r);
    }

    function seat(bytes32 jobId, Case storage c, Round storage r) private {
        Seat[] storage seated = seats[jobId][c.round];
        for (uint256 i; i < seated.length; ++i) {
            emit JurorDrawn(jobId, c.round, seated[i].juror);
        }
        c.phase = Phase.Voting;
        r.commitEnd = r.claimEnd + c.votingSeconds;
        r.revealEnd = r.commitEnd + REVEAL_SECONDS;
    }

    /// @dev Whether a first-round seat holds `key`: keys are unique per wallet and ticket.
    function hasSat(bytes32 jobId, bytes32 key) private view returns (bool) {
        Seat[] storage seated = seats[jobId][0];
        for (uint256 i; i < seated.length; ++i) {
            if (seated[i].key == key) return true;
        }
        return false;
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
        Round storage r = rounds[jobId][c.round];
        if (c.phase == Phase.Claiming && block.timestamp >= r.claimEnd && seats[jobId][c.round].length == size(c)) {
            seat(jobId, c, r);
        }
        if (c.phase != Phase.Voting || block.timestamp >= r.commitEnd) revert NotReady();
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
    /// for a digest with a strict majority (NO_INPUTS rules for nothing) and is otherwise neutral. An appeal changes
    /// the first ruling only by a strict majority for a digest; without one it leaves the first ruling in force, in
    /// every case type, and its bond pays its seats like a lost appeal's.
    function rule(bytes32 jobId) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Voting || block.timestamp < rounds[jobId][c.round].revealEnd) revert NotReady();
        (bool hasMajority, bytes32 digest, bool isUpheld) = tally(jobId, c, c.round);
        if (c.round == 1) {
            (bytes32 strict,) = winner(jobId, c, 1);
            if (strict == bytes32(0)) {
                emit RoundRuled(jobId, 1, false, bytes32(0));
                c.isUpheld = c.firstIsUpheld;
                return finish(jobId, c, c.firstHasMajority, c.firstVerdict);
            }
            emit RoundRuled(jobId, 1, hasMajority, digest);
            c.isUpheld = isUpheld;
            return finish(jobId, c, hasMajority, digest);
        }
        emit RoundRuled(jobId, 0, hasMajority, digest);
        c.isUpheld = isUpheld;
        c.phase = Phase.Ruled;
        c.firstHasMajority = hasMajority;
        c.firstVerdict = digest;
        c.firstIsUpheld = isUpheld;
        c.hasMajority = hasMajority;
        c.verdict = digest;
        // From the end of the reveals, so a late ruling cannot stretch the case.
        c.appealEnd = rounds[jobId][0].revealEnd + APPEAL_SECONDS;
    }

    /// @dev Returns the round's ruling and, for a challenge, whether a strict majority of seats voted to uphold
    /// (the paid digest or NO_INPUTS), which costs the challenger its bond.
    function tally(bytes32 jobId, Case storage c, uint8 round)
        private
        view
        returns (bool hasMajority, bytes32 digest, bool isUpheld)
    {
        uint256 upholding;
        (digest, upholding) = winner(jobId, c, round);
        if (c.paid == bytes32(0)) return (digest != bytes32(0), digest, false);
        if (digest != bytes32(0) && digest != c.paid) return (true, digest, false);
        return (true, c.paid, 2 * upholding > seats[jobId][round].length);
    }

    /// @dev The digest a strict majority of the round's seats voted (never NO_INPUTS), or zero; and how many seats
    /// upheld a challenged digest (the paid digest or NO_INPUTS).
    function winner(bytes32 jobId, Case storage c, uint8 round)
        private
        view
        returns (bytes32 digest, uint256 upholding)
    {
        Seat[] storage seated = seats[jobId][round];
        for (uint256 i; i < seated.length; ++i) {
            bytes32 vote = votes[jobId][round][seated[i].juror].digest;
            if (c.paid != bytes32(0) && (vote == c.paid || vote == NO_INPUTS)) ++upholding;
            if (vote == bytes32(0) || vote == NO_INPUTS || digest != bytes32(0)) continue;
            uint256 count;
            for (uint256 j; j < seated.length; ++j) {
                if (votes[jobId][round][seated[j].juror].digest == vote) ++count;
            }
            if (2 * count > seated.length) digest = vote;
        }
    }

    /// @notice Anyone except a first-round juror may appeal a first-round ruling, bonding the appeal jury's fees: the
    /// challenger an upheld digest, the miners a conviction, anyone a neutral escalation. The bond is repaid first
    /// from the pot whenever the appeal changes the verdict or cannot be seated; an appeal that changes nothing,
    /// for want of a strict majority or by confirming the ruling, pays its jurors and the pot burns the rest.
    function appeal(bytes32 jobId) external payable {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Ruled || block.timestamp >= c.appealEnd) revert NotReady();
        if (msg.value != APPEAL_SIZE * c.fee || isSeated(jobId, 0, msg.sender)) revert Unauthorized();
        c.appellant = msg.sender;
        c.round = 1;
        c.appealEnd = uint64(block.timestamp);
        stake.fundPot{value: msg.value}(jobId);
        emit Appealed(jobId, msg.sender);
        startRound(jobId, c, uint64(block.timestamp));
    }

    /// @notice Anyone closes a first-round ruling nobody appealed.
    function close(bytes32 jobId) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Ruled || block.timestamp < c.appealEnd) revert NotReady();
        finish(jobId, c, c.firstHasMajority, c.firstVerdict);
    }

    /// @dev An unseated first round upholds a challenged paid digest (the bond goes back) and makes an escalation
    /// neutral; an unseated appeal leaves the first ruling in force and returns the appeal bond.
    function unseat(bytes32 jobId, Case storage c, Round storage r) private {
        r.isUnseated = true;
        Seat[] storage seated = seats[jobId][c.round];
        for (uint256 i; i < seated.length; ++i) {
            stake.unlockSeat(seated[i].juror, seated[i].locked);
        }
        delete seats[jobId][c.round];
        emit JuryUnseated(jobId, c.round);
        if (c.round == 1) {
            c.isUpheld = c.firstIsUpheld;
            return finish(jobId, c, c.firstHasMajority, c.firstVerdict);
        }
        finish(jobId, c, c.paid != bytes32(0), c.paid);
    }

    function finish(bytes32 jobId, Case storage c, bool hasMajority, bytes32 digest) private {
        c.phase = Phase.Final;
        c.hasMajority = hasMajority;
        c.verdict = digest;
        emit CaseFinal(jobId, hasMajority, digest);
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

    /// @notice How many seats of a round revealed a digest (NO_INPUTS is no digest): the seats a round without a
    /// strict majority pays a fee.
    function revealedSeats(bytes32 jobId, uint8 round) external view returns (uint256 count) {
        Seat[] storage seated = seats[jobId][round];
        for (uint256 i; i < seated.length; ++i) {
            bytes32 vote = votes[jobId][round][seated[i].juror].digest;
            if (vote != bytes32(0) && vote != NO_INPUTS) ++count;
        }
    }

    /// @notice How many seats a round seated: a neutral escalation charges its disclosing miners one fee for each
    /// seat of the first round, whatever the seat voted.
    function seatedCount(bytes32 jobId, uint8 round) external view returns (uint256) {
        return seats[jobId][round].length;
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

    /// @notice Settles every seat by the final verdict and its vote, the appeal's first, then repays a right appellant:
    /// | vote \ final | majority for the paid digest | majority for another digest | no majority (upheld or neutral) |
    /// | the verdict digest | lock + fee | lock + fee | - |
    /// | the paid digest | (the verdict) | 11 fees lost | lock + fee |
    /// | another digest | 3 fees lost | 3 fees lost | lock + fee |
    /// | NO_INPUTS | lock, no fee | 3 fees lost | lock, no fee |
    /// | absent | 3 fees lost | 3 fees lost | 3 fees lost |
    /// "Majority" is a strict majority of the deciding round's seats for one digest: the appeal's when it has one,
    /// else the first round's; the seats of an appeal without one settle in the "no majority" column. Releases the
    /// job's reservation first. Returns the fees paid to first-round seats, which the challenge bond pays.
    function settleJurors(bytes32 jobId) external returns (uint256 feesPaid) {
        if (msg.sender != marketplace) revert Unauthorized();
        Case storage c = cases[jobId];
        if (c.phase != Phase.Final || c.isSettled) revert NotReady();
        c.isSettled = true;
        unreserve(jobId);
        // An unseated or lapsed appeal has no seats, so its strict majority is zero. The seats go before the appellant,
        // so a repaid appellant never leaves a seat that voted a digest unpaid.
        (bytes32 appealed,) = winner(jobId, c, 1);
        (bytes32 first,) = winner(jobId, c, 0);
        settleRound(jobId, c, 1, appealed);
        feesPaid = settleRound(jobId, c, 0, appealed != bytes32(0) ? appealed : first);
        // An appeal that left the ruling as it was changed nothing in the appellant's favour: its bond paid jurors.
        bool isChanged =
            rounds[jobId][1].isUnseated || c.hasMajority && (!c.firstHasMajority || c.verdict != c.firstVerdict);
        if (c.appellant != address(0) && isChanged) stake.payPot(jobId, c.appellant, APPEAL_SIZE * c.fee);
    }

    function settleRound(bytes32 jobId, Case storage c, uint8 round, bytes32 strict) private returns (uint256 paid) {
        Seat[] storage seated = seats[jobId][round];
        for (uint256 i; i < seated.length; ++i) {
            paid += settleSeat(jobId, c, seated[i], votes[jobId][round][seated[i].juror].digest, strict);
        }
    }

    /// @dev A seat loses at most what it locked; what a smaller lock cannot pay is missing from the pot, which pays
    /// fees before it burns anything.
    function settleSeat(bytes32 jobId, Case storage c, Seat storage held, bytes32 vote, bytes32 strict)
        private
        returns (uint256)
    {
        address juror = held.juror;
        uint256 lock = held.locked;
        uint256 charge = ABSENCE_MULTIPLE * c.fee;
        if (charge > lock) charge = lock;
        if (vote == bytes32(0)) return slash(jobId, juror, lock, charge);
        if (vote == NO_INPUTS) {
            if (strict != bytes32(0) && strict != c.paid) return slash(jobId, juror, lock, charge);
            stake.unlockSeat(juror, lock);
            return 0;
        }
        if (strict != bytes32(0) && vote != strict) {
            return slash(jobId, juror, lock, vote == c.paid ? lock : charge);
        }
        stake.unlockSeat(juror, lock);
        return stake.payPot(jobId, juror, c.fee);
    }

    function slash(bytes32 jobId, address juror, uint256 lock, uint256 amount) private returns (uint256) {
        stake.slashSeat(juror, lock, amount, jobId);
        return 0;
    }

    function seatLock(Case storage c) private view returns (uint256) {
        return JUROR_LOCK_MULTIPLE * c.fee;
    }

    function size(Case storage c) private view returns (uint8) {
        return c.round == 0 ? JURY_SIZE : APPEAL_SIZE;
    }
}
