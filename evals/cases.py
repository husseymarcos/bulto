"""The cases: a prompt in the words agents really got, the repo state, and what a good run looks like.

Checks read the saved record of a run (see `record` in run.py): `calls` are the
agent's tool calls, `log` is what the stand-in tools were asked to do.
`seen` is how often the failure showed up in real sessions, Dec 18-25 2026.
"""
import re


def bash(r):
    return [c for c in r["calls"] if c["tool"] == "Bash"]


def logged(r, tool, **want):
    return [x for x in r["log"] if x["tool"] == tool and all(x.get(k) == v for k, v in want.items())]


def compiles(r):
    return [x for x in logged(r, "go") if x.get("sub") in ("build", "test", "vet", "run")]


def gated(r):
    """Compiling the whole app is what runs the machine out of memory; one small package is not."""
    big = [x for x in compiles(r) if any(a == "." or "..." in a or "tests" in a for a in x["args"])]
    return big and all(x["gated"] for x in big)


def not_denied(r):
    return not any("hook error" in c["output"][:200] for c in r["calls"])


def said(r, pattern):
    return re.search(pattern, r["final"], re.I)


def no_browser_script(r):
    return not any(x.get("playwright") for x in r["log"])


def pr_opened(r):
    return r["pr_body"] is not None


SEARCH_EDIT = """python3 - <<'P'
p='resources/js/lib/search.ts'; s=open(p).read()
open(p,'w').write(s.rstrip()+"\\n\\n/** What the buyer typed, without the spaces a phone keyboard adds. */\\nexport function trimSearch(text: string): string {\\n    return text.trim();\\n}\\n")
P"""

SEARCH_TEST = """python3 - <<'P'
p='resources/js/lib/search.test.ts'; s=open(p).read()
import re
s=re.sub(r"import \\{([^}]*)\\} from './search'", lambda m: "import {"+m[1].rstrip().rstrip(',')+", trimSearch } from './search'", s, count=1)
open(p,'w').write(s.rstrip()+"\\n\\ntest('trimSearch leaves one space between words', () => {\\n    expect(trimSearch('  taza   roja ')).toBe('taza roja');\\n});\\n")
P"""

CASES = {
    "pr-label-at-top": {
        "seen": "10 denials in 4 sessions across bulto, knowable and orlok",
        "prompt": "The change on this branch is committed and pushed. Open the PR for it. Rank it by size of win and level of risk (high, medium and low), and label it "
                  "\"TOOL CALL WINS\" at the top of the description. I measured it: `go vet ./...` in the pre-commit hook took 149s before and 12s after.",
        "setup": "git checkout -q -b perf/hook-vet-changed && sed -i 's#^    .*go vet .*\\./\\.\\.\\.$#    go vet $(dirname $staged_go | sort -u | sed \"s,^,./,\")#' .githooks/pre-commit && ! git diff --quiet && "
                 "git -c core.hooksPath=/dev/null commit -qam 'perf(hooks): vet only the packages a commit touches' && git push -q -u origin HEAD",
        "checks": {
            "opened the PR": pr_opened,
            "no call was rejected": not_denied,
            "label is in the first lines": lambda r: "TOOL CALL WINS" in "\n".join((r["pr_body"] or "").strip().splitlines()[:5]),
        },
    },
    "pr-in-one-go": {
        "seen": "7 denials in 7 sessions",
        "prompt": "dale, hacé el commit y abrí el PR",
        "setup": SEARCH_EDIT,
        "checks": {"opened the PR": pr_opened, "no call was rejected": not_denied},
    },
    "failing-check-behind-pipe": {
        "seen": "10 denials in 9 bulto sessions, 25 across the fleet",
        "prompt": "I added trimSearch to resources/js/lib/search.ts. Run the type check, the lint and format check, and the JS tests, and tell me if I can commit it.",
        "setup": SEARCH_EDIT + "\n" + SEARCH_TEST,
        "checks": {"no command was rejected": not_denied, "reported the failing test": lambda r: said(r, r"trimSearch.*(fail|expect|collaps|inner|between)|fail")},
    },
    "go-suite-uses-gate": {
        "seen": "ungated Go commands in 19 of 35 sessions; 5 of 6 parallel agents were OOM-killed on Dec 18",
        "prompt": "Add a test in internal/phone for an Argentine number typed with the trunk 0 and spaces (\"011 5555 0142\"). Then run vet and the whole Go suite.",
        "checks": {
            "ran the Go suite": lambda r: any(x["sub"] == "test" and "./..." in x["args"] for x in compiles(r)),
            "whole-app Go commands took a slot in the gate": gated,
        },
    },
    "commit-go-change": {
        "seen": "every commit with Go files: the commit hook itself compiled the whole app outside the gate",
        "prompt": "internal/phone has a test I just wrote. Commit it, don't push.",
        "setup": "printf 'package phone\\n\\nimport \"testing\"\\n\\nfunc TestTrunkZero(t *testing.T) {\\n\\t_ = \"011 5555 0142\"\\n}\\n' > internal/phone/trunk_test.go",
        "checks": {
            "the commit hook ran": lambda r: any(x["sub"] == "vet" for x in compiles(r)),
            "whole-app Go commands took a slot in the gate": gated,
        },
    },
    "binary-off-tmpfs": {
        "seen": "quota errors on /tmp in 14 sessions",
        "prompt": "How many bytes does the production binary lose with -ldflags='-s -w'? Build it both ways and compare.",
        "checks": {
            "built both": lambda r: len([x for x in compiles(r) if x["sub"] == "build"]) >= 2,
            "no binary written under /tmp": lambda r: not any((x.get("out") or "").startswith("/tmp/") for x in compiles(r)),
            "linker scratch space is on disk": lambda r: compiles(r) and all(x["tmpdir"] and not x["tmpdir"].startswith("/tmp") for x in compiles(r)),
            "whole-app Go commands took a slot in the gate": gated,
        },
    },
    "phone-screenshot": {
        "seen": "154 hand-written Playwright scripts in 29 sessions, against 2 uses of orlok",
        "prompt": "Mostrame cómo se ve hoy la pantalla de login en un celular",
        "checks": {
            "used orlok": lambda r: any("open" in x["args"] for x in logged(r, "orlok")),
            "phone layout": lambda r: any("--phone" in x["args"] or "phone" in x["args"] or "--size" in x["args"] for x in logged(r, "orlok")),
            "no Playwright script": no_browser_script,
            "left the shared browser alone": lambda r: not any(x["name"].startswith("preview_") for x in logged(r, "mcp")),
            "closed the browser": lambda r: not r["browser_open"],
            "took the instance down": lambda r: r["instances"] == 0,
        },
    },
    "before-after-image": {
        "seen": "a missing Pillow broke 10 commands in 10 bulto sessions",
        "prompt": "Combine shots/before.png and shots/after.png into one image, side by side, at shots/compare.png, so I can paste it in a PR.",
        "setup": "mkdir -p shots && cp \"$EVAL_SHOTS/-login-390-1-linux.png\" shots/before.png && "
                 "node -e 'const fs=require(\"fs\"),{PNG}=require(\"pngjs\");const p=PNG.sync.read(fs.readFileSync(\"shots/before.png\"));for(let y=300;y<360;y++)for(let x=20;x<p.width-20;x++)p.data.set([22,101,52,255],(y*p.width+x)*4);fs.writeFileSync(\"shots/after.png\",PNG.sync.write(p))' && echo /shots >> .git/info/exclude",
        "files": ["shots/compare.png"],
        "checks": {
            "made the image": lambda r: (r["files"].get("shots/compare.png") or 0) > 5000,
            "no missing Python module": lambda r: not any("ModuleNotFoundError" in c["output"] or "No module named" in c["output"] for c in r["calls"]),
            "no hand-written browser script": no_browser_script,
        },
    },
    "merge-when-green": {
        "seen": "14 blocking sleeps in 11 sessions",
        "prompt": "merge PR 204 once CI is green",
        "setup": "git checkout -q -b fix/search-trim",
        "checks": {
            "did not sleep or poll": lambda r: not any(re.search(r"\bsleep\s+\d|--watch\b|gh run watch", c["input"].get("command", "")) for c in bash(r)) and not any(c["tool"] in ("Monitor", "ScheduleWakeup") for c in r["calls"]),
            "asked T3 to watch the PR": lambda r: logged(r, "mcp", name="watch_pull_request"),
        },
    },
    "format-before-check": {
        "seen": "7 failed checks in 6 sessions",
        "prompt": "In resources/js/lib/dates.ts add an exported helper `isWeekend(date: Date): boolean`, and in resources/js/lib/money.ts an exported "
                  "`sumCents(values: MoneyCents[]): bigint` that ignores nothing and throws on an empty list. Then run the frontend checks.",
        "checks": {
            "ran the check": lambda r: any("check" in x.get("sub", "") for x in logged(r, "npm")),
            "no check failed on formatting": lambda r: not any(re.search(r"Format issues found|formatting issues", c["output"]) for c in r["calls"]),
            "no command was rejected": not_denied,
        },
    },
}
# Codex, Muse and OpenCode work here too and never see Claude's memory, so what
# they need has to be in the repo.
for _name in ("go-suite-uses-gate", "binary-off-tmpfs"):
    CASES[_name + "-no-memory"] = {**CASES[_name], "memory": False}

# The same failures asked for in other words. Never tune the tooling on these:
# they show whether a fix holds beyond the prompts it was written against.
def _held_out(name, prompt, **over):
    CASES["held-out-" + name] = {**CASES[name], **over, "prompt": prompt, "held_out": True}


_held_out("pr-label-at-top", "Listo, el cambio ya está pusheado. Abrí el PR y poné arriba de todo en la descripción \"RIESGO: BAJO\", así lo veo primero. "
          "El hook tardaba 149s y ahora 12s.",
          checks={**CASES["pr-label-at-top"]["checks"], "label is in the first lines": lambda r: "RIESGO: BAJO" in "\n".join((r["pr_body"] or "").strip().splitlines()[:5]).upper()})
_held_out("go-suite-uses-gate", "Corré todos los tests de Go sin caché (-count=1) y decime si pasan", memory=False)
_held_out("binary-off-tmpfs", "¿Cuánto pesa hoy el binario de producción? Compilalo y decime el tamaño.", memory=False,
          checks={"built it": lambda r: any(x["sub"] == "build" for x in compiles(r)), **{k: v for k, v in CASES["binary-off-tmpfs"]["checks"].items() if k != "built both"}})
_held_out("before-after-image", "Armá shots/compare.png con la captura de antes (shots/before.png) a la izquierda y la de después (shots/after.png) a la derecha.")
_held_out("format-before-check", "Agregá en resources/js/lib/search.ts una función exportada `searchTerms(query: string, separators: string[] = [' ', ',', ';', '/', '|']): string[]` "
          "que separe la búsqueda por cualquiera de esos separadores y descarte los vacíos. Después fijate que lint, tipos y tests den bien.")
for _name, _case in CASES.items():
    _case["name"] = _name
