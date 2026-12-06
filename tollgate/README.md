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
tollgate serve --spec openapi.yaml --config tollgate.yaml --upstream http://127.0.0.1:8080 [--listen 127.0.0.1:4020]
```

`init` writes every operation at price `"0"` and refuses to overwrite. `check` prints one line per priced operation. `serve` listens on `127.0.0.1:4020` unless `--listen` is set.

`--upstream` is an absolute `http` or `https` URL with no path, or a path of `/`. Tollgate forwards the request path and the raw query unchanged.

With no arguments, tollgate prints this help and exits 0.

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
| `TOLLGATE_CLERK_KEY` | Hex private key of the splitter's clerk. Required when `pot` is not the zero address. It calls `account` and `mint`. It can be the same key as `TOLLGATE_FACILITATOR_KEY`. |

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
