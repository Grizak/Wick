#!/usr/bin/env bash
# Regression test: a second Wick process must not block on the toolchain
# cache lock while another Wick process (e.g. the LSP server) holds the
# shared usage lock for the same binary generation.
set -u

BIN="${1:-./dist/wick}"
BIN="$(realpath "$BIN")"
TMP="$(mktemp -d)"
READY="$TMP/ready"
FAILURE="$TMP/holder-failure"
HOLDER_PID=""

cleanup() {
    [ -n "$HOLDER_PID" ] && kill "$HOLDER_PID" 2>/dev/null
    rm -rf "$TMP"
}
trap cleanup EXIT

cat > "$TMP/main.wk" <<'EOF'
import "std/fmt.wk"
fn main(): i32 {
    fmt.print("hello")
    return 0
}
EOF

# Holder: LSP process that opens main.wk (triggering StdlibPath / cache
# lock acquisition), waits for publishDiagnostics, signals readiness,
# then sleeps holding the shared lock.
BIN="$BIN" TMP="$TMP" READY="$READY" FAILURE="$FAILURE" python3 - <<'PYEOF' &
import json, os, subprocess, time

bin_path = os.environ["BIN"]
tmp = os.environ["TMP"]
uri = "file://" + tmp + "/main.wk"
code = open(tmp + "/main.wk").read()

proc = subprocess.Popen([bin_path, "lsp"],
                        stdin=subprocess.PIPE, stdout=subprocess.PIPE)

def send(obj):
    data = json.dumps(obj).encode()
    proc.stdin.write(b"Content-Length: %d\r\n\r\n" % len(data) + data)
    proc.stdin.flush()

def read_msg():
    headers = {}
    while True:
        line = proc.stdout.readline().decode().strip()
        if not line:
            break
        k, v = line.split(":", 1)
        headers[k.strip()] = v.strip()
    return json.loads(proc.stdout.read(int(headers["Content-Length"])))

send({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {
    "processId": None, "rootUri": "file://" + tmp, "capabilities": {}}})
read_msg()
send({"jsonrpc": "2.0", "method": "initialized", "params": {}})
send({"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": {
    "textDocument": {"uri": uri, "languageId": "wick",
                     "version": 1, "text": code}}})

# Wait until first publishDiagnostics: proves cache init finished and
# shared usage lock is held.
while True:
    msg = read_msg()
    if msg.get("method") == "textDocument/publishDiagnostics":
        diagnostics = msg.get("params", {}).get("diagnostics", [])
        cache_errors = [d.get("message", "") for d in diagnostics
                        if "cache" in d.get("message", "").lower()]
        if cache_errors:
            open(os.environ["FAILURE"], "w").write("\n".join(cache_errors))
            raise SystemExit("cache initialization diagnostic: " + "; ".join(cache_errors))
        break

open(os.environ["READY"], "w").close()
time.sleep(60)
proc.terminate()
PYEOF
HOLDER_PID=$!

# Wait for holder to acquire lock, max 15s.
for _ in $(seq 1 150); do
    [ -f "$FAILURE" ] && { echo "FAIL: holder reported a cache error:"; cat "$FAILURE"; exit 1; }
    [ -f "$READY" ] && break
    kill -0 "$HOLDER_PID" 2>/dev/null || { echo "FAIL: holder died"; exit 1; }
    sleep 0.1
done
[ -f "$FAILURE" ] && { echo "FAIL: holder reported a cache error:"; cat "$FAILURE"; exit 1; }
[ -f "$READY" ] || { echo "FAIL: holder never became ready"; exit 1; }

echo "holder LSP running, shared cache lock held"
echo "running second Wick process: $BIN main.wk"

cd "$TMP"
set +e
python3 - "$BIN" <<'PYEOF'
import subprocess, sys
try:
    subprocess.run([sys.argv[1], "main.wk"], check=True, timeout=10)
except subprocess.TimeoutExpired:
    sys.exit(124)
PYEOF
status=$?

if [ "$status" -eq 124 ]; then
    echo "FAIL: second Wick process blocked on cache lock (timeout)"
    exit 1
elif [ "$status" -ne 0 ]; then
    echo "FAIL: second Wick process exited with $status"
    exit 1
fi

echo "PASS: second Wick process completed while LSP held cache lock"
