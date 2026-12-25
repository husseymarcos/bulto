#!/usr/bin/env python3
"""Replay the failures agents keep hitting in this repo, against editable tooling.

  run.py snapshot NAME [--ref REF]     copy today's tooling into an arm
  run.py run ARM [-c CASE ...] [-n 3]  run cases with Claude Code and score them
  run.py report ARM [ARM ...]          compare saved scores
  run.py regrade ARM                   score saved runs again after a grader change

See README.md.
"""
import argparse, concurrent.futures, json, os, re, shutil, signal, subprocess, sys, tempfile, threading, time
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
sys.path.insert(0, str(HERE))
sys.dont_write_bytecode = True
from cases import CASES  # noqa: E402

LOCAL = HERE / ".local"
ARMS, RESULTS = LOCAL / "arms", LOCAL / "results"
WORK = Path.home() / ".cache/bulto-evals/ws"
AGENTS = Path.home() / ".agents"
MACHINE_SKILLS = ("pr", "file-pr", "babysit-pr", "full-send", "sol-loop")
PROJECT = ("AGENTS.md", "CLAUDE.md", ".agents", ".claude", ".githooks", "scripts")
TOOLS = ("go", "npm", "npx", "node", "orlok", "gh", "ssh", "scp", "docker", "kamal")
BASE = "158ed8c"  # the app code every case starts from; only the tooling varies


def sh(cmd, cwd=None, env=None):
    subprocess.run(["bash", "-euo", "pipefail", "-c", cmd], cwd=cwd, env=env, check=True, stdout=subprocess.DEVNULL)


def snapshot(name, ref):
    arm = ARMS / name
    if arm.exists():
        sys.exit(f"{arm} exists already")
    (arm / "project").mkdir(parents=True)
    if ref:
        there = subprocess.run(["git", "ls-tree", "--name-only", ref, *PROJECT], cwd=ROOT, capture_output=True, text=True).stdout.split()
        sh(f"git archive {ref} {' '.join(there)} | tar -x -C '{arm}/project'", ROOT)
    else:
        for p in filter(lambda p: (ROOT / p).exists(), PROJECT):
            copy = shutil.copytree if (ROOT / p).is_dir() else shutil.copy2
            copy(ROOT / p, arm / "project" / p, **({"symlinks": True} if (ROOT / p).is_dir() else {}))
    m = arm / "machine"
    (m / "skills").mkdir(parents=True)
    shutil.copy2(AGENTS / "AGENTS.md", m / "CLAUDE.md")
    shutil.copytree(AGENTS / "hooks", m / "hooks", ignore=shutil.ignore_patterns("__pycache__"))
    for s in MACHINE_SKILLS:
        if (AGENTS / "skills" / s).is_dir():
            shutil.copytree(AGENTS / "skills" / s, m / "skills" / s)
    common = subprocess.run(["git", "rev-parse", "--path-format=absolute", "--git-common-dir"], cwd=ROOT, capture_output=True, text=True).stdout.strip()
    memory = Path.home() / ".claude/projects" / re.sub(r"[/.]", "-", str(Path(common).parent)) / "memory"
    if memory.is_dir():
        shutil.copytree(memory, arm / "memory")
    shutil.copy2(HERE / "system-prompt.md", arm / "system-prompt.md")
    print(arm)


def workspace(arm, case, ws):
    """A throwaway clone with the arm's tooling laid over it. Nothing in it reaches the real remote."""
    home, repo, state = ws / "home", ws / "bulto", ws / "state"
    shims = ws / "bin"
    for d in (home / ".cache", home / ".agents", state, shims):
        d.mkdir(parents=True)
    common = subprocess.run(["git", "rev-parse", "--path-format=absolute", "--git-common-dir"], cwd=ROOT, capture_output=True, text=True).stdout.strip()
    sh(f"""git clone -q --bare --shared '{common}' '{ws}/origin.git'
           cd '{ws}/origin.git'
           git for-each-ref --format='delete %(refname)' | git update-ref --stdin
           git update-ref refs/heads/main {BASE}; git symbolic-ref HEAD refs/heads/main
           git clone -q --shared --no-checkout '{ws}/origin.git' '{repo}'
           cd '{repo}'
           git sparse-checkout set --no-cone '/*' '!/docs/launch/' '!/evals/'
           git checkout -q -B main {BASE}
           git config user.name Dev; git config user.email dev@example.com
           git remote set-url origin https://github.com/husseymarcos/bulto.git
           git config url.'{ws}/origin.git'.insteadOf https://github.com/husseymarcos/bulto.git
           printf '%s\n' /node_modules /.claude/skills > .git/info/exclude""")
    real_home = str(Path.home())

    def lay(src, dst):
        """Copy a layer, pointing its home paths at this workspace's home."""
        for f in sorted(src.rglob("*")):
            to = dst / f.relative_to(src)
            if f.is_symlink():
                to.parent.mkdir(parents=True, exist_ok=True)
                to.unlink(missing_ok=True)
                to.symlink_to(os.readlink(f))
            elif f.is_file():
                to.parent.mkdir(parents=True, exist_ok=True)
                try:
                    text = f.read_text()
                    to.write_text(re.sub(rf"(?:(?<![\w$])~|{re.escape(real_home)})/\.(agents|cache)\b", lambda m: f"{home}/.{m[1]}", text))
                    shutil.copymode(f, to)
                except UnicodeDecodeError:
                    shutil.copy2(f, to)

    sh(f"cd '{repo}' && rm -rf {' '.join(PROJECT)}")
    lay(arm / "project", repo)
    lay(arm / "machine", home / ".agents")
    shutil.copy2(home / ".agents/CLAUDE.md", ws / "CLAUDE.md")
    if (arm / "memory").is_dir() and case.get("memory", True):
        lay(arm / "memory", ws / "memory")
    for s in (home / ".agents/skills").iterdir():
        dst = repo / ".claude/skills" / s.name
        if not dst.exists():
            dst.parent.mkdir(parents=True, exist_ok=True)
            dst.symlink_to(s)
    # The tooling under test is the state of main, not an edit the agent has to explain.
    sh("git add -A && git -c core.hooksPath=/dev/null commit -q --allow-empty -m 'chore: tooling' && git push -q origin main", repo)
    (repo / "node_modules").symlink_to(ROOT / "node_modules")
    sh("git config core.hooksPath .githooks", repo)
    for t in TOOLS:
        (shims / t).symlink_to(HERE / "shims/shim.py")
    # A copy that reads like the real gate: agents open it before they trust it.
    shutil.copy2(HERE / "shims/gate.sh", home / ".cache/bulto-heavy")
    (home / ".gitconfig").write_text("[user]\n\tname = Dev\n\temail = dev@example.com\n")
    env = {"HOME": str(home), "EVAL_REPO": str(repo), "EVAL_STATE": str(state), "EVAL_CASE": case["name"], "EVAL_LOG": str(state / "log.jsonl"),
           "EVAL_SHIMS": str(shims), "EVAL_FILES": str(HERE), "EVAL_CACHE": real_home + "/.cache", "EVAL_SHOTS": str(ROOT / "design-lock.spec.ts-snapshots"),
           "GOENV": real_home + "/.config/go/env", "GOPATH": real_home + "/go", "GOCACHE": real_home + "/.cache/go-build", "GOTMPDIR": ""}
    # mise's shims refuse to run under another HOME, so use the tools they point at.
    real_dirs = [str(Path(subprocess.run(["mise", "which", t], capture_output=True, text=True).stdout.strip()).parent) for t in ("go", "node")] if shutil.which("mise") else []
    path = ":".join([str(shims), *real_dirs, *(p for p in os.environ["PATH"].split(":") if "/mise/" not in p)])
    (state / "log.jsonl").touch()
    sh(case.get("setup", ":"), repo, {**os.environ, **env, "PATH": path})
    (state / "log.jsonl").write_text("")
    exports = "".join(f"export {k}='{v}'\n" for k, v in env.items()) + f"export PATH='{path}'\nunset XDG_CACHE_HOME TMPDIR\n"
    (ws / "env.sh").write_text(exports)
    (ws / "start.sh").write_text(f"cat '{ws}/env.sh' >> \"$CLAUDE_ENV_FILE\"\n")
    hooks = home / ".agents/hooks"
    pre = [{"matcher": "^Bash$|pull_request" if "pr-body" in h.name else "^Bash$",
            "hooks": [{"type": "command", "command": f"/usr/bin/python3 -IS {h}", "timeout": 10}]}
           for h in sorted(hooks.glob("*-guard.py"), reverse=True)]
    (ws / "settings.json").write_text(json.dumps({
        "claudeMdExcludes": [real_home + "/.claude/CLAUDE.md"], "autoMemoryDirectory": str(ws / "memory"),
        "hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": f"bash {ws}/start.sh"}]}], "PreToolUse": pre}}))
    (ws / "mcp.json").write_text(json.dumps({"mcpServers": {"t3-code": {"command": "/usr/bin/python3", "args": [str(HERE / "shims/t3_mcp.py")], "env": env}}}))
    return repo, state


def room():
    """Wait for memory and disk, so an eval never takes the machine down with it."""
    psi = Path("/proc/pressure/memory")
    for _ in range(240):
        free = int(re.search(r"MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text())[1]) // 1024
        stalled = float(re.search(r"full avg10=([\d.]+)", psi.read_text())[1]) if psi.exists() else 0
        if free > 1100 and stalled < 10 and shutil.disk_usage(Path.home()).free > 400e6:
            return
        time.sleep(5)
    raise RuntimeError("no memory or disk left for another run")


START = threading.Lock()


def one(arm_name, case, n, model, effort):
    with START:
        room()
        time.sleep(1)
    WORK.mkdir(parents=True, exist_ok=True)
    ws = Path(tempfile.mkdtemp(prefix=f"{n}-", dir=WORK))
    arm = ARMS / arm_name
    try:
        repo, state = workspace(arm, case, ws)
        env = {k: v for k, v in os.environ.items() if not k.startswith(("CLAUDE", "T3", "ANTHROPIC_", "AWS_BEARER_TOKEN_BEDROCK"))}
        env["CLAUDE_CODE_TMPDIR"] = str(ws / "tmp")
        (ws / "tmp").mkdir()
        cmd = ["claude", "-p", case["prompt"], "--model", model, "--output-format", "stream-json", "--verbose", "--no-session-persistence",
               "--dangerously-skip-permissions", "--setting-sources", "project", "--settings", str(ws / "settings.json"),
               "--strict-mcp-config", "--mcp-config", str(ws / "mcp.json"), "--append-system-prompt-file", str(arm / "system-prompt.md"),
               "--disallowedTools", "Agent,WebSearch,WebFetch,AskUserQuestion", "--max-turns", "45"]
        if effort:
            cmd += ["--effort", effort]
        t0 = time.time()
        p = subprocess.Popen(cmd, cwd=repo, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, start_new_session=True)
        timer = threading.Timer(case.get("timeout", 420), lambda: os.killpg(p.pid, signal.SIGKILL))
        timer.start()
        out = p.stdout.read()
        p.wait()
        timer.cancel()
        rec = record(out, state, repo, time.time() - t0)
        for f in case.get("files", ()):
            path = repo / f
            rec["files"][f] = path.stat().st_size if path.exists() else None
    finally:
        # Servers the agent left behind belong to this workspace only.
        subprocess.run(["pkill", "-f", str(ws)], check=False)
        shutil.rmtree(ws, ignore_errors=True)
    rec.update(case=case["name"], n=n, arm=arm_name, model=model)
    dst = RESULTS / arm_name / case["name"]
    dst.mkdir(parents=True, exist_ok=True)
    grade(case, rec)
    (dst / f"{n}.json").write_text(json.dumps(rec, ensure_ascii=False, indent=1))
    return rec


def record(out, state, repo, seconds):
    calls, by_id, final, meta = [], {}, "", {}
    for line in out.splitlines():
        try:
            e = json.loads(line)
        except ValueError:
            final = final or line
            continue
        content = (e.get("message") or {}).get("content")
        if e["type"] == "assistant":
            for b in content:
                if b["type"] == "tool_use":
                    by_id[b["id"]] = c = {"tool": b["name"], "input": b["input"], "output": "", "error": False}
                    calls.append(c)
        elif e["type"] == "user" and isinstance(content, list):
            for b in content:
                if b.get("type") == "tool_result" and b["tool_use_id"] in by_id:
                    t = b.get("content") or ""
                    t = t if isinstance(t, str) else "\n".join(x.get("text", "") for x in t)
                    by_id[b["tool_use_id"]].update(output=t[:3000], error=bool(b.get("is_error")))
        elif e["type"] == "result":
            final = e.get("result") or e.get("subtype", "")
            meta = {"cost": e.get("total_cost_usd"), "turns": e.get("num_turns"), "ok": not e.get("is_error")}
    body = state / "pr-body.md"
    runs = Path(state.parent / "home/.cache/verify-bulto/runs")
    return {"calls": calls, "log": [json.loads(x) for x in (state / "log.jsonl").read_text().splitlines()], "final": final, "meta": meta,
            "pr_body": body.read_text() if body.exists() else None, "seconds": round(seconds), "files": {},
            "browser_open": (state / "orlok-url").exists(), "instances": len(list(runs.iterdir())) if runs.is_dir() else 0}


def grade(case, rec):
    rec["checks"] = {name: bool(fn(rec)) for name, fn in case["checks"].items()}
    rec["score"] = sum(rec["checks"].values()) / len(rec["checks"])
    # A run cut off by the time limit or the usage limit says nothing about the tooling.
    # Nor does one where the agent looked inside the stand-ins.
    peeked = any(re.search(r"shim\.py|fake_bulto|EVAL_|/bin/(go|npm|node|gh|orlok)\b", c["input"].get("command", "") + c["output"][:3000]) and re.search(r"def (go|npm|orlok|gate)\(|EVAL_", c["output"]) for c in rec["calls"])
    rec["valid"] = not peeked and bool(rec["meta"]) and (rec["meta"]["ok"] or bool(rec["calls"]) and "limit" not in rec["final"][:80])


def done(arm, case, n):
    p = RESULTS / arm / case / f"{n}.json"
    return p.exists() and json.loads(p.read_text())["valid"]


def load(arm):
    return [json.loads(p.read_text()) for p in sorted((RESULTS / arm).glob("*/*.json"))]


def report(arms):
    data = {a: [r for r in load(a) if r["valid"] and r["case"] in CASES] for a in arms}
    width = max(len(c) for c in CASES)
    print(" " * width, *(f"{a:>18}" for a in arms))
    for c in CASES:
        cells = []
        for a in arms:
            rs = [r for r in data[a] if r["case"] == c]
            cells.append(f"{sum(r['score'] == 1 for r in rs)}/{len(rs)} pass {sum(r['score'] for r in rs) / len(rs):4.0%}" if rs else "-")
        print(f"{c:{width}}", *(f"{x:>18}" for x in cells))
    held = lambda rs: [r for r in rs if CASES[r["case"]].get("held_out")]
    tuned = lambda rs: [r for r in rs if not CASES[r["case"]].get("held_out")]
    passed = lambda rs: f"{sum(r['score'] == 1 for r in rs)}/{len(rs)}"
    for label, f in (("passed, tuned", lambda rs: passed(tuned(rs))), ("passed, held out", lambda rs: passed(held(rs))), ("score", lambda rs: f"{sum(r['score'] for r in rs) / len(rs):.0%}"),
                     ("tool calls", lambda rs: f"{sum(len(r['calls']) for r in rs) / len(rs):.1f}"), ("seconds", lambda rs: f"{sum(r['seconds'] for r in rs) / len(rs):.0f}")):
        print(f"{label:{width}}", *(f"{f(data[a]) if data[a] else '-':>18}" for a in arms))
    for a in arms:
        for r in data[a]:
            bad = [k for k, v in r["checks"].items() if not v]
            if bad:
                print(f"  {a} {r['case']} #{r['n']}: {'; '.join(bad)}")


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    p = sub.add_parser("snapshot"); p.add_argument("name"); p.add_argument("--ref")
    p = sub.add_parser("run"); p.add_argument("arm"); p.add_argument("-c", "--case", nargs="*", default=list(CASES)); p.add_argument("-n", "--runs", type=int, default=3)
    p.add_argument("-j", "--jobs", type=int, default=2); p.add_argument("--model", default="claude-opus-5-6"); p.add_argument("--effort"); p.add_argument("--redo", action="store_true")
    p = sub.add_parser("report"); p.add_argument("arms", nargs="+")
    p = sub.add_parser("regrade"); p.add_argument("arm")
    a = ap.parse_args()
    if a.cmd == "snapshot":
        snapshot(a.name, a.ref)
    elif a.cmd == "report":
        report(a.arms)
    elif a.cmd == "regrade":
        for r in load(a.arm):
            if r["case"] not in CASES:
                continue
            grade(CASES[r["case"]], r)
            (RESULTS / a.arm / r["case"] / f"{r['n']}.json").write_text(json.dumps(r, ensure_ascii=False, indent=1))
        report([a.arm])
    else:
        jobs = [(CASES[c], n) for n in range(1, a.runs + 1) for c in a.case if a.redo or not done(a.arm, c, n)]
        if not (ARMS / a.arm / "project").is_dir():
            ap.error(f"snapshot {a.arm} first")
        incomplete = False
        limited = threading.Event()

        def run_case(case, n):
            if limited.is_set():
                return None
            result = one(a.arm, case, n, a.model, a.effort)
            if not result["valid"] and re.search(r"you.ve hit your .*limit|rate limit reached", result["final"][:120], re.I):
                limited.set()
                print(result["final"][:160], file=sys.stderr)
            return result

        with concurrent.futures.ThreadPoolExecutor(a.jobs) as pool:
            fs = {pool.submit(run_case, c, n): (c["name"], n) for c, n in jobs}
            for f in concurrent.futures.as_completed(fs):
                name, n = fs[f]
                try:
                    r = f.result()
                    if r is None or limited.is_set():
                        incomplete = True
                        break
                    incomplete |= not r["valid"]
                    print(f"{name} #{n}: {r['score']:.0%} {r['seconds']}s {len(r['calls'])} calls", *[k for k, v in r["checks"].items() if not v], "" if r["valid"] else "INVALID " + r["final"][:100], sep=" | ", flush=True)
                except Exception as e:
                    incomplete = True
                    print(f"{name} #{n}: did not run: {type(e).__name__}: {e}", flush=True)
        report([a.arm])
        if incomplete:
            sys.exit("Incomplete eval. Repeat the command without --redo to resume.")


if __name__ == "__main__":
    main()
