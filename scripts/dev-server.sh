#!/bin/sh
# Starts a throwaway teacup for manual or browser testing.
#
#   eval "$(scripts/dev-server.sh [PORT])"   # sets TEACUP_URL, TEACUP_PID, TEACUP_DIR
#   ...
#   kill "$TEACUP_PID"; rm -rf "$TEACUP_DIR"
#
# Builds the binary (into a temp dir kept per checkout, so an unchanged tree
# skips the link step), runs it in a fresh temp dir with USERNAME=test,
# PASSWORD=test and an empty UPLOAD_DIR (so no .env or real uploads are
# touched), and returns as soon as /healthz answers. PORT defaults to a free
# one. The server log is $TEACUP_DIR/server.log.
set -eu
cd "$(dirname "$0")/.."

port=${1:-$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')}
tmp=${TMPDIR:-/tmp}
bin="$tmp/teacup-dev-bin-$(printf %s "$PWD" | cksum | cut -d' ' -f1)/teacup"
go build -o "$bin" ./src
dir=$(mktemp -d "$tmp/teacup-dev.XXXXXX")

# Run from $dir so a .env in the repo is not picked up
(cd "$dir" && USERNAME=test PASSWORD=test PORT=":$port" UPLOAD_DIR="$dir/uploads" \
    exec "$bin" >"$dir/server.log" 2>&1) &
pid=$!
url="http://127.0.0.1:$port"

# Poll every 50ms, give up after 10s
i=0
until curl -fs -o /dev/null "$url/healthz"; do
    if ! kill -0 "$pid" 2>/dev/null; then
        echo "teacup exited during startup:" >&2; cat "$dir/server.log" >&2; exit 1
    fi
    i=$((i + 1))
    if [ "$i" -ge 200 ]; then
        echo "teacup did not answer /healthz within 10s" >&2; kill "$pid"; exit 1
    fi
    sleep 0.05
done

echo "TEACUP_URL=$url"
echo "TEACUP_PID=$pid"
echo "TEACUP_DIR=$dir"
echo "export TEACUP_URL TEACUP_PID TEACUP_DIR"
