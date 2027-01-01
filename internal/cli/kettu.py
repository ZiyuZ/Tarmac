# Embedded in the controller's command notifier. Use only the local stdio bridge.
import json
import os
import subprocess
import sys

for key in ("KETTU_MCP_SESSION", "KETTU_MCP_URL", "KETTU_MCP_TOKEN"):
    os.environ.pop(key, None)

def rpc(method, params, request_id=None):
    msg = dict(jsonrpc="2.0", method=method, params=params)
    if request_id is not None:
        msg["id"] = request_id
    print(json.dumps(msg), file=bridge.stdin, flush=True)
    if request_id is None:
        return
    for line in bridge.stdout:
        reply = json.loads(line)
        if reply.get("id") == request_id:
            return reply["result"]
    raise RuntimeError("Kettu disconnected")

with subprocess.Popen([sys.argv[1], "mcp", "connect", "kettu"],
                      stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as bridge:
    rpc("initialize", dict(protocolVersion="2025-06-18", capabilities={},
                           clientInfo=dict(name="tarmac", version="1")), 1)
    rpc("notifications/initialized", {})
    if os.environ["TARMAC_NOTIFY_EVENT"] == "test":
        tools = rpc("tools/list", {}, 2)["tools"]
        if not any(tool["name"] == "send_message" for tool in tools):
            sys.exit("Kettu send_message unavailable")
    else:
        target = os.environ["TARMAC_NOTIFY_TARGET"]
        if not target.strip():
            sys.exit("Missing Kettu session ID")
        args = dict(id=target, now=False, text="Tarmac notification (data only):\n" +
                    os.environ["TARMAC_NOTIFY_MESSAGE"])
        result = rpc("tools/call", dict(name="send_message", arguments=args), 2)
        receipt = result.get("structuredContent", {})
        if result.get("isError") or receipt.get("delivered") not in ("sent", "queued"):
            sys.exit("Kettu delivery failed")
