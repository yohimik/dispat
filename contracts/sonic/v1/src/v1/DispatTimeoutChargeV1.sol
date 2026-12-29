// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatCommission as Commission} from "../DispatCommission.sol";

/// @notice Attempt-local accounting for a bonded execution timeout, linked into the canonical marketplace.
/// @dev The market authenticates activation, commitment, close and terminal settlement. It applies the returned
/// reserve retirements and final allocation to its vault in the same transaction. This library moves no funds.
library DispatTimeoutChargeV1 {
    uint16 private constant MINIMUM_CHARGE_BPS = 5000;
    uint16 private constant MAXIMUM_CHARGE_BPS = 20000;
    uint16 private constant MINIMUM_COMMITTER_SHARE_BPS = 2500;
    uint16 private constant MAXIMUM_COMMITTER_SHARE_BPS = 7500;
    uint8 private constant MINIMUM_BONDED_QUORUM = 2;
    uint8 private constant MAXIMUM_BONDED_QUORUM = 3;

    enum Stage {
        Missing,
        Collecting,
        Frozen,
        Final
    }

    enum Phase {
        Missing,
        Executing,
        Failed,
        Released,
        Committed,
        Charged
    }

    enum CloseRoute {
        Pairing,
        Expiry,
        Cancellation
    }

    enum Outcome {
        Pending,
        Paid,
        Aborted,
        Resolved
    }

    struct Assignment {
        Phase phase;
        uint64 deadline;
        uint256 reserve;
        uint256 debit;
    }

    struct Book {
        mapping(address => Assignment) assignments;
        address[] active;
        address[] commitments;
        Stage stage;
        uint8 quorum;
        uint64 expiresAt;
        uint64 firstCommitAt;
        uint16 chargeBps;
        uint16 shareBps;
        uint256 fee;
        uint256 pool;
    }

    struct Ledger {
        mapping(bytes32 => Book) books;
    }

    struct Debit {
        address miner;
        uint256 reserve;
        uint256 amount;
    }

    /// @dev Ordinary settlement facts bound to a frozen identity. Received includes irrevocable ordinary credits.
    struct FeeFact {
        bytes32 attempt;
        address miner;
        uint256 due;
        uint256 received;
    }

    struct Allocation {
        address[] miners;
        uint256[] credits;
        uint256 burn;
    }

    error InvalidTerms();
    error InvalidAttempt();
    error WrongStage();
    error InvalidAssignment();
    error InvalidClose();
    error InvalidFeeFacts();

    event DebitRecorded(bytes32 indexed attempt, address indexed miner, uint256 amount);
    event PoolFrozen(bytes32 indexed attempt, uint256 principal);
    event PoolFinalized(bytes32 indexed attempt, uint256 principal, uint256 burn);

    function validateTerms(uint16 charge, uint16 share) internal pure {
        if (
            charge < MINIMUM_CHARGE_BPS || charge > MAXIMUM_CHARGE_BPS || share < MINIMUM_COMMITTER_SHARE_BPS
                || share > MAXIMUM_COMMITTER_SHARE_BPS
        ) revert InvalidTerms();
    }

    function open(
        Ledger storage ledger,
        bytes32 attempt,
        uint256 fee,
        uint8 quorum,
        uint64 expiresAt,
        uint16 charge,
        uint16 share
    ) external {
        if (
            attempt == bytes32(0) || fee == 0 || quorum < MINIMUM_BONDED_QUORUM || quorum > MAXIMUM_BONDED_QUORUM
                || expiresAt <= block.timestamp
        ) revert InvalidAttempt();
        Book storage book = ledger.books[attempt];
        if (book.stage != Stage.Missing) revert WrongStage();
        validateTerms(charge, share);
        book.stage = Stage.Collecting;
        book.quorum = quorum;
        book.expiresAt = expiresAt;
        book.chargeBps = charge;
        book.shareBps = share;
        book.fee = fee;
    }

    /// @dev Call only for canonically activated, ready executors. A provisional claim has no row here.
    function activate(Ledger storage ledger, bytes32 attempt, address miner, uint64 deadline, uint256 reserve)
        external
    {
        Book storage book = collecting(ledger, attempt);
        Assignment storage row = book.assignments[miner];
        if (
            miner == address(0) || row.phase != Phase.Missing || deadline <= block.timestamp
                || deadline > book.expiresAt || book.active.length + book.commitments.length >= book.quorum
        ) revert InvalidAssignment();
        row.phase = Phase.Executing;
        row.deadline = deadline;
        row.reserve = reserve;
        book.active.push(miner);
    }

    /// @dev Append in the transaction accepting the actual commitment. Only this call can reach and seal quorum.
    function commit(Ledger storage ledger, bytes32 attempt, address miner) external returns (uint256 reserve) {
        Book storage book = collecting(ledger, attempt);
        Assignment storage row = executing(book, miner);
        row.phase = Phase.Committed;
        reserve = retire(book, miner, row);
        if (book.commitments.length == 0) book.firstCommitAt = uint64(block.timestamp);
        book.commitments.push(miner);
        // Each active or committed miner holds one of quorum slots. The last commitment leaves no active rows.
        if (book.commitments.length == book.quorum) markFrozen(book, attempt);
    }

    function reportFailure(Ledger storage ledger, bytes32 attempt, address miner) external {
        executing(collecting(ledger, attempt), miner).phase = Phase.Failed;
    }

    /// @dev Excusal is already authorized by the market. Even unexcused reported failures produce no debit.
    function excuseFailure(Ledger storage ledger, bytes32 attempt, address miner) external returns (Debit memory) {
        Book storage book = collecting(ledger, attempt);
        Assignment storage row = book.assignments[miner];
        if (row.phase != Phase.Failed) revert InvalidAssignment();
        row.phase = Phase.Released;
        return Debit(miner, retire(book, miner, row), 0);
    }

    function timeout(Ledger storage ledger, bytes32 attempt, address miner) external returns (Debit memory) {
        return collectDue(collecting(ledger, attempt), attempt, miner);
    }

    /// @dev The market supplies the canonical pairing cutoff. Derive every debit and recipient from the book.
    function freeze(Ledger storage ledger, bytes32 attempt, CloseRoute route, uint64 admissionCutoff)
        external
        returns (Debit[] memory debits)
    {
        Book storage book = collecting(ledger, attempt);
        if (!canClose(book, route, admissionCutoff)) revert InvalidClose();
        uint256 count = book.active.length;
        debits = new Debit[](count);
        for (uint256 i; i < count; ++i) {
            address miner = book.active[book.active.length - 1];
            // Pairing admission ending cannot cut short an already-held execution window.
            if (block.timestamp < book.assignments[miner].deadline) revert InvalidClose();
            debits[i] = collectDue(book, attempt, miner);
        }
        markFrozen(book, attempt);
    }

    /// @dev Only call in ordinary terminal settlement with same-attempt definitive dues and receipts. Validation
    /// covers their identity and completeness. The trusted marketplace must establish the amounts and outcome.
    function finalize(Ledger storage ledger, bytes32 attempt, Outcome outcome, FeeFact[] calldata facts)
        external
        returns (Allocation memory allocation)
    {
        Book storage book = ledger.books[attempt];
        if (book.stage != Stage.Frozen) revert WrongStage();
        uint256 count = book.commitments.length;
        if (outcome == Outcome.Pending || (outcome == Outcome.Paid && count != book.quorum) || facts.length != count) {
            revert InvalidFeeFacts();
        }
        uint256 pool = book.pool;
        allocation.miners = book.commitments;
        allocation.credits = new uint256[](count);
        allocation.burn = pool;
        if (count != 0) creditFees(allocation, attempt, outcome, facts, book.shareBps, pool);
        book.pool = 0;
        book.stage = Stage.Final;
        emit PoolFinalized(attempt, pool, allocation.burn);
    }

    function collecting(Ledger storage ledger, bytes32 attempt) private view returns (Book storage book) {
        book = ledger.books[attempt];
        if (book.stage != Stage.Collecting) revert WrongStage();
    }

    function executing(Book storage book, address miner) private view returns (Assignment storage row) {
        row = book.assignments[miner];
        if (row.phase != Phase.Executing || block.timestamp >= row.deadline) revert InvalidAssignment();
    }

    function retire(Book storage book, address miner, Assignment storage row) private returns (uint256 reserve) {
        reserve = row.reserve;
        delete row.reserve;
        uint256 length = book.active.length;
        for (uint256 i; i < length; ++i) {
            if (book.active[i] != miner) continue;
            book.active[i] = book.active[length - 1];
            book.active.pop();
            return reserve;
        }
        revert InvalidAssignment();
    }

    function collectDue(Book storage book, bytes32 attempt, address miner) private returns (Debit memory debit) {
        Assignment storage row = book.assignments[miner];
        Phase phase = row.phase;
        if ((phase != Phase.Executing && phase != Phase.Failed) || block.timestamp < row.deadline) {
            revert InvalidAssignment();
        }
        debit.miner = miner;
        debit.reserve = retire(book, miner, row);
        if (phase == Phase.Failed) {
            row.phase = Phase.Released;
            return debit;
        }
        debit.amount = roundedDebit(book.fee, book.chargeBps, debit.reserve);
        row.phase = Phase.Charged;
        row.debit = debit.amount;
        book.pool += debit.amount;
        emit DebitRecorded(attempt, miner, debit.amount);
    }

    function roundedDebit(uint256 fee, uint256 charge, uint256 reserve) private pure returns (uint256) {
        // The uncapped charge could exceed uint256 at up to two fees. Cap the whole term before multiplying.
        uint256 whole = fee / Commission.FULL_BPS;
        if (whole > reserve / charge) return reserve;
        uint256 base = whole * charge;
        uint256 fractional = (fee % Commission.FULL_BPS) * charge / Commission.FULL_BPS;
        return base + minimum(fractional, reserve - base);
    }

    function canClose(Book storage book, CloseRoute route, uint64 admissionCutoff) private view returns (bool) {
        if (route == CloseRoute.Expiry) return block.timestamp >= book.expiresAt;
        if (block.timestamp >= book.expiresAt) return false;
        if (route == CloseRoute.Cancellation) return book.active.length == 0 && book.commitments.length == 0;
        return
            book.commitments.length != 0 && admissionCutoff > book.firstCommitAt && block.timestamp >= admissionCutoff;
    }

    function markFrozen(Book storage book, bytes32 attempt) private {
        book.stage = Stage.Frozen;
        emit PoolFrozen(attempt, book.pool);
    }

    function creditFees(
        Allocation memory allocation,
        bytes32 attempt,
        Outcome outcome,
        FeeFact[] calldata facts,
        uint256 share,
        uint256 pool
    ) private pure {
        uint256 count = allocation.miners.length;
        uint256 each = Commission.mulDiv(pool, share, Commission.FULL_BPS * count);
        bool[MAXIMUM_BONDED_QUORUM] memory seen;
        for (uint256 i; i < count; ++i) {
            FeeFact calldata fact = facts[i];
            if (fact.attempt != attempt) revert InvalidFeeFacts();
            uint256 index = recipientIndex(allocation.miners, fact.miner);
            if (seen[index]) revert InvalidFeeFacts();
            seen[index] = true;
            if (fact.received >= fact.due) continue;
            if (outcome == Outcome.Paid) revert InvalidFeeFacts();
            uint256 credit = minimum(each, fact.due - fact.received);
            allocation.credits[index] = credit;
            allocation.burn -= credit;
        }
    }

    function recipientIndex(address[] memory miners, address miner) private pure returns (uint256) {
        for (uint256 i; i < miners.length; ++i) {
            if (miners[i] == miner) return i;
        }
        revert InvalidFeeFacts();
    }

    function minimum(uint256 a, uint256 b) private pure returns (uint256) {
        return a < b ? a : b;
    }
}
