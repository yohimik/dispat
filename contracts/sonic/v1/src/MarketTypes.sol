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
        /// @dev Bonded open-market job: committed miners lock stakeMultiple x their rank share, and payment waits
        /// for challengeWindow seconds after disclosure; each committed miner has disclosureWindow seconds to reveal
        /// once admission closes. Zero for a job on pinned miners.
        bool bonded;
        uint8 stakeMultiple;
        uint64 challengeWindow;
        uint64 disclosureWindow;
    }
}
