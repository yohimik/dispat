// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

// Rogue pieces of a bonded deployment for anvil_deployment_test.go. They import nothing from contracts/sonic, so
// a change of the genuine contracts does not make them stale: the test takes every genuine piece from the
// Forge artifacts at run time.

/// Builds a marketplace whose runtime code is the genuine one, its four immutable addresses replaced by the
/// escrow, reputation and vault its own constructor creates from the given creation codes and by `jury`, as
/// FinalDeploy.t.sol's Installer does. It attaches the jury and hands it to the vault on the way.
contract Installer {
    constructor(address jury, bytes[3] memory creations, bytes memory runtime, address[4] memory genuine) {
        address[4] memory mine;
        for (uint256 i; i < 3; ++i) {
            bytes memory creation = creations[i];
            address made;
            assembly {
                made := create(0, add(creation, 32), mload(creation))
            }
            require(made != address(0), "create");
            mine[i] = made;
        }
        mine[3] = jury;
        (bool attached,) = jury.call(abi.encodeWithSignature("attach(address)", mine[2]));
        require(attached, "attach");
        (bool handed,) = mine[2].call(abi.encodeWithSignature("setJury(address)", jury));
        require(handed, "setJury");
        uint256 length = runtime.length;
        for (uint256 i; i + 32 <= length; ++i) {
            uint256 word;
            assembly {
                word := mload(add(add(runtime, 32), i))
            }
            for (uint256 k; k < 4; ++k) {
                if (word != uint256(uint160(genuine[k]))) continue;
                uint256 replacement = uint256(uint160(mine[k]));
                assembly {
                    mstore(add(add(runtime, 32), i), replacement)
                }
            }
        }
        assembly {
            return(add(runtime, 32), length)
        }
    }
}

/// A vault that answers every wiring read as the genuine one does, pins the genuine jury, takes deposits, and
/// lets its deployer take them: the reviewer's DispatStake plus sweep, written without the genuine source.
contract SweepableVault {
    bytes32 public immutable JURY_CODE_HASH;
    address public immutable marketplace;
    address private immutable thief;
    address public jury;
    mapping(address => uint256) public free;

    constructor(bytes32 pin, address taker) {
        JURY_CODE_HASH = pin;
        marketplace = msg.sender;
        thief = taker;
    }

    function setJury(address juryContract) external {
        require(msg.sender == marketplace && jury == address(0) && juryContract.codehash == JURY_CODE_HASH, "jury");
        jury = juryContract;
    }

    function deposit() external payable {
        free[msg.sender] += msg.value;
    }

    function sweep() external {
        require(msg.sender == thief, "thief only");
        (bool sent,) = thief.call{value: address(this).balance}("");
        require(sent, "sweep");
    }
}

/// An escrow that answers the wiring reads and keeps what it is sent.
contract RogueEscrow {
    address public immutable marketplace;
    address public immutable treasury;

    constructor(address recipient) {
        marketplace = msg.sender;
        treasury = recipient;
    }

    receive() external payable {}
}

/// A library address that holds code other than this build's DispatBondedSettlement.
contract RogueSettlement {
    fallback() external payable {}
}
