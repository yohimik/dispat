// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {MarketTypes} from "../src/MarketTypes.sol";
import {DispatMarketplace as Market} from "../src/DispatMarketplace.sol";
import {DispatJury} from "../src/DispatJury.sol";
import {DispatBondedSettlement} from "../src/DispatBondedSettlement.sol";
import {BondedFinalBase} from "./BondedFinalBase.sol";
import {DispatCommission} from "../src/DispatCommission.sol";

/// A contract the jury's deployer is tricked into calling between its two deployments.
contract BondedFinalAttachTrap {
    function poke(DispatJury fresh) external {
        fresh.attach(fresh.stake());
    }
}

/// The final security re-check's attack traces (verify-sol-bonded-final, FinalAttack) that test/BondedR5.t.sol does
/// not already hold with the same pools, each stating the outcome after R5. Where the reviewer's scenario can no
/// longer be built, the test asserts the refusal that prevents it.
contract BondedFinalAttackTest is BondedFinalBase {
    uint256 private constant REWARD = 10 ether;
    uint256 private constant LOCK = 5.5 ether;
    bytes32 private constant SEED = keccak256("a block hash nobody chose");
    address private constant DECOY_CLIENT = address(0xDEC0);
    address private constant DECOY_X = address(0xDEC1);
    address private constant DECOY_Y = address(0xDEC2);
    address private constant VICTIM_CLIENT = address(0xC11E);

    function setUp() public {
        deploy();
        fundStake(MINER_A, 200 ether);
        fundStake(MINER_B, 200 ether);
        fundStake(MINER_C, 200 ether);
    }

    /// The reviewer's decoy job: the attacker's own client opens it fully funded. Its creation must now be refused.
    function expectDecoyRefused() private {
        MarketTypes.JobSpec memory spec = specFor(REWARD, 2, 3, 600, 1 days, 1 hours);
        vm.deal(DECOY_CLIENT, DECOY_CLIENT.balance + REWARD);
        vm.prank(DECOY_CLIENT);
        vm.expectRevert(DispatJury.ShallowPool.selector);
        market.openJob{value: REWARD}(spec);
    }

    /// F1 trace C with the reviewer's pool: twenty one-seat jurors (110 S) and five jobs challenged at once. Each job
    /// reserves sixteen seat locks (88 S), so only the first is admitted and the other four are refused at creation:
    /// no admitted job can be left without a jury. The admitted job seats both of its rounds.
    function testF1_FourOverlappingCasesAreRefusedAndTheAdmittedOneIsJudgedInBothRounds() public {
        dropIdleReserve();
        addHonestJurors(20, LOCK);
        bytes32 id = openBonded(REWARD, 2, 9);
        for (uint256 i = 1; i < 5; ++i) {
            vm.expectRevert(DispatJury.ShallowPool.selector);
            openBonded(REWARD, 2, 9);
        }
        require(jury.reserved() == 16 * LOCK, "one reservation");
        pair(id, GARBAGE, GARBAGE);
        market.accept(id, GARBAGE);
        uint256 bond = challenge(id);
        require(seat(id, 0, SEED).length == 5, "the admitted case is seated");
        voteAndRule(id, 0, uniform(5, TRUE_DIGEST));
        appealAs(MINER_A, id);
        require(seat(id, 1, keccak256("appeal seed")).length == 11, "and so is its appeal");
        voteAndRule(id, 1, uniform(11, TRUE_DIGEST));
        vm.prank(OUTSIDER);
        market.resolve(id);
        require(market.getJob(id).status == Market.Status.Cancelled, "the garbage quorum is convicted, not paid");
        require(stake.credits(CHALLENGER) == 2 * bond && escrow.credits(MINER_A) == 0, "bond and bounty");
        require(jury.reserved() == 0, "released");
        assertVaults();
    }

    /// F1 trace B with the reviewer's pool: a client's second wallet reveals garbage beside an honest miner and the
    /// client tries to exhaust the pool with free decoys. The first decoy is refused, the escalation is seated and
    /// rules for the honest digest: the honest miner is paid and the client's wallet loses its lock.
    function testF1_ADecoyIsRefusedSoTheClientsEscalationIsJudgedAndTheHonestMinerPaid() public {
        dropIdleReserve();
        addHonestJurors(20, LOCK);
        fundStake(DECOY_X, 100 ether);
        fundStake(DECOY_Y, 100 ether);
        address secondWallet = MINER_B;
        bytes32 job = openAs(VICTIM_CLIENT, REWARD, 2, 9);
        admitAs(VICTIM_CLIENT, job, MINER_A);
        admitAs(VICTIM_CLIENT, job, secondWallet);
        commit(job, MINER_A, TRUE_DIGEST);
        commit(job, secondWallet, GARBAGE);
        expectDecoyRefused();
        reveal(job, MINER_A, TRUE_DIGEST);
        reveal(job, secondWallet, GARBAGE);
        vm.prank(MINER_A);
        market.escalate(job);
        require(seat(job, 0, SEED).length == 5, "the escalation is seated");
        voteAndRule(job, 0, uniform(5, TRUE_DIGEST));
        closeAndResolve(job);
        require(market.getJob(job).status == Market.Status.Accepted, "the honest digest is paid");
        require(escrow.credits(MINER_A) == 3.575 ether && stake.free(MINER_A) == 200 ether, "honest miner paid");
        require(stake.free(secondWallet) == 200 ether - 9 * 2.925 ether, "the client's wallet loses its lock");
        require(stake.free(DECOY_X) == 100 ether && stake.free(DECOY_Y) == 100 ether, "no decoy ever ran");
        assertVaults();
    }

    /// n6, the half test/BondedR5.t.sol does not hold: without the deployer's own transaction no contract can
    /// attach a fresh jury, so only a deployer that calls something between its two deployments can lose it.
    function testN6_AJuryCannotBeTakenOutsideItsDeployersTransaction() public {
        address deployer = address(0xD3B107E4);
        BondedFinalAttachTrap trap = new BondedFinalAttachTrap();
        vm.prank(deployer, deployer);
        DispatJury fresh = new DispatJury();
        vm.prank(OUTSIDER, OUTSIDER);
        vm.expectRevert(DispatJury.Unauthorized.selector);
        trap.poke(fresh);
        vm.prank(deployer, deployer);
        Market genuine = new Market(TREASURY, fresh, DispatCommission.Kind.PercentOfTotal, 3500);
        require(fresh.marketplace() == address(genuine), "the deployer's marketplace holds the jury");
    }

    /// The deployed library refuses direct calls: its state-changing functions run only by delegatecall.
    function testTheDeployedLibraryRefusesDirectCalls() public {
        address library_ = address(DispatBondedSettlement);
        require(library_.code.length != 0, "linked and deployed");
        bytes4[3] memory selectors = [
            DispatBondedSettlement.resolve.selector,
            DispatBondedSettlement.endSilence.selector,
            DispatBondedSettlement.payHeld.selector
        ];
        for (uint256 i; i < selectors.length; ++i) {
            (bool success,) = library_.call(
                abi.encodeWithSelector(
                    selectors[i],
                    uint256(0),
                    uint256(1),
                    uint256(2),
                    bytes32(0),
                    address(0),
                    false,
                    stake,
                    escrow,
                    market.reputation(),
                    jury
                )
            );
            require(!success, "a direct call must revert");
        }
    }
}
