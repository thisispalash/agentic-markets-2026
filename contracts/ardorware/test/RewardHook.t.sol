// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {Test} from "forge-std/Test.sol";
import {IHooks} from "@uniswap/v4-core/src/interfaces/IHooks.sol";
import {IPoolManager} from "@uniswap/v4-core/src/interfaces/IPoolManager.sol";
import {Hooks} from "@uniswap/v4-core/src/libraries/Hooks.sol";
import {CustomRevert} from "@uniswap/v4-core/src/libraries/CustomRevert.sol";
import {TickMath} from "@uniswap/v4-core/src/libraries/TickMath.sol";
import {SqrtPriceMath} from "@uniswap/v4-core/src/libraries/SqrtPriceMath.sol";
import {LiquidityAmounts} from "@uniswap/v4-periphery/src/libraries/LiquidityAmounts.sol";
import {Currency} from "@uniswap/v4-core/src/types/Currency.sol";
import {PoolKey} from "@uniswap/v4-core/src/types/PoolKey.sol";
import {PoolManager} from "@uniswap/v4-core/src/PoolManager.sol";
import {Floor} from "../src/Floor.sol";
import {PointsToken} from "../src/PointsToken.sol";
import {Pot} from "../src/Pot.sol";
import {RewardHook} from "../src/RewardHook.sol";
import {Splitter} from "../src/Splitter.sol";
import {TestUSDC} from "../src/TestUSDC.sol";
import {HookMiner} from "./HookMiner.sol";
import {PoolActor} from "./PoolActor.sol";

contract RewardHookTest is Test {
    PoolManager internal manager;
    PoolActor internal provider;
    PoolActor internal customer;
    PoolActor internal stranger;
    address internal other = address(0x07EE4);

    TestUSDC internal usdc;
    PointsToken internal points;
    Splitter internal splitter;
    Pot internal pot;
    RewardHook internal hook;
    PoolKey internal key;

    bool internal points0;
    int24 internal tickLower;
    int24 internal tickUpper;
    uint160 internal initSqrt;
    uint256 internal potUsdc;

    function setUp() public {
        manager = new PoolManager(address(this));
        provider = new PoolActor(manager);
        customer = new PoolActor(manager);
        stranger = new PoolActor(manager);

        usdc = new TestUSDC();
        points = new PointsToken(address(provider), "Reward Points", "RPTS");
        splitter = new Splitter(usdc, address(provider), address(this));
        pot = new Pot(usdc, points, splitter, address(provider), address(this), 100, 7 days);
        splitter.setPot(address(pot));
        points.setPot(address(pot));

        uint160 flags = Hooks.BEFORE_INITIALIZE_FLAG | Hooks.BEFORE_ADD_LIQUIDITY_FLAG | Hooks.AFTER_ADD_LIQUIDITY_FLAG
            | Hooks.BEFORE_REMOVE_LIQUIDITY_FLAG | Hooks.AFTER_REMOVE_LIQUIDITY_FLAG | Hooks.BEFORE_SWAP_FLAG
            | Hooks.AFTER_SWAP_FLAG;
        bytes memory args = abi.encode(manager, pot, points, address(provider));
        (address predicted, bytes32 salt) = HookMiner.find(address(this), flags, type(RewardHook).creationCode, args);
        hook = new RewardHook{salt: salt}(manager, pot, points, address(provider));
        assertEq(address(hook), predicted);
        assertEq(uint160(address(hook)) & Hooks.ALL_HOOK_MASK, hook.permissions());

        vm.startPrank(address(provider));
        pot.setHook(address(hook));
        points.setResale(true, address(hook), address(manager));
        hook.setCustomer(address(customer), true);
        vm.stopPrank();

        vm.prank(address(provider));
        pot.setExpirySeconds(1);
        _pay(other, bytes32("other"), 2_000_000, 2_000_000);
        vm.prank(address(provider));
        pot.setExpirySeconds(30 days);
        _pay(address(provider), bytes32("prov"), 1_000_000, 1_000_000);
        _pay(address(customer), bytes32("cust"), 1_000_000, 1_000_000);

        address lower = uint160(address(points)) < uint160(address(usdc)) ? address(points) : address(usdc);
        address upperAddr = lower == address(points) ? address(usdc) : address(points);
        key = PoolKey({
            currency0: Currency.wrap(lower),
            currency1: Currency.wrap(upperAddr),
            fee: 0,
            tickSpacing: 60,
            hooks: IHooks(address(hook))
        });
        points0 = Currency.unwrap(key.currency0) == address(points);

        uint256 per = Floor.usdcPerWholePoint(pot.usdcHeld(), pot.pointsAlive(), pot.pointsPerUsdc());
        uint160 limit = points0 ? Floor.sqrtPriceX96(per, 1e18) : Floor.sqrtPriceX96(1e18, per);
        int24 tick = TickMath.getTickAtSqrtPrice(limit);
        int24 initTick;
        if (points0) {
            while (TickMath.getSqrtPriceAtTick(tick) < limit) tick++;
            tickLower = _alignUp(tick, 60);
            initTick = tickLower + 60;
            tickUpper = tickLower + 60 * 20;
        } else {
            while (TickMath.getSqrtPriceAtTick(tick) > limit) tick--;
            tickUpper = _alignDown(tick, 60);
            initTick = tickUpper - 60;
            tickLower = tickUpper - 60 * 20;
        }
        assertTrue(tickLower < initTick && initTick < tickUpper);
        initSqrt = TickMath.getSqrtPriceAtTick(initTick);
        assertFalse(Floor.tooCheap(points0, initSqrt, per));
        uint160 cheap = TickMath.getSqrtPriceAtTick(points0 ? tickLower : tickUpper);
        assertFalse(Floor.tooCheap(points0, cheap, per));

        provider.initialize(key, initSqrt);
        provider.setPointsToken(address(points));
        customer.setPointsToken(address(points));
        stranger.setPointsToken(address(points));
        vm.prank(address(provider));
        points.approve(address(hook), type(uint256).max);
        vm.prank(address(customer));
        points.approve(address(hook), type(uint256).max);
        vm.prank(address(stranger));
        points.approve(address(hook), type(uint256).max);
        potUsdc = usdc.balanceOf(address(pot));
    }

    function test_nonProviderCannotAdd() public {
        _expectHook(
            IHooks.beforeAddLiquidity.selector, abi.encodeWithSelector(RewardHook.NotProvider.selector, address(customer))
        );
        customer.modify(key, _liq(1));
        assertEq(usdc.balanceOf(address(pot)), potUsdc);
    }

    function test_strangerSwapReverts() public {
        _pay(address(stranger), bytes32("stranger"), 100_000, 100_000);
        uint256 potBefore = usdc.balanceOf(address(pot));
        uint256 strangerPoints = points.balanceOf(address(stranger));
        uint256 managerPoints = points.balanceOf(address(manager));
        _expectHook(
            IHooks.beforeSwap.selector, abi.encodeWithSelector(RewardHook.SwapperNotCustomer.selector, address(stranger))
        );
        stranger.swap(key, _sell(10e18));
        assertEq(usdc.balanceOf(address(pot)), potBefore);
        assertEq(points.balanceOf(address(stranger)), strangerPoints);
        assertEq(points.balanceOf(address(manager)), managerPoints);
    }

    function test_resaleClosedBlocksSwap() public {
        vm.prank(address(provider));
        points.setResale(false, address(hook), address(manager));
        _expectHook(IHooks.beforeSwap.selector, abi.encodeWithSelector(RewardHook.ResaleClosed.selector));
        customer.swap(key, _sell(1e18));
        assertEq(usdc.balanceOf(address(pot)), potUsdc);
    }

    function test_expiryRaisesTheFloor() public {
        vm.warp(block.timestamp + 2);
        pot.settleExpired(other);
        uint256 per = Floor.usdcPerWholePoint(pot.usdcHeld(), pot.pointsAlive(), pot.pointsPerUsdc());
        assertEq(per, 20000);
        uint160 cheap = TickMath.getSqrtPriceAtTick(points0 ? tickLower : tickUpper);
        assertTrue(Floor.tooCheap(points0, cheap, per));
        assertEq(usdc.balanceOf(address(pot)), potUsdc);
        assertEq(pot.usdcHeld(), 4_000_000);
        assertEq(pot.pointsAlive(), 200);
    }

    /// A 20-point target is short by wei. The add still lands. Lots move by raw/1e18.
    /// The leftover wei stays in the pool and has no lot.
    function test_prescribedLiquidityIsFractional() public {
        uint256 potBefore = usdc.balanceOf(address(pot));
        uint256 provLive = pot.livePoints(address(provider));
        (uint128 liq, uint256 raw) = _quoted(20e18);
        assertGt(raw, 0);
        assertLt(raw, 20e18);
        assertTrue(raw % 1e18 != 0);
        usdc.mint(address(provider), 100_000_000);
        provider.modify(key, _liq(int256(uint256(liq))));
        uint256 whole = raw / 1e18;
        assertEq(pot.livePoints(address(provider)), provLive - whole);
        assertEq(pot.livePoints(address(manager)), whole);
        assertEq(points.balanceOf(address(manager)), raw);
        assertEq(usdc.balanceOf(address(pot)), potBefore);
        assertEq(pot.usdcHeld(), 4_000_000);
    }

    function test_seedFundsThePoolAndLeavesDust() public {
        vm.prank(address(provider));
        hook.setClerk(address(this));
        uint256 potBefore = usdc.balanceOf(address(pot));
        uint256 managerBefore = usdc.balanceOf(address(manager));
        usdc.mint(address(this), 1_000_000);
        usdc.approve(address(hook), 1_000_000);
        hook.seed(1_000_000);
        assertEq(usdc.balanceOf(address(pot)), potBefore);
        assertGt(usdc.balanceOf(address(manager)), managerBefore);
        uint256 stuck = usdc.balanceOf(address(hook));
        usdc.mint(address(this), 1);
        usdc.approve(address(hook), 1);
        hook.seed(1);
        assertGe(usdc.balanceOf(address(hook)), stuck);
        assertEq(usdc.balanceOf(address(pot)), potBefore);
    }

    function test_closedClerkSwapsAndOpenLetsTheCustomer() public {
        usdc.mint(address(provider), 100_000_000);
        (uint128 liq,) = _quoted(20e18);
        provider.modify(key, _liq(int256(uint256(liq))));

        PoolActor toll = new PoolActor(manager);
        toll.setPointsToken(address(points));
        vm.prank(address(toll));
        points.approve(address(hook), type(uint256).max);
        vm.prank(address(provider));
        hook.setClerk(address(toll));
        _pay(address(toll), bytes32("toll"), 1_000_000, 1_000_000);

        _expectHook(
            IHooks.beforeSwap.selector,
            abi.encodeWithSelector(RewardHook.SwapperNotCustomer.selector, address(customer))
        );
        customer.swap(key, _sell(1e18));

        // The pool starts one tick above the floor. Buy points first so a one-point
        // sale still ends above the floor.
        usdc.mint(address(toll), 10_000_000);
        toll.swap(key, _buy(1_000_000));
        toll.swap(key, _sell(1e18));
        assertEq(pot.livePoints(address(manager)) > 0, true);

        vm.prank(address(provider));
        hook.setPoolOpen(true);
        uint256 before = points.balanceOf(address(customer));
        customer.swap(key, _sell(1e18));
        assertLt(points.balanceOf(address(customer)), before);
    }

    function _quoted(uint256 target) internal view returns (uint128 liq, uint256 raw) {
        uint160 sqrtLower = TickMath.getSqrtPriceAtTick(tickLower);
        uint160 sqrtUpper = TickMath.getSqrtPriceAtTick(tickUpper);
        liq = points0
            ? LiquidityAmounts.getLiquidityForAmount0(initSqrt, sqrtUpper, target)
            : LiquidityAmounts.getLiquidityForAmount1(sqrtLower, initSqrt, target);
        int128 sized = int128(uint128(liq));
        int256 add0 = SqrtPriceMath.getAmount0Delta(initSqrt, sqrtUpper, sized);
        int256 add1 = SqrtPriceMath.getAmount1Delta(sqrtLower, initSqrt, sized);
        raw = points0 ? uint256(-add0) : uint256(-add1);
    }

    function _liq(int256 delta) internal view returns (IPoolManager.ModifyLiquidityParams memory) {
        return IPoolManager.ModifyLiquidityParams({
            tickLower: tickLower, tickUpper: tickUpper, liquidityDelta: delta, salt: bytes32(0)
        });
    }

    function _buy(uint256 raw) internal view returns (IPoolManager.SwapParams memory) {
        return IPoolManager.SwapParams({
            zeroForOne: !points0,
            amountSpecified: -int256(raw),
            sqrtPriceLimitX96: points0 ? TickMath.MAX_SQRT_PRICE - 1 : TickMath.MIN_SQRT_PRICE + 1
        });
    }

    function _sell(uint256 raw) internal view returns (IPoolManager.SwapParams memory) {
        return IPoolManager.SwapParams({
            zeroForOne: points0,
            amountSpecified: -int256(raw),
            sqrtPriceLimitX96: points0 ? TickMath.MIN_SQRT_PRICE + 1 : TickMath.MAX_SQRT_PRICE - 1
        });
    }

    function _pay(address payer, bytes32 id, uint256 price, uint256 rebate) internal {
        usdc.mint(address(splitter), price);
        splitter.account(id, payer, price, price - rebate, rebate);
        pot.mint(id, payer, rebate);
    }

    function _expectHook(bytes4 hookSelector, bytes memory inner) internal {
        vm.expectRevert(
            abi.encodeWithSelector(
                CustomRevert.WrappedError.selector,
                address(hook),
                hookSelector,
                inner,
                abi.encodeWithSelector(Hooks.HookCallFailed.selector)
            )
        );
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
