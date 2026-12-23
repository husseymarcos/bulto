# Products

An admin creates and edits products with one photo, a name, a stock status and packaging tiers (label, units per pack, optional minimum). Category, description, SKU and visibility are folded under `Más datos (opcional)`. A blank SKU is made from the name. Active products appear in every full-scope buyer catalog.

## Sub-features

- `product-create` makes `Guardar producto` save a product with its tiers.
- `product-tiers` adds rows with `Caja`, `Bulto` or `Otra`, removes them with the `Quitar <name>` cross, and shows minimums with `Pedir un mínimo`.
- `product-photo` picks a photo with `Agregar foto`, `Cambiar foto` and `Quitar`. The browser shrinks it, and it is stored when the form is saved, replacing the current one.
- `product-edit` changes an existing product at `/admin/1/products/<id>/edit`.
- `product-search` filters the list as you type (`?q=`), by any words of the SKU, name, category or description. The prices page has the same box.
- `product-photos` loads many photos at once at `/admin/1/photos` (`Cargar fotos` on the list). Each file goes to the product whose SKU is its filename; the rest are listed as `sin producto`.
- `product-in-catalog` shows a new active product in `/c/demo-1-13a04e51`.

## How to get to it (user POV)

- Sidebar `Productos` opens `$BASE/admin/1/products`. The dashboard shortcut `Nuevo producto` opens `$BASE/admin/1/products/create`.

## Driving it with preview + verify.sh

Preconditions:

- A fresh `$V up`, and signed in as `admin@bulto.test` in the tab.
- No product is named `Producto de verificación`.

Steps:

- **Open form.** Navigate to `$BASE/admin/1/products/create`. The heading reads `Nuevo producto`, with the photo, `Nombre` and `Stock` first, then `¿Cómo lo vendés?` and `Más datos (opcional)`. `Vista del comprador` shows on desktop only.
- **Fill data.** `type` `Producto de verificación` into the textbox labelled `Nombre`. Open `Más datos (opcional)` and `type` `VER-001` into `Código (SKU)`. Click `Caja` and `type` `6` into `Unidades por Caja`.
- **Save.** Click `role=button[name="Guardar producto"]`. You land on the products list with the status `Producto guardado.`
- **Side effect.** Run `$V db "select p.id,p.name,p.sku,p.active,t.label,t.units_per_pack,t.min_packs from products p join packaging_tiers t on t.product_id=p.id where p.sku='VER-001'"`. It returns one row per tier.
- **Buyer view.** Open `$BASE/c/demo-1-13a04e51` in a fresh tab. The product card `Producto de verificación` is listed. The price shows only if one exists in `Mayorista`; otherwise the card shows `A cotizar`.
- **Proof.** Save `products-form.png`, `products-saved.png` and `products-in-catalog.png`, plus the `$V db` rows, in `$EVIDENCE`.

## Gotchas

- A new product has no price-list items until they are set at `/admin/1/price-lists/<id>/prices`. Expect `A cotizar` in the catalog. Do not record the missing price as a failure.
- Photo uploads are written to the worktree's shared `storage/app/`. Delete the uploaded files after the run.
- `Categoría` is a custom dropdown button, not a native select. `Stock` is a group of three buttons.
