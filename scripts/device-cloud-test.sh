#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
D=$(mktemp -d)
trap 'rm -rf "$D"' EXIT
export YIMA_CLIENT="$D/yima-client"
CGO_ENABLED=0 go build -trimpath -o "$YIMA_CLIENT" ./cmd/yima-client
go test -count=1 -timeout 60s -v -run '^TestDevice(Cloud|Grant|Endpoint)$' ./internal/device ./test/e2e
