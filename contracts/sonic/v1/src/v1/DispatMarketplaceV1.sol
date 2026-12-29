// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatMarketplace} from "../DispatMarketplace.sol";
import {DispatJury} from "../DispatJury.sol";
import {DispatCommission as Commission} from "../DispatCommission.sol";
import {DispatBondedSettlement as Settlement} from "../DispatBondedSettlement.sol";
import {DispatTimeoutChargeV1 as Charge} from "./DispatTimeoutChargeV1.sol";
import {DispatTimeoutTermsV1} from "./DispatTimeoutTermsV1.sol";
import {DispatBondedAdmissionV1 as Admission} from "./DispatBondedAdmissionV1.sol";

/// @dev Native admission, incomplete pairing cleanup and all-silent expiry.
contract DispatMarketplaceV1 is DispatMarketplace, DispatTimeoutTermsV1 {
    uint16 private constant PROTOCOL_VERSION = 1;

    uint256 public immutable bondedTiming;
    /// @dev The V1 `silenceDebitRule` and `silenceLockRule` are fixed by the verified linked Settlement
    /// and Admission runtime. This digest binds the deployment's configurable terms to readiness signatures.
    bytes32 public immutable bondedTerms;
    Charge.Ledger private timeoutLedger;
    mapping(bytes32 => Admission.Book) private admissions;

    constructor(
        address treasury,
        DispatJury juryContract,
        Commission.Kind feeKind,
        uint256 feeValue,
        uint16 chargeBps,
        uint16 committerShareBps,
        Admission.Timing memory timing
    ) DispatMarketplace(treasury, juryContract, feeKind, feeValue) DispatTimeoutTermsV1(chargeBps, committerShareBps) {
        uint256 packed = Admission.packTiming(timing);
        bondedTiming = packed;
        bondedTerms =
            keccak256(abi.encode(PROTOCOL_VERSION, treasury, feeKind, feeValue, chargeBps, committerShareBps, packed));
    }

    function protocolVersion() external pure returns (uint16) {
        return PROTOCOL_VERSION;
    }

    function claimBonded(bytes32 jobId, bytes32 proposal, bool replacement) external {
        Admission.claim(admissions[jobId], rounds[jobId], jobs[jobId], entryFor(jobId), proposal, replacement);
        recordFunding(jobId);
        emit Claimed(jobId, msg.sender);
    }

    /// @notice The designated miner attests it already holds the usable inputs named by the signed authorization.
    function activateBonded(bytes32 jobId, Admission.Readiness calldata ready, bytes calldata signature) external {
        uint64 deadline = Admission.activate(
            timeoutLedger, admissions[jobId], rounds[jobId], jobs[jobId], entryFor(jobId), bondedTerms, ready, signature
        );
        emit Assigned(jobId, msg.sender, deadline);
    }

    function bondedReadinessDigest(bytes32 jobId, address miner, Admission.Readiness calldata ready)
        external
        view
        returns (bytes32)
    {
        return Admission.readinessDigest(jobId, miner, ready, bondedTerms);
    }

    function getBondedAdmission(bytes32 jobId, address miner) external view returns (Admission.State memory) {
        return Admission.state(
            admissions[jobId],
            rounds[jobId],
            jobs[jobId].spec,
            bondedTiming,
            timeoutLedger.books[jobId].firstCommitAt,
            miner
        );
    }

    function stakeFor(bytes32 jobId, uint256 rank) public view override returns (uint256) {
        return Settlement.nativeStakeFor(jobs[jobId].spec, rank, commissionKind, commissionValue, false);
    }

    function entryFor(bytes32 jobId) private view returns (Admission.Entry memory) {
        return Admission.Entry(jobId, bondedTiming, timeoutLedger.books[jobId].firstCommitAt, escrow, stake);
    }

    function openBondedAdmission(bytes32 jobId, Job storage job) internal override {
        if (!job.spec.bonded) return;
        Admission.openBook(
            timeoutLedger, job.spec, jobId, bondedTiming, jurorFee(jobId), timeoutChargeBps, timeoutCommitterShareBps
        );
    }

    function requireLegacyAdmission(Job storage job) internal view override {
        if (job.spec.bonded) revert Unauthorized();
    }

    function lockForCommitment(bytes32 jobId, address miner, uint256 rank) internal override {
        Job storage job = jobs[jobId];
        if (!job.spec.bonded) return;
        if (job.status != Status.Open) revert InvalidJob();
        uint256 amount = stakeFor(jobId, rank);
        locks[jobId][miner] = amount;
        if (rank + 1 == job.spec.matches) closeAdmission(jobId);
        Admission.convert(timeoutLedger, stake, jobId, miner, amount);
    }

    function recordBondedFailure(bytes32 jobId, Job storage job, address miner) internal override {
        if (job.spec.bonded) Charge.reportFailure(timeoutLedger, jobId, miner);
    }

    function retireExcusedBondedAssignment(bytes32 jobId, Job storage job, address miner) internal override {
        if (!job.spec.bonded) return;
        Admission.retire(timeoutLedger, stake, jobId, miner, true);
    }

    function retireTimedOutBondedAssignment(bytes32 jobId, Job storage job, address miner, Phase phase)
        internal
        override
        returns (bool)
    {
        if (!job.spec.bonded) return false;
        if (phase == Phase.Committed) revert NotReady();
        Admission.Book storage admission = admissions[jobId];
        if (!admission.proposals[miner].replacement) ++admission.vacancies;
        Admission.retire(timeoutLedger, stake, jobId, miner, false);
        return true;
    }

    function closeNativeBonded(bytes32 jobId, Job storage job, NativeExit route, address miner)
        internal
        override
        returns (bool)
    {
        if (!job.spec.bonded) return false;
        return Admission.close(
            timeoutLedger,
            admissions[jobId],
            rounds[jobId],
            job,
            locks[jobId],
            disclosedAt,
            silenced,
            Admission.Closure(jobId, bondedTiming, stake, escrow, reputation, jury, route, miner)
        );
    }

    function isDisclosable(bytes32 jobId) public view override returns (bool) {
        Job storage job = jobs[jobId];
        if (!job.spec.bonded) return super.isDisclosable(jobId);
        return Admission.isDisclosable(job, rounds[jobId], bondedTiming);
    }

    function nativeMatchingDigest(bytes32 jobId, Job storage job) internal view override returns (bytes32) {
        return Admission.matchingDigest(timeoutLedger.books[jobId], rounds[jobId], job, locks[jobId], stake, jobId);
    }

    function completeNativeBonded(bytes32 jobId, Job storage job) internal override returns (bool) {
        return Admission.completeBonded(
            timeoutLedger, admissions[jobId], rounds[jobId], job, locks[jobId], jobId, challengers[jobId], settlement()
        );
    }

    function isBondedSettlementImplemented() internal pure override returns (bool) {
        return false;
    }
}
