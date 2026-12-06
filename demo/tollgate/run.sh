#!/bin/sh
# Start tollgate in front of PoetryDB. Leave this terminal open.
set -eu

here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
module=$(CDPATH= cd -- "$here/../../tollgate" && pwd)
bin=$module/bin/tollgate
upstream=${UPSTREAM:-https://poetrydb.org}

cd "$module"
go build -o "$bin" ./cmd/tollgate

echo
echo "priced line:"
"$bin" check --spec "$here/openapi.yaml" --config "$here/tollgate.yaml"
echo
echo "upstream  $upstream"
echo "gate      http://127.0.0.1:4020"
echo
echo "This terminal stays on the gate."
echo "In another terminal, from demo/tollgate:  ./show.sh"
echo
echo "Example mode. No gas key. Unpaid calls still return 402."
echo

exec "$bin" serve \
  --spec "$here/openapi.yaml" \
  --config "$here/tollgate.yaml" \
  --upstream "$upstream"
