# Tollgate, three minutes

One chapter, not the whole talk. About forty seconds on the poem and their API, about ninety seconds on tollgate, then the live part: show PoetryDB, run the proxy, show the x402 402.

The deck is Lessig's method, cut to that clock. Black field, one phrase. [The reference talk](https://www.youtube.com/watch?v=JzuCE7lDYrM). What you say is `SCRIPT.md`.

## Stage

1. Full screen `deck.html`.
2. On **watch**, run `./show.sh` in this directory.
3. The script curls [PoetryDB](https://poetrydb.org) with no gate, starts tollgate in front of it, then requests the same poem through the proxy.
4. Back to the deck for the last three words.

Poem data is CC BY 4.0 from PoetryDB. The server code is GPL-2.0, [thundercomb/poetrydb](https://github.com/thundercomb/poetrydb). We do not fork it.

`tollgate.yaml` leaves `GET /author` free and prices `GET /title/{title}/lines.json` at 1 USDC, with points accepted. Pot is the zero address, so this stage sends no clerk transaction and no USDC transfer. The 402 is still the x402 challenge.

## Rehearse

```
./show.sh
```

Return advances each beat. `SHOW_YES=1 ./show.sh` does not wait. The proxy stays up on `127.0.0.1:4020` after the script ends. `./run.sh` is the same server in the foreground, if you would rather start it yourself and skip the launch inside `show.sh`.
