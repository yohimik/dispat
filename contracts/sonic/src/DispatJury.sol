// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatStake} from "./DispatStake.sol";

interface JobPartiesx {
    function isParty(bytes32 jobId, address account) external view returns (bool);
}

/// @notice Juries for the bonded open market, seated by stake tickets. A juror's bond as it stood before the block
/// a round opened in buys one ticket per seat lock; ticket i's key is keccak(seed, job, round, juror, i), where the
/// seed is the hash of a block mined after the round opened. Keys under a threshold win, and the jury is the
/// lowest winning keys its owners claim; a winning ticket left unclaimed is an absence anyone can report. So once
/// the seed exists no action changes the jury except a juror withholding its own seat, which costs an absence fee
/// and never seats anyone else's chosen juror. A wallet may hold several seats, each with its own lock, so seats
/// follow stake however it is split. A round rules for a digest only with a strict majority of seats; otherwise
/// it is neutral. One appeal to a larger jury is open to anyone who bonds it; the appeal verdict is final.
contract DispatJury {
    uint8 public constant JURY_SIZE = 5;
    uint8 public constant APPEAL_SIZE = 2 * JURY_SIZE + 1;
    uint8 public constant MAXIMUM_DRAWS = 3;
    uint64 public constant DRAW_DELAY_BLOCKS = 5;
    uint64 public constant CLAIM_SECONDS = 1 hours;
    uint64 public constant REVEAL_SECONDS = 1 hours;
    uint64 public constant APPEAL_SECONDS = 1 days;
    uint64 public constant MAXIMUM_VOTING_SECONDS = 1 days + 1 hours;
    /// @dev A seat locks 11 fees: all of it is lost for upholding a paid digest the final verdict rejects, 3 fees
    /// for absence or any other vote against the final verdict.
    uint256 public constant JUROR_LOCK_MULTIPLE = 11;
    uint256 public constant ABSENCE_MULTIPLE = 3;
    /// @dev The threshold expects this many winning tickets per seat among the bond outside the job's parties.
    uint256 public constant TICKETS_PER_SEAT = 4;
    /// @notice The vote of a juror that could fetch no offer hashing to the recipe: it upholds a challenged paid
    /// digest, since the challenger carries the burden of showing the inputs, and is neutral in an escalation.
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
        uint256 threshold;
        uint256 tickets;
        uint64 openBlock;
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
        bool isSettled;
        bool firstHasMajority;
        uint64 appealEnd;
        uint64 votingSeconds;
        uint256 fee;
        uint256 partyBond;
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
    /// @dev Tickets claimed or reported, by keccak(job, round, juror, ticket).
    mapping(bytes32 => bool) private settledTickets;

    error Unauthorized();
    error NotReady();
    error InvalidVote();
    error InvalidTicket();

    event CaseOpened(bytes32 indexed jobId, uint8 round, uint64 drawBlock);
    event SeedDrawn(bytes32 indexed jobId, uint8 indexed round, bytes32 seed, uint256 threshold, uint64 claimEnd);
    event DrawFailed(bytes32 indexed jobId, uint8 round, uint8 drawsLeft);
    event SeatClaimed(bytes32 indexed jobId, uint8 indexed round, address indexed juror, uint256 ticket);
    event JurorDrawn(bytes32 indexed jobId, uint8 indexed round, address indexed juror);
    event AbsenceReported(bytes32 indexed jobId, uint8 indexed round, address indexed juror, uint256 ticket);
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

    /// @notice Opens a case on a challenged paid digest, or on disagreeing reveals when `paid` is zero. `partyBond`
    /// is the juror bond of the job's parties, who never sit; it is left out of the ticket count.
    function open(bytes32 jobId, uint256 fee, uint64 votingSeconds, bytes32 paid, uint256 partyBond) external {
        if (msg.sender != marketplace) revert Unauthorized();
        Case storage c = cases[jobId];
        if (c.phase != Phase.None) revert NotReady();
        c.fee = fee;
        c.paid = paid;
        c.partyBond = partyBond;
        c.votingSeconds = votingSeconds < MAXIMUM_VOTING_SECONDS ? votingSeconds : MAXIMUM_VOTING_SECONDS;
        startRound(jobId, c, partyBond);
    }

    function startRound(bytes32 jobId, Case storage c, uint256 excluded) private {
        Round storage r = rounds[jobId][c.round];
        uint256 total = stake.totalBonded();
        r.tickets = total > excluded ? (total - excluded) / seatLock(c) : 0;
        r.openBlock = uint64(block.number);
        r.drawsLeft = MAXIMUM_DRAWS;
        r.drawBlock = uint64(block.number) + DRAW_DELAY_BLOCKS;
        c.phase = Phase.Seeding;
        emit CaseOpened(jobId, c.round, r.drawBlock);
    }

    /// @notice Anyone records the seed once its block exists and opens the claims. A missed blockhash horizon
    /// schedules another seed block, at most three per round; the jury stays fixed by the pre-open bonds.
    function draw(bytes32 jobId) external {
        Case storage c = cases[jobId];
        Round storage r = rounds[jobId][c.round];
        if (c.phase != Phase.Seeding || block.number <= r.drawBlock) revert NotReady();
        if (block.number - r.drawBlock <= BLOCKHASH_HORIZON && r.tickets != 0) {
            r.seed = blockhash(r.drawBlock);
            uint256 wanted = TICKETS_PER_SEAT * size(c);
            r.threshold = r.tickets <= wanted ? type(uint256).max : type(uint256).max / r.tickets * wanted;
            r.claimEnd = uint64(block.timestamp) + CLAIM_SECONDS;
            c.phase = Phase.Claiming;
            emit SeedDrawn(jobId, c.round, r.seed, r.threshold, r.claimEnd);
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

    /// @notice A juror claims a winning ticket during the claim window and locks one seat for it. The lowest keys
    /// sit; a lower claim unseats the highest one and releases its lock.
    function claimSeat(bytes32 jobId, uint256 ticket) external {
        Case storage c = cases[jobId];
        Round storage r = rounds[jobId][c.round];
        if (c.phase != Phase.Claiming || block.timestamp >= r.claimEnd) revert NotReady();
        bytes32 key = takeTicket(jobId, c, c.round, msg.sender, ticket);
        Seat[] storage seated = seats[jobId][c.round];
        uint256 lock = seatLock(c);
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

    /// @dev A ticket wins when its owner may sit, held it before the round opened and its key is under the threshold.
    function takeTicket(bytes32 jobId, Case storage c, uint8 round, address juror, uint256 ticket)
        private
        returns (bytes32 key)
    {
        Round storage r = rounds[jobId][round];
        if (juror == c.appellant && round == 1 || JobPartiesx(marketplace).isParty(jobId, juror)) {
            revert Unauthorized();
        }
        if (ticket >= stake.bondBefore(juror, r.openBlock) / seatLock(c)) revert InvalidTicket();
        key = ticketKey(jobId, round, juror, ticket);
        bytes32 id = keccak256(abi.encode(jobId, round, juror, ticket));
        if (uint256(key) >= r.threshold || settledTickets[id]) revert InvalidTicket();
        settledTickets[id] = true;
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

    /// @notice Anyone reports a winning ticket its owner left unclaimed although it would have sat: a key under the
    /// highest seated key, or under the threshold when the round stayed unseated. The owner pays the absence fee.
    function reportAbsence(bytes32 jobId, uint8 round, address juror, uint256 ticket) external {
        Case storage c = cases[jobId];
        Round storage r = rounds[jobId][round];
        if (
            round > c.round || c.isSettled || r.claimEnd == 0 || block.timestamp < r.claimEnd
                || c.phase == Phase.Claiming && round == c.round
        ) {
            revert NotReady();
        }
        bytes32 key = takeTicket(jobId, c, round, juror, ticket);
        Seat[] storage seated = seats[jobId][round];
        if (!r.isUnseated && seated.length != 0 && key >= seated[seated.length - 1].key) revert InvalidTicket();
        stake.slashAbsent(juror, ABSENCE_MULTIPLE * c.fee, jobId);
        emit AbsenceReported(jobId, round, juror, ticket);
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

    /// @notice Anyone rules a round after its reveal window: a strict majority of seats on one digest, otherwise
    /// neutral. A majority that could fetch no inputs upholds a challenged paid digest and is neutral otherwise.
    function rule(bytes32 jobId) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Voting || block.timestamp < rounds[jobId][c.round].revealEnd) revert NotReady();
        (bool hasMajority, bytes32 digest) = majority(jobId, c.round);
        if (digest == NO_INPUTS) (hasMajority, digest) = (c.paid != bytes32(0), c.paid);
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
        Seat[] storage seated = seats[jobId][round];
        for (uint256 i; i < seated.length; ++i) {
            bytes32 digest = votes[jobId][round][seated[i].juror].digest;
            if (digest == bytes32(0)) continue;
            uint256 count;
            for (uint256 j; j < seated.length; ++j) {
                if (votes[jobId][round][seated[j].juror].digest == digest) ++count;
            }
            if (2 * count > seated.length) return (true, digest);
        }
        return (false, bytes32(0));
    }

    /// @notice Anyone except a first-round juror may appeal a first-round ruling, bonding the appeal jury's fees.
    /// The bond comes back only when the appeal jury rules for a digest the first round did not, or cannot be
    /// seated; an appeal that ends neutral pays its jurors from the bond.
    function appeal(bytes32 jobId) external payable {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Ruled || block.timestamp >= c.appealEnd) revert NotReady();
        if (msg.value != APPEAL_SIZE * c.fee || isSeated(jobId, 0, msg.sender)) revert Unauthorized();
        c.appellant = msg.sender;
        c.round = 1;
        c.appealEnd = uint64(block.timestamp);
        stake.fundPot{value: msg.value}(jobId);
        emit Appealed(jobId, msg.sender);
        startRound(jobId, c, c.partyBond + stake.jurorBond(msg.sender));
    }

    /// @notice Anyone closes a first-round ruling nobody appealed.
    function close(bytes32 jobId) external {
        Case storage c = cases[jobId];
        if (c.phase != Phase.Ruled || block.timestamp < c.appealEnd) revert NotReady();
        finish(c, c.firstHasMajority, c.firstVerdict);
    }

    /// @dev An unseated first round leaves a challenged paid digest in force (the bond goes back) and makes an
    /// escalation neutral; an unseated appeal leaves the first ruling in force and returns the appeal bond.
    function unseat(bytes32 jobId, Case storage c, Round storage r) private {
        r.isUnseated = true;
        Seat[] storage seated = seats[jobId][c.round];
        uint256 lock = seatLock(c);
        for (uint256 i; i < seated.length; ++i) {
            stake.unlockSeat(seated[i].juror, lock);
        }
        delete seats[jobId][c.round];
        // Winning tickets left unclaimed stay reportable for one more hour before the verdict is final.
        c.appealEnd = uint64(block.timestamp) + REVEAL_SECONDS;
        emit JuryUnseated(jobId, c.round);
        if (c.round == 1) return finish(c, c.firstHasMajority, c.firstVerdict);
        finish(c, c.paid != bytes32(0), c.paid);
    }

    function finish(Case storage c, bool hasMajority, bytes32 digest) private {
        c.phase = Phase.Final;
        c.hasMajority = hasMajority;
        c.verdict = digest;
    }

    /// @notice The final verdict, and whether the first round was never seated (then nobody was judged).
    /// @notice The final verdict once absences can no longer be reported, and whether the first round was never
    /// seated (then nobody was judged).
    function verdict(bytes32 jobId)
        external
        view
        returns (bool isFinal, bool hasMajority, bytes32 digest, bool isUnseated)
    {
        Case storage c = cases[jobId];
        return (
            c.phase == Phase.Final && block.timestamp >= c.appealEnd,
            c.hasMajority,
            c.verdict,
            rounds[jobId][0].isUnseated
        );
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

    /// @notice Pays each seat that revealed the final verdict its fee and settles every other seat's lock: all of
    /// it for upholding a paid digest the final verdict rejects (by voting it or NO_INPUTS), three fees for absence
    /// or another vote. Under a neutral final verdict every seat that revealed is paid. Returns whether the
    /// appellant's bond is owed back and the fees paid.
    function settleJurors(bytes32 jobId) external returns (bool isAppellantRight, uint256 feesPaid) {
        if (msg.sender != marketplace) revert Unauthorized();
        Case storage c = cases[jobId];
        if (c.phase != Phase.Final || c.isSettled) revert NotReady();
        c.isSettled = true;
        uint256 lock = seatLock(c);
        bool isPaidRejected = c.hasMajority && c.paid != bytes32(0) && c.verdict != c.paid;
        for (uint8 round; round <= c.round; ++round) {
            Seat[] storage seated = seats[jobId][round];
            for (uint256 i; i < seated.length; ++i) {
                address juror = seated[i].juror;
                bytes32 digest = votes[jobId][round][juror].digest;
                bool isUpheld = digest == c.paid || digest == NO_INPUTS;
                bool isCoherent = digest != bytes32(0)
                    && (!c.hasMajority || digest == c.verdict || digest == NO_INPUTS && c.verdict == c.paid);
                if (isCoherent) {
                    stake.unlockSeat(juror, lock);
                    feesPaid += stake.payPot(jobId, juror, c.fee);
                } else {
                    stake.slashSeat(juror, lock, isPaidRejected && isUpheld ? lock : ABSENCE_MULTIPLE * c.fee, jobId);
                }
            }
        }
        isAppellantRight = c.appellant != address(0)
            && (rounds[jobId][1].isUnseated || c.hasMajority && (!c.firstHasMajority || c.verdict != c.firstVerdict));
    }

    function appellant(bytes32 jobId) external view returns (address) {
        return cases[jobId].appellant;
    }

    function seatLock(Case storage c) private view returns (uint256) {
        return JUROR_LOCK_MULTIPLE * c.fee;
    }

    function size(Case storage c) private view returns (uint8) {
        return c.round == 0 ? JURY_SIZE : APPEAL_SIZE;
    }
}
