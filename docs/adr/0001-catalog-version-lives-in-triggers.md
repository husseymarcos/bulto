# The catalog version lives in database triggers

Buyer pages are cached under `workspaces.catalog_version`, so a write that forgets to advance it leaves buyers looking at old prices for up to five minutes. Twenty-eight call sites across five packages had to remember, so we moved the rule into SQLite triggers on every table a buyer's catalog is built from. No Go code advances the version.

## Considered Options

- **A call after each write**: what we had. Nothing failed when a new write left it out.
- **A hook on model saves**: misses the bulk SQL that imports use, and deletes that cascade.

## Consequences

- The version counts row changes, so one import moves it by thousands. Only compare it for equality.
- Each changed row costs one extra update to its workspace.
- SQLite drops triggers when a migration rebuilds a table. `tests/feature/catalog_version_test.go` fails if a workspace table has no triggers and isn't listed there as one buyers never see.
