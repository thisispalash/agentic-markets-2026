// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {Test} from "forge-std/Test.sol";
import {TestUSDC} from "../src/TestUSDC.sol";
import {Splitter} from "../src/Splitter.sol";
import {PointsToken} from "../src/PointsToken.sol";

contract VectorsTest is Test {
    TestUSDC internal usdc;

    address internal provider = address(0xB0B);
    address internal clerk = address(0xC1E4);
    Splitter internal splitter;
    PointsToken internal points;

    function setUp() public {
        usdc = new TestUSDC();
        points = new PointsToken(provider);
        splitter = new Splitter(usdc, provider, clerk);
        splitter.setPot(address(0xB07));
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
        assertEq(usdc.balanceOf(address(0xB07)), 100_000);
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

    function test_holderTransferRevertsBeforeResale() public {
        points.setPot(address(this));
        points.mint(address(0xA11CE), 10e18);
        vm.prank(address(0xA11CE));
        vm.expectRevert();
        points.transfer(address(0xB0B), 1e18);
    }

    function test_onlyPotMints() public {
        points.setPot(address(this));
        vm.prank(address(0xA11CE));
        vm.expectRevert();
        points.mint(address(0xA11CE), 1);
    }

    function test_secondAccountReverts() public {
        usdc.mint(address(splitter), 2_000_000);
        vm.prank(clerk);
        splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
        vm.prank(clerk);
        vm.expectRevert();
        splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
    }
}
