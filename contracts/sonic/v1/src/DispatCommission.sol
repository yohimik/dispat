// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

/// @notice The marketplace's commission: how the escrow's fee follows from a job's escrowed total. The deployer sets
/// the kind and its value once, through the marketplace's constructor; the escrow, the marketplace and the bonded
/// settlement library all compute with these functions, so they cannot disagree.
/// @dev PercentOfTotal takes `value` basis points of the total. ExtraRelative adds `value` basis points of what the
/// miners receive on top, which is `value / (10000 + value)` of the total. ExtraAbsolute adds `value` wei per paid
/// job. Every product is split as (x / d) * n + (x % d) * n / d, the floor of x * n / d without its overflow.
library DispatCommission {
    enum Kind {
        PercentOfTotal,
        ExtraRelative,
        ExtraAbsolute
    }

    error InvalidCommission();

    uint256 internal constant FULL_BPS = 10000;
    /// @dev 1000 % on top of the miners' amount; keeps (10000 + value) * value far inside uint256.
    uint256 internal constant MAXIMUM_RELATIVE_BPS = 100000;
    /// @dev Keeps value + MINIMUM_NET_WEI and the gross-up's products inside uint256.
    uint256 internal constant MAXIMUM_ABSOLUTE_WEI = type(uint128).max;
    /// @dev A bonded trio at the minimum stake multiple 5 covers a silent miner's charge only below 36 % of the
    /// total, and the published risk figures hold at 35 %: a bonded job above 35 % is refused.
    uint256 internal constant MAXIMUM_BONDED_BPS = 3500;
    /// @dev The smallest net a paid job may leave its miners at the largest carry: what 32 wei leaves at 35 %.
    uint256 internal constant MINIMUM_NET_WEI = 20;

    /// @notice Refuses a value its kind cannot take. A fee-free market is PercentOfTotal at zero; the extra kinds
    /// need a positive value.
    function validate(Kind kind, uint256 value) internal pure {
        if (kind == Kind.PercentOfTotal && value > FULL_BPS) revert InvalidCommission();
        if (kind == Kind.ExtraRelative && (value == 0 || value > MAXIMUM_RELATIVE_BPS)) revert InvalidCommission();
        if (kind == Kind.ExtraAbsolute && (value == 0 || value > MAXIMUM_ABSOLUTE_WEI)) revert InvalidCommission();
    }

    /// @dev The share of the total the rate kinds take, as numerator over denominator.
    function rate(Kind kind, uint256 value) internal pure returns (uint256 numerator, uint256 denominator) {
        return (value, kind == Kind.ExtraRelative ? FULL_BPS + value : FULL_BPS);
    }

    /// @notice The fee on `amount` with `carried` from earlier settled shards of the task, and the carry it leaves.
    /// The rate kinds carry the sub-wei fraction, so splitting a task never lowers its fee; the absolute kind charges
    /// its value per paid job and carries nothing.
    function feeOf(Kind kind, uint256 value, uint256 amount, uint256 carried)
        internal
        pure
        returns (uint256 fee, uint256 remainder)
    {
        if (kind == Kind.ExtraAbsolute) return (amount == 0 ? 0 : value, carried);
        (uint256 numerator, uint256 denominator) = rate(kind, value);
        uint256 fraction = (amount % denominator) * numerator + carried;
        fee = (amount / denominator) * numerator + fraction / denominator;
        remainder = fraction % denominator;
    }

    /// @notice What the miners share from `total` at the largest carry: the base of rank shares, stake locks and
    /// the net floor. For PercentOfTotal it is floor(total * (10000 - value) / 10000).
    function netOf(Kind kind, uint256 value, uint256 total) internal pure returns (uint256) {
        if (kind == Kind.ExtraAbsolute) return total > value ? total - value : 0;
        (uint256 numerator, uint256 denominator) = rate(kind, value);
        return mulDiv(total, denominator - numerator, denominator);
    }

    /// @notice `owed` net shares grossed up by the commission they would have carried in a payout of `total`.
    function grossOf(Kind kind, uint256 value, uint256 total, uint256 owed) internal pure returns (uint256) {
        if (kind == Kind.ExtraAbsolute) return owed + mulDiv(owed, value, total - value);
        (uint256 numerator, uint256 denominator) = rate(kind, value);
        return mulDiv(owed, denominator, denominator - numerator);
    }

    /// @notice A paid job must leave its miners at least MINIMUM_NET_WEI; for the absolute kind, the total covers
    /// the fee and that floor.
    function isPayable(Kind kind, uint256 value, uint256 total) internal pure returns (bool) {
        if (total == 0) return true;
        if (kind == Kind.ExtraAbsolute) return total >= value + MINIMUM_NET_WEI;
        return netOf(kind, value, total) >= MINIMUM_NET_WEI;
    }

    /// @notice Whether a bonded job of `total` would pay more than MAXIMUM_BONDED_BPS of it in commission. The rate
    /// kinds compare their rate, so rounding never refuses a job at exactly 35 %. The absolute kind compares its whole
    /// value with the floor of 35 % of the total, which is the same test without multiplying an unfunded total.
    function exceedsBondedCap(Kind kind, uint256 value, uint256 total) internal pure returns (bool) {
        if (kind == Kind.ExtraAbsolute) return value > mulDiv(total, MAXIMUM_BONDED_BPS, FULL_BPS);
        (uint256 numerator, uint256 denominator) = rate(kind, value);
        return numerator * FULL_BPS > MAXIMUM_BONDED_BPS * denominator;
    }

    /// @dev floor(x * n / d) without overflowing on x * n when n < d or x is large.
    function mulDiv(uint256 x, uint256 n, uint256 d) internal pure returns (uint256) {
        return (x / d) * n + (x % d) * n / d;
    }
}
