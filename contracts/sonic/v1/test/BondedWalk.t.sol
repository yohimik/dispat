// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {BondedBase} from "./BondedBase.sol";
import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatVerification} from "../src/DispatVerification.sol";

/// A random walk over single calls, so that several jobs, cases, appeals, stake moves and withdrawals interleave and
/// share jurors and stake. After every step the vault equations and per-account sums must hold, and a job that
/// ended can never be settled again; at the end every job is driven to a final state through permissionless calls
/// only, every account takes everything out, and both vaults must be empty. BondedWalkTest runs it with fixed
/// seeds; BondedInterleavingInvariantTest lets the fuzzer choose every step.
contract BondedWalker is BondedBase {
    bytes32 private constant THIRD = keccak256("a third digest");
    address[] private actors;
    bytes32[] private jobs;
    mapping(bytes32 => mapping(address => bytes32)) private digestOf;
    mapping(bytes32 => mapping(uint8 => mapping(address => bytes32))) private voteOf;
    uint256 private rng;
    uint256 private ghostIn;
    uint256 private ghostOut;
    uint256[30] private hits;
    mapping(bytes32 => uint256) private openedAt;

    uint256 private constant OPENED = 0;
    uint256 private constant COMMITTED = 1;
    uint256 private constant REVEALED = 2;
    uint256 private constant HELD = 3;
    uint256 private constant CHALLENGED = 4;
    uint256 private constant ESCALATED = 5;
    uint256 private constant FINALIZED = 6;
    uint256 private constant DRAWN = 7;
    uint256 private constant DRAW_FAILED = 8;
    uint256 private constant VOTES_REVEALED = 9;
    uint256 private constant RULED = 10;
    uint256 private constant APPEALED = 11;
    uint256 private constant CLOSED = 12;
    uint256 private constant RESOLVED_MAJORITY = 13;
    uint256 private constant RESOLVED_NEUTRAL = 14;
    uint256 private constant EXPIRED = 15;
    uint256 private constant TIMED_OUT = 16;
    uint256 private constant STAKE_WITHDRAWN = 17;
    uint256 private constant APPEAL_CHANGED_VERDICT = 18;
    uint256 private constant APPEAL_KEPT_VERDICT = 19;
    uint256 private constant CONVICTED = 20;
    uint256 private constant ABSENT_JUROR_ROUNDS = 21;
    uint256 private constant ROUNDS_UNSEATED = 22;
    uint256 private constant ROUNDS_LAPSED = 23;
    uint256 private constant SILENT_ENDINGS = 24;
    uint256 private constant SEATS_CLAIMED = 25;
    uint256 private constant REFUSED_RESERVED = 26;
    uint256 private constant PARTIAL_SEATS = 27;
    uint256 private constant BOND_RELEASES = 28;
    uint256 private constant RELEASES_HELD_BY_STALE_JOBS = 29;

    mapping(bytes32 => Market.Status) private endedAs;

    constructor() {
        deploy();
        ghostIn += IDLE_RESERVE_BOND;
        actors.push(address(this));
        actors.push(TREASURY);
        for (uint160 i; i < 4; ++i) {
            actors.push(address(0x101 + i));
        }
        for (uint256 i; i < 20; ++i) {
            actors.push(honestJuror(i));
        }
        actors.push(CHALLENGER);
        actors.push(APPELLANT);
        actors.push(address(0x5907));
        for (uint256 i = 2; i < actors.length; ++i) {
            send(
                actors[i],
                address(stake),
                (i < 6 ? 300 ether : 40 ether) + i * 1 ether,
                abi.encodeCall(stake.deposit, ())
            );
            if (i >= 6 && i < 26) {
                send(actors[i], address(stake), 0, abi.encodeCall(stake.setJurorBond, (12 ether + i * 1 ether)));
            }
        }
        // Idle bond for about fifty open 10 S jobs at once (R5-1(a) reserves 88 S each), so the reservation limit is
        // reached only now and then; walkTight takes it out of the pool.
        send(IDLE_RESERVE, address(stake), 4000 ether, abi.encodeCall(stake.deposit, ()));
        send(IDLE_RESERVE, address(stake), 0, abi.encodeCall(stake.setJurorBond, (IDLE_RESERVE_BOND + 4000 ether)));
        actors.push(IDLE_RESERVE);
        nextBlock();
    }

    /// Time only moves forward, whatever deadline a state reports.
    function warpTo(uint256 target) private {
        if (target > time()) vm.warp(target);
    }

    function rand(uint256 bound) private returns (uint256) {
        rng = uint256(keccak256(abi.encode(rng)));
        return rng % bound;
    }

    function send(address from, address to, uint256 value, bytes memory data) private returns (bool ok) {
        if (value != 0) vm.deal(from, from.balance + value);
        vm.prank(from);
        (ok,) = to.call{value: value}(data);
        if (ok) ghostIn += value;
        else if (value != 0) vm.deal(from, from.balance - value);
    }

    function take(address from, address to, bytes memory data) private returns (bool ok) {
        uint256 before = from.balance;
        vm.prank(from);
        (ok,) = to.call(data);
        if (ok) ghostOut += from.balance - before;
    }

    function anyActor() private returns (address) {
        return actors[rand(actors.length)];
    }

    function anyMiner() private returns (address) {
        return actors[2 + rand(4)];
    }

    function anyDigest() private returns (bytes32) {
        uint256 choice = rand(10);
        return choice < 6 ? TRUE_DIGEST : choice < 9 ? GARBAGE : THIRD;
    }

    function status(bytes32 id) private view returns (Market.Status) {
        return market.getJob(id).status;
    }

    function open() private {
        uint256[5] memory rewards = [uint256(2 ether), 2 ether + 1, 3 ether, 5 ether, 10 ether];
        uint256 reward = rewards[rand(5)];
        uint8 matches = rand(4) == 0 ? 3 : 2;
        MarketTypes.JobSpec memory spec = bondedSpec(
            reward,
            matches,
            uint8(3 + rand(17)),
            uint64(600 + rand(3000)),
            uint64(3 hours + rand(2 days)),
            uint64(1 hours + rand(2 hours))
        );
        spec.disclosureWindow = uint64(10 minutes + rand(1 hours));
        uint256 deposit = rand(4) == 0 ? reward / 2 : reward;
        bool isFull = jury.reserved() + 176 * (reward / 20) > stake.totalBondedBefore(vm.getBlockNumber());
        if (!send(address(this), address(market), deposit, abi.encodeCall(market.openJob, (spec)))) {
            if (isFull) ++hits[REFUSED_RESERVED];
            return;
        }
        bytes32 id = keccak256(abi.encode(block.chainid, address(market), address(this), spec));
        jobs.push(id);
        openedAt[id] = time();
        ++hits[OPENED];
        if (deposit != reward) {
            bool funded = send(address(0x5907), address(escrow), reward - deposit, abi.encodeCall(escrow.fund, (id)));
            if (!funded && isFull) ++hits[REFUSED_RESERVED];
        }
    }

    /// External so that each step's memory is released with its call frame. Most steps advance one of the few
    /// live jobs by one plausible call (honest or not); the rest are stake moves, time, and arbitrary calls.
    function step() external {
        uint256 kind = rand(100);
        if (jobs.length == 0) return open();
        if (kind < 70) return advance(liveJob());
        if (kind < 76) return open();
        if (kind < 88) return stakeStep();
        if (kind < 92) {
            warpTo(time() + 1 + rand(900));
            vm.roll(vm.getBlockNumber() + 1 + rand(40));
            return;
        }
        chaos();
    }

    /// One of the four newest jobs that is not final, else the newest.
    function liveJob() private returns (bytes32 id) {
        uint256 start = rand(4);
        for (uint256 k; k < 4 && k < jobs.length; ++k) {
            id = jobs[jobs.length - 1 - (start + k) % (jobs.length < 4 ? jobs.length : 4)];
            if (!isFinal(id)) return id;
        }
    }

    function advance(bytes32 id) private {
        Market.Status s = status(id);
        if (s == Market.Status.Open) return advanceOpen(id);
        if (s == Market.Status.Challengeable || s == Market.Status.Silenced) {
            uint256 choice = rand(10);
            if (choice < 5) {
                address challenger = rand(3) == 0 ? anyActor() : rand(3) == 0 ? anyMiner() : CHALLENGER;
                uint256 bond = 5 * market.jurorFee(id);
                if (send(challenger, address(market), bond, abi.encodeCall(market.challenge, (id)))) {
                    ++hits[CHALLENGED];
                }
                return;
            }
            if (choice < 8) warpTo(market.disclosedAt(id) + market.getJob(id).spec.challengeWindow - rand(2));
            if (send(OUTSIDER, address(market), 0, abi.encodeCall(market.finalize, (id)))) ++hits[FINALIZED];
            return;
        }
        if (s != Market.Status.Disputed) return;
        if (jury.getCase(id).phase == DispatJury.Phase.Final) {
            if (rand(2) == 0) warpTo(jury.getCase(id).appealEnd);
            return resolve(id);
        }
        juryStep(id);
    }

    function advanceOpen(bytes32 id) private {
        (address[] memory active,, bool closed) = market.getRound(id);
        MarketTypes.JobSpec memory spec = market.getJob(id).spec;
        uint256 choice = rand(100);
        if (choice < 3) {
            warpTo(spec.expiresAt);
            return expire(id);
        }
        if (!closed && active.length < spec.matches && choice < 80) {
            address candidate = anyMiner();
            if (send(candidate, address(market), 0, abi.encodeCall(market.claim, (id)))) {
                send(address(this), address(market), 0, abi.encodeCall(market.confirm, (id, candidate)));
            }
            return;
        }
        if (active.length == 0) return;
        address miner = active[rand(active.length)];
        DispatVerification.Assignment memory assignment = market.getAssignment(id, miner);
        if (assignment.phase == DispatVerification.Phase.Executing) {
            if (choice < 88) {
                bytes32 digest = anyDigest();
                bytes32 commitment = market.computeCommitment(id, miner, digest, SALT);
                if (send(miner, address(market), 0, abi.encodeCall(market.commitResult, (id, commitment)))) {
                    digestOf[id][miner] = digest;
                    ++hits[COMMITTED];
                }
                return;
            }
            if (choice < 94) warpTo(assignment.deadline);
        } else if (assignment.phase == DispatVerification.Phase.Committed) {
            if (choice < 85) {
                if (send(miner, address(market), 0, abi.encodeCall(market.reveal, (id, digestOf[id][miner], SALT)))) {
                    ++hits[REVEALED];
                }
                return;
            }
            warpTo(time() + spec.disclosureWindow);
        } else {
            if (send(OUTSIDER, address(market), 0, abi.encodeCall(market.accept, (id, digestOf[id][miner])))) {
                ++hits[HELD];
                return;
            }
            if (send(OUTSIDER, address(market), 0, abi.encodeCall(market.escalate, (id)))) {
                ++hits[ESCALATED];
                return;
            }
            warpTo(time() + spec.disclosureWindow);
        }
        if (send(OUTSIDER, address(market), 0, abi.encodeCall(market.timeoutAssignment, (id, miner)))) {
            ++hits[TIMED_OUT];
            if (status(id) == Market.Status.Silenced) ++hits[SILENT_ENDINGS];
        }
    }

    /// Arbitrary calls in arbitrary states; most of them must revert.
    function chaos() private {
        uint256 action = rand(100);
        if (action < 3) return open();
        bytes32 id = jobs[jobs.length - 1 - rand(jobs.length < 6 ? jobs.length : 6)];
        address miner = anyMiner();
        if (action < 18) {
            if (send(miner, address(market), 0, abi.encodeCall(market.claim, (id)))) {
                send(address(this), address(market), 0, abi.encodeCall(market.confirm, (id, miner)));
            }
        } else if (action < 33) {
            bytes32 digest = anyDigest();
            bytes32 commitment = market.computeCommitment(id, miner, digest, SALT);
            if (send(miner, address(market), 0, abi.encodeCall(market.commitResult, (id, commitment)))) {
                digestOf[id][miner] = digest;
                ++hits[COMMITTED];
            }
        } else if (action < 48) {
            if (send(miner, address(market), 0, abi.encodeCall(market.reveal, (id, digestOf[id][miner], SALT)))) {
                ++hits[REVEALED];
            }
        } else if (action < 54) {
            if (send(OUTSIDER, address(market), 0, abi.encodeCall(market.accept, (id, anyDigest())))) ++hits[HELD];
        } else if (action < 56) {
            if (send(OUTSIDER, address(market), 0, abi.encodeCall(market.timeoutAssignment, (id, miner)))) {
                ++hits[TIMED_OUT];
            }
        } else if (action < 59) {
            if (send(OUTSIDER, address(market), 0, abi.encodeCall(market.escalate, (id)))) ++hits[ESCALATED];
        } else if (action < 61) {
            expire(id);
        } else if (action < 67) {
            address challenger = rand(3) == 0 ? anyActor() : CHALLENGER;
            uint256 bond = 5 * market.jurorFee(id);
            if (send(challenger, address(market), bond, abi.encodeCall(market.challenge, (id)))) ++hits[CHALLENGED];
        } else if (action < 70) {
            if (send(OUTSIDER, address(market), 0, abi.encodeCall(market.finalize, (id)))) ++hits[FINALIZED];
        } else if (action < 85) {
            juryStep(id);
        } else if (action < 89) {
            resolve(id);
        } else if (action < 94) {
            stakeStep();
        } else if (action < 96) {
            address who = anyActor();
            take(who, address(escrow), abi.encodeCall(escrow.refund, (id)));
            take(who, address(escrow), abi.encodeCall(escrow.withdraw, (payable(who))));
            send(who, address(market), 0, abi.encodeCall(market.withdrawFunding, (id)));
            send(OUTSIDER, address(market), 0, abi.encodeCall(market.announceInputs, (id, "somewhere")));
        } else {
            uint256[6] memory jumps = [uint256(1), 30, 61, 400, 1300, 3700];
            warpTo(time() + (rand(12) == 0 ? 90_000 : jumps[rand(6)]));
            vm.roll(vm.getBlockNumber() + 1 + rand(3) * rand(150));
        }
    }

    function expire(bytes32 id) private {
        Market.Status before = status(id);
        if (!send(OUTSIDER, address(market), 0, abi.encodeCall(market.expire, (id)))) return;
        if (before == Market.Status.Open && status(id) == Market.Status.Expired) ++hits[EXPIRED];
        if (status(id) == Market.Status.Challengeable) ++hits[HELD];
        if (status(id) == Market.Status.Disputed) ++hits[ESCALATED];
    }

    function claimSeats(bytes32 id, uint8 round) private {
        round;
        uint256 lock = 11 * jury.getCase(id).fee;
        for (uint256 i = 6; i < 26; ++i) {
            if (rand(4) == 0) continue;
            uint256 frozen = stake.bondBefore(actors[i], market.createdBlock(id));
            uint256 current = stake.lockableBond(actors[i]);
            uint256 tickets = (current < frozen ? current : frozen) / lock;
            for (uint256 t; t < tickets && t < 6; ++t) {
                uint256 before = stake.seatLocked(actors[i]);
                if (!send(actors[i], address(jury), 0, abi.encodeCall(jury.claimSeat, (id, t)))) continue;
                ++hits[SEATS_CLAIMED];
                if (stake.seatLocked(actors[i]) > before && stake.seatLocked(actors[i]) - before < lock) {
                    ++hits[PARTIAL_SEATS];
                }
            }
        }
    }

    function juryStep(bytes32 id) private {
        DispatJury.Case memory c = jury.getCase(id);
        DispatJury.Round memory r = jury.getRound(id, c.round);
        if (c.phase == DispatJury.Phase.Seeding) {
            if (vm.getBlockNumber() <= r.drawBlock) vm.roll(r.drawBlock + 1 + (rand(6) == 0 ? rand(300) : 0));
            if (vm.getBlockNumber() - r.drawBlock <= 256) vm.setBlockhash(r.drawBlock, keccak256(abi.encode(rng, id)));
            if (!send(OUTSIDER, address(jury), 0, abi.encodeCall(jury.draw, (id)))) return;
            if (jury.getCase(id).phase == DispatJury.Phase.Claiming) ++hits[DRAWN];
            else if (jury.getRound(id, c.round).isLapsed) ++hits[ROUNDS_LAPSED];
            else ++hits[DRAW_FAILED];
            return;
        }
        if (c.phase == DispatJury.Phase.Claiming) {
            if (time() < r.claimEnd) {
                claimSeats(id, c.round);
                if (rand(2) == 0) warpTo(r.claimEnd + (rand(8) == 0 ? rand(3 hours) : 0));
                return;
            }
            if (!send(OUTSIDER, address(jury), 0, abi.encodeCall(jury.seatJury, (id)))) return;
            if (jury.getRound(id, c.round).isUnseated) ++hits[ROUNDS_UNSEATED];
            return;
        }
        if (c.phase == DispatJury.Phase.Voting) {
            DispatJury.Seat[] memory seated = jury.getSeats(id, c.round);
            if (time() < r.commitEnd) {
                for (uint256 i; i < seated.length; ++i) {
                    if (rand(5) == 0) continue;
                    uint256 choice = rand(12);
                    bytes32 digest = choice == 0 ? jury.NO_INPUTS() : anyDigest();
                    bytes32 commitment = jury.voteCommitment(id, c.round, seated[i].juror, digest, SALT);
                    if (send(seated[i].juror, address(jury), 0, abi.encodeCall(jury.commitVote, (id, commitment)))) {
                        voteOf[id][c.round][seated[i].juror] = digest;
                    }
                }
                if (rand(2) == 0) warpTo(r.commitEnd);
                return;
            }
            if (time() < r.revealEnd) {
                uint256 revealed;
                for (uint256 i; i < seated.length; ++i) {
                    bytes32 digest = voteOf[id][c.round][seated[i].juror];
                    if (digest == bytes32(0) || rand(8) == 0) continue;
                    if (send(seated[i].juror, address(jury), 0, abi.encodeCall(jury.revealVote, (id, digest, SALT)))) {
                        ++revealed;
                    }
                }
                if (revealed != 0) ++hits[VOTES_REVEALED];
                if (jury.revealedSeats(id, c.round) < seated.length) ++hits[ABSENT_JUROR_ROUNDS];
                if (rand(2) == 0) warpTo(r.revealEnd);
                return;
            }
            if (send(OUTSIDER, address(jury), 0, abi.encodeCall(jury.rule, (id)))) ++hits[RULED];
            return;
        }
        if (c.phase == DispatJury.Phase.Ruled) {
            if (rand(3) == 0) warpTo(c.appealEnd);
            if (rand(2) == 0) {
                address appellant = rand(3) == 0 ? anyActor() : APPELLANT;
                if (send(appellant, address(jury), 11 * c.fee, abi.encodeCall(jury.appeal, (id)))) ++hits[APPEALED];
                return;
            }
            if (send(OUTSIDER, address(jury), 0, abi.encodeCall(jury.close, (id)))) ++hits[CLOSED];
        }
    }

    function resolve(bytes32 id) private {
        DispatJury.Case memory c = jury.getCase(id);
        bytes32 paid = market.getJob(id).result;
        if (!send(OUTSIDER, address(market), 0, abi.encodeCall(market.resolve, (id)))) return;
        ++hits[c.hasMajority ? RESOLVED_MAJORITY : RESOLVED_NEUTRAL];
        if (c.hasMajority && paid != bytes32(0) && c.verdict != paid) ++hits[CONVICTED];
        if (c.round == 1 && !jury.getRound(id, 1).isUnseated) {
            bool changed = c.hasMajority != c.firstHasMajority || c.verdict != c.firstVerdict;
            ++hits[changed ? APPEAL_CHANGED_VERDICT : APPEAL_KEPT_VERDICT];
        }
        require(stake.pots(id) == 0, "a pot outlived its resolution");
    }

    /// A leaving juror's release: the cap on the jury's reservations may hold part of it back only while a
    /// reservation belongs to a job that can no longer seat (item 1 of R5).
    function release(address who) private {
        uint256 releasing = stake.releasingBond(who);
        uint256 unlocked = stake.lockableBond(who) - stake.seatLocked(who);
        uint256 due = time() < stake.releaseAt(who) ? 0 : releasing < unlocked ? releasing : unlocked;
        send(who, address(stake), 0, abi.encodeCall(stake.releaseJurorBond, ()));
        uint256 freed = releasing - stake.releasingBond(who);
        if (freed != 0) ++hits[BOND_RELEASES];
        if (freed == due) return;
        bool isStale;
        for (uint256 j; j < jobs.length; ++j) {
            if (jury.reservations(jobs[j]) != 0 && time() >= openedAt[jobs[j]] + stake.LONGEST_BONDED_SECONDS()) {
                isStale = true;
            }
        }
        require(isStale, "a release held back while every reservation can still seat");
        ++hits[RELEASES_HELD_BY_STALE_JOBS];
    }

    function stakeStep() private {
        address who = actors[2 + rand(actors.length - 2)];
        uint256 action = rand(40) == 0 ? 5 : rand(6);
        if (action == 0) {
            send(who, address(stake), 1 + rand(5 ether), abi.encodeCall(stake.deposit, ()));
        } else if (action == 1) {
            uint256 free = stake.free(who);
            if (free != 0) send(who, address(stake), 0, abi.encodeCall(stake.requestWithdraw, (1 + rand(free))));
        } else if (action == 2) {
            if (take(who, address(stake), abi.encodeCall(stake.withdraw, (payable(who))))) ++hits[STAKE_WITHDRAWN];
        } else if (action == 3) {
            send(who, address(stake), 0, abi.encodeCall(stake.setJurorBond, (1.1 ether + rand(40 ether))));
        } else if (action == 4) {
            send(who, address(stake), 0, abi.encodeCall(stake.setJurorBond, (rand(3) == 0 ? 0 : stake.seatLocked(who))));
        } else if (action == 5) {
            release(who);
        } else {
            warpTo(time() + 21 days);
        }
    }

    function checkConservation() private view {
        assertVaults();
        require(
            address(stake).balance + address(escrow).balance + stake.totalBurned() + ghostOut == ghostIn,
            "value conserved"
        );
    }

    function checkSums() external view {
        uint256 staked;
        uint256 credited;
        uint256 bonded;
        uint256 releasing;
        for (uint256 i; i < actors.length; ++i) {
            address who = actors[i];
            staked += stake.free(who) + stake.locked(who) + stake.unbonding(who) + stake.lockableBond(who);
            credited += stake.credits(who);
            bonded += stake.jurorBond(who);
            releasing += stake.releasingBond(who);
            require(stake.lockableBond(who) >= stake.seatLocked(who), "a seat lock without bond behind it");
        }
        require(staked == stake.totalStaked(), "per-account stake sums to the total");
        require(credited == stake.totalCredits(), "per-account credits sum to the total");
        require(bonded == stake.totalBonded(), "per-account bonds sum to the total bond");
        require(releasing == stake.totalReleasing(), "per-account lowered bonds sum to their total");
        require(stake.credits(address(market)) == 0, "the marketplace never keeps a credit");
    }

    /// No double payment: a job that ended keeps its final state, holds no pot or miner lock, and every settling
    /// call on it fails and moves nothing.
    function checkSettledOnce() external {
        uint256 before = address(stake).balance + address(escrow).balance + stake.totalCredits() + escrow.totalCredits();
        for (uint256 j; j < jobs.length; ++j) {
            bytes32 id = jobs[j];
            if (!isFinal(id)) continue;
            if (endedAs[id] == Market.Status.Missing) endedAs[id] = status(id);
            require(status(id) == endedAs[id], "a job left its final state");
            require(stake.pots(id) == 0, "a pot outlived its job");
            for (uint256 i = 2; i < 6; ++i) {
                require(market.locks(id, actors[i]) == 0, "a miner lock outlived its job");
            }
            require(!send(OUTSIDER, address(market), 0, abi.encodeCall(market.resolve, (id))), "resolved twice");
            require(!send(OUTSIDER, address(market), 0, abi.encodeCall(market.finalize, (id))), "finalized twice");
            require(!send(OUTSIDER, address(market), 0, abi.encodeCall(market.expire, (id))), "expired twice");
            bytes32 result = market.getJob(id).result;
            if (result != bytes32(0)) {
                require(!send(OUTSIDER, address(market), 0, abi.encodeCall(market.accept, (id, result))), "paid twice");
            }
        }
        uint256 afterwards =
            address(stake).balance + address(escrow).balance + stake.totalCredits() + escrow.totalCredits();
        require(afterwards == before, "a settling call on an ended job moved value");
    }

    function indexOf(address who) private view returns (uint256) {
        for (uint256 i; i < actors.length; ++i) {
            if (actors[i] == who) return i;
        }
        revert("a juror nobody knows");
    }

    /// Adds each seat's lock to its juror and returns what the case's seats lock in all, which never exceeds the
    /// job's reservation (R5-1(a)); a seat locks at least the floor (the absence charge, three fees) and at most the
    /// seat lock (e4 A1, K1).
    function addSeatLocks(bytes32 id, uint256[] memory expected) private view returns (uint256 total) {
        DispatJury.Case memory c = jury.getCase(id);
        if (c.phase == DispatJury.Phase.None || c.isSettled) return 0;
        uint256 lock = 11 * c.fee;
        for (uint8 round; round <= c.round; ++round) {
            DispatJury.Seat[] memory seated = jury.getSeats(id, round);
            for (uint256 s; s < seated.length; ++s) {
                require(seated[s].locked <= lock && seated[s].locked >= 3 * c.fee, "a seat locks floor to lock");
                expected[indexOf(seated[s].juror)] += seated[s].locked;
                total += seated[s].locked;
            }
        }
    }

    /// The reservation of a job that can still open or continue a case is its sixteen seat locks once funded;
    /// every other job holds none; the sum is the jury's total and never exceeds the lockable bond.
    function checkReservation(bytes32 id, uint256 seatLocks) private view returns (uint256 amount) {
        amount = jury.reservations(id);
        Market.Status s = status(id);
        bool isLive = s == Market.Status.Challengeable || s == Market.Status.Silenced || s == Market.Status.Disputed
            || s == Market.Status.Open && escrow.isFunded(id);
        if (s == Market.Status.Disputed && jury.getCase(id).isSettled) isLive = false;
        require(amount == (isLive ? 176 * market.jurorFee(id) : 0), "a live job reserves sixteen seat locks");
        require(seatLocks <= amount, "a case locks no more than its reservation");
    }

    /// Every locked wei belongs to a live miner lock, every seat lock to a seat of an unsettled case, every pot to
    /// a live case.
    function checkLocks() external view {
        uint256 pots;
        uint256 reserved;
        uint256[] memory miners = new uint256[](actors.length);
        uint256[] memory seatLocks = new uint256[](actors.length);
        for (uint256 j; j < jobs.length; ++j) {
            pots += stake.pots(jobs[j]);
            for (uint256 i; i < actors.length; ++i) {
                miners[i] += market.locks(jobs[j], actors[i]);
            }
            reserved += checkReservation(jobs[j], addSeatLocks(jobs[j], seatLocks));
        }
        require(reserved == jury.reserved(), "the reservations sum to the jury's total");
        require(reserved <= stake.totalBonded() + stake.totalReleasing(), "never above the lockable bond");
        require(pots == stake.totalPots(), "pots sum to the total");
        for (uint256 i; i < actors.length; ++i) {
            require(stake.locked(actors[i]) == miners[i], "a miner lock without a live job");
            require(stake.seatLocked(actors[i]) == seatLocks[i], "a seat lock without a live seat");
        }
    }

    function isFinal(bytes32 id) private view returns (bool) {
        Market.Status s = status(id);
        return s == Market.Status.Accepted || s == Market.Status.Cancelled || s == Market.Status.Expired;
    }

    function drainPass(uint256 pass) external returns (uint256 open_) {
        {
            warpTo(time() + 2 days);
            vm.roll(vm.getBlockNumber() + 10);
            for (uint256 j; j < jobs.length; ++j) {
                bytes32 id = jobs[j];
                if (isFinal(id)) continue;
                ++open_;
                expire(id);
                if (send(OUTSIDER, address(market), 0, abi.encodeCall(market.finalize, (id)))) ++hits[FINALIZED];
                DispatJury.Case memory c = jury.getCase(id);
                DispatJury.Round memory r = jury.getRound(id, c.round);
                if (c.phase == DispatJury.Phase.Seeding && vm.getBlockNumber() > r.drawBlock) {
                    if (pass % 2 == 0) vm.setBlockhash(r.drawBlock, keccak256(abi.encode(pass, id)));
                    send(OUTSIDER, address(jury), 0, abi.encodeCall(jury.draw, (id)));
                }
                send(OUTSIDER, address(jury), 0, abi.encodeCall(jury.seatJury, (id)));
                send(OUTSIDER, address(jury), 0, abi.encodeCall(jury.rule, (id)));
                send(OUTSIDER, address(jury), 0, abi.encodeCall(jury.close, (id)));
                resolve(id);
            }
        }
    }

    /// Only calls anyone can make, and time.
    function drain() private {
        for (uint256 pass; pass < 14; ++pass) {
            if (this.drainPass(pass) == 0) return;
        }
        for (uint256 j; j < jobs.length; ++j) {
            require(isFinal(jobs[j]), "a job has no permissionless exit");
        }
    }

    function everyoneLeaves() external {
        for (uint256 i; i < actors.length; ++i) {
            address who = actors[i];
            require(stake.locked(who) == 0, "stake still locked after every job ended");
            require(stake.seatLocked(who) == 0, "a seat still locked after every job ended");
            for (uint256 j; j < jobs.length; ++j) {
                take(who, address(escrow), abi.encodeCall(escrow.refund, (jobs[j])));
            }
            take(who, address(escrow), abi.encodeCall(escrow.withdraw, (payable(who))));
            send(who, address(stake), 0, abi.encodeCall(stake.setJurorBond, (0)));
        }
        warpTo(time() + stake.JUROR_RELEASE_SECONDS());
        for (uint256 i; i < actors.length; ++i) {
            address who = actors[i];
            send(who, address(stake), 0, abi.encodeCall(stake.releaseJurorBond, ()));
            uint256 free = stake.free(who);
            if (free != 0) send(who, address(stake), 0, abi.encodeCall(stake.requestWithdraw, (free)));
        }
        warpTo(time() + 21 days);
        for (uint256 i; i < actors.length; ++i) {
            take(actors[i], address(stake), abi.encodeCall(stake.withdraw, (payable(actors[i]))));
        }
        require(stake.totalPots() == 0, "a pot is left");
        require(address(stake).balance == 0 && stake.totalStaked() == 0, "stake is stuck in the vault");
        require(stake.totalBonded() == 0 && stake.totalReleasing() == 0, "bond is left");
        require(address(escrow).balance == 0 && escrow.totalEscrowed() == 0, "value is stuck in the escrow");
        require(stake.totalBurned() + ghostOut == ghostIn, "everything that came in left or was burned");
    }

    /// One fuzzer-chosen step for the invariant test.
    function stepWith(uint256 entropy) external {
        rng ^= entropy;
        this.step();
        checkConservation();
    }

    /// Every invariant the walk checks between steps.
    function checkAll() external {
        checkConservation();
        this.checkSums();
        this.checkLocks();
        this.checkSettledOnce();
    }

    /// Liveness: permissionless calls end every job, then every account leaves and both vaults are empty.
    function finish() external {
        drain();
        this.checkAll();
        this.everyoneLeaves();
    }

    /// The same walk with the idle reserve out of the pool from the start: only the twenty jurors' bond backs the
    /// reservations, so jobs are refused at the reservation limit and the admitted cases overlap up to it.
    function walkTight(uint256 seed, uint256 steps) external {
        dropIdleReserve();
        this.walk(seed, steps);
        require(hits[REFUSED_RESERVED] != 0, "the walk reached the reservation limit");
    }

    function walk(uint256 seed, uint256 steps) external {
        rng = seed;
        for (uint256 i; i < steps; ++i) {
            this.step();
            checkConservation();
            if (i % 16 == 0) this.checkSums();
            if (i % 64 == 0) this.checkLocks();
            if (i % 256 == 0) this.checkSettledOnce();
        }
        this.finish();
        string[30] memory names = [
            "jobs opened",
            "commitments",
            "reveals",
            "held for challenge",
            "challenges",
            "escalations",
            "finalized",
            "seeds drawn",
            "seed blocks rescheduled",
            "rounds with reveals",
            "rounds ruled",
            "appeals",
            "closed unappealed",
            "resolved with a majority",
            "resolved neutral",
            "expired unpaid",
            "assignments timed out",
            "stake withdrawals",
            "appeals that changed the verdict",
            "appeals that kept the verdict",
            "convictions of a paid quorum",
            "rounds with an absent juror",
            "rounds unseated",
            "rounds lapsed",
            "jobs silenced",
            "seats claimed",
            "jobs refused: pool reserved",
            "seats with a partial lock",
            "juror bond releases",
            "releases held back by stale jobs"
        ];
        for (uint256 i; i < names.length; ++i) {
            emit log_named_uint(names[i], hits[i]);
        }
    }
}

/// Twelve seeded walks of 2,000 single calls each.
contract BondedWalkTest {
    function testWalkSeedOne() public {
        new BondedWalker().walk(1, 2000);
    }

    function testWalkSeedTwo() public {
        new BondedWalker().walk(2, 2000);
    }

    function testWalkSeedThree() public {
        new BondedWalker().walk(3, 2000);
    }

    function testWalkSeedFour() public {
        new BondedWalker().walk(4, 2000);
    }

    function testWalkSeedFive() public {
        new BondedWalker().walk(5, 2000);
    }

    function testWalkSeedSix() public {
        new BondedWalker().walk(6, 2000);
    }

    function testWalkSeedSeven() public {
        new BondedWalker().walk(7, 2000);
    }

    function testWalkSeedEight() public {
        new BondedWalker().walk(8, 2000);
    }

    function testWalkSeedNine() public {
        new BondedWalker().walk(9, 2000);
    }

    function testWalkSeedTen() public {
        new BondedWalker().walk(10, 2000);
    }

    function testWalkSeedEleven() public {
        new BondedWalker().walk(11, 2000);
    }

    function testWalkSeedTwelve() public {
        new BondedWalker().walk(12, 2000);
    }

    function testWalkAtTheReservationLimitSeedOne() public {
        new BondedWalker().walkTight(101, 2000);
    }

    function testWalkAtTheReservationLimitSeedTwo() public {
        new BondedWalker().walkTight(102, 2000);
    }

    function testWalkAtTheReservationLimitSeedThree() public {
        new BondedWalker().walkTight(103, 2000);
    }

    function testWalkAtTheReservationLimitSeedFour() public {
        new BondedWalker().walkTight(104, 2000);
    }
}

/// The interleaving handler for the invariant suite: the fuzzer picks each single call of BondedWalker, so several
/// jobs and cases are open at once and share jurors and stake. Invariants: conservation, per-account sums, locks
/// backed by live jobs and seats, and no double settlement; after each run, liveness: every job ends by
/// permissionless calls and both vaults empty to zero.
contract BondedInterleavingInvariantTest {
    struct FuzzSelector {
        address addr;
        bytes4[] selectors;
    }

    BondedWalker private walker;

    function setUp() public {
        walker = new BondedWalker();
    }

    function targetContracts() external view returns (address[] memory targets) {
        targets = new address[](1);
        targets[0] = address(walker);
    }

    function targetSelectors() external view returns (FuzzSelector[] memory targets) {
        bytes4[] memory selectors = new bytes4[](1);
        selectors[0] = BondedWalker.stepWith.selector;
        targets = new FuzzSelector[](1);
        targets[0] = FuzzSelector(address(walker), selectors);
    }

    /// forge-config: default.invariant.runs = 48
    /// forge-config: default.invariant.depth = 200
    function invariantInterleavedJobsConserveValueAndSettleOnce() public {
        walker.checkAll();
    }

    function afterInvariant() external {
        walker.finish();
    }
}
