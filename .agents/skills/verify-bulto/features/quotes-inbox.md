# Quotes inbox

Admins and reps see every quote request buyers sent, newest first, filtered by status. They can expand a quote to see its lines and the buyer's phone, change its status (`Nuevo`, `Contactado`, `Cerrado`), and open WhatsApp with the buyer.

## Sub-features

- `quotes-list` shows each quote as buyer name, `#id`, link title, rep, timestamp, total and status.
- `quotes-filter` filters with the tabs `Todos`, `Nuevos`, `Contactados` and `Cerrados`, each showing a count.
- `quotes-expand` makes a click anywhere on the quote's row show the phone, note, items, WhatsApp button and status control.
- `quotes-status` makes `Estado del pedido #<id>` change the status, which persists.
- `quotes-whatsapp` makes `Abrir WhatsApp con <buyer>` link to `wa.me` with the buyer's phone.

## How to get to it (user POV)

- Sidebar `Pedidos` opens `$BASE/admin/1/quotes`.
- The dashboard section `Gestión de pedidos` links into it.

## Driving it with preview + verify.sh

Preconditions:

- A fresh `$V up`, and signed in as `admin@bulto.test` in the tab.
- The seed has 126 quotes. Their status counts come from `$V db "select status,count(*) n from quote_requests group by status"` (a fresh seed shows `Nuevos 8`, `Contactados 23`, `Cerrados 95`).

Steps:

- **Open inbox.** Navigate to `$BASE/admin/1/quotes`. The heading reads `Pedidos`, the tabs show `Todos 99+`, `Nuevos 8`, `Contactados 23` and `Cerrados 95`, and the first row is `#126`.
- **Filter.** Click `role=link[name="Nuevos8"]`. Every visible row's status is `Nuevo`.
- **Expand.** Click the row button that contains `#126`. `Teléfono:` and the item list appear.
- **Change status.** With the row expanded, click `role=button[name="Estado del pedido #126"]`, then the option `Contactado`. The row shows `Contactado`, and the tab counts change to `Nuevos 7` and `Contactados 24`.
- **Side effect.** Run `$V db "select id,status from quote_requests where id=126"`. It returns `contacted`.
- **Proof.** Save `quotes-inbox-list.png`, `quotes-inbox-expanded.png` and `quotes-inbox-status.png`, plus the `$V db` row, in `$EVIDENCE`.

## Gotchas

- The status control is the custom `Select` component. Its accessible name is `Estado del pedido #<id>` and it renders as a button. Open it, then pick the option by text.
- The tab names include their counts with no space between them (`Nuevos8`), so match with `has-text("Nuevos")` when the counts may differ.
- Timestamps use the `es-AR` locale in the browser's time zone.
- This recipe has not been run end to end yet. How the status-change option appears is inferred from the source.
