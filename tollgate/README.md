# tollgate

tollgate is one reverse proxy. A provider runs the API they already have, and runs tollgate in front of it.

```
client -> tollgate -> upstream HTTP API
```

Tollgate reads an OpenAPI file and `tollgate.yaml`. It matches the method and the path template. A free operation is proxied. An unpaid priced operation is HTTP 402. A USDC payment is a signed authorization. Tollgate checks that signature and submits the transfer itself, then proxies. When a pot is configured, the clerk calls the splitter and then the pot. A points payment is a burn the client already sent. Tollgate checks that burn and proxies. Points do not go through USDC settlement.

The upstream service stays as it is. Tollgate does not authenticate the hop to the upstream.

## Commands

```
tollgate init --spec openapi.yaml [--out tollgate.yaml]
tollgate check --spec openapi.yaml --config tollgate.yaml
tollgate deploy --spec openapi.yaml [--config tollgate.yaml]
tollgate serve --spec openapi.yaml --config tollgate.yaml --upstream http://127.0.0.1:8080 [--listen 127.0.0.1:4020]
```

`init` writes every operation at price `"0"` and refuses to overwrite. It also writes `expiry_seconds: 604800`, `pool_open: false`, and `rebate_bps: 0`. `init` does not prompt. `check` prints `expiry_seconds`, `pool_open`, and one line per priced operation with the rebate bps that apply. `deploy` is the only prompt. It asks for the RPC URL, the private key, the reward symbol, the expiry in seconds, the rebate bps, and whether the pool is open. A flag skips that prompt. The key is not written down. It deploys a new pool and writes `asset`, `pay_to`, `pot`, `hook`, and `pool` into the yaml `init` created. An existing price and an existing per-endpoint `rebate_bps` stay. `serve` listens on `127.0.0.1:4020` unless `--listen` is set. `serve` reads those addresses. It does not deploy again.

`--upstream` is an absolute `http` or `https` URL with no path, or a path of `/`. Tollgate forwards the request path and the raw query unchanged.

With no arguments, tollgate prints this help and exits 0.

A points header is a burn the client already sent. Tollgate reads the USDC liability on that burn. If the points cover the price, the call is proxied and nothing is minted. If they cover part of it, the next 402 asks for the remainder in USDC and does not offer points again. The rebate is basis points of the USDC actually collected, not of the list price. A call with no points header is unchanged.

On Ethereum Sepolia, `deploy` uses Circle USDC and the Uniswap v4 PoolManager. It refuses chain id 1. A local chain such as Anvil gets a fresh test USDC. The pool starts closed: only the tollgate key may swap, and only while it is serving. `pool_open: true` lets anyone swap points for USDC without calling the API. On startup, if `pot.expirySeconds` does not match `expiry_seconds`, serve exits 1 and prints both numbers. If `hook` is set and `poolOpen` does not match `pool_open`, serve sends `setPoolOpen`.

If `mint` succeeds and `seed` fails, the rebate points exist and the pool was not seeded. Tollgate logs `seed-failed` and still proxies. It does not undo `account` or `mint`.

## Example mode and a pot

`pot` of the zero address is example mode. Quotes use an empty pot in memory. The clerk sends no transaction.

Any other `pot` is chain mode. `quote`, `account`, `mint`, and burn checks use the Ethereum RPC. USDC settlement uses the same RPC in either mode, once the facilitator key is set.

`tollgate init` and the weather example use Ethereum Sepolia (`eip155:11155111`) and Circle USDC `0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238`. That token's EIP-712 domain is name `USDC`, version `2`.

A 1 USDC price with a 10% rebate mints 10 points, while paying that call with points on an empty pot costs 100 points.

## Environment

Copy `.env.example` to `.env` and fill it in. Tollgate reads the process environment. It does not load the file by itself.

| Name | Meaning |
| --- | --- |
| `TOLLGATE_RPC` | HTTP URL of an Ethereum node. Required to settle USDC, and required in chain mode. |
| `TOLLGATE_FACILITATOR_KEY` | Hex private key that pays gas and submits the USDC transfer. A leading `0x` is optional. This key does not hold the payer's USDC. |
| `TOLLGATE_CLERK_KEY` | Hex private key of the splitter's clerk. Required when `pot` is not the zero address. It calls `account`, `mint`, and, when `hook` is set and the rebate is not zero, `setCustomer` and `seed`. It can be the same key as `TOLLGATE_FACILITATOR_KEY`. The deploy key is this clerk, the provider, and the gas account. |

Example mode still listens when the facilitator key is missing, and it prints that USDC settlement is off. A priced call can still return 402. Chain mode exits before it listens when any of the three is missing. Keys are never logged.

## Upstream

The upstream port must not be reachable except through tollgate. Keep that port private.

## Build

From this directory. The x402 module needs the Go version in `go.mod`.

```
go test ./...
go build -o bin/tollgate ./cmd/tollgate
```

`examples/weather` is a sample API and a sample `tollgate.yaml`.
