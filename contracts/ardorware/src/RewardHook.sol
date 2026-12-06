// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {IHooks} from "@uniswap/v4-core/src/interfaces/IHooks.sol";
import {IPoolManager} from "@uniswap/v4-core/src/interfaces/IPoolManager.sol";
import {Hooks} from "@uniswap/v4-core/src/libraries/Hooks.sol";
import {StateLibrary} from "@uniswap/v4-core/src/libraries/StateLibrary.sol";
import {TickMath} from "@uniswap/v4-core/src/libraries/TickMath.sol";
import {BalanceDelta} from "@uniswap/v4-core/src/types/BalanceDelta.sol";
import {BeforeSwapDelta, BeforeSwapDeltaLibrary} from "@uniswap/v4-core/src/types/BeforeSwapDelta.sol";
import {Currency} from "@uniswap/v4-core/src/types/Currency.sol";
import {PoolId} from "@uniswap/v4-core/src/types/PoolId.sol";
import {PoolKey} from "@uniswap/v4-core/src/types/PoolKey.sol";
import {Floor} from "./Floor.sol";
import {PointsToken} from "./PointsToken.sol";
import {Pot} from "./Pot.sol";

/// @notice Floor on one v4 points/USDC pool. This periphery has no BaseHook, so the checks live on IHooks.
contract RewardHook is IHooks {
    using StateLibrary for IPoolManager;

    error ResaleClosed();
    error NotProvider(address caller);
    error SwapperNotCustomer(address sender);
    error BelowPotRate(uint160 sqrtPriceX96, uint160 floorSqrtPriceX96);
    error FractionalPoints(uint256 raw);
    error WrongPair();
    error WrongPool();
    error NotPoolManager();

    IPoolManager public immutable poolManager;
    Pot public immutable pot;
    PointsToken public immutable points;
    address public immutable provider;

    PoolKey public poolKey;
    bool public poolReady;
    mapping(address => bool) public isCustomer;

    constructor(IPoolManager poolManager_, Pot pot_, PointsToken points_, address provider_) {
        poolManager = poolManager_;
        pot = pot_;
        points = points_;
        provider = provider_;
        Hooks.validateHookPermissions(IHooks(address(this)), getHookPermissions());
    }

    function permissions() public pure returns (uint160) {
        return Hooks.BEFORE_INITIALIZE_FLAG | Hooks.BEFORE_ADD_LIQUIDITY_FLAG | Hooks.AFTER_ADD_LIQUIDITY_FLAG
            | Hooks.BEFORE_REMOVE_LIQUIDITY_FLAG | Hooks.AFTER_REMOVE_LIQUIDITY_FLAG | Hooks.BEFORE_SWAP_FLAG
            | Hooks.AFTER_SWAP_FLAG;
    }

    function getHookPermissions() public pure returns (Hooks.Permissions memory) {
        return Hooks.Permissions({
            beforeInitialize: true,
            afterInitialize: false,
            beforeAddLiquidity: true,
            afterAddLiquidity: true,
            beforeRemoveLiquidity: true,
            afterRemoveLiquidity: true,
            beforeSwap: true,
            afterSwap: true,
            beforeDonate: false,
            afterDonate: false,
            beforeSwapReturnDelta: false,
            afterSwapReturnDelta: false,
            afterAddLiquidityReturnDelta: false,
            afterRemoveLiquidityReturnDelta: false
        });
    }

    function setCustomer(address who, bool allowed) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        isCustomer[who] = allowed;
    }

    function beforeInitialize(address sender, PoolKey calldata key, uint160 sqrtPriceX96)
        external
        returns (bytes4)
    {
        _onlyManager();
        if (poolReady) revert WrongPool();
        bool points0 = _pair(key);
        if (sender != provider) revert NotProvider(sender);
        _revertIfCheap(points0, sqrtPriceX96);
        poolKey = key;
        poolReady = true;
        return IHooks.beforeInitialize.selector;
    }

    function afterInitialize(address, PoolKey calldata, uint160, int24) external pure returns (bytes4) {
        return IHooks.afterInitialize.selector;
    }

    function beforeAddLiquidity(
        address sender,
        PoolKey calldata key,
        IPoolManager.ModifyLiquidityParams calldata params,
        bytes calldata
    ) external returns (bytes4) {
        _onlyManager();
        _known(key);
        if (!points.resaleOpen()) revert ResaleClosed();
        if (sender != provider) revert NotProvider(sender);
        bool points0 = _points0(key);
        int24 edge = points0 ? params.tickLower : params.tickUpper;
        _revertIfCheap(points0, TickMath.getSqrtPriceAtTick(edge));
        return IHooks.beforeAddLiquidity.selector;
    }

    function afterAddLiquidity(
        address sender,
        PoolKey calldata key,
        IPoolManager.ModifyLiquidityParams calldata,
        BalanceDelta delta,
        BalanceDelta,
        bytes calldata
    ) external returns (bytes4, BalanceDelta) {
        _onlyManager();
        _known(key);
        _movePoints(sender, key, delta);
        return (IHooks.afterAddLiquidity.selector, BalanceDelta.wrap(0));
    }

    function beforeRemoveLiquidity(
        address sender,
        PoolKey calldata key,
        IPoolManager.ModifyLiquidityParams calldata,
        bytes calldata
    ) external returns (bytes4) {
        _onlyManager();
        _known(key);
        if (sender != provider) revert NotProvider(sender);
        return IHooks.beforeRemoveLiquidity.selector;
    }

    function afterRemoveLiquidity(
        address sender,
        PoolKey calldata key,
        IPoolManager.ModifyLiquidityParams calldata,
        BalanceDelta delta,
        BalanceDelta,
        bytes calldata
    ) external returns (bytes4, BalanceDelta) {
        _onlyManager();
        _known(key);
        _movePoints(sender, key, delta);
        return (IHooks.afterRemoveLiquidity.selector, BalanceDelta.wrap(0));
    }

    function beforeSwap(address sender, PoolKey calldata key, IPoolManager.SwapParams calldata, bytes calldata)
        external
        returns (bytes4, BeforeSwapDelta, uint24)
    {
        _onlyManager();
        _known(key);
        if (!points.resaleOpen()) revert ResaleClosed();
        if (!isCustomer[sender]) revert SwapperNotCustomer(sender);
        return (IHooks.beforeSwap.selector, BeforeSwapDeltaLibrary.ZERO_DELTA, 0);
    }

    function afterSwap(
        address sender,
        PoolKey calldata key,
        IPoolManager.SwapParams calldata,
        BalanceDelta delta,
        bytes calldata
    ) external returns (bytes4, int128) {
        _onlyManager();
        _known(key);
        (uint160 sqrtPriceX96,,,) = poolManager.getSlot0(key.toId());
        _revertIfCheap(_points0(key), sqrtPriceX96);
        _movePoints(sender, key, delta);
        return (IHooks.afterSwap.selector, 0);
    }

    function beforeDonate(address, PoolKey calldata, uint256, uint256, bytes calldata) external pure returns (bytes4) {
        return IHooks.beforeDonate.selector;
    }

    function afterDonate(address, PoolKey calldata, uint256, uint256, bytes calldata) external pure returns (bytes4) {
        return IHooks.afterDonate.selector;
    }

    function _onlyManager() internal view {
        if (msg.sender != address(poolManager)) revert NotPoolManager();
    }

    function _pair(PoolKey calldata key) internal view returns (bool points0) {
        address c0 = Currency.unwrap(key.currency0);
        address c1 = Currency.unwrap(key.currency1);
        address pointsAddr = address(points);
        address usdc = address(pot.usdc());
        points0 = c0 == pointsAddr;
        bool points1 = c1 == pointsAddr;
        bool matched = (points0 && c1 == usdc) || (points1 && c0 == usdc);
        if (!matched) revert WrongPair();
    }

    function _points0(PoolKey calldata key) internal view returns (bool) {
        return Currency.unwrap(key.currency0) == address(points);
    }

    function _known(PoolKey calldata key) internal view {
        if (!poolReady || PoolId.unwrap(key.toId()) != PoolId.unwrap(poolKey.toId())) revert WrongPool();
    }

    function _revertIfCheap(bool points0, uint160 sqrtPrice) internal view {
        uint256 per = Floor.usdcPerWholePoint(pot.usdcHeld(), pot.pointsAlive(), pot.pointsPerUsdc());
        if (!Floor.tooCheap(points0, sqrtPrice, per)) return;
        uint160 floorSqrt = points0 ? Floor.sqrtPriceX96(per, 1e18) : Floor.sqrtPriceX96(1e18, per);
        revert BelowPotRate(sqrtPrice, floorSqrt);
    }

    function _movePoints(address caller, PoolKey calldata key, BalanceDelta delta) internal {
        int128 pointsDelta = _points0(key) ? delta.amount0() : delta.amount1();
        if (pointsDelta == 0) return;
        uint256 raw = pointsDelta < 0 ? uint256(uint128(-pointsDelta)) : uint256(uint128(pointsDelta));
        if (raw % 1e18 != 0) revert FractionalPoints(raw);
        uint256 whole = raw / 1e18;
        if (pointsDelta < 0) pot.transferLots(caller, address(poolManager), whole);
        else pot.transferLots(address(poolManager), caller, whole);
    }
}
