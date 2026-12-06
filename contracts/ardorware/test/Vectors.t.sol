// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {Test} from "forge-std/Test.sol";
import {TestUSDC} from "../src/TestUSDC.sol";

contract VectorsTest is Test {
    TestUSDC internal usdc;

    function setUp() public {
        usdc = new TestUSDC();
    }

    function test_usdcHasSixDecimals() public {
        assertEq(usdc.decimals(), 6);
        usdc.mint(address(this), 1_000_000);
        assertEq(usdc.balanceOf(address(this)), 1_000_000);
    }
}
