// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

library MarketTypes {
    /// @dev recipe commits to source, prepared inputs, platform and runtime. policy binds admission and resource limits.
    struct JobSpec {
        bytes32 run;
        bytes32 task;
        uint32 partition;
        uint8 attempt;
        bytes32 recipe;
        bytes32 policy;
        uint64 timeout;
        uint64 expiresAt;
        uint8 minimumReputation;
        uint8 matches;
        uint8 maximumMiners;
        uint256 reward;
    }
}
