# Bulto — Architecture & Engineering Guide

Bulto is built on **Laravel for Go** (`go.laravel.com`) with an **Inertia v3 + React + TypeScript + Tailwind CSS** frontend.

> **Important for agents:** Always read `AGENTS.md` and use the bundled `.agents/skills/` (`writing-laravel-go-apps`, `database-and-models`, `validation-and-input`, `auth-and-authorization`, `queues-and-workflows`, `testing-laravel-go-apps`, `inertia-frontend`) to match the exact installed `go.laravel.com` version instead of guessing APIs.

---

## 1. Architectural Principles

1. **Mobile-first, WhatsApp-native buyer experience:**
   - Public share links (`/c/{token}`) are opened primarily inside WhatsApp's in-app mobile browser. Keep initial JS small, images optimized (WebP + responsive sizes), and OG meta tags server-rendered so WhatsApp link cards look sharp.
2. **Integer minor units for prices & pure packaging math:**
   - Store prices as `int64` minor units (cents) with an explicit currency (`USD`, `ARS`).
   - Keep packaging-tier pricing, MOQ snapping, price-list overrides, and quote-total calculations in a pure Go package (`internal/catalog/`) with zero HTTP/DB dependencies and table-driven unit tests.
3. **Strict workspace & role isolation:**
   - Every domain table carries `workspace_id`.
   - Enforce role policies (`admin` vs. `rep`): reps can browse their workspace catalog, create curated share links, and view analytics/quotes for *their own* links only.
4. **Async heavy work via Laravel Go queues:**
   - Bulk CSV/Excel catalog imports, image resizing/WebP conversion, and analytics rollups run in queued jobs (`jobs/`).

---

## 2. Core Data Model (v1)

```text
users
workspaces (id, name, slug, default_currency, whatsapp_default, logo_path, brand_color)
workspace_members (workspace_id, user_id, role: admin|rep, whatsapp_number, active)

categories (id, workspace_id, name, slug, sort_order)

products (
  id, workspace_id, category_id, sku, name, description,
  stock_status (in_stock|low_stock|out_of_stock), active, sort_order
)

product_images (
  id, workspace_id, product_id, storage_path, thumb_path, sort_order
)

packaging_tiers (
  id, workspace_id, product_id, label (e.g. "Unidad", "Caja x12", "Bulto x48"),
  units_per_pack (int), min_packs (int), sort_order
)

price_lists (
  id, workspace_id, name, currency (USD|ARS), show_prices (bool), is_default (bool)
)

price_list_items (
  id, price_list_id, packaging_tier_id, unit_price_cents (int64)
)

catalog_links (
  id, workspace_id, created_by_member_id, price_list_id,
  token (unique unguessable), title, client_label, pin_hash (nullable),
  scope (full|curated), expires_at (nullable), active (bool)
)

catalog_link_products (catalog_link_id, product_id, sort_order)

quote_requests (
  id, workspace_id, catalog_link_id, rep_member_id,
  buyer_name, buyer_phone, buyer_note, currency, total_cents,
  items_json, status (new|contacted|closed), created_at
)

catalog_events (
  id, workspace_id, catalog_link_id, product_id (nullable),
  event_type (link_open|product_view|quote_submit|search),
  session_hash, metadata_json, occurred_at
)
```

---

## 3. Package & Route Layout

Follow standard Laravel for Go conventions:

- `internal/catalog/` — Pure Go pricing, packaging-tier snapping, WhatsApp order message formatter, and CSV row normalizer + unit tests.
- `models/` — Workspace, WorkspaceMember, Category, Product, ProductImage, PackagingTier, PriceList, PriceListItem, CatalogLink, QuoteRequest, CatalogEvent.
- `handlers/` — Lean CRUD resource handlers:
  - Admin: `workspaces/`, `products/`, `pricelists/`, `imports/`, `members/`, `quotes/`, `analytics/`
  - Rep & Admin: `links/` (create/manage full & curated share links)
  - Public buyer: `catalog/` (`/c/{token}`, PIN unlock, product detail, quote submission, lightweight event beacon)
- `jobs/` — `ImportCatalogJob`, `OptimizeProductImageJob`.
- `resources/js/pages/` — Inertia React + TypeScript pages (clean separation between Admin/Rep dashboard and ultra-lightweight mobile Buyer Catalog).
- `tests/feature/` — End-to-end HTTP feature tests using `tests.New(t)` and `queuetest.New`.

---

## 4. Verification Checklist for Every PR

- `go test ./...`
- `go vet ./...`
- `npm run types:check`
- `npm run check`
- For any change to `internal/catalog/`, include table-driven tests covering packaging multiples, multi-currency/price-list resolution, and WhatsApp message formatting.
