---
name: run-evals
description: Run the evals in Bulto, resume interrupted Claude Code evals, inspect saved failures, or compare versions of agent instructions, skills, hooks and tools. Use for requests like "run the evals" or "benchmark this skill against main". For ordinary application tests use scripts/check.
---

# Run Bulto tooling evals

Work from the repository root. Use `python3 evals/run.py` directly. It runs Claude Code on the user's subscription and grades tool behavior in throwaway clones. Read [the runner guide](../../../evals/README.md) for setup and [the cases](../../../evals/cases.py) for exact names, prompts and checks.

## Choose the scope

- **Run the evals** means a fresh snapshot of current project and machine tooling, all cases, three repetitions each (currently 51 Claude sessions). State the scope before starting. Use the runner's two workers, or `-j 1` on a busy machine.
- **Quick run** means one repetition per selected case. For a smoke test use just `-c pr-in-one-go -n 1`. For a topic, select the matching cases with `-c`, including relevant held-out and no-memory variants. Honor explicit counts and filters.
- **Resume** uses the existing snapshot and original filters and counts. Check `evals/.local/arms/` and `evals/.local/results/` in this checkout. Resolve names from context or ask if ambiguous. Repeat the run without `--redo` to skip valid results. Never silently replace a missing snapshot.
- **Report or inspect** uses saved results only. Skip Claude and setup. Use `regrade NAME` only when asked to update saved grades.
- **Compare** uses separate snapshots and identical cases, model and repetition counts. A project ref changes only the project tooling. Both snapshots take machine settings from this computer. To isolate a machine skill or prompt edit, copy the control snapshot to a fresh name and edit only that copy. Keep held-out prompts out of tuning.

## Run

Check for a trusted checkout, Claude Code subscription login, Python 3, Node dependencies, Git history through `158ed8c`, `~/.agents/AGENTS.md` and `~/.agents/hooks/`. Claude runs with permission prompts disabled and shares caches. Use only trusted inputs. Keep snapshots, transcripts and machine settings private. Do not switch to API billing or another provider.

For binary cases, if no cached `~/.cache/verify-bulto/bin/*/bulto` exists, run `bash .agents/skills/verify-bulto/scripts/verify.sh build` first. Use a fresh name for each new snapshot and tell the user its name so they can resume. For example, run these commands in order, preserving the name across shell calls.

```bash
arm="current-$(date -u +%Y%m%d-%H%M%S)"
python3 evals/run.py snapshot "$arm" && python3 evals/run.py run "$arm"
```

For a comparison against main, also snapshot a fresh control with `python3 evals/run.py snapshot "$control" --ref origin/main` after verifying the ref. Run the two arms sequentially. Wait for completion. On quota exhaustion, stop further runs, report the reset time if known and give the exact resume command. On other incomplete runs, diagnose the runner error before retrying. A zero exit code can include failed cases.

## Report

Use `python3 evals/run.py report NAME [OTHER_NAME]` and inspect representative misses with `python3 evals/show.py NAME CASE N`. Summarize what failed and which action triggered it. Flag suspected stand-in errors separately. Give full passes over valid runs, held-out results and any missing or invalid runs. The score includes partial credit. For unequal coverage compare matching case and repetition pairs only. Include snapshot names and the command to reproduce or resume. Leave live tooling unchanged unless the user requested edits.
