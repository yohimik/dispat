// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatTimeoutChargeV1 as Charge} from "../src/v1/DispatTimeoutChargeV1.sol";
import {DispatTimeoutTermsV1} from "../src/v1/DispatTimeoutTermsV1.sol";

interface TimeoutChargeVm {
    function warp(uint256 time) external;
    function roll(uint256 height) external;
    function expectRevert(bytes4 selector) external;
}

contract TimeoutChargeVaultFixture {
    error VaultFailed();

    bool private rejectAllocation;
    mapping(bytes32 => mapping(address => uint256)) private reserve;
    mapping(bytes32 => uint256) public principal;
    mapping(bytes32 => mapping(address => uint256)) public credit;
    mapping(bytes32 => uint256) public burned;

    function setRejectAllocation(bool reject) external {
        rejectAllocation = reject;
    }

    function hold(bytes32 id, address miner, uint256 amount) external {
        reserve[id][miner] = amount;
    }

    function retire(bytes32 id, Charge.Debit memory debit) external {
        require(reserve[id][debit.miner] == debit.reserve && debit.amount <= debit.reserve, "reserve mismatch");
        delete reserve[id][debit.miner];
        principal[id] += debit.amount;
    }

    function allocate(bytes32 id, Charge.Allocation memory allocation) external {
        require(allocation.miners.length == allocation.credits.length, "credit length");
        uint256 spent = allocation.burn;
        for (uint256 i; i < allocation.miners.length; ++i) {
            credit[id][allocation.miners[i]] += allocation.credits[i];
            spent += allocation.credits[i];
        }
        if (rejectAllocation) revert VaultFailed();
        require(spent == principal[id], "unbalanced allocation");
        principal[id] = 0;
        burned[id] += allocation.burn;
    }
}

/// @dev Fixture calls represent already-authorized market transitions. User-facing admission and ordinary payouts
/// are outside this fixture. The vault models balances in base units, and its failure is an actual external revert.
contract TimeoutChargeMarketFixture is DispatTimeoutTermsV1 {
    error OrdinarySettlementFailed();

    Charge.Ledger private ledger;
    TimeoutChargeVaultFixture public immutable vault = new TimeoutChargeVaultFixture();
    mapping(bytes32 => uint256) public ordinarySettlements;

    constructor(uint16 charge, uint16 share) DispatTimeoutTermsV1(charge, share) {}

    function open(bytes32 id, uint256 fee, uint8 quorum, uint64 expiresAt) external {
        _openTimeoutBook(ledger, id, fee, quorum, expiresAt);
    }

    function activate(bytes32 id, address miner, uint64 deadline, uint256 reserve) external {
        Charge.activate(ledger, id, miner, deadline, reserve);
        vault.hold(id, miner, reserve);
    }

    function commit(bytes32 id, address miner) external {
        uint256 reserve = Charge.commit(ledger, id, miner);
        vault.retire(id, Charge.Debit(miner, reserve, 0));
    }

    function reportFailure(bytes32 id, address miner) external {
        Charge.reportFailure(ledger, id, miner);
    }

    function excuseFailure(bytes32 id, address miner) external {
        vault.retire(id, Charge.excuseFailure(ledger, id, miner));
    }

    function timeout(bytes32 id, address miner) external {
        vault.retire(id, Charge.timeout(ledger, id, miner));
    }

    function freeze(bytes32 id, Charge.CloseRoute route, uint64 admissionCutoff) public {
        Charge.Debit[] memory debits = Charge.freeze(ledger, id, route, admissionCutoff);
        for (uint256 i; i < debits.length; ++i) {
            vault.retire(id, debits[i]);
        }
    }

    function settle(bytes32 id, Charge.Outcome outcome, Charge.FeeFact[] calldata facts, bool failOrdinary) public {
        if (failOrdinary) revert OrdinarySettlementFailed();
        ++ordinarySettlements[id];
        vault.allocate(id, Charge.finalize(ledger, id, outcome, facts));
    }

    function closeAndSettle(bytes32 id, uint64 admissionCutoff, Charge.FeeFact[] calldata facts, bool failOrdinary)
        external
    {
        freeze(id, Charge.CloseRoute.Pairing, admissionCutoff);
        settle(id, Charge.Outcome.Aborted, facts, failOrdinary);
    }

    function snapshot(bytes32 id) external view returns (Charge.Stage, uint256, address[] memory) {
        Charge.Book storage book = ledger.books[id];
        return (book.stage, book.pool, book.commitments);
    }

    function journal(bytes32 id, address miner) external view returns (bool recorded, uint256 debit) {
        Charge.Assignment storage row = ledger.books[id].assignments[miner];
        return (row.phase == Charge.Phase.Charged, row.debit);
    }
}

contract TimeoutChargeV1Test {
    TimeoutChargeVm private constant vm = TimeoutChargeVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    bytes32 private constant JOB = bytes32(uint256(1));
    bytes32 private constant OTHER = bytes32(uint256(2));
    address private constant FIRST = address(1);
    address private constant REPLACEMENT = address(2);
    address private constant LATER = address(3);
    address private constant MISS = address(4);
    address private constant ANOTHER_MISS = address(5);
    uint64 private constant EXPIRY = 1256;
    uint64 private constant PAIRING_CUTOFF = 452;
    uint64 private constant LAST_DEADLINE = 587;
    uint256 private constant ODD_FEE = 100001;
    TimeoutChargeMarketFixture private book;

    function setUp() external {
        vm.warp(100);
        book = new TimeoutChargeMarketFixture(10000, 5000);
    }

    function testTimeoutCloseSweepsCanonicalDueAssignmentsExactlyOnce() external {
        for (uint256 path; path < 2; ++path) {
            vm.warp(100);
            bytes32 id = bytes32(path + 1);
            address early = path == 0 ? MISS : ANOTHER_MISS;
            address late = path == 0 ? ANOTHER_MISS : MISS;
            book.open(id, ODD_FEE, 3, EXPIRY);
            book.activate(id, late, LAST_DEADLINE, 2 * ODD_FEE);
            book.activate(id, early, 406, 2 * ODD_FEE);
            book.activate(id, FIRST, 300, 10);
            vm.warp(255);
            book.commit(id, FIRST);
            vm.warp(406);
            if (path == 1) book.timeout(id, early);
            vm.warp(LAST_DEADLINE);
            book.closeAndSettle(id, PAIRING_CUTOFF, factsOne(id, FIRST, 2 * ODD_FEE, 0), false);
            assertDebit(id, early, true, ODD_FEE);
            assertDebit(id, late, true, ODD_FEE);
            assertAllocation(book, id, FIRST, ODD_FEE, ODD_FEE);
            vm.expectRevert(Charge.WrongStage.selector);
            book.timeout(id, early);
        }
    }

    function testTimeoutSnapshotUsesUniqueEligibleCommitmentIdentities() external {
        lateReplacement(book, JOB, ODD_FEE, 2 * ODD_FEE);
        book.open(OTHER, ODD_FEE, 2, EXPIRY);
        vm.expectRevert(Charge.InvalidAssignment.selector);
        book.commit(JOB, FIRST);
        vm.warp(PAIRING_CUTOFF);
        vm.expectRevert(Charge.InvalidClose.selector);
        book.freeze(JOB, Charge.CloseRoute.Pairing, PAIRING_CUTOFF);
        vm.warp(586);
        book.commit(JOB, REPLACEMENT);
        book.activate(OTHER, LATER, 700, 10);
        book.commit(OTHER, LATER);
        vm.expectRevert(Charge.InvalidClose.selector);
        book.freeze(JOB, Charge.CloseRoute.Pairing, PAIRING_CUTOFF);
        vm.warp(LAST_DEADLINE);
        book.freeze(JOB, Charge.CloseRoute.Pairing, PAIRING_CUTOFF);
        vm.roll(block.number + 1);
        vm.expectRevert(Charge.WrongStage.selector);
        book.activate(JOB, LATER, 700, 10);
        vm.expectRevert(Charge.WrongStage.selector);
        book.commit(JOB, LATER);
        assertSnapshot(Charge.Stage.Frozen, 2 * ODD_FEE, 2);
        Charge.FeeFact[] memory finalFacts = factsTwo(JOB, 0, 2 * ODD_FEE - 1);
        book.settle(JOB, Charge.Outcome.Aborted, finalFacts, false);
        uint256 each = ODD_FEE / 2;
        assertAllocation(book, JOB, FIRST, each, 2 * ODD_FEE - each - 1);
        require(book.vault().credit(JOB, REPLACEMENT) == 1, "replacement missing from frozen divisor");
    }

    function testTimeoutFinalAllocationIsAtomicWithOrdinarySettlement() external {
        quorum();
        assertSnapshot(Charge.Stage.Frozen, ODD_FEE, 2);
        require(book.vault().burned(JOB) == 0 && book.vault().credit(JOB, FIRST) == 0, "quorum spent pool");
        Charge.FeeFact[] memory finalFacts = factsTwo(JOB, 2 * ODD_FEE - 3, 2 * ODD_FEE + 1);
        vm.expectRevert(Charge.InvalidFeeFacts.selector);
        book.settle(JOB, Charge.Outcome.Pending, finalFacts, false);
        vm.expectRevert(Charge.InvalidFeeFacts.selector);
        book.settle(JOB, Charge.Outcome.Paid, finalFacts, false);
        vm.warp(EXPIRY + 1);
        vm.expectRevert(TimeoutChargeMarketFixture.OrdinarySettlementFailed.selector);
        book.settle(JOB, Charge.Outcome.Resolved, finalFacts, true);
        book.vault().setRejectAllocation(true);
        vm.expectRevert(TimeoutChargeVaultFixture.VaultFailed.selector);
        book.settle(JOB, Charge.Outcome.Resolved, finalFacts, false);
        assertSnapshot(Charge.Stage.Frozen, ODD_FEE, 2);
        require(book.ordinarySettlements(JOB) == 0 && book.vault().credit(JOB, FIRST) == 0, "partial settlement");
        require(book.vault().principal(JOB) == ODD_FEE && book.vault().burned(JOB) == 0, "partial vault transfer");
        book.vault().setRejectAllocation(false);
        book.settle(JOB, Charge.Outcome.Resolved, finalFacts, false);
        assertAllocation(book, JOB, FIRST, 3, ODD_FEE - 3);
        require(book.vault().credit(JOB, REPLACEMENT) == 0 && book.ordinarySettlements(JOB) == 1);
        vm.expectRevert(Charge.WrongStage.selector);
        book.settle(JOB, Charge.Outcome.Resolved, finalFacts, false);
        require(book.ordinarySettlements(JOB) == 1 && book.vault().burned(JOB) == ODD_FEE - 3);
    }

    function testTimeoutFinalFeeInputsMustBeExactAndAttemptQualified() external {
        quorum();
        Charge.FeeFact[] memory finalFacts = factsTwo(JOB, 0, 0);
        finalFacts[0].miner = FIRST;
        expectBadFacts(finalFacts);
        finalFacts[0].miner = LATER;
        expectBadFacts(finalFacts);
        finalFacts[0].miner = REPLACEMENT;
        finalFacts[0].attempt = OTHER;
        expectBadFacts(finalFacts);
        expectBadFacts(factsOne(JOB, FIRST, 2 * ODD_FEE, 0));
        assertSnapshot(Charge.Stage.Frozen, ODD_FEE, 2);
        require(book.ordinarySettlements(JOB) == 0 && book.vault().principal(JOB) == ODD_FEE);
        book.settle(JOB, Charge.Outcome.Paid, factsTwo(JOB, 2 * ODD_FEE, 2 * ODD_FEE), false);
        assertAllocation(book, JOB, FIRST, 0, ODD_FEE);
        require(book.vault().credit(JOB, REPLACEMENT) == 0);
    }

    function testTimeoutPartialCloseRollbackRestoresSweepAndFeeTransition() external {
        book.open(JOB, ODD_FEE, 2, EXPIRY);
        book.activate(JOB, MISS, 406, 2 * ODD_FEE);
        book.activate(JOB, FIRST, 300, 10);
        vm.warp(255);
        book.commit(JOB, FIRST);
        vm.warp(LAST_DEADLINE);
        Charge.FeeFact[] memory finalFacts = factsOne(JOB, FIRST, 0, 0);
        book.vault().setRejectAllocation(true);
        vm.expectRevert(TimeoutChargeVaultFixture.VaultFailed.selector);
        book.closeAndSettle(JOB, PAIRING_CUTOFF, finalFacts, false);
        assertSnapshot(Charge.Stage.Collecting, 0, 1);
        assertDebit(JOB, MISS, false, 0);
        require(book.ordinarySettlements(JOB) == 0 && book.vault().principal(JOB) == 0);
        book.vault().setRejectAllocation(false);
        book.closeAndSettle(JOB, PAIRING_CUTOFF, finalFacts, false);
        assertDebit(JOB, MISS, true, ODD_FEE);
        assertAllocation(book, JOB, FIRST, 0, ODD_FEE);
    }

    function testTimeoutChargeIgnoresUnactivatedAndReportedFailureAndRecordsZero() external {
        book.open(JOB, ODD_FEE, 3, EXPIRY);
        book.activate(JOB, FIRST, 406, 2 * ODD_FEE);
        book.activate(JOB, REPLACEMENT, 406, 2 * ODD_FEE);
        book.activate(JOB, MISS, 406, 0);
        book.reportFailure(JOB, FIRST);
        book.reportFailure(JOB, REPLACEMENT);
        book.excuseFailure(JOB, FIRST);
        book.open(OTHER, ODD_FEE, 2, EXPIRY);
        book.activate(OTHER, LATER, 406, 2 * ODD_FEE);
        vm.expectRevert(Charge.InvalidAssignment.selector);
        book.timeout(JOB, MISS);
        vm.warp(406);
        vm.expectRevert(Charge.InvalidAssignment.selector);
        book.timeout(JOB, LATER);
        book.timeout(JOB, MISS);
        assertDebit(JOB, MISS, true, 0);
        vm.expectRevert(Charge.InvalidAssignment.selector);
        book.activate(JOB, MISS, 900, 2 * ODD_FEE);
        vm.expectRevert(Charge.InvalidAssignment.selector);
        book.timeout(JOB, MISS);
        vm.warp(EXPIRY);
        book.freeze(JOB, Charge.CloseRoute.Expiry, 0);
        assertDebit(JOB, FIRST, false, 0);
        assertDebit(JOB, REPLACEMENT, false, 0);
        assertDebit(JOB, LATER, false, 0);
        book.settle(JOB, Charge.Outcome.Aborted, new Charge.FeeFact[](0), false);
        assertAllocation(book, JOB, LATER, 0, 0);
    }

    function testTimeoutDeploymentUsesBothImmutableTermsAtSixAndEighteenDecimals() external {
        TimeoutChargeMarketFixture deployment = new TimeoutChargeMarketFixture(5000, 2500);
        require(deployment.timeoutChargeBps() == 5000 && deployment.timeoutCommitterShareBps() == 2500);
        for (uint256 scale = 1; scale <= 1e12; scale *= 1e12) {
            vm.warp(100);
            bytes32 id = bytes32(scale);
            uint256 fee = 100000 * scale + 1;
            lateReplacement(deployment, id, fee, 0);
            vm.warp(586);
            deployment.commit(id, REPLACEMENT);
            vm.warp(LAST_DEADLINE);
            Charge.FeeFact[] memory finalFacts = new Charge.FeeFact[](2);
            finalFacts[0] = Charge.FeeFact(id, REPLACEMENT, 5 * fee, 5 * fee - 1);
            finalFacts[1] = Charge.FeeFact(id, FIRST, 5 * fee, 0);
            deployment.closeAndSettle(id, PAIRING_CUTOFF, finalFacts, false);
            require(deployment.vault().credit(id, REPLACEMENT) == 1);
            assertAllocation(deployment, id, FIRST, 6250 * scale, 43750 * scale - 1);
        }
    }

    function testTimeoutTermBoundsAreInclusiveAndRejectAdjacentValues() external {
        TimeoutChargeMarketFixture highest = new TimeoutChargeMarketFixture(20000, 7500);
        require(highest.timeoutChargeBps() == 20000 && highest.timeoutCommitterShareBps() == 7500);
        vm.expectRevert(Charge.InvalidTerms.selector);
        new TimeoutChargeMarketFixture(4999, 5000);
        vm.expectRevert(Charge.InvalidTerms.selector);
        new TimeoutChargeMarketFixture(20001, 5000);
        vm.expectRevert(Charge.InvalidTerms.selector);
        new TimeoutChargeMarketFixture(10000, 2499);
        vm.expectRevert(Charge.InvalidTerms.selector);
        new TimeoutChargeMarketFixture(10000, 7501);
    }

    function testTimeoutDebitFloorsBeforePoolingAndCapsBeforeOverflow() external {
        TimeoutChargeMarketFixture low = new TimeoutChargeMarketFixture(5000, 2500);
        low.open(JOB, ODD_FEE, 2, EXPIRY);
        low.activate(JOB, MISS, 406, ODD_FEE);
        low.activate(JOB, ANOTHER_MISS, 406, ODD_FEE);
        TimeoutChargeMarketFixture high = new TimeoutChargeMarketFixture(20000, 7500);
        high.open(JOB, type(uint256).max, 2, EXPIRY);
        high.activate(JOB, MISS, 406, 3);
        vm.warp(406);
        low.timeout(JOB, MISS);
        low.timeout(JOB, ANOTHER_MISS);
        high.timeout(JOB, MISS);
        require(low.vault().principal(JOB) == ODD_FEE - 1 && high.vault().principal(JOB) == 3);
        high.freeze(JOB, Charge.CloseRoute.Cancellation, 0);
        high.settle(JOB, Charge.Outcome.Aborted, new Charge.FeeFact[](0), false);
        assertAllocation(high, JOB, FIRST, 0, 3);
    }

    function testTimeoutQuorumFreezesCommitmentsInCanonicalOrderAcrossBlocks() external {
        uint64 deadline = 406;
        book.open(JOB, ODD_FEE, 3, EXPIRY);
        book.activate(JOB, FIRST, deadline, ODD_FEE);
        book.activate(JOB, REPLACEMENT, deadline, ODD_FEE);
        book.activate(JOB, LATER, deadline, ODD_FEE);
        vm.warp(200);
        book.commit(JOB, LATER);
        vm.roll(block.number + 1);
        book.commit(JOB, FIRST);
        (Charge.Stage beforeSeal,, address[] memory prefix) = book.snapshot(JOB);
        require(beforeSeal == Charge.Stage.Collecting && prefix.length == 2, "wrong pre-quorum snapshot");
        require(prefix[0] == LATER && prefix[1] == FIRST, "pre-quorum order changed");

        vm.roll(block.number + 1);
        book.commit(JOB, REPLACEMENT);
        (Charge.Stage afterSeal,, address[] memory ranked) = book.snapshot(JOB);
        require(afterSeal == Charge.Stage.Frozen && ranked.length == 3, "quorum did not freeze");
        require(ranked[0] == LATER && ranked[1] == FIRST && ranked[2] == REPLACEMENT, "quorum order changed");
    }

    function testTimeoutPairingCloseRequiresCutoffWithNoHeldExecutors() external {
        book.open(JOB, ODD_FEE, 2, EXPIRY);
        book.activate(JOB, FIRST, 300, ODD_FEE);
        vm.warp(255);
        book.commit(JOB, FIRST);

        vm.warp(PAIRING_CUTOFF - 1);
        vm.expectRevert(Charge.InvalidClose.selector);
        book.freeze(JOB, Charge.CloseRoute.Pairing, PAIRING_CUTOFF);
        assertSnapshot(Charge.Stage.Collecting, 0, 1);

        vm.warp(PAIRING_CUTOFF);
        book.freeze(JOB, Charge.CloseRoute.Pairing, PAIRING_CUTOFF);
        assertSnapshot(Charge.Stage.Frozen, 0, 1);
    }

    function testTimeoutCommitAndFailureStopAtExecutingDeadline() external {
        uint64 deadline = 406;
        book.open(JOB, ODD_FEE, 3, EXPIRY);
        book.activate(JOB, FIRST, deadline, ODD_FEE);
        book.activate(JOB, REPLACEMENT, deadline, ODD_FEE);
        book.activate(JOB, MISS, deadline, ODD_FEE);
        vm.warp(deadline - 1);
        book.commit(JOB, FIRST);

        vm.warp(deadline);
        vm.expectRevert(Charge.InvalidAssignment.selector);
        book.commit(JOB, REPLACEMENT);
        vm.expectRevert(Charge.InvalidAssignment.selector);
        book.reportFailure(JOB, MISS);
        book.timeout(JOB, REPLACEMENT);
        book.timeout(JOB, MISS);
        assertDebit(JOB, REPLACEMENT, true, ODD_FEE);
        assertDebit(JOB, MISS, true, ODD_FEE);
    }

    function testTimeoutDebitCapsFractionalRemainderAtReserve() external {
        TimeoutChargeMarketFixture deployment = new TimeoutChargeMarketFixture(15000, 5000);
        uint256 capped = 150000;
        uint256 rounded = 150001;
        deployment.open(JOB, ODD_FEE, 2, EXPIRY);
        deployment.activate(JOB, MISS, 406, capped);
        deployment.activate(JOB, ANOTHER_MISS, 406, rounded + 1);
        vm.warp(406);
        deployment.timeout(JOB, MISS);
        deployment.timeout(JOB, ANOTHER_MISS);
        (bool recorded, uint256 debit) = deployment.journal(JOB, MISS);
        require(recorded && debit == capped, "fractional remainder exceeded reserve");
        (recorded, debit) = deployment.journal(JOB, ANOTHER_MISS);
        require(recorded && debit == rounded, "uncapped fractional remainder lost");
        require(deployment.vault().principal(JOB) == capped + rounded, "wrong pooled debits");
    }

    function lateReplacement(TimeoutChargeMarketFixture target, bytes32 id, uint256 fee, uint256 lastReserve) private {
        target.open(id, fee, 3, EXPIRY);
        target.activate(id, MISS, 406, 2 * fee);
        target.activate(id, FIRST, 300, fee);
        target.activate(id, ANOTHER_MISS, LAST_DEADLINE, lastReserve);
        vm.warp(255);
        target.commit(id, FIRST);
        vm.warp(406);
        target.timeout(id, MISS);
        vm.warp(451);
        target.activate(id, REPLACEMENT, LAST_DEADLINE, fee);
    }

    function quorum() private {
        book.open(JOB, ODD_FEE, 2, EXPIRY);
        book.activate(JOB, MISS, 136, 2 * ODD_FEE);
        book.activate(JOB, FIRST, 300, 10);
        vm.warp(136);
        book.timeout(JOB, MISS);
        vm.warp(200);
        book.commit(JOB, FIRST);
        book.activate(JOB, REPLACEMENT, 300, 10);
        vm.warp(230);
        book.commit(JOB, REPLACEMENT);
    }

    function factsOne(bytes32 id, address miner, uint256 due, uint256 received)
        private
        pure
        returns (Charge.FeeFact[] memory facts)
    {
        facts = new Charge.FeeFact[](1);
        facts[0] = Charge.FeeFact(id, miner, due, received);
    }

    function factsTwo(bytes32 id, uint256 receivedFirst, uint256 receivedReplacement)
        private
        pure
        returns (Charge.FeeFact[] memory facts)
    {
        facts = new Charge.FeeFact[](2);
        facts[0] = Charge.FeeFact(id, REPLACEMENT, 2 * ODD_FEE, receivedReplacement);
        facts[1] = Charge.FeeFact(id, FIRST, 2 * ODD_FEE, receivedFirst);
    }

    function expectBadFacts(Charge.FeeFact[] memory facts) private {
        vm.expectRevert(Charge.InvalidFeeFacts.selector);
        book.settle(JOB, Charge.Outcome.Resolved, facts, false);
    }

    function assertSnapshot(Charge.Stage stage, uint256 pool, uint256 count) private view {
        (Charge.Stage actual, uint256 held, address[] memory ranked) = book.snapshot(JOB);
        require(actual == stage && held == pool && ranked.length == count, "snapshot value");
        if (count > 0) require(ranked[0] == FIRST, "first commitment");
        if (count > 1) require(ranked[1] == REPLACEMENT, "second commitment");
    }

    function assertDebit(bytes32 id, address miner, bool recorded, uint256 amount) private view {
        (bool actual, uint256 charged) = book.journal(id, miner);
        require(actual == recorded && charged == amount, "debit journal");
    }

    function assertAllocation(
        TimeoutChargeMarketFixture target,
        bytes32 id,
        address miner,
        uint256 credit,
        uint256 burn
    ) private view {
        (Charge.Stage stage, uint256 held,) = target.snapshot(id);
        require(stage == Charge.Stage.Final && held == 0 && target.vault().principal(id) == 0, "pool still held");
        require(target.vault().credit(id, miner) == credit && target.vault().burned(id) == burn, "wrong allocation");
    }
}
