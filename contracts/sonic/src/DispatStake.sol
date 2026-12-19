// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

/// @notice Miners' and jurors' native-S stake for the bonded open market. Only the marketplace and its jury lock,
/// slash and pay; nobody else moves another account's stake. Slashed stake goes to a per-job pot that pays jurors
/// and bounties; what the pot keeps after a verdict is burned, so no party profits from a conviction.
contract DispatStake {
    /// @dev Longer than the longest bonded path: 7 d lifetime + 3 d challenge window + two jury rounds of at most
    /// 3 draws x (1 d commit + 1 h reveal) + the appeal window.
    /// @dev Longer than the longest bonded path: 7 d lifetime + 3 d challenge window + two jury rounds of at most
    /// 3 seedings x (1 h claims + 1 d commit + 1 h reveal) + the appeal window.
    uint64 public constant UNBONDING_SECONDS = 21 days;
    /// @dev The longest bonded job, from creation to resolution: 7 d lifetime + 3 d challenge window + two jury rounds
    /// of (1 h claims + 25 h commit + 1 h reveal), with an hour for seeding each + 1 d appeal window.
    uint64 private constant LONGEST_BONDED_SECONDS =
        7 days + 3 days + 2 * (1 hours + 25 hours + 1 hours + 1 hours) + 1 days;
    /// @dev Fails to compile unless stake leaving the juror pool stays in the vault until every job it could judge
    /// has ended: a bond counted at a job's creation is slashable until that job resolves.
    uint64 private constant UNBONDING_MARGIN = UNBONDING_SECONDS - LONGEST_BONDED_SECONDS;
    /// @dev The smallest seat lock: 11 juror fees of the 0.1 S fee floor.
    uint256 public constant MINIMUM_JUROR_BOND = 1.1 ether;
    address private constant BURN_ADDRESS = 0x000000000000000000000000000000000000dEaD;

    struct Checkpoint {
        uint64 since;
        uint192 bond;
    }

    address public immutable marketplace;
    address public jury;
    mapping(address => uint256) public free;
    mapping(address => uint256) public locked;
    mapping(address => uint256) public unbonding;
    mapping(address => uint64) public unbondingAt;
    mapping(address => uint256) public credits;
    mapping(bytes32 => uint256) public pots;
    /// @notice Stake a juror bonds to the pool; seats lock part of it.
    mapping(address => uint256) public jurorBond;
    mapping(address => uint256) public seatLocked;
    /// @dev Every voluntary bond change, so a case reads each juror's bond as it stood before the case opened.
    mapping(address => Checkpoint[]) private history;
    uint256 public totalBonded;
    uint256 public totalStaked;
    uint256 public totalCredits;
    uint256 public totalPots;
    uint256 public totalBurned;
    bool private withdrawing;

    error Unauthorized();
    error InvalidAmount();
    error NotReady();
    error TransferFailed();

    event Deposited(address indexed account, uint256 amount);
    event WithdrawalRequested(address indexed account, uint256 amount, uint64 unlockAt);
    event Withdrawn(address indexed account, address indexed recipient, uint256 amount);
    event Locked(address indexed account, uint256 amount);
    event Unlocked(address indexed account, uint256 amount);
    event Slashed(address indexed account, bytes32 indexed pot, uint256 amount);
    event PotPaid(bytes32 indexed pot, address indexed account, uint256 amount);
    event PotBurned(bytes32 indexed pot, uint256 amount);
    event JurorBonded(address indexed account, uint256 bond);

    constructor() {
        marketplace = msg.sender;
    }

    modifier onlyProtocol() {
        if (msg.sender != marketplace && (msg.sender != jury || jury == address(0))) revert Unauthorized();
        _;
    }

    modifier onlyJury() {
        if (msg.sender != jury || jury == address(0)) revert Unauthorized();
        _;
    }

    function setJury(address juryContract) external {
        if (msg.sender != marketplace || jury != address(0) || juryContract == address(0)) revert Unauthorized();
        jury = juryContract;
    }

    function deposit() external payable {
        if (msg.value == 0) revert InvalidAmount();
        free[msg.sender] += msg.value;
        totalStaked += msg.value;
        emit Deposited(msg.sender, msg.value);
    }

    /// @notice Moves free stake into unbonding; a later request restarts the delay for the whole amount.
    function requestWithdraw(uint256 amount) external {
        if (amount == 0 || amount > free[msg.sender]) revert InvalidAmount();
        free[msg.sender] -= amount;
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

    /// @notice Sets the account's juror bond, moving the difference from or to its free stake at once. A case
    /// counts only the bond that stood before the block it opened in, so a change never alters a known draw. A
    /// bond is zero or at least MINIMUM_JUROR_BOND and never below what its seats lock.
    function setJurorBond(uint256 bond) external {
        uint256 current = jurorBond[msg.sender];
        if (bond == current || bond != 0 && bond < MINIMUM_JUROR_BOND || bond < seatLocked[msg.sender]) {
            revert InvalidAmount();
        }
        if (bond > current) {
            if (bond - current > free[msg.sender]) revert InvalidAmount();
            free[msg.sender] -= bond - current;
            totalBonded += bond - current;
        } else {
            free[msg.sender] += current - bond;
            totalBonded -= current - bond;
        }
        jurorBond[msg.sender] = bond;
        Checkpoint[] storage changes = history[msg.sender];
        if (changes.length != 0 && changes[changes.length - 1].since == block.number) {
            changes[changes.length - 1].bond = uint192(bond);
        } else {
            changes.push(Checkpoint(uint64(block.number), uint192(bond)));
        }
        emit JurorBonded(msg.sender, bond);
    }

    /// @notice The account's bond as it stood before `blockNumber`: changes in that block or later are not seen.
    function bondBefore(address account, uint256 blockNumber) public view returns (uint256) {
        Checkpoint[] storage changes = history[account];
        uint256 low;
        uint256 high = changes.length;
        while (low < high) {
            uint256 middle = (low + high) / 2;
            if (changes[middle].since < blockNumber) low = middle + 1;
            else high = middle;
        }
        return low == 0 ? 0 : changes[low - 1].bond;
    }

    function lockSeat(address account, uint256 amount) external onlyJury {
        if (amount == 0 || jurorBond[account] - seatLocked[account] < amount) revert InvalidAmount();
        seatLocked[account] += amount;
    }

    function unlockSeat(address account, uint256 amount) external onlyJury {
        seatLocked[account] -= amount;
    }

    /// @notice Takes `amount` of a seat's lock into the pot and releases the rest of `lockAmount`.
    function slashSeat(address account, uint256 lockAmount, uint256 amount, bytes32 pot) external onlyJury {
        seatLocked[account] -= lockAmount;
        if (amount == 0) return;
        jurorBond[account] -= amount;
        totalBonded -= amount;
        toPot(account, amount, pot);
    }

    /// @notice Charges a juror that withheld a seat it drew, from its unlocked bond, then free and unbonding
    /// stake; returns what it took.
    function slashAbsent(address account, uint256 amount, bytes32 pot) external onlyJury returns (uint256 taken) {
        uint256 part = jurorBond[account] - seatLocked[account];
        part = part < amount ? part : amount;
        jurorBond[account] -= part;
        totalBonded -= part;
        taken = part;
        part = free[account] < amount - taken ? free[account] : amount - taken;
        free[account] -= part;
        taken += part;
        part = unbonding[account] < amount - taken ? unbonding[account] : amount - taken;
        unbonding[account] -= part;
        taken += part;
        if (taken != 0) toPot(account, taken, pot);
    }

    function lock(address account, uint256 amount) external onlyProtocol {
        if (amount == 0 || amount > free[account]) revert InvalidAmount();
        free[account] -= amount;
        locked[account] += amount;
        emit Locked(account, amount);
    }

    function unlock(address account, uint256 amount) external onlyProtocol {
        if (amount == 0) return;
        locked[account] -= amount;
        free[account] += amount;
        emit Unlocked(account, amount);
    }

    function slash(address account, uint256 amount, bytes32 pot) external onlyProtocol {
        if (amount == 0) return;
        locked[account] -= amount;
        toPot(account, amount, pot);
    }

    function toPot(address account, uint256 amount, bytes32 pot) private {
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
}
