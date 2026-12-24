#!/usr/bin/env bash
# go-affected.sh <base> <head>: prints false when nothing between the two
# commits can change what the Go checks say, true otherwise.
set -euo pipefail

# Paths no Go code compiles, embeds or reads. Anything not listed counts as Go.
# tests/arch_test.go does read resources/js and resources/css, so CI always runs it.
skip='^(resources/(js|css)/|design/|diseño/|docs/|\.agents/|\.claude/|tests/tear/|design-lock\.spec\.ts|(package|package-lock|tsconfig|elyx)\.json$|vite\.config\.ts$|[^/]+\.md$)'

files=$(git -c core.quotePath=false diff --name-only --no-renames "$1" "$2")
if grep -qvE "$skip" <<< "$files"; then echo true; else echo false; fi
