// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {DispatEscrow} from "./DispatEscrow.sol";

/// @notice Optional two-step control over the commission account. Native S goes directly to the chosen recipient.
contract DispatTreasury {
    address public owner;
    address public pendingOwner;

    error Unauthorized();
    error InvalidOwner();
    error InvalidEscrow();

    event TransferStarted(address indexed owner, address indexed candidate);
    event OwnershipTransferred(address indexed previousOwner, address indexed owner);

    constructor(address initialOwner) {
        if (initialOwner == address(0) || initialOwner == address(this)) revert InvalidOwner();
        owner = initialOwner;
        emit OwnershipTransferred(address(0), initialOwner);
    }

    function transferOwnership(address candidate) external {
        if (msg.sender != owner) revert Unauthorized();
        if (candidate == address(0) || candidate == address(this)) revert InvalidOwner();
        pendingOwner = candidate;
        emit TransferStarted(owner, candidate);
    }

    function acceptOwnership() external {
        if (msg.sender != pendingOwner) revert Unauthorized();
        emit OwnershipTransferred(owner, msg.sender);
        owner = msg.sender;
        delete pendingOwner;
    }

    function withdraw(DispatEscrow escrow, address payable recipient) external {
        if (msg.sender != owner) revert Unauthorized();
        if (escrow.treasury() != address(this)) revert InvalidEscrow();
        escrow.withdraw(recipient);
    }
}
