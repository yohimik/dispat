// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatCommission} from "../src/DispatCommission.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {BondedBase} from "./BondedBase.sol";

struct AccountingLog {
    bytes32[] topics;
    bytes data;
    address emitter;
}

interface AccountingVm {
    function recordLogs() external;
    function getRecordedLogs() external returns (AccountingLog[] memory);
}

contract AccountingEventsTest is BondedBase {
    AccountingVm private constant logs = AccountingVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    uint256 private constant REWARD = 2 ether;
    uint256 private constant EXCESS = 0.5 ether;
    uint256 private constant SEAT_LOCK = 1.1 ether;
    bytes32 private constant FUNDED = keccak256("Funded(bytes32,address,uint256)");
    bytes32 private constant EXCESS_FUNDING = keccak256("ExcessFundingCredited(bytes32,address,uint256)");
    bytes32 private constant TREASURY_CREDIT = keccak256("TreasuryCredited(address,address,uint256)");
    bytes32 private constant JURY_SET = keccak256("JurySet(address,address)");
    bytes32 private constant ATTACHED = keccak256("Attached(address,address)");
    bytes32 private constant SEAT_LOCKED = keccak256("SeatLocked(address,uint256)");
    bytes32 private constant SEAT_UNLOCKED = keccak256("SeatUnlocked(address,uint256)");
    bytes32 private constant SEAT_EVICTED = keccak256("SeatEvicted(bytes32,uint8,address,bytes32,uint256)");
    bytes32 private constant SLASHED = keccak256("Slashed(address,bytes32,uint256)");

    function setUp() public {
        deploy();
        fundStake(MINER_A, 20 ether);
        fundStake(MINER_B, 20 ether);
    }

    function testFundingLogsRebuildTheDepositAndExcessCredit() public {
        bytes32 id = market.openJob(bondedSpec(REWARD, 2, 9, 10 minutes, 1 days, 1 hours));
        vm.deal(OUTSIDER, REWARD + EXCESS);
        logs.recordLogs();
        vm.prank(OUTSIDER);
        escrow.fund{value: REWARD + EXCESS}(id);
        AccountingLog[] memory recorded = logs.getRecordedLogs();
        uint256 funded = fundingAmount(onlyLog(recorded, address(escrow), FUNDED), id, OUTSIDER);
        uint256 excess = fundingAmount(onlyLog(recorded, address(escrow), EXCESS_FUNDING), id, OUTSIDER);
        require(funded == REWARD && escrow.contributions(id, OUTSIDER) == funded, "funded contribution");
        require(excess == EXCESS && escrow.credits(OUTSIDER) == excess, "excess credit");
        require(funded + excess == address(escrow).balance, "deposit and credit account for the balance");
    }

    function testRejectedFundingLeavesNoExcessCredit() public {
        dropIdleReserve();
        bytes32 id = market.openJob(bondedSpec(REWARD, 2, 9, 10 minutes, 1 days, 1 hours));
        vm.deal(OUTSIDER, REWARD + EXCESS);
        logs.recordLogs();
        vm.expectRevert(DispatJury.ShallowPool.selector);
        vm.prank(OUTSIDER);
        escrow.fund{value: REWARD + EXCESS}(id);
        require(escrow.contributions(id, OUTSIDER) == 0 && escrow.credits(OUTSIDER) == 0, "credit rolled back");
        require(address(escrow).balance == 0, "failed payment rolled back");
        require(countLogs(logs.getRecordedLogs(), address(escrow), EXCESS_FUNDING) == 0, "no excess credit log");
    }

    function testVaultPaymentLogRebuildsTheTreasuryCredit() public {
        bytes32 id = openBonded(REWARD, 2, 9);
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, TRUE_DIGEST);
        commit(id, MINER_B, TRUE_DIGEST);
        reveal(id, MINER_A, TRUE_DIGEST);
        vm.warp(time() + market.getJob(id).spec.disclosureWindow);
        market.timeoutAssignment(id, MINER_B);
        require(market.getJob(id).status == Market.Status.Silenced);
        vm.warp(market.disclosedAt(id) + market.getJob(id).spec.challengeWindow);
        logs.recordLogs();
        market.finalize(id);
        AccountingLog memory paid = onlyLog(logs.getRecordedLogs(), address(escrow), TREASURY_CREDIT);
        require(paid.topics.length == 3 && paid.topics[1] == topic(TREASURY) && paid.topics[2] == topic(address(stake)));
        uint256 credit = abi.decode(paid.data, (uint256));
        require(credit == 0.385 ether && escrow.credits(TREASURY) == credit, "vault paid the treasury commission");
    }

    function testAttachmentEventsAgreeWithViewsAndCannotRepeat() public {
        logs.recordLogs();
        DispatJury nextJury = new DispatJury();
        Market nextMarket = new Market(TREASURY, nextJury, DispatCommission.Kind.PercentOfTotal, 3500);
        DispatStake nextStake = nextMarket.stake();
        AccountingLog[] memory recorded = logs.getRecordedLogs();
        AccountingLog memory attached = onlyLog(recorded, address(nextJury), ATTACHED);
        require(attached.topics.length == 3 && attached.data.length == 0);
        require(attached.topics[1] == topic(nextJury.marketplace()) && attached.topics[2] == topic(address(nextStake)));
        require(address(nextJury.stake()) == address(nextStake) && nextJury.marketplace() == address(nextMarket));
        AccountingLog memory wired = onlyLog(recorded, address(nextStake), JURY_SET);
        require(wired.topics.length == 3 && wired.data.length == 0);
        require(wired.topics[1] == topic(nextStake.marketplace()) && wired.topics[2] == topic(nextStake.jury()));
        require(nextStake.jury() == address(nextJury) && nextStake.marketplace() == address(nextMarket));

        logs.recordLogs();
        vm.expectRevert(DispatJury.Unauthorized.selector);
        nextJury.attach(nextStake);
        vm.expectRevert(DispatStake.Unauthorized.selector);
        vm.prank(address(nextMarket));
        nextStake.setJury(address(nextJury));
        require(logs.getRecordedLogs().length == 0, "no log for repeated wiring");
    }

    function testEvictionReplacesTheHighestSeatAndUnlocksItOnce() public {
        uint256 size = jury.JURY_SIZE();
        addHonestJurors(size + 1, SEAT_LOCK);
        bytes32 id = openChallenge();
        address lowest = pool[0];
        address highest = pool[0];
        for (uint256 i = 1; i < pool.length; ++i) {
            bytes32 key = jury.ticketKey(id, 0, pool[i], 0);
            if (key < jury.ticketKey(id, 0, lowest, 0)) lowest = pool[i];
            if (key > jury.ticketKey(id, 0, highest, 0)) highest = pool[i];
        }
        logs.recordLogs();
        for (uint256 i; i < pool.length; ++i) {
            if (pool[i] != lowest) takeSeat(id, pool[i]);
        }
        takeSeat(id, lowest);
        AccountingLog[] memory recorded = logs.getRecordedLogs();
        AccountingLog memory evicted = onlyLog(recorded, address(jury), SEAT_EVICTED);
        require(evicted.topics.length == 4 && evicted.topics[1] == id && evicted.topics[2] == bytes32(0));
        require(evicted.topics[3] == topic(highest), "the highest key was evicted");
        (bytes32 evictedKey, uint256 amount) = abi.decode(evicted.data, (bytes32, uint256));
        require(evictedKey == jury.ticketKey(id, 0, highest, 0) && amount == SEAT_LOCK, "the displaced seat and lock");
        require(!jury.isSeated(id, 0, highest) && jury.isSeated(id, 0, lowest), "seat changed hands");
        checkSeatReplay(recorded, size + 1, 1);

        logs.recordLogs();
        vm.expectRevert(DispatJury.InvalidTicket.selector);
        takeSeat(id, highest);
        require(logs.getRecordedLogs().length == 0, "no events from the rejected claim");
    }

    function testUnseatedRoundUnlocksEachClaimOnce() public {
        uint256 claimCount = 2;
        addHonestJurors(claimCount, SEAT_LOCK);
        bytes32 id = openChallenge();
        logs.recordLogs();
        for (uint256 i; i < claimCount; ++i) {
            takeSeat(id, pool[i]);
        }
        closeClaims(id, 0);
        resolveUnseated(id);
        require(jury.getSeats(id, 0).length == 0, "round was unseated");
        AccountingLog[] memory recorded = logs.getRecordedLogs();
        checkSeatReplay(recorded, claimCount, claimCount);
        require(countLogs(recorded, address(jury), SEAT_EVICTED) == 0, "unseating is not an eviction");
    }

    function testSettledRoundUnlocksBothPaidAndSlashedSeatsOnce() public {
        uint256 size = jury.JURY_SIZE();
        addHonestJurors(size, SEAT_LOCK);
        bytes32 id = openChallenge();
        logs.recordLogs();
        for (uint256 i; i < size; ++i) {
            takeSeat(id, pool[i]);
        }
        closeClaims(id, 0);
        bytes32[] memory votes = uniform(size, TRUE_DIGEST);
        votes[0] = bytes32(0);
        address absent = jury.getSeats(id, 0)[0].juror;
        voteAndRule(id, 0, votes);
        closeAndResolve(id);
        AccountingLog[] memory recorded = logs.getRecordedLogs();
        checkSeatReplay(recorded, size, size);
        AccountingLog memory slashed = onlyLog(recorded, address(stake), SLASHED);
        require(slashed.topics[1] == topic(absent) && slashed.topics[2] == id);
        require(abi.decode(slashed.data, (uint256)) == 3 * market.jurorFee(id), "absence charge accounted separately");
        require(countLogs(recorded, address(jury), SEAT_EVICTED) == 0, "settlement is not an eviction");
    }

    function openChallenge() private returns (bytes32 id) {
        id = openBonded(REWARD, 2, 9);
        pair(id, TRUE_DIGEST, TRUE_DIGEST);
        market.accept(id, TRUE_DIGEST);
        challenge(id);
        drawSeed(id, keccak256("accounting-event fixture seed"));
    }

    function takeSeat(bytes32 id, address juror) private {
        vm.prank(juror);
        jury.claimSeat(id, 0);
    }

    function checkSeatReplay(AccountingLog[] memory recorded, uint256 expectedLocks, uint256 expectedUnlocks)
        private
        view
    {
        uint256 locked;
        uint256 unlocked;
        for (uint256 i; i < pool.length; ++i) {
            uint256 balance;
            for (uint256 j; j < recorded.length; ++j) {
                AccountingLog memory entry = recorded[j];
                if (entry.emitter != address(stake) || entry.topics.length != 2 || entry.topics[1] != topic(pool[i])) {
                    continue;
                }
                if (entry.topics[0] == SEAT_LOCKED) {
                    balance += abi.decode(entry.data, (uint256));
                    ++locked;
                } else if (entry.topics[0] == SEAT_UNLOCKED) {
                    balance -= abi.decode(entry.data, (uint256));
                    ++unlocked;
                }
            }
            require(balance == stake.seatLocked(pool[i]), "log replay agrees with the vault's seat balance");
        }
        require(locked == expectedLocks && unlocked == expectedUnlocks, "each lock and release logged exactly once");
    }

    function fundingAmount(AccountingLog memory entry, bytes32 id, address sponsor) private pure returns (uint256) {
        require(entry.topics.length == 3 && entry.topics[1] == id && entry.topics[2] == topic(sponsor));
        return abi.decode(entry.data, (uint256));
    }

    function onlyLog(AccountingLog[] memory recorded, address emitter, bytes32 signature)
        private
        pure
        returns (AccountingLog memory found)
    {
        uint256 seen;
        for (uint256 i; i < recorded.length; ++i) {
            if (recorded[i].emitter == emitter && recorded[i].topics[0] == signature) {
                found = recorded[i];
                ++seen;
            }
        }
        require(seen == 1, "expected exactly one matching event");
    }

    function countLogs(AccountingLog[] memory recorded, address emitter, bytes32 signature)
        private
        pure
        returns (uint256 count)
    {
        for (uint256 i; i < recorded.length; ++i) {
            if (recorded[i].emitter == emitter && recorded[i].topics[0] == signature) ++count;
        }
    }

    function topic(address account) private pure returns (bytes32) {
        return bytes32(uint256(uint160(account)));
    }
}
