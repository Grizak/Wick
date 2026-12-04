import json, subprocess, sys

def send(proc, obj):
    data = json.dumps(obj).encode()
    proc.stdin.write(f"Content-Length: {len(data)}\r\n\r\n".encode() + data)
    proc.stdin.flush()

def read(proc):
    headers = {}
    while True:
        line = proc.stdout.readline().decode().strip()
        if not line:
            break
        k, v = line.split(":", 1)
        headers[k.strip()] = v.strip()
    length = int(headers["Content-Length"])
    body = proc.stdout.read(length)
    return json.loads(body)

proc = subprocess.Popen(["./dist/wick", "lsp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE)

# 1. initialize
send(proc, {"jsonrpc":"2.0","id":1,"method":"initialize","params":{
    "processId": None, "rootUri": "file:///tmp", "capabilities": {}
}})
print("initialize:", read(proc))

# 2. initialized
send(proc, {"jsonrpc":"2.0","method":"initialized","params":{}})

# 3. didOpen with your multiple_parse_errors file
code = "fn main() {\n    let x = ;\n    let y = ;\n    let z = ;\n}\n"
send(proc, {"jsonrpc":"2.0","method":"textDocument/didOpen","params":{
    "textDocument": {"uri":"file:///tmp/main.wk","languageId":"wick","version":1,"text":code}
}})

# 4. should get publishDiagnostics with 3 diags
print("diagnostics:", read(proc))

proc.terminate()