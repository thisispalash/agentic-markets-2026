# Ardorinator 3000 — x402 plan

**Status:** plan of record for the pivot. Nothing in this plan is built yet.
**Replaces as the build target:** `ai/plans/first-plan.md` (brand loyalty sprint). That file stays as history.
**Math:** `ai/plans/token-math.html`
**Shape:** `ai/plans/x402-pivot.html`

Toll-gate is a CLI and a library. It reads an OpenAPI spec, prices the operations, and mounts middleware on an existing app. FastAPI is the first framework. The next framework is a new adapter, not a change to the core.

---

## Product

An agent calls an API the provider already runs. Unpaid requests get HTTP 402. A USDC payment settles through an x402 facilitator. A fixed rebate of that payment is locked in a pot and backs reward points minted to the caller. A later call can burn those points instead of paying USDC. Expiry burns unused points and leaves the USDC, so the rate moves. The provider's fee never enters the pot.

One pot per provider. Every priced operation can pour into it and, if the provider allows, accept it. Points from `/weather` spend on `/forecast`.

This plan does not build a brand console, a guest wallet, or a cafe stamp card.

---

## Decisions

**In-process middleware, not a proxy.** The provider keeps their FastAPI routes. Toll-gate matches the incoming method and path to an OpenAPI operation and either returns 402 or lets the route run. A separate proxy process is a later framework, for APIs we cannot mount inside.

**Do not reimplement USDC settlement.** Use the official Python package `x402` with the `fastapi` and `evm` extras. Their `x402ResourceServer` and facilitator client verify and settle `exact` USDC payments. Coinbase's FastAPI example mounts `PaymentMiddlewareASGI` from a `METHOD /path` map. We own the map and the points. We do not own the facilitator protocol.

**Match paths ourselves.** OpenAPI templates (`/items/{item_id}`) are not the same thing as the SDK's route keys (`GET /premium/*`). Toll-gate parses the spec, matches the request to one operation, then asks the x402 server for the challenge and the settlement of that operation. Unpriced operations, and anything that does not match, pass straight through.

**Config lives beside the spec, not only inside it.** `tollgate init` writes `tollgate.yaml` with one entry per operation, price `0`. The provider edits prices there. Optional OpenAPI extensions (`x-tollgate-price`, `x-tollgate-rebate`, `x-tollgate-points`) fill any field the yaml leaves blank. The yaml wins when both are set.

**100 points per 1 USDC deposited.** A call priced at 1 USDC with rebate `0.10` keeps 0.90 for the provider and locks 0.10 in the pot. The caller receives 10 points. Minting 100 points because the sticker price was 1 USDC is an unbacked claim and is a bug.

**`payTo` is the splitter.** The 402 response names the splitter contract, not the provider's personal wallet. USDC that settles there is divided in that contract: fee withdrawable by the provider, rebate accounted to the pot. The middleware mints only after settle confirms, and only for the rebate.

**Points are a second way to pay, checked by toll-gate.** A stock USDC facilitator will not settle a custom points token. The 402 `accepts` list still offers both. A points payment is a burn at `points × pot ÷ points alive`, then the route runs. No new rebate is minted, because no new USDC arrived.

**Lots.** Each cash award is its own lot with `expiresAt`. The rate uses points that are still alive. Spending burns soonest-expiring lots first. A full expiry with nobody left returns the leftover USDC to the provider.

**Chain.** Base Sepolia for the first integration (`eip155:84532` in the current x402 examples), with the USDC address and facilitator URL taken from config, not hardcoded in the library. Mainnet is a config change later.

**Accounts.** Bloxchain is the account the provider and the agent will use. It is not on the critical path of the first FastAPI slice. The middleware only needs the payer address that settlement returns, and an owner key that can mint. Governed accounts wrap those keys in a later unit.

**ENS.** Not in this plan. When it lands it is `{slug}.x402.{provider}.eth` as a directory (URL, chain, splitter, pot). The 402 response remains the price. One wildcard resolver, no per-route name transaction, no khaaliNames.

**Resale pool.** Not in this plan. The pot is not a Uniswap position.

---

## Layout

```
tollgate/
  pyproject.toml
  src/tollgate/
    cli.py
    spec.py
    config.py
    rate.py
    match.py
    fastapi.py
    x402.py
    points.py
  tests/
  examples/fastapi_weather/
contracts/ardorware/
  src/Pot.sol
  src/Splitter.sol
  test/Pot.t.sol
  test/Splitter.t.sol
```

`contracts/khaalinames/` stays untouched. `web/` stays empty.

---

## Toll-gate config

```yaml
provider: acme
network: eip155:84532
asset: 0x036CbD53842c5426634e7929541eC2318f3dCF7e   # USDC on that network
facilitator: https://x402.org/facilitator
pay_to: 0xSplitter
pot: 0xPot
points_per_usdc: 100
expiry: 7d
operations:
  "GET /weather":
    price: "1"
    rebate: "0.10"
    accept_points: true
    slug: weather
  "GET /health":
    price: "0"
```

`price` is USDC, whole units, not atomic units. `0` means the operation is in the spec and is free. A missing operation is free too, and `tollgate check` warns about it.

Mount:

```python
from tollgate.fastapi import Tollgate

Tollgate(app, spec="openapi.yaml", config="tollgate.yaml").install()
```

The CLI can also point at a live app (`--app pkg.main:app`) and read `app.openapi()` instead of a file.

---

## Work, in order

### U1. Package and CLI

**Goal.** `tollgate` installs and answers `--help`.

**Files.** `tollgate/pyproject.toml`, `tollgate/src/tollgate/cli.py`.

**Approach.** Python package, console script `tollgate`. Subcommands stubbed: `init`, `check`, `fastapi`. No network calls.

**Test.** The script exits 0 on `--help`.

### U2. Operation index and config

**Goal.** An OpenAPI document becomes a list of operations, and `init` writes a yaml the provider can price.

**Depends on.** U1.

**Files.** `tollgate/src/tollgate/spec.py`, `tollgate/src/tollgate/config.py`, `tollgate/tests/test_spec.py`, `tollgate/tests/test_config.py`.

**Approach.** Read JSON or YAML. One operation is method + path template + operationId + summary. Skip `parameters` that are not path or query. `init` emits every operation at price `0`, with `slug` taken from `operationId` when it is a single label, otherwise from the path. `check` fails if a priced operation is not in the spec, if `rebate` is outside `0` to `1`, or if `points_per_usdc` is not positive. Extensions on the operation fill blanks. Yaml overrides extensions.

**Tests.**

- A spec with `/weather` GET, `/items/{item_id}` GET, and `/health` GET yields three operations. The item path keeps its template.
- `init` output round-trips through `check` with every price at `0`.
- Setting `GET /weather` to price `1` and rebate `0.10` survives a reload.
- Rebate `1.5` fails check. A yaml entry for `POST /missing` fails check.
- An operation with `x-tollgate-price: "1"` and no yaml price loads as priced. The same key in yaml as `0` stays free.

### U3. Rate

**Goal.** The worksheet math is a pure function, with no chain and no HTTP.

**Depends on.** Nothing. Can land with U2.

**Files.** `tollgate/src/tollgate/rate.py`, `tollgate/tests/test_rate.py`.

**Approach.** A pot state is USDC held and a list of lots (owner, remaining, expiresAt). Award adds a lot of `usdc_deposited × points_per_usdc` and adds that USDC. Expire drops dead remaining and leaves USDC. Spend of a USDC-sized bill burns soonest-expiring live lots first and removes the same USDC from the pot. Quote returns the points required for a price, or an error if the caller does not have enough live points.

**Tests.** From `token-math.html`.

- Two awards of 1 USDC at 100 points per USDC. State is 200 points, 2 USDC, rate 100.
- One caller's 100 points expire. State is 100 points, 2 USDC, rate 50. The other caller spends 1 USDC of value by burning 50 points. State is 50 points, 1 USDC, rate still 50.
- Ten awards, 10 USDC, 1000 points. 50 points expire. Quote for a 1 USDC call is 95 points. Paying it leaves the rate at 95. A new award of 0.10 USDC deposited mints 10 points. Rate walks back toward 100 and does not snap to it.
- Spend fails when the caller's live balance is short. Lots are unchanged.
- Award of 1 USDC sticker with 0.10 deposited mints 10 points, not 100.
- All remaining points expire. Leftover USDC is marked returnable to the provider. A second sweep returns 0.

### U4. FastAPI match and 402

**Goal.** A priced operation returns 402. A free operation runs the route. A path parameter still matches.

**Depends on.** U2.

**Files.** `tollgate/src/tollgate/match.py`, `tollgate/src/tollgate/fastapi.py`, `tollgate/tests/test_fastapi.py`, `tollgate/examples/fastapi_weather/`.

**Approach.** `Tollgate.install` adds ASGI middleware in front of the routes. Match method and path template against the spec. Price `0` calls the app. Price above `0` with no payment header returns 402. The body is the x402 payment-required object built in U5. Until U5 lands, the test double returns a 402 whose body names the operation, the USDC price, and the points quote from U3.

**Tests.** TestClient against the example app.

- `GET /health` is 200 with no payment.
- `GET /weather` with no payment is 402.
- `GET /items/42` matches `GET /items/{item_id}` and is 402 when that operation is priced.
- `GET /items/42` is 200 when that operation is free.
- Unknown path falls through to FastAPI's own 404.

### U5. USDC settlement

**Goal.** The 402 offers an `exact` USDC payment to the splitter. A valid settlement lets the route run and reports the payer.

**Depends on.** U4.

**Files.** `tollgate/src/tollgate/x402.py`, extend `fastapi.py` and `tests/test_fastapi.py`.

**Approach.** Build `PaymentOption(scheme="exact", pay_to=splitter, price=..., network=...)` and use `x402ResourceServer` plus `HTTPFacilitatorClient` the way the official FastAPI example does. Facilitator URL, network, asset, and payTo come from `tollgate.yaml`. Tests inject a fake facilitator: one settlement that returns a payer address, one that rejects. The route runs only after a confirmed settlement. The middleware stashes the payer and the paid USDC amount for the mint step.

**Tests.**

- Unpaid `GET /weather` is 402 and the body includes the configured payTo, network, and 1 USDC.
- Fake settle success: route returns 200, and the request state has the payer.
- Fake settle failure: 402, route body was not produced.
- `payTo` in the challenge equals the splitter in config, not a second address.

### U6. Pot and splitter

**Goal.** On chain, a settled payment can be split, and points can be minted, burned, and expired at the U3 rate.

**Depends on.** U3 for the numbers. The middleware calls it in U7.

**Files.** `contracts/ardorware/src/Pot.sol`, `contracts/ardorware/src/Splitter.sol`, matching tests.

**Approach.** Splitter receives USDC (`rebate` is not known to USDC itself, so the middleware passes the rebate amount into a splitter call after settle, or the splitter is `payTo` and the middleware, as an authorized clerk, calls `account(rebateUsdc, feeUsdc)` once the balance has increased by the price). Prefer the clerk call: USDC arrives at the splitter, the middleware tells it how much of the new balance is rebate versus fee, and the splitter moves the rebate USDC into the pot and accounts the fee to the provider. The pot mints a lot to the payer for `rebate × points_per_usdc` with the configured expiry. Only the clerk can mint, and only up to the USDC the pot actually holds. Spend burns lots and reduces the pot's liability. It does not send USDC out on a points payment. Sweep sends USDC back to the provider only when no live points remain.

**Tests.**

- Clerk accounts 0.90 fee and 0.10 rebate from a 1 USDC receipt. Provider can withdraw 0.90. Pot holds 0.10. Payer's live points are 10.
- Clerk cannot mint 100 points for that receipt.
- A second receipt, then expire the first lot. Quote for 1 USDC of points drops. Burning that quote leaves the rate unchanged.
- Non-clerk mint reverts.
- Sweep with live points reverts. Sweep after the last lot expires sends the USDC to the provider.

### U7. Points payment on the middleware

**Goal.** The same 402 offers points. A caller with enough live points burns them and the route runs. No facilitator, no new mint.

**Depends on.** U4, U5, U6.

**Files.** `tollgate/src/tollgate/points.py`, extend `fastapi.py` and the FastAPI tests.

**Approach.** The 402 lists two accepts entries. The USDC one is the x402 exact scheme. The points one names the pot and the point amount from the live quote. The points payload is a signature or a transaction the middleware checks against the pot: the payer burned at least that many points for this operation and this request id. Replay of the same burn fails. A points payment does not call the facilitator and does not call award.

**Tests.**

- 402 body contains both options. The points amount for a 1 USDC call at rate 100 is 100. After the U3 expiry case, it is 95.
- Enough points: 200, and no facilitator call was made.
- Short balance: 402, route did not run.
- The same burn cannot pay a second request.
- A points payment does not increase pot USDC or mint a new lot.

### U8. Example and check command

**Goal.** A stranger can run the weather example and see an unpaid 402, a faked paid 200, and a points 200.

**Depends on.** U7.

**Files.** `tollgate/examples/fastapi_weather/`, `tollgate/README.md`.

**Approach.** Tiny FastAPI app with `/health` and `/weather`. README shows `tollgate init`, editing the weather price, and `Tollgate(...).install()`. `tollgate check` prints priced operations and the points a 1 USDC call would mint at the current peg. The example test uses the fake facilitator from U5 so it runs without Base Sepolia. A scripted note, not a unit, describes the real facilitator run.

**Done when.** `tollgate check` passes on the example, and the example tests cover unpaid, USDC-settled, and points-paid.

---

## Later, not this plan

- Flask, then a proxy mode for APIs we cannot import.
- ENS wildcard directory `{slug}.x402.{provider}.eth`.
- Uniswap resale above the pot rate.
- Bloxchain as the provider owner and the agent payer. The clerk key and the payer address are the seams it wraps.
- Mainnet USDC, a longer expiry, and a real upstream the provider already ships.

---

## Done looks like

`ai/plans/x402-plan.md` is this file. No package and no contracts are created by saving it.
