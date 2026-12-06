// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {TestUSDC} from "./TestUSDC.sol";

contract Splitter {
    error PaymentAlreadyAccounted(bytes32 paymentId);
    error AmountsDoNotSum(uint256 fee, uint256 rebate, uint256 usdcAmount);
    error InsufficientUnattributed(uint256 have, uint256 need);
    error NotClerk(address caller);
    error NotProvider(address caller);
    error PotAlreadySet();
    error ZeroAmount();

    event Accounted(bytes32 indexed paymentId, address indexed payer, uint256 fee, uint256 rebate);
    event FeeWithdrawn(address indexed to, uint256 amount);

    TestUSDC public immutable usdc;
    address public immutable provider;
    address public clerk;
    address public pot;
    address public deployer;
    uint256 public feeBalance;
    mapping(bytes32 => uint256) public attributedRebate;
    mapping(bytes32 => bool) private accounted;

    constructor(TestUSDC usdc_, address provider_, address clerk_) {
        if (address(usdc_) == address(0) || provider_ == address(0) || clerk_ == address(0)) revert ZeroAmount();
        usdc = usdc_;
        provider = provider_;
        clerk = clerk_;
        deployer = msg.sender;
    }

    function setPot(address next) external {
        if (msg.sender != deployer) revert NotProvider(msg.sender);
        if (next == address(0) || pot != address(0)) revert PotAlreadySet();
        pot = next;
        deployer = address(0);
    }

    function account(bytes32 paymentId, address payer, uint256 usdcAmount, uint256 fee, uint256 rebate) external {
        if (msg.sender != clerk) revert NotClerk(msg.sender);
        if (pot == address(0) || usdcAmount == 0) revert ZeroAmount();
        if (accounted[paymentId]) revert PaymentAlreadyAccounted(paymentId);
        if (fee + rebate != usdcAmount) revert AmountsDoNotSum(fee, rebate, usdcAmount);
        uint256 unattributed = usdc.balanceOf(address(this)) - feeBalance;
        if (unattributed < usdcAmount) revert InsufficientUnattributed(unattributed, usdcAmount);
        accounted[paymentId] = true;
        attributedRebate[paymentId] = rebate;
        feeBalance += fee;
        if (rebate > 0) usdc.transfer(_rebateTo(), rebate);
        emit Accounted(paymentId, payer, fee, rebate);
    }

    function withdrawFees(address to, uint256 amount) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        if (to == address(0) || amount == 0 || amount > feeBalance) {
            revert InsufficientUnattributed(feeBalance, amount);
        }
        feeBalance -= amount;
        usdc.transfer(to, amount);
        emit FeeWithdrawn(to, amount);
    }

    /// @dev The pot's hook, read without importing Pot. Rebate USDC goes there once it is set,
    /// so the same tokens are not also left inside the pot.
    function _rebateTo() internal view returns (address) {
        (bool ok, bytes memory data) = pot.staticcall(abi.encodeWithSignature("hook()"));
        if (ok && data.length >= 32) {
            address hook = abi.decode(data, (address));
            if (hook != address(0)) return hook;
        }
        return pot;
    }

    function setClerk(address next) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        if (next == address(0)) revert NotClerk(next);
        clerk = next;
    }
}
