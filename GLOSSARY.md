# Glossary

Domain terms used in Bulto's code, and what the UI (Spanish) calls them. Module names in `code` are the Go packages that own each concept.

## Catalog

- **Workspace**: one wholesaler's account. The UI calls it *empresa*. Every row is scoped to a workspace.
- **Member**: a person in a workspace (`WorkspaceMember`), with the role *admin* or *rep* (`members`). The UI calls a rep a *vendedor*. A workspace always keeps one active admin, and a member with links or quotes can be deactivated but not removed.
- **Company profile**: a workspace's name, order WhatsApp and currency (`companyprofile`). Set in the setup wizard and edited on the page the UI calls *Empresa*. Its slug never changes, so referral links keep working.
- **Workspace setup**: taking a new workspace to its first shareable catalog: a default price list, products, and a link buyers can open (`setup`). The wizard under `/bienvenida` walks an admin through it.
- **Logo**: the image a workspace shows its buyers, in the catalog header and in link previews (`companylogo`). Admins set it on the page the UI calls *Empresa*. Free for every workspace.
- **Product**: an item in the workspace catalog. It has a SKU, a category, stock, and photos (`productimages`).
- **Tier**: a way a product is sold (`PackagingTier`): a label, units per pack, and a minimum number of packs. The UI calls it *presentación*. Within a product, a label matches the first tier by `(sort_order, id)`.
- **Price list**: a named set of unit prices per tier, in one currency (`pricelists`). A workspace has exactly one default list. A list's currency is locked once it holds prices, and a list cannot be deleted while a share link uses it. One cap, `pricelists.MaxUnitPriceCents`, applies wherever a price is stored.
- **Closed pack price**: what one whole pack costs when it is not an exact multiple of its unit price (`PriceListItem.PackPriceCents`): US$ 1.000 for 60 units. `catalog.TierPrice` holds it beside the unit price, with the rules between the two. The order charges it as is, and the unit price beside it is only its rounded share. Changing a tier's units drops it, because the deal was for the old pack. The UI calls it *por pack*, and spreadsheets bring it in `precio_pack`.
- **Price book**: a read-only view of the active products as one price list prices them (`handlers/pricebook`, `offers.ForPriceList`), cached with the buyer pages. Reps use it to look up a price without opening a share link. The UI calls it *Productos*.
- **Category order**: the order buyers see categories in (`catalogwrite.CategoryOrder`). An import sets it to the order of the spreadsheet; categories no spreadsheet has named go last, by name.
- **Import review**: an uploaded price list waiting for a member to confirm it (`ImportReview`, `catalogimport.Summarize`, over `catalogwrite.Plan`): which prices change, what is new, and which active products the file no longer names. The catalog writer decides the rows, so the review and the import agree. Nothing is written until it is confirmed. Hiding the missing products is opt-in. The setup wizard skips it, since a new catalog has nothing to compare. The UI calls it *Revisá los cambios*.
- **Import**: one uploaded price list applied to the catalog in chunks (`catalogimport`, `CatalogImport`). Rows from finished chunks stay even when the import fails later. A bad row is rejected with a reason and never stops the rest. The file itself is read by `internal/spreadsheet`. The UI calls it *importación*.
- **Catalog writer**: the one module that writes catalog rows (`catalogwrite`). Spreadsheet import rows go through `Batch.ApplyRows` only. A bad row is reported as a `RowError` while the rest of the chunk applies. Rows the database refuses are retried one by one through the same rules.

## Buyers

- **Share link**: a tokenized catalog URL (`/c/{token}`) for one buyer or client (`CatalogLink`, `sharelinks`). It can expire, carry a PIN, and curate a subset of products: its picks. A pick whose product is hidden later stays on the link, out of buyers' sight, until the product shows again or a member removes it. The UI calls it *link* / *enlace*.
- **Offer**: what a share link offers a buyer: its products, tiers and prices from the link's price list (`offers`).
- **Buyer visit**: one buyer's resolved visit to a share link (`buyervisit.Visit`): the link, workspace, price list, buyer and offer. Each public route resolves it once, then renders the page, records an event, or places a quote.
- **Cart**: what a buyer has picked on a share link (`resources/js/pages/Catalog/cart.ts`), kept on the phone for a week after the last visit. It holds only lines the server would accept: offered, in stock, and at or above the tier's minimum. The UI calls it *pedido*.
- **Catalog version**: a per-workspace counter (`Workspace.CatalogVersion`) that database triggers advance on every change to a row of the buyer catalog. The buyer page cache keys on it ([ADR 0001](docs/adr/0001-catalog-version-lives-in-triggers.md)).
- **Quote**: a priced cart a buyer sends (`QuoteRequest`), handed to the rep over WhatsApp. The UI calls it *pedido*.
- **Quote inbox**: the received quotes one member may see (`quoteinbox`). Every count and list of quotes reads from it.
- **Unpriced quote**: a quote whose total is zero, because its list hides prices or every price is zero (`models.QuotePriced`). The UI calls it *a cotizar*, and no total or average includes it.
- **Client**: a buyer who sent at least one quote (`clients`). Derived from quotes, never stored: the same phone is the same client; without a phone, the same buyer name or link client label. The UI calls it *cliente*.
- **Phone**: a normalized WhatsApp number (`internal/phone`). Every stored number goes through `phone.Parse`. Argentine numbers become `549` plus ten national digits, and other numbers must carry their country code.

## Growth

- **Catalog signature**: the "Hecho con Bulto" line under every buyer catalog. Its link carries the workspace slug as `ref`.
- **Referral**: the workspace whose signature brought a new account in (`referral`, `Workspace.ReferredByWorkspaceID`).
- **Origin**: the app that sent a new account here and the spot in it that held the link, from `/?from=<app>&at=<spot>` (`referral.Origin`, `Workspace.SignupSource`, `Workspace.SignupPlacement`).
- **Partner invite**: the card that invites an admin with a sales team to Liquida, our sister app for sales commissions (`partnerinvite`, `PartnerInvite`). Each person sees it until they dismiss it.

## Buyer intent

- **Buyer intent**: what buyers do on share links: opens, product views, searches and quotes (`intent`, `CatalogEvent`). The buyer's page decides what counts as one in `resources/js/pages/Catalog/buyerIntent.ts`.
- **Intent read model**: the read side of buyer intent (`intent.Metrics`). `Analytics` returns the analytics page's whole report and `Dashboard` the home rollup. It is built for one member over the links they may see, so the member's role decides which quotes count. Both bucket days by the workspace's local day (UTC-3). Counts come only from the daily rollup tables, which database triggers maintain; the tests recompute them from the stored rows.
- **Business dates**: every date a member reads or types is in Argentine time (UTC-3), whatever time zone the device uses (`resources/js/lib/dates.ts`).
