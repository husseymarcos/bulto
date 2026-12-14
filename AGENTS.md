# Bulto

Private B2B wholesale catalog & sales-rep hub built with **Laravel for Go** (`go.laravel.com`) and **Inertia v3 + React + TypeScript + Tailwind**.

## Navigation

- `docs/PRODUCT_SPEC.md` — product vision, MVP scope, and non-goals.
- `docs/ARCHITECTURE.md` — data model, domain invariants, and package boundaries.
- `CODING_STANDARDS.md` — review-stage coding standards and judgement calls.
- `docs/agents/issue-tracker.md` — GitHub issue workflow (`husseymarcos/bulto` via `gh`).
- `docs/agents/triage-labels.md` — canonical triage labels.

## Domain Packages

Beyond the standard Laravel for Go layout (`bootstrap/`, `routes/`, `handlers/`, `models/`, `jobs/`, `resources/js/pages/`, `tests/feature/`):

- `internal/catalog/` — pure Go money (`int64` minor units), packaging-tier math, MOQ snapping, phone normalization, and WhatsApp quote formatting (zero HTTP/DB imports).
- `catalogwrite/`, `intent/`, `offers/`, `productimages/`, `quoting/` — domain modules backing `handlers/`.

## Verification

- Backend: `go test ./...` (defaults to isolated SQLite per test when `DATABASE_URL` is unset), `go vet ./...`, `gofmt -w .`
- Frontend: `npm run types:check`, `npm run check` (`npm run check:fix`), `npm run build`
- App CLI: `laravel <command>` (or `go run . <command>`)
- Git hooks: `.githooks/pre-commit` (activated by `npm ci` / `git config core.hooksPath .githooks`)

## Framework Skills

Before writing Laravel for Go or Inertia code, load the matching bundled skill under `.agents/skills/` to read the exact installed `go.laravel.com` docs rather than guessing APIs from PHP Laravel:

- `writing-laravel-go-apps`, `database-and-models`, `validation-and-input`, `auth-and-authorization`, `queues-and-workflows`, `testing-laravel-go-apps`, `inertia-frontend`, `upgrading-laravel-go`
