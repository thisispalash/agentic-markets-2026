// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {IUnlockCallback} from "@uniswap/v4-core/src/interfaces/callback/IUnlockCallback.sol";
import {IHooks} from "@uniswap/v4-core/src/interfaces/IHooks.sol";
import {IPoolManager} from "@uniswap/v4-core/src/interfaces/IPoolManager.sol";
import {Hooks} from "@uniswap/v4-core/src/libraries/Hooks.sol";
import {StateLibrary} from "@uniswap/v4-core/src/libraries/StateLibrary.sol";
import {SqrtPriceMath} from "@uniswap/v4-core/src/libraries/SqrtPriceMath.sol";
import {TickMath} from "@uniswap/v4-core/src/libraries/TickMath.sol";
import {TransientStateLibrary} from "@uniswap/v4-core/src/libraries/TransientStateLibrary.sol";
import {BalanceDelta} from "@uniswap/v4-core/src/types/BalanceDelta.sol";
import {BeforeSwapDelta, BeforeSwapDeltaLibrary} from "@uniswap/v4-core/src/types/BeforeSwapDelta.sol";
import {Currency} from "@uniswap/v4-core/src/types/Currency.sol";
import {PoolId} from "@uniswap/v4-core/src/types/PoolId.sol";
import {PoolKey} from "@uniswap/v4-core/src/types/PoolKey.sol";
import {LiquidityAmounts} from "@uniswap/v4-periphery/src/libraries/LiquidityAmounts.sol";
import {Floor} from "./Floor.sol";
import {PointsToken} from "./PointsToken.sol";
import {Pot} from "./Pot.sol";
import {TestUSDC} from "./TestUSDC.sol";

/// @notice Floor on one v4 points/USDC pool. This periphery has no BaseHook, so the checks live on IHooks.
contract RewardHook is IHooks, IUnlockCallback {
    using StateLibrary for IPoolManager;
    using TransientStateLibrary for IPoolManager;

    error ResaleClosed();
    error NotProvider(address caller);
    error SwapperNotCustomer(address sender);
    error BelowPotRate(uint160 sqrtPriceX96, uint160 floorSqrtPriceX96);
    error WrongPair();
    error NotClerk(address caller);
    error ClerkAlreadySet();
    error WrongPool();
    error NotPoolManager();

    IPoolManager public immutable poolManager;
    Pot public immutable pot;
    PointsToken public immutable points;
    address public immutable provider;

    PoolKey public poolKey;
    bool public poolReady;
    bool public poolOpen;
    address public clerk;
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

    /// @notice Provider sets the tollgate clerk once. seed accepts only that address.
    function setClerk(address next) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        if (next == address(0)) revert NotClerk(next);
        if (clerk != address(0)) revert ClerkAlreadySet();
        clerk = next;
    }

    function setPoolOpen(bool open) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        poolOpen = open;
    }

    /// @notice Pulls usdcAmount from the clerk, then adds whole-point liquidity the provider owns.
    /// USDC that cannot fund a whole point of capacity stays here for the next call.
    /// The position is recorded to this hook because v4 credits msg.sender, and only the
    /// provider can add or remove through the hook checks. It is the provider's inventory.
    function seed(uint256 usdcAmount) external {
        if (msg.sender != clerk) revert NotClerk(msg.sender);
        if (!poolReady || usdcAmount == 0) return;
        TestUSDC token = pot.usdc();
        uint256 have = token.balanceOf(address(this));
        if (have < usdcAmount) token.transferFrom(msg.sender, address(this), usdcAmount - have);
        _seed(token.balanceOf(address(this)));
    }

    /// @notice The holder asks the hook to pull points into the pool manager during an unlock.
    /// A naked transfer to the manager reverts. This is the pull inside the callback.
    function pullToManager(address from, uint256 amount) external {
        if (msg.sender != from || amount == 0) revert NotProvider(msg.sender);
        if (!poolManager.isUnlocked()) revert ResaleClosed();
        points.transferFrom(from, address(poolManager), amount);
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
        if (sender != provider && sender != address(this)) revert NotProvider(sender);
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
        // Closed: only the tollgate clerk may swap, and only while it is serving a call.
        // Open: anyone may swap points for USDC without calling the API.
        // isCustomer stays the record of who has earned. It does not open the pool.
        if (!poolOpen && sender != clerk) revert SwapperNotCustomer(sender);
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
        uint256 whole = raw / 1e18;
        // Leftover wei stays in the pool and has no lot. That dust is accepted.
        if (whole == 0) return;
        if (pointsDelta < 0) pot.transferLots(caller, address(poolManager), whole);
        else pot.transferLots(address(poolManager), caller, whole);
    }

    function unlockCallback(bytes calldata data) external returns (bytes memory) {
        if (msg.sender != address(poolManager)) revert NotPoolManager();
        (int24 lower, int24 upper, uint128 liq) = abi.decode(data, (int24, int24, uint128));
        (BalanceDelta delta,) = poolManager.modifyLiquidity(
            poolKey,
            IPoolManager.ModifyLiquidityParams({
                tickLower: lower, tickUpper: upper, liquidityDelta: int256(uint256(liq)), salt: bytes32(0)
            }),
            ""
        );
        _settle(delta);
        return "";
    }

    function _seed(uint256 budget) internal {
        if (budget == 0) return;
        (int24 lower, int24 upper, bool points0) = _usdcBand();
        if (lower >= upper) return;
        uint160 sqrtLower = TickMath.getSqrtPriceAtTick(lower);
        uint160 sqrtUpper = TickMath.getSqrtPriceAtTick(upper);
        uint128 liqMax = points0
            ? LiquidityAmounts.getLiquidityForAmount1(sqrtLower, sqrtUpper, budget)
            : LiquidityAmounts.getLiquidityForAmount0(sqrtLower, sqrtUpper, budget);
        if (liqMax == 0) return;
        uint256 pointsRaw = points0
            ? SqrtPriceMath.getAmount0Delta(sqrtLower, sqrtUpper, liqMax, false)
            : SqrtPriceMath.getAmount1Delta(sqrtLower, sqrtUpper, liqMax, false);
        uint256 whole = pointsRaw / 1e18;
        if (whole == 0) return;
        uint128 liq = points0
            ? LiquidityAmounts.getLiquidityForAmount0(sqrtLower, sqrtUpper, whole * 1e18)
            : LiquidityAmounts.getLiquidityForAmount1(sqrtLower, sqrtUpper, whole * 1e18);
        if (liq == 0) return;
        uint256 usdcNeed = points0
            ? SqrtPriceMath.getAmount1Delta(sqrtLower, sqrtUpper, liq, true)
            : SqrtPriceMath.getAmount0Delta(sqrtLower, sqrtUpper, liq, true);
        if (usdcNeed == 0 || usdcNeed > budget) return;
        poolManager.unlock(abi.encode(lower, upper, liq));
    }

    /// @dev One tick of USDC-only liquidity on the floor side of the current price.
    /// No band means the price is already on the floor, so the USDC stays on the hook.
    function _usdcBand() internal view returns (int24 lower, int24 upper, bool points0) {
        (, int24 tick,,) = poolManager.getSlot0(poolKey.toId());
        points0 = Currency.unwrap(poolKey.currency0) == address(points);
        int24 spacing = poolKey.tickSpacing;
        uint256 per = Floor.usdcPerWholePoint(pot.usdcHeld(), pot.pointsAlive(), pot.pointsPerUsdc());
        uint160 floorSqrt = points0 ? Floor.sqrtPriceX96(per, 1e18) : Floor.sqrtPriceX96(1e18, per);
        int24 floorTick = TickMath.getTickAtSqrtPrice(floorSqrt);
        if (points0) {
            upper = _alignDown(tick, spacing);
            lower = upper - spacing;
            int24 floorAligned = _alignUp(floorTick, spacing);
            if (TickMath.getSqrtPriceAtTick(floorAligned) < floorSqrt) floorAligned += spacing;
            if (lower < floorAligned || lower >= upper) return (0, 0, points0);
        } else {
            lower = _alignUp(tick, spacing);
            upper = lower + spacing;
            int24 floorAligned = _alignDown(floorTick, spacing);
            if (TickMath.getSqrtPriceAtTick(floorAligned) > floorSqrt) floorAligned -= spacing;
            if (upper > floorAligned || lower >= upper) return (0, 0, points0);
        }
    }

    function _settle(BalanceDelta delta) internal {
        _pay(poolKey.currency0, delta.amount0());
        _pay(poolKey.currency1, delta.amount1());
    }

    function _pay(Currency currency, int128 amount) internal {
        if (amount < 0) {
            poolManager.sync(currency);
            TestUSDC(Currency.unwrap(currency)).transfer(address(poolManager), uint256(uint128(-amount)));
            poolManager.settle();
        } else if (amount > 0) {
            poolManager.take(currency, address(this), uint256(uint128(amount)));
        }
    }

    function _alignDown(int24 tick, int24 spacing) internal pure returns (int24) {
        int24 rem = tick % spacing;
        if (rem == 0) return tick;
        if (tick >= 0) return tick - rem;
        return tick - rem - spacing;
    }

    function _alignUp(int24 tick, int24 spacing) internal pure returns (int24) {
        int24 down = _alignDown(tick, spacing);
        return down == tick ? tick : down + spacing;
    }
}
