#!/bin/sh
# Show their API, run the proxy, then the x402 challenge.
set -eu

here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
module=$(CDPATH= cd -- "$here/../../tollgate" && pwd)
bin=$module/bin/tollgate
gate=${GATE:-http://127.0.0.1:4020}
origin=${ORIGIN:-https://poetrydb.org}
upstream=${UPSTREAM:-https://poetrydb.org}
poem='title/Ozymandias/lines.json'
log=/tmp/tollgate-demo.log

pause() {
  if [ -n "${SHOW_YES:-}" ]; then
    echo
    return
  fi
  printf '\n  press return\n'
  read -r _
  echo
}

beat() {
  printf '\n\n  %s\n\n' "$1"
}

listening() {
  nc -z 127.0.0.1 4020 >/dev/null 2>&1
}

beat "1  their API. no gate."
echo "  Poetry data from PoetryDB (https://poetrydb.org), CC BY 4.0."
echo "  Code: https://github.com/thundercomb/poetrydb  GPL-2.0"
echo
curl -fsS -m 20 "$origin/$poem" | python3 -c '
import json, sys
lines = json.load(sys.stdin)[0]["lines"]
print("\n".join(lines[:4]))
print("...")
'
pause

beat "2  run the proxy."
if [ ! -x "$bin" ]; then
  (cd "$module" && go build -o "$bin" ./cmd/tollgate)
fi
if listening; then
  echo "  already listening on $gate"
else
  echo "  $bin serve --upstream $upstream"
  "$bin" serve \
    --spec "$here/openapi.yaml" \
    --config "$here/tollgate.yaml" \
    --upstream "$upstream" >"$log" 2>&1 &
  echo $! >/tmp/tollgate-demo.pid
  i=0
  while ! listening; do
    i=$((i + 1))
    if [ "$i" -gt 50 ]; then
      echo "proxy did not start"
      cat "$log"
      exit 1
    fi
    sleep 0.1
  done
fi
grep -E 'listening|settlement is off|price=' "$log" 2>/dev/null || true
"$bin" check --spec "$here/openapi.yaml" --config "$here/tollgate.yaml"
pause

beat "3  the same path, through the proxy. x402."
code=$(curl -sS -m 20 -o /tmp/tollgate-lines.json -w "%{http_code}" "$gate/$poem")
python3 - "$code" <<'PY'
import json, sys
code = sys.argv[1]
body = json.load(open("/tmp/tollgate-lines.json"))
accept = body["accepts"][0]
toll = body["tollgate"]
print("HTTP", code)
print("x402Version", body.get("x402Version"))
print("scheme     ", accept.get("scheme"))
print("network    ", accept.get("network"))
print("asset      ", accept.get("asset"))
print("amount     ", accept.get("amount"), "atomic USDC")
print("points     ", toll.get("points"))
print("acceptPoints", toll.get("acceptPoints"))
print("poem lines in this body:", "lines" in body)
PY
echo
if [ -n "${TOLLGATE_CLERK_KEY:-}" ]; then
  beat "4  pay it."
  "$bin" pay "$gate/$poem"
  echo
fi
echo "  back to prez.html."
