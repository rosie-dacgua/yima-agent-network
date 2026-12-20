#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
export GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly GOPROXY=off GOTELEMETRY=off
D=$(mktemp -d /private/tmp/yt.XXXXXX)
trap 'rm -rf "$D"' EXIT
export YIMA_TEST_ROOT="$D" YIMA_EXE="$D/yima-net" YIMA_NEXT="$D/upgrade" YIMA_BRIDGE="$D/yima-bridge" YIMA_STDIO="$D/yima-stdio"
unset CLAUDE_CODE_SESSION_ID CODEX_THREAD_ID KILL_DIR KILL_POINT LEASE_TEST YN_CRASH YN_FIXTURE
for app in yima-net yima-bridge yima-stdio; do
 CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$D/$app" "./cmd/$app"
done
CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags '-X github.com/rosie-dacgua/yima-agent-network/internal/cli.Version=1.0.1-test' -o "$YIMA_NEXT" ./cmd/yima-net
go vet ./...
python3 - "$D" <<'PY'
from pathlib import Path
import sys,json
d=Path(sys.argv[1])
overlay={}
for f in Path('internal').rglob('*_test.go'):
 s=f.read_text()
 if 'os.MkdirTemp("/tmp",' in s:
  target=d/(f.parent.name+'-'+f.name)
  target.write_text(s.replace('os.MkdirTemp("/tmp",','os.MkdirTemp("'+str(d)+'",'))
  overlay[str(f.absolute())]=str(target)
(d/'overlay.json').write_text(json.dumps({'Replace':overlay}))
PY
if LC_ALL=C sandbox-exec -D TEST_ROOT="$D" -f scripts/loopback.sb /usr/bin/curl -q --noproxy '*' -v --max-time 2 http://127.0.0.2:1 >"$D/control" 2>&1; then exit 1; fi
grep 'Operation not permitted' "$D/control"
export GOMODCACHE="$(go env GOMODCACHE)" GOCACHE="$(go env GOCACHE)"
export TMPDIR="$D" HOME="$D"
go test -overlay="$D/overlay.json" -race -count=1 -timeout 300s -exec "sandbox-exec -D TEST_ROOT=$D -f $PWD/scripts/loopback.sb" ./...
