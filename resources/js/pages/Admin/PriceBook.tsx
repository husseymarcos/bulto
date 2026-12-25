import { router } from '@inertiajs/react';
import { Boxes } from 'lucide-react';
import { useDeferredValue, useMemo, useState } from 'react';
import { AdminShell, EmptyState, adminUrl, type Workspace } from '../../components/Admin';
import { ProductImage, stockLabels, type StockStatus } from '../../components/Catalog';
import { Button, SearchInput, Select, StatusText } from '../../components/ui';
import { formatMoney } from '../../lib/money';
import { indexSearch, searchIndexed, searchText, searchWords } from '../../lib/search';
import { packCents } from '../Catalog/cart';

type PriceList = { id: number; name: string; currency: string; show_prices: boolean };
type Tier = {
    id: number;
    label: string;
    units_per_pack: number;
    min_packs: number;
    unit_price_cents: string | null;
    pack_price_cents?: string | null;
    hidden: boolean;
};
type Product = {
    id: number;
    sku: string;
    name: string;
    stock_status: StockStatus;
    thumb_url: string | null;
    tiers: Tier[];
};

const pageSize = 50;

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
}: {
    workspace: Workspace;
    lists: PriceList[];
    list: PriceList | null;
    products: Product[];
}) {
    const [query, setQuery] = useState('');
    const [limit, setLimit] = useState(pageSize);
    const deferredQuery = useDeferredValue(query);
    const indexedProducts = useMemo(() => indexSearch(products, (product) => searchText(product)), [products]);
    const matches = useMemo(
        () => searchIndexed(products, indexedProducts, searchWords(deferredQuery)),
        [products, indexedProducts, deferredQuery],
    );

    return (
        <AdminShell workspace={workspace} section="price-book" title="Productos">
            {list && products.length > 0 ? (
                <>
                    <div className="mb-4 flex flex-wrap gap-3">
                        <SearchInput
                            label="Buscar por nombre o SKU"
                            placeholder="Buscar por nombre o SKU"
                            className="min-w-56 flex-1"
                            value={query}
                            onChange={(event) => {
                                setQuery(event.target.value);
                                setLimit(pageSize);
                            }}
                        />
                        {lists.length > 1 && (
                            <Select
                                className="w-full sm:w-56"
                                aria-label="Lista de precios"
                                value={list.id}
                                onChange={(event) =>
                                    router.get(
                                        adminUrl(workspace, 'price-book'),
                                        { price_list_id: event.target.value },
                                        { preserveState: true, preserveScroll: true, replace: true },
                                    )
                                }
                            >
                                {lists.map((option) => (
                                    <option key={option.id} value={option.id}>
                                        {option.name} ({option.currency})
                                    </option>
                                ))}
                            </Select>
                        )}
                    </div>
                    {matches.length > 0 ? (
                        <ul className="admin-register" aria-label="Productos">
                            {matches.slice(0, limit).map((product) => (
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
                    {matches.length > limit && (
                        <div className="mt-4 flex justify-center">
                            <Button type="button" onClick={() => setLimit((value) => value + pageSize)}>
                                Mostrar más ({matches.length - limit})
                            </Button>
                        </div>
                    )}
                </>
            ) : (
                <EmptyState icon={Boxes} title="Todavía no hay productos">
                    Cuando el administrador cargue el catálogo, vas a poder consultar los precios acá.
                </EmptyState>
            )}
        </AdminShell>
    );
}
