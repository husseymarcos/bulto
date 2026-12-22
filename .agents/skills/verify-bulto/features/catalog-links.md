# Catalog links

An admin or rep creates a shareable catalog link with a title, a price list, a scope, an optional PIN and an optional expiry. A buyer who opens a PIN link must enter the PIN before seeing products. Revoking a link makes it stop working for buyers.

## Sub-features

- `link-create` makes `Guardar link` add a card to `Links de catálogo`.
- `link-pin` makes a PIN link show a PIN form at `/c/<token>` until the correct PIN is entered.
- `link-pin-wrong` shows `PIN incorrecto.` for a wrong PIN.
- `link-revoke` makes `Revocar` deactivate the link, after which the buyer URL no longer shows products.
- `link-share` offers `Compartir por WhatsApp` on each card. `Copiar link`, `Editar` and `Revocar` are behind `Más opciones de <title>`.

## How to get to it (user POV)

- Sidebar `Links`, or the dashboard `Nuevo link` shortcut, both open `$BASE/admin/1/links`. The create form sits below the list.

## Driving it with preview + verify.sh

Preconditions:

- A fresh `$V up`, and signed in as `admin@bulto.test` in the tab (see `sign-in.md`).
- No link is titled `Verificación PIN`.

Steps:

- **Open links.** Navigate to `$BASE/admin/1/links`. The heading reads `Links de catálogo` and five seeded cards are shown. `Más opciones de <title>` reveals `Editar <title>`.
- **Create.** `type` `Verificación PIN` into the input `[name="title"]` and `1234` into `[name="pin"]`. Keep the default `Mayorista (ARS)` list and the `Catálogo completo` scope. Click `role=button[name="Guardar link"]`. A card titled `Verificación PIN` appears.
- **Find the token.** Run `$V db "select token,pin_hash is not null as has_pin,active from catalog_links where title='Verificación PIN'"`. It returns one row with `has_pin` 1 and `active` 1.
- **PIN gate.** In a fresh tab, open `$BASE/c/<token>`. A `PIN` password field and a `Ver catálogo` button show, and no products.
- **Wrong PIN.** `type` `0000` into `#pin` and press `Enter`. `PIN incorrecto.` appears.
- **Right PIN.** `type` `1234` (with `clear: true`) and press `Enter`. The product grid shows 16 products.
- **Revoke.** Back in the admin tab, click `Más opciones de Verificación PIN`, then `Revocar` on the `Verificación PIN` card and confirm if asked. `$V db` shows `active` 0, and reloading `$BASE/c/<token>` no longer shows products.
- **Proof.** Save `catalog-links-created.png`, `catalog-links-pin-gate.png`, `catalog-links-unlocked.png` and `catalog-links-revoked.png`, plus the `$V db` rows, in `$EVIDENCE`.

## Gotchas

- The `Lista de precios` and `Tipo de catálogo` fields are custom dropdowns (buttons named after the current value) over hidden inputs, not native selects. Click the button, then the option.
- The `Revocar` buttons share one name. Scope them to the card, for example `li:has-text("Verificación PIN") >> role=button[name="Revocar"]`. The card's element type has not been checked yet, so confirm the container in a snapshot first.
- The unlock POST is throttled to 10 per minute per client.
- This recipe has not been run end to end yet. The selectors come from an exploration snapshot of the page, and whether `Revocar` asks for confirmation is unverified.
