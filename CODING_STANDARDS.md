# Bulto Coding Standards

Reference for code review. Deterministic formatting, vetting, typechecking, and linting are enforced by `.githooks/pre-commit` and `.github/workflows/ci.yml`; this file covers judgement calls and domain invariants.

## Money & Pure Domain Math

- Store and calculate all money in integer minor units (`int64` cents) with an explicit currency (`USD`, `ARS`). Keep floating-point arithmetic out of prices, totals, and discounts.
- Keep packaging-tier pricing, MOQ snapping, price-list resolution, phone normalization, and WhatsApp quote formatting inside `internal/catalog/` with zero HTTP or database imports and table-driven unit tests.

## Workspace & Role Isolation

- Scope every query, mutation, and cross-table reference strictly by `workspace_id`.
- Enforce `admin` vs. `rep` role boundaries in every handler: reps can browse their workspace catalog, manage their own share links, and read quotes/analytics for their own links only.

## Public Buyer Catalog (`/c/{token}`)

- Keep public buyer catalog pages mobile-first with lean initial JS and server-rendered Open Graph tags so WhatsApp link previews render cleanly.

## Go & Handler Structure

- Match sibling files before introducing new patterns or folders. Keep a model's authorization policy alongside the model, and group small related events or listeners rather than splitting every type into its own file.
- Keep handlers lean and resource-oriented using standard CRUD verbs (`Index`, `Show`, `Create`, `Store`, `Edit`, `Update`, `Destroy`). Introduce a focused sub-resource handler package when an operation does not fit those verbs.
- Favor direct, cohesive Go with shallow structure over speculative repository layers or abstract wrappers. Write comments only for a non-obvious *why*.
- Verify `go.laravel.com` APIs against the installed framework docs via `.agents/skills/` rather than assuming PHP Laravel semantics.

## Tests

- Test application behavior through HTTP feature tests (`tests.New(t)`) with subsystem fakes (`queuetest.New`, `mailtest.New`), and test domain packages, jobs, listeners, and scheduled tasks directly.
- Skip tautological tests that only exercise framework internals.

## Visual & Generated Assets

- Inspect every generated, cropped, or resized image asset (`resources/images/`, `public/`) directly before committing to verify framing, centering, margins, and transparency.
