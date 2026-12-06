// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {FullMath} from "@uniswap/v4-core/src/libraries/FullMath.sol";

library Floor {
    error QuoteUnavailable();

    uint256 internal constant POINT = 1e18;
    uint256 internal constant ONE_USDC = 1_000_000;

    function usdcPerWholePoint(uint256 usdcHeld, uint256 pointsAlive, uint256 pointsPerUsdc)
        internal
        pure
        returns (uint256)
    {
        if (pointsAlive == 0 && usdcHeld == 0) {
            if (pointsPerUsdc == 0) revert QuoteUnavailable();
            return (ONE_USDC + pointsPerUsdc - 1) / pointsPerUsdc;
        }
        if (pointsAlive == 0) revert QuoteUnavailable();
        return usdcHeld / pointsAlive;
    }

    function sqrtPriceX96(uint256 amount1, uint256 amount0) internal pure returns (uint160) {
        uint256 ratioX192 = FullMath.mulDiv(amount1, uint256(1) << 192, amount0);
        return uint160(_sqrt(ratioX192));
    }

    function tooCheap(bool pointsIsCurrency0, uint160 sqrtPrice, uint256 usdcPerPoint) internal pure returns (bool) {
        if (usdcPerPoint == 0) return false;
        if (pointsIsCurrency0) {
            return sqrtPrice < sqrtPriceX96(usdcPerPoint, POINT);
        }
        return sqrtPrice > sqrtPriceX96(POINT, usdcPerPoint);
    }

    function _sqrt(uint256 x) private pure returns (uint256 y) {
        if (x == 0) return 0;
        uint256 z = (x + 1) / 2;
        y = x;
        while (z < y) {
            y = z;
            z = (x / z + z) / 2;
        }
    }
}
