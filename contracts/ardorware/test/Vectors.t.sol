// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {Test} from "forge-std/Test.sol";
import {TestUSDC} from "../src/TestUSDC.sol";
import {Splitter} from "../src/Splitter.sol";
import {PointsToken} from "../src/PointsToken.sol";
import {Pot} from "../src/Pot.sol";

contract VectorsTest is Test {
    TestUSDC internal usdc;

    address internal provider = address(0xB0B);
    address internal clerk = address(0xC1E4);
    Splitter internal splitter;
    PointsToken internal points;
    Pot internal pot;

    function setUp() public {
        usdc = new TestUSDC();
        points = new PointsToken(provider, "Reward Points", "RPTS");
        splitter = new Splitter(usdc, provider, clerk);
        pot = new Pot(usdc, points, splitter, provider, clerk, 100, 7 days);
        splitter.setPot(address(pot));
        points.setPot(address(pot));
    }

    function test_usdcHasSixDecimals() public {
        assertEq(usdc.decimals(), 6);
        usdc.mint(address(this), 1_000_000);
        assertEq(usdc.balanceOf(address(this)), 1_000_000);
    }

    function test_accountSplitsFeeAndRebate() public {
        usdc.mint(address(splitter), 1_000_000);
        vm.prank(clerk);
        splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
        assertEq(splitter.feeBalance(), 900_000);
        assertEq(splitter.attributedRebate(bytes32("pay-1")), 100_000);
        assertEq(usdc.balanceOf(address(pot)), 100_000);
        assertEq(usdc.balanceOf(address(splitter)), 900_000);
    }

    function test_withdrawFeesOnlyAttributed() public {
        usdc.mint(address(splitter), 1_000_000);
        vm.prank(clerk);
        splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
        vm.prank(provider);
        splitter.withdrawFees(provider, 900_000);
        assertEq(usdc.balanceOf(provider), 900_000);
        assertEq(splitter.feeBalance(), 0);
        vm.prank(provider);
        vm.expectRevert();
        splitter.withdrawFees(provider, 1);
    }

    function test_nonClerkCannotAccount() public {
        usdc.mint(address(splitter), 1_000_000);
        vm.expectRevert();
        splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
    }

    function test_amountsMustSum() public {
        usdc.mint(address(splitter), 1_000_000);
        vm.prank(clerk);
        vm.expectRevert();
        splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 1, 1);
    }

    function test_secondAccountReverts() public {
        usdc.mint(address(splitter), 2_000_000);
        vm.prank(clerk);
        splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
        vm.prank(clerk);
        vm.expectRevert();
        splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
    }

    function test_holderTransferRevertsBeforeResale() public {
        _pay(address(0xA11CE), bytes32("xfer"), 100_000, 100_000);
        vm.prank(address(0xA11CE));
        vm.expectRevert();
        points.transfer(address(0xB0B), 1e18);
    }

    function test_onlyPotMints() public {
        vm.prank(address(0xA11CE));
        vm.expectRevert();
        points.mint(address(0xA11CE), 1);
    }

    function _pay(address payer, bytes32 id, uint256 price, uint256 rebate) internal {
        usdc.mint(address(splitter), price);
        vm.prank(clerk);
        splitter.account(id, payer, price, price - rebate, rebate);
        vm.prank(clerk);
        pot.mint(id, payer, rebate);
    }

    function test_vector1_emptyQuote() public {
        assertEq(pot.quote(1_000_000), 100);
    }

    function test_vector2_rebateMintsTen() public {
        _pay(address(0xA11CE), bytes32("v2"), 1_000_000, 100_000);
        assertEq(splitter.feeBalance(), 900_000);
        assertEq(pot.usdcHeld(), 100_000);
        assertEq(pot.livePoints(address(0xA11CE)), 10);
        assertEq(points.balanceOf(address(0xA11CE)), 10e18);
        assertEq(usdc.balanceOf(address(pot)), 100_000);
        vm.prank(provider);
        splitter.withdrawFees(provider, 900_000);
        assertEq(usdc.balanceOf(address(pot)), 100_000);
    }

    function test_vector3_tenMints() public {
        for (uint256 i = 0; i < 10; i++) {
            _pay(address(0xA11CE), bytes32(i + 1), 1_000_000, 1_000_000);
        }
        assertEq(pot.usdcHeld(), 10_000_000);
        assertEq(pot.pointsAlive(), 1000);
        assertEq(pot.quote(1_000_000), 100);
    }

    function test_vector4_expiryLeavesUsdc() public {
        vm.prank(provider);
        pot.setExpirySeconds(30 days);
        _pay(address(0xA11CE), bytes32("long"), 9_500_000, 9_500_000); // 950 points
        vm.prank(provider);
        pot.setExpirySeconds(1);
        _pay(address(0xA11CE), bytes32("short"), 500_000, 500_000); // 50 points
        vm.warp(block.timestamp + 2);
        pot.settleExpired(address(0xA11CE));
        assertEq(pot.usdcHeld(), 10_000_000);
        assertEq(usdc.balanceOf(address(pot)), 10_000_000);
        assertEq(pot.pointsAlive(), 950);
        assertEq(pot.livePoints(address(0xA11CE)), 950);
        assertEq(points.balanceOf(address(0xA11CE)), 950e18);
        assertEq(pot.quote(1_000_000), 95);
    }

    function test_vector5_burnLeavesRate() public {
        vm.prank(provider);
        pot.setExpirySeconds(30 days);
        _pay(address(0xA11CE), bytes32("long"), 9_500_000, 9_500_000);
        vm.prank(provider);
        pot.setExpirySeconds(1);
        _pay(address(0xA11CE), bytes32("short"), 500_000, 500_000);
        vm.warp(block.timestamp + 2);
        pot.settleExpired(address(0xA11CE));
        uint256 potUsdcBefore = usdc.balanceOf(address(pot));
        vm.prank(address(0xA11CE));
        pot.burn(bytes32("spend"), address(0xA11CE), 95);
        assertEq(pot.usdcHeld(), 9_000_000);
        assertEq(usdc.balanceOf(address(pot)), potUsdcBefore);
        assertEq(pot.pointsAlive(), 855);
        assertEq(pot.quote(1_000_000), 95);
    }

    function test_vector6_newMintWalksTowardPeg() public {
        vm.prank(provider);
        pot.setExpirySeconds(30 days);
        _pay(address(0xA11CE), bytes32("long"), 9_500_000, 9_500_000);
        vm.prank(provider);
        pot.setExpirySeconds(1);
        _pay(address(0xA11CE), bytes32("short"), 500_000, 500_000);
        vm.warp(block.timestamp + 2);
        pot.settleExpired(address(0xA11CE));
        vm.prank(address(0xA11CE));
        pot.burn(bytes32("spend"), address(0xA11CE), 95);
        vm.prank(provider);
        pot.setExpirySeconds(30 days);
        _pay(address(0xB0B2), bytes32("fresh"), 1_000_000, 1_000_000);
        assertEq(pot.usdcHeld(), 10_000_000);
        assertEq(pot.pointsAlive(), 955);
        assertEq(pot.quote(1_000_000), 96);
    }

    function test_vector7_burnOnce() public {
        _pay(address(0xA11CE), bytes32("cash"), 1_000_000, 1_000_000);
        vm.prank(address(0xA11CE));
        pot.burn(bytes32("spend"), address(0xA11CE), 10);
        vm.prank(address(0xA11CE));
        vm.expectRevert();
        pot.burn(bytes32("spend"), address(0xA11CE), 10);
        assertEq(pot.livePoints(address(0xA11CE)), 90);
    }

    function test_vector8_notTheStickerPrice() public {
        _pay(address(0xA11CE), bytes32("v8"), 1_000_000, 100_000);
        assertEq(pot.livePoints(address(0xA11CE)), 10);
        assertEq(points.balanceOf(address(0xA11CE)), 10e18);
    }

    function test_vector9_sweep() public {
        vm.prank(provider);
        pot.setExpirySeconds(1);
        _pay(address(0xA11CE), bytes32("v9"), 1_000_000, 1_000_000);
        vm.expectRevert();
        pot.sweep();
        vm.warp(block.timestamp + 2);
        pot.settleExpired(address(0xA11CE));
        pot.sweep();
        assertEq(usdc.balanceOf(provider), 1_000_000);
        assertEq(pot.usdcHeld(), 0);
        assertEq(usdc.balanceOf(address(pot)), 0);
        pot.sweep();
        assertEq(usdc.balanceOf(provider), 1_000_000);
    }

    function test_soonestLotBurnsFirst() public {
        vm.prank(provider);
        pot.setExpirySeconds(10);
        _pay(address(0xA11CE), bytes32("early"), 100_000, 100_000); // 10 points, expires sooner
        vm.prank(provider);
        pot.setExpirySeconds(30 days);
        _pay(address(0xA11CE), bytes32("later"), 100_000, 100_000); // 10 points
        vm.prank(address(0xA11CE));
        pot.burn(bytes32("spend-early"), address(0xA11CE), 10);
        vm.warp(block.timestamp + 11);
        pot.settleExpired(address(0xA11CE));
        // The burn took the soon lot. The later lot is still live, so expiry clears nothing.
        assertEq(pot.livePoints(address(0xA11CE)), 10);
        assertEq(pot.pointsAlive(), 10);
    }

    function test_nonClerkMintReverts() public {
        usdc.mint(address(splitter), 100_000);
        vm.prank(clerk);
        splitter.account(bytes32("x"), address(0xA11CE), 100_000, 0, 100_000);
        vm.expectRevert();
        pot.mint(bytes32("x"), address(0xA11CE), 100_000);
    }

    function test_mintWithoutAttributionReverts() public {
        vm.prank(clerk);
        vm.expectRevert();
        pot.mint(bytes32("missing"), address(0xA11CE), 100_000);
    }

    function test_burnedTopic() public pure {
        assertEq(
            keccak256("Burned(bytes32,address,uint256,uint256)"),
            0x3187123ab5e689048d13e73f57109981a73f794e6be438986401ebfd9e940f9a
        );
    }

    function test_quoteRevertsWhenOnlyUsdcRemains() public {
        vm.prank(provider);
        pot.setExpirySeconds(1);
        _pay(address(0xA11CE), bytes32("q"), 1_000_000, 1_000_000);
        vm.warp(block.timestamp + 2);
        pot.settleExpired(address(0xA11CE));
        vm.expectRevert();
        pot.quote(1_000_000);
    }

    function test_transferLotsMovesSoonestFirst() public {
        address seller = address(0xA11CE);
        address inventory = address(0xF00D);
        vm.prank(provider);
        pot.setHook(address(this));
        vm.prank(provider);
        points.setResale(true, address(this), inventory);
        vm.prank(provider);
        pot.setExpirySeconds(10);
        _pay(seller, bytes32("early"), 100_000, 100_000); // 10 points
        vm.prank(provider);
        pot.setExpirySeconds(30 days);
        _pay(seller, bytes32("later"), 100_000, 100_000); // 10 points
        uint256 held = pot.usdcHeld();
        uint256 alive = pot.pointsAlive();
        pot.transferLots(seller, inventory, 10);
        assertEq(pot.livePoints(seller), 10);
        assertEq(pot.livePoints(inventory), 10);
        assertEq(pot.usdcHeld(), held);
        assertEq(pot.pointsAlive(), alive);
        assertEq(points.balanceOf(seller), 20e18);
        vm.warp(block.timestamp + 11);
        // The moved lot kept the early expiry. Do not settleExpired(inventory):
        // inventory is the pool manager, and that call must revert.
        assertEq(pot.livePoints(inventory), 0);
        assertEq(pot.livePoints(seller), 10);
        assertEq(pot.pointsAlive(), 20);
    }

    function test_strangerCannotTransferLots() public {
        vm.prank(provider);
        pot.setHook(address(0xBEEF));
        vm.expectRevert();
        pot.transferLots(address(0xA11CE), address(0xB0B), 1);
    }

    function test_settleExpiredRejectsPoolManager() public {
        vm.prank(provider);
        points.setResale(true, address(0xBEEF), address(0xF00));
        vm.expectRevert();
        pot.settleExpired(address(0xF00));
    }

    function test_holderCannotPushIntoThePool() public {
        address inventory = address(0xF00);
        vm.prank(provider);
        points.setResale(true, address(0xBEEF), inventory);
        _pay(address(this), bytes32("lp"), 100_000, 100_000);
        vm.expectRevert();
        points.transfer(inventory, 10e18);
        points.approve(inventory, type(uint256).max);
        vm.prank(inventory);
        points.transferFrom(address(this), inventory, 10e18);
        assertEq(points.balanceOf(inventory), 10e18);
        vm.prank(inventory);
        points.transfer(address(0xA11CE), 1e18);
        assertEq(points.balanceOf(address(0xA11CE)), 1e18);
    }

    function test_burnHarvestsExpiredBeforePricing() public {
        vm.prank(provider);
        pot.setExpirySeconds(30 days);
        _pay(address(0xB0B2), bytes32("other"), 1_000_000, 1_000_000); // 100 points stay
        vm.prank(provider);
        pot.setExpirySeconds(1);
        _pay(address(0xA11CE), bytes32("short"), 1_000_000, 1_000_000); // 100 points expire
        vm.prank(provider);
        pot.setExpirySeconds(30 days);
        _pay(address(0xA11CE), bytes32("long"), 1_000_000, 1_000_000); // 100 points live
        vm.warp(block.timestamp + 2);
        vm.prank(address(0xA11CE));
        vm.expectRevert();
        pot.burn(bytes32("too-much"), address(0xA11CE), 101);
        vm.prank(address(0xA11CE));
        pot.burn(bytes32("spend"), address(0xA11CE), 100);
        assertEq(pot.livePoints(address(0xA11CE)), 0);
        assertEq(pot.pointsAlive(), 100);
        assertEq(pot.usdcHeld(), 1_500_000);
        assertEq(pot.quote(1_000_000), 67);
        assertEq(points.balanceOf(address(0xA11CE)), 0);
    }

    function test_harvestPoolManagerLeavesTokens() public {
        address inventory = address(0xF00D);
        vm.prank(provider);
        pot.setHook(address(this));
        vm.prank(provider);
        points.setResale(true, address(this), inventory);
        vm.prank(provider);
        pot.setExpirySeconds(1);
        _pay(inventory, bytes32("inv"), 100_000, 100_000);
        vm.warp(block.timestamp + 2);
        uint256 bal = points.balanceOf(inventory);
        pot.harvest(inventory);
        assertEq(pot.pointsAlive(), 0);
        assertEq(pot.livePoints(inventory), 0);
        assertEq(points.balanceOf(inventory), bal);
        vm.expectRevert();
        pot.settleExpired(inventory);
    }

    function test_rebateUsdcGoesToTheHookAndSweepLeavesIt() public {
        vm.prank(provider);
        pot.setHook(address(0xBEEF));
        vm.prank(provider);
        pot.setExpirySeconds(1);
        usdc.mint(address(splitter), 1_000_000);
        vm.prank(clerk);
        splitter.account(bytes32("hooked"), address(0xA11CE), 1_000_000, 0, 1_000_000);
        assertEq(usdc.balanceOf(address(0xBEEF)), 1_000_000);
        assertEq(usdc.balanceOf(address(pot)), 0);
        vm.prank(clerk);
        pot.mint(bytes32("hooked"), address(0xA11CE), 1_000_000);
        assertEq(pot.usdcHeld(), 1_000_000);
        assertEq(usdc.balanceOf(address(pot)), 0);
        vm.warp(block.timestamp + 2);
        pot.settleExpired(address(0xA11CE));
        pot.sweep();
        assertEq(usdc.balanceOf(provider), 0);
        assertEq(usdc.balanceOf(address(0xBEEF)), 1_000_000);
        assertEq(pot.usdcHeld(), 0);
    }

    function test_pegChangeDoesNotRewriteLots() public {
        _pay(address(0xA11CE), bytes32("old"), 100_000, 100_000);
        vm.prank(provider);
        pot.setPointsPerUsdc(50);
        assertEq(pot.livePoints(address(0xA11CE)), 10);
        _pay(address(0xA11CE), bytes32("new"), 100_000, 100_000);
        assertEq(pot.livePoints(address(0xA11CE)), 15);
    }
}
