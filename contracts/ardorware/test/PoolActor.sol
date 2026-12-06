// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {IPoolManager} from "@uniswap/v4-core/src/interfaces/IPoolManager.sol";
import {IUnlockCallback} from "@uniswap/v4-core/src/interfaces/callback/IUnlockCallback.sol";
import {PoolKey} from "@uniswap/v4-core/src/types/PoolKey.sol";
import {BalanceDelta} from "@uniswap/v4-core/src/types/BalanceDelta.sol";
import {Currency, CurrencyLibrary} from "@uniswap/v4-core/src/types/Currency.sol";
import {IERC20} from "forge-std/interfaces/IERC20.sol";

interface IPointsPull {
    function pullToManager(address from, uint256 amount) external;
}

contract PoolActor is IUnlockCallback {
    using CurrencyLibrary for Currency;

    IPoolManager public immutable manager;
    address public pointsToken;

    constructor(IPoolManager manager_) {
        manager = manager_;
    }

    function setPointsToken(address token) external {
        pointsToken = token;
    }

    function swap(PoolKey calldata key, IPoolManager.SwapParams calldata params) external returns (BalanceDelta delta) {
        bytes memory result = manager.unlock(abi.encode(uint8(1), abi.encode(key, params)));
        delta = abi.decode(result, (BalanceDelta));
    }

    function initialize(PoolKey calldata key, uint160 sqrtPriceX96) external returns (int24 tick) {
        tick = manager.initialize(key, sqrtPriceX96);
    }

    function modify(PoolKey calldata key, IPoolManager.ModifyLiquidityParams calldata params)
        external
        returns (BalanceDelta delta)
    {
        bytes memory result = manager.unlock(abi.encode(uint8(2), abi.encode(key, params)));
        delta = abi.decode(result, (BalanceDelta));
    }

    function unlockCallback(bytes calldata data) external returns (bytes memory) {
        require(msg.sender == address(manager), "not manager");
        (uint8 action, bytes memory args) = abi.decode(data, (uint8, bytes));
        if (action == 1) {
            (PoolKey memory swapKey, IPoolManager.SwapParams memory swapParams) =
                abi.decode(args, (PoolKey, IPoolManager.SwapParams));
            BalanceDelta swapDelta = manager.swap(swapKey, swapParams, "");
            _settle(swapKey, swapDelta);
            return abi.encode(swapDelta);
        }
        (PoolKey memory key, IPoolManager.ModifyLiquidityParams memory params) =
            abi.decode(args, (PoolKey, IPoolManager.ModifyLiquidityParams));
        (BalanceDelta delta,) = manager.modifyLiquidity(key, params, "");
        _settle(key, delta);
        return abi.encode(delta);
    }

    function _settle(PoolKey memory key, BalanceDelta delta) internal {
        _one(key, key.currency0, delta.amount0());
        _one(key, key.currency1, delta.amount1());
    }

    function _one(PoolKey memory key, Currency currency, int128 amount) internal {
        if (amount < 0) {
            manager.sync(currency);
            address token = Currency.unwrap(currency);
            uint256 owed = uint256(uint128(-amount));
            if (token == pointsToken) {
                // The points token rejects a holder's own push into the manager.
                // The hook pulls, so the token sees the hook as msg.sender.
                IPointsPull(address(key.hooks)).pullToManager(address(this), owed);
            } else {
                IERC20(token).transfer(address(manager), owed);
            }
            manager.settle();
        } else if (amount > 0) {
            manager.take(currency, address(this), uint256(uint128(amount)));
        }
    }
}
