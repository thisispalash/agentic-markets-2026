#!/bin/sh
set -e
cd "$(dirname "$0")/../.."
set -a
. ./.env
set +a
cd tollgate
go build -o bin/tollgate ./cmd/tollgate
exec ./bin/tollgate balance --config ../demo/tollgate/tollgate.yaml
