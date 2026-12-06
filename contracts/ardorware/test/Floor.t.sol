// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {Test} from "forge-std/Test.sol";
import {Floor} from "../src/Floor.sol";

contract FloorTest is Test {
    function test_emptyPeg() public pure {
        assertEq(Floor.usdcPerWholePoint(0, 0, 100), 10000);
    }

    function test_liveBook() public pure {
        assertEq(Floor.usdcPerWholePoint(10_000_000, 950, 100), 10526);
    }

    function test_usdcWithoutPointsReverts() public {
        vm.expectRevert(Floor.QuoteUnavailable.selector);
        this.usdcWithoutPoints();
    }

    function usdcWithoutPoints() external pure {
        Floor.usdcPerWholePoint(1, 0, 100);
    }

    function test_pointsCurrency0EqualIsNotCheap() public pure {
        uint160 limit = Floor.sqrtPriceX96(10000, 1e18);
        assertFalse(Floor.tooCheap(true, limit, 10000));
        assertTrue(Floor.tooCheap(true, limit - 1, 10000));
    }

    function test_pointsCurrency1EqualIsNotCheap() public pure {
        uint160 cap = Floor.sqrtPriceX96(1e18, 10000);
        assertFalse(Floor.tooCheap(false, cap, 10000));
        assertTrue(Floor.tooCheap(false, cap + 1, 10000));
    }

    function test_zeroUsdcPerPointIsNotCheap() public pure {
        uint160 limit = Floor.sqrtPriceX96(10000, 1e18);
        assertFalse(Floor.tooCheap(true, limit, 0));
    }
}
