<p align="center">
  <img src="public/icon-512.png" alt="Bulto App Icon — Night Flight dragon" width="160" />
</p>

<h1 align="center">Bulto</h1>

<p align="center">
  <strong>Private B2B wholesale catalog &amp; sales-rep hub for importers and distributors.</strong><br/>
  Laravel for Go · Inertia.js + React + TypeScript + Tailwind · SQLite
</p>

---

## Why Bulto?

Wholesalers still sell through **40MB PDF and Excel price lists on WhatsApp**. Generic e-commerce platforms (Shopify, TiendaNube, WooCommerce) are built for public B2C checkout, not wholesale trade: prices must stay confidential, products sell by packaging tier, prices change with every FX shift or container arrival, and deals close with a human rep on WhatsApp.

**Bulto** replaces the stale PDF with a live, private, packaging-aware catalog:
- **Live private catalogs**: import SKUs from Excel/CSV; updating a price list instantly updates every shared link. Every link uses an unguessable token, an optional PIN adds a gate, and the assigned price list (`Distribuidor`, `Mayorista`, `Sin precios`) controls what pricing buyers see.
- **Packaging-tier pricing**: quantities snap to *unidad / caja / bulto* multiples with MOQ, and unit vs. box/bulto subtotals stay clear.
- **WhatsApp quote carts**: "Enviar pedido por WhatsApp" saves a `QuoteRequest` and opens a prefilled order message to the assigned rep (or the workspace number) for the buyer to send.
- **Independent rep links**: reps get their own login, curate mini-catalogs (*selecciones*) per buyer, and share `/c/{token}` links with clean WhatsApp previews. Every order and view is attributed to the rep.
- **Buyer-intent analytics**: catalog opens, searches, product views, and quote submissions per link; per-SKU views and quotes surface high-view/zero-quote products.

## Stack

| Layer | Technology | Role |
|---|---|---|
| **Backend + DB** | [Laravel for Go](https://laravel.com/go) (SQLite) | Single Go binary: ORM, migrations, auth, queues, workspace scoping, admin vs. rep roles |
| **Frontend** | **Inertia.js** (React/TS) + Tailwind CSS | Admin panel, rep hub, and mobile-first public buyer catalog (`/c/{token}`) with server-rendered OG tags |
| **Domain core** | Pure Go (`internal/catalog/`) | Packaging-tier math, MOQ snapping, price-list resolution, and WhatsApp quote formatting, all in integer minor units |
| **Deploy (planned)** | Kamal on a VPS | Web + worker roles, SQLite file on a persistent volume |

## Docs

- [`AGENTS.md`](AGENTS.md) — Framework conventions, commands, domain invariants, and bundled Laravel Go skills (`.agents/skills/`).
- [`docs/PRODUCT_SPEC.md`](docs/PRODUCT_SPEC.md) — Product scope, target customers, MVP features, non-goals, and phased roadmap.
- [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) — Core data model, package layout, pricing invariants, and PR verification checklist.
- [`docs/BRANDING.md`](docs/BRANDING.md) — Palette, voice, and dragon mascot direction.
- **GitHub Issues** — Ordered implementation slices for the roadmap.

## Local Setup

```sh
# Copy environment file if not present
cp -n .env.example .env

# Generate an app key, then migrate and load demo data
laravel key:generate
laravel migrate:fresh --seed

# Start web server, queue worker, and Vite dev server
npm run dev
```

The demo seed creates **Distribuidora Andina** with a priced catalog, five catalog links and
60 days of buyer activity. Sign in at `/login` with `admin@bulto.test` (admin) or
`vendedor@bulto.test` (rep); the password is `password`. New accounts at `/register` get a
workspace of their own.

## Verification

CI (`.github/workflows/ci.yml`) runs these on every pull request:

```sh
gofmt -l .
DATABASE_URL=sqlite:storage/database.sqlite go test ./...
go vet ./...
npm run types:check
npm run check
npm run build
```
