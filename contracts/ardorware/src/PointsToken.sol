// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

contract PointsToken {
    error NotPot(address caller);
    error TransferClosed(address from, address to);
    error NotProvider(address caller);
    error ResaleBound(address hook, address poolManager);
    error PotAlreadySet();

    event Transfer(address indexed from, address indexed to, uint256 amount);
    event Approval(address indexed owner, address indexed spender, uint256 amount);

    string public name;
    string public symbol;
    uint8 public constant decimals = 18;

    uint256 public totalSupply;
    mapping(address => uint256) public balanceOf;
    mapping(address => mapping(address => uint256)) public allowance;

    address public pot;
    address public hook;
    address public poolManager;
    address public immutable provider;
    bool public resaleOpen;
    address public deployer;

    constructor(address provider_, string memory name_, string memory symbol_) {
        if (provider_ == address(0)) revert NotProvider(provider_);
        provider = provider_;
        deployer = msg.sender;
        name = name_;
        symbol = symbol_;
    }

    function setPot(address next) external {
        if (msg.sender != deployer) revert NotPot(msg.sender);
        if (next == address(0) || pot != address(0)) revert PotAlreadySet();
        pot = next;
        deployer = address(0);
    }

    function setResale(bool open, address hook_, address poolManager_) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        if (hook == address(0)) {
            if (hook_ == address(0) || poolManager_ == address(0)) revert ResaleBound(hook_, poolManager_);
            hook = hook_;
            poolManager = poolManager_;
        } else if (hook_ != hook || poolManager_ != poolManager) {
            revert ResaleBound(hook_, poolManager_);
        }
        resaleOpen = open;
    }

    function mint(address to, uint256 amount) external {
        if (msg.sender != pot) revert NotPot(msg.sender);
        totalSupply += amount;
        balanceOf[to] += amount;
        emit Transfer(address(0), to, amount);
    }

    function burn(address from, uint256 amount) external {
        if (msg.sender != pot) revert NotPot(msg.sender);
        balanceOf[from] -= amount;
        totalSupply -= amount;
        emit Transfer(from, address(0), amount);
    }

    function approve(address spender, uint256 amount) external returns (bool) {
        allowance[msg.sender][spender] = amount;
        emit Approval(msg.sender, spender, amount);
        return true;
    }

    function transfer(address to, uint256 amount) external returns (bool) {
        _transfer(msg.sender, to, amount);
        return true;
    }

    function transferFrom(address from, address to, uint256 amount) external returns (bool) {
        uint256 allowed = allowance[from][msg.sender];
        if (allowed != type(uint256).max) allowance[from][msg.sender] = allowed - amount;
        _transfer(from, to, amount);
        return true;
    }

    function _transfer(address from, address to, uint256 amount) internal {
        if (!_open(from, to)) revert TransferClosed(from, to);
        // A holder cannot push points into the pool or the hook. The only successful
        // debit onto those addresses is a pull: msg.sender is the pool manager or the hook.
        if ((to == poolManager || to == hook) && msg.sender != poolManager && msg.sender != hook) {
            revert TransferClosed(from, to);
        }
        balanceOf[from] -= amount;
        balanceOf[to] += amount;
        emit Transfer(from, to, amount);
    }

    function _open(address from, address to) internal view returns (bool) {
        if (!resaleOpen) return false;
        if (to == poolManager || to == hook) return true;
        if (from == poolManager || from == hook) return true;
        return false;
    }
}
