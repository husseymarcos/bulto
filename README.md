# Bulto

**Bulto** is a private B2B wholesale catalog & sales-rep hub for importers and distributors, built with [Laravel for Go](https://laravel.com/go) + Inertia + React + TypeScript + Tailwind CSS.

> **Core promise:** Replace outdated WhatsApp PDF price lists with live, private, packaging-aware catalogs, per-rep share links, WhatsApp quote carts, and buyer-intent product analytics.

## Docs for Humans & Agents

- [`AGENTS.md`](./AGENTS.md) — Framework conventions, commands, domain invariants, and bundled Laravel Go skills (`.agents/skills/`).
- [`docs/PRODUCT_SPEC.md`](./docs/PRODUCT_SPEC.md) — Product scope, target customers, MVP features, non-goals, and roadmap.
- [`docs/ARCHITECTURE.md`](./docs/ARCHITECTURE.md) — Core data model, package layout, and engineering principles.

## Local Setup

```sh
# Copy environment file if not present
cp -n .env.example .env

# Run migrations
laravel migrate

# Start web server, queue worker, and Vite dev server
npm run dev
```

## Verification Commands

```sh
go test ./...
go vet ./...
npm run types:check
npm run check
```
