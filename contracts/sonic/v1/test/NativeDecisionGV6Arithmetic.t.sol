// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatBondedSettlement as Settlement} from "../src/DispatBondedSettlement.sol";
import {DispatCommission as Commission} from "../src/DispatCommission.sol";
import {MarketTypes} from "../src/MarketTypes.sol";

contract NativeDecisionGV6ArithmeticTest {
    MarketTypes.JobSpec private sensitivity;

    function testV6PercentOfTotalCollateralTableAtBothPrecisions() external pure {
        assertPercentTable(1e6);
        assertPercentTable(1e18);
    }

    function testV6RelativeCollateralTableAtBothPrecisions() external pure {
        assertRelativeTable(1e6, 2_496_100);
        assertRelativeTable(1e18, 2_496_099_843_993_759_754);
    }

    function testV6FixedCollateralTableAtBothPrecisions() external pure {
        assertFixedTable(1e6);
        assertFixedTable(1e18);
    }

    function testV6FourDecisiveDebitAndLockControls() external pure {
        assertOneBaseUnitControls(1e6);
        assertOneBaseUnitControls(1e18);
    }

    function testV6CarryEndpointsEachHaveAOneUnitCounterexample() external pure {
        assertCarryEndpoints(1e6);
        assertCarryEndpoints(1e18);
    }

    function testV6OutsideCapRankOrderCanInvertByOneBaseUnit() external {
        assertInversion(1e6);
        assertInversion(1e18);
    }

    function assertPercentTable(uint256 unit) private pure {
        Commission.Kind kind = Commission.Kind.PercentOfTotal;
        assertExtra(kind, 3_333, unit, 3, 0);
        assertExtra(kind, 3_334, unit, 3, 10_000 * (unit / 1e6));
        assertExtra(kind, 3_500, unit, 2, 0);
        assertExtra(kind, 3_500, unit, 3, 5 * unit / 2);
        assertExtra(kind, 4_444, unit, 2, 0);
        require(extra(kind, 4_445, unit, 2) > 0, "first pair rate did not bind");
        assertHalfRate(kind, 5_000, unit);
    }

    function assertRelativeTable(uint256 unit, uint256 atCap) private pure {
        Commission.Kind kind = Commission.Kind.ExtraRelative;
        assertExtra(kind, 4_999, unit, 3, 0);
        assertExtra(kind, 5_000, unit, 3, 4);
        assertExtra(kind, 5_384, unit, 2, 0);
        assertExtra(kind, 5_384, unit, 3, atCap);
        assertExtra(kind, 7_999, unit, 2, 0);
        require(extra(kind, 8_000, unit, 2) > 0, "first pair rate did not bind");
        assertHalfRate(kind, 10_000, unit);
    }

    function assertFixedTable(uint256 unit) private pure {
        Commission.Kind kind = Commission.Kind.ExtraAbsolute;
        uint256 firstFee = 100 * unit / 3;
        assertExtra(kind, firstFee - 1, unit, 3, 0);
        assertExtra(kind, firstFee, unit, 3, 4);
        assertExtra(kind, 35 * unit, unit, 2, 0);
        assertExtra(kind, 35 * unit, unit, 3, 5 * unit / 2);
        assertExtra(kind, 4_444 * unit / 100, unit, 2, 0);
        require(extra(kind, 4_445 * unit / 100, unit, 2) > 0, "first pair fee did not bind");
        assertHalfRate(kind, 50 * unit, unit);
    }

    function assertHalfRate(Commission.Kind kind, uint256 fee, uint256 unit) private pure {
        assertExtra(kind, fee, unit, 2, 10 * unit);
        assertExtra(kind, fee, unit, 3, 25 * unit);
    }

    function assertExtra(Commission.Kind kind, uint256 fee, uint256 unit, uint8 matches, uint256 expected)
        private
        pure
    {
        require(extra(kind, fee, unit, matches) == expected, "wrong collateral increase");
    }

    function extra(Commission.Kind kind, uint256 fee, uint256 unit, uint8 matches) private pure returns (uint256) {
        Settlement.MarketTypesShare memory spec = Settlement.MarketTypesShare(matches, 100 * unit, kind, fee);
        uint8 multiple = matches == 2 ? 3 : 5;
        uint256[3] memory locks = Settlement.nativeLocks(spec, multiple);
        uint256 last = uint256(matches) - 1;
        uint256 net = Commission.netOf(kind, fee, spec.reward);
        require(locks[0] == multiple * (net * (matches == 2 ? 5_500 : 4_000) / 10_000), "early rank changed");
        if (matches == 3) require(locks[1] == multiple * (net * 3_500 / 10_000), "second rank changed");
        return locks[last] - multiple * (net * (matches == 2 ? 4_500 : 2_500) / 10_000);
    }

    function assertOneBaseUnitControls(uint256 unit) private pure {
        Settlement.MarketTypesShare memory spec =
            Settlement.MarketTypesShare(3, 100 * unit, Commission.Kind.PercentOfTotal, 3_500);
        uint256 award = Settlement.ordinaryAwards(spec, 0)[2];
        uint256 lock = Settlement.nativeLocks(spec, 5)[2];
        uint256 originalDebit = 80 * unit;
        uint256 originalLock = 325 * unit / 4;
        uint256 debit = Settlement.nativeDebit(spec.reward, award, originalDebit);
        uint256 threshold = 335 * unit / 4;
        require(award == 65 * unit / 4 && lock == threshold && debit == threshold, "wrong G threshold");
        require(gain(spec.reward, award, originalDebit, lock) == 15 * unit / 4, "old debit control");
        require(gain(spec.reward, award, debit, originalLock) == 5 * unit / 2, "old lock control");
        require(gain(spec.reward, award, debit - 1, lock) == 1, "debit one-unit control");
        require(gain(spec.reward, award, debit, lock - 1) == 1, "lock one-unit control");
        require(gain(spec.reward, award, debit, lock) == 0, "new rule leaves a gain");
        require(Settlement.nativeDebit(spec.reward, award, threshold + 1) == threshold + 1, "lost larger B debit");
    }

    function assertCarryEndpoints(uint256 unit) private pure {
        Settlement.MarketTypesShare memory spec =
            Settlement.MarketTypesShare(3, 100 * unit + 29, Commission.Kind.PercentOfTotal, 3_333);
        uint256 rankOneAtZero = Settlement.ordinaryAwards(spec, 0)[0];
        uint256 rankOneAtMax = Settlement.ordinaryAwards(spec, 9_999)[0];
        require(rankOneAtZero == 26_668 * unit / 1_000 + 8, "wrong first-rank award at zero carry");
        require(rankOneAtMax == rankOneAtZero + 1, "first-rank remainder lost");
        uint256 maxOnly = spec.reward - rankOneAtMax;
        // A below-admission multiple isolates the floor from the larger legacy first-rank lock.
        require(Settlement.nativeLocks(spec, 1)[0] == maxOnly + 1, "max-carry-only lock");
        require(gain(spec.reward, rankOneAtZero, maxOnly, maxOnly) == 1, "max carry only control");

        spec.reward = 100 * unit + 5;
        spec.commission = 3_500;
        uint256 rankThreeAtZero = Settlement.ordinaryAwards(spec, 0)[2];
        uint256 rankThreeAtMax = Settlement.ordinaryAwards(spec, 9_999)[2];
        require(rankThreeAtMax == 65 * unit / 4 && rankThreeAtZero == rankThreeAtMax + 1, "wrong third-rank carry");
        uint256 zeroOnly = spec.reward - rankThreeAtZero;
        uint256 lock = Settlement.nativeLocks(spec, 5)[2];
        require(lock == zeroOnly + 1, "zero-carry-only lock");
        require(gain(spec.reward, rankThreeAtMax, lock, zeroOnly) == 1, "zero carry only control");
        require(gain(spec.reward, rankThreeAtMax, lock, lock) == 0, "max carry left uncovered");
    }

    function assertInversion(uint256 unit) private {
        Settlement.MarketTypesShare memory spec =
            Settlement.MarketTypesShare(3, 100 * unit + 1, Commission.Kind.PercentOfTotal, 5_000);
        uint256[3] memory locks = Settlement.nativeLocks(spec, 5);
        require(locks[0] == 100 * unit && locks[1] == 175 * unit / 2, "wrong earlier locks");
        require(locks[2] == locks[1] + 1, "next rank alone did not miss by one unit");
        sensitivity.matches = 3;
        sensitivity.reward = spec.reward;
        sensitivity.stakeMultiple = 5;
        sensitivity.bonded = true;
        require(
            Settlement.nativeStakeFor(sensitivity, 1, spec.kind, spec.commission, false) == locks[1], "wrong rank quote"
        );
        require(
            Settlement.nativeStakeFor(sensitivity, 1, spec.kind, spec.commission, true) == locks[2],
            "short max remaining reserve"
        );
    }

    function gain(uint256 gross, uint256 award, uint256 debit, uint256 lock) private pure returns (uint256) {
        return gross - award - (debit < lock ? debit : lock);
    }
}
