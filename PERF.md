# Bulto Lighthouse Performance 100 Log

- **Site (local production build):** `http://127.0.0.1:8147` (`APP_ENV=production`, `APP_DEBUG=false`, seeded demo DB)
- **Deployed site:** `https://bulto.click` (Kamal + `kamal-proxy` on VPS `bulbasaur`, see `config/deploy.yml`)
- **Key pages:** `/`, `/c/demo-1-13a04e51`, `/login`
- **Interactions verified:** Landing nav links, interactive `AppWindow` order filter, interactive `BuyerPhone` tier/quantity selector, FAQ `<details>` accordions, CTA links (`/register`, `/login`); buyer catalog category filter, search, product sheet, cart & quote flow; login form.
- **Design lock:** `design-lock.spec.ts` (390×844 & 1440×900 across `/`, `/c/demo-1-13a04e51`, `/login`).
  - **Masked elements:** `canvas` (`DitherDragon` on `/login @ 1440`, which runs a continuous `requestAnimationFrame` dither animation).

## Baseline

### Full Lighthouse Report (all categories) on `/`

| Form factor | Performance | Accessibility | Best Practices | SEO |
| --- | ---: | ---: | ---: | ---: |
| Mobile | 82 | 94 | 100 | 100 |
| Desktop | 99 | 94 | 100 | 100 |

### `./lh.sh http://127.0.0.1:8147` (median of 3)

- **Mobile median:** `82` (runs: 84, 82, 75) — FCP `1.7 s`, LCP `4.3 s`, TBT `90–390 ms`, CLS `0.01`, SI `1.7–2.0 s`
- **Desktop median:** `99` (runs: 99, 99, 74) — FCP `0.4 s`, LCP `0.9 s`, TBT `0 ms` (1 outlier `550 ms`), CLS `0.007`, SI `0.6 s`

Top mobile opportunities from `.lh/mobile-3.json`:
1. `cache-insight` (`FCP: 300ms, LCP: 2250ms`) — Use efficient cache lifetimes (491 KiB of `/build/assets/*` served with `cacheLifetimeMs: 0`)
2. `render-blocking-insight` (`FCP: 1000ms, LCP: 1000ms`) — Render-blocking requests (`fonts.bunny.net` stylesheet 772 ms, `Logo.css` 307 ms, `app.css` 1057 ms)
3. `unused-javascript` (`LCP: 1200ms`) — Reduce unused JavaScript (`app.js` 362 KiB uncompressed, 226 KiB unused)
4. `unused-css-rules` (`FCP: 300ms, LCP: 300ms`) — Reduce unused CSS (`app.css` 83 KiB uncompressed, 28 KiB unused)
5. `mainthread-work-breakdown` (`TBT: 400ms`) — Minimize main-thread work
6. `font-display-insight` (`FCP: 50ms`) — Font display (`fonts.bunny.net` Geist / Geist Mono woff2)
7. `document-latency-insight` — No HTTP compression (`gzip`/`br`) on document and assets

## Stack Research

- **Backend:** `go.laravel.com v0.2.0` (Go 1.27, SQLite)
  - Official docs (`go list -m -f '{{.Dir}}/docs' go.laravel.com`):
    - **Inertia SSR** (`docs/inertia.md#server-side-rendering`, `docs/deployment.md#building-for-production`): Built-in SSR support via `npm run build:ssr` (`bootstrap/ssr/app.js`) + `INERTIA_SSR=true` (renders initial HTML on server at `http://127.0.0.1:13714`, falls back cleanly to CSR if unreachable).
    - **Vite asset bundling** (`docs/vite.md`): `npm run build` outputs content-hashed assets in `public/build/assets/*` and `.vite/manifest.json`. Static files in `public/` are served directly by Go without `Cache-Control` or compression unless middleware is attached.
    - **Middleware** (`docs/middleware.md#cache-headers`): `middleware.CacheHeaders` handles `Cache-Control` and `ETag` for routes, and global middleware (`m.Global.Append(...)` in `bootstrap/app.go`) can add gzip compression and immutable caching for `/build/assets/*`.
- **Frontend:** React `19.3.0`, `@inertiajs/react 3.8.0`, `@inertiajs/vite 3.8.0`, Tailwind CSS `4.3.3`, `vite-plus 1.8.0` (`@voidzero-dev/vite-plus-core 8.3.8001`).
- **Hosting:** Docker + Kamal + `kamal-proxy` (`config/deploy.yml`, `Dockerfile`). `kamal-proxy` terminates TLS (HTTP/2) and forwards to Go on port 8000; it does not compress responses by default, so compression in Go benefits both local and production.

## Iteration Log

| # | Fix | Mobile (median) | Desktop (median) | Key metrics (mobile) | Decision |
| --- | --- | ---: | ---: | --- | --- |
| 0 | Baseline | 82 | 99 | FCP 1.7s, LCP 4.3s, TBT 180ms, CLS 0.01 | Baseline |
| 1 | Add immutable `Cache-Control` for `/build/assets/*` & static icons (`bootstrap/cache.go`) | 43* | 64* | `cache-insight` 0→1 (491 KiB saved); *host CPU load 33.8 skewed TBT to 8s during run | Keep |
| 2 | Add HTTP gzip compression middleware (`bootstrap/compress.go`) | 55* | 72* | Mobile FCP 1.7s→1.4s, LCP 4.3s→3.1–3.5s, desktop LCP 0.9s→0.7s; `document-latency-insight` 0.5→1, `unused-css-rules` gone; *host load 29–32 skewed TBT | Keep |
| 3 | Self-host Geist & Geist Mono latin woff2 in `public/fonts/` with `font-display: swap`, fallback metric overrides, and preload | 69* | 73* | Mobile FCP 1.4s→0.9s, LCP 3.5s→0.9s, CLS 0.01→0.001; desktop FCP/LCP 0.3s, CLS 0; `font-display-insight` gone; *host CPU contention skewed TBT | Keep |
| 4 | Merge `Logo.css` into `app.css` to remove extra render-blocking stylesheet request | 74* (94 on run 3) | 96* (99 on run 3) | Mobile FCP 0.9s, LCP 0.9s, CLS 0.001, SI 1.2s (run 3 as host load fell 33→12); desktop FCP/LCP 0.2s, CLS 0 | Keep |
| 5 | `content-visibility: auto` on below-the-fold sections in `Welcome.tsx` | — | — | Failed Playwright design lock (`/` @ 390 & 1440: 2–3% pixel diff because `content-visibility: auto` skips off-screen paint when scrolled back to top) | Reverted |
| 6 | Code-split below-the-fold landing sections (`BelowFold.tsx` via `React.lazy`) and extract `AppWindow.tsx` | 95→99* | 100* | Initial `Welcome` chunk 31.2 kB → 8.95 kB (-71%); design lock 6/6 green; FCP/LCP 0.9s mobile, 0.2–0.3s desktop, CLS 0; *host load 23 skewed TBT during run | Keep |
| 7 | Defer `BelowFold` mounting until scrolled within 1600px (`DeferredBelowFold` + `IntersectionObserver` in `Welcome.tsx`) | 92→100 | 100 | Mobile TBT 280–500ms → 60–140ms (median-of-3 runs 99/100/100); desktop TBT 0ms ×3; design lock 6/6 green; FAQ interaction verified after deferred mount | Keep |

## Final Results (local production build, idle host)

`./lh.sh http://127.0.0.1:8147` on `/` (median of 3):

- **Mobile median:** `100` (runs: 99, 100, 100) — FCP `0.9 s`, LCP `0.9 s`, TBT `60–140 ms`, CLS `0.001`, SI `1.0–1.1 s`
- **Desktop median:** `100` (runs: 100, 100, 100) — FCP/LCP `0.3 s`, TBT `0 ms`, CLS `0`, SI `0.4–0.6 s`

Single-run Performance: buyer catalog `/c/demo-1-13a04e51` mobile `100` / desktop `100`; `/login` mobile `100` / desktop `100`.

Full all-categories run on `/`: Performance `98–100`, Accessibility `94` (unchanged from baseline; pre-existing `color-contrast` and `heading-order` failures in the design-locked landing), Best Practices `100`, SEO `100`.

Note: Lighthouse mobile TBT is measured on the host CPU, so sibling `go build`/`go test` load on this shared host can depress scores (observed medians 68–92 under load 15–20 vs 100 at load ~2). Re-measure on an idle host before doubting a regression.
