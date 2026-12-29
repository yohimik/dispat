// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatMarketplace} from "../DispatMarketplace.sol";
import {DispatVerification} from "../DispatVerification.sol";
import {DispatEscrow} from "../DispatEscrow.sol";
import {DispatStake} from "../DispatStake.sol";
import {DispatReputation} from "../DispatReputation.sol";
import {DispatJury} from "../DispatJury.sol";
import {DispatBondedSettlement as Settlement} from "../DispatBondedSettlement.sol";
import {MarketTypes} from "../MarketTypes.sol";
import {DispatTimeoutChargeV1 as Charge} from "./DispatTimeoutChargeV1.sol";

/// @dev Linked native assignment accounting uses the calling market's storage and original sender.
library DispatBondedAdmissionV1 {
    uint256 private constant MAXIMUM_TIMING_SECONDS = type(uint32).max;
    uint256 private constant SIGNATURE_BYTES = 65;
    uint256 private constant SECP256K1_HALF_ORDER = 0x7fffffffffffffffffffffffffffffff5d576e7357a4501ddfe92f46681b20a0;
    bytes4 private constant CONTRACT_SIGNATURE_SELECTOR = 0x1626ba7e;
    bytes32 private constant DOMAIN_TYPEHASH =
        keccak256("EIP712Domain(string name,string version,uint256 chainId,address verifyingContract,bytes32 salt)");
    bytes32 private constant NAME_HASH = keccak256("DispatMarketplace");
    bytes32 private constant VERSION_HASH = keccak256("1");
    bytes32 private constant READINESS_TYPEHASH = keccak256(
        "BondedReadiness(bytes32 jobId,address miner,uint64 generation,uint64 expiresAt,bytes32 proposal,bytes32 approval,bytes32 inputs,bool replacement)"
    );
    bytes2 private constant TYPED_DATA_PREFIX = 0x1901;
    uint256 private constant SECONDS_FIELD_BITS = 32;
    uint256 private constant RESERVATION_SECONDS = 5 minutes;
    uint256 private constant ACCEPTANCE_SECONDS = 1 minutes;

    struct Timing {
        uint64 activationConfirmation;
        uint64 commitmentInclusion;
        uint64 quorumConfirmation;
        uint64 originalLag;
        uint64 replacementInclusion;
        uint64 openingLead;
    }

    struct Readiness {
        uint64 generation;
        uint64 expiresAt;
        bytes32 proposal;
        bytes32 approval;
        bytes32 inputs;
        bool replacement;
    }

    struct Proposal {
        uint64 generation;
        bool replacement;
        bytes32 digest;
    }

    struct Book {
        mapping(address => Proposal) proposals;
        uint8 originalAdmissions;
        uint8 vacancies;
        uint256[3] silenceCharges;
    }

    struct State {
        uint64 claimGeneration;
        uint64 firstCommitAt;
        uint64 quorumAt;
        uint64 executionSeconds;
        uint64 pairingSeconds;
        uint64 revealCutoff;
        uint8 originalAdmissions;
        uint8 vacancies;
    }

    struct Entry {
        bytes32 jobId;
        uint256 timing;
        uint64 firstCommitAt;
        DispatEscrow escrow;
        DispatStake stake;
    }

    struct Closure {
        bytes32 jobId;
        uint256 timing;
        DispatStake stake;
        DispatEscrow escrow;
        DispatReputation reputation;
        DispatJury jury;
        DispatMarketplace.NativeExit route;
        address miner;
    }

    struct Disclosure {
        bytes32 digest;
        uint256 waiting;
        bool divergent;
    }

    error InvalidJob();
    error InvalidAssignment();
    error InvalidReadiness();
    error Unauthorized();
    error Unfunded();
    error Ineligible();
    error NotReady();
    error InvalidClose();

    event AdmissionClosed(bytes32 indexed jobId);
    event AssignmentTimedOut(bytes32 indexed jobId, address indexed miner);
    event JobCancelled(bytes32 indexed jobId);
    event JobExpired(bytes32 indexed jobId);
    event JobAccepted(bytes32 indexed jobId, bytes32 indexed digest);
    event JobResolved(bytes32 indexed jobId, bool hasMajority, bytes32 verdict);

    function packTiming(Timing memory timing) internal pure returns (uint256 result) {
        uint64[6] memory values = [
            timing.activationConfirmation,
            timing.commitmentInclusion,
            timing.quorumConfirmation,
            timing.originalLag,
            timing.replacementInclusion,
            timing.openingLead
        ];
        for (uint256 index; index < values.length; ++index) {
            uint256 seconds_ = values[index];
            if (seconds_ > MAXIMUM_TIMING_SECONDS) revert InvalidJob();
            result |= seconds_ << (index * SECONDS_FIELD_BITS);
        }
    }

    function openBook(
        Charge.Ledger storage ledger,
        MarketTypes.JobSpec storage spec,
        bytes32 jobId,
        uint256 timing,
        uint256 fee,
        uint16 chargeBps,
        uint16 shareBps
    ) external {
        (uint256 execution, uint256 pairing, uint256 settlement) = durations(spec, timing);
        uint256 required = timingAt(timing, 5) + initialHorizon(execution, pairing, settlement);
        if (block.timestamp + required > spec.expiresAt) revert InvalidJob();
        Charge.open(ledger, jobId, fee, spec.matches, spec.expiresAt, chargeBps, shareBps);
    }

    function claim(
        Book storage book,
        DispatVerification.Round storage round,
        DispatMarketplace.Job storage job,
        Entry calldata entry,
        bytes32 proposal,
        bool replacement
    ) external {
        (uint256 expires,) = requireAdmission(book, round, job, entry, replacement);
        DispatVerification.Assignment storage assignment = round.assignments[msg.sender];
        if (
            proposal == bytes32(0)
                || (assignment.phase != DispatVerification.Phase.Missing
                    && (assignment.phase != DispatVerification.Phase.Reserved || block.timestamp < assignment.deadline))
        ) revert InvalidAssignment();
        Proposal storage current = book.proposals[msg.sender];
        ++current.generation;
        current.replacement = replacement;
        current.digest = proposal;
        assignment.phase = DispatVerification.Phase.Reserved;
        uint256 reservation = block.timestamp + RESERVATION_SECONDS;
        assignment.deadline = uint64(minimum(reservation, expires));
    }

    function activate(
        Charge.Ledger storage ledger,
        Book storage book,
        DispatVerification.Round storage round,
        DispatMarketplace.Job storage job,
        Entry calldata entry,
        bytes32 terms,
        Readiness calldata ready,
        bytes calldata signature
    ) external returns (uint64 deadline) {
        (, uint256 reserve) = requireAdmission(book, round, job, entry, ready.replacement);
        DispatVerification.Assignment storage assignment = round.assignments[msg.sender];
        Proposal storage current = book.proposals[msg.sender];
        if (
            assignment.phase != DispatVerification.Phase.Reserved || block.timestamp >= assignment.deadline
                || block.timestamp >= ready.expiresAt || current.generation != ready.generation
                || current.replacement != ready.replacement || current.digest != ready.proposal
                || ready.approval == bytes32(0) || ready.inputs == bytes32(0)
        ) revert InvalidReadiness();
        if (!isAuthorized(job.client, hashReadiness(entry.jobId, msg.sender, ready, terms), signature)) {
            revert Unauthorized();
        }

        delete current.digest;
        if (ready.replacement) --book.vacancies;
        else ++book.originalAdmissions;
        (uint256 execution,,) = durations(job.spec, entry.timing);
        deadline = uint64(block.timestamp + execution);
        assignment.phase = DispatVerification.Phase.Executing;
        assignment.deadline = deadline;
        round.active.push(msg.sender);
        Charge.activate(ledger, entry.jobId, msg.sender, deadline, reserve);
        entry.stake.reserveExecution(entry.jobId, msg.sender, reserve);
    }

    function convert(Charge.Ledger storage ledger, DispatStake stake, bytes32 jobId, address miner, uint256 amount)
        external
    {
        uint256 reserve = Charge.commit(ledger, jobId, miner);
        stake.convertExecutionReserve(jobId, miner, reserve, amount);
    }

    function retire(Charge.Ledger storage ledger, DispatStake stake, bytes32 jobId, address miner, bool excused)
        external
    {
        Charge.Debit memory debit =
            excused ? Charge.excuseFailure(ledger, jobId, miner) : Charge.timeout(ledger, jobId, miner);
        stake.retireExecutionReserve(jobId, debit.miner, debit.reserve, debit.amount);
    }

    function close(
        Charge.Ledger storage ledger,
        Book storage admission,
        DispatVerification.Round storage round,
        DispatMarketplace.Job storage job,
        mapping(address => uint256) storage locks,
        mapping(bytes32 => uint64) storage disclosedAt,
        mapping(bytes32 => bool) storage silenced,
        Closure calldata closure
    ) external returns (bool) {
        if (job.status != DispatMarketplace.Status.Open) return false;
        if (round.closed) return closeFrozen(ledger, admission, round, job, locks, disclosedAt, silenced, closure);
        if (closure.route == DispatMarketplace.NativeExit.Escalation) return false;
        return closeIncomplete(ledger, admission, round, job, locks, closure);
    }

    function closeIncomplete(
        Charge.Ledger storage ledger,
        Book storage admission,
        DispatVerification.Round storage round,
        DispatMarketplace.Job storage job,
        mapping(address => uint256) storage locks,
        Closure calldata closure
    ) private returns (bool) {
        bytes32 jobId = closure.jobId;
        Charge.Book storage book = ledger.books[jobId];
        if (book.stage != Charge.Stage.Collecting || book.commitments.length >= job.spec.matches) return false;
        bool cancellation = closure.route == DispatMarketplace.NativeExit.Cancellation;
        (bool eligible, Charge.CloseRoute route, uint64 cutoff) =
            resolveClosure(book, job.spec, closure.timing, cancellation);
        if (!eligible) return false;
        verifyCloseRoster(book, round, job.spec);

        job.status = cancellation ? DispatMarketplace.Status.Cancelled : DispatMarketplace.Status.Expired;
        // A partial close cannot establish the full-quorum timestamp.
        round.closed = true;
        delete admission.vacancies;
        delete round.active;
        emit AdmissionClosed(jobId);

        Charge.Debit[] memory debits = Charge.freeze(ledger, jobId, route, cutoff);
        for (uint256 i; i < debits.length; ++i) {
            round.assignments[debits[i].miner].phase = DispatVerification.Phase.TimedOut;
        }
        for (uint256 i; i < book.commitments.length; ++i) {
            address miner = book.commitments[i];
            round.assignments[miner].phase = DispatVerification.Phase.Released;
            delete locks[miner];
        }

        for (uint256 i; i < debits.length; ++i) {
            Charge.Debit memory debit = debits[i];
            closure.stake.retireExecutionReserve(jobId, debit.miner, debit.reserve, debit.amount);
            closure.reputation.timeout(jobId, job.client, debit.miner);
            emit AssignmentTimedOut(jobId, debit.miner);
        }
        for (uint256 i; i < book.commitments.length; ++i) {
            closure.stake.settleExecutionLock(jobId, book.commitments[i], 0);
        }
        refundUnpaid(ledger, book, closure);
        if (cancellation) {
            closure.reputation.cancelled(jobId, job.client);
            emit JobCancelled(jobId);
        } else {
            emit JobExpired(jobId);
        }
        return true;
    }

    function closeFrozen(
        Charge.Ledger storage ledger,
        Book storage admission,
        DispatVerification.Round storage round,
        DispatMarketplace.Job storage job,
        mapping(address => uint256) storage locks,
        mapping(bytes32 => uint64) storage disclosedAt,
        mapping(bytes32 => bool) storage silenced,
        Closure calldata closure
    ) private returns (bool) {
        bool expired = block.timestamp >= job.spec.expiresAt;
        bool escalation = closure.route == DispatMarketplace.NativeExit.Escalation;
        bool timeout = closure.route == DispatMarketplace.NativeExit.AssignmentTimeout;
        if (expired ? closure.route != DispatMarketplace.NativeExit.Expiry : !escalation && !timeout) return false;
        bool revealEnded = expired || block.timestamp >= revealCutoff(job.spec, closure.timing, round.closedAt);
        if (timeout && !revealEnded) return false;

        bytes32 jobId = closure.jobId;
        Charge.Book storage book = ledger.books[jobId];
        Disclosure memory disclosure = verifyFrozenRoster(book, round, job.spec, locks, closure.stake, jobId);
        if (disclosure.divergent) {
            if (!revealEnded && disclosure.waiting != 0) return false;
            if (timeout && disclosure.waiting == 0) revert NotReady();
            Settlement.retireNativeSilent(
                round, locks, job.client, jobId, book.fee, closure.stake, closure.reputation, closure.miner, !timeout
            );
            if (!timeout) {
                uint64 createdAtBlock = DispatMarketplace(address(this)).createdBlock(jobId);
                Settlement.openCase(job, closure.jury, jobId, address(0), createdAtBlock);
            }
            return true;
        }
        if (!revealEnded) return false;
        if (disclosure.digest != bytes32(0)) {
            if (disclosure.waiting != 0) {
                disclosedAt[closure.jobId] = Settlement.holdNative(
                    job,
                    round,
                    locks,
                    admission.silenceCharges,
                    closure.jobId,
                    disclosure.digest,
                    disclosure.waiting,
                    Settlement.Contracts(
                        closure.stake,
                        closure.escrow,
                        closure.reputation,
                        closure.jury,
                        closure.escrow.commissionKind(),
                        closure.escrow.commissionValue()
                    )
                );
                silenced[closure.jobId] = true;
                return true;
            }
            if (expired) return false;
            revert NotReady();
        }
        if (escalation) return false;
        if (expired) job.status = DispatMarketplace.Status.Expired;
        Settlement.retireNativeSilent(
            round, locks, job.client, jobId, book.fee, closure.stake, closure.reputation, closure.miner, expired
        );
        if (expired) {
            refundUnpaid(ledger, book, closure);
            emit JobExpired(jobId);
        }
        return true;
    }

    function verifyFrozenQuorum(
        Charge.Book storage book,
        DispatVerification.Round storage round,
        MarketTypes.JobSpec storage spec
    ) private view {
        if (
            !round.closed || book.stage != Charge.Stage.Frozen || book.quorum != spec.matches
                || spec.matches != spec.maximumMiners || book.expiresAt != spec.expiresAt || book.active.length != 0
                || book.commitments.length != book.quorum || book.commitments.length != round.commitmentOrder.length
        ) revert NotReady();
    }

    function verifyFrozenRoster(
        Charge.Book storage book,
        DispatVerification.Round storage round,
        MarketTypes.JobSpec storage spec,
        mapping(address => uint256) storage locks,
        DispatStake stake,
        bytes32 jobId
    ) private view returns (Disclosure memory result) {
        verifyFrozenQuorum(book, round, spec);
        uint256 held;
        for (uint256 i; i < book.commitments.length; ++i) {
            address miner = book.commitments[i];
            DispatVerification.Assignment storage assignment = round.assignments[miner];
            if (
                round.commitmentOrder[i] != miner || book.assignments[miner].phase != Charge.Phase.Committed
                    || assignment.deadline != book.assignments[miner].deadline
            ) revert InvalidClose();
            if (assignment.phase == DispatVerification.Phase.TimedOut) {
                if (assignment.digest != bytes32(0)) revert InvalidClose();
                verifyLock(stake, jobId, miner, locks[miner], true);
                continue;
            }

            if (!holdsSeat(round, miner)) revert InvalidClose();
            verifyLock(stake, jobId, miner, locks[miner], false);
            ++held;
            if (assignment.phase == DispatVerification.Phase.Revealed && assignment.digest != bytes32(0)) {
                if (result.digest == bytes32(0)) result.digest = assignment.digest;
                else if (result.digest != assignment.digest) result.divergent = true;
            } else if (assignment.phase == DispatVerification.Phase.Committed && assignment.digest == bytes32(0)) {
                ++result.waiting;
            } else {
                revert InvalidClose();
            }
        }
        if (held != round.active.length) revert InvalidClose();
    }

    function verifyLock(DispatStake stake, bytes32 jobId, address miner, uint256 locked, bool retired) private view {
        (DispatStake.ExecutionPositionState position, uint256 amount) = stake.executionPositions(jobId, miner);
        if (retired) {
            if (position != DispatStake.ExecutionPositionState.Retired || amount != 0 || locked != 0) {
                revert InvalidClose();
            }
        } else if (position != DispatStake.ExecutionPositionState.Committed || amount == 0 || locked != amount) {
            revert InvalidClose();
        }
    }

    function refundUnpaid(Charge.Ledger storage ledger, Charge.Book storage book, Closure calldata closure) private {
        bytes32 jobId = closure.jobId;
        closure.jury.release(jobId);
        closure.escrow.cancel(jobId);
        // A bare commitment in an unpaid abort has no ordinary fee entitlement.
        Charge.FeeFact[] memory facts = new Charge.FeeFact[](book.commitments.length);
        for (uint256 i; i < facts.length; ++i) {
            facts[i] = Charge.FeeFact(jobId, book.commitments[i], 0, 0);
        }
        allocateTimeouts(ledger, closure.stake, jobId, Charge.Outcome.Aborted, facts);
    }

    function matchingDigest(
        Charge.Book storage book,
        DispatVerification.Round storage round,
        DispatMarketplace.Job storage job,
        mapping(address => uint256) storage locks,
        DispatStake stake,
        bytes32 jobId
    ) public view returns (bytes32 digest) {
        uint256 commitments = book.commitments.length;
        if (
            !round.closed || book.stage != Charge.Stage.Frozen || book.quorum != job.spec.matches
                || job.spec.matches != job.spec.maximumMiners || book.expiresAt != job.spec.expiresAt
                || book.active.length != 0 || commitments != book.quorum || commitments != round.commitmentOrder.length
                || commitments != round.active.length
        ) return bytes32(0);
        digest = round.assignments[book.commitments[0]].digest;
        if (digest == bytes32(0)) return digest;
        for (uint256 i; i < commitments; ++i) {
            address miner = book.commitments[i];
            DispatVerification.Assignment storage assignment = round.assignments[miner];
            if (
                round.commitmentOrder[i] != miner || assignment.phase != DispatVerification.Phase.Revealed
                    || assignment.digest != digest || book.assignments[miner].phase != Charge.Phase.Committed
                    || assignment.deadline != book.assignments[miner].deadline || !holdsSeat(round, miner)
            ) return bytes32(0);
            (DispatStake.ExecutionPositionState position, uint256 amount) = stake.executionPositions(jobId, miner);
            if (position != DispatStake.ExecutionPositionState.Committed || amount == 0 || locks[miner] != amount) {
                return bytes32(0);
            }
        }
    }

    function completeBonded(
        Charge.Ledger storage ledger,
        Book storage admission,
        DispatVerification.Round storage round,
        DispatMarketplace.Job storage job,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        address challenger,
        Settlement.Contracts calldata contracts_
    ) external returns (bool paid) {
        Charge.Book storage book = ledger.books[jobId];
        if ((admission.silenceCharges[0] | admission.silenceCharges[1] | admission.silenceCharges[2]) != 0) {
            verifyHeldRoster(book, round, job, locks, admission, jobId, contracts_.stake);
            Settlement.NativeFees memory receipts = Settlement.completeNativeHeld(
                job, round, locks, admission.silenceCharges, jobId, challenger, contracts_
            );
            allocateResolvedReceipts(ledger, book, contracts_.stake, jobId, receipts);
            return false;
        }
        if (job.status == DispatMarketplace.Status.Disputed && challenger == address(0)) {
            Disclosure memory disclosure = verifyFrozenRoster(book, round, job.spec, locks, contracts_.stake, jobId);
            if (!disclosure.divergent || disclosure.waiting != 0 || job.result != bytes32(0)) revert NotReady();
            Settlement.NativeFees memory receipts;
            (paid, receipts) = Settlement.resolveNativeDisagreement(job, round, locks, jobId, contracts_);
            allocateResolvedReceipts(ledger, book, contracts_.stake, jobId, receipts);
            return paid;
        }
        bytes32 digest = matchingDigest(book, round, job, locks, contracts_.stake, jobId);
        if (digest == bytes32(0) || digest != job.result) revert NotReady();
        bool challenged = job.status == DispatMarketplace.Status.Disputed;
        if (challenged) {
            if (challenger == address(0)) revert NotReady();
            return resolveMatching(ledger, book, job, locks, jobId, challenger, contracts_);
        }
        if (job.status != DispatMarketplace.Status.Challengeable || challenger != address(0)) revert NotReady();

        job.status = DispatMarketplace.Status.Accepted;
        settleMatchingLocks(book, job, locks, jobId, false, contracts_);
        contracts_.jury.release(jobId);
        payMatching(ledger, book, job, jobId, Charge.Outcome.Paid, contracts_);
        return true;
    }

    function verifyHeldRoster(
        Charge.Book storage book,
        DispatVerification.Round storage round,
        DispatMarketplace.Job storage job,
        mapping(address => uint256) storage locks,
        Book storage admission,
        bytes32 jobId,
        DispatStake stake
    ) private view {
        verifyFrozenQuorum(book, round, job.spec);
        if (job.result == bytes32(0) || round.active.length != 0) revert InvalidClose();
        uint256 revealed;
        uint256 charged;
        for (uint256 i; i < book.commitments.length; ++i) {
            address miner = book.commitments[i];
            DispatVerification.Assignment storage assignment = round.assignments[miner];
            if (round.commitmentOrder[i] != miner || book.assignments[miner].phase != Charge.Phase.Committed) {
                revert InvalidClose();
            }
            bool retired = assignment.phase == DispatVerification.Phase.TimedOut;
            verifyLock(stake, jobId, miner, locks[miner], retired);
            uint64 originalDeadline = book.assignments[miner].deadline;
            bool silenceCharged = admission.silenceCharges[i] != 0;
            if (retired) {
                if (assignment.digest != bytes32(0) || assignment.deadline != (silenceCharged ? 0 : originalDeadline)) {
                    revert InvalidClose();
                }
                if (silenceCharged) ++charged;
            } else {
                if (
                    assignment.phase != DispatVerification.Phase.Revealed || assignment.digest != job.result
                        || assignment.deadline != originalDeadline || silenceCharged
                ) revert InvalidClose();
                ++revealed;
            }
        }
        if (revealed == 0 || charged == 0) revert InvalidClose();
    }

    function resolveMatching(
        Charge.Ledger storage ledger,
        Charge.Book storage book,
        DispatMarketplace.Job storage job,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        address challenger,
        Settlement.Contracts calldata contracts_
    ) private returns (bool paid) {
        (bool isFinal, bool hasMajority, bytes32 verdict, bool isUnseated, bool isUpheld) =
            contracts_.jury.verdict(jobId);
        if (!isFinal) revert NotReady();

        paid = hasMajority && verdict == job.result;
        job.status = paid ? DispatMarketplace.Status.Accepted : DispatMarketplace.Status.Cancelled;
        settleMatchingLocks(book, job, locks, jobId, hasMajority && !paid, contracts_);
        uint256 feesPaid = contracts_.jury.settleJurors(jobId);
        Settlement.payChallenger(job, jobId, challenger, verdict, isUnseated, isUpheld, feesPaid, contracts_);
        if (paid) {
            payMatching(ledger, book, job, jobId, Charge.Outcome.Resolved, contracts_);
        } else {
            contracts_.escrow.cancel(jobId);
            Charge.FeeFact[] memory facts = new Charge.FeeFact[](book.commitments.length);
            for (uint256 i; i < facts.length; ++i) {
                facts[i] = Charge.FeeFact(jobId, book.commitments[i], 0, 0);
            }
            allocateTimeouts(ledger, contracts_.stake, jobId, Charge.Outcome.Resolved, facts);
            emit JobCancelled(jobId);
        }
        contracts_.stake.burnPot(jobId);
        emit JobResolved(jobId, hasMajority, verdict);
    }

    function settleMatchingLocks(
        Charge.Book storage book,
        DispatMarketplace.Job storage job,
        mapping(address => uint256) storage locks,
        bytes32 jobId,
        bool convicted,
        Settlement.Contracts calldata contracts_
    ) private {
        for (uint256 i; i < book.commitments.length; ++i) {
            address miner = book.commitments[i];
            uint256 slash = convicted ? locks[miner] : 0;
            delete locks[miner];
            contracts_.stake.settleExecutionLock(jobId, miner, slash);
            if (convicted) contracts_.reputation.timeout(jobId, job.client, miner);
        }
    }

    function payMatching(
        Charge.Ledger storage ledger,
        Charge.Book storage book,
        DispatMarketplace.Job storage job,
        bytes32 jobId,
        Charge.Outcome outcome,
        Settlement.Contracts calldata contracts_
    ) private {
        address[] memory ranked = book.commitments;
        uint256[3] memory receipts = contracts_.escrow.settleWithReceipt(jobId, ranked);
        Charge.FeeFact[] memory facts = new Charge.FeeFact[](ranked.length);
        for (uint256 i; i < ranked.length; ++i) {
            facts[i] = Charge.FeeFact(jobId, ranked[i], receipts[i], receipts[i]);
            contracts_.reputation.success(job.groupId, job.client, ranked[i], job.spec.reward);
        }
        allocateTimeouts(ledger, contracts_.stake, jobId, outcome, facts);
        emit JobAccepted(jobId, job.result);
    }

    function allocateResolvedReceipts(
        Charge.Ledger storage ledger,
        Charge.Book storage book,
        DispatStake stake,
        bytes32 jobId,
        Settlement.NativeFees memory receipts
    ) private {
        Charge.FeeFact[] memory facts = new Charge.FeeFact[](book.commitments.length);
        for (uint256 i; i < facts.length; ++i) {
            facts[i] = Charge.FeeFact(jobId, book.commitments[i], receipts.due[i], receipts.received[i]);
        }
        allocateTimeouts(ledger, stake, jobId, Charge.Outcome.Resolved, facts);
    }

    function allocateTimeouts(
        Charge.Ledger storage ledger,
        DispatStake stake,
        bytes32 jobId,
        Charge.Outcome outcome,
        Charge.FeeFact[] memory facts
    ) private {
        Charge.Allocation memory allocation = Charge.finalize(ledger, jobId, outcome, facts);
        stake.allocateExecutionTimeouts(jobId, allocation.miners, allocation.credits, allocation.burn);
    }

    function resolveClosure(
        Charge.Book storage book,
        MarketTypes.JobSpec storage spec,
        uint256 timing,
        bool cancellation
    ) private view returns (bool eligible, Charge.CloseRoute route, uint64 cutoff) {
        if (cancellation) {
            return (book.active.length == 0 && book.commitments.length == 0, Charge.CloseRoute.Cancellation, 0);
        }
        if (block.timestamp >= spec.expiresAt) return (true, Charge.CloseRoute.Expiry, 0);
        if (book.commitments.length == 0) return (false, Charge.CloseRoute.Pairing, 0);
        (, uint256 pairing,) = durations(spec, timing);
        uint256 pairingCutoff = uint256(book.firstCommitAt) + pairing;
        if (block.timestamp < pairingCutoff) return (false, Charge.CloseRoute.Pairing, 0);
        for (uint256 i; i < book.active.length; ++i) {
            if (block.timestamp < book.assignments[book.active[i]].deadline) {
                return (false, Charge.CloseRoute.Pairing, 0);
            }
        }
        return (true, Charge.CloseRoute.Pairing, uint64(pairingCutoff));
    }

    function verifyCloseRoster(
        Charge.Book storage book,
        DispatVerification.Round storage round,
        MarketTypes.JobSpec storage spec
    ) private view {
        uint256 commitments = book.commitments.length;
        if (
            book.quorum != spec.matches || book.expiresAt != spec.expiresAt
                || commitments != round.commitmentOrder.length
                || commitments + book.active.length != round.active.length
        ) revert InvalidClose();
        for (uint256 i; i < commitments; ++i) {
            address miner = book.commitments[i];
            if (
                round.commitmentOrder[i] != miner
                    || round.assignments[miner].phase != DispatVerification.Phase.Committed || !holdsSeat(round, miner)
            ) revert InvalidClose();
        }
        for (uint256 i; i < book.active.length; ++i) {
            address miner = book.active[i];
            Charge.Assignment storage hold = book.assignments[miner];
            DispatVerification.Assignment storage assignment = round.assignments[miner];
            DispatVerification.Phase phase = hold.phase == Charge.Phase.Failed
                ? DispatVerification.Phase.Failed
                : DispatVerification.Phase.Executing;
            if (assignment.phase != phase || assignment.deadline != hold.deadline || !holdsSeat(round, miner)) {
                revert InvalidClose();
            }
        }
    }

    function holdsSeat(DispatVerification.Round storage round, address miner) private view returns (bool) {
        for (uint256 i; i < round.active.length; ++i) {
            if (round.active[i] == miner) return true;
        }
        return false;
    }

    function requireAdmission(
        Book storage book,
        DispatVerification.Round storage round,
        DispatMarketplace.Job storage job,
        Entry calldata entry,
        bool replacement
    ) private view returns (uint256 expires, uint256 reserve) {
        MarketTypes.JobSpec storage spec = job.spec;
        if (
            !spec.bonded || job.status != DispatMarketplace.Status.Open || round.closed
                || round.active.length >= spec.maximumMiners
        ) revert NotReady();
        expires = admissionExpiry(book, round, spec, entry, replacement);
        if (!entry.escrow.isFunded(entry.jobId)) revert Unfunded();
        reserve = Settlement.nativeStakeFor(
            spec, round.commitmentOrder.length, entry.escrow.commissionKind(), entry.escrow.commissionValue(), true
        );
        if (
            job.client == msg.sender || entry.escrow.contributions(entry.jobId, msg.sender) != 0
                || entry.stake.free(msg.sender) < reserve
        ) revert Ineligible();
    }

    function admissionExpiry(
        Book storage book,
        DispatVerification.Round storage round,
        MarketTypes.JobSpec storage spec,
        Entry calldata entry,
        bool replacement
    ) private view returns (uint256 expires) {
        (uint256 execution, uint256 pairing, uint256 settlement) = durations(spec, entry.timing);
        bool hasFirstCommitment = round.commitmentOrder.length != 0;
        uint256 required =
            hasFirstCommitment ? execution + settlement - 1 : initialHorizon(execution, pairing, settlement);
        if (block.timestamp + required > spec.expiresAt) revert NotReady();
        expires = uint256(spec.expiresAt) - required + 1;

        if (replacement) {
            if (!hasFirstCommitment || book.vacancies == 0) revert NotReady();
            expires = minimum(expires, uint256(entry.firstCommitAt) + pairing);
        } else {
            if (book.originalAdmissions >= spec.maximumMiners) revert NotReady();
            if (hasFirstCommitment) {
                expires = minimum(expires, uint256(entry.firstCommitAt) + timingAt(entry.timing, 3) + 1);
            }
        }
        if (block.timestamp >= expires) revert NotReady();
    }

    function state(
        Book storage book,
        DispatVerification.Round storage round,
        MarketTypes.JobSpec storage spec,
        uint256 timing,
        uint64 firstCommitAt,
        address miner
    ) external view returns (State memory result) {
        (uint256 execution, uint256 pairing,) = durations(spec, timing);
        bool hasQuorum = round.closed && (!spec.bonded || round.commitmentOrder.length == spec.matches);
        uint64 quorumAt = hasQuorum ? round.closedAt : 0;
        result = State(
            book.proposals[miner].generation,
            firstCommitAt,
            quorumAt,
            uint64(execution),
            uint64(pairing),
            hasQuorum ? revealCutoff(spec, timing, quorumAt) : 0,
            book.originalAdmissions,
            book.vacancies
        );
    }

    function isDisclosable(DispatMarketplace.Job storage job, DispatVerification.Round storage round, uint256 timing)
        external
        view
        returns (bool)
    {
        return job.status == DispatMarketplace.Status.Open && round.closed
            && block.timestamp < revealCutoff(job.spec, timing, round.closedAt);
    }

    function revealCutoff(MarketTypes.JobSpec storage spec, uint256 timing, uint64 quorumAt)
        internal
        view
        returns (uint64)
    {
        return uint64(
            minimum(
                uint256(quorumAt) + timingAt(timing, 2) + spec.disclosureWindow,
                uint256(spec.expiresAt) - ACCEPTANCE_SECONDS
            )
        );
    }

    function readinessDigest(bytes32 jobId, address miner, Readiness calldata ready, bytes32 terms)
        external
        view
        returns (bytes32)
    {
        return hashReadiness(jobId, miner, ready, terms);
    }

    function hashReadiness(bytes32 jobId, address miner, Readiness calldata ready, bytes32 terms)
        private
        view
        returns (bytes32)
    {
        bytes32 domain =
            keccak256(abi.encode(DOMAIN_TYPEHASH, NAME_HASH, VERSION_HASH, block.chainid, address(this), terms));
        bytes32 message = keccak256(abi.encode(READINESS_TYPEHASH, jobId, miner, ready));
        return keccak256(abi.encodePacked(TYPED_DATA_PREFIX, domain, message));
    }

    function isAuthorized(address signer, bytes32 message, bytes calldata signature) private view returns (bool) {
        if (signer.code.length != 0) {
            (bool ok, bytes memory result) =
                signer.staticcall(abi.encodeWithSelector(CONTRACT_SIGNATURE_SELECTOR, message, signature));
            return ok && result.length >= 32 && bytes4(result) == CONTRACT_SIGNATURE_SELECTOR;
        }
        if (signature.length != SIGNATURE_BYTES) return false;
        (bytes32 r, bytes32 s, uint8 v) = (bytes32(signature[:32]), bytes32(signature[32:64]), uint8(signature[64]));
        return uint256(s) <= SECP256K1_HALF_ORDER && ecrecover(message, v, r, s) == signer;
    }

    function durations(MarketTypes.JobSpec storage spec, uint256 timing)
        private
        view
        returns (uint256 execution, uint256 pairing, uint256 settlement)
    {
        execution = timingAt(timing, 0) + uint256(spec.timeout) + timingAt(timing, 1) + 1;
        pairing = timingAt(timing, 3) + execution + timingAt(timing, 4) + 1;
        settlement = timingAt(timing, 2) + uint256(spec.disclosureWindow) + ACCEPTANCE_SECONDS;
    }

    function initialHorizon(uint256 execution, uint256 pairing, uint256 settlement) private pure returns (uint256) {
        return pairing + 2 * execution + settlement - 3;
    }

    function timingAt(uint256 timing, uint256 index) private pure returns (uint256) {
        return uint32(timing >> (index * SECONDS_FIELD_BITS));
    }

    function minimum(uint256 a, uint256 b) private pure returns (uint256) {
        return a < b ? a : b;
    }
}
