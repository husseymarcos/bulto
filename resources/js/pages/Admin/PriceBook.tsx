import { router } from '@inertiajs/react';
import { Boxes } from '../../components/icons';
import { useEffect, useRef, useState } from 'react';
import { AdminShell, EmptyState, Pagination, adminUrl, type Page, type Workspace } from '../../components/Admin';
import { ProductImage, stockLabels, type StockStatus } from '../../components/Catalog';
import { SearchInput, Select, StatusText } from '../../components/ui';
import { formatMoney } from '../../lib/money';
import { packCents } from '../Catalog/cart';

type PriceList = { id: number; name: string; currency: string; show_prices: boolean };
type Tier = {
    id: number;
    label: string;
    units_per_pack: number;
    min_packs: number;
    unit_price_cents: string | null;
    pack_price_cents?: string | null;
};
type Product = {
    id: number;
    sku: string;
    name: string;
    stock_status: StockStatus;
    thumb_url: string | null;
    tiers: Tier[];
};

function TierPrice({ tier, currency }: { tier: Tier; currency: string }) {
    const pack = tier.unit_price_cents === null ? null : packCents(tier);
    return (
        <li className="flex items-baseline justify-between gap-4 text-sm">
            <span className="text-neutral-400">
                {tier.label}
                {tier.min_packs > 1 && <span className="text-xs text-neutral-500"> · mín. {tier.min_packs}</span>}
            </span>
            <span className="text-right text-white tabular-nums">
                {pack === null ? 'A cotizar' : formatMoney(pack, currency)}
                {pack !== null && tier.units_per_pack > 1 && (
                    <span className="block text-xs text-neutral-500">
                        {formatMoney(tier.unit_price_cents, currency)} c/u
                    </span>
                )}
            </span>
        </li>
    );
}

export default function PriceBook({
    workspace,
    lists,
    list,
    products,
    search,
}: {
    workspace: Workspace;
    lists: PriceList[];
    list: PriceList | null;
    products: Page<Product>;
    search: string;
}) {
    const url = adminUrl(workspace, 'price-book');
    const [query, setQuery] = useState(search);
    const lastSent = useRef<string | null>(null);
    const hasProducts = products.data.length > 0 || search !== '' || products.prev_page_url !== null;

    // Keep the box in step when the server query changes under us (a
    // pagination link or back/forward), except for answers to our own
    // sends, as in ProductSearch.
    useEffect(() => {
        if (lastSent.current !== null && search.trim() === lastSent.current) {
            lastSent.current = null;
            return;
        }
        lastSent.current = null;
        setQuery(search);
    }, [search]);

    // Search on the server as the member types, like ProductSearch does on
    // the products page: the server folds accents and words the same way
    // the buyer catalog does, and only one page of products comes back.
    useEffect(() => {
        const trimmed = query.trim();
        if (!list || trimmed === search.trim()) return;
        const timer = setTimeout(() => {
            lastSent.current = trimmed;
            router.get(
                url,
                { price_list_id: list.id, q: trimmed ? trimmed : undefined },
                { only: ['products', 'search'], preserveState: true, preserveScroll: true, replace: true },
            );
        }, 250);
        return () => clearTimeout(timer);
    }, [url, query, search, list]);

    return (
        <AdminShell workspace={workspace} section="price-book" title="Productos">
            {list && hasProducts ? (
                <>
                    <div className="mb-4 flex flex-wrap gap-3">
                        <SearchInput
                            label="Buscar por nombre o SKU"
                            placeholder="Buscar por nombre o SKU"
                            maxLength={100}
                            className="min-w-56 flex-1"
                            value={query}
                            onChange={(event) => setQuery(event.target.value)}
                        />
                        {lists.length > 1 && (
                            <Select
                                className="w-full sm:w-56"
                                aria-label="Lista de precios"
                                value={list.id}
                                onChange={(event) => {
                                    lastSent.current = query.trim();
                                    router.get(
                                        url,
                                        {
                                            price_list_id: event.target.value,
                                            q: query.trim() ? query.trim() : undefined,
                                        },
                                        {
                                            only: ['products', 'list', 'search'],
                                            preserveState: true,
                                            preserveScroll: true,
                                            replace: true,
                                        },
                                    );
                                }}
                            >
                                {lists.map((option) => (
                                    <option key={option.id} value={option.id}>
                                        {option.name} ({option.currency})
                                    </option>
                                ))}
                            </Select>
                        )}
                    </div>
                    {products.data.length > 0 ? (
                        <ul className="admin-register" aria-label="Productos">
                            {products.data.map((product) => (
                                <li key={product.id} className="flex-wrap">
                                    <div className="flex min-w-56 flex-1 items-center gap-3">
                                        <ProductImage
                                            src={product.thumb_url}
                                            surface="inset"
                                            className="size-12 shrink-0 rounded-lg"
                                            sizes="3rem"
                                        />
                                        <div className="min-w-0">
                                            <strong>{product.name}</strong>
                                            <small>{product.sku}</small>
                                            {product.stock_status !== 'in_stock' && (
                                                <StatusText
                                                    tone={product.stock_status === 'out_of_stock' ? 'danger' : 'muted'}
                                                >
                                                    {stockLabels[product.stock_status]}
                                                </StatusText>
                                            )}
                                        </div>
                                    </div>
                                    {product.tiers.length > 0 ? (
                                        <ul className="grid w-full gap-1.5 sm:w-72">
                                            {product.tiers.map((tier) => (
                                                <TierPrice key={tier.id} tier={tier} currency={list.currency} />
                                            ))}
                                        </ul>
                                    ) : (
                                        <span className="text-sm text-neutral-500">Sin precio en esta lista</span>
                                    )}
                                </li>
                            ))}
                        </ul>
                    ) : (
                        <p className="admin-empty">Ningún producto coincide con la búsqueda.</p>
                    )}
                    <Pagination page={products} />
                </>
            ) : (
                <EmptyState icon={Boxes} title="Todavía no hay productos">
                    Cuando el administrador cargue el catálogo, vas a poder consultar los precios acá.
                </EmptyState>
            )}
        </AdminShell>
    );
}
