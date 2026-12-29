// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatCommission as Commission} from "../src/DispatCommission.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatVerification as Verification} from "../src/DispatVerification.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatBondedAdmissionV1 as Admission} from "../src/v1/DispatBondedAdmissionV1.sol";
import {DispatMarketplaceV1 as Market} from "../src/v1/DispatMarketplaceV1.sol";
import {NativeBondedAdmissionFixture} from "./NativeBondedAdmissionFixture.sol";

interface NativeOddFeeVm {
    function setBlockhash(uint256 height, bytes32 hash) external;
}

contract NativeBondedOddJurorFeeTest is NativeBondedAdmissionFixture {
    NativeOddFeeVm private constant juryVm = NativeOddFeeVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint256 private constant PANEL_SIZE = 5;
    uint64 private constant COMMIT_TICK = 230;
    bytes32 private constant OTHER = keccak256("N6 conflicting miner result");
    bytes32 private constant THIRD = keccak256("N6 third miner result");
    bytes32 private constant SEED = keccak256("N6 native disagreement jury");

    event NativeJurorPayment(bytes32 indexed job, uint256 indexed settlementRank, address indexed juror, uint256 delta);

    function testNativeOddFeePaysEveryDisclosingJurorInFull() external {
        settleDisagreement(2, false, 0.1 ether + 1 wei, [uint256(1), 0, 0]);
    }

    function testNativeEvenFeePaysEveryDisclosingJurorInFull() external {
        settleDisagreement(2, false, 0.1 ether, [uint256(0), 0, 0]);
    }

    function testNativeTrioDistributesTwoRemainderUnitsInCommitmentOrder() external {
        settleDisagreement(3, false, 0.1 ether, [uint256(1), 1, 0]);
    }

    function testNativeTrioDistributesOneRemainderUnitInCommitmentOrder() external {
        settleDisagreement(3, false, 0.1 ether + 1 wei, [uint256(1), 0, 0]);
    }

    function testNativePartialTrioSkipsSilentFirstCommitmentForRemainder() external {
        settleDisagreement(3, true, 0.1 ether + 1 wei, [uint256(0), 1, 0]);
    }

    function settleDisagreement(uint8 count, bool firstSilent, uint256 fee, uint256[3] memory extra) private {
        DispatJury jury = deployFeeFreeMarket();
        uint256 bond = jury.JUROR_LOCK_MULTIPLE() * fee;
        for (uint256 i; i < PANEL_SIZE; ++i) {
            address account = juror(i);
            deposit(account, bond);
            vm.prank(account);
            stake.setJurorBond(bond);
        }
        vm.roll(102);
        bytes32 job = openConflictingJob(count, firstSilent, fee);
        DispatJury.Seat[] memory seats = ruleWithoutMajorityOrAppeal(jury, job, fee, bond);
        for (uint256 i; i < seats.length; ++i) {
            require(stake.credits(seats[i].juror) == 0, "juror had a prior credit");
        }
        uint256 burned = firstSilent ? fee : 0;
        require(stake.totalCredits() == 0 && stake.totalPots() == 0 && stake.totalBurned() == burned, "prior stake effects");
        (uint256 held, bool allocated) = stake.timeoutPools(job);
        require(held == 0 && !allocated && stake.totalTimeoutHeld() == 0, "unexpected timeout funding");
        require(market.escrow().isFunded(job) && market.escrow().totalCredits() == 0, "early escrow effects");

        uint256 quotient = PANEL_SIZE * fee / (firstSilent ? count - 1 : count);
        uint256[3] memory expectedFree;
        for (uint256 i; i < count; ++i) {
            address miner = marketMiner(i);
            if (firstSilent && i == 0) {
                expectedFree[i] = market.stakeFor(job, 0) - fee;
                require(stake.free(miner) == expectedFree[i], "wrong silent miner debit");
                continue;
            }
            uint256 debit = quotient + extra[i];
            expectedFree[i] = minerBalanceBeforeResolve(job, miner, i, debit) - debit;
        }
        market.resolve(job);

        uint256 totalPaid;
        for (uint256 i; i < seats.length; ++i) {
            address account = seats[i].juror;
            uint256 delta = stake.credits(account);
            emit NativeJurorPayment(job, i + 1, account, delta);
            require(delta == fee, "wrong juror credit delta");
            require(stake.jurorBond(account) == bond && stake.seatLocked(account) == 0, "juror bond changed");
            totalPaid += delta;
        }
        require(totalPaid == PANEL_SIZE * fee, "wrong collective jury payout");
        require(
            stake.totalCredits() == totalPaid && stake.totalPots() == 0 && stake.totalBurned() == burned,
            "wrong pot end"
        );
        for (uint256 i; i < count; ++i) {
            address miner = marketMiner(i);
            require(stake.free(miner) == expectedFree[i], "wrong miner debit in commitment order");
            position(job, miner, DispatStake.ExecutionPositionState.Retired, 0);
            require(market.locks(job, miner) == 0, "market retained lock");
        }
        require(market.getJob(job).status == DispatMarketplace.Status.Cancelled, "neutral result did not cancel");
        require(jury.getCase(job).isSettled && jury.reservations(job) == 0, "jury reservation survived");
        conservesVault();
    }

    function minerBalanceBeforeResolve(bytes32 job, address miner, uint256 rank, uint256 charge)
        private
        view
        returns (uint256)
    {
        uint256 locked = market.locks(job, miner);
        require(locked == market.stakeFor(job, rank) && locked > charge, "wrong committed miner lock");
        position(job, miner, DispatStake.ExecutionPositionState.Committed, locked);
        return stake.free(miner) + locked;
    }

    function deployFeeFreeMarket() private returns (DispatJury jury) {
        jury = new DispatJury();
        market = new Market(
            TREASURY,
            jury,
            Commission.Kind.PercentOfTotal,
            0,
            TIMEOUT_CHARGE_BPS,
            COMMITTER_SHARE_BPS,
            Admission.Timing({
                activationConfirmation: ACTIVATION_CONFIRMATION,
                commitmentInclusion: COMMITMENT_INCLUSION,
                quorumConfirmation: QUORUM_CONFIRMATION,
                originalLag: ORIGINAL_LAG,
                replacementInclusion: REPLACEMENT_INCLUSION,
                openingLead: OPENING_LEAD
            })
        );
        stake = market.stake();
        deposit(IDLE_JUROR, IDLE_JUROR_BOND);
        vm.prank(IDLE_JUROR);
        stake.setJurorBond(IDLE_JUROR_BOND);
    }

    function openConflictingJob(uint8 count, bool firstSilent, uint256 fee) private returns (bytes32 job) {
        MarketTypes.JobSpec memory jobSpec = spec(count, SHORTEST_LIFETIME);
        jobSpec.reward = 20 * fee;
        vm.prank(client);
        job = market.openJob{value: jobSpec.reward}(jobSpec);
        require(market.jurorFee(job) == fee && market.commissionValue() == 0, "wrong native fee fixture");

        // All miners enter before any commitment, so each needs the highest available rank lock.
        uint256 reserve = market.stakeFor(job, 0);
        warp(OPENING_LEAD);
        for (uint256 i; i < count; ++i) {
            address miner = marketMiner(count - 1 - i);
            require(reserve >= market.stakeFor(job, i), "rank zero does not cover the admission reserve");
            deposit(miner, reserve);
            claim(job, miner, false);
            activate(job, miner, readiness(INITIAL_GENERATION, OPENING_LEAD + 1, false));
        }
        warp(COMMIT_TICK);
        for (uint256 i; i < count; ++i) {
            address miner = marketMiner(i);
            bytes32 commitment = market.computeCommitment(job, miner, minerDigest(i), SALT);
            vm.prank(miner);
            market.commitResult(job, commitment);
        }
        warp(COMMIT_TICK + QUORUM_CONFIRMATION);
        // Reveal in reverse commitment order to distinguish the remainder priority.
        for (uint256 i = count; i > (firstSilent ? 1 : 0); --i) {
            address miner = marketMiner(i - 1);
            bytes32 digest = minerDigest(i - 1);
            vm.prank(miner);
            market.reveal(job, digest, SALT);
            Verification.Assignment memory row = market.getAssignment(job, miner);
            require(row.phase == Verification.Phase.Revealed && row.digest == digest, "missing miner reveal");
        }
        if (firstSilent) {
            address silent = marketMiner(0);
            vm.warp(market.getBondedAdmission(job, silent).revealCutoff);
            market.timeoutAssignment(job, silent);
        }
        (address[] memory active, address[] memory committed, bool closed) = market.getRound(job);
        require(closed && active.length == (firstSilent ? count - 1 : count), "wrong active roster");
        require(committed.length == count, "wrong commitment count");
        for (uint256 i; i < count; ++i) {
            require(committed[i] == marketMiner(i), "wrong immutable commitment order");
        }
        address observer = address(0x105);
        vm.prank(observer);
        market.escalate(job);
        require(market.getJob(job).status == DispatMarketplace.Status.Disputed, "disagreement did not open a jury");
        require(market.challengers(job) == address(0), "unexpected challenge principal");
    }

    function ruleWithoutMajorityOrAppeal(DispatJury jury, bytes32 job, uint256 fee, uint256 bond)
        private
        returns (DispatJury.Seat[] memory seats)
    {
        DispatJury.Case memory opened = jury.getCase(job);
        require(opened.phase == DispatJury.Phase.Seeding && opened.paid == bytes32(0), "wrong case kind");
        require(opened.round == 0 && opened.fee == fee, "wrong opening round");
        uint64 drawBlock = jury.getRound(job, 0).drawBlock;
        vm.roll(drawBlock + 1);
        juryVm.setBlockhash(drawBlock, SEED);
        jury.draw(job);
        for (uint256 i; i < PANEL_SIZE; ++i) {
            address account = juror(i);
            vm.prank(account);
            jury.claimSeat(job, 0);
        }
        vm.warp(jury.getRound(job, 0).claimEnd);
        jury.seatJury(job);
        seats = jury.getSeats(job, 0);
        require(seats.length == PANEL_SIZE, "full panel was not seated");
        for (uint256 i; i < seats.length; ++i) {
            require(seats[i].locked == bond, "seat did not lock full bond");
            bytes32 vote = jury.voteCommitment(job, 0, seats[i].juror, jurorDigest(i), SALT);
            address account = seats[i].juror;
            vm.prank(account);
            jury.commitVote(job, vote);
        }
        DispatJury.Round memory round = jury.getRound(job, 0);
        vm.warp(round.commitEnd);
        for (uint256 i; i < seats.length; ++i) {
            address account = seats[i].juror;
            vm.prank(account);
            jury.revealVote(job, jurorDigest(i), SALT);
        }
        vm.warp(round.revealEnd);
        jury.rule(job);
        DispatJury.Case memory ruled = jury.getCase(job);
        require(ruled.phase == DispatJury.Phase.Ruled && !ruled.hasMajority, "unexpected first-round majority");
        vm.warp(ruled.appealEnd);
        jury.close(job);
        DispatJury.Case memory finalCase = jury.getCase(job);
        require(finalCase.round == 0 && finalCase.appellant == address(0), "unexpected appeal");
        (bool isFinal, bool majority, bytes32 verdict, bool unseated, bool upheld) = jury.verdict(job);
        require(isFinal && !majority && verdict == bytes32(0) && !unseated && !upheld, "wrong neutral verdict");
    }

    function marketMiner(uint256 index) private pure returns (address) {
        return index == 0 ? SECOND_MINER : index == 1 ? FIRST_MINER : THIRD_MINER;
    }

    function minerDigest(uint256 index) private pure returns (bytes32) {
        return index == 0 ? DIGEST : index == 1 ? OTHER : THIRD;
    }

    function juror(uint256 index) private pure returns (address) {
        return address(uint160(0x3000 + index));
    }

    function jurorDigest(uint256 index) private pure returns (bytes32) {
        return keccak256(abi.encode("N6 disclosed verdict", index));
    }
}
