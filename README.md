# Ardorware 3000

Tollgate sits in front of an API you already run. Priced routes answer HTTP 402. The caller pays USDC on Ethereum Sepolia. A rebate of that payment is minted back to them as points that expire. When points expire, the USDC stays in the pot, so whoever is still holding claims what the others lost.

You do not fork the upstream. Tollgate reads an OpenAPI file, proxies the routes, and strips the payment headers before the request goes on.

## Try it

No key and no deploy. This only shows the 402. No USDC moves.

```bash
cd demo/tollgate
./show.sh
```

Press return between beats. The proxy stays on `127.0.0.1:4020`. PoetryDB is the upstream. One route is free. The poem costs 1 USDC, or points.

## Deploy the contracts

You need Sepolia ETH on one address. That address pays the deploy gas. Your USDC is not spent here. USDC is what a caller pays later, from the wallet that signs the x402 payload.

```bash
set -a && source .env && set +a
cd tollgate
go build -o bin/tollgate ./cmd/tollgate
./bin/tollgate deploy \
  --spec ../demo/tollgate/openapi.yaml \
  --config ../demo/tollgate/tollgate.yaml \
  --rpc "$TOLLGATE_RPC" \
  --private-key "$TOLLGATE_CLERK_KEY" \
  --expiry-seconds 604800 \
  --rebate-bps 1000 \
  --pool-open no
```

Chain id must be `11155111`. On that chain the deploy uses Circle USDC `0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238` and the Uniswap v4 PoolManager `0xE03A1074c86CFeDd5C142C4F04F1a1536e203543`. It deploys the points token, the splitter, the pot, and the hook, initializes a pool, and writes `asset`, `pay_to`, `pot`, `hook`, and `pool` into the yaml. Route prices you already set are left alone.

The private key is the provider and the clerk. `TOLLGATE_CLERK_KEY` and `TOLLGATE_FACILITATOR_KEY` should both be that key. The facilitator key submits the payer's signed USDC transfer and pays the gas. It does not spend its own USDC.

Then start the gate for real:

```bash
./bin/tollgate serve \
  --spec ../demo/tollgate/openapi.yaml \
  --config ../demo/tollgate/tollgate.yaml \
  --upstream https://poetrydb.org
```

`serve` checks that `expiry_seconds` in the yaml matches the pot. If the pool-open flag does not match the hook, it sends `setPoolOpen` from the clerk key.

A paid call still needs an x402 client. The client signs `PAYMENT-SIGNATURE` with a wallet that holds the USDC. This repo does not ship that client. Without the header, the route stays a 402.

## Layout

| Path | What |
| --- | --- |
| `tollgate/` | Go proxy. `init`, `check`, `deploy`, `serve`. |
| `contracts/ardorware/` | Splitter, pot, points token, Uniswap v4 hook. |
| `demo/tollgate/` | OpenAPI and yaml for the PoetryDB proxy. |
| `web/` | Landing page. |

`forge test` runs in `contracts/ardorware`. `go test ./...` runs in `tollgate`.

## License

Copyright 2026 [thisispalash](https://github.com/thisispalash) [khaaliDimaag](https://github.com/khaaliDimaag)

Apache License 2.0. See [LICENSE](LICENSE) if present, or http://www.apache.org/licenses/LICENSE-2.0
