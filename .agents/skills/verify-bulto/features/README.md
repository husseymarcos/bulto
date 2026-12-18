# Bulto verification map

This directory is the maintained source for verifying the user-facing behavior of Bulto. Read this index before you drive the app, then use the matching feature file as the recipe.

## Baseline preconditions

- Build with `$V build`, where `V=.agents/skills/verify-bulto/scripts/verify.sh`.
- Start a fresh instance with `$V up` and export the printed `RUN_ID`, `BASE` and `EVIDENCE`.
- Run `$V doctor`. Every line must be `ok`; a `WARN` about a stale binary or assets means rebuild first.
- The demo seed must be present (see SKILL.md, Launch): workspace `Distribuidora Andina` at `/admin/1`, `admin@bulto.test` / `password`, and link `demo-1-13a04e51` titled `Catálogo general` on price list `Mayorista`.
- Never drive an instance that this verification run did not start.

## Driving conventions

- Start every recipe from a fresh `up`, unless the recipe's preconditions say otherwise. Mutations persist only in the run's DB.
- Drive the browser through the `preview_*` tools, opening one tab per run with `reuseExistingTab: false`.
- Prefer `role=<role>[name="<accessible name>"]` selectors. The names are Spanish and must be quoted exactly.
- Type into inputs with `preview_act` `type`. Submit auth forms by pressing `Enter` in the last field (see `sign-in.md` for why).
- Wait with `preview_wait_for` on `urlIncludes` or `text`.
- Use `$V http`, `$V login` and `$V db` for setup, second-view reads and side-effect checks, not as the proof of a UI path.

## Proof and skip reporting

- Capture the user action and the resulting state, not only the final screen.
- UI proof is a `preview_snapshot` screenshot saved into `$EVIDENCE` plus the DOM text or Inertia props of the asserted region.
- Mutation proof also includes a read-only second view: a `$V db` row, or another page (the admin `Pedidos` list for quotes, the buyer catalog for products and links).
- Name artifacts `<feature-id>-<step>.<ext>` so the feature and the entry point are visible.
- When a path is unreachable, report the attempted command and the unmet precondition.
- Never report a skipped entry point as verified through a different path.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behavior. It then uses exactly four H2 sections in this order.

1. `Sub-features` lists short IDs, one line per behavior.
2. `How to get to it (user POV)` lists every user entry point.
3. `Driving it with preview + verify.sh` starts with `Preconditions:` and uses labeled bullets. Each bullet pairs a user action with an exact tool call or command and its observable result.
4. `Gotchas` lists traps that can waste or invalidate a run.

## Features

- [Buyer catalog and quote](./buyer-quote.md) covers browsing, search, category filter, tier cart, the quote submit, and the WhatsApp hand-off. **Proven end to end on 2026-12-18.**
- [Sign in and session](./sign-in.md) covers admin and rep login, a bad password, and logout.
- [Catalog links](./catalog-links.md) covers creating a link with a PIN, the buyer PIN unlock, and revoking a link.
- [Products](./products.md) covers creating a product with packaging tiers and seeing it in the buyer catalog.
- [Quotes inbox](./quotes-inbox.md) covers the admin `Pedidos` list, its status filters, and changing a quote's status.

Not yet mapped: register and onboarding (`/register`, `/bienvenida/*`), categories, price lists and per-tier prices, members, CSV/XLSX import, analytics, the feedback dialog, and the theme switch.
