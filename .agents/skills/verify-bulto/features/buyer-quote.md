# Buyer catalog and quote

A buyer opens a catalog link and browses products with their tier prices. They add packs per packaging tier to a cart and send it as a quote. The quote is saved for the link's rep, and the buyer's tab opens WhatsApp with the order message prefilled.

## Sub-features

- `catalog-browse` lists the link's products with SKU, price and tier labels. "N precios desde" shows only when a product's unit prices differ.
- `catalog-search` finds every typed word, in any order, in the SKU, name, category or description. Starting a search leaves the chosen category.
- `catalog-category` filters by category chip. With more than 5 categories, phones also get a `Categorías` button that lists them all, and wide screens a left column instead of the chips.
- `cart-add` adds packs from the card when the product has one tier, or from the product sheet (`Elegir`) when it has several, respecting the tier's minimum packs.
- `product-photo` opens the photo full screen from the product sheet.
- `cart-review` shows lines, the total, and the buyer form in the `Tu pedido` sheet.
- `quote-submit` saves a `quote_requests` row priced on the server and redirects the tab to `wa.me`.
- `quote-out-of-stock` makes out-of-stock products show `Sin stock` with the add button disabled.

## How to get to it (user POV)

- Open a share link: `$BASE/c/<token>`, for example `$BASE/c/demo-1-13a04e51`. No login is needed.
- Open a product card, choose `Agregar` on a tier, then choose the floating `Ver pedido · N u.` bar.

## Driving it with preview + verify.sh

Preconditions:

- A fresh `$V up` with `$V doctor` all `ok`.
- Link `demo-1-13a04e51` is active, has no PIN, uses list `Mayorista`, and was created by member 1 (`Ana Admin`).
- Read the rep's WhatsApp number, which is a random faker value on every seed: `$V db "select whatsapp_number from workspace_members where id=1"`. For example, `(288) 555-0155` is sent as `5492885550155`.
- Record the latest quote id before driving: `$V db "select max(id) as id from quote_requests"` returns `126` on a fresh seed.

Steps:

- **Open catalog.** Call `preview_open` with `url: "$BASE/c/demo-1-13a04e51"` and `reuseExistingTab: false`. The tab title is `Catálogo general · Bulto` and there are 16 product buttons. The `role=group[name="Filtrar por categoría"]` group shows `Todos (16)`.
- **Search.** `type` `resma` into `role=searchbox[name="Buscar por nombre o SKU"]`. Only the `Resma A4 75 g` card remains. Clear the box with `type` and `clear: true` and empty text.
- **Category.** Click `role=button[name="Librería (5)"]`. Five cards remain. Click `role=button[name="Todos (16)"]` to reset.
- **Open product.** Click `button:has-text("Resma A4 75 g")`. A `[role=dialog]` with heading `Resma A4 75 g` lists `Unidad` (`mín. 6`), `Caja x12` and `Bulto x48`.
- **Add tier.** Click `[role=dialog] li:has-text("Caja x12") button`. The button becomes a stepper with `aria-label="1 packs de Caja x12"`. Click `role=button[name="Listo"]`. The floating bar reads `Ver pedido · 12 u.` with a total of `$ 86.112,00`.
- **Review cart.** Click `button:has-text("Ver pedido")`. The `Tu pedido` dialog shows `1 × Caja x12 = 12 u.` and `Total · 12 u.`.
- **Fill buyer.** `type` into `role=textbox[name="Tu nombre o comercio (opcional)"]` (`#buyer-name`). For a note, click `role=button[name="Agregar nota"]` and `type` into `#buyer-note`. The phone (`#buyer-phone`) only shows, and is then required, when neither the link owner nor the workspace has a WhatsApp number.
- **Submit.** Click `role=button[name="Enviar pedido a Distribuidora Andina"]`, then call `preview_wait_for` with `urlIncludes: "whatsapp"` and `timeoutMs: 30000`. The tab leaves the app for `https://api.whatsapp.com/send/?phone=549<rep digits>&text=...`. Decoded, the text reads `*Nuevo pedido* de <buyer>`, `Ref: Pedido #<id> · Catálogo general`, `1 × Caja x12 = 12 u.` and `*Total: $ 86.112,00*`. Decode it with `python3 -c "import urllib.parse as u,sys;print(u.parse_qs(u.urlparse(sys.argv[1]).query)['text'][0])" '<url>'`.
- **Side effect.** Run `$V db "select id,catalog_link_id,buyer_name,buyer_phone,total_cents,status,items_json from quote_requests order by id desc limit 1"`. It shows a new id above the recorded max (`127` on a fresh seed), `catalog_link_id` 1, `rep_member_id` 1, your buyer name, an empty `buyer_phone`, `total_cents` 8611200, `status` `new`, and one `items_json` line `Caja x12` × 1 at `unit_price_cents` 717600.
- **Second view.** Run `$V login`, then `$V http GET /admin/1/quotes > "$EVIDENCE/buyer-quote-admin.json"`. In it, `props.quotes.data[0]` is your quote (`status` `new`, `catalog_link.title` `Catálogo general`, `rep_member.user.name` `Ana Admin`) and `props.counts.new` rose by one (8 to 9 on a fresh seed). In the browser, the same quote shows at `$BASE/admin/1/quotes` as `<buyer> #<id>`.
- **Proof.** Record the journey with `preview_recording_start` and `preview_recording_stop` (`buyer-quote-journey.mp4`). Save a screenshot of the open cart before submitting (`buyer-quote-cart.png`), and of the WhatsApp page plus the decoded URL text (`buyer-quote-whatsapp.png`, `buyer-quote-whatsapp.txt`). Write the DB row to `buyer-quote-row.json` and the admin list page JSON to `buyer-quote-admin.json`, all in `$EVIDENCE`.

## Gotchas

- The first tier button is labelled only `Agregar`, or `Agregar 6` when the tier's minimum is above 1, so the name repeats across tiers. Always scope it with `li:has-text("<tier label>")`. After the first click it becomes a stepper with distinct names: `Agregar una presentación de <tier>` and `Quitar una presentación de <tier>`.
- The cart is kept in `localStorage` per token for 7 days and survives reloads. Use a fresh tab or profile, or submit the cart, before starting another cart test on the same link.
- A successful submit navigates the tab away to WhatsApp (public internet). Take the cart screenshot before you submit. The WhatsApp number is the link owner's `whatsapp_number`, falling back to the workspace's. The in-page receipt (`role=status`, `¡Pedido #N registrado!`) only shows when neither number is set, and the seed always sets both.
- Opening `/c/<token>` records `link_open` and `product_view` events in `catalog_events`. Analytics counts on the same run include your visits.
- The quote POST is throttled to 10 per minute per client, so space out repeated submits.
- Prices are computed on the server from the link's price list. On `Mayorista`, Resma A4 costs `$ 7.800,00` per unit for `Unidad` (minimum 6), `$ 7.176,00` per unit for `Caja x12` (`−8%`), and `$ 6.630,00` per unit for `Bulto x48` (`−15%`). The price on the card (under `3 precios desde`) is the cheapest per-unit tier price.
