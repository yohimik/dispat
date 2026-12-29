// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatCommission as Commission} from "./DispatCommission.sol";

interface Stakedx {
    function stake() external view returns (address);
    function funded(bytes32 jobId) external;
}

/// @notice Holds native S for the marketplace. No transfer occurs during acceptance or cancellation.
contract DispatEscrow {
    enum State {
        Missing,
        Open,
        Settled,
        Cancelled
    }

    struct Pool {
        bytes32 group;
        uint256 target;
        uint256 balance;
        State state;
    }

    uint256 private constant FULL_SHARE_BPS = 10000;
    uint256 private constant PAIR_SECOND_BPS = 4500;
    uint256 private constant TRIO_SECOND_BPS = 3500;
    uint256 private constant TRIO_THIRD_BPS = 2500;
    uint256 private constant PAIR_COUNT = 2;
    uint256 private constant TRIO_COUNT = 3;

    address public immutable marketplace;
    address public immutable treasury;
    /// @notice How the fee follows from a job's total, set once by the deployer (DispatCommission).
    Commission.Kind public immutable commissionKind;
    uint256 public immutable commissionValue;
    mapping(bytes32 => Pool) public pools;
    mapping(bytes32 => mapping(address => uint256)) public contributions;
    mapping(bytes32 => uint256) public commissionRemainder;
    /// @dev Sum of the contributions still held per job; refunds are pro rata to it after a partial settlement.
    mapping(bytes32 => uint256) public contributed;
    mapping(address => uint256) public credits;
    uint256 public totalEscrowed;
    uint256 public totalCredits;
    bool private withdrawing;
    /// @notice Records whether an address ever contributed to the job, including returned contributions.
    mapping(bytes32 => mapping(address => bool)) public hasSponsored;

    error Unauthorized();
    error InvalidJob();
    error InvalidFunding();
    error InvalidRanking();
    error InvalidRecipient();
    error NoCredit();
    error TransferFailed();
    error ReentrantWithdrawal();

    event Opened(bytes32 indexed jobId, bytes32 indexed groupId, uint256 target);
    event Funded(bytes32 indexed jobId, address indexed sponsor, uint256 amount);
    event Cancelled(bytes32 indexed jobId);
    event Refunded(bytes32 indexed jobId, address indexed sponsor, uint256 amount);
    event Awarded(bytes32 indexed jobId, address indexed miner, uint256 rank, uint256 amount);
    event Settled(bytes32 indexed jobId, uint256 gross, uint256 commission);
    event Withdrawn(address indexed account, address indexed recipient, uint256 amount);
    event ExcessFundingCredited(bytes32 indexed jobId, address indexed sponsor, uint256 amount);
    event TreasuryCredited(address indexed treasury, address indexed stakeVault, uint256 amount);

    constructor(address recipient, Commission.Kind kind, uint256 value) {
        if (recipient == address(0) || recipient == address(this)) revert InvalidRecipient();
        Commission.validate(kind, value);
        marketplace = msg.sender;
        treasury = recipient;
        commissionKind = kind;
        commissionValue = value;
    }

    modifier onlyMarketplace() {
        if (msg.sender != marketplace) revert Unauthorized();
        _;
    }

    function open(bytes32 jobId, bytes32 groupId, uint256 amount) external payable {
        open(jobId, groupId, amount, msg.sender);
    }

    /// @dev The marketplace passes the original sponsor so that a cancellation never refunds the router.
    function open(bytes32 jobId, bytes32 groupId, uint256 amount, address sponsor) public payable onlyMarketplace {
        if (jobId == bytes32(0) || groupId == bytes32(0) || pools[jobId].state != State.Missing) revert InvalidJob();
        if (msg.value > amount) revert InvalidFunding();
        if (sponsor == address(0) || sponsor == address(this)) revert InvalidRecipient();
        pools[jobId] = Pool(groupId, amount, 0, State.Open);
        emit Opened(jobId, groupId, amount);
        if (msg.value != 0) deposit(jobId, sponsor, msg.value);
    }

    /// @notice Deposits up to the missing amount and credits any excess, so a racing top-up cannot revert.
    function fund(bytes32 jobId) external payable {
        Pool storage pool = pools[jobId];
        if (pool.state != State.Open) revert InvalidJob();
        uint256 missing = pool.target - pool.balance;
        if (msg.value == 0 || missing == 0) revert InvalidFunding();
        uint256 accepted = msg.value < missing ? msg.value : missing;
        deposit(jobId, msg.sender, accepted);
        uint256 excess = msg.value - accepted;
        if (excess != 0) credit(msg.sender, excess);
        // The marketplace reserves a bonded job's juror bond when its funding completes, or refuses the funding.
        if (accepted == missing) Stakedx(marketplace).funded(jobId);
        if (excess != 0) emit ExcessFundingCredited(jobId, msg.sender, excess);
    }

    function deposit(bytes32 jobId, address sponsor, uint256 amount) private {
        pools[jobId].balance += amount;
        contributions[jobId][sponsor] += amount;
        hasSponsored[jobId][sponsor] = true;
        contributed[jobId] += amount;
        totalEscrowed += amount;
        emit Funded(jobId, sponsor, amount);
    }

    function isFunded(bytes32 jobId) public view returns (bool) {
        Pool storage pool = pools[jobId];
        return pool.state == State.Open && pool.balance == pool.target;
    }

    function cancel(bytes32 jobId) external onlyMarketplace {
        Pool storage pool = pools[jobId];
        if (pool.state != State.Open) revert InvalidJob();
        pool.state = State.Cancelled;
        emit Cancelled(jobId);
    }

    function refund(bytes32 jobId) external {
        if (pools[jobId].state != State.Cancelled) revert InvalidJob();
        returnContribution(jobId, msg.sender);
    }

    /// @notice Returns a sponsor's deposit while the marketplace reports that no miner holds a confirmed slot.
    function release(bytes32 jobId, address sponsor) external onlyMarketplace {
        if (pools[jobId].state != State.Open) revert InvalidJob();
        returnContribution(jobId, sponsor);
    }

    function returnContribution(bytes32 jobId, address sponsor) private {
        uint256 contribution = contributions[jobId][sponsor];
        if (contribution == 0) revert NoCredit();
        Pool storage pool = pools[jobId];
        // Equal to the contribution unless a partial settlement paid part of the pool; the last sponsor gets the rest.
        uint256 amount = contribution * pool.balance / contributed[jobId];
        delete contributions[jobId][sponsor];
        contributed[jobId] -= contribution;
        pool.balance -= amount;
        totalEscrowed -= amount;
        credit(sponsor, amount);
        emit Refunded(jobId, sponsor, amount);
    }

    /// @notice Accepts one to three distinct matching miners in commitment order.
    function settle(bytes32 jobId, address[] calldata ranked) external onlyMarketplace {
        settleRanked(jobId, ranked, ranked.length);
    }

    /// @notice Pays `ranked` the first rank shares of a `slots`-way split. Unfilled shares, and the commission they
    /// would have carried, return to the sponsors pro rata: sponsors pay commission only on work that was paid.
    function settleShares(bytes32 jobId, address[] calldata ranked, uint256 slots) public onlyMarketplace {
        settleRanked(jobId, ranked, slots);
    }

    /// @dev Returns the exact ordinary credits made by this job in commitment order.
    function settleWithReceipt(bytes32 jobId, address[] calldata ranked)
        external
        onlyMarketplace
        returns (uint256[3] memory amounts)
    {
        return settleRanked(jobId, ranked, ranked.length);
    }

    /// @dev Returns exact credits for the compact winner order of a partial settlement.
    function settleSharesWithReceipt(bytes32 jobId, address[] calldata ranked, uint256 slots)
        external
        onlyMarketplace
        returns (uint256[3] memory amounts)
    {
        return settleRanked(jobId, ranked, slots);
    }

    function settleRanked(bytes32 jobId, address[] calldata ranked, uint256 slots)
        private
        returns (uint256[3] memory amounts)
    {
        validateRanking(ranked);
        if (!isFunded(jobId) || slots < ranked.length || slots > TRIO_COUNT) revert InvalidJob();
        Pool storage pool = pools[jobId];
        uint256 amount = pool.balance;
        (uint256 commission, uint256 remainder) = commissionFor(pool.group, amount);
        uint256 net = amount - commission;
        uint256 unfilled;
        (amounts, unfilled) = award(jobId, ranked, net, slots);
        if (unfilled == 0) {
            commissionRemainder[pool.group] = remainder;
        } else {
            commission = commission * (net - unfilled) / net;
        }
        credit(treasury, commission);
        uint256 refunded = amount - commission - (net - unfilled);
        pool.balance = refunded;
        pool.state = refunded == 0 ? State.Settled : State.Cancelled;
        totalEscrowed -= amount - refunded;
        emit Settled(jobId, amount, commission);
    }

    function validateRanking(address[] calldata ranked) private view {
        if (ranked.length == 0 || ranked.length > TRIO_COUNT) revert InvalidRanking();
        for (uint256 i; i < ranked.length; ++i) {
            if (ranked[i] == address(0) || ranked[i] == address(this)) revert InvalidRanking();
            for (uint256 j; j < i; ++j) {
                if (ranked[i] == ranked[j]) revert InvalidRanking();
            }
        }
    }

    /// @dev Carry sub-wei fractions across settled shards only. Splitting a task never reduces its total fee.
    function commissionFor(bytes32 group, uint256 amount) private view returns (uint256 commission, uint256 remainder) {
        return Commission.feeOf(commissionKind, commissionValue, amount, commissionRemainder[group]);
    }

    function award(bytes32 jobId, address[] calldata ranked, uint256 net, uint256 slots)
        private
        returns (uint256[3] memory amounts, uint256 unfilled)
    {
        uint256 second;
        uint256 third;
        if (slots == PAIR_COUNT) {
            second = share(net, PAIR_SECOND_BPS);
        } else if (slots == TRIO_COUNT) {
            second = share(net, TRIO_SECOND_BPS);
            third = share(net, TRIO_THIRD_BPS);
        }
        amounts = [net - second - third, second, third];
        for (uint256 i; i < slots; ++i) {
            if (i >= ranked.length) {
                unfilled += amounts[i];
                continue;
            }
            credit(ranked[i], amounts[i]);
            emit Awarded(jobId, ranked[i], i + 1, amounts[i]);
        }
    }

    function share(uint256 amount, uint256 bps) private pure returns (uint256) {
        return (amount / FULL_SHARE_BPS) * bps + (amount % FULL_SHARE_BPS) * bps / FULL_SHARE_BPS;
    }

    function credit(address account, uint256 amount) private {
        credits[account] += amount;
        totalCredits += amount;
    }

    /// @notice The marketplace's stake vault forwards the commission a silent committer paid on the disclosers'
    /// shares; it is credited to the treasury like any other commission.
    receive() external payable {
        if (msg.sender != address(Stakedx(marketplace).stake())) revert Unauthorized();
        credit(treasury, msg.value);
        emit TreasuryCredited(treasury, msg.sender, msg.value);
    }

    function withdraw(address payable recipient) external {
        if (withdrawing) revert ReentrantWithdrawal();
        if (recipient == address(0) || recipient == address(this)) revert InvalidRecipient();
        uint256 amount = credits[msg.sender];
        if (amount == 0) revert NoCredit();
        withdrawing = true;
        delete credits[msg.sender];
        totalCredits -= amount;
        (bool success,) = recipient.call{value: amount}("");
        if (!success) revert TransferFailed();
        withdrawing = false;
        emit Withdrawn(msg.sender, recipient, amount);
    }
}
