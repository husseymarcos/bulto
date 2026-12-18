# Products

An admin creates and edits products with a name, a SKU, a category, a stock status, a description, packaging tiers (label, units per pack, minimum packs) and an optional photo. Active products appear in every full-scope buyer catalog.

## Sub-features

- `product-create` makes `Guardar producto` save a product with its tiers.
- `product-tiers` lets `Agregar presentación` and `Quitar` edit the tier rows.
- `product-photo` uploads an image through `Elegir foto`, which is resized by a job.
- `product-edit` changes an existing product at `/admin/1/products/<id>/edit`.
- `product-in-catalog` shows a new active product in `/c/demo-1-13a04e51`.

## How to get to it (user POV)

- Sidebar `Productos` opens `$BASE/admin/1/products`. The dashboard shortcut `Nuevo producto` opens `$BASE/admin/1/products/create`.

## Driving it with preview + verify.sh

Preconditions:

- A fresh `$V up`, and signed in as `admin@bulto.test` in the tab.
- No product is named `Producto de verificación`.

Steps:

- **Open form.** Navigate to `$BASE/admin/1/products/create`. The heading reads `Nuevo producto`, with the sections `Datos del producto`, `Presentaciones`, `Foto (opcional)` and `Vista del comprador`.
- **Fill data.** `type` `Producto de verificación` into the textbox labelled `Nombre` and `VER-001` into `SKU`. In the first tier row, `type` `Caja x6` into `Presentación`, `6` into `Unidades por pack` and `1` into `Mínimo de packs`.
- **Save.** Click `role=button[name="Guardar producto"]`. You land on the products list or on the edit page with a success status.
- **Side effect.** Run `$V db "select p.id,p.name,p.sku,p.active,t.label,t.units_per_pack,t.min_packs from products p join packaging_tiers t on t.product_id=p.id where p.sku='VER-001'"`. It returns one row per tier.
- **Buyer view.** Open `$BASE/c/demo-1-13a04e51` in a fresh tab. The product card `Producto de verificación` is listed. The "desde" price shows only if a price exists in `Mayorista`; otherwise the card shows `A cotizar`.
- **Proof.** Save `products-form.png`, `products-saved.png` and `products-in-catalog.png`, plus the `$V db` rows, in `$EVIDENCE`.

## Gotchas

- A new product has no price-list items until they are set at `/admin/1/price-lists/<id>/prices`. Expect `A cotizar` in the catalog. Do not record the missing price as a failure.
- Photo uploads are written to the worktree's shared `storage/app/`. Delete the uploaded files after the run.
- The `Categoría` and `Stock` fields are custom dropdown buttons, not native selects.
- This recipe has not been run end to end yet. Field labels come from an exploration snapshot, and the post-save landing page is unverified.
