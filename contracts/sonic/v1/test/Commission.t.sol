// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatCommission as Commission} from "../src/DispatCommission.sol";
import {DispatEscrow as Escrow} from "../src/DispatEscrow.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {MarketTypes} from "../src/MarketTypes.sol";

interface CommissionVm {
    function deal(address account, uint256 balance) external;
    function expectRevert(bytes4 reason) external;
    function expectRevert() external;
    function assume(bool condition) external;
}

/// @dev The escrow's arithmetic before the commission kinds, kept only here: 35 % of the total with its carry,
/// and the ranked split of the net.
library LegacyEscrow {
    uint256 internal constant COMMISSION_BPS = 3500;
    uint256 internal constant FULL = 10000;

    function commissionFor(uint256 amount, uint256 carried) internal pure returns (uint256 fee, uint256 remainder) {
        uint256 fraction = (amount % FULL) * COMMISSION_BPS + carried;
        fee = (amount / FULL) * COMMISSION_BPS + fraction / FULL;
        remainder = fraction % FULL;
    }

    function rankShare(uint256 reward, uint256 matches, uint256 rank) internal pure returns (uint256) {
        uint256 bps = matches == 2 ? (rank == 0 ? 5500 : 4500) : (rank == 0 ? 4000 : rank == 1 ? 3500 : 2500);
        return (reward * 6500 / FULL) * bps / FULL;
    }

    function grossOf(uint256 owed) internal pure returns (uint256) {
        return owed * FULL / 6500;
    }
}

/// @dev Calls the library's internal functions from a test, so a revert can be expected.
contract CommissionHarness {
    function validate(Commission.Kind kind, uint256 value) external pure {
        Commission.validate(kind, value);
    }

    function feeOf(Commission.Kind kind, uint256 value, uint256 amount, uint256 carried)
        external
        pure
        returns (uint256, uint256)
    {
        return Commission.feeOf(kind, value, amount, carried);
    }

    function netOf(Commission.Kind kind, uint256 value, uint256 total) external pure returns (uint256) {
        return Commission.netOf(kind, value, total);
    }

    function grossOf(Commission.Kind kind, uint256 value, uint256 total, uint256 owed) external pure returns (uint256) {
        return Commission.grossOf(kind, value, total, owed);
    }
}

contract CommissionTest {
    CommissionVm private constant vm = CommissionVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    bytes32 private constant GROUP = "run/task";
    address private constant FIRST = address(0xA11CE);
    address private constant SECOND = address(0xB0B);
    address private constant THIRD = address(0xCAFE);
    address private constant TREASURY = address(0xFEE);
    uint256 private constant FULL = 10000;
    uint256 private constant DEFAULT_BPS = 3500;
    CommissionHarness private harness;
    uint256 private jobs;

    /// The escrow's marketplace hook.
    function funded(bytes32) external {}

    function setUp() public {
        harness = new CommissionHarness();
        vm.deal(address(this), type(uint128).max);
    }

    function escrowOf(Commission.Kind kind, uint256 value) private returns (Escrow) {
        return new Escrow(TREASURY, kind, value);
    }

    /// @dev Opens and settles one fully funded job of `total` in GROUP, paying `paid` of `slots` ranks.
    function settle(Escrow escrow, uint256 total, uint256 slots, uint256 paid) private {
        bytes32 job = bytes32(++jobs);
        escrow.open{value: total}(job, GROUP, total);
        escrow.settleShares(job, winners(paid), slots);
    }

    function credited(Escrow escrow) private view returns (uint256) {
        return escrow.credits(FIRST) + escrow.credits(SECOND) + escrow.credits(THIRD);
    }

    function testConstructorRefusesValuesItsKindCannotTake() public {
        vm.expectRevert(Commission.InvalidCommission.selector);
        escrowOf(Commission.Kind.PercentOfTotal, FULL + 1);
        vm.expectRevert(Commission.InvalidCommission.selector);
        escrowOf(Commission.Kind.ExtraRelative, 0);
        vm.expectRevert(Commission.InvalidCommission.selector);
        escrowOf(Commission.Kind.ExtraRelative, Commission.MAXIMUM_RELATIVE_BPS + 1);
        vm.expectRevert(Commission.InvalidCommission.selector);
        escrowOf(Commission.Kind.ExtraAbsolute, 0);
        vm.expectRevert(Commission.InvalidCommission.selector);
        escrowOf(Commission.Kind.ExtraAbsolute, uint256(type(uint128).max) + 1);
        vm.expectRevert(Commission.InvalidCommission.selector);
        escrowOf(Commission.Kind.ExtraAbsolute, type(uint256).max);
        DispatJury jury = new DispatJury();
        vm.expectRevert(Commission.InvalidCommission.selector);
        new Market(TREASURY, jury, Commission.Kind.ExtraRelative, 0);
        (bool success,) = address(harness).call(abi.encodeWithSelector(harness.validate.selector, uint256(3), 1));
        require(!success, "a kind outside the enum decodes");
        Escrow free = escrowOf(Commission.Kind.PercentOfTotal, 0);
        require(free.commissionKind() == Commission.Kind.PercentOfTotal && free.commissionValue() == 0, "fee-free");
        escrowOf(Commission.Kind.PercentOfTotal, FULL);
        escrowOf(Commission.Kind.ExtraRelative, Commission.MAXIMUM_RELATIVE_BPS);
        Escrow largest = escrowOf(Commission.Kind.ExtraAbsolute, type(uint128).max);
        require(largest.commissionKind() == Commission.Kind.ExtraAbsolute, "absolute kind kept");
    }

    function testPercentOfTotalPaysTodaysSplitToTheWei() public {
        Escrow escrow = escrowOf(Commission.Kind.PercentOfTotal, DEFAULT_BPS);
        settle(escrow, 1000, 2, 2);
        require(escrow.credits(TREASURY) == 350, "35 % of 1000");
        require(escrow.credits(FIRST) == 358 && escrow.credits(SECOND) == 292, "650 split 55/45");
        Escrow trio = escrowOf(Commission.Kind.PercentOfTotal, DEFAULT_BPS);
        settle(trio, 1000, 3, 3);
        require(trio.credits(FIRST) == 261 && trio.credits(SECOND) == 227 && trio.credits(THIRD) == 162, "40/35/25");
    }

    function testExtraRelativeAddsItsRateOnTopOfTheMinersAmount() public {
        // 10 % on top: 1000 for the miners escrows 1100, of which 100 is the fee.
        Escrow escrow = escrowOf(Commission.Kind.ExtraRelative, 1000);
        settle(escrow, 1100, 3, 3);
        require(escrow.credits(TREASURY) == 100, "10 % of 1000");
        require(escrow.credits(FIRST) == 400 && escrow.credits(SECOND) == 350 && escrow.credits(THIRD) == 250, "split");
        // 1003 for the miners escrows 1003 + ceil(100.3) = 1104: 100 to the fee with 4000/11000 carried, then 101.
        Escrow odd = escrowOf(Commission.Kind.ExtraRelative, 1000);
        settle(odd, 1104, 1, 1);
        require(odd.credits(TREASURY) == 100 && odd.credits(FIRST) == 1004, "carry zero leaves the miners a wei more");
        require(odd.commissionRemainder(GROUP) == 4000, "fraction carried");
        settle(odd, 1104, 1, 1);
        settle(odd, 1104, 1, 1);
        require(odd.credits(TREASURY) == 100 + 100 + 101, "the third shard pays the carried wei");
        require(odd.credits(FIRST) == 1004 + 1004 + 1003, "and its miner still gets the stated 1003");
    }

    function testExtraAbsoluteChargesItsAmountPerJobAndProRataOnAPartialPayout() public {
        Escrow escrow = escrowOf(Commission.Kind.ExtraAbsolute, 100);
        settle(escrow, 1100, 3, 3);
        require(escrow.credits(TREASURY) == 100, "100 per job");
        require(escrow.credits(FIRST) == 400 && escrow.credits(SECOND) == 350 && escrow.credits(THIRD) == 250, "split");
        Escrow shortfall = escrowOf(Commission.Kind.ExtraAbsolute, 100);
        bytes32 job = bytes32(++jobs);
        shortfall.open{value: 1100}(job, GROUP, 1100);
        shortfall.settleShares(job, winners(2), 3);
        require(shortfall.credits(TREASURY) == 75, "100 x 750 / 1000");
        (,, uint256 refunded,) = shortfall.pools(job);
        require(refunded == 275, "the unfilled share and its fee return");
        require(shortfall.commissionRemainder(GROUP) == 0, "the absolute kind carries nothing");
        Escrow unpaid = escrowOf(Commission.Kind.ExtraAbsolute, 100);
        settle(unpaid, 0, 1, 1);
        require(unpaid.credits(TREASURY) == 0 && unpaid.totalCredits() == 0, "an unpaid job pays no fee");
    }

    /// The fee, every credit and the refund make up what was escrowed, to the wei, for every kind, slot count,
    /// filled count and carry left by earlier shards.
    function testFuzzEveryKindConservesTheEscrowedTotal(
        uint8 kindSeed,
        uint32 valueSeed,
        uint96[3] memory totals,
        uint8 slotSeed,
        uint8 paidSeed
    ) public {
        (Commission.Kind kind, uint256 value) = kindOf(kindSeed, valueSeed);
        Escrow escrow = escrowOf(kind, value);
        uint256 slots = uint256(slotSeed) % 3 + 1;
        uint256 paid = uint256(paidSeed) % slots + 1;
        uint256 escrowed;
        uint256 refunded;
        for (uint256 i; i < totals.length; ++i) {
            uint256 total = payable_(kind, value, totals[i]);
            bytes32 job = bytes32(++jobs);
            escrow.open{value: total}(job, GROUP, total);
            escrow.settleShares(job, winners(paid), slots);
            (,, uint256 balance,) = escrow.pools(job);
            escrowed += total;
            refunded += balance;
        }
        require(escrow.credits(TREASURY) + credited(escrow) + refunded == escrowed, "lost or created wei");
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "unbalanced escrow");
    }

    /// A client stating R under the relative kind escrows R + ceil(R q / 10000): the miners get at least R and the
    /// fee is at most ceil(R q / 10000), whatever an earlier shard carried. Under the absolute kind the miners get
    /// exactly R and the fee is exactly A.
    function testFuzzMinersNeverGetLessThanStatedAndTheFeeNeverMore(
        uint32 rateSeed,
        uint96 firstMiners,
        uint96 miners,
        uint96 fee
    ) public {
        uint256 q = uint256(rateSeed) % Commission.MAXIMUM_RELATIVE_BPS + 1;
        Escrow relative = escrowOf(Commission.Kind.ExtraRelative, q);
        settle(relative, relativeTotal(uint256(firstMiners) + 32, q), 1, 1);
        uint256 before = relative.credits(FIRST);
        uint256 treasury = relative.credits(TREASURY);
        uint256 stated = uint256(miners) + 32;
        settle(relative, relativeTotal(stated, q), 1, 1);
        require(relative.credits(FIRST) - before >= stated, "miners short of the stated amount");
        require(relative.credits(TREASURY) - treasury <= ceilDiv(stated * q, FULL), "fee above its stated rate");
        uint256 a = uint256(fee) + 1;
        Escrow absolute = escrowOf(Commission.Kind.ExtraAbsolute, a);
        settle(absolute, stated + a, 2, 2);
        require(credited(absolute) == stated && absolute.credits(TREASURY) == a, "absolute fee is exactly A");
    }

    /// The default kind at 3500 pays what the escrow paid before the kinds, shard after shard of one task, carry
    /// included.
    function testFuzzDefaultKindEqualsTheOldEscrow(uint96[4] memory totals, uint8 slotSeed, uint8 paidSeed) public {
        Escrow escrow = escrowOf(Commission.Kind.PercentOfTotal, DEFAULT_BPS);
        uint256 slots = uint256(slotSeed) % 3 + 1;
        uint256 carried;
        uint256 treasury;
        for (uint256 i; i < totals.length; ++i) {
            uint256 total = totals[i] < 32 ? 0 : totals[i];
            uint256 paid = (uint256(paidSeed) + i) % slots + 1;
            (uint256 fee, uint256 remainder) = LegacyEscrow.commissionFor(total, carried);
            uint256 net = total - fee;
            uint256[3] memory shares = legacyAward(net, slots);
            uint256 unfilled;
            for (uint256 rank = paid; rank < slots; ++rank) {
                unfilled += shares[rank];
            }
            if (unfilled == 0) carried = remainder;
            else fee = fee * (net - unfilled) / net;
            treasury += fee;
            uint256 first = escrow.credits(FIRST);
            settle(escrow, total, slots, paid);
            require(escrow.credits(FIRST) - first == shares[0], "first rank differs from the old escrow");
            require(escrow.credits(TREASURY) == treasury, "fee differs from the old escrow");
            require(escrow.commissionRemainder(GROUP) == carried, "carry differs from the old escrow");
        }
    }

    /// The default kind's lock base and gross-up equal the old marketplace's and settlement library's.
    function testFuzzDefaultKindLocksAndGrossUpEqualTheOldContracts(uint96 reward, uint96 owed, uint8 rankSeed) public {
        Commission.Kind kind = Commission.Kind.PercentOfTotal;
        uint256 net = harness.netOf(kind, DEFAULT_BPS, reward);
        uint256 matches = uint256(rankSeed) % 2 + 2;
        uint256 rank = uint256(rankSeed) % matches;
        uint256 bps = matches == 2 ? (rank == 0 ? 5500 : 4500) : (rank == 0 ? 4000 : rank == 1 ? 3500 : 2500);
        require(net * bps / FULL == LegacyEscrow.rankShare(reward, matches, rank), "rank share differs");
        require(harness.grossOf(kind, DEFAULT_BPS, reward, owed) == LegacyEscrow.grossOf(owed), "gross-up differs");
    }

    /// Splitting a task into shards never lowers its fee under the rate kinds.
    function testFuzzShardsOfATaskPayTheFeeOfTheirSum(uint32 rateSeed, uint64[3] memory totals) public {
        uint256 q = uint256(rateSeed) % Commission.MAXIMUM_RELATIVE_BPS + 1;
        Escrow escrow = escrowOf(Commission.Kind.ExtraRelative, q);
        uint256 sum;
        for (uint256 i; i < totals.length; ++i) {
            uint256 total = uint256(totals[i]) + 64;
            settle(escrow, total, 1, 1);
            sum += total;
        }
        require(escrow.credits(TREASURY) == sum * q / (FULL + q), "shards lowered the fee");
    }

    /// The default kind's fee, carry, net and gross-up equal the old arithmetic over 20000 pseudo-random totals of
    /// every magnitude, each with the carry the one before it left.
    function testDefaultKindEqualsTheOldArithmeticOnAWideSample() public view {
        Commission.Kind kind = Commission.Kind.PercentOfTotal;
        uint256 carried;
        uint256 seed = uint256(keccak256("commission"));
        for (uint256 i; i < 20000; ++i) {
            seed = uint256(keccak256(abi.encode(seed)));
            uint256 total = seed >> (seed % 200 + 56);
            (uint256 fee, uint256 remainder) = harness.feeOf(kind, DEFAULT_BPS, total, carried);
            (uint256 oldFee, uint256 oldRemainder) = LegacyEscrow.commissionFor(total, carried);
            require(fee == oldFee && remainder == oldRemainder, "fee or carry differs from the old escrow");
            require(harness.netOf(kind, DEFAULT_BPS, total) == total * 6500 / FULL, "net differs");
            uint256 owed = total >> 8;
            require(harness.grossOf(kind, DEFAULT_BPS, total, owed) == LegacyEscrow.grossOf(owed), "gross-up differs");
            carried = remainder;
        }
    }

    function testMarketplaceRefusesANetBelowTheFloorAndBondedJobsAboveTheCap() public {
        Market absolute = new Market(TREASURY, new DispatJury(), Commission.Kind.ExtraAbsolute, 1 ether);
        MarketTypes.JobSpec memory job = spec(1 ether + 19, false);
        vm.expectRevert(Market.InvalidJob.selector);
        absolute.openJob(job);
        job.reward = 1 ether + 20;
        absolute.openJob(job);
        job = spec(0, false);
        absolute.openJob(job);
        // 35 % of the total is the bonded cap: 1 S on top of 1.86 S is 34.97 %; on top of 1.85 S it is 35.09 %.
        MarketTypes.JobSpec memory bonded = spec(2.86 ether, true);
        absolute.openJob(bonded);
        // An unfunded offer of any size is checked without overflowing.
        absolute.openJob(spec(type(uint256).max, true));
        Market steep = new Market(TREASURY, new DispatJury(), Commission.Kind.ExtraAbsolute, 1.01 ether);
        bonded.task = keccak256("other");
        vm.expectRevert(Market.InvalidJob.selector);
        steep.openJob(bonded);
        Market relative = new Market(TREASURY, new DispatJury(), Commission.Kind.ExtraRelative, 5384);
        relative.openJob(spec(2 ether, true));
        Market above = new Market(TREASURY, new DispatJury(), Commission.Kind.ExtraRelative, 5385);
        vm.expectRevert(Market.InvalidJob.selector);
        above.openJob(spec(2 ether, true));
        above.openJob(spec(2 ether, false));
        Market percent = new Market(TREASURY, new DispatJury(), Commission.Kind.PercentOfTotal, 3501);
        vm.expectRevert(Market.InvalidJob.selector);
        percent.openJob(spec(2 ether, true));
        // At 50 % of the total 32 wei leaves 16 for the miners, below the 20-wei floor; 40 wei leaves 20.
        Market half = new Market(TREASURY, new DispatJury(), Commission.Kind.PercentOfTotal, 5000);
        vm.expectRevert(Market.InvalidJob.selector);
        half.openJob(spec(32, false));
        half.openJob(spec(40, false));
        Market standard = new Market(TREASURY, new DispatJury(), Commission.Kind.PercentOfTotal, DEFAULT_BPS);
        standard.openJob(spec(32, false));
        standard.openJob(spec(2 ether + 1, true));
    }

    function testDefaultKindAtTheSmallestPaidRewardStillOpens() public {
        Market standard = new Market(TREASURY, new DispatJury(), Commission.Kind.PercentOfTotal, DEFAULT_BPS);
        require(harness.netOf(Commission.Kind.PercentOfTotal, DEFAULT_BPS, 32) == Commission.MINIMUM_NET_WEI, "floor");
        standard.openJob(spec(32, false));
    }

    /// @dev An unfunded job: validation runs, no juror bond is reserved.
    function spec(uint256 reward, bool bonded) private view returns (MarketTypes.JobSpec memory job) {
        job = MarketTypes.JobSpec(
            keccak256(abi.encode("run", reward, bonded)),
            keccak256("build"),
            0,
            1,
            keccak256("recipe"),
            keccak256("policy"),
            60,
            uint64(block.timestamp + 1 hours),
            0,
            bonded ? 2 : 1,
            bonded ? 2 : 1,
            reward,
            bonded,
            bonded ? 9 : 0,
            bonded ? 1 hours : 0,
            bonded ? 15 minutes : 0
        );
    }

    function kindOf(uint8 kindSeed, uint32 valueSeed) private pure returns (Commission.Kind, uint256) {
        uint256 kind = uint256(kindSeed) % 3;
        if (kind == 0) return (Commission.Kind.PercentOfTotal, uint256(valueSeed) % (FULL + 1));
        if (kind == 1) {
            return (Commission.Kind.ExtraRelative, uint256(valueSeed) % Commission.MAXIMUM_RELATIVE_BPS + 1);
        }
        return (Commission.Kind.ExtraAbsolute, uint256(valueSeed) + 1);
    }

    /// @dev A total the marketplace would accept: zero, or one that leaves its miners the net floor.
    function payable_(Commission.Kind kind, uint256 value, uint96 seed) private pure returns (uint256) {
        if (seed % 7 == 0 || kind == Commission.Kind.PercentOfTotal && value == FULL) return 0;
        uint256 total = uint256(seed) + 32;
        if (kind == Commission.Kind.ExtraAbsolute) return total + value;
        while (Commission.netOf(kind, value, total) < Commission.MINIMUM_NET_WEI) {
            total *= 2;
        }
        return total;
    }

    function relativeTotal(uint256 miners, uint256 q) private pure returns (uint256) {
        return miners + ceilDiv(miners * q, FULL);
    }

    function ceilDiv(uint256 x, uint256 d) private pure returns (uint256) {
        return (x + d - 1) / d;
    }

    function legacyAward(uint256 net, uint256 slots) private pure returns (uint256[3] memory shares) {
        uint256 second = slots == 2 ? net * 4500 / FULL : slots == 3 ? net * 3500 / FULL : 0;
        uint256 third = slots == 3 ? net * 2500 / FULL : 0;
        shares = [net - second - third, second, third];
    }

    function winners(uint256 count) private pure returns (address[] memory ranked) {
        ranked = new address[](count);
        ranked[0] = FIRST;
        if (count >= 2) ranked[1] = SECOND;
        if (count == 3) ranked[2] = THIRD;
    }
}

/// Opens, settles, cancels and withdraws jobs of one commission kind in any order, with any slot and payee count.
contract CommissionActions {
    bytes32 private constant GROUP = "run/task";
    address private constant TREASURY = address(0xFEE);
    uint256 private constant FULL = 10000;
    Escrow public immutable escrow;
    Commission.Kind private immutable kind;
    uint256 private immutable value;
    bytes32[] private pending;
    uint256 private opened;
    uint256 private deposited;
    uint256 private withdrawn;
    /// @dev The most the treasury may take: per settled job, the stated fee on what was paid, plus a wei of carry.
    uint256 private allowedFee;

    constructor(Commission.Kind commissionKind, uint256 commissionValue) {
        kind = commissionKind;
        value = commissionValue;
        escrow = new Escrow(TREASURY, commissionKind, commissionValue);
    }

    /// The marketplace's hook.
    function funded(bytes32) external {}

    receive() external payable {}

    function fund(uint64 seed) external {
        uint256 amount = seed % 5 == 0 ? 0 : uint256(seed) + 32;
        if (kind == Commission.Kind.ExtraAbsolute && amount != 0) amount += value;
        if (!Commission.isPayable(kind, value, amount)) return;
        bytes32 job = bytes32(++opened);
        pending.push(job);
        deposited += amount;
        escrow.open{value: amount}(job, GROUP, amount);
    }

    function finalize(uint256 seed, uint8 slotSeed, uint8 paidSeed, bool cancel) external {
        if (pending.length == 0) return;
        uint256 index = seed % pending.length;
        bytes32 job = pending[index];
        pending[index] = pending[pending.length - 1];
        pending.pop();
        (,, uint256 balance,) = escrow.pools(job);
        if (cancel) {
            escrow.cancel(job);
            refund(job, balance);
            return;
        }
        uint256 slots = uint256(slotSeed) % 3 + 1;
        uint256 paid = uint256(paidSeed) % slots + 1;
        address[] memory ranked = new address[](paid);
        ranked[0] = address(this);
        for (uint256 i = 1; i < paid; ++i) {
            ranked[i] = address(uint160(0x1000 + i));
        }
        uint256 treasury = escrow.credits(TREASURY);
        escrow.settleShares(job, ranked, slots);
        (,, uint256 unpaid,) = escrow.pools(job);
        refund(job, unpaid);
        uint256 fee = escrow.credits(TREASURY) - treasury;
        uint256 settled = balance - unpaid;
        allowedFee += kind == Commission.Kind.ExtraAbsolute
            ? (balance == 0 ? 0 : value)
            : settled * value / (kind == Commission.Kind.ExtraRelative ? FULL + value : FULL) + 1;
    }

    /// @dev A refund credits this handler in the escrow; withdraw takes it out with the first rank's pay.
    function refund(bytes32 job, uint256 amount) private {
        if (amount != 0) escrow.refund(job);
    }

    function withdraw() external {
        uint256 amount = escrow.credits(address(this));
        if (amount == 0) return;
        withdrawn += amount;
        escrow.withdraw(payable(address(this)));
    }

    function checkAccounting() external view {
        require(address(escrow).balance + withdrawn == deposited, "lost deposit");
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "unbalanced escrow");
        require(escrow.credits(TREASURY) <= allowedFee, "the treasury took more than the stated fees");
    }
}

/// @dev The invariant suites share this body; each deploys the handler for one kind.
abstract contract CommissionInvariantBase {
    CommissionVm private constant vm = CommissionVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    CommissionActions private actions;

    function kind() internal pure virtual returns (Commission.Kind, uint256);

    function setUp() public {
        (Commission.Kind commissionKind, uint256 value) = kind();
        actions = new CommissionActions(commissionKind, value);
        vm.deal(address(actions), type(uint128).max);
    }

    function targetContracts() external view returns (address[] memory targets) {
        targets = new address[](1);
        targets[0] = address(actions);
    }

    function invariantEscrowConservesFundsAndChargesNoMoreThanStated() public view {
        actions.checkAccounting();
    }
}

contract PercentOfTotalInvariantTest is CommissionInvariantBase {
    function kind() internal pure override returns (Commission.Kind, uint256) {
        return (Commission.Kind.PercentOfTotal, 3500);
    }
}

contract ExtraRelativeInvariantTest is CommissionInvariantBase {
    function kind() internal pure override returns (Commission.Kind, uint256) {
        return (Commission.Kind.ExtraRelative, 1234);
    }
}

contract ExtraAbsoluteInvariantTest is CommissionInvariantBase {
    function kind() internal pure override returns (Commission.Kind, uint256) {
        return (Commission.Kind.ExtraAbsolute, 0.01 ether);
    }
}
