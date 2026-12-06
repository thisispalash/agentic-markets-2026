// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

// Create2 deploys the hook from an externally owned account. The salt is mined
// against this contract's address so the hook lands on the permission bits.
contract Create2 {
    error DeployFailed();

    function deploy(bytes32 salt, bytes memory initCode) external returns (address addr) {
        assembly {
            addr := create2(0, add(initCode, 0x20), mload(initCode), salt)
        }
        if (addr == address(0)) revert DeployFailed();
    }
}
