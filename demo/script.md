# The talk

About three and a half minutes of slides, then the terminal, then one line. Black screen, one phrase. Say the sentences under the slide. If the slide already said it, do not say it again.

`prez.html` full screen. Right arrow, space, or the right half of the screen. Left goes back.

The claim, if you forget the order: any API they already run can sit behind tollgate and answer 402. The payment keeps a cut in the caller's hand. The cut dies on a clock. Whoever is still holding takes what the others lost.

Do not open another deck. The terminal later is the same slides, with their server on the other side of the proxy.

| Clock | Slides |
| --- | --- |
| 0:00 | their API, already answers, we don't fork it |
| 0:25 | in front, tollgate, any route, 402 |
| 1:00 | fine, the call still ends |
| 1:20 | a slice, stays, in their hand |
| 1:50 | the clock, 100, hers die, 95 |
| 2:40 | who stays, gets, who doesn't |
| 3:00 | watch. Terminal, from the repo root. Deploy, then the proxy, then pay, then balances. |
| 8:00 | come back |

---

## their API / already answers

Start with a server that is finished. It has routes. It returns data. The developer is not waiting on a frontend, and we are not going to write them one.

## we don't fork it

We do not copy their code. We do not add a payment handler to their repository. Their process keeps running where it runs.

## in front / tollgate

We put one process in front of that process. Tollgate reads the OpenAPI file they already have. Every route is listed. They mark a price, or they leave it free. They set one rebate, or a different rebate per route.

## any route / 402

A free route is proxied. The caller gets their response. A priced route, unpaid, is 402. That is the whole conversion. Any API that can describe its routes becomes x402, because the gate is in front of it, not inside it.

## fine

That 402 is x402. The caller signs USDC. Tollgate submits the transfer. Their server never sees the payment header. Good. This is the door.

## the call still ends

A door that charges is still just a door. The dollars land. The response lands. The caller has nothing that makes the next call to this API different from a call to anyone else who also answers 402.

## a slice / stays

Take the payment apart. The developer keeps most of it. A slice does not go to them. It stays.

## in their hand

That slice is minted to the caller, as points. One hundred points for each dollar of slice. The points are only a claim on the dollars that stayed.

## the clock

The claim has a clock. Use it and it spends. Forget it and it is gone.

## 100

Two callers. Same day. Each one paid, each one holds a hundred points against the same pot. A hundred points is a dollar.

## hers die

She does not come back. Her clock runs out. Her points burn. Her dollar does not return to the developer, and it does not vanish. It is still in the pot.

## 95

His points are a claim on a pot that just lost a claimant. The rate moves. It is no longer a hundred points to the dollar. Fewer points cover the same bill. Ninety-five, if a twentieth of the points died. He did not get a promotion. She was late.

## who stays / gets / who doesn't

That is the product. Who stays gets what who doesn't. The pool will buy the points at the new rate, if the developer left it open. If they closed it, the only place the rate shows up is the next call. A ten dollar call, one dollar of live points, nine dollars of USDC. The next slice is cut from the nine. Not from the ten.

## watch

Leave the deck on this word. Everything below is one terminal, from the repo root. That is the directory which contains `tollgate/` and `demo/`. Do not `cd tollgate` first.

Say this while the transactions confirm. Sepolia is one block at a time, and the command does not print until the end. The silence is the deploy.

"We do not deploy their API. PoetryDB is already on the internet. We do not deploy USDC. Circle's USDC is already on Ethereum Sepolia. We deploy the four contracts that sit between them."

1. Points token. The rebate. Symbol TESTREBATE. Only the pot can mint it.
2. Splitter. This is `payTo`. A dollar arrives, ninety cents stay as the fee, ten cents are the rebate.
3. Pot. The ledger. It records a lot of 10 points for that ten cents, and a clock of seven days.
4. Hook, then a new Uniswap v4 pool of TESTREBATE against USDC. The pool starts at 100 points per dollar. `pool_open` is no, so only tollgate can swap. Their API is still untouched.

Then the gate, the unpaid 402, the paid call, and the balance. The second balance is the proof: 10 live points, expiry a week out, pot holding 0.10 USDC.

```bash
cd /Users/theprimefibber/src/hackathons/agentic-markets/src
if [ -f /tmp/tollgate-demo.pid ]; then kill "$(cat /tmp/tollgate-demo.pid)" 2>/dev/null || true; fi
set -a && . ./.env && set +a
cd tollgate && go build -o bin/tollgate ./cmd/tollgate
./bin/tollgate deploy \
  --spec ../demo/tollgate/openapi.yaml \
  --config ../demo/tollgate/tollgate.yaml \
  --rpc "$TOLLGATE_RPC" \
  --private-key "$TOLLGATE_CLERK_KEY" \
  --token-symbol TESTREBATE \
  --expiry-seconds 604800 \
  --rebate-bps 1000 \
  --pool-open no
cd ..
./demo/tollgate/balances.sh
cd demo/tollgate && ./show.sh
./balances.sh
```

`balances.sh` before `show.sh` should say `live points 0`. After `show.sh`, it should say `live points 10`, `pot usdc 0.100000`, and one lot: `10 points`, `live`, about seven days out.

`show.sh` prints four beats. Press return after each.

1. Their API, no gate. The poem prints.
2. Tollgate in front. `mint=10` is the rebate for paying one dollar in USDC.
3. Unpaid. HTTP 402. `points 100` is the cost of paying that dollar in points, not the rebate. `poem lines in this body: False`.
4. Paid. Wait. Do not talk through the silence. `HTTP 200` and the poem means the dollar settled and the 10 points were minted.

The old pot, with 20 points, is no longer the one in the yaml. Leave it. The video uses the contracts this deploy just printed.

Come back to the deck.

## come back

The call can end and still leave them something. Come back, or lose the cut.
