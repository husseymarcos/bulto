# Bulto — Product Specification

**Bulto** is a private B2B wholesale catalog & sales-rep hub for importers and distributors.

**Core promise:** Replace 40MB outdated WhatsApp PDF price lists with a fast, private, packaging-aware web catalog—complete with sales-rep links, WhatsApp quote intake, and buyer-intent analytics.

---

## 1. Problem & Target Customer

Standard e-commerce platforms (Shopify, TiendaNube, WooCommerce) are built for public B2C checkout, not wholesale trade.

### Initial ICPs
Importers, manufacturers, and wholesale distributors in LATAM (and globally): lighting, hardware (*ferreterías*), electronics, apparel, auto parts, gastronomy supplies, cosmetics, bazaar/imports.

### Why They Still Use PDFs & Excel on WhatsApp
1. **Confidential pricing:** Wholesale prices cannot be public on Google or visible to retail end-consumers/competitors.
2. **Packaging math (*precio por embalaje*):** Products are sold in tiers—unit, inner box (*caja x12*), or master carton (*bulto cerrado x48*)—with minimum order quantities and per-tier pricing.
3. **Frequent price & stock changes:** FX/USD shifts, container arrivals, and stockouts make PDFs stale within days.
4. **Human sales reps close on WhatsApp:** Buyers don't pay with a credit card online; they send an order list to their rep (*vendedor*) and settle via transfer/check/*cuenta corriente*.

---

## 2. Core Capabilities (MVP)

### A. Live Private Catalog & Price Lists
- Import & update SKUs from Excel/CSV (SKU, name, description, category, images, stock status, currency `USD`/`ARS`, and packaging tiers: unit / inner box / master carton + MOQ).
- Updating a price list immediately updates every previously shared catalog link.
- **Private access control:** Catalogs are private by default—unlocked via unguessable link token, optional PIN, or price-list link (`Distribuidor`, `Mayorista`, or `Sin precios` for showing to end customers).

### B. Packaging-Aware Quote Cart → WhatsApp
- Mobile-first browsing experience (designed for buyers opening links inside WhatsApp).
- Quantity controls snap to packaging multiples (e.g., `+1 caja (12 u.)`, `+1 bulto (48 u.)`) and clearly display unit price vs. box/bulto subtotal.
- **"Enviar pedido por WhatsApp"** sends a clean, structured order message directly to the assigned rep's WhatsApp number AND saves a `QuoteRequest` record in the admin panel.

### C. Sales Rep Hub (*Acceso Independiente para Vendedores*)
- Reps get their own lightweight login (cannot see admin cost/margin settings or other reps' private links/leads).
- **Curated mini-catalogs (*selecciones*):** A rep can pick 5–20 products for a specific buyer in seconds and generate a trackable share link (`/c/{token}`) with clean OpenGraph link-card previews for WhatsApp.
- All orders and analytics from that link are attributed to that rep.

### D. Buyer-Intent & Product Analytics (*Métricas de Productos*)
- Track catalog opens, product views, search terms, and quote-cart submissions per share link and per SKU.
- **Admin view:** Top viewed SKUs, high-view/zero-quote products (pricing or stock signal), rep link activity.
- **Rep view:** Which clients/links opened their shared catalog recently and which products they viewed.

### E. Zero-Surprise Media Pipeline
- Wholesalers have hundreds/thousands of product photos. Store originals in S3/Cloudflare R2-compatible object storage, generate optimized WebP thumbnails/variants asynchronously via queued jobs, and serve with aggressive CDN caching to keep egress near zero.

---

## 3. Explicit Non-Goals (v1)

- **No ERP replacement, invoicing (AFIP), or accounting.** Bulto sits on top of whatever ERP/Excel the wholesaler already uses.
- **No online payment gateway checkout** in v1. Orders end cleanly as a structured WhatsApp message + logged quote request.
- **No public SEO storefront.** Privacy and fast rep sharing are the wedge.

---

## 4. Phased Roadmap

1. **Phase 1 — Core Catalog, Packaging Tiers & CSV Import:**
   Auth & workspaces, products + packaging tiers, multiple price lists, CSV/Excel bulk importer (queued job), and media upload/WebP optimization pipeline.
2. **Phase 2 — Private Share Links, Rep Hub & WhatsApp Quote Cart:**
   Sales rep accounts, curated mini-catalog links (`/c/{token}`) with WhatsApp OG previews, optional PIN gate, packaging-aware quote cart, WhatsApp handoff, and logged `QuoteRequest` inbox.
3. **Phase 3 — Buyer-Intent Analytics & Self-Serve SaaS:**
   Lightweight event tracking (opens, product views, quote conversions), admin/rep metrics dashboards, custom branding/domains, and subscription billing.
