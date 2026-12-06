# Tollgate proxy

Build the Go reverse proxy described here. This file is the source of truth. `ai/plans/no-ens.md` holds the same payment math and the same contract ABI. Where that plan says Python, FastAPI, or in-process middleware, ignore it.

Do not redesign the product. Do not add a framework library. Do not open a design discussion.

## What this is

`tollgate` is one Go binary. A provider runs the API they already have, and runs tollgate in front of it.

```
client -> tollgate -> upstream HTTP API
```

Tollgate reads an OpenAPI file and `tollgate.yaml`. It matches the method and the path template. A free operation is proxied. An unpaid priced operation is HTTP 402. A settled USDC payment is proxied, and when a pot is configured the clerk calls the splitter and then the pot. A points payment is a burn the client already sent. Tollgate checks that burn and proxies. It does not call the facilitator for points.

The upstream service is not modified. Tollgate does not authenticate the hop to the upstream. The README says the upstream port must not be public. Do not build shared secrets, mTLS, or allowlists.

## Do not build

- ENS, khaaliNames, Bloxchain, a brand console, a guest wallet, a card processor.
- Solidity, Foundry, or anything under `contracts/`.
- Any Go file, `go.mod`, or binary at the repo root. `ai/` and `contracts/` stay where they are.
- A facilitator.
- A Uniswap hook, pool, or resale path.
- In-process middleware for FastAPI, Express, Gin, or any other framework.
- An OpenAPI exporter that reads a framework's routes.
- A persistent database. Points quotes live in memory.
- Expiry scheduling. The `expiry` field parses and is otherwise unused.

## Layout

All source and the built binary live in the `tollgate/` directory. Module path `tollgate`. Go 1.22. `go.mod` is `tollgate/go.mod`. Run every `go` command from `tollgate/`.

```
tollgate/
  go.mod
  go.sum
  .gitignore              # bin/
  README.md
  bin/tollgate            # go build -o bin/tollgate ./cmd/tollgate
  cmd/tollgate/main.go
  internal/cli/cli.go
  internal/spec/spec.go
  internal/config/config.go
  internal/match/match.go
  internal/rate/rate.go
  internal/proxy/proxy.go
  internal/pay/settle.go          # SDK behind this interface
  internal/pay/fake_test.go
  internal/chain/chain.go         # ethclient behind this interface
  internal/chain/abi.go
  internal/points/store.go
  examples/weather/main.go
  examples/weather/openapi.yaml
  examples/weather/tollgate.yaml
  examples/weather/README.md
```

`tollgate/.gitignore` ignores `bin/`. Do not commit the binary. Do not write it to the repo root.

Tests sit next to the package they cover. From `tollgate/`, `go test ./...` passes with no RPC and no facilitator. `gofmt` that tree.

Dependencies to get and commit in `go.sum`:

- `github.com/x402-foundation/x402/go/v2`
- `gopkg.in/yaml.v3`
- `github.com/ethereum/go-ethereum` (`accounts/abi`, `crypto`, `ethclient`, `core/types`)

If an import path in the installed x402 module differs from this doc, follow the installed module. Read its `examples/go/servers/nethttp/main.go` in the module cache (`go env GOMODCACHE`). Keep the behavior in the Tests section. Do not vendor.

## CLI

`tollgate` with no args prints help and exits 0.

Unknown command prints help to stderr and exits 2.

```
tollgate init --spec openapi.yaml [--out tollgate.yaml]
tollgate check --spec openapi.yaml --config tollgate.yaml
tollgate serve --spec openapi.yaml --config tollgate.yaml --upstream http://127.0.0.1:8080 [--listen 127.0.0.1:4020]
```

`--out` defaults to `tollgate.yaml` in the current directory. `init` refuses to overwrite. Exit 1 and print the path.

`serve` requires `--spec`, `--config`, and `--upstream`. `--listen` defaults to `127.0.0.1:4020`. `--upstream` is an absolute `http` or `https` URL with no path, or a path of `/`. A path prefix is an error in this build. Tollgate forwards the request path and raw query unchanged.

Env, read by `serve` only:

| Name | When |
| --- | --- |
| `TOLLGATE_CLERK_KEY` | Required if `pot` is not the zero address. Hex private key, `0x` optional. |
| `TOLLGATE_RPC` | Required if `pot` is not the zero address. HTTP Ethereum URL. |

If `pot` is the zero address, missing env is fine. If `pot` is set and either env is missing, exit 1 before listening. Never log the key.

## Config

```yaml
provider: acme
network: eip155:84532
asset: "0x036CbD53842c5426634e7929541eC2318f3dCF7e"
facilitator: https://x402.org/facilitator
pay_to: "0x0000000000000000000000000000000000000001"   # splitter
pot: "0x0000000000000000000000000000000000000000"      # zero means example mode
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

Operation keys are `METHOD /path`, method uppercase, one space, path as in the spec.

Rules:

- `provider` is a non-empty string.
- `network` matches `eip155:<chainId>`. The chain id is that integer.
- `asset`, `pay_to`, and `pot` are `0x` plus 40 hex digits. Compare addresses case-insensitively.
- `pot` of the zero address is example mode. Quotes use `internal/rate` on an empty pot. No transaction is sent.
- Any other `pot` is chain mode. `quote`, `account`, `mint`, and burn checks use `internal/chain`.
- `points_per_usdc` is an integer greater than 0.
- `expiry` is a positive integer plus `s`, `m`, `h`, or `d`. It must parse. Nothing in the proxy reads it after that.
- `price` is a non-negative decimal string with at most 6 digits after the point. No `$`. `"1"` is `1_000_000` atomic. `"0.1"` is `100_000`. `"0"` is free.
- `rebate_bps` is an integer from 0 through `10_000`. Omitted means 0.
- `accept_points` omitted means false.
- `rebate = priceAtomic * rebate_bps / 10_000`. `fee = priceAtomic - rebate`. Integer division.
- A spec operation missing from the yaml is free, rebate 0, `accept_points` false.
- A yaml operation missing from the spec fails `check`.

OpenAPI extensions fill a field the yaml omits. The yaml wins when both are set.

| Extension | Fills |
| --- | --- |
| `x-tollgate-price` | `price` |
| `x-tollgate-rebate-bps` | `rebate_bps` |
| `x-tollgate-points` | `accept_points` (boolean) |

`check` exits 0 and prints one line per priced operation (atomic price > 0):

```
GET /weather  price=1000000  rebate=100000  mint=10
```

`mint` is the points a fresh pot would mint for that rebate: `rebate * points_per_usdc / 1_000_000`. For the sample weather operation that is `10`, not `100`.

`check` exits 1 when a yaml operation is not in the spec, `rebate_bps` is outside 0..10000, `points_per_usdc` is not positive, a price does not parse, or a required top-level field is missing or malformed.

## OpenAPI

JSON or YAML. OpenAPI 3.x. Read `paths`. Methods: get, post, put, patch, delete, head, options. One operation is method, path template, `operationId`, summary. Ignore `servers`.

If a path item or an operation is a `$ref`, return an error that names the ref and says to inline it. Do not write a ref resolver.

`init` writes every operation at `price: "0"`, `rebate_bps: 0`, `accept_points: false`. Slug rules:

- If `operationId` matches `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`, the slug is the operationId.
- Otherwise slug the path: drop `{` and `}`, lowercase, replace runs of non-alphanumerics with one hyphen, trim hyphens. Empty becomes `op`.
- On collision, append `-2`, `-3`, and so on.

`/items/{item_id}` becomes `items-item-id`. `operationId: weather` becomes `weather`.

## Match

Match the request method and path against the spec templates. `{param}` is one segment and does not match `/`. `GET /items/42` matches `GET /items/{item_id}`. `GET /items/42/extra` does not.

If two templates match, use the one with more static segments. If that still ties, `check` has already failed. Fail `check` on ambiguous templates.

Price `"0"` and unknown paths are proxied. The upstream's status is the status the client sees, including a 404.

Do not use the x402 SDK route table as the matcher. Its keys look like `GET /premium/*` and cannot express `{item_id}`.

## Rate

`internal/rate` is pure. No HTTP, no clock except values the caller passes. A lot is payer, remaining whole points, `expires_at` unix seconds.

```
mintSize(rebateAtomic) = rebateAtomic * pointsPerUsdc / 1_000_000
fee, rebate = priceAtomic * rebateBps / 10_000    # rebate; fee = price - rebate
```

`quote(usdcValue)`:

- `usdcHeld == 0` and `pointsAlive == 0`: `ceil(usdcValue * pointsPerUsdc / 1_000_000)`. `quote(1_000_000)` is `100` when `pointsPerUsdc` is `100`.
- `pointsAlive == 0` and `usdcHeld != 0`: return an error. The caller must sweep first.
- Otherwise `ceil(usdcValue * pointsAlive / usdcHeld)`.

Ceil for positive integers is `(n + d - 1) / d`.

`burn` spends soonest `expires_at` first. Equal expiry keeps slice order. It removes USDC liability and does not model a transfer:

```
liability = points * usdcHeld / pointsAlive    # floor, totals from before the burn
```

A burn larger than the payer's live points returns an error and does not change state. A second burn with the same `paymentId` returns an error and does not change state. `mint` computes the points itself from the rebate. It does not take a caller-supplied points amount. `sweep` returns an error while any points are alive. After every lot is expired, `sweep` records the USDC as sent to the provider and sets `usdcHeld` to 0. A second sweep sends 0.

The proxy's example mode does not keep this state across requests. It calls `quote` on an empty pot. The vectors below are unit tests of this package.

`paymentId` for a USDC settlement is `keccak256(abi.encode(address payer, bytes32 txHash))`. Use `abi.Arguments` to pack, then `crypto.Keccak256`. Unit test this vector:

| Input | Value |
| --- | --- |
| payer | `0x1111111111111111111111111111111111111111` |
| txHash | `0x2222222222222222222222222222222222222222222222222222222222222222` |
| paymentId | `0xf4f69ba108f6504dc58f181a5b843d353a4b9b2ec8149a50e0822656df2c3a8c` |

### Vectors

`pointsPerUsdc` is 100. Assert these in `internal/rate`.

1. Empty pot. `quote(1_000_000) == 100`.
2. Price `1_000_000`, `rebate_bps` `1000`. Fee `900_000`, rebate `100_000`, mint `10`. After that mint: pot USDC `100_000`, payer live points `10`.
3. Ten mints of rebate `1_000_000` each. Pot USDC `10_000_000`. Points alive `1000`. `quote(1_000_000) == 100`.
4. Expire `50` points (a 50-point lot whose `expires_at` is before `now`, plus live lots for the rest). USDC still `10_000_000`. Points alive `950`. `quote(1_000_000) == 95`.
5. Burn `95` points against that state for `1_000_000` of value. Liability removed `1_000_000`. USDC `9_000_000`. Points alive `855`. `quote(1_000_000) == 95`.
6. Another mint of rebate `1_000_000` adds `100` points. USDC `10_000_000`. Points alive `955`. `quote(1_000_000) == 96`.
7. Burn the same `paymentId` twice. The second call errors. Lots from the first burn stay burned.
8. `mintSize(100_000) == 10`. A check that rejects a claimed mint of `100` for rebate `100_000` errors.
9. `sweep` while any points are alive errors. After every lot is expired, `sweep` sends `usdcHeld` to the provider and leaves 0. A second sweep sends 0.

## HTTP behavior

One `http.Handler` wraps `httputil.ReverseProxy`.

Order for each request:

1. Match. Free or unknown: strip the headers named below, proxy.
2. If `X-Tollgate-Points` is set and the operation accepts points: verify the burn. Success: consume the `paymentId`, strip headers, proxy. Do not call the facilitator. Do not call `account` or `mint`. Failure: 402, do not proxy.
3. If a USDC payment header is present: settle. Failure or a settler error: 402, do not proxy. Success and example mode: proxy, and do not call the chain. Success and chain mode: `account`, wait for a successful receipt, then `mint`, wait for a successful receipt, then proxy. If either call errors or the receipt status is 0: 402, do not proxy. Do not unwind a successful `account`.
4. Otherwise the operation is priced and unpaid: write 402.

Strip `X-Tollgate-Points` and the x402 payment header before the upstream sees the request. Use the header name the installed SDK reads. Do not invent a second USDC header.

Proxy errors become 502. A 200 from the upstream is passed through with its body and status. Log one line per request: method, path, matched template or `pass`, and one of `free`, `unpaid`, `settled`, `points`, `reject`. Do not log payment payloads or the clerk key.

### 402 body

Build the USDC challenge with the SDK for this single operation: scheme `exact`, `payTo` from config, the operation price, `network` from config, asset from config when the SDK field exists. The SDK price strings look like `$1`. Add the `$` only at that boundary. The yaml stays `"1"`.

The SDK route key, if you must pass one, is the concrete request path (`GET /items/42`), not the OpenAPI template. Our matcher already chose the operation.

Parse the SDK body as JSON. If it is an object, add a `tollgate` field. If it is not, respond with `{"x402": <sdk body>, "tollgate": <object>}`.

`accept_points: false`:

```json
{"acceptPoints": false}
```

`accept_points: true`. `points` is a decimal string of whole points. `usdcValue` is the atomic price, not the rebate. Example mode, empty pot, price `1`, `points_per_usdc` 100: `points` is `"100"`. The cash mint of `10` is a different number and must not appear here.

```json
{
  "acceptPoints": true,
  "scheme": "points",
  "pot": "0x0000000000000000000000000000000000000000",
  "asset": "0x036CbD53842c5426634e7929541eC2318f3dCF7e",
  "payTo": "0x0000000000000000000000000000000000000001",
  "network": "eip155:84532",
  "paymentId": "0x<64 hex>",
  "points": "100",
  "usdcValue": "1000000"
}
```

Chain mode uses the same object. `points` comes from `pot.quote(usdcValue)` on the RPC. Do not call `internal/rate` for that number.

`paymentId` is 32 bytes from `crypto/rand`, `0x` plus 64 hex chars. Remember it in memory with the points amount until a burn consumes it or one hour passes. A restart drops the map. Two requests must not share an id.

### Points burn

Header `X-Tollgate-Points: <txHash>`.

A burn is valid when all of these hold:

- The tx hash decodes as 32 bytes.
- The checker says the transaction succeeded.
- A `Burned` log from this pot carries this `paymentId`.
- That `paymentId` is one we issued, it is not expired, and it has not been consumed.
- The logged points are at least the quoted points.

On success, mark the id consumed before proxying. A proxy failure still leaves it consumed.

The `Burned` topic is `keccak256("Burned(bytes32,address,uint256,uint256)")` =

```
0x3187123ab5e689048d13e73f57109981a73f794e6be438986401ebfd9e940f9a
```

`topics[1]` is the `paymentId`. `topics[2]` is the payer. The data is `points` then `usdcLiability`, both `uint256`. The log address is the pot.

Tests use a fake checker. The real checker uses `ethclient` and is not called from tests.

### USDC settle

Define an interface in `internal/pay` and call only that from the proxy:

```go
type Settler interface {
    Challenge(ctx context.Context, op PricedOp) (body []byte, err error)
    Settle(ctx context.Context, r *http.Request, op PricedOp) (payer string, txHash string, ok bool, err error)
}
```

The production settler uses `x402.Newx402ResourceServer`, `x402http.NewHTTPFacilitatorClient` with `facilitator` from config, and `evm.NewExactEvmScheme()` registered for `network`. Copy the wiring from the module's net/http example. `Settle` returns the payer and the settlement transaction hash the SDK exposes (`Payer`, `Transaction` on the settle response). `ok == false` is a rejected payment, not a Go error.

Tests install a fake settler. The default test run does not dial the facilitator.

### Chain

Define an interface. The proxy depends on the interface.

```go
type Chain interface {
    Quote(ctx context.Context, usdcValue *big.Int) (*big.Int, error)
    AccountAndMint(ctx context.Context, paymentID [32]byte, payer common.Address, usdc, fee, rebate *big.Int) error
    VerifyBurn(ctx context.Context, txHash string) (paymentID [32]byte, points *big.Int, ok bool, err error)
}
```

`AccountAndMint` sends `splitter.account` and then `pot.mint`, clerk key, chain id from `network`. Wait for each receipt. Status 0 is an error.

```solidity
function account(bytes32 paymentId, address payer, uint256 usdcAmount, uint256 fee, uint256 rebate) external;
function mint(bytes32 paymentId, address payer, uint256 rebateUsdc) external;
function quote(uint256 usdcValue) external view returns (uint256 points);
```

`mint` is passed the rebate in atomic USDC. The contract computes the points. Do not pass `10` or `100` as that argument.

Hardcode those three ABI fragments plus the `Burned` event in `internal/chain/abi.go`. Do not read Foundry artifacts.

## Tests

`go test ./...` covers all of the following with `httptest`. No RPC.

Spec and config:

- A spec with `GET /weather`, `GET /items/{item_id}`, and `GET /health` yields three operations. The item path keeps its template.
- `init` output round-trips through `check` with every price at `0`. A second `init` does not overwrite.
- Weather at price `1` and `rebate_bps` `1000` reloads. `check` prints mint `10`.
- `rebate_bps` `10001` fails. A yaml entry `POST /missing` fails.
- An operation with `x-tollgate-price: "1"` and no yaml price loads as priced. The same key in yaml as `"0"` stays free.

Rate: vectors 1 through 9, the `paymentId` vector, and a burn that asks for more points than the payer has live. That burn errors and leaves the lots unchanged.

Proxy, example mode, fake settler, fake chain that fails the test if called:

- `GET /health` with no payment is 200 from the upstream.
- `GET /weather` with no payment is 402. The body contains the configured `pay_to` and `eip155:84532`. `tollgate.points` is `"100"`, `tollgate.usdcValue` is `"1000000"`, `tollgate.acceptPoints` is true.
- Fake settle success returns a payer and the tx hash from the vector. The upstream returns 200. The chain is not called.
- Fake settle failure. Status 402. The upstream is not called.
- `GET /items/42` matches `GET /items/{item_id}` and is 402 when that operation is priced.
- Unknown path is proxied. The upstream's 404 is the client's 404.
- `GET /weather` with `accept_points` and a fake burn for the `paymentId` from the 402 returns 200. The settler is not called. The same header on the next request is 402 and the upstream is not called again.

Chain mode, still fakes, pot not the zero address:

- Unpaid `GET /weather` uses the fake quote. `tollgate.points` is the fake's number, not a locally computed one.
- Settle success calls `AccountAndMint` with fee `900_000`, rebate `100_000`, usdc `1_000_000`, and the vector's `paymentId` when the fake payer and tx hash are the vector inputs. Then the upstream returns 200.
- `AccountAndMint` returning an error is 402. The upstream is not called.

## Example

`tollgate/examples/weather` is a stdlib server on `:8080`:

- `GET /health` returns `{"status":"ok"}`.
- `GET /weather` returns `{"weather":"foggy"}`.
- `GET /items/{id}` returns `{"id":"<id>"}`.

Commit `openapi.yaml` for those three operations and a `tollgate.yaml` with weather at price `"1"`, `rebate_bps` `1000`, `accept_points` true, health at `"0"`, and items at `"1"`.

`examples/weather/README.md` shows `tollgate init`, editing the weather price, and:

```
tollgate serve --spec openapi.yaml --config tollgate.yaml --upstream http://127.0.0.1:8080
```

`tollgate/README.md` says, in this order: what tollgate does, the three commands, example mode versus a pot, the env vars, and that the upstream must not be reachable except through tollgate. State that a 1 USDC price with a 10% rebate mints 10 points, while paying that call with points on an empty pot costs 100 points. Do not add a README at the repo root.

## Done

From `tollgate/`:

- `go test ./...` exits 0 with no RPC.
- `gofmt -l .` prints nothing.
- `go build -o bin/tollgate ./cmd/tollgate` writes `tollgate/bin/tollgate`.
- That binary supports `init`, `check`, and `serve` as specified.

`contracts/` and the repo root are unchanged. No `go.mod` and no binary outside `tollgate/`.

Wiring a deployed splitter and pot, funding USDC, and a live facilitator call are out of this task.
