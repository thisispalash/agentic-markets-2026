# Ardorware

Reward contracts for one provider. Tollgate pays USDC into the splitter. The splitter keeps the fee and forwards the rebate to the pot. The pot mints expiring points. A separate Uniswap v4 pool is the resale market.

| Contract | Role |
| --- | --- |
| `Splitter` | `account` splits a USDC payment into a provider fee and a pot rebate |
| `Pot` | Quotes the points price, mints expiring lots, burns them, sweeps empty backing |
| `PointsToken` | ERC-20 `RPTS`, 18 decimals. One whole point is `1e18` |
| `RewardHook` | Keeps the v4 points/USDC pool from trading below the pot |

The pot is not the pool. The pool fee is `0` and the tick spacing is `60`. The floor is atomic USDC (6 decimals) per one whole point. Equal to the floor is allowed. The hook does not move the pot's USDC, and it does not write the pot rate into `slot0` after initialize.

USDC amounts are atomic. `1_000_000` is one USDC. `pointsPerUsdc` is `100`, so a rebate of `100_000` (0.10 USDC) mints 10 points.

## Tests

From this directory, with no RPC:

```shell
forge test
```

The dependencies are git submodules. After a fresh clone:

```shell
git submodule update --init --recursive
```

## Tollgate

Tollgate calls `splitter.account`, then `pot.mint`, and reads `pot.quote`. Those three signatures are fixed.

## Deploy

`PROVIDER`, `CLERK`, and `PRIVATE_KEY` are required. `DEPLOY_HOOK=1` also requires `POOL_MANAGER`, the Uniswap v4 PoolManager the hook is bound to. The script does not initialize a pool.

```shell
DEPLOY_HOOK=1 forge script script/Deploy.s.sol --rpc-url "$RPC_URL" --broadcast
```

The v4 liquidity math for the floor range does not land on a multiple of `1e18` points. `RewardHook` reverts `FractionalPoints` on that delta, so a provider cannot yet add the prescribed position. The pot, the splitter, and the points token do not depend on that position.
