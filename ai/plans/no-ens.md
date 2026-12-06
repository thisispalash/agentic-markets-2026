# No ENS

Build the toll-gate and the reward contracts. Nothing else.

Two agents can work at the same time. Neither waits on the other. They meet only at the ABI and the test vectors in this file.

| Agent | Owns | Does not touch |
| --- | --- | --- |
| Contracts | `contracts/rewards/` | `tollgate/`, ENS, name registries, Bloxchain |
| Toll-gate | `tollgate/` | `contracts/rewards/`, ENS, name registries, Bloxchain |

`contracts/khaalinames/` and `web/` stay as they are. Do not add a forge library for khaaliNames, ENSv2, or Bloxchain.

Owner and clerk are addresses. Tests use EOAs. A later account system can sit in those addresses. This build does not create accounts.

---

## Product

An existing FastAPI app keeps its routes. Toll-gate mounts in front of them. An unpaid request to a priced operation gets HTTP 402. USDC settlement uses the official `x402` Python package and a facilitator. `payTo` is the splitter. The splitter keeps the provider's fee and moves the rebate into the pot. The pot mints points to the payer. A later request can burn points instead of paying USDC. Expiry burns points and leaves the USDC, so the next quote is better for whoever is still alive.

One pot per provider. Points earned on one priced operation spend on any other operation that accepts points.

The Uniswap v4 pool is resale between holders. It is not the pot. Endpoint payment does not swap. Expired points are never sent to the pool.

---

## Units

- USDC amounts are atomic, 6 decimals. `1_000_000` is one USDC.
- Pot points are whole points.
- The points ERC-20 has 18 decimals. The pot mints and burns `wholePoints * 1e18`.
- `pointsPerUsdc` is whole points minted per `1_000_000` atomic USDC of rebate. The value in this build is `100`.
- A price of `"1"` in yaml is `1_000_000` atomic.
- `rebate_bps` is basis points of that price. `1000` is 10%. `rebate = priceAtomic * rebate_bps / 10_000`. `fee = priceAtomic - rebate`. Integer division, no floats.
- Opening peg, 10% rebate, 1 USDC price: fee `900_000`, rebate `100_000`, mint `10` points. Minting `100` points for that payment is wrong.

Live rate, once the pot holds USDC and points:

```
points required = ceil(usdcValue * pointsAlive / usdcHeld)
```

Before any deposit, `pointsAlive` and `usdcHeld` are zero, and `quote(1_000_000)` is `pointsPerUsdc` (`100`). If `pointsAlive` is zero and `usdcHeld` is not, `quote` reverts. Call `sweep` first.

Spending points removes USDC liability and does not transfer USDC out:

```
liability = points * usdcHeld / pointsAlive    # floor, using totals from before the burn
```

After a burn, `usdcHeld / pointsAlive` is unchanged when the division is exact. Expiry decreases `pointsAlive` only.

---

## Shared vectors

Both agents use these numbers. The contracts agent asserts them in Forge. The toll-gate agent asserts the same figures in `rate.py` and, when a pot address is set, reads `quote` from the chain instead of the local function.

1. Empty pot. `quote(1_000_000) == 100`.
2. One cash payment, price `1_000_000`, `rebate_bps` `1000`. Splitter fee balance `900_000`. Pot USDC `100_000`. Payer live points `10`. Token balance `10 * 1e18`.
3. Ten mints of rebate `1_000_000` each. Pot USDC `10_000_000`. Points alive `1000`. `quote(1_000_000) == 100`.
4. Expire `50` points. USDC still `10_000_000`. Points alive `950`. `quote(1_000_000) == 95`.
5. Burn `95` points for `1_000_000` of value. USDC liability `9_000_000`. Points alive `855`. Rate still `95` points per USDC.
6. Another mint of rebate `1_000_000` adds `100` points. USDC `10_000_000`. Points alive `955`. `quote(1_000_000) == 96` because `ceil(1_000_000 * 955 / 10_000_000) = 96`. The rate walked toward `100`. It did not snap back.
7. Burn the same `paymentId` twice. The second call reverts. Lots from the first burn stay burned.
8. `mint` of `100` points for rebate `100_000` reverts. The only legal mint for that rebate is `10`.
9. `sweep` while any points are alive reverts. After every lot is expired, `sweep` sends the USDC to `provider`.

---

## Shared ABI

The toll-gate agent codes against this ABI. The contracts agent implements it. Do not rename functions or change argument order.

```solidity
interface ISplitter {
    error PaymentAlreadyAccounted(bytes32 paymentId);
    error AmountsDoNotSum(uint256 fee, uint256 rebate, uint256 usdcAmount);
    error InsufficientUnattributed(uint256 have, uint256 need);
    error NotClerk(address caller);
    error NotProvider(address caller);

    event Accounted(bytes32 indexed paymentId, address indexed payer, uint256 fee, uint256 rebate);
    event FeeWithdrawn(address indexed to, uint256 amount);

    function usdc() external view returns (address);
    function pot() external view returns (address);
    function provider() external view returns (address);
    function clerk() external view returns (address);
    function feeBalance() external view returns (uint256);

    /// fee + rebate == usdcAmount. usdcAmount is covered by USDC not yet attributed.
    /// Pulls rebate USDC into the pot. Does not mint.
    function account(bytes32 paymentId, address payer, uint256 usdcAmount, uint256 fee, uint256 rebate) external;

    function withdrawFees(address to, uint256 amount) external;
    function setClerk(address next) external;
}

interface IPot {
    error NotClerk(address caller);
    error NotProvider(address caller);
    error NotHook(address caller);
    error PaymentAlreadyMinted(bytes32 paymentId);
    error PaymentAlreadyBurned(bytes32 paymentId);
    error RebateNotAttributed(bytes32 paymentId);
    error MintExceedsBacking(uint256 points, uint256 usdcHeld);
    error InsufficientLivePoints(address payer, uint256 have, uint256 need);
    error SweepWhilePointsAlive(uint256 pointsAlive);
    error ZeroAmount();

    event Minted(bytes32 indexed paymentId, address indexed payer, uint256 points, uint64 expiresAt);
    event Burned(bytes32 indexed paymentId, address indexed payer, uint256 points, uint256 usdcLiability);
    event Expired(address indexed payer, uint256 points);
    event Swept(address indexed provider, uint256 usdc);

    function usdc() external view returns (address);
    function pointsToken() external view returns (address);
    function splitter() external view returns (address);
    function provider() external view returns (address);
    function hook() external view returns (address);
    function pointsPerUsdc() external view returns (uint256);
    function expirySeconds() external view returns (uint64);
    function usdcHeld() external view returns (uint256);
    function pointsAlive() external view returns (uint256);
    function livePoints(address payer) external view returns (uint256);

    function quote(uint256 usdcValue) external view returns (uint256 points);

    /// Clerk only. points = rebateUsdc * pointsPerUsdc / 1_000_000.
    /// Reverts unless the splitter has attributed this paymentId for this rebate.
    function mint(bytes32 paymentId, address payer, uint256 rebateUsdc) external;

    /// Payer may burn their own points. Clerk may burn for the payer.
    /// Spends soonest-expiring live lots first. Does not send USDC out.
    function burn(bytes32 paymentId, address payer, uint256 points) external;

    /// Hook only, resale open. Moves lots. Does not change usdcHeld or pointsAlive.
    function transferLots(address from, address to, uint256 points) external;

    function settleExpired(address payer) external;
    function sweep() external;
    function setPointsPerUsdc(uint256 next) external;
    function setExpirySeconds(uint64 next) external;
    function setHook(address hook) external;
}

interface IPointsToken {
    error NotPot(address caller);
    error TransferClosed(address from, address to);

    function pot() external view returns (address);
    function hook() external view returns (address);
    function poolManager() external view returns (address);
    function resaleOpen() external view returns (bool);

    function mint(address to, uint256 amount) external;
    function burn(address from, uint256 amount) external;
    function setResale(bool open, address hook, address poolManager) external;
}
```

`paymentId` is `bytes32`. For a USDC payment the toll-gate sets it to `keccak256(abi.encode(payer, settlementTxHash))`. For a points payment the 402 body carries a `paymentId` the client must pass to `burn` before retrying.

---

# Agent: contracts

Create a new Foundry project at `contracts/rewards/`. Solidity `0.8.26` or the version Uniswap v4-core in this install requires. Dependencies are OpenZeppelin (ERC-20 only if you do not write a tiny one), a test USDC with 6 decimals, and Uniswap v4-core plus the hook base. Do not copy Uniswap into the repo by hand.

## Files

```
contracts/rewards/
  foundry.toml
  src/Splitter.sol
  src/Pot.sol
  src/PointsToken.sol
  src/RewardHook.sol
  src/TestUSDC.sol
  script/Deploy.s.sol
  test/Vectors.t.sol
  test/RewardHook.t.sol
```

`Deploy.s.sol` deploys test USDC (or takes a USDC address from env), splitter, pot, and points token. It prints the four addresses. The hook is deployed only when `DEPLOY_HOOK=1`. The pool is not required for the pot tests.

## Splitter

Holds USDC. `account` is clerk-only. `withdrawFees` and `setClerk` are provider-only. A second `account` for the same `paymentId` reverts. Rebate USDC is transferred to the pot inside `account`. Fee USDC stays until `withdrawFees`. The provider cannot withdraw USDC that is not yet attributed. Store attributed rebate per `paymentId` so the pot can check it. A public view:

```solidity
function attributedRebate(bytes32 paymentId) external view returns (uint256);
```

Add that view. The toll-gate does not need to call it. The pot does.

## Pot

Lots are `(payer, remaining, expiresAt)`. `expiresAt = block.timestamp + expirySeconds` at mint. `mint` is clerk-only and reverts unless `splitter.attributedRebate(paymentId) == rebateUsdc`. It mints the ERC-20 in the same transaction. `burn` cuts the liability with the formula above and burns the ERC-20. `settleExpired` is permissionless. `sweep` is permissionless and only succeeds when `pointsAlive()` is zero. It sends USDC to `provider`.

`setPointsPerUsdc`, `setExpirySeconds`, and `setHook` are provider-only. Changing the peg does not rewrite old lots. The new expiry applies only to later mints.

`transferLots` is hook-only. It moves soonest-expiring live lots from `from` to `to`. Token balances move in the hook's transaction, not inside `transferLots`. If the token balances and the lots disagree after a resale swap, the swap reverts.

## Points token

ERC-20, decimals 18, name `Reward Points`, symbol `RPTS`. Pot is the only minter and burner. Holders cannot transfer to each other. While `resaleOpen` is true, a holder may transfer to `poolManager` or `hook`, and those two may transfer back to the pot. `setResale` is provider-only.

## Hook

One hook, one pool. Inherit the v4 hook base. Enable only `beforeSwap`, `beforeSwapReturnDelta`, and `beforeAddLiquidity`. Mine the address so the permission flags match. Document the flags in the test file.

Resale is off until the provider has called `points.setResale(true, hook, poolManager)` and `pot.setHook(hook)`.

`beforeSwap`:

- Revert if resale is off.
- `sender` is the address that called `PoolManager.swap`. It must be on the customer allowlist. Do not allowlist a router. Do not use `tx.origin`.
- The swap sells points for USDC, exact input. Any other direction reverts.
- Take the points with the hook delta so the v4 curve does not run. The pool has no liquidity.
- Pay USDC from the hook's own resale balance. Revert if that balance is short. Revert if the USDC would come from the pot. The pot's USDC balance must be unchanged by the swap.
- The USDC paid per point must be at least the pot rate. Compute the minimum USDC as `points * usdcHeld / pointsAlive` with the pre-swap totals, or `points * 1_000_000 / pointsPerUsdc` when the pot is empty. A fill below that reverts.
- Call `pot.transferLots(seller, buyer, points)`. The buyer is the customer who sent the swap. The seller is recorded in `hookData` as an `address`, and that address must equal `sender`.

`beforeAddLiquidity` reverts for every caller. There is no LP position.

```solidity
function setCustomer(address account, bool allowed) external; // provider only
function depositResale(uint256 usdcAmount) external;          // provider only
function withdrawResale(address to, uint256 usdcAmount) external; // provider only
function isCustomer(address account) external view returns (bool);
```

`depositResale` pulls USDC from the provider. That USDC is not pot USDC.

## Tests

`Vectors.t.sol` runs shared vectors 1 through 9 against the splitter, pot, and token. Warp time to expire lots. Use `vm.prank` for clerk, provider, and payers.

`RewardHook.t.sol`:

- A non-customer swap reverts.
- A customer swap of `10` points pays at least the pot rate from the hook's resale USDC. Pot `usdcHeld` is unchanged. Lots sit with the buyer.
- A swap that would pay less than the pot rate reverts.
- `beforeAddLiquidity` reverts.
- Deposit and withdraw of resale USDC do not change `pot.usdcHeld`.

`forge test` passes with no RPC.

---

# Agent: toll-gate

Create a Python package at `tollgate/`. Console script `tollgate`. Python 3.11 or newer. Runtime dependencies are FastAPI, PyYAML, and `x402` with the `fastapi` and `evm` extras. Pin whatever versions install cleanly. If the import paths below do not match the installed package, follow that package's FastAPI example. Do not write a facilitator.

## Files

```
tollgate/
  pyproject.toml
  README.md
  src/tollgate/
    cli.py
    spec.py
    config.py
    rate.py
    match.py
    fastapi.py
    x402pay.py
    chain.py
  tests/
    test_spec.py
    test_config.py
    test_rate.py
    test_fastapi.py
  examples/fastapi_weather/
    main.py
    openapi.yaml
    tollgate.yaml
```

## CLI

`tollgate init --spec openapi.yaml` writes `tollgate.yaml`. Every operation in the spec is listed at `price: "0"`, `rebate_bps: 0`, `accept_points: false`. `slug` is `operationId` when that id is a single DNS label, otherwise a slug of the path. `init` does not overwrite an existing file.

`tollgate check --spec openapi.yaml --config tollgate.yaml` exits 0 when the config is valid and prints each priced operation with the points a fresh pot would mint for its rebate. It exits 1 when a priced operation is missing from the spec, `rebate_bps` is above `10_000`, `points_per_usdc` is not positive, or a yaml operation is not in the spec.

`tollgate` with no command prints help and exits 0.

## Config

```yaml
provider: acme
network: eip155:84532
asset: "0x036CbD53842c5426634e7929541eC2318f3dCF7e"
facilitator: https://x402.org/facilitator
pay_to: "0x0000000000000000000000000000000000000001"   # splitter
pot: "0x0000000000000000000000000000000000000000"      # zero means local rate, no chain writes
points_per_usdc: 100
expiry: 7d
operations:
  "GET /weather":
    price: "1"
    rebate_bps: 1000
    accept_points: true
    slug: weather
  "GET /health":
    price: "0"
```

Optional OpenAPI extensions `x-tollgate-price`, `x-tollgate-rebate-bps`, and `x-tollgate-points` fill a field the yaml omits. The yaml wins when both are set.

`pot` of the zero address means the example mode. Quotes use `rate.py`. No mint transaction is sent. A non-zero `pot` means `quote`, `account`, `mint`, and burn verification go to the chain through `chain.py`. The clerk key is env `TOLLGATE_CLERK_KEY`. The RPC is env `TOLLGATE_RPC`.

## Spec and match

Read JSON or YAML OpenAPI 3. One operation is method, path template, `operationId`, and summary. `check` and the middleware use that list.

Match an incoming request by method and path template, including `{param}` segments. `GET /items/42` matches `GET /items/{item_id}`. Price `"0"` and unknown paths call the app. FastAPI's own 404 stays for unknown paths.

Do not use the x402 SDK route table as the matcher. Its keys are strings like `GET /premium/*` and do not express OpenAPI templates.

## Rate

`rate.py` is a pure function of lots. A lot is payer, remaining, `expires_at`. Implement `quote`, `mint_size`, `apply_expiry`, and `burn` so shared vectors 1 through 9 pass with no network. `mint_size(rebate_atomic) = rebate_atomic * points_per_usdc // 1_000_000`. `quote` rounds up. `burn` spends soonest expiry first.

When `pot` is set, the 402 points amount comes from `IPot.quote` on the chain. Do not answer that request from `rate.py`.

## FastAPI

```python
from tollgate.fastapi import Tollgate

Tollgate(app, spec="openapi.yaml", config="tollgate.yaml").install()
```

`install` adds ASGI middleware in front of the routes.

Unpaid priced request, no payment header: HTTP 402. The body has two ways to pay when `accept_points` is true, and only the USDC way when it is false.

USDC option: built with `x402ResourceServer` and `HTTPFacilitatorClient`. `PaymentOption` uses `scheme="exact"`, `pay_to` from config (the splitter), the operation price, and `network` from config. Register `ExactEvmServerScheme` for that network. A successful fake or real settlement exposes the payer address and the settlement transaction hash. The route runs only after settlement. On success, and only when `pot` is non-zero, the middleware sends `splitter.account` then `pot.mint` with the clerk key, then runs the route. `paymentId = keccak256(abi.encode(payer, settlementTxHash))`. If either transaction reverts, return 402 and do not run the route.

Points option, in the 402 JSON:

```json
{
  "scheme": "points",
  "pot": "0x...",
  "paymentId": "0x...",
  "points": "95",
  "usdcValue": "1000000"
}
```

`paymentId` is 32 bytes from `os.urandom`, hex encoded, remembered until the burn is seen or an hour passes. The client calls `pot.burn(paymentId, payer, points)` and retries with header `X-Tollgate-Points: <txHash>`. The middleware checks that the transaction succeeded, that it called `burn` on this pot with this `paymentId` and at least this many points, and that this `paymentId` has not already unlocked a request. Then the route runs. The facilitator is not called. `account` and `mint` are not called.

A short points balance, a reused burn, or a burn for a different `paymentId` is 402. The route body is not produced.

## Tests

Use FastAPI `TestClient` and a fake facilitator. No RPC in the default test run.

- `GET /health` with no payment is 200.
- `GET /weather` with no payment is 402. The body names the configured `pay_to`, the network, and `1` USDC. The points leg asks for `10` points in example mode only when the local pot state is empty and the price is `1` with `rebate_bps` `1000`. For a full `1` USDC of value against an empty local rate, `quote` is `100`. The points leg quotes the operation price, so it is `100` points, not the rebate mint of `10`.
- Fake USDC settle returns a payer and a tx hash. The route returns 200. In example mode no chain transaction is attempted.
- Fake USDC settle failure. The route returns 402 and the handler did not run.
- `GET /items/42` matches `GET /items/{item_id}`.
- A points header whose tx is accepted by a fake receipt checker returns 200 and does not call the facilitator. The same header on a second request returns 402.
- `rate.py` passes shared vectors 1 through 9.

The weather example's README shows `tollgate init`, setting the weather price, and the `Tollgate(...).install()` line. `pytest` passes with no RPC.

---

## After both land

A person, not these agents, wires them. Deploy `contracts/rewards` to a local Anvil or Base Sepolia. Put the splitter and pot into `tollgate.yaml`. Set `TOLLGATE_CLERK_KEY` to the clerk. Fund the splitter by having the facilitator `payTo` it, or in the local test by transferring USDC before `account`. Run the weather app. An unpaid `GET /weather` is 402. A settled USDC payment mints `10` points. Expiring a different holder's points changes the next `quote`. A points retry burns and returns 200.

That wiring is not part of either agent's task.

---

## Do not build

- ENS names, resolvers, registries, or a factory for them.
- khaaliNames, dictionaries, or deprecation.
- Bloxchain accounts, roles, or a time lock.
- A brand console, a guest wallet, or a card processor.
- A proxy process in front of a non-FastAPI app.
- A Uniswap position that holds the pot's USDC.
- A custom facilitator.
