// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

/// @notice Miners' and jurors' native-S stake for the bonded open market. Only the marketplace and its jury lock,
/// slash and pay; nobody else moves another account's stake. Slashed stake goes to a per-job pot that pays jurors
/// and bounties; what the pot keeps after a verdict is burned, so no party profits from a conviction.
contract DispatStake {
    /// @dev Longer than the longest bonded path: 7 d lifetime + 3 d challenge window + two jury rounds of at most
    /// 3 draws x (1 d commit + 1 h reveal) + the appeal window.
    uint64 public constant UNBONDING_SECONDS = 21 days;
    uint256 public constant MINIMUM_JUROR_STAKE = 1 ether;
    uint256 public constant MAXIMUM_JURORS = 1024;
    address private constant BURN_ADDRESS = 0x000000000000000000000000000000000000dEaD;

    address public immutable marketplace;
    address public jury;
    mapping(address => uint256) public free;
    mapping(address => uint256) public locked;
    mapping(address => uint256) public unbonding;
    mapping(address => uint64) public unbondingAt;
    mapping(address => uint256) public credits;
    mapping(bytes32 => uint256) public pots;
    uint256 public totalStaked;
    uint256 public totalCredits;
    uint256 public totalPots;
    uint256 public totalBurned;

    // Fenwick tree over the jurors' free stake, 1-indexed; holes left by leaving jurors are reused.
    uint256[MAXIMUM_JURORS + 1] private tree;
    address[MAXIMUM_JURORS + 1] private leafOwner;
    mapping(address => uint256) public leafOf;
    uint256 public leafCount;
    uint256[] private holes;
    bool private withdrawing;

    error Unauthorized();
    error InvalidAmount();
    error NotReady();
    error TransferFailed();
    error JurorPoolFull();

    event Deposited(address indexed account, uint256 amount);
    event WithdrawalRequested(address indexed account, uint256 amount, uint64 unlockAt);
    event Withdrawn(address indexed account, address indexed recipient, uint256 amount);
    event Locked(address indexed account, uint256 amount);
    event Unlocked(address indexed account, uint256 amount);
    event Slashed(address indexed account, bytes32 indexed pot, uint256 amount);
    event PotPaid(bytes32 indexed pot, address indexed account, uint256 amount);
    event PotBurned(bytes32 indexed pot, uint256 amount);
    event JurorJoined(address indexed account, uint256 leaf);
    event JurorLeft(address indexed account);

    constructor() {
        marketplace = msg.sender;
    }

    modifier onlyProtocol() {
        if (msg.sender != marketplace && (msg.sender != jury || jury == address(0))) revert Unauthorized();
        _;
    }

    function setJury(address juryContract) external {
        if (msg.sender != marketplace || jury != address(0) || juryContract == address(0)) revert Unauthorized();
        jury = juryContract;
    }

    function deposit() external payable {
        if (msg.value == 0) revert InvalidAmount();
        setFree(msg.sender, free[msg.sender] + msg.value);
        totalStaked += msg.value;
        emit Deposited(msg.sender, msg.value);
    }

    /// @notice Moves free stake into unbonding; a later request restarts the delay for the whole amount.
    function requestWithdraw(uint256 amount) external {
        if (amount == 0 || amount > free[msg.sender]) revert InvalidAmount();
        setFree(msg.sender, free[msg.sender] - amount);
        unbonding[msg.sender] += amount;
        unbondingAt[msg.sender] = uint64(block.timestamp) + UNBONDING_SECONDS;
        emit WithdrawalRequested(msg.sender, amount, unbondingAt[msg.sender]);
    }

    /// @notice Pays matured unbonding stake and any credited fees or bounties.
    function withdraw(address payable recipient) external {
        if (withdrawing) revert NotReady();
        if (recipient == address(0)) revert InvalidAmount();
        uint256 matured = block.timestamp >= unbondingAt[msg.sender] ? unbonding[msg.sender] : 0;
        uint256 amount = matured + credits[msg.sender];
        if (amount == 0) revert InvalidAmount();
        withdrawing = true;
        totalStaked -= matured;
        totalCredits -= credits[msg.sender];
        unbonding[msg.sender] -= matured;
        credits[msg.sender] = 0;
        (bool success,) = recipient.call{value: amount}("");
        if (!success) revert TransferFailed();
        withdrawing = false;
        emit Withdrawn(msg.sender, recipient, amount);
    }

    /// @notice Joins the juror pool with the account's free stake as weight. When the pool is full, an account
    /// replaces the smallest juror only with strictly more stake, so dust cannot fill it.
    function optInJuror() external {
        uint256 weight = free[msg.sender];
        if (leafOf[msg.sender] != 0 || weight < MINIMUM_JUROR_STAKE) revert InvalidAmount();
        uint256 leaf;
        if (holes.length != 0) {
            leaf = holes[holes.length - 1];
            holes.pop();
        } else if (leafCount < MAXIMUM_JURORS) {
            leaf = ++leafCount;
        } else {
            leaf = smallestLeaf();
            address evicted = leafOwner[leaf];
            if (free[evicted] >= weight) revert JurorPoolFull();
            addWeight(leaf, 0, free[evicted]);
            delete leafOf[evicted];
            emit JurorLeft(evicted);
        }
        leafOwner[leaf] = msg.sender;
        leafOf[msg.sender] = leaf;
        addWeight(leaf, weight, 0);
        emit JurorJoined(msg.sender, leaf);
    }

    function optOutJuror() external {
        uint256 leaf = leafOf[msg.sender];
        if (leaf == 0) revert NotReady();
        addWeight(leaf, 0, free[msg.sender]);
        delete leafOf[msg.sender];
        delete leafOwner[leaf];
        holes.push(leaf);
        emit JurorLeft(msg.sender);
    }

    /// @notice The juror whose cumulative stake interval holds `seed` modulo the pool's total free stake.
    function pick(uint256 seed) external view returns (address) {
        uint256 total = prefix(MAXIMUM_JURORS);
        if (total == 0) return address(0);
        uint256 target = seed % total;
        uint256 position;
        for (uint256 step = MAXIMUM_JURORS; step != 0; step >>= 1) {
            uint256 next = position + step;
            if (next <= MAXIMUM_JURORS && tree[next] <= target) {
                position = next;
                target -= tree[next];
            }
        }
        return leafOwner[position + 1];
    }

    function jurorWeight() external view returns (uint256) {
        return prefix(MAXIMUM_JURORS);
    }

    function lock(address account, uint256 amount) external onlyProtocol {
        if (amount == 0 || amount > free[account]) revert InvalidAmount();
        setFree(account, free[account] - amount);
        locked[account] += amount;
        emit Locked(account, amount);
    }

    function unlock(address account, uint256 amount) external onlyProtocol {
        if (amount == 0) return;
        locked[account] -= amount;
        setFree(account, free[account] + amount);
        emit Unlocked(account, amount);
    }

    function slash(address account, uint256 amount, bytes32 pot) external onlyProtocol {
        if (amount == 0) return;
        locked[account] -= amount;
        totalStaked -= amount;
        pots[pot] += amount;
        totalPots += amount;
        emit Slashed(account, pot, amount);
    }

    function fundPot(bytes32 pot) external payable onlyProtocol {
        pots[pot] += msg.value;
        totalPots += msg.value;
    }

    /// @notice Credits at most what the pot holds and returns the amount credited.
    function payPot(bytes32 pot, address account, uint256 amount) external onlyProtocol returns (uint256 paid) {
        paid = amount < pots[pot] ? amount : pots[pot];
        if (paid == 0) return 0;
        pots[pot] -= paid;
        totalPots -= paid;
        credits[account] += paid;
        totalCredits += paid;
        emit PotPaid(pot, account, paid);
    }

    function burnPot(bytes32 pot) external onlyProtocol {
        uint256 amount = pots[pot];
        if (amount == 0) return;
        pots[pot] = 0;
        totalPots -= amount;
        totalBurned += amount;
        (bool success,) = BURN_ADDRESS.call{value: amount}("");
        if (!success) revert TransferFailed();
        emit PotBurned(pot, amount);
    }

    function setFree(address account, uint256 value) private {
        uint256 leaf = leafOf[account];
        if (leaf != 0) addWeight(leaf, value, free[account]);
        free[account] = value;
    }

    function addWeight(uint256 leaf, uint256 added, uint256 removed) private {
        for (uint256 i = leaf; i <= MAXIMUM_JURORS; i += i & (~i + 1)) {
            tree[i] = tree[i] + added - removed;
        }
    }

    function prefix(uint256 leaf) private view returns (uint256 sum) {
        for (uint256 i = leaf; i != 0; i -= i & (~i + 1)) {
            sum += tree[i];
        }
    }

    /// @dev Bounded by the pool size; runs only when the pool is full.
    function smallestLeaf() private view returns (uint256 smallest) {
        uint256 minimum = type(uint256).max;
        for (uint256 leaf = 1; leaf <= MAXIMUM_JURORS; ++leaf) {
            uint256 weight = free[leafOwner[leaf]];
            if (weight < minimum) {
                minimum = weight;
                smallest = leaf;
            }
        }
    }
}
