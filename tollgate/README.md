# tollgate

tollgate is one reverse proxy. A provider runs the API they already have, and runs tollgate in front of it.

```
client -> tollgate -> upstream HTTP API
```

Tollgate reads an OpenAPI file and `tollgate.yaml`. It matches the method and the path template. A free operation is proxied. An unpaid priced operation is HTTP 402. A settled USDC payment is proxied. When a pot is configured, the clerk calls the splitter and then the pot. A points payment is a burn the client already sent. Tollgate checks that burn and proxies. It does not call the facilitator for points.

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

`pot` of the zero address is example mode. Quotes use an empty pot in memory. No transaction is sent.

Any other `pot` is chain mode. `quote`, `account`, `mint`, and burn checks use the Ethereum RPC.

A 1 USDC price with a 10% rebate mints 10 points, while paying that call with points on an empty pot costs 100 points.

## Environment

`serve` reads these when `pot` is not the zero address. Example mode does not need them.

| Name | Meaning |
| --- | --- |
| `TOLLGATE_CLERK_KEY` | Hex private key of the clerk. A leading `0x` is optional. |
| `TOLLGATE_RPC` | HTTP URL of an Ethereum node. |

If `pot` is set and either variable is missing, tollgate exits before it listens. The key is never logged.

## Upstream

The upstream port must not be reachable except through tollgate. Keep that port private.

## Build

From this directory. The x402 module needs the Go version in `go.mod`.

```
go test ./...
go build -o bin/tollgate ./cmd/tollgate
```

`examples/weather` is a sample API and a sample `tollgate.yaml`.
