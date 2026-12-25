#!/usr/bin/env bash
# frontend-affected.sh <base> <head>: prints true when anything between the two
# commits can change what the Frontend checks say, false otherwise.
set -euo pipefail

# Paths the frontend checks (types:check, vp check, vitest, vite build) read.
# catalogsearch/testdata/examples.json is imported by resources/js/lib/search.test.ts.
# database/seeders/demoimages/ is globbed by resources/js/demo/catalog.ts.
match='^(resources/|public/|database/seeders/demoimages/|catalogsearch/testdata/examples\.json$|design-lock\.spec\.ts|(package|package-lock|tsconfig)\.json$|vite\.config\.ts$|\.github/workflows/ci\.yml$|\.github/scripts/frontend-affected\.sh$)'

files=$(git -c core.quotePath=false diff --name-only --no-renames "$1" "$2")
if grep -qE "$match" <<< "$files"; then echo true; else echo false; fi
