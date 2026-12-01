#!/usr/bin/env python3
"""Minimal MCP stdio client for gnomcp.

Drives the same tools an LLM agent (Claude Code, Cursor, Codex...) calls,
so the Questboard flow can be shown and tested without an editor:

    ./mcpcall.py gno_render '{"realm":"gno.land/r/.../questboard","path":"api/quests/open","profile":"testnet"}'
    ./mcpcall.py --list

Several calls can be chained in one session: pass tool/args pairs.
"""
import json, os, subprocess, sys

GNOMCP = os.environ.get("GNOMCP", "gnomcp")

def main():
    argv = sys.argv[1:]
    p = subprocess.Popen([GNOMCP], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                         stderr=subprocess.DEVNULL, text=True, bufsize=1)
    nid = [0]
    def rpc(method, params=None, notify=False):
        msg = {"jsonrpc": "2.0", "method": method}
        if params is not None:
            msg["params"] = params
        if not notify:
            nid[0] += 1
            msg["id"] = nid[0]
        p.stdin.write(json.dumps(msg) + "\n"); p.stdin.flush()
        if notify:
            return None
        while True:
            line = p.stdout.readline()
            if not line:
                raise SystemExit("gnomcp exited")
            r = json.loads(line)
            if r.get("id") == nid[0]:
                return r
    rpc("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                       "clientInfo": {"name": "questboard-mcpcall", "version": "0.1"}})
    rpc("notifications/initialized", notify=True)
    if argv and argv[0] == "--list":
        for t in rpc("tools/list", {})["result"]["tools"]:
            print(t["name"])
        return
    for i in range(0, len(argv), 2):
        tool, args = argv[i], json.loads(argv[i + 1]) if i + 1 < len(argv) else {}
        r = rpc("tools/call", {"name": tool, "arguments": args})
        print(f"### {tool}")
        if "error" in r:
            print("ERROR:", json.dumps(r["error"]))
            continue
        for c in r["result"].get("content", []):
            if c.get("type") == "text":
                print(c["text"])
            elif c.get("type") == "resource":
                print(c["resource"].get("text", ""))
        if r["result"].get("isError"):
            print("(tool reported an error)")
    p.stdin.close(); p.wait(timeout=10)

if __name__ == "__main__":
    main()
