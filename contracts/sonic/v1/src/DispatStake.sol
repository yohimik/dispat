// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

/// @dev The part of DispatJury the vault reads: the juror bond open bonded jobs reserved.
interface JuryReservations {
    function reserved() external view returns (uint256);
}

/// @notice Miners' and jurors' native-S stake for the bonded open market. Only the marketplace that created this
/// vault and the jury it attached (pinned by code hash) lock, slash and pay; nobody else moves another account's
/// stake. Slashed stake goes to a per-job pot that pays jurors and bounties; what the pot keeps after a verdict is
/// burned, so no party profits from a conviction.
contract DispatStake {
    /// @dev Stake leaving the vault waits longer than the longest bonded job, so a miner's or a juror's stake that
    /// a job could still charge is never withdrawn first (see UNBONDING_MARGIN).
    uint64 public constant UNBONDING_SECONDS = 21 days;
    /// @dev The longest a bonded job can open or continue a case, from its creation: 7 d lifetime, a disclosure no
    /// later than expiry, a 3 d challenge window, two jury rounds of (1 d to record a seed + 1 h claims + 25 h
    /// commit + 1 h reveal) and the 1 d appeal window between them: 15 d 6 h.
    uint64 public constant LONGEST_BONDED_SECONDS =
        7 days + 3 days + 2 * (1 days + 1 hours + 25 hours + 1 hours) + 1 days;
    /// @dev Fails to compile unless unbonding outlasts the longest bonded job.
    uint64 private constant UNBONDING_MARGIN = UNBONDING_SECONDS - LONGEST_BONDED_SECONDS;
    /// @notice A lowered juror bond stays lockable by seats this long: every job created while it counted can still
    /// seat it until that job can no longer open or continue a case.
    uint64 public constant JUROR_RELEASE_SECONDS = LONGEST_BONDED_SECONDS;
    /// @dev The smallest seat lock: 11 juror fees of the 0.1 S fee floor.
    uint256 public constant MINIMUM_JUROR_BOND = 1.1 ether;
    /// @notice keccak256 of DispatJury's runtime code; a test keeps it equal to the compiled jury. setJury accepts
    /// no other contract, so a marketplace cannot hand the vault to a jury of its deployer's choosing.
    bytes32 public constant JURY_CODE_HASH = 0xc2678f55d8e4c55d1730b285cc5bb9e881e05b528c59784a8b958991048a9926;
    address private constant BURN_ADDRESS = 0x000000000000000000000000000000000000dEaD;

    struct Checkpoint {
        uint64 since;
        uint192 bond;
    }

    enum ExecutionPositionState {
        Missing,
        Reserved,
        Committed,
        Retired
    }

    struct ExecutionPosition {
        ExecutionPositionState state;
        uint256 amount;
    }

    struct TimeoutPool {
        uint256 principal;
        bool finalized;
    }

    address public immutable marketplace;
    address public jury;
    mapping(address => uint256) public free;
    mapping(address => uint256) public locked;
    mapping(address => uint256) public unbonding;
    mapping(address => uint64) public unbondingAt;
    mapping(address => uint256) public credits;
    mapping(bytes32 => uint256) public pots;
    /// @notice The bond a juror holds in the pool: jobs created from the next block count it for tickets.
    mapping(address => uint256) public jurorBond;
    /// @notice Bond the juror lowered: no new job counts it, but seats may still lock it until releaseAt.
    mapping(address => uint256) public releasingBond;
    mapping(address => uint64) public releaseAt;
    mapping(address => uint256) public seatLocked;
    /// @dev Every change of each bond and of their total, so a job reads them as they stood before it was created.
    mapping(address => Checkpoint[]) private history;
    Checkpoint[] private totalHistory;
    uint256 public totalBonded;
    uint256 public totalReleasing;
    uint256 public totalStaked;
    uint256 public totalCredits;
    uint256 public totalPots;
    uint256 public totalBurned;
    bool private withdrawing;
    mapping(bytes32 => mapping(address => ExecutionPosition)) public executionPositions;
    mapping(bytes32 => TimeoutPool) public timeoutPools;
    uint256 public totalTimeoutHeld;
    mapping(bytes32 => uint256) private activeExecutionReserves;
    mapping(address => uint256) private taggedLocked;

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
    event JurorBondReleasing(address indexed account, uint256 releasing, uint64 releaseAt);
    event JurorBondReleased(address indexed account, uint256 amount);
    event JurySet(address indexed marketplace, address indexed jury);
    event SeatLocked(address indexed account, uint256 amount);
    event SeatUnlocked(address indexed account, uint256 amount);
    event ExecutionReserved(bytes32 indexed attempt, address indexed account, uint256 amount);
    event ExecutionConverted(bytes32 indexed attempt, address indexed account, uint256 amount);
    event ExecutionRetired(bytes32 indexed attempt, address indexed account, uint256 amount, uint256 debit);
    event ExecutionTimeoutCredited(bytes32 indexed attempt, address indexed account, uint256 amount);
    event ExecutionTimeoutAllocated(bytes32 indexed attempt, uint256 principal, uint256 burned);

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

    modifier onlyMarketplace() {
        if (msg.sender != marketplace) revert Unauthorized();
        _;
    }

    function setJury(address juryContract) external {
        if (msg.sender != marketplace || jury != address(0) || juryContract.codehash != JURY_CODE_HASH) {
            revert Unauthorized();
        }
        jury = juryContract;
        emit JurySet(msg.sender, juryContract);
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

    /// @notice Sets the account's juror bond. A rise takes stake that is leaving the pool first, then free stake. A
    /// cut stops counting for jobs created from the next block at once, but the stake stays lockable by seats until
    /// JUROR_RELEASE_SECONDS from now, so every job that counted it can still seat it; releaseJurorBond then frees
    /// it. A bond is zero or at least MINIMUM_JUROR_BOND.
    function setJurorBond(uint256 bond) external {
        uint256 current = jurorBond[msg.sender];
        if (bond == current || bond != 0 && bond < MINIMUM_JUROR_BOND) revert InvalidAmount();
        if (bond > current) {
            uint256 rise = bond - current;
            uint256 returning = releasingBond[msg.sender] < rise ? releasingBond[msg.sender] : rise;
            if (rise - returning > free[msg.sender]) revert InvalidAmount();
            free[msg.sender] -= rise - returning;
            releasingBond[msg.sender] -= returning;
            totalReleasing -= returning;
        } else {
            releasingBond[msg.sender] += current - bond;
            totalReleasing += current - bond;
            releaseAt[msg.sender] = uint64(block.timestamp) + JUROR_RELEASE_SECONDS;
            emit JurorBondReleasing(msg.sender, releasingBond[msg.sender], releaseAt[msg.sender]);
        }
        setBond(msg.sender, bond);
    }

    /// @notice Frees the account's lowered bond once its release time passed, except what seats still lock and what
    /// the pool needs to keep its lockable bond above the jury's reservations. Every reservation taken after the cut
    /// was covered by bond nobody had asked to release (DispatJury.admit), and every job reserved before it can no
    /// longer seat by then, so this cap binds only on a job nobody ended; the permissionless call that ends it
    /// releases the reservation.
    function releaseJurorBond() external {
        if (block.timestamp < releaseAt[msg.sender]) revert NotReady();
        uint256 unlocked = jurorBond[msg.sender] + releasingBond[msg.sender] - seatLocked[msg.sender];
        uint256 amount = releasingBond[msg.sender] < unlocked ? releasingBond[msg.sender] : unlocked;
        uint256 reserved = jury == address(0) ? 0 : JuryReservations(jury).reserved();
        uint256 spare = totalBonded + totalReleasing > reserved ? totalBonded + totalReleasing - reserved : 0;
        if (spare < amount) amount = spare;
        if (amount == 0) revert InvalidAmount();
        releasingBond[msg.sender] -= amount;
        totalReleasing -= amount;
        free[msg.sender] += amount;
        emit JurorBondReleased(msg.sender, amount);
    }

    /// @notice What seats can lock of the account: its bond and its lowered bond not yet released.
    function lockableBond(address account) external view returns (uint256) {
        return jurorBond[account] + releasingBond[account];
    }

    function setBond(address account, uint256 bond) private {
        totalBonded = totalBonded + bond - jurorBond[account];
        jurorBond[account] = bond;
        checkpoint(history[account], bond);
        checkpoint(totalHistory, totalBonded);
        emit JurorBonded(account, bond);
    }

    function checkpoint(Checkpoint[] storage changes, uint256 value) private {
        if (changes.length != 0 && changes[changes.length - 1].since == block.number) {
            changes[changes.length - 1].bond = uint192(value);
        } else {
            changes.push(Checkpoint(uint64(block.number), uint192(value)));
        }
    }

    /// @notice The account's bond as it stood before `blockNumber`: changes in that block or later are not seen.
    function bondBefore(address account, uint256 blockNumber) public view returns (uint256) {
        return valueBefore(history[account], blockNumber);
    }

    /// @notice The pool's total bond as it stood before `blockNumber`.
    function totalBondedBefore(uint256 blockNumber) external view returns (uint256) {
        return valueBefore(totalHistory, blockNumber);
    }

    function valueBefore(Checkpoint[] storage changes, uint256 blockNumber) private view returns (uint256) {
        uint256 low;
        uint256 high = changes.length;
        while (low < high) {
            uint256 middle = (low + high) / 2;
            if (changes[middle].since < blockNumber) low = middle + 1;
            else high = middle;
        }
        return low == 0 ? 0 : changes[low - 1].bond;
    }

    /// @notice Locks `amount` of the account's bond and lowered bond not yet locked by other seats, or all of it when
    /// less is free but at least `minimum`; returns what it locked.
    function lockSeat(address account, uint256 amount, uint256 minimum) external onlyJury returns (uint256 taken) {
        uint256 unlocked = jurorBond[account] + releasingBond[account] - seatLocked[account];
        taken = unlocked < amount ? unlocked : amount;
        if (taken == 0 || taken < minimum) revert InvalidAmount();
        seatLocked[account] += taken;
        emit SeatLocked(account, taken);
    }

    function unlockSeat(address account, uint256 amount) external onlyJury {
        releaseSeatLock(account, amount);
    }

    function releaseSeatLock(address account, uint256 amount) private {
        seatLocked[account] -= amount;
        emit SeatUnlocked(account, amount);
    }

    /// @notice Takes `amount` of a seat's lock into the pot and releases the rest of `lockAmount`. The lowered bond
    /// pays first; what the bond itself pays stops counting for later jobs.
    function slashSeat(address account, uint256 lockAmount, uint256 amount, bytes32 pot) external onlyJury {
        releaseSeatLock(account, lockAmount);
        if (amount == 0) return;
        uint256 releasing = releasingBond[account] < amount ? releasingBond[account] : amount;
        releasingBond[account] -= releasing;
        totalReleasing -= releasing;
        if (amount > releasing) setBond(account, jurorBond[account] - (amount - releasing));
        toPot(account, amount, pot);
    }

    function lock(address account, uint256 amount) external onlyProtocol {
        if (amount == 0 || amount > free[account]) revert InvalidAmount();
        free[account] -= amount;
        locked[account] += amount;
        emit Locked(account, amount);
    }

    function unlock(address account, uint256 amount) external onlyProtocol {
        if (amount == 0) return;
        if (amount > locked[account] - taggedLocked[account]) revert InvalidAmount();
        locked[account] -= amount;
        free[account] += amount;
        emit Unlocked(account, amount);
    }

    function slash(address account, uint256 amount, bytes32 pot) external onlyProtocol {
        if (amount == 0) return;
        if (amount > locked[account] - taggedLocked[account]) revert InvalidAmount();
        locked[account] -= amount;
        toPot(account, amount, pot);
    }

    /// @dev The marketplace proves readiness and computes the worst remaining rank before reserving free stake.
    function reserveExecution(bytes32 attempt, address account, uint256 amount) external onlyMarketplace {
        ExecutionPosition storage position = executionPositions[attempt][account];
        if (
            attempt == bytes32(0) || account == address(0) || amount == 0 || amount > free[account]
                || position.state != ExecutionPositionState.Missing || timeoutPools[attempt].finalized
        ) revert InvalidAmount();
        free[account] -= amount;
        position.state = ExecutionPositionState.Reserved;
        position.amount = amount;
        ++activeExecutionReserves[attempt];
        emit ExecutionReserved(attempt, account, amount);
    }

    /// @dev Converts the ledger's exact reserve at the canonical commitment rank. Free collateral is not an input.
    function convertExecutionReserve(bytes32 attempt, address account, uint256 reserve, uint256 amount)
        external
        onlyMarketplace
    {
        ExecutionPosition storage position = executionPositions[attempt][account];
        if (
            position.state != ExecutionPositionState.Reserved || position.amount != reserve || amount == 0
                || amount > reserve
        ) revert InvalidAmount();
        position.state = ExecutionPositionState.Committed;
        position.amount = amount;
        --activeExecutionReserves[attempt];
        taggedLocked[account] += amount;
        locked[account] += amount;
        free[account] += reserve - amount;
        emit ExecutionConverted(attempt, account, amount);
    }

    /// @dev The marketplace verifies the exit and derives its capped debit. A zero debit still consumes the tag.
    function retireExecutionReserve(bytes32 attempt, address account, uint256 reserve, uint256 debit)
        external
        onlyMarketplace
    {
        ExecutionPosition storage position = executionPositions[attempt][account];
        if (position.state != ExecutionPositionState.Reserved || position.amount != reserve || debit > reserve) {
            revert InvalidAmount();
        }
        position.state = ExecutionPositionState.Retired;
        position.amount = 0;
        --activeExecutionReserves[attempt];
        free[account] += reserve - debit;
        if (debit != 0) {
            totalStaked -= debit;
            timeoutPools[attempt].principal += debit;
            totalTimeoutHeld += debit;
        }
        emit ExecutionRetired(attempt, account, reserve, debit);
    }

    /// @dev Ordinary bonded settlement releases or slashes this exact committed lock to the existing verdict pot.
    function settleExecutionLock(bytes32 attempt, address account, uint256 slashAmount) external onlyMarketplace {
        ExecutionPosition storage position = executionPositions[attempt][account];
        uint256 amount = position.amount;
        if (position.state != ExecutionPositionState.Committed || slashAmount > amount) revert InvalidAmount();
        position.state = ExecutionPositionState.Retired;
        position.amount = 0;
        taggedLocked[account] -= amount;
        locked[account] -= amount;
        free[account] += amount - slashAmount;
        if (slashAmount != 0) toPot(account, slashAmount, attempt);
        emit ExecutionRetired(attempt, account, amount, slashAmount);
    }

    /// @dev Only the marketplace's final settlement supplies the verified V2 allocation. The vault independently
    /// requires the full native principal, isolated from ordinary verdict pots and allocated exactly once.
    function allocateExecutionTimeouts(
        bytes32 attempt,
        address[] calldata accounts,
        uint256[] calldata amounts,
        uint256 burnAmount
    ) external onlyMarketplace {
        TimeoutPool storage pool = timeoutPools[attempt];
        uint256 principal = pool.principal;
        if (
            attempt == bytes32(0) || pool.finalized || activeExecutionReserves[attempt] != 0
                || accounts.length != amounts.length || burnAmount > principal
        ) revert InvalidAmount();

        pool.finalized = true;
        pool.principal = 0;
        totalTimeoutHeld -= principal;
        uint256 remaining = principal - burnAmount;
        for (uint256 i; i < accounts.length; ++i) {
            uint256 amount = amounts[i];
            if (accounts[i] == address(0) || amount > remaining) revert InvalidAmount();
            if (amount == 0) continue;
            remaining -= amount;
            credits[accounts[i]] += amount;
            emit ExecutionTimeoutCredited(attempt, accounts[i], amount);
        }
        if (remaining != 0) revert InvalidAmount();
        totalCredits += principal - burnAmount;
        if (burnAmount != 0) burnNative(burnAmount);
        emit ExecutionTimeoutAllocated(attempt, principal, burnAmount);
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
        burnNative(amount);
        emit PotBurned(pot, amount);
    }

    function burnNative(uint256 amount) private {
        totalBurned += amount;
        (bool success,) = BURN_ADDRESS.call{value: amount}("");
        if (!success) revert TransferFailed();
    }
}
