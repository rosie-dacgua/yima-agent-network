#!/bin/sh
# Build a private, checkout-local installation and verify it over loopback.
set -eu
umask 077
cd "$(dirname "$0")/.."
case "$(uname -s)" in
  Darwin|Linux) ;;
  *) echo 'Use macOS or Linux.' >&2; exit 1 ;;
esac
if [ "$(id -u)" = 0 ]; then
  echo 'Run as a regular user, without sudo.' >&2
  exit 1
fi
if [ -e bin ] || [ -L bin ]; then
  echo 'bin already exists. Use a fresh checkout to avoid overwriting files.' >&2
  exit 1
fi
command -v go >/dev/null || { echo 'Go 1.26.5 or later is required.' >&2; exit 1; }
export GOENV=off GOWORK=off GOTOOLCHAIN=local GOTELEMETRY=off CGO_ENABLED=0
unset GOFLAGS CLAUDE_CODE_SESSION_ID CODEX_THREAD_ID KILL_DIR KILL_POINT LEASE_TEST YN_CRASH YN_FIXTURE
stage=$(mktemp -d /tmp/yima.XXXXXX)
trap 'rm -rf "$stage"' EXIT
trap 'exit 1' HUP INT TERM
go version
go mod download
go mod verify
export GOPROXY=off
go build -mod=readonly -trimpath -o "$stage/" ./cmd/...
"$stage/yima-net" version
export YIMA_TEST_ROOT="$stage" YIMA_EXE="$stage/yima-net" YIMA_BRIDGE="$stage/yima-bridge" YIMA_STDIO="$stage/yima-stdio"
go test -mod=readonly -count=1 -v -run '^TestTeamBridge$' ./test/e2e >"$stage/results" 2>&1 || {
  cat "$stage/results" >&2
  exit 1
}
cat "$stage/results"
grep -q '^--- PASS: TestTeamBridge ' "$stage/results" || exit 1
mkdir bin
for app in yima-net yima-bridge yima-stdio yima-tls; do
  cp "$stage/$app" "bin/$app"
done
echo "Yima ready: $PWD/bin/yima-net"
echo 'Local simulation passed. No persistent services or cloud connectors configured.'
