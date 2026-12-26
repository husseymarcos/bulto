# Tooling evals

Ask an agent to “run the evals”, “smoke test the PR case”, or “compare the Go queue evals against main”. The [run-evals skill](../.agents/skills/run-evals/SKILL.md) is available as `$run-evals` in Codex and `/run-evals` in Claude Code. A full run currently uses 51 Claude sessions. Ask for a smoke test to use one.

These replay mistakes that coding agents kept making in this repo and score how the current tooling handles them. The tooling is everything an agent reads or is stopped by: `AGENTS.md`, skills, scripts, hooks, memory and the system prompt.

Each run is a real Claude Code session (`claude -p`, on your subscription login) in a throwaway clone.

```sh
python3 evals/run.py snapshot before --ref main   # project tooling from main, machine tooling from this computer
python3 evals/run.py snapshot after               # project tooling from your working tree
python3 evals/run.py run before                   # every case, 3 runs each
python3 evals/run.py run after -c pr-in-one-go -n 1
python3 evals/run.py report before after
python3 evals/show.py after pr-in-one-go 1        # read what the agent did
```

## Edit the tooling

A snapshot is an *arm*, a plain folder. Edit any file in it and run it again with `--redo`.

```text
evals/.local/arms/<name>/      # never committed: it holds private files
├── project/          AGENTS.md, CLAUDE.md, .agents, .claude, .githooks, scripts
├── machine/          CLAUDE.md, hooks and skills from ~/.agents
├── memory/           Claude's memory for this repo
└── system-prompt.md  extra system prompt, from evals/system-prompt.md
```

When a change wins, copy it to the real file. Files under `machine/` affect every project on the computer.

## Cases

`cases.py` holds each prompt, the repo state, the checks and how often the mistake showed up in real sessions.

- `*-no-memory` cases hide Claude's memory, because Codex and other agents never see it.
- `held-out-*` cases ask for the same things in other words. Don't tune the tooling on them. If only the tuned cases improve, the fix fits the prompts and not the problem.

To add a case, copy one and write checks that read what the agent did, not what it said it did.

## What is real and what is not

`shims/` stands in for `go build` and `go test`, `gh`, `orlok`, `ssh`, `docker`, `kamal` and the T3 Code tools. This keeps a run short and away from GitHub, production and shared browsers. The JavaScript tests, the formatter and the hooks are real.

A stand-in can be wrong, so before fixing a failure check that the real tool fails the same way. Runs where the agent opened the stand-ins are marked invalid and left out of the scores.

The runner pauses when less than 1.1 GB of memory or 400 MB of disk is free, or when the computer is stalling on memory.

## Running locally

Use a trusted Linux checkout with Git history through `158ed8c`, Python 3, Node dependencies installed and Claude Code signed in through your subscription. The machine snapshot expects `~/.agents/AGENTS.md` and `~/.agents/hooks/`. For the binary cases, first run `bash .agents/skills/verify-bulto/scripts/verify.sh build` to populate the binary cache.

Only run trusted prompts, hooks and snapshots. Claude runs with permission prompts disabled. The local Git remote and command stand-ins simulate common operations. They provide no OS or network isolation. The clone shares node_modules and caches with the checkout.

Two sessions run concurrently by default. Use `-j 1` on a busy machine. A usage limit cancels queued sessions. Incomplete runs exit nonzero. Repeat the command without `--redo` to fill missing or invalid runs. Use a new snapshot name when changing tooling to keep the comparison separate.

A pass means every check for that case passed. The score averages partial credit across valid runs. Both measure the targeted tooling behavior. For example, the Go suite case checks the build queue and test invocation, not the quality of the test the agent wrote.
