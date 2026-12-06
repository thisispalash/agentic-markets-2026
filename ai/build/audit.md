# Audit

Reviewed `contracts/ardorware` and `tollgate` on 2026-12-06. The proxy is the intended toll-gate. This is not a finding.

`go test ./...` in `tollgate/` passed. I did not get a finished `forge test` in this pass. The hook finding below is taken from `RewardHook.t.sol`, which expects the failure.

The nine cash vectors in `Pot.sol` and `internal/rate` match the brief. `account`, `mint`, `quote`, and `Burned` match on both sides. The splitter will not pay the rebate out as a fee. The hook does not move the pot's USDC. None of that covers the holes below.

---

## High

### The pool cannot take a normal liquidity amount

`RewardHook._movePoints` reverts unless the points delta is a multiple of `1e18`. A v4 position at the prescribed ticks does not produce that. `test_prescribedLiquidityIsFractional` measures the shortfall: a target of 20 whole points is short by 446723 wei, 50 by 290650, 80 by 134577. The hook reverts `FractionalPoints` and the lots stay put.

A swap that moves a non-multiple of one point reverts the same way. The floor check never runs on a position that cannot be added. Resale, as wired, does not accept the liquidity the curve would actually use.

`contracts/ardorware/src/RewardHook.sol`, `contracts/ardorware/test/RewardHook.t.sol`

### A points transfer can freeze the pot

Lots live in `Pot`. Token balances live in `PointsToken`. Those stay aligned only when every token move also calls `transferLots`.

While resale is open, a holder can `transfer` to `poolManager` or `hook` directly. That path does not move lots. After that:

- `pot.burn` and `settleExpired` burn the ERC-20 from the lot owner and revert, because those tokens are gone.
- `settleExpired(poolManager)` is rejected on purpose, so the tokens sitting in the pool cannot be expired either.
- `pointsAlive` still counts the lots, so `sweep` keeps reverting.

One transfer bricks expiry for that payer and can block a full sweep of the pot. The same split happens if `transferLots` succeeds and the token move does not, or the other way around. Nothing checks that the two stayed equal.

`contracts/ardorware/src/PointsToken.sol`, `contracts/ardorware/src/Pot.sol`

### Expiry does not change the 402 price

`quote` and `burn` use `pointsAlive`. Expired lots stay inside that number until someone calls `settleExpired`. The proxy never calls it. In chain mode the points price is `pot.quote`, so a lot that has already expired still counts. The rate stays at the old peg until an outsider settles.

`burn` has the same lag. It prices the liability off `pointsAlive`, then `_take` skips expired lots. A burn before `settleExpired` underpays the improvement expiry was supposed to create.

`contracts/ardorware/src/Pot.sol`, `tollgate/internal/proxy/proxy.go`

### A failed mint strands the rebate

`AccountAndMint` sends `splitter.account`, waits for success, then `pot.mint`. The proxy does not unwind `account`. That is fatal when `mint` cannot succeed.

`mint` reverts when `rebateUsdc * pointsPerUsdc / 1_000_000` is 0. That is every rebate below `10_000` atomic USDC, including `rebate_bps: 0`. `account` has already transferred a non-zero rebate into the pot, and it does not add that amount to `usdcHeld`. `sweep` only sends `usdcHeld`. The USDC is not a fee, not a liability, and not withdrawable.

The facilitator has already pulled the payer's USDC. The proxy then returns 402 and does not call the upstream. The payer paid. They got no response and no points.

`tollgate/internal/chain/chain.go`, `contracts/ardorware/src/Splitter.sol`, `contracts/ardorware/src/Pot.sol`

---

## Medium

### The floor is the ending price, not the fill

`beforeSwap` does not look at the price. `afterSwap` reverts only if `slot0` is below the floor when the swap is over. Liquidity added while the floor was lower is still in the pool after expiry raises the floor. Nothing removes it.

A swap can trade through that range. If it finishes above the floor, `afterSwap` allows it. Part of the fill was cheaper than the pot. `Floor.usdcPerWholePoint` also floors to whole atomic USDC, so the stored floor is slightly cheaper than `usdcHeld / pointsAlive` whenever that division has a remainder.

`contracts/ardorware/src/RewardHook.sol`, `contracts/ardorware/src/Floor.sol`

### The clerk on the pot cannot be rotated

`Splitter.setClerk` works. `Pot.clerk` is immutable. After a rotation the new clerk can `account` and cannot `mint`. The old clerk can still `mint` for any id the new clerk attributed. Cash payments stop until the pot is redeployed.

`contracts/ardorware/src/Pot.sol`, `contracts/ardorware/src/Splitter.sol`

### A points receipt is a bearer ticket

`VerifyBurn` accepts the first `Burned` log from the pot in that receipt. `Consume` checks the id and the amount. It does not check who sent the HTTP request. Anyone who sees the transaction hash can present `X-Tollgate-Points` and take the upstream response. The payer's retry then fails, because the id is already used.

The id map is in memory. A restart forgets it. A burn that landed just before the restart can no longer open the proxy, and the points are already gone.

`tollgate/internal/chain/chain.go`, `tollgate/internal/points/store.go`, `tollgate/internal/proxy/proxy.go`

### Deploy does not leave a usable resale pool

`Deploy.s.sol` deploys a fresh `TestUSDC` and types `Splitter` and `Pot` as that concrete contract. A Base USDC address will not compile into those slots without a change.

With `DEPLOY_HOOK=1` the script deploys the hook and stops. It does not call `pot.setHook`, `points.setResale`, or `PoolManager.initialize`. `transferLots` reverts until the provider does the first of those by hand. The pool does not exist until someone else creates it.

`contracts/ardorware/script/Deploy.s.sol`

---

## Low

`Floor.tooCheap` treats a per-point value of 0 as not cheap. `usdcHeld / pointsAlive` is 0 when the pot holds less than one atomic USDC per whole point. The hook then allows any price. That takes a peg change far above 100 points per USDC. It is still an off switch on the floor.

`contracts/ardorware/src/Floor.sol`

Every unpaid 402 stores a payment id for an hour. Nothing caps how many ids a client can create. The map lives until process restart.

`tollgate/internal/points/store.go`

---

## What held

The cash split is the right size. A 1 USDC payment at 1000 bps keeps `900_000` as a fee and mints 10 points off `100_000` of rebate. Burning the quoted points does not transfer pot USDC. A second `account` or `burn` for the same id reverts. The Go rate tests cover the same nine vectors, and that suite passed.

The proxy matches OpenAPI templates, strips the payment headers before the upstream, and does not call the chain in example mode. The clerk and the in-process facilitator share a nonce lock when they use the same key.
