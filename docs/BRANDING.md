# Bulto — Branding & Visual Direction

Locked 2026-12-08 after the branding grilling rounds. Logo artwork in chat
boards is direction only; final mascot art needs a professional redraw
(flat vector set plus optional 3D/clay renders) before public launch.

## Settled strategy

- **Name:** Bulto. Domain check 2026-12-08: `bulto.com`, `bulto.app`,
  `bulto.co`, `bulto.io`, `bulto.xyz`, `bulto.site`, `bulto.online`,
  `bulto.net`, and `mibulto.com` already resolve or are registered.
  Confirmed available by whois at check time: `getbulto.com`,
  `gobulto.com`, `trybulto.com`, `hellobulto.com`, `usebulto.com`,
  `bultomayorista.com`, `bulto.lat`, `mibulto.lat`, `bulto.store`,
  `bulto.club`. Registrar confirms final price at checkout.
  Vercel exact-name check 2026-12-08 (`vercel domains search bulto`):
  cheapest first year is `bulto.space` and `bulto.store` at $1.49,
  but renewals jump to $22 and $44. Flat-cheap exact names include
  `bulto.top` ($9/$9) and `bulto.org` ($9.99/$10.99). No `.com.ar` wanted.
  **Chosen primary domain: `bulto.store`** (Vercel, $1.49 first year
  checked 2026-12-08; $44/yr renewal accepted — if Bulto is still in
  use after year one, the renewal is a success cost). Deployment
  direction: Kamal on the already-owned VPS (web + worker roles,
  SQLite database file on a persistent volume, no database accessory).
- **Audience order:** wholesaler owners/admins first, sales reps second,
  end buyers third (trust-clean, no decoration).
- **Language:** neutral Latin American Spanish in the product
  (*unidad / caja / bulto*, `usted` avoided). English in code and docs.
- **Personality:** `confiable, rápido, sin vueltas` — a trade desk,
  expressed through the dragon mascot, never through ornament in flows.
- **Buyer catalog:** light mode only in v1, mobile-first for WhatsApp.
  Tenant brand first (`logo_path`, `brand_color` on the workspace);
  Bulto appears only as a small footer credit, `con bulto.`

## Palette (tokens)

Cream is the main color. `#7CBA02` is the secondary. Coral is an accent only.

| Token | Hex | Use |
|---|---|---|
| Cream | `#F6F1DE` | Main background, pages |
| Card | `#FFFFFF` on cream | Cards over cream shells |
| Secondary (lime) | `#7CBA02` | Dragon, key actions, active nav pill, progress |
| Lime tint | `#E7F0C8` | Soft panels, avatars, toggle tracks |
| Soft yellow | `#F2D492` | Dragon belly, back spikes, head horn |
| Coral | `#FF6B4A` | Badges, stock dots, checks, wordmark dot. Never body text |
| Ink | `#17200C` | Type, black panels, prices |

Rules:

- Ink text on `#7CBA02`. White text on that green is too weak at small sizes.
- Coral never carries body copy or prices.
- WhatsApp green is reserved for the real WhatsApp send action and is
  distinct from brand lime.
- Earlier deep-canvas/sage and jade/paper boards are superseded by this
  cream system.

## Typography

- Product UI: Inter 400–800, tabular numbers (`tnum`) for all prices,
  totals, and stats. Spanish glyphs (`á é í ó ú ñ ¿ ¡`) required.
- Wordmark: lowercase `bulto` in Inter 800, tight tracking, coral `.`
  (`bulto.`). No tagline inside the lockup.
- Expressive display type is deferred; the rejected Fredoka/Fraunces
  boards were too crude. Pick a marketing headline face only with final
  logo artwork.

## Mascot

BoKi-style soft clay dragon: big rounded head, tiny body, `#7CBA02` body,
soft-yellow belly, back spikes and single head horn, black bead eyes
(no sclera), tiny teeth, subtle side shading and highlight.

Poses for the set (same character):

1. **Sit** — front pose, sitting, feet forward.
2. **Carry** — 45° side pose walking with a *bulto* on its back.
3. **Wave** — front action pose waving, box at its feet.

Front head crop becomes the avatar and favicon source.

Rules:

- Mascot appears on brand surfaces, login, empty states, OG previews,
  and marketing. In the buyer catalog: small header/avatar only.
- Never on prices, cart, quote flow, or error states.
- The dragon never speaks in first person. Copy stays short Spanish,
  `sin vueltas`; the dragon communicates by pose only.
- Static SVG in v1. At most a gentle bob in empty states, disabled
  under `prefers-reduced-motion`.
- No Chinese character text anywhere. No literal emoji as shipped art.

## App vibe (admin/rep)

Translated from the supplied reference layout (dark-green dashboard
shot), re-lit for cream-main:

- Cream shell, large rounded panels (18–26px), soft borders.
- Black pill navigation; active item is `#7CBA02` with ink text.
  Coral count badge on Pedidos.
- Big tabular stat numbers beside a short headline
  (`Tu catálogo`, SKUs, links abiertos, pedidos).
- Filter pills: black active, white/outline inactive.
- Black pedidos panel with lime timeline, dark rows, coral stock dot.
- Cream/white side cards (price-list expiry, dragon empty state) with
  lime toggles and coral checks.
- Dragon in app: header brand mark, user avatar, and empty-state card only.

## Still open (after deployment/marketing rounds)

- Final logo redraw and icon set (16/32/180px) from the chosen pose.
- OG preview composition lockup (tenant name leads, dragon thumb).
- Marketing headline typeface.
- Domain and trademark final check (see deployment discussion).
