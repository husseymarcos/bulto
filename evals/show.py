#!/usr/bin/env python3
"""show.py ARM CASE [N]: read one saved run, call by call."""
import json, sys
from pathlib import Path
arm, case, n = (sys.argv[1:] + ["1"])[:3]
r = json.loads((Path(__file__).parent / f".local/results/{arm}/{case}/{n}.json").read_text())
print(f"## {case} #{n} on {arm}: {r['score']:.0%} {r['checks']}")
for c in r["calls"]:
    print(f"\n[{c['tool']}{' ERROR' if c['error'] else ''}] {c['input'].get('command') or json.dumps(c['input'], ensure_ascii=False)}"[:1200])
    print("   =>", c["output"][:400].replace("\n", "\n      "))
print("\nFINAL:", r["final"])
