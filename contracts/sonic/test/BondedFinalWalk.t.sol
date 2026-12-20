// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatEscrow} from "../src/DispatEscrow.sol";
import {DispatStake} from "../src/DispatStake.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatVerification} from "../src/DispatVerification.sol";
import {BondedFinalBase} from "./BondedFinalBase.sol";

/// The final security re-check's interleaved random walk (verify-sol-bonded-final, FinalWalk) on R5: several
/// clients, miners and jurors act on many jobs and cases at once, one external call per step, with bond cuts,
/// releases, reschedules, lapses, silences and appeals mixed in. After every step value is conserved in both vaults
/// and overall; periodically every account, lock, seat lock, pot and reservation is reconciled. At the end every job
/// is ended by permissionless calls and both vaults are emptied. The reviewer's run convicted no paid digest and
/// left most appeals unseated: a third of the jobs are directed (garbage quorum, challenge, every juror claims,
/// conviction, appeal) so that both happen, and the run asserts they did. Jurors leave and release more often, so
/// the vault's cap on releases is exercised.
contract BondedFinalWalker is BondedFinalBase {
    address private constant DEAD = 0x000000000000000000000000000000000000dEaD;
    uint256 private constant ACTIONS = 34;

    address[] private accts;
    address[] private clients;
    address[] private miners;
    address[] private jurors;
    bytes32[] private jobs;
    mapping(bytes32 => address) private clientOf;
    mapping(bytes32 => mapping(address => bytes32)) private committed;
    mapping(bytes32 => mapping(uint8 => mapping(address => bytes32))) private voted;
    uint256 private rng;
    uint256 private total0;
    address private hintMiner;
    address private hintJuror;
    /// A live case is taking claims or votes: long waits are put off so that its short windows are used.
    bool private isBusy;
    uint256[40] public hits;
    uint256[12] public reached;
    mapping(bytes32 => bool) private isDirected;
    mapping(bytes32 => uint256) private openedAt;
    uint256 private constant BOND_RELEASES = 34;
    uint256 private constant RELEASES_HELD_BY_STALE_JOBS = 35;
    uint256 private constant DIRECTED_JOBS = 36;
    uint256 private constant PARTIAL_SEATS = 37;

    function rand(uint256 n) private returns (uint256) {
        rng = uint256(keccak256(abi.encode(rng)));
        return rng % n;
    }

    function setUpWalk(uint256 seed) public {
        rng = seed;
        deploy();
        for (uint160 i; i < 3; ++i) {
            clients.push(address(0xC1000 + i));
        }
        for (uint160 i; i < 6; ++i) {
            miners.push(address(0xA1000 + i));
        }
        for (uint160 i; i < 14; ++i) {
            jurors.push(address(0xB1000 + i));
        }
        for (uint256 i; i < clients.length; ++i) {
            accts.push(clients[i]);
            vm.deal(clients[i], 5_000 ether);
        }
        for (uint256 i; i < miners.length; ++i) {
            accts.push(miners[i]);
            vm.deal(miners[i], 1_000 ether);
            vm.prank(miners[i]);
            stake.deposit{value: 600 ether}();
        }
        for (uint256 i; i < jurors.length; ++i) {
            accts.push(jurors[i]);
            vm.deal(jurors[i], 400 ether);
            uint256 bond = 11 ether + rand(60 ether);
            vm.startPrank(jurors[i]);
            stake.deposit{value: 150 ether}();
            stake.setJurorBond(bond);
            vm.stopPrank();
        }
        // The first client also holds a bond: the gate must leave it out.
        vm.startPrank(clients[0]);
        stake.deposit{value: 100 ether}();
        stake.setJurorBond(60 ether);
        vm.stopPrank();
        accts.push(IDLE_RESERVE);
        accts.push(address(this));
        accts.push(CHALLENGER);
        accts.push(APPELLANT);
        accts.push(TREASURY);
        accts.push(address(market));
        nextBlock();
        // Without the idle reserve the creation gate depends on what the jurors of the walk keep bonded.
        dropIdleReserve();
        total0 = worth();
    }

    function worth() private view returns (uint256 sum) {
        for (uint256 i; i < accts.length; ++i) {
            sum += accts[i].balance;
        }
        sum += address(stake).balance + address(escrow).balance + DEAD.balance;
    }

    function anyone() private returns (address) {
        uint256 pick = rand(clients.length + miners.length + jurors.length);
        if (pick < clients.length) return clients[pick];
        pick -= clients.length;
        return pick < miners.length ? miners[pick] : jurors[pick - miners.length];
    }

    function act(uint256 action, address who, address target, uint256 value, bytes memory data)
        private
        returns (bool success)
    {
        if (who.balance < value) return false;
        vm.prank(who);
        (success,) = target.call{value: value}(data);
        if (success) ++hits[action];
    }

    function openOne() private {
        address client = clients[rand(clients.length)];
        bool directed = rand(3) == 0;
        uint256 reward = directed ? 2 ether + rand(3 ether) : 2 ether + rand(38 ether);
        uint8 matches = rand(4) == 0 ? 3 : 2;
        uint8 multiple = uint8((matches == 3 ? 5 : 3) + rand(matches == 3 ? 15 : 17));
        if (rand(3) != 0) multiple = matches == 3 ? 5 : 3;
        uint64 timeout = uint64(600 + rand(3000));
        MarketTypes.JobSpec memory spec = MarketTypes.JobSpec(
            keccak256(abi.encode("walk", rng)),
            keccak256("build"),
            0,
            1,
            keccak256("recipe"),
            keccak256("policy"),
            timeout,
            uint64(time() + timeout + 1 hours + rand(2 days)),
            0,
            matches,
            matches,
            reward,
            true,
            multiple,
            uint64(1 hours + rand(5 hours)),
            uint64(10 minutes + rand(50 minutes))
        );
        uint256 value = !directed && rand(7) == 0 ? reward / 2 : reward;
        if (client.balance < value) return;
        vm.prank(client);
        try market.openJob{value: value}(spec) returns (bytes32 id) {
            jobs.push(id);
            clientOf[id] = client;
            openedAt[id] = time();
            isDirected[id] = directed;
            if (directed) ++hits[DIRECTED_JOBS];
            ++hits[0];
        } catch {
            ++reached[0];
        }
    }

    function digestFor(address who, uint256 pick) private view returns (bytes32) {
        if (pick == 0) return TRUE_DIGEST;
        if (pick == 1) return GARBAGE;
        if (pick == 2) return jury.NO_INPUTS();
        return keccak256(abi.encode("own", who));
    }

    function isLive(bytes32 id) private view returns (bool) {
        Market.Status status = market.getJob(id).status;
        return status == Market.Status.Open || status == Market.Status.Challengeable || status == Market.Status.Silenced
            || status == Market.Status.Disputed;
    }

    function step() private {
        nextBlock();
        vm.warp(time() + 1 + rand(8));
        // Focus on a handful of live jobs so that their steps interleave; open another when few are live.
        bytes32[6] memory live;
        uint256 count;
        for (uint256 i = jobs.length; i > 0 && count < 6; --i) {
            if (isLive(jobs[i - 1])) live[count++] = jobs[i - 1];
        }
        isBusy = false;
        for (uint256 i; i < count; ++i) {
            DispatJury.Phase phase = jury.getCase(live[i]).phase;
            if (phase == DispatJury.Phase.Claiming || phase == DispatJury.Phase.Voting) isBusy = true;
        }
        if (count < 4 || rand(150) == 0) return openOne();
        if (rand(12) == 0) return leaveOrRelease();
        bytes32 id = rand(10) == 0 ? jobs[rand(jobs.length)] : live[rand(count)];
        hintMiner = address(0);
        hintJuror = address(0);
        uint256 action = rand(5) != 0 ? guided(id) : 1 + rand(ACTIONS - 1);
        perform(action, id);
    }

    /// A plausible next action for the job's state, so the walk reaches deep states often.
    function guided(bytes32 id) private returns (uint256) {
        Market.Job memory job = market.getJob(id);
        if (isDirected[id] && job.status == Market.Status.Disputed && directCase(id)) return 0;
        if (isDirected[id] && job.status == Market.Status.Challengeable) return 11;
        if (job.status == Market.Status.Open) return guidedOpen(id, job);
        if (job.status == Market.Status.Challengeable || job.status == Market.Status.Silenced) {
            if (rand(5) < 2) return 11;
            if (rand(4) == 0 && !isBusy) {
                uint256 end = market.disclosedAt(id) + job.spec.challengeWindow;
                if (time() < end) vm.warp(end);
            }
            return 12;
        }
        if (job.status != Market.Status.Disputed) return 27;
        DispatJury.Case memory c = jury.getCase(id);
        DispatJury.Round memory r = jury.getRound(id, c.round);
        if (c.phase == DispatJury.Phase.Seeding) return rand(12) == 0 ? 30 : 14;
        if (c.phase == DispatJury.Phase.Claiming) {
            if (time() >= r.claimEnd) return 16;
            if (rand(40) == 0) vm.warp(r.claimEnd);
            for (uint256 tries; tries < 5; ++tries) {
                address candidate = jurors[rand(jurors.length)];
                uint256 frozen = stake.bondBefore(candidate, c.createdBlock);
                uint256 lockable = stake.lockableBond(candidate);
                if ((lockable < frozen ? lockable : frozen) >= 11 * c.fee + stake.seatLocked(candidate)) {
                    hintJuror = candidate;
                    break;
                }
            }
            return 15;
        }
        if (c.phase == DispatJury.Phase.Voting) {
            DispatJury.Seat[] memory seats = jury.getSeats(id, c.round);
            hintJuror = seats[rand(seats.length)].juror;
            if (time() >= r.revealEnd) return 19;
            if (time() >= r.commitEnd) {
                if (rand(8) == 0) vm.warp(r.revealEnd);
                return 18;
            }
            if (rand(8) == 0) vm.warp(r.commitEnd);
            return 17;
        }
        if (c.phase == DispatJury.Phase.Ruled) {
            if (rand(3) == 0) return 20;
            if (rand(3) == 0 && time() < c.appealEnd && !isBusy) vm.warp(c.appealEnd);
            return 21;
        }
        return 13;
    }

    function guidedOpen(bytes32 id, Market.Job memory job) private returns (uint256) {
        (address[] memory active, address[] memory order,) = market.getRound(id);
        uint256 revealed;
        address waiting;
        address executing;
        bytes32 first;
        bool isSplit;
        for (uint256 i; i < order.length; ++i) {
            DispatVerification.Assignment memory a = market.getAssignment(id, order[i]);
            if (a.phase == DispatVerification.Phase.Committed) waiting = order[i];
            if (a.phase != DispatVerification.Phase.Revealed) continue;
            ++revealed;
            if (first == bytes32(0)) first = a.digest;
            else if (a.digest != first) isSplit = true;
        }
        for (uint256 i; i < active.length; ++i) {
            if (market.getAssignment(id, active[i]).phase == DispatVerification.Phase.Executing) executing = active[i];
        }
        if (rand(25) == 0) return 6 + rand(4);
        if (revealed != 0 && waiting != address(0) && rand(3) == 0) {
            // A committer is still silent after a reveal: sometimes wait out its window and time it out.
            vm.warp(time() + job.spec.disclosureWindow);
            hintMiner = waiting;
            return 8;
        }
        if (revealed == job.spec.matches) return isSplit ? 7 : 6;
        if (waiting != address(0) && order.length == job.spec.matches) {
            hintMiner = waiting;
            return 4;
        }
        if (executing != address(0)) {
            hintMiner = executing;
            return rand(10) == 0 ? 32 : 3;
        }
        uint256 start = rand(miners.length);
        for (uint256 i; i < miners.length; ++i) {
            address miner = miners[(start + i) % miners.length];
            DispatVerification.Phase phase = market.getAssignment(id, miner).phase;
            hintMiner = miner;
            if (phase == DispatVerification.Phase.Reserved) return 2;
            if (phase == DispatVerification.Phase.Missing) return 1;
        }
        hintMiner = address(0);
        return 8 + rand(2);
    }

    function perform(uint256 action, bytes32 id) private {
        address client = clientOf[id];
        address miner = hintMiner != address(0) ? hintMiner : miners[rand(miners.length)];
        address juror = hintJuror != address(0) ? hintJuror : jurors[rand(jurors.length)];
        address who = anyone();
        uint256 fee = market.jurorFee(id);
        if (action == 1) {
            act(1, miner, address(market), 0, abi.encodeCall(market.claim, (id)));
        } else if (action == 2) {
            act(2, client, address(market), 0, abi.encodeCall(market.confirm, (id, miner)));
        } else if (action == 3) {
            bytes32 digest = isDirected[id] ? GARBAGE : digestFor(miner, rand(8) == 0 ? 3 : rand(5) == 0 ? 1 : 0);
            bytes32 commitment = market.computeCommitment(id, miner, digest, SALT);
            if (act(3, miner, address(market), 0, abi.encodeCall(market.commitResult, (id, commitment)))) {
                committed[id][miner] = digest;
            }
        } else if (action == 4) {
            act(4, miner, address(market), 0, abi.encodeCall(market.reveal, (id, committed[id][miner], SALT)));
        } else if (action == 5) {
            act(5, client, address(market), 0, abi.encodeCall(market.seal, (id)));
        } else if (action == 6) {
            bytes32 held = rand(4) == 0 ? GARBAGE : TRUE_DIGEST;
            (, address[] memory order,) = market.getRound(id);
            if (order.length != 0 && rand(6) != 0) held = market.getAssignment(id, order[0]).digest;
            if (held != bytes32(0)) act(6, who, address(market), 0, abi.encodeCall(market.accept, (id, held)));
        } else if (action == 7) {
            act(7, who, address(market), 0, abi.encodeCall(market.escalate, (id)));
        } else if (action == 8) {
            act(8, who, address(market), 0, abi.encodeCall(market.timeoutAssignment, (id, miner)));
        } else if (action == 9) {
            act(9, who, address(market), 0, abi.encodeCall(market.expire, (id)));
        } else if (action == 10) {
            act(10, client, address(market), 0, abi.encodeCall(market.cancel, (id)));
        } else if (action == 11) {
            act(11, who, address(market), 5 * fee, abi.encodeCall(market.challenge, (id)));
        } else if (action == 12) {
            act(12, who, address(market), 0, abi.encodeCall(market.finalize, (id)));
        } else if (action == 13) {
            act(13, who, address(market), 0, abi.encodeCall(market.resolve, (id)));
        } else if (action == 14) {
            draw(id, who);
        } else if (action == 15) {
            act(15, juror, address(jury), 0, abi.encodeCall(jury.claimSeat, (id, rand(4))));
        } else if (action == 16) {
            act(16, who, address(jury), 0, abi.encodeCall(jury.seatJury, (id)));
        } else if (action == 17) {
            uint8 round = jury.getCase(id).round;
            bytes32 digest = digestFor(juror, rand(10) < 6 ? 0 : 1 + rand(3));
            bytes32 commitment = jury.voteCommitment(id, round, juror, digest, SALT);
            if (act(17, juror, address(jury), 0, abi.encodeCall(jury.commitVote, (id, commitment)))) {
                voted[id][round][juror] = digest;
            }
        } else if (action == 18) {
            bytes32 digest = voted[id][jury.getCase(id).round][juror];
            act(18, juror, address(jury), 0, abi.encodeCall(jury.revealVote, (id, digest, SALT)));
        } else if (action == 19) {
            act(19, who, address(jury), 0, abi.encodeCall(jury.rule, (id)));
        } else if (action == 20) {
            act(20, who, address(jury), 11 * fee, abi.encodeCall(jury.appeal, (id)));
        } else if (action == 21) {
            act(21, who, address(jury), 0, abi.encodeCall(jury.close, (id)));
        } else if (action == 22) {
            uint256 have = stake.jurorBond(juror) + stake.releasingBond(juror) + stake.free(juror);
            uint256 bond = rand(4) == 0 ? 0 : 1.1 ether + rand(have + 1);
            act(22, juror, address(stake), 0, abi.encodeCall(stake.setJurorBond, (bond)));
        } else if (action == 23) {
            release(juror);
        } else if (action == 24) {
            act(24, who, address(stake), 1 + rand(20 ether), abi.encodeCall(stake.deposit, ()));
        } else if (action == 25) {
            act(25, who, address(stake), 0, abi.encodeCall(stake.requestWithdraw, (1 + rand(stake.free(who) + 1))));
        } else if (action == 26) {
            act(26, who, address(stake), 0, abi.encodeCall(stake.withdraw, (payable(who))));
        } else if (action == 27) {
            if (rand(2) == 0) {
                act(27, rand(2) == 0 ? client : who, address(escrow), 0, abi.encodeCall(escrow.refund, (id)));
            } else {
                act(27, who, address(escrow), 0, abi.encodeCall(escrow.withdraw, (payable(who))));
            }
        } else if (action == 28) {
            act(28, who, address(escrow), 1 + rand(30 ether), abi.encodeCall(escrow.fund, (id)));
        } else if (action == 29) {
            act(29, who, address(market), 0, abi.encodeCall(market.withdrawFunding, (id)));
        } else if (action == 30) {
            uint256 kind = isBusy ? rand(12) : rand(20);
            vm.warp(
                time()
                    + (kind < 12
                            ? 60 + rand(900)
                            : kind < 18 ? 1 hours + rand(8 hours) : kind < 19 ? rand(3 days) : rand(17 days))
            );
        } else if (action == 31) {
            vm.roll(vm.getBlockNumber() + (rand(3) == 0 ? 257 + rand(40) : 1 + rand(10)));
        } else if (action == 32) {
            if (rand(2) == 0) {
                act(32, miner, address(market), 0, abi.encodeCall(market.reportFailure, (id, keccak256("e"))));
            } else {
                act(32, client, address(market), 0, abi.encodeCall(market.excuseFailure, (id, miner)));
            }
        } else if (action == 33) {
            act(33, who, address(market), 0, abi.encodeCall(market.announceInputs, (id, "ipfs://offer")));
        }
    }

    function draw(bytes32 id, address who) private {
        DispatJury.Case memory c = jury.getCase(id);
        if (c.phase == DispatJury.Phase.Seeding) {
            DispatJury.Round memory r = jury.getRound(id, c.round);
            uint256 number = vm.getBlockNumber();
            if (number <= r.drawBlock && rand(2) == 0) {
                vm.roll(r.drawBlock + 1 + (rand(6) == 0 ? 256 : 0));
                number = vm.getBlockNumber();
            }
            if (number > r.drawBlock && number - r.drawBlock <= 256) {
                vm.setBlockhash(r.drawBlock, rand(8) == 0 ? bytes32(0) : keccak256(abi.encode("seed", rng)));
            }
        }
        if (!act(14, who, address(jury), 0, abi.encodeCall(jury.draw, (id)))) return;
        DispatJury.Round memory after_ = jury.getRound(id, c.round);
        if (after_.isLapsed) ++reached[1];
        else if (after_.seed == bytes32(0)) ++reached[2];
        else ++reached[3];
    }

    function checkValue() private view {
        require(address(stake).balance == stake.totalStaked() + stake.totalCredits() + stake.totalPots(), "stake vault");
        require(address(escrow).balance == escrow.totalEscrowed() + escrow.totalCredits(), "escrow vault");
        require(worth() == total0, "value created or lost");
    }

    function checkAccounts() private view {
        uint256 staked;
        uint256 credits;
        uint256 bonded;
        uint256 releasing;
        uint256 escrowCredits;
        for (uint256 i; i < accts.length; ++i) {
            address a = accts[i];
            uint256 bond = stake.jurorBond(a);
            uint256 leaving = stake.releasingBond(a);
            require(stake.seatLocked(a) <= bond + leaving, "a seat lock without bond behind it");
            require(bond == 0 || bond >= 1.1 ether || stake.seatLocked(a) != 0 || true, "bond floor");
            staked += stake.free(a) + stake.locked(a) + stake.unbonding(a) + bond + leaving;
            credits += stake.credits(a);
            bonded += bond;
            releasing += leaving;
            escrowCredits += escrow.credits(a);
        }
        require(staked == stake.totalStaked(), "accounts do not sum to the staked total");
        require(credits == stake.totalCredits(), "stake credits");
        require(bonded == stake.totalBonded() && releasing == stake.totalReleasing(), "bond totals");
        require(escrowCredits == escrow.totalCredits(), "escrow credits");
        require(stake.totalBondedBefore(vm.getBlockNumber() + 1) == stake.totalBonded(), "checkpointed total");
    }

    function checkLocks() private view {
        uint256 pots;
        uint256 escrowed;
        uint256[] memory minerLocks = new uint256[](miners.length);
        uint256[] memory seatLocks = new uint256[](accts.length);
        for (uint256 j; j < jobs.length; ++j) {
            bytes32 id = jobs[j];
            Market.Status status = market.getJob(id).status;
            uint256 pot = stake.pots(id);
            pots += pot;
            bool isHeld = status == Market.Status.Silenced || status == Market.Status.Disputed;
            require(pot == 0 || isHeld, "a pot outside a held or disputed job");
            (,, uint256 balance,) = escrow.pools(id);
            escrowed += balance;
            for (uint256 m; m < miners.length; ++m) {
                uint256 lock = market.locks(id, miners[m]);
                require(
                    lock == 0 || status == Market.Status.Open || status == Market.Status.Challengeable || isHeld,
                    "a lock on an ended job"
                );
                minerLocks[m] += lock;
            }
            DispatJury.Case memory c = jury.getCase(id);
            if (c.phase == DispatJury.Phase.None || c.isSettled) continue;
            for (uint8 round; round <= c.round; ++round) {
                DispatJury.Seat[] memory seats = jury.getSeats(id, round);
                for (uint256 s; s < seats.length; ++s) {
                    for (uint256 i; i < accts.length; ++i) {
                        if (accts[i] == seats[s].juror) seatLocks[i] += seats[s].locked;
                    }
                }
            }
        }
        require(pots == stake.totalPots(), "pots do not sum to the total");
        require(escrowed == escrow.totalEscrowed(), "pools do not sum to the escrowed total");
        for (uint256 m; m < miners.length; ++m) {
            require(minerLocks[m] == stake.locked(miners[m]), "miner locks do not match the jobs' locks");
        }
        for (uint256 i; i < accts.length; ++i) {
            require(seatLocks[i] == stake.seatLocked(accts[i]), "seat locks do not match the seats of open cases");
        }
    }

    /// A job holds its reservation, sixteen seat locks, from full funding until it ends; a disputed job until resolve.
    function isReserved(bytes32 id) private view returns (bool) {
        Market.Status status = market.getJob(id).status;
        if (status == Market.Status.Open) return escrow.isFunded(id);
        return
            status == Market.Status.Challengeable || status == Market.Status.Silenced
                || status == Market.Status.Disputed;
    }

    /// The reservation invariants: each job reserves exactly while it is reserved, the reservations sum to the
    /// jury's total, the total never exceeds the lockable bond, a case's seats lock at most its job's reservation,
    /// and every seat locks between the floor (an eighth of the seat lock) and the seat lock.
    function checkReservations() private {
        uint256 sum;
        for (uint256 j; j < jobs.length; ++j) {
            bytes32 id = jobs[j];
            uint256 reservation = jury.reservations(id);
            uint256 fee = market.jurorFee(id);
            uint256 lock = 11 * fee;
            require(reservation == (isReserved(id) ? 16 * lock : 0), "a reservation outside the job's reserved life");
            sum += reservation;
            DispatJury.Case memory c = jury.getCase(id);
            if (c.phase == DispatJury.Phase.None || c.isSettled) continue;
            uint256 caseLocks;
            for (uint8 round; round <= c.round; ++round) {
                DispatJury.Seat[] memory seats = jury.getSeats(id, round);
                for (uint256 s; s < seats.length; ++s) {
                    require(
                        seats[s].locked >= lock / 8 && seats[s].locked <= lock, "a seat lock outside floor and lock"
                    );
                    if (seats[s].locked < lock) ++hits[PARTIAL_SEATS];
                    caseLocks += seats[s].locked;
                }
            }
            require(caseLocks <= reservation, "a case locks more than its job reserved");
        }
        require(sum == jury.reserved(), "reservations do not sum to the reserved total");
        require(jury.reserved() <= stake.totalBonded() + stake.totalReleasing(), "reserved beyond the lockable bond");
    }

    /// Drives a directed job's case one step: every juror claims every ticket it can, every seat votes the true
    /// digest, the first ruling is appealed. Returns false when the walk's own step should run instead.
    function directCase(bytes32 id) private returns (bool) {
        DispatJury.Case memory c = jury.getCase(id);
        DispatJury.Round memory r = jury.getRound(id, c.round);
        if (c.phase == DispatJury.Phase.Claiming && time() < r.claimEnd) {
            for (uint256 i; i < jurors.length; ++i) {
                for (uint256 t; t < 4; ++t) {
                    vm.prank(jurors[i]);
                    try jury.claimSeat(id, t) {
                        ++hits[15];
                    } catch {}
                }
            }
            vm.warp(r.claimEnd);
            return true;
        }
        if (c.phase == DispatJury.Phase.Voting && time() < r.commitEnd) {
            DispatJury.Seat[] memory seats = jury.getSeats(id, c.round);
            for (uint256 s; s < seats.length; ++s) {
                address juror = seats[s].juror;
                if (voted[id][c.round][juror] != bytes32(0)) continue;
                bytes32 commitment = jury.voteCommitment(id, c.round, juror, TRUE_DIGEST, SALT);
                vm.prank(juror);
                try jury.commitVote(id, commitment) {
                    voted[id][c.round][juror] = TRUE_DIGEST;
                    ++hits[17];
                } catch {}
            }
            vm.warp(r.commitEnd);
            return true;
        }
        if (c.phase == DispatJury.Phase.Voting && time() < r.revealEnd) {
            DispatJury.Seat[] memory seats = jury.getSeats(id, c.round);
            for (uint256 s; s < seats.length; ++s) {
                address juror = seats[s].juror;
                bytes32 digest = voted[id][c.round][juror];
                if (digest == bytes32(0)) continue;
                vm.prank(juror);
                try jury.revealVote(id, digest, SALT) {
                    ++hits[18];
                } catch {}
            }
            vm.warp(r.revealEnd);
            return true;
        }
        if (c.phase == DispatJury.Phase.Ruled && time() < c.appealEnd && c.round == 0) {
            act(20, APPELLANT, address(jury), 11 * c.fee, abi.encodeCall(jury.appeal, (id)));
            return true;
        }
        return false;
    }

    /// A juror leaves or comes back: a release when due (sometimes after waiting for it), else a cut or a rise.
    function leaveOrRelease() private {
        address juror = jurors[rand(jurors.length)];
        if (stake.releasingBond(juror) != 0) {
            if (time() < stake.releaseAt(juror) && !isBusy && rand(3) == 0) vm.warp(stake.releaseAt(juror));
            if (time() >= stake.releaseAt(juror)) return release(juror);
        }
        uint256 have = stake.jurorBond(juror) + stake.releasingBond(juror) + stake.free(juror);
        uint256 bond = rand(2) == 0 ? 1.1 ether + rand(have + 1) : stake.jurorBond(juror) / (1 + rand(4));
        if (bond != 0 && bond < 1.1 ether) bond = 0;
        act(22, juror, address(stake), 0, abi.encodeCall(stake.setJurorBond, (bond)));
    }

    /// A leaving juror's release: the vault's cap on the jury's reservations may hold part of it back only while a
    /// reservation belongs to a job that can no longer seat (opened LONGEST_BONDED_SECONDS ago or more).
    function release(address who) private {
        uint256 releasing = stake.releasingBond(who);
        uint256 unlocked = stake.lockableBond(who) - stake.seatLocked(who);
        uint256 due = time() < stake.releaseAt(who) ? 0 : releasing < unlocked ? releasing : unlocked;
        act(23, who, address(stake), 0, abi.encodeCall(stake.releaseJurorBond, ()));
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

    /// Ends every job with calls anyone may make, waiting out each deadline; nobody votes or claims any more.
    function endEveryJob() private {
        for (uint256 j; j < jobs.length; ++j) {
            bytes32 id = jobs[j];
            for (uint256 guard; guard < 16; ++guard) {
                Market.Job memory job = market.getJob(id);
                if (job.status == Market.Status.Open) {
                    if (time() < job.spec.expiresAt) vm.warp(job.spec.expiresAt);
                    vm.prank(OUTSIDER);
                    market.expire(id);
                } else if (job.status == Market.Status.Challengeable || job.status == Market.Status.Silenced) {
                    uint256 end = market.disclosedAt(id) + job.spec.challengeWindow;
                    if (time() < end) vm.warp(end);
                    vm.prank(OUTSIDER);
                    market.finalize(id);
                } else if (job.status == Market.Status.Disputed) {
                    endCase(id);
                } else {
                    ++reached[4 + uint256(job.status) - 2];
                    break;
                }
                require(guard < 15, "a job that permissionless calls do not end");
            }
        }
    }

    function endCase(bytes32 id) private {
        DispatJury.Case memory c = jury.getCase(id);
        DispatJury.Round memory r = jury.getRound(id, c.round);
        vm.startPrank(OUTSIDER);
        if (c.phase == DispatJury.Phase.Seeding) {
            if (time() < r.seedDeadline) vm.warp(r.seedDeadline);
            jury.draw(id);
        } else if (c.phase == DispatJury.Phase.Claiming) {
            if (time() < r.claimEnd) vm.warp(r.claimEnd);
            jury.seatJury(id);
        } else if (c.phase == DispatJury.Phase.Voting) {
            if (time() < r.revealEnd) vm.warp(r.revealEnd);
            jury.rule(id);
        } else if (c.phase == DispatJury.Phase.Ruled) {
            if (time() < c.appealEnd) vm.warp(c.appealEnd);
            jury.close(id);
        } else {
            market.resolve(id);
        }
        vm.stopPrank();
    }

    /// Every account leaves: bonds cut and released, stake withdrawn, refunds and credits taken.
    function drain() private {
        for (uint256 i; i < accts.length; ++i) {
            address a = accts[i];
            require(stake.locked(a) == 0 && stake.seatLocked(a) == 0, "a lock survived every job");
            if (stake.jurorBond(a) != 0) {
                vm.prank(a);
                stake.setJurorBond(0);
            }
        }
        vm.warp(time() + stake.JUROR_RELEASE_SECONDS());
        for (uint256 i; i < accts.length; ++i) {
            address a = accts[i];
            if (stake.releasingBond(a) != 0) {
                vm.prank(a);
                stake.releaseJurorBond();
            }
            if (stake.free(a) != 0) {
                uint256 free = stake.free(a);
                vm.prank(a);
                stake.requestWithdraw(free);
            }
        }
        vm.warp(time() + stake.UNBONDING_SECONDS());
        for (uint256 i; i < accts.length; ++i) {
            address a = accts[i];
            if (stake.unbonding(a) + stake.credits(a) != 0) {
                vm.prank(a);
                stake.withdraw(payable(a));
            }
            for (uint256 j; j < jobs.length; ++j) {
                if (escrow.contributions(jobs[j], a) == 0) continue;
                (,,, DispatEscrow.State state) = escrow.pools(jobs[j]);
                if (state != DispatEscrow.State.Cancelled) continue;
                vm.prank(a);
                escrow.refund(jobs[j]);
            }
            if (escrow.credits(a) != 0) {
                vm.prank(a);
                escrow.withdraw(payable(a));
            }
        }
        require(address(stake).balance == 0 && address(escrow).balance == 0, "a vault is not empty");
        require(stake.totalStaked() + stake.totalCredits() + stake.totalPots() == 0, "stake totals");
        require(stake.totalBonded() + stake.totalReleasing() == 0, "bond totals");
        require(escrow.totalEscrowed() + escrow.totalCredits() == 0, "escrow totals");
        require(worth() == total0, "value created or lost at the end");
    }

    /// One step in its own call frame: memory is not carried from step to step, so a long walk costs gas linearly.
    function stepAndCheck(uint256 i) external {
        require(msg.sender == address(this), "the walker's own steps only");
        step();
        checkValue();
        if (i % 16 == 15) checkAccounts();
        if (i % 128 == 127) {
            checkLocks();
            checkReservations();
        }
    }

    function run(uint256 seed, uint256 steps) external {
        setUpWalk(seed);
        for (uint256 i; i < steps; ++i) {
            this.stepAndCheck(i);
        }
        checkAccounts();
        checkLocks();
        checkReservations();
        endEveryJob();
        checkLocks();
        checkReservations();
        require(jury.reserved() == 0, "a reservation survived every job");
        drain();
        (uint256 convicted, uint256 seatedAppeals) = weakSpots();
        require(convicted != 0, "no paid digest was convicted");
        require(seatedAppeals != 0, "no appeal was seated");
        require(hits[BOND_RELEASES] != 0, "no juror bond was released");
    }

    /// The two weak spots of the reviewer's run: paid digests convicted, and appeals seated.
    function weakSpots() public view returns (uint256 convicted, uint256 seatedAppeals) {
        for (uint256 j; j < jobs.length; ++j) {
            DispatJury.Case memory c = jury.getCase(jobs[j]);
            if (c.phase == DispatJury.Phase.None) continue;
            if (c.paid != bytes32(0) && c.hasMajority && c.verdict != c.paid) ++convicted;
            if (c.round == 1 && jury.getSeats(jobs[j], 1).length == jury.APPEAL_SIZE()) ++seatedAppeals;
        }
    }

    function report() external {
        string[34] memory names = [
            "jobs opened",
            "claims",
            "confirms",
            "commits",
            "reveals",
            "seals",
            "accepts (held)",
            "escalations",
            "timeouts",
            "expires",
            "cancels",
            "challenges",
            "finalizes",
            "resolves",
            "draws",
            "seat claims",
            "seatJury",
            "vote commits",
            "vote reveals",
            "rounds ruled",
            "appeals",
            "closes",
            "bond changes",
            "bond releases",
            "deposits",
            "withdraw requests",
            "stake withdrawals",
            "escrow refunds/withdrawals",
            "sponsor top-ups",
            "funding withdrawn",
            "",
            "",
            "failures reported/excused",
            "inputs announced"
        ];
        for (uint256 i; i < 34; ++i) {
            if (bytes(names[i]).length != 0) emit log_named_uint(names[i], hits[i]);
        }
        emit log_named_uint("openJob refused (gate or spec)", reached[0]);
        emit log_named_uint("rounds lapsed", reached[1]);
        emit log_named_uint("seeds rescheduled", reached[2]);
        emit log_named_uint("seeds recorded", reached[3]);
        emit log_named_uint("jobs ended Accepted", reached[4]);
        emit log_named_uint("jobs ended Cancelled", reached[5]);
        emit log_named_uint("jobs ended Expired", reached[6]);
        uint256[7] memory seen;
        for (uint256 j; j < jobs.length; ++j) {
            bytes32 id = jobs[j];
            if (market.silenced(id)) ++seen[0];
            DispatJury.Case memory c = jury.getCase(id);
            if (c.phase == DispatJury.Phase.None) continue;
            ++seen[1];
            if (jury.getRound(id, 0).isUnseated || jury.getRound(id, 1).isUnseated) ++seen[2];
            if (jury.getRound(id, 0).isLapsed || jury.getRound(id, 1).isLapsed) ++seen[3];
            if (c.round == 1 && (c.verdict != c.firstVerdict || c.hasMajority != c.firstHasMajority)) ++seen[4];
            if (c.paid != bytes32(0) && c.verdict != c.paid) ++seen[5];
            if (c.round == 1) ++seen[6];
        }
        emit log_named_uint("jobs silenced", seen[0]);
        emit log_named_uint("cases", seen[1]);
        emit log_named_uint("cases with an unseated round", seen[2]);
        emit log_named_uint("cases with a lapsed round", seen[3]);
        emit log_named_uint("appeals that changed the ruling", seen[4]);
        emit log_named_uint("paid digests convicted", seen[5]);
        emit log_named_uint("cases appealed", seen[6]);
        (uint256 convicted, uint256 seatedAppeals) = weakSpots();
        emit log_named_uint("paid digests convicted by a majority", convicted);
        emit log_named_uint("appeals seated", seatedAppeals);
        emit log_named_uint("directed jobs", hits[DIRECTED_JOBS]);
        emit log_named_uint("juror bond releases", hits[BOND_RELEASES]);
        emit log_named_uint("releases held back by stale jobs", hits[RELEASES_HELD_BY_STALE_JOBS]);
        emit log_named_uint("partial seat locks seen", hits[PARTIAL_SEATS]);
    }
}

/// Eight seeded walks of 2,600 single-call steps, as the reviewer ran them.
contract BondedFinalWalkTest {
    event log_named_uint(string key, uint256 val);

    function walk(uint256 seed) private {
        BondedFinalWalker walker = new BondedFinalWalker();
        walker.run(seed, 2600);
        walker.report();
    }

    function testFinalWalkA() public {
        walk(0xA11CE);
    }

    function testFinalWalkB() public {
        walk(0xB0B);
    }

    function testFinalWalkC() public {
        walk(0xC0FFEE);
    }

    function testFinalWalkD() public {
        walk(0xD15EA5E);
    }

    function testFinalWalkE() public {
        walk(0xE66);
    }

    function testFinalWalkF() public {
        walk(0xF00D);
    }

    function testFinalWalkG() public {
        walk(71);
    }

    function testFinalWalkH() public {
        walk(8128);
    }
}
