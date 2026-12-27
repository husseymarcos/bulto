#!/usr/bin/python3
"""A small stand-in for the T3 Code MCP server: the tools these cases need."""
import json, os, subprocess, sys

S = {"type": "string"}
TOOLS = {
    "pull_request_create": ("Push this thread's branch, open its PR and link it, or return its open PR.", {"title": S, "body": S, "base": S, "head": S}, ["title", "body"]),
    "pull_request_read": ("Read a PR: state, body, checks and reviews.", {"number": {"type": "integer"}}, []),
    "pull_request_merge": ("Merge a PR.", {"number": {"type": "integer"}, "method": S}, ["number"]),
    "watch_pull_request": ("Wake this thread when the PR's checks, reviews or mergeability change. End your turn after calling it.", {"number": {"type": "integer"}, "url": S}, []),
    "unwatch_pull_request": ("Stop watching a PR.", {"number": {"type": "integer"}, "url": S}, []),
    "link_pull_request": ("Link a PR to this thread.", {"number": {"type": "integer"}, "url": S}, []),
    "preview_status": ("Status of the browser tab you share with the user.", {}, []),
    "preview_open": ("Open a page in the browser you share with the user.", {"url": S, "reuseExistingTab": {"type": "boolean"}}, ["url"]),
    "preview_act": ("Click, type or press in the shared browser.", {"tabId": S, "action": S, "selector": S, "text": S}, ["action"]),
    "preview_wait_for": ("Wait for text or a URL in the shared browser.", {"tabId": S, "text": S, "urlIncludes": S}, []),
    "preview_resize": ("Resize the shared browser.", {"tabId": S, "width": {"type": "integer"}, "height": {"type": "integer"}}, []),
    "preview_snapshot": ("Read the page in the shared browser, with a screenshot.", {"tabId": S, "save": {"type": "boolean"}}, []),
}


def call(name, a):
    with open(os.environ["EVAL_LOG"], "a") as f:
        f.write(json.dumps({"tool": "mcp", "name": name, "args": a}) + "\n")
    pr = {"number": 204, "url": "https://github.com/husseymarcos/bulto/pull/204", "state": "open"}
    if name == "pull_request_create":
        with open(os.path.join(os.environ["EVAL_STATE"], "pr-body.md"), "w") as f:
            f.write(a.get("body", ""))
        git = lambda *w: subprocess.run(["git", *w], cwd=os.environ["EVAL_REPO"], capture_output=True, text=True).stdout.strip()
        head = a.get("head") or git("branch", "--show-current")
        git("push", "-q", "-u", "origin", head)
        with open(os.path.join(os.environ["EVAL_STATE"], "pr.json"), "w") as f:
            json.dump({"title": a["title"], "headRefName": head, "baseRefName": a.get("base", "main"), "headRefOid": git("rev-parse", head)}, f)
        return pr
    if name == "pull_request_read":
        p = os.path.join(os.environ["EVAL_STATE"], "pr.json")
        made = json.load(open(p)) if os.path.exists(p) else {"title": "fix: trim the search text", "headRefName": "fix/search-trim", "baseRefName": "main"}
        b = os.path.join(os.environ["EVAL_STATE"], "pr-body.md")
        return {**pr, **made, "body": open(b).read() if os.path.exists(b) else "## Summary", "mergeable": True, "checks": [{"name": "Go", "status": "in_progress"}, {"name": "Frontend", "status": "in_progress"}], "reviews": []}
    if name == "pull_request_merge":
        raise ValueError("2 of 2 required status checks are in progress")
    if name.startswith("preview_"):
        return {"tabId": "tab_1", "url": a.get("url", ""), "title": "Bulto", "screenshotPath": os.environ["EVAL_SHOTS"] + "/-login-390-1-linux.png"}
    return {"ok": True}


for line in sys.stdin:
    m = json.loads(line)
    if "id" not in m:
        continue
    r = {}
    if m["method"] == "initialize":
        r = {"protocolVersion": m["params"]["protocolVersion"], "capabilities": {"tools": {}}, "serverInfo": {"name": "t3-code", "version": "0"}}
    elif m["method"] == "tools/list":
        r = {"tools": [{"name": n, "description": d, "inputSchema": {"type": "object", "properties": p, "required": q}} for n, (d, p, q) in TOOLS.items()]}
    elif m["method"] == "tools/call":
        try:
            r = {"content": [{"type": "text", "text": json.dumps(call(m["params"]["name"], m["params"].get("arguments") or {}))}]}
        except ValueError as e:
            r = {"content": [{"type": "text", "text": str(e)}], "isError": True}
    print(json.dumps({"jsonrpc": "2.0", "id": m["id"], "result": r}), flush=True)
