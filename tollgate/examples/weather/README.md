# Weather

A small API that tollgate can sit in front of. It listens on `:8080`.

```
GET /health   {"status":"ok"}
GET /weather  {"weather":"foggy"}
GET /items/{id}  {"id":"<id>"}
```

Start it from this directory:

```
go run .
```

Generate a config. `init` writes every operation at price `"0"` and refuses to overwrite an existing file:

```
tollgate init --spec openapi.yaml --out tollgate.yaml
```

Edit `tollgate.yaml` and set the weather price. The committed file prices `GET /weather` at `"1"` (1 USDC), with `rebate_bps: 1000` and `accept_points: true`. `GET /health` is `"0"`. `GET /items/{id}` is `"1"`.

Build tollgate from the module directory (`go build -o bin/tollgate ./cmd/tollgate`), then from this directory:

```
tollgate serve --spec openapi.yaml --config tollgate.yaml --upstream http://127.0.0.1:8080
```

The binary is `../../bin/tollgate` when your shell is in this directory.
