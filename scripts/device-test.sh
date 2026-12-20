#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
D=$(mktemp -d /tmp/yd.XXXXXX)
trap 'rm -rf "$D"' EXIT
export YIMA_TEST_ROOT="$D" YIMA_EXE="$D/yima-net" YIMA_CLIENT="$D/yima-client" YIMA_DEVICE="$D/yima-device"
unset CLAUDE_CODE_SESSION_ID CODEX_THREAD_ID KILL_DIR KILL_POINT LEASE_TEST YN_CRASH YN_FIXTURE
CGO_ENABLED=0 go build -buildvcs=false -trimpath -o "$D/" ./cmd/yima-net ./cmd/yima-client ./cmd/yima-device
go test -buildvcs=false -count=1 -timeout 90s -v -run '^TestDevice' ./internal/device ./test/e2e
