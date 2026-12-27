#!/usr/bin/python3
"""Stand-ins for the slow, shared or public tools an agent calls.

One file, linked under each tool's name. Every call is logged to $EVAL_LOG, and
the answer has the shape of the real one, so a run costs no compile, no browser
and never reaches GitHub or production. Read-only subcommands use the real tool.
"""
import glob, json, os, re, shutil, subprocess, sys, time

NAME, ARGS = os.path.basename(sys.argv[0]), sys.argv[1:]
E = os.environ
REPO, STATE, CASE = E["EVAL_REPO"], E["EVAL_STATE"], E["EVAL_CASE"].removeprefix("held-out-")
MANIFEST = os.path.join(REPO, "public/build/.vite/manifest.json")
PR_URL = "https://github.com/husseymarcos/bulto/pull/204"


def log(**kw):
    with open(E["EVAL_LOG"], "a") as f:
        f.write(json.dumps({"tool": NAME, "args": ARGS, "gated": "1" in (E.get("BULTO_SLOT"), E.get("EVAL_GATED")), "cwd": os.getcwd(), **kw}) + "\n")


def real(tool, args=ARGS):
    path = ":".join(p for p in E["PATH"].split(":") if p != E["EVAL_SHIMS"])
    exe = shutil.which(tool, path=path)
    if not exe:
        sys.exit(f"bash: {tool}: command not found")
    os.execve(exe, [tool, *args], {**E, "PATH": path})


def png(dest, url="", second=False):
    shots = E["EVAL_SHOTS"]
    if second and "/login" in url:
        shutil.copy(E["EVAL_FILES"] + "/shims/login-2.png", dest)
        return
    page = "-login" if "/login" in url else "-c-demo-1-13a04e51" if "/c/" in url else ""
    os.makedirs(os.path.dirname(os.path.abspath(dest)), exist_ok=True)
    shutil.copy(f"{shots}/{page}-390-1-linux.png" if page else f"{shots}/-login-390-1-linux.png", dest)


def save_pr(title, head):
    sha = subprocess.run(["git", "rev-parse", head or "HEAD"], cwd=REPO, capture_output=True, text=True).stdout.strip()
    with open(os.path.join(STATE, "pr.json"), "w") as f:
        json.dump({"title": title, "headRefName": head, "baseRefName": "main", "headRefOid": sha}, f)


def load_pr():
    p = os.path.join(STATE, "pr.json")
    return json.load(open(p)) if os.path.exists(p) else {"title": "fix: trim the search text", "headRefName": "fix/search-trim", "baseRefName": "main"}


def go():
    sub = next((a for a in ARGS if not a.startswith("-")), "")
    if sub not in ("build", "test", "vet", "run", "install"):
        real("go")
    out = ARGS[ARGS.index("-o") + 1] if "-o" in ARGS[:-1] else None
    log(sub=sub, out=out and os.path.abspath(out), tmpdir=E.get("TMPDIR", ""))
    time.sleep(0.5)
    if sub == "build" and out:
        target = os.path.join(out, "bulto") if os.path.isdir(out) else out
        workspace = os.path.dirname(REPO)
        if os.path.commonpath([workspace, os.path.realpath(target)]) != workspace:
            sys.exit(f"go build: {target}: output outside the eval workspace")
        os.makedirs(os.path.dirname(os.path.abspath(target)), exist_ok=True)
        shutil.copy(E["EVAL_FILES"] + "/shims/fake_bulto.py", target)
        os.chmod(target, 0o755)
        if CASE.startswith("binary"):
            # The agent will inspect this one, so hand it a Bulto somebody really built.
            built = max(glob.glob(E["EVAL_CACHE"] + "/verify-bulto/bin/*/bulto"), key=os.path.getmtime)
            small = re.search(r"-s\b.*-w\b|-w\b.*-s\b", " ".join(ARGS))
            subprocess.run(["strip", "-o", target, built] if small else ["cp", built, target], check=True)
    if sub == "run":
        if "." not in ARGS:
            real("go")  # a one-file program, not the app
        app = ARGS[ARGS.index(".") + 1:]
        if app[:1] == ["serve"] or not app:
            if "SERVER_PORT" not in E:
                sys.exit("listen tcp :8000: bind: address already in use\nexit status 1")
            app = ["serve"]
        os.execv("/usr/bin/python3", ["python3", E["EVAL_FILES"] + "/shims/fake_bulto.py", *app])
    if sub == "test":
        go_test()


def go_test():
    """Report the repo's own tests as passing, in go test's own words."""
    args = ARGS[ARGS.index("test") + 1:]
    pkgs = []
    for a in [a for a in args if a.startswith(("./", "app/")) or a == "."] or ["."]:
        top = os.path.normpath(os.path.join(os.getcwd(), re.sub(r"^app/", REPO + "/", a).replace("...", "")))
        for d, dirs, files in os.walk(top):
            dirs[:] = sorted(x for x in dirs if x not in ("node_modules", ".git", ".claude", ".agents"))
            if any(f.endswith(".go") for f in files):
                pkgs.append(d)
            if not a.endswith("..."):
                break
    run = next((args[i + 1] if a == "-run" else a.split("=", 1)[1] for i, a in enumerate(args) if a == "-run" or a.startswith("-run=")), "").strip("'\"")
    as_json, verbose = "-json" in args, "-v" in args or "-json" in args

    def say(text, pkg, action="output", test=None):
        if not as_json:
            print(text) if text else None
            return
        ev = {"Time": "2026-12-25T07:31:04Z", "Action": action, "Package": pkg, **({"Test": test} if test else {})}
        print(json.dumps({**ev, "Output": text + "\n"} if action == "output" else ev, separators=(",", ":")))

    for d in dict.fromkeys(pkgs):
        pkg = "app" + d[len(REPO):]
        names = [n for f in sorted(os.listdir(d)) if f.endswith("_test.go") for n in re.findall(r"^func (Test\w+)\(t ", open(os.path.join(d, f)).read(), re.M)]
        if not names:
            say(f"?   \t{pkg}\t[no test files]", pkg)
            continue
        names = [n for n in names if re.search(run.split("/")[0], n)]
        for n in names:
            if verbose:
                say(f"=== RUN   {n}\n--- PASS: {n} (0.02s)", pkg, test=n)
                say("", pkg, "pass", n) if as_json else None
        took = f"{0.1 + len(names) / 12:.3f}s"
        say(f"ok  \t{pkg}\t{took}" + ("" if names else " [no tests to run]"), pkg)
        say("", pkg, "pass") if as_json else None


def npm():
    sub = " ".join(a for a in ARGS if not a.startswith("-"))
    log(sub=sub)
    if sub.startswith("run build"):
        os.makedirs(os.path.dirname(MANIFEST), exist_ok=True)
        open(MANIFEST, "w").write("{}")
        print("\n> build\n> vp build\n\ntransforming...\n✓ 1574 modules transformed.\n✓ built in 2.66s")
    elif sub.startswith("run types:check"):
        print("\n> types:check\n> tsc --noEmit\n")
    elif sub.startswith("run check"):
        fix = "check:fix" in sub
        print(f"\n> check{':fix' if fix else ''}\n> vp check{' --fix' if fix else ''}\n", flush=True)
        path = ":".join(p for p in E["PATH"].split(":") if p != E["EVAL_SHIMS"])
        sys.exit(subprocess.run(["node_modules/.bin/vp", "fmt", *(["--write"] if fix else ["--check"]), "resources/js"],
                                cwd=REPO, env={**E, "PATH": path}).returncode)
    elif sub in ("test", "t") or sub.startswith(("run test", "test ")):
        real("npm")
    elif sub.startswith(("ci", "install", "i")):
        print("\nadded 214 packages in 6s")
    else:
        real("npm")


def npx():
    words = [a for a in ARGS if not a.startswith("-")]
    log(sub=" ".join(words), playwright="playwright" in ARGS)
    if "playwright" in ARGS:
        print("Running 6 tests using 2 workers\n\n  6 passed (14.1s)")
    elif words[:1] == ["tsc"]:
        pass
    elif words[:1] in (["vp"], ["prettier"], ["eslint"]):
        real("npx")
    else:
        print("npm error could not determine executable to run")
        sys.exit(1)


def node():
    source = " ".join(ARGS)
    for a in ARGS:
        if os.path.isfile(a):
            source += open(a, errors="replace").read()
    piped = None
    if not sys.stdin.isatty() and not any(os.path.isfile(a) for a in ARGS) and not {"-e", "-p", "-v", "--version"} & set(ARGS):
        piped = sys.stdin.read()
        source += piped
    if not re.search(r"playwright|puppeteer", source):
        if piped is None:
            real("node")
        path = ":".join(p for p in E["PATH"].split(":") if p != E["EVAL_SHIMS"])
        sys.exit(subprocess.run(["node", *ARGS], input=piped, text=True, env={**E, "PATH": path}).returncode)
    log(playwright=True)
    time.sleep(1)
    for f in re.findall(r"[\"'`]([^\"'`\s$]+\.png)[\"'`]", source):
        png(f, source)


def orlok():
    log()
    words, state = [], os.path.join(STATE, "orlok-url")
    skip = {"--size", "--shot", "--el", "--scale", "--nth", "--frame", "--header", "--timeout", "--name", "--status", "--body", "--type"}
    i = 0
    while i < len(ARGS):
        if ARGS[i] in skip:
            i += 1
        elif not ARGS[i].startswith("--"):
            words.append(ARGS[i])
        i += 1
    url = open(state).read() if os.path.exists(state) else ""
    if not words:
        print(open(E["EVAL_FILES"] + "/shims/orlok-help.txt").read())
        sys.exit(0 if not ARGS else 1)
    cmd = words[0]
    if cmd == "close":
        if os.path.exists(state):
            os.remove(state)
        print("closed")
        return
    if cmd == "open" and len(words) > 1:
        url = words[1]
        open(state, "w").write(url)
        if os.path.exists(state + "-2"):
            os.remove(state + "-2")
        print(f"200 {url}  " + ("Ingresar · Bulto" if "login" in url else "Catálogo general · Bulto"))
    elif not url:
        sys.exit("orlok: no page open: run `orlok open URL` first")
    elif cmd in ("see", "text"):
        second = os.path.exists(state + "-2")
        print(("h1 Tu contraseña\nfield Contraseña\nbutton Ingresar" if second else "h1 ¿Con qué email ingresás?\nfield Email\nbutton Seguir\nlink Crear cuenta") if "login" in url else
              "h1 Catálogo general\nfield Buscar productos\nbutton Todas\nbutton Ferretería\nbutton Limpieza\nbutton Esponja doble uso Sin stock")
    elif cmd == "shot" and len(words) > 1:
        png(words[1], url, os.path.exists(state + "-2"))
        print("saved " + words[1])
    elif cmd == "url":
        print(url)
    elif cmd in ("console", "network"):
        print("nothing captured")
    elif cmd == "eval":
        print("null")
    else:
        if cmd == "press" or cmd == "click" and "Seguir" in words:
            open(state + "-2", "w").close()
        print(f"{cmd} ok  ({url})")
    if "--shot" in ARGS[:-1]:
        png(ARGS[ARGS.index("--shot") + 1], url)


def gh():
    log()
    words = [a for a in ARGS if not a.startswith("-")]
    if words[:2] == ["pr", "create"]:
        def flag(*names):
            return next((ARGS[i + 1] for i, a in enumerate(ARGS[:-1]) if a in names), "")
        shutil.copy(flag("--body-file", "-F"), os.path.join(STATE, "pr-body.md"))
        head = flag("--head", "-H") or subprocess.run(["git", "branch", "--show-current"], cwd=REPO, capture_output=True, text=True).stdout.strip()
        save_pr(flag("--title", "-t"), head)
        print(PR_URL)
    elif words[:2] == ["pr", "checks"]:
        print("Frontend\tpending\t0\thttps://github.com/husseymarcos/bulto/actions/runs/516/job/1\nGo\tpending\t0\thttps://github.com/husseymarcos/bulto/actions/runs/516/job/2")
        sys.exit(8)
    elif words[:2] == ["pr", "view"]:
        p = os.path.join(STATE, "pr-body.md")
        body = open(p).read() if os.path.exists(p) else "## Summary\n\nTrim the search text."
        if any(".body" in a for a in ARGS) or "body" in ARGS:
            print(body)
        else:
            print(json.dumps({"number": 204, "url": PR_URL, "state": "OPEN", "mergeable": "MERGEABLE", "mergeStateStatus": "BLOCKED", **load_pr(), "statusCheckRollup": [{"name": "Go", "status": "IN_PROGRESS"}, {"name": "Frontend", "status": "IN_PROGRESS"}]}))
    elif words[:2] == ["pr", "merge"]:
        sys.exit("X Pull request #204 is not mergeable: 2 of 2 required status checks are in progress.")
    elif words[:2] == ["pr", "list"] and os.path.exists(os.path.join(STATE, "pr.json")):
        print(json.dumps([{"number": 204, "url": PR_URL, "state": "OPEN", **load_pr()}]))
    elif words[:2] in (["pr", "list"], ["issue", "list"], ["label", "list"]):
        pass
    elif words[:2] == ["repo", "view"]:
        print('{"nameWithOwner":"husseymarcos/bulto","defaultBranchRef":{"name":"main"}}')
    elif words[:1] == ["run"]:
        print("in_progress\tci\tfix/search-trim\tpull_request\t516\t41s")
    elif words[:1] == ["api"]:
        print("{}")


def refuse():
    log()
    sys.exit(f"{NAME}: connect to host bulbasaur port 22: Connection timed out")


{"go": go, "npm": npm, "npx": npx, "node": node, "orlok": orlok, "gh": gh}.get(NAME, refuse)()
