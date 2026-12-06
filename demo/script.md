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
| 3:00 | watch. Terminal, three beats, one per slide you already showed. |
| 5:00 | come back |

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

Leave the deck on this word. The next three things are the slides you already said, on their real server. PoetryDB is not ours. It is a public poem API.

Beat 1. Their API, no gate. Advance nothing yet. Say "this already answers," and run:

```
curl -fsS https://poetrydb.org/title/Ozymandias/lines.json
```

Beat 2. In front. From the repo:

```
cd tollgate && go build -o bin/tollgate ./cmd/tollgate
./bin/tollgate serve \
  --spec ../demo/tollgate/openapi.yaml \
  --config ../demo/tollgate/tollgate.yaml \
  --upstream https://poetrydb.org
```

Say "their routes, our process. Authors are free. The poem has a price and a rebate. We did not change their code."

Beat 3. 402. Another terminal:

```
curl -sS -D- http://127.0.0.1:4020/title/Ozymandias/lines.json
```

Say "same path. Payment required. One dollar, or the points. Their host is on the other side and does not know."

Read the amount off the screen if the room is quiet. Come back to the deck.

## come back

The call can end and still leave them something. Come back, or lose the cut.
