// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatCommission} from "../src/DispatCommission.sol";

interface AttackVm {
    function prank(address sender) external;
    function prank(address sender, address origin) external;
    function expectEmit() external;
    function startPrank(address sender) external;
    function stopPrank() external;
    function warp(uint256 time) external;
    function getBlockTimestamp() external view returns (uint256);
    function getBlockNumber() external view returns (uint256);
    function roll(uint256 height) external;
    function deal(address account, uint256 balance) external;
    function setBlockhash(uint256 height, bytes32 hash) external;
    function expectRevert(bytes4 selector) external;
    function expectRevert() external;
    function snapshotState() external returns (uint256);
    function revertToStateAndDelete(uint256 id) external returns (bool);
}

/// Shared harness of the post-verification traces for the bonded open market, the release candidate's jury
/// (lowest claimed tickets, bonds frozen at job creation), see findings/verify-sol-bonded.md. The test contract itself is the client of every job.
abstract contract BondedBase {
    AttackVm internal constant vm = AttackVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    address internal constant MINER_A = address(0x101);
    address internal constant MINER_B = address(0x102);
    address internal constant MINER_C = address(0x103);
    address internal constant CHALLENGER = address(0xC4A1);
    address internal constant APPELLANT = address(0xA99E);
    address internal constant TREASURY = address(0xb0b);
    address internal constant OUTSIDER = address(0x0517);
    /// Idle bond that satisfies the creation gate (DispatJury.admit) for rewards up to 100 S but never claims, so
    /// the claiming pool of each trace is exactly the jurors it adds. Traces about the gate drop it first.
    address internal constant IDLE_RESERVE = address(0x1D1E);
    uint256 internal constant IDLE_RESERVE_BOND = 16 * 55 ether;
    bytes32 internal constant TRUE_DIGEST = keccak256("true artifacts");
    bytes32 internal constant GARBAGE = keccak256("garbage");
    bytes32 internal constant SALT = keccak256("salt");
    Market internal market;
    DispatEscrow internal escrow;
    DispatStake internal stake;
    DispatJury internal jury;
    uint256 internal jobCount;
    address[] internal pool;

    event log_named_uint(string key, uint256 val);

    receive() external payable {}

    function deploy() internal {
        vm.warp(1_800_000_000);
        vm.roll(100);
        market = new Market(TREASURY, new DispatJury(), DispatCommission.Kind.PercentOfTotal, 3500);
        escrow = market.escrow();
        stake = market.stake();
        jury = market.jury();
        vm.deal(address(this), 1_000_000 ether);
        vm.deal(CHALLENGER, 1_000 ether);
        vm.deal(APPELLANT, 1_000 ether);
        fundStake(IDLE_RESERVE, IDLE_RESERVE_BOND);
        vm.prank(IDLE_RESERVE);
        stake.setJurorBond(IDLE_RESERVE_BOND);
        nextBlock();
    }

    /// Takes the idle reserve out of the pool for jobs created from the next block on.
    function dropIdleReserve() internal {
        vm.prank(IDLE_RESERVE);
        stake.setJurorBond(0);
        nextBlock();
    }

    /// With via-IR the optimizer may re-read TIMESTAMP after a warp, so tests never keep `block.timestamp`.
    function time() internal view returns (uint256) {
        return vm.getBlockTimestamp();
    }

    function nextBlock() internal {
        vm.roll(vm.getBlockNumber() + 1);
    }

    function honestJuror(uint256 i) internal pure returns (address) {
        return address(uint160(0x7000 + i));
    }

    function fundStake(address account, uint256 amount) internal {
        vm.deal(account, account.balance + amount);
        vm.prank(account);
        stake.deposit{value: amount}();
    }

    /// Deposits and bonds `bond` as a juror and remembers the account as a member of the pool.
    function bondJuror(address account, uint256 bond) internal {
        fundStake(account, bond);
        vm.prank(account);
        stake.setJurorBond(bond);
        pool.push(account);
    }

    /// `count` jurors with `each` bonded, in a block before any case of the test opens.
    function addHonestJurors(uint256 count, uint256 each) internal {
        for (uint256 i; i < count; ++i) {
            bondJuror(honestJuror(pool.length), each);
        }
        nextBlock();
    }

    function bondedSpec(uint256 reward, uint8 matches, uint8 multiple, uint64 timeout, uint64 lifetime, uint64 window)
        internal
        returns (MarketTypes.JobSpec memory)
    {
        return MarketTypes.JobSpec(
            keccak256(abi.encode("run", ++jobCount)),
            keccak256("build"),
            0,
            1,
            keccak256("recipe"),
            keccak256("policy"),
            timeout,
            uint64(block.timestamp + lifetime),
            0,
            matches,
            matches,
            reward,
            true,
            multiple,
            window,
            10 minutes
        );
    }

    function openBonded(uint256 reward, uint8 matches, uint8 multiple) internal returns (bytes32) {
        return market.openJob{value: reward}(bondedSpec(reward, matches, multiple, 600, 1 days, 1 hours));
    }

    function admit(bytes32 id, address miner) internal {
        vm.prank(miner);
        market.claim(id);
        market.confirm(id, miner);
    }

    function commit(bytes32 id, address miner, bytes32 digest) internal {
        bytes32 commitment = market.computeCommitment(id, miner, digest, SALT);
        vm.prank(miner);
        market.commitResult(id, commitment);
    }

    function reveal(bytes32 id, address miner, bytes32 digest) internal {
        vm.prank(miner);
        market.reveal(id, digest, SALT);
    }

    /// Two miners commit and reveal the given digests, in that rank order.
    function pair(bytes32 id, bytes32 first, bytes32 second) internal {
        admit(id, MINER_A);
        admit(id, MINER_B);
        commit(id, MINER_A, first);
        commit(id, MINER_B, second);
        reveal(id, MINER_A, first);
        reveal(id, MINER_B, second);
    }

    function challenge(bytes32 id) internal returns (uint256 bond) {
        bond = jury.JURY_SIZE() * market.jurorFee(id);
        vm.prank(CHALLENGER);
        market.challenge{value: bond}(id);
    }

    function seatLock(bytes32 id) internal view returns (uint256) {
        return jury.JUROR_LOCK_MULTIPLE() * market.jurorFee(id);
    }

    /// Records the seed of the current round in the first block that allows it.
    function drawSeed(bytes32 id, bytes32 seed) internal {
        DispatJury.Case memory c = jury.getCase(id);
        DispatJury.Round memory r = jury.getRound(id, c.round);
        vm.roll(r.drawBlock + 1);
        vm.setBlockhash(r.drawBlock, seed);
        vm.prank(OUTSIDER);
        jury.draw(id);
    }

    /// The tickets `account` holds for a job: its bond before the job was created, capped by what seats can still
    /// lock of it.
    function ticketsOf(bytes32 id, address account) internal view returns (uint256) {
        uint256 frozen = stake.bondBefore(account, market.createdBlock(id));
        uint256 current = stake.lockableBond(account);
        return (current < frozen ? current : frozen) / seatLock(id);
    }

    /// Every pool member claims each of its tickets; claims that cannot sit revert and are ignored. Returns the
    /// number of claims that were accepted.
    function claimAll(bytes32 id, uint8 round) internal returns (uint256 accepted) {
        round;
        for (uint256 i; i < pool.length; ++i) {
            uint256 tickets = ticketsOf(id, pool[i]);
            for (uint256 t; t < tickets; ++t) {
                vm.prank(pool[i]);
                try jury.claimSeat(id, t) {
                    ++accepted;
                } catch {}
            }
        }
    }

    function closeClaims(bytes32 id, uint8 round) internal {
        vm.warp(jury.getRound(id, round).claimEnd);
        vm.prank(OUTSIDER);
        jury.seatJury(id);
    }

    /// Seed, every honest claim, and the end of the claim window. Returns the seated jurors, one entry per seat.
    function seat(bytes32 id, uint8 round, bytes32 seed) internal returns (address[] memory seated) {
        drawSeed(id, seed);
        claimAll(id, round);
        closeClaims(id, round);
        return seatedJurors(id, round);
    }

    function seatedJurors(bytes32 id, uint8 round) internal view returns (address[] memory seated) {
        DispatJury.Seat[] memory seats = jury.getSeats(id, round);
        seated = new address[](seats.length);
        for (uint256 i; i < seats.length; ++i) {
            seated[i] = seats[i].juror;
        }
    }

    /// Seat i's juror votes digests[i] (zero: absent); a wallet with several seats votes its first seat's digest.
    function voteAndRule(bytes32 id, uint8 round, bytes32[] memory digests) internal {
        address[] memory seated = seatedJurors(id, round);
        DispatJury.Round memory r = jury.getRound(id, round);
        for (uint256 i; i < seated.length; ++i) {
            if (digests[i] == bytes32(0) || isRepeat(seated, i)) continue;
            bytes32 commitment = jury.voteCommitment(id, round, seated[i], digests[i], SALT);
            vm.prank(seated[i]);
            jury.commitVote(id, commitment);
        }
        vm.warp(r.commitEnd);
        for (uint256 i; i < seated.length; ++i) {
            if (digests[i] == bytes32(0) || isRepeat(seated, i)) continue;
            vm.prank(seated[i]);
            jury.revealVote(id, digests[i], SALT);
        }
        vm.warp(r.revealEnd);
        vm.prank(OUTSIDER);
        jury.rule(id);
    }

    function isRepeat(address[] memory seated, uint256 i) internal pure returns (bool) {
        for (uint256 j; j < i; ++j) {
            if (seated[j] == seated[i]) return true;
        }
        return false;
    }

    function uniform(uint256 size, bytes32 digest) internal pure returns (bytes32[] memory digests) {
        digests = new bytes32[](size);
        for (uint256 i; i < size; ++i) {
            digests[i] = digest;
        }
    }

    function closeAndResolve(bytes32 id) internal {
        vm.warp(jury.getCase(id).appealEnd);
        vm.prank(OUTSIDER);
        jury.close(id);
        vm.prank(OUTSIDER);
        market.resolve(id);
    }

    /// Resolves a case whose jury could not be seated.
    function resolveUnseated(bytes32 id) internal {
        vm.prank(OUTSIDER);
        market.resolve(id);
    }

    function clientRefund(bytes32 id) internal returns (uint256) {
        uint256 before = escrow.credits(address(this));
        escrow.refund(id);
        return escrow.credits(address(this)) - before;
    }

    function assertVaults() internal view {
        require(address(stake).balance == stake.totalStaked() + stake.totalCredits() + stake.totalPots(), "stake vault");
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "escrow vault");
    }
}
