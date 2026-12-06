# Fixes

The proxy and the pot already charge a list price and mint a rebate on that full price. They do not do the rest of this flow. Implement the gaps below. Do not add ENS, a new account system, or an OpenAPI rewrite.

`go test ./...` from `tollgate/` and `forge test` from `contracts/ardorware/` must pass when you finish.

---

## What the developer does

1. Point tollgate at an OpenAPI file and an upstream URL.
2. Choose one rebate for every endpoint, or a different rebate per endpoint.
3. Choose the reward token name, the symbol, and the expiry in seconds.
4. Choose whether the pool is open or closed.
5. Run `tollgate serve`.

A successful x402 call then does all of this:

- The caller is added to the hook allowlist.
- The caller receives rebate points.
- Those points expire lazily. On use, expired lots are burned first. Live lots are what get spent.
- If points cover part of the bill, the cash due is the remainder. A $10 call with $1 of live points still due is a $9 USDC payment. The rebate is `rebate_bps` of $9, not of $10.
- The rebate USDC is added to the v4 pool in the same success path.
- Closed pool: points become USDC only inside an x402 call, and only the tollgate address may swap.
- Open pool: anyone may swap points for USDC without calling the API.

Do not update the OpenAPI document.

There are about 100 minutes. Do not replace the yaml. `tollgate init` already lists every operation into `tollgate.yaml`. That file is the backup and the editor. No second menu for endpoints.

Add one command, `tollgate deploy`. It is the nicety. It asks for the chain, the key, and the pool choices, deploys a new pool, and writes the addresses into the yaml `init` already created.

---

## Deploy command

`tollgate deploy --spec openapi.yaml --config tollgate.yaml`

If `--config` is missing, run the same write as `init` first. If the file exists, keep every `price` and per-endpoint `rebate_bps` already in it. Fill only empty top-level fields.

Prompt on a terminal, in this order. A flag skips the prompt when the tests pass one.

| Prompt | Writes |
| --- | --- |
| RPC URL | not stored. Used for this command only. |
| Private key hex | not stored. This address is `provider`, `clerk`, and the account that must hold ETH for gas. |
| Reward token symbol | `token_symbol`. Name stays `Reward Points` unless they type a name. |
| Expiry in seconds | `expiry_seconds` |
| Rebate bps for every endpoint that does not already set one | top-level `rebate_bps` |
| Pool open? `yes` or `no` | `pool_open` |

Then deploy, in one process, using `github.com/ethereum/go-ethereum` (already a dependency). Do not shell out to `forge script`.

1. The chain is Ethereum Sepolia, chain id `11155111` (`eip155:11155111`). On that chain use Circle USDC `0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238`. Do not deploy `TestUSDC` there. Deploy `TestUSDC` only for a local chain such as Anvil. Refuse chain id `1`.
2. Deploy `PointsToken`, `Splitter`, `Pot`, with the expiry they typed and `pointsPerUsdc` 100. Wire `setPot` both ways.
3. Deploy `RewardHook` with the mined salt the Foundry tests already use (`CREATE2` from the deployer). Permissions stay the ones in `RewardHook.permissions`.
4. Default `PoolManager` is the Uniswap v4 deployment on Ethereum Sepolia, `0xE03A1074c86CFeDd5C142C4F04F1a1536e203543`. `PositionManager` is `0x429ba70129df741B2Ca2a85BC3A2a3328e5c09b4`. `--pool-manager` overrides the first. Do not use the Base Sepolia addresses.
5. `initialize` a pool of the points token against USDC, fee `0`, tick spacing `60`, hook set, starting price at the empty-pot floor (100 points per 1 USDC). Then `pot.setHook`, `points.setResale(true, hook, poolManager)`, `hook.setClerk` to this same key, `hook.setPoolOpen`.
6. Print the five addresses and write them into the yaml: `asset`, `pay_to` (splitter), `pot`, `hook`, `pool`. Leave the operation list untouched.

`serve` reads those addresses. It does not deploy again.

Tests use a fake deployer. They assert the yaml gains `pot`, `hook`, and `pool`, and that an existing `GET /weather` price is not overwritten. No RPC in `go test`.

Skip the interactive questions on `init` from task 7. `init` stays non-interactive. `deploy` is the only prompt.

---

## What the code does today

| Step | Today |
| --- | --- |
| Stock the API | `tollgate init` writes every operation at price `"0"` and rebate `0`. A human edits `rebate_bps` on each key. There is no default. |
| Token and expiry | Token name and symbol are fixed as `Reward Points` / `RPTS`. `Deploy.s.sol` hardcodes expiry at `7 days`. Yaml `expiry` is parsed and never sent on chain. |
| Successful USDC call | Clerk calls `splitter.account` then `pot.mint`. The payer is not added to `RewardHook.isCustomer`. The pool receives nothing. |
| Expiry | `settleExpired` is a separate call. `quote` and `burn` still count unsettled expired lots in `pointsAlive`. The proxy never calls `settleExpired`. `burn` does not settle first. |
| Discount | Points and USDC are two whole ways to pay. A points burn covers the entire list price or it is rejected. There is no remainder, and no rebate on a remainder. |
| Pool mode | `resaleOpen` gates transfers. `isCustomer` gates swaps. Neither flag means "only while serving x402" versus "anyone, no API call". |
| Funding | Rebate USDC stays in the pot. The hook reverts `FractionalPoints` when a v4 delta is not a multiple of `1e18`, which is the normal case. `test_prescribedLiquidityIsFractional` records that. |

---

## Locked rules

- USDC amounts stay atomic, 6 decimals. `1_000_000` is one dollar.
- Whole points stay whole points. The ERC-20 still has 18 decimals. One point is `1e18` token units.
- `pointsPerUsdc` stays `100`. Mint size is `rebateAtomic * 100 / 1_000_000`.
- Rebate basis points apply only to USDC actually collected on that call.
- A call paid entirely in points collects no USDC, mints nothing, and funds nothing.
- Expired points are not a discount. Burn them, then price what is left.
- The pot's USDC liability stays `usdcHeld`. The tokens for a rebate that was seeded sit in the pool, not in the pot. `sweep` must not assume otherwise. Do not seed USDC and also leave that same USDC inside the pot.
- Do not rename `account`, `mint`, `quote`, or `Burned`.

---

## Contracts

Work in `contracts/ardorware/`.

### 1. Lazy expiry inside use

In `src/Pot.sol`, `burn` and `transferLots` must call the existing expiry loop for that address before they read balances or `pointsAlive`.

After that loop, for `burn`:

- Recompute the payer's live points.
- If they asked to burn more than they still have live, revert `InsufficientLivePoints`. Do not burn expired points as if they were valid.
- Liability uses the `pointsAlive` and `usdcHeld` from after the expiry loop.
- Then spend soonest-expiring live lots, as now.

`quote` stays a view. It keeps using `pointsAlive`. Tollgate will `harvest` the payer before it trusts a discount. Add:

```solidity
function harvest(address payer) external;
```

`harvest` is the current `settleExpired` body, and it is public. `burn` uses the same internal function. `settleExpired` can call it. Do not reject `harvest` of the pool manager if that address holds lots. Those lots must be able to expire or `pointsAlive` sticks. If burning the pool manager's token balance would break the pool, burn the lots and leave the token balance only when `payer == pointsToken.poolManager()`. Document that one difference in a comment. Every other payer burns tokens and lots together.

Test: mint 100 points with expiry `1`, warp past it, `burn` of the remaining live points without a prior `settleExpired`. The expired lot is gone, the live lot is spent, and `quote` matches the post-expiry rate.

### 2. Stop a naked transfer from splitting lots and tokens

In `src/PointsToken.sol`, a holder `transfer` or `transferFrom` to `poolManager` or `hook` must revert. The only successful holder debits are ones where `msg.sender` is `poolManager` or `hook` (the pool is pulling tokens inside a callback). Mint and burn stay pot-only and do not use `_transfer`.

Test: with resale open, the payer's own `transfer` to `poolManager` reverts. A call from `poolManager` via `transferFrom` still moves tokens.

### 3. Whole points, with dust left behind

In `src/RewardHook.sol`, delete the `FractionalPoints` revert. `whole = raw / 1e18`. If `whole` is 0, return without calling `transferLots`. The leftover wei stays in the pool and has no lot. That is accepted dust.

Keep the floor check on the ending price. Do not take USDC from the pot inside the hook.

Test: replace `test_prescribedLiquidityIsFractional` so a 20-point target that is short by wei still adds liquidity, moves `raw / 1e18` lots, and does not revert.

### 4. Seed the pool when a rebate is minted

Add to the hook:

```solidity
function seed(uint256 usdcAmount) external;
```

Caller is the tollgate clerk, stored on the hook as `clerk`. Provider sets it once with `setClerk`. `seed` pulls `usdcAmount` of USDC from the caller into a pool position the provider owns, at the current floor price, points against this USDC. Use the whole-point rule from task 3. USDC that cannot form a whole point of liquidity stays on the hook and the next `seed` may use it. Do not leave the seeded USDC in the pot. `Splitter.account` still moves the rebate to the pot today. Change that path so the rebate USDC is transferred to the hook when `hook` is set, and `pot.mint` still increases `usdcHeld` by the rebate. The tokens sit on the hook or in the position. `usdcHeld` is the liability number, not `usdc.balanceOf(pot)`.

`sweep` transfers only USDC actually held by the pot. It must not try to pull seeded funds back out of the pool.

### 5. Open and closed

Add `bool public poolOpen` on the hook, default false. Provider-only:

```solidity
function setPoolOpen(bool open) external;
function setClerk(address clerk) external;
```

`beforeSwap`:

- Resale must be on, otherwise revert.
- If `poolOpen` is false, `sender` must be `clerk`. Anyone else reverts `SwapperNotCustomer`.
- If `poolOpen` is true, any `sender` may swap.
- `setCustomer` stays. Tollgate will still call it on every successful cash call. Closed mode does not use that list to allow a direct swap. The list is who has earned. Do not remove it.

Test: closed hook, customer `swap` reverts, clerk `swap` of whole points succeeds. After `setPoolOpen(true)`, the customer `swap` succeeds.

### 6. Deploy reads the developer's choices

`script/Deploy.s.sol` reads `TOKEN_NAME`, `TOKEN_SYMBOL`, and `EXPIRY_SECONDS` from the environment. `PointsToken` is constructed with that name and symbol. The pot expiry is `EXPIRY_SECONDS`, not a hardcoded `7 days`. After the hook is deployed, the script calls `pot.setHook`, `points.setResale(true, hook, poolManager)`, `hook.setClerk(clerk)`, and `hook.setPoolOpen` from `POOL_OPEN` (`true` or `false`). `POOL_MANAGER` is required when `DEPLOY_HOOK=1`.

---

## Tollgate

Work in `tollgate/`.

### 7. Choices in config

Extend `tollgate.yaml`:

```yaml
rebate_bps: 1000
expiry_seconds: 604800
token_name: "Reward Points"
token_symbol: "RPTS"
pool_open: false
operations:
  "GET /weather":
    price: "1"
    # rebate_bps omitted means the top-level value
  "GET /special":
    price: "2"
    rebate_bps: 500
```

`init` stays non-interactive. It writes the operation list and the top-level defaults (`expiry_seconds: 604800`, `pool_open: false`, `rebate_bps: 0`). The prompts live only on `tollgate deploy`. Do not add a second endpoint picker.

`check` prints each priced operation with the rebate bps that actually apply, and it prints `expiry_seconds` and `pool_open`.

`expiry` as `7d` may still parse. `expiry_seconds` wins when both are set. The value that matters on chain is seconds.

Do not edit the OpenAPI file.

### 8. Discount, then rebate on the cash

This replaces the all-or-nothing points branch in `internal/proxy/proxy.go`.

A points header is a burn transaction, as now. On that header:

1. `harvest` is already inside `burn` after task 1. Verify the `Burned` log as now.
2. Read `usdcLiability` from that log. That is the discount in atomic USDC.
3. `cashDue = priceAtomic - discount`. If `discount >= priceAtomic`, `cashDue` is 0.
4. If `cashDue` is 0, proxy the request. Do not call `account` or `mint`. Do not `seed`.
5. If `cashDue` is greater than 0 and there is no settled USDC payment yet, respond 402 whose USDC price is `cashDue`, not the list price. The points leg is omitted on that second 402. The client pays that amount.
6. When USDC for `cashDue` settles, `fee` and `rebate` are `Split(cashDue, rebateBps)`, not `Split(listPrice, rebateBps)`.
7. Then `account`, `mint`, `seed`, and `setCustomer`.

Example test: list price `10_000_000` (10 USDC), rebate 1000 bps. A burn log whose liability is `1_000_000`. No USDC header yet. Status 402, and the SDK price string is `$9`. A following settle of 9 USDC calls `AccountAndMint` with usdc `9_000_000`, rebate `900_000`, fee `8_100_000`. Not rebate `1_000_000`.

A burn that covers the whole 10 USDC proxies with no `AccountAndMint`.

A request with no points header is unchanged: USDC price is the list price, rebate is bps of that price.

### 9. Allowlist and seed after a successful cash call

Extend `chain.Chain`:

```go
AllowAndSeed(ctx context.Context, payer common.Address, rebate *big.Int) error
```

Call it only after `mint` succeeds, and only when `rebate > 0`. It sends `hook.setCustomer(payer, true)` and `hook.seed(rebate)` from the clerk key. The hook address is a new yaml field `hook`. Zero address means skip this call (example mode, and chain mode before a pool exists). A failed `setCustomer` or `seed` is a 402 only if `mint` has not succeeded. If `mint` succeeded and `seed` fails, log `seed-failed` and still proxy. Do not try to undo `account` or `mint`. The README must say the rebate points exist and the pool was not seeded.

`internal/chain/abi.go` gains `harvest(address)`, `setCustomer(address,bool)`, and `seed(uint256)`. Do not read Foundry artifacts.

On startup in chain mode, if `hook` is set, call `setPoolOpen` only when the on-chain value differs from `pool_open`. Use the clerk key. If `pot.expirySeconds` differs from `expiry_seconds`, exit 1 before listen and print both numbers. Do not silently overwrite expiry.

---

## Done

- Closed pool: a customer swap reverts, a tollgate swap of a whole point does not, and a fractional add does not revert.
- Open pool: a customer swap succeeds without a tollgate call.
- `burn` of a payer with an already-expired lot burns that lot first and does not count it as value.
- Proxy test: 10 USDC list price, 1 USDC of points, 402 for `$9`, then mint rebate `900_000` atomic, not `1_000_000`.
- `tollgate init` on a tty records one default rebate and one expiry in seconds.
- No OpenAPI file is rewritten.
- `go test ./...` and `forge test` pass with no RPC.

## Do not

- ENS, names, or a second account type.
- A facilitator of your own.
- Unwinding `account` after a failed `mint`.
- Treating seeded pool USDC as still sitting on the pot for `sweep`.
