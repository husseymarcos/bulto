import { Form } from '@inertiajs/react';
import { Check, Plus, Search } from 'lucide-react';
import { memo, useCallback, useDeferredValue, useEffect, useMemo, useRef, useState } from 'react';
import {
    BuyerProductCard,
    CloseButton,
    CompanyMark,
    PackStepper,
    ProductImage,
    Sheet,
    StockTag,
    WhatsAppIcon,
    focus,
    type Logo,
} from '../../components/Catalog';
import {
    CategoryBar,
    CategoryColumn,
    CategorySheet,
    manyCategories,
    type CategoryOption,
} from '../../components/CatalogCategories';
import { ZoomablePhoto } from '../../components/PhotoViewer';
import { Button, TextInput, Textarea } from '../../components/ui';
import type { DemoOrder } from '../../demo/message';
import { formatMoney } from '../../lib/money';
import { search, searchText, searchWords, type SearchText } from '../../lib/search';
import { bestPrice, countPrices, inStock, packCents, priced, savings, useBuyerCart } from './cart';
import {
    DEFAULT_GRID_GAP,
    DEFAULT_ROW_HEIGHT,
    DEFAULT_VIEWPORT_HEIGHT,
    columnsForWidth,
    computeGridWindow,
    computeScrollRow,
} from './virtualGrid';

type Tier = {
    id: number;
    label: string;
    units_per_pack: number;
    min_packs: number;
    unit_price_cents: string | number | null;
    pack_price_cents?: string | number | null;
    hidden: boolean;
};

type Product = {
    id: number;
    category_id: number | null;
    sku: string;
    name: string;
    description: string | null;
    stock_status: string;
    thumb_url: string | null;
    tiers: Tier[];
};

type Category = { id: number; name: string };

type Receipt = { id: number; whatsapp_url: string | null; message: string };

// track sends one buyer-intent beacon. The server deduplicates per buyer
// session cookie, so firing generously is safe; failures are ignored
// because analytics must never break the catalog.
function track(token: string, eventType: string, extra?: { product_id?: number; query?: string }) {
    const csrf = document.querySelector('meta[name="csrf-token"]')?.getAttribute('content') ?? '';
    fetch(`/c/${token}/events`, {
        method: 'POST',
        headers: {
            'Content-Type': 'application/json',
            ...(csrf ? { 'X-CSRF-TOKEN': csrf } : {}),
        },
        body: JSON.stringify({ event_type: eventType, ...extra }),
        keepalive: true,
    }).catch(() => undefined);
}

/** What a card shows of its product, computed once per catalog. */
type CardSummary = {
    text: SearchText;
    price: string | number | null;
    perUnit: boolean;
    /** The line above the price: its presentations, when they say more than the price does. */
    tiers: string[];
};

const isPlainUnit = (tier: Tier) => tier.units_per_pack === 1 && /^unidad$/i.test(tier.label.trim());

function summarize(product: Product, category: string, currency: string): CardSummary {
    const { tiers } = product;
    let labels = tiers.map((tier) => tier.label);
    if (tiers.length === 1) {
        const [only] = tiers;
        if (isPlainUnit(only)) labels = [];
        else if (only.units_per_pack > 1 && priced(only)) labels.push(formatMoney(packCents(only), currency));
    }
    const prices = countPrices(product);
    if (prices > 1) labels = [`${prices} precios desde`];
    return {
        text: searchText(product, category),
        price: bestPrice(product),
        perUnit: tiers.some((tier) => tier.units_per_pack > 1),
        tiers: labels,
    };
}

const cardAction = `h-11 w-full cursor-pointer rounded-lg text-sm font-medium transition-[filter,transform] duration-150 ease-out active:scale-[0.97] ${focus}`;

const ProductGridItem = memo(function ProductGridItem({
    product,
    summary,
    reserveTiers,
    currency,
    packs,
    onSelect,
    onPacks,
    onRegisterCard,
}: {
    product: Product;
    summary: CardSummary;
    reserveTiers: boolean;
    currency: string;
    /** In the cart, over all its presentations. */
    packs: number;
    onSelect: (product: Product) => void;
    onPacks: (tier: Tier, packs: number) => void;
    onRegisterCard: (productId: number, el: HTMLLIElement | null) => void;
}) {
    const ref = useCallback((el: HTMLLIElement | null) => onRegisterCard(product.id, el), [product.id, onRegisterCard]);
    const only = product.tiers.length === 1 ? product.tiers[0] : null;

    return (
        <li ref={ref} data-product-id={product.id}>
            <BuyerProductCard
                sku={product.sku}
                name={product.name}
                stockStatus={product.stock_status}
                thumbUrl={product.thumb_url}
                tierLabels={summary.tiers}
                priceCents={summary.price}
                perUnit={summary.perUnit}
                reserveTiers={reserveTiers}
                currency={currency}
                inCart={only ? 0 : packs}
                onSelect={() => onSelect(product)}
                action={
                    only || !inStock(product) ? (
                        <PackStepper
                            size="full"
                            packs={packs}
                            min={only?.min_packs ?? 1}
                            label={product.name}
                            disabled={!inStock(product)}
                            onChange={(next) => only && onPacks(only, next)}
                        />
                    ) : (
                        <button
                            type="button"
                            onClick={() => onSelect(product)}
                            className={`${cardAction} gloss-raised text-white`}
                        >
                            Elegir<span className="sr-only"> presentación de {product.name}</span>
                        </button>
                    )
                }
            />
        </li>
    );
});

/** What one presentation costs. The pack size is left out when its name already says it. */
function TierTerms({ tier, currency }: { tier: Tier; currency: string }) {
    const pack = tier.units_per_pack > 1;
    const saysUnits = tier.label.match(/\d+/g)?.includes(String(tier.units_per_pack)) ?? false;
    return (
        <p className="mt-0.5 text-xs text-neutral-500 tabular-nums">
            {priced(tier) ? (
                <>
                    <span className="font-medium text-neutral-200">{formatMoney(tier.unit_price_cents, currency)}</span>
                    {pack && ` c/u · pack ${formatMoney(packCents(tier), currency)}`}
                </>
            ) : (
                'A cotizar'
            )}
            {pack && !saysUnits && ` · ${tier.units_per_pack} u.`}
            {tier.min_packs > 1 && ` · mín. ${tier.min_packs}`}
        </p>
    );
}

const BUYER_NAME_KEY = 'bulto.buyer_name';

// Restricted WebViews may throw on storage access.
function savedBuyerName() {
    try {
        return window.localStorage.getItem(BUYER_NAME_KEY) ?? '';
    } catch {
        return '';
    }
}

function saveBuyerName(name: string) {
    try {
        window.localStorage.setItem(BUYER_NAME_KEY, name);
    } catch {
        // The buyer types it again next time.
    }
}

function NameField({ demo, error }: { demo: boolean; error?: string }) {
    const [initial] = useState(() => (demo ? 'Ferretería San Martín' : savedBuyerName()));
    return (
        <label className="grid gap-1.5 text-xs text-neutral-400" htmlFor="buyer-name">
            Tu nombre o comercio (opcional)
            <TextInput
                id="buyer-name"
                name="buyer_name"
                maxLength={120}
                autoComplete="organization"
                placeholder="Ej.: Ferretería San Martín"
                defaultValue={initial}
                aria-invalid={error ? true : undefined}
            />
            {error && <span className="text-red-400">{error}</span>}
        </label>
    );
}

/** Closed until asked for, so the send button stays in reach on small phones. */
function NoteField({ error }: { error?: string }) {
    const [open, setOpen] = useState(false);
    if (!open) {
        return (
            <button
                type="button"
                onClick={() => setOpen(true)}
                className={`-my-2 flex h-11 cursor-pointer items-center gap-1.5 justify-self-start rounded-lg text-sm font-medium text-neutral-300 hover:text-white ${focus}`}
            >
                <Plus className="size-4" aria-hidden /> Agregar nota
            </button>
        );
    }
    return (
        <label className="grid gap-1.5 text-xs text-neutral-400" htmlFor="buyer-note">
            Nota (opcional)
            <Textarea
                id="buyer-note"
                name="buyer_note"
                autoFocus
                maxLength={1000}
                rows={2}
                className="min-h-16"
                placeholder="Horario de entrega, forma de pago…"
                aria-invalid={error ? true : undefined}
            />
            {error && <span className="text-red-400">{error}</span>}
        </label>
    );
}

function DroppedNotice() {
    return (
        <p role="status" className="gloss mb-4 rounded-xl p-4 text-sm text-neutral-200">
            Sacamos de tu pedido lo que se quedó sin stock o cambió de mínimo. Revisalo antes de enviarlo.
        </p>
    );
}

export default function Show({
    workspace,
    logo,
    link,
    currency,
    show_prices,
    locked,
    products,
    categories,
    phone_required = false,
    onDemoOrder,
}: {
    workspace: { name: string; slug: string };
    logo?: Logo | null;
    link: { token: string; title: string; scope: string };
    currency: string;
    show_prices: boolean;
    locked: boolean;
    products?: Product[];
    categories?: Category[];
    /** No WhatsApp number takes this link's orders: the rep needs a phone to answer. */
    phone_required?: boolean;
    /** Set by /demo: orders come here and nothing is tracked or sent to the server. */
    onDemoOrder?: (order: DemoOrder) => void;
}) {
    const demo = onDemoOrder !== undefined;
    const report = useCallback(
        (...event: [eventType: string, extra?: { product_id?: number; query?: string }]) => {
            if (!demo) track(link.token, ...event);
        },
        [demo, link.token],
    );
    const all = useMemo(() => products ?? [], [products]);
    const cats = useMemo(() => categories ?? [], [categories]);
    const [query, setQuery] = useState('');
    const deferredQuery = useDeferredValue(query);
    const [categoryID, setCategoryID] = useState(0);
    const {
        cart,
        lines,
        units: totalUnits,
        cents: cartCentsTotal,
        productPacks,
        dropped,
        setPacks,
        clear: clearCart,
    } = useBuyerCart<Tier, Product>(link.token, locked ? null : all);
    const [selected, setSelected] = useState<Product | null>(null);
    const [productOpen, setProductOpen] = useState(false);
    const [cartOpen, setCartOpen] = useState(false);
    const [categoriesOpen, setCategoriesOpen] = useState(false);
    const [receipt, setReceipt] = useState<Receipt | null>(null);

    // Per-product derived data, computed once per catalog instead of on every
    // keystroke/render: search text, presentations, cheapest price.
    const summaries = useMemo(() => {
        const names = new Map(cats.map((category) => [category.id, category.name]));
        return new Map(
            all.map((product) => [product.id, summarize(product, names.get(product.category_id ?? 0) ?? '', currency)]),
        );
    }, [all, cats, currency]);
    const reserveTiers = useMemo(() => [...summaries.values()].some((card) => card.tiers.length > 0), [summaries]);

    const found = useMemo(
        () => search(all, searchWords(deferredQuery), (product) => summaries.get(product.id)!.text),
        [all, deferredQuery, summaries],
    );
    const visible = useMemo(
        () => (categoryID === 0 ? found : found.filter((product) => product.category_id === categoryID)),
        [found, categoryID],
    );

    const chooseCategory = (id: number) => {
        setCategoryID(id);
        window.scrollTo(0, 0);
    };
    const changeQuery = (next: string) => {
        // A search looks at the whole catalog; the buyer can narrow it afterwards.
        if (query.trim() === '' && next.trim() !== '') setCategoryID(0);
        setQuery(next);
        window.scrollTo(0, 0);
    };

    const listRef = useRef<HTMLUListElement>(null);
    const listTopRef = useRef(0);
    const [gridMetrics, setGridMetrics] = useState(() => ({
        columns: typeof window === 'undefined' ? 4 : columnsForWidth(window.innerWidth),
        rowHeight: DEFAULT_ROW_HEIGHT,
        gap: DEFAULT_GRID_GAP,
        viewportHeight: typeof window === 'undefined' ? DEFAULT_VIEWPORT_HEIGHT : window.innerHeight,
    }));
    const metricsRef = useRef(gridMetrics);
    metricsRef.current = gridMetrics;
    const [scrollRow, setScrollRow] = useState(0);

    const hasVisibleProducts = !locked && visible.length > 0;

    useEffect(() => {
        if (!hasVisibleProducts) return;
        const el = listRef.current;
        if (!el) return;

        let rafId = 0;

        const updateScrollRow = () => {
            rafId = 0;
            const { rowHeight, gap } = metricsRef.current;
            const nextRow = computeScrollRow(window.scrollY, listTopRef.current, rowHeight, gap);
            setScrollRow((current) => (current === nextRow ? current : nextRow));
        };

        const measure = () => {
            const node = listRef.current;
            if (!node) return;
            const style = window.getComputedStyle(node);
            const trackCount = style.gridTemplateColumns.split(' ').filter(Boolean).length;
            const columns = trackCount > 0 ? trackCount : columnsForWidth(window.innerWidth);
            const parsedGap = Number.parseFloat(style.rowGap);
            const gap = Number.isFinite(parsedGap) && parsedGap >= 0 ? parsedGap : DEFAULT_GRID_GAP;
            const firstCard = node.firstElementChild as HTMLElement | null;
            const measuredHeight = firstCard ? Math.round(firstCard.getBoundingClientRect().height) : 0;
            const rowHeight = measuredHeight > 0 ? measuredHeight : metricsRef.current.rowHeight;
            const viewportHeight = window.innerHeight || DEFAULT_VIEWPORT_HEIGHT;
            listTopRef.current = node.getBoundingClientRect().top + window.scrollY;

            setGridMetrics((current) =>
                current.columns === columns &&
                current.rowHeight === rowHeight &&
                current.gap === gap &&
                current.viewportHeight === viewportHeight
                    ? current
                    : { columns, rowHeight, gap, viewportHeight },
            );
            const nextRow = computeScrollRow(window.scrollY, listTopRef.current, rowHeight, gap);
            setScrollRow((current) => (current === nextRow ? current : nextRow));
        };

        const onScroll = () => {
            if (rafId !== 0) return;
            rafId = window.requestAnimationFrame(updateScrollRow);
        };

        measure();
        const resizeObserver = new ResizeObserver(measure);
        resizeObserver.observe(el);
        window.addEventListener('scroll', onScroll, { passive: true });
        window.addEventListener('resize', measure);

        return () => {
            resizeObserver.disconnect();
            window.removeEventListener('scroll', onScroll);
            window.removeEventListener('resize', measure);
            if (rafId !== 0) window.cancelAnimationFrame(rafId);
        };
    }, [hasVisibleProducts]);

    const gridWindow = useMemo(
        () =>
            computeGridWindow({
                totalItems: visible.length,
                columns: gridMetrics.columns,
                rowHeight: gridMetrics.rowHeight,
                gap: gridMetrics.gap,
                scrollRow,
                viewportHeight: gridMetrics.viewportHeight,
            }),
        [visible.length, gridMetrics, scrollRow],
    );

    const windowedProducts = useMemo(
        () => visible.slice(gridWindow.startIndex, gridWindow.endIndex),
        [visible, gridWindow.startIndex, gridWindow.endIndex],
    );

    // Counts follow the search; categories without results leave the row.
    const categoryOptions = useMemo((): CategoryOption[] => {
        const counts = new Map<number, number>();
        for (const { category_id: id } of found) {
            if (id !== null) counts.set(id, (counts.get(id) ?? 0) + 1);
        }
        return [
            { id: 0, name: 'Todos', count: found.length },
            ...cats
                .map((category) => ({ ...category, count: counts.get(category.id) ?? 0 }))
                .filter((category) => category.count > 0 || category.id === categoryID),
        ];
    }, [found, cats, categoryID]);
    const many = manyCategories(cats.length);

    const total = show_prices ? formatMoney(cartCentsTotal, currency, false) : 'A cotizar';

    const openProduct = useCallback((product: Product) => {
        setSelected(product);
        setProductOpen(true);
    }, []);
    const closeProduct = useCallback(() => setProductOpen(false), []);
    const closeCart = useCallback(() => setCartOpen(false), []);
    const closeCategories = useCallback(() => setCategoriesOpen(false), []);

    const seenViews = useRef(new Set<number>());
    const viewObserverRef = useRef<IntersectionObserver | null>(null);
    const observedCardsRef = useRef<Map<number, HTMLLIElement>>(new Map());
    // Packs per product before the last cart change, so the first add of
    // a product fires one add_to_cart beacon (the server deduplicates
    // per session and product on top of this).
    const cartProductsRef = useRef<Map<number, number>>(new Map());

    const registerCard = useCallback((productId: number, el: HTMLLIElement | null) => {
        const observer = viewObserverRef.current;
        if (el === null) {
            const prev = observedCardsRef.current.get(productId);
            if (prev) {
                observer?.unobserve(prev);
                observedCardsRef.current.delete(productId);
            }
            return;
        }
        if (seenViews.current.has(productId)) return;
        const prev = observedCardsRef.current.get(productId);
        if (prev === el) return;
        if (prev) observer?.unobserve(prev);
        observedCardsRef.current.set(productId, el);
        observer?.observe(el);
    }, []);

    useEffect(() => {
        report('link_open');
    }, [report]);

    useEffect(() => {
        if (locked) return;
        const observer = new IntersectionObserver(
            (entries) => {
                for (const entry of entries) {
                    if (!entry.isIntersecting) continue;
                    const id = Number((entry.target as HTMLElement).dataset.productId);
                    if (!id || seenViews.current.has(id)) continue;
                    seenViews.current.add(id);
                    observer.unobserve(entry.target);
                    observedCardsRef.current.delete(id);
                    report('product_view', { product_id: id });
                }
            },
            { threshold: 0.25 },
        );
        viewObserverRef.current = observer;
        for (const [id, el] of observedCardsRef.current) {
            if (seenViews.current.has(id)) {
                observedCardsRef.current.delete(id);
            } else {
                observer.observe(el);
            }
        }
        return () => {
            observer.disconnect();
            viewObserverRef.current = null;
        };
    }, [report, locked]);

    useEffect(() => {
        if (locked) return;
        const term = query.trim();
        if (term.length < 2) return;
        const timer = setTimeout(() => report('search', { query: term }), 600);
        return () => clearTimeout(timer);
    }, [report, locked, query]);

    useEffect(() => {
        if (locked) return;
        const previous = cartProductsRef.current;
        for (const [productID, packs] of productPacks) {
            if (packs > 0 && !((previous.get(productID) ?? 0) > 0)) {
                report('add_to_cart', { product_id: productID });
            }
        }
        cartProductsRef.current = productPacks;
    }, [report, locked, productPacks]);

    return (
        <div className="min-h-dvh bg-neutral-950 pb-28 text-neutral-100" lang="es-AR">
            <header className="sticky top-0 z-20 border-b border-neutral-600/20 bg-neutral-950/85 backdrop-blur-xl">
                <div className="mx-auto grid max-w-6xl grid-cols-1 gap-3 px-4 pt-[calc(1rem+env(safe-area-inset-top))] pb-3">
                    <div className="flex items-center gap-3">
                        <CompanyMark name={workspace.name} logo={logo} />
                        <div className="min-w-0 flex-1">
                            <p className="truncate text-sm font-semibold text-white">{workspace.name}</p>
                            <p className="truncate text-xs text-neutral-500">{link.title}</p>
                        </div>
                    </div>
                    {!locked && all.length > 0 && (
                        <>
                            <label className="gloss-inset flex h-10 items-center gap-2 rounded-lg px-3 text-neutral-500 transition focus-within:shadow-[inset_0_0_0_1px_var(--color-emerald-400)]">
                                <Search className="size-4 shrink-0" aria-hidden />
                                <input
                                    type="search"
                                    inputMode="search"
                                    aria-label="Buscar por nombre o SKU"
                                    placeholder="Buscar por nombre o SKU…"
                                    value={query}
                                    onChange={(event) => changeQuery(event.target.value)}
                                    className="min-w-0 flex-1 bg-transparent text-base text-neutral-100 placeholder:text-neutral-500 focus:outline-none sm:text-sm"
                                />
                            </label>
                            {cats.length > 0 && (
                                <CategoryBar
                                    options={categoryOptions}
                                    selected={categoryID}
                                    onSelect={chooseCategory}
                                    onOpenAll={many ? () => setCategoriesOpen(true) : undefined}
                                />
                            )}
                        </>
                    )}
                </div>
            </header>

            <main className="mx-auto max-w-6xl px-4 pt-4">
                {locked ? (
                    <Form
                        action={`/c/${link.token}/unlock`}
                        method="post"
                        className="gloss mx-auto mt-8 grid max-w-sm gap-3 rounded-xl p-5"
                    >
                        {({ errors, processing }) => (
                            <>
                                <h1 className="text-lg font-semibold text-white">Catálogo protegido</h1>
                                <p className="text-sm text-neutral-400">
                                    Ingresá el PIN que te compartió tu vendedor para ver productos y precios.
                                </p>
                                <label htmlFor="pin" className="mt-1 text-xs text-neutral-400">
                                    PIN
                                </label>
                                <TextInput
                                    id="pin"
                                    name="pin"
                                    type="password"
                                    inputMode="numeric"
                                    required
                                    maxLength={72}
                                    autoComplete="current-password"
                                    aria-invalid={errors.pin ? true : undefined}
                                />
                                {errors.pin && <p className="text-sm text-red-400">{errors.pin}</p>}
                                <Button type="submit" variant="primary" loading={processing} className="mt-1 h-10">
                                    Ver catálogo
                                </Button>
                            </>
                        )}
                    </Form>
                ) : (
                    <>
                        <h1 className="sr-only">{link.title}</h1>
                        {receipt && (
                            <div role="status" className="gloss mb-4 flex items-start gap-3 rounded-xl p-4">
                                <span className="grid size-8 shrink-0 place-items-center rounded-full bg-emerald-400/15 text-emerald-400">
                                    <Check className="size-4" />
                                </span>
                                <div className="grid gap-2 text-sm">
                                    <p className="font-medium text-white">¡Pedido #{receipt.id} registrado!</p>
                                    {receipt.whatsapp_url ? (
                                        <>
                                            <p className="text-neutral-400">
                                                Abrilo en WhatsApp para enviarlo a tu vendedor.
                                            </p>
                                            <a
                                                href={receipt.whatsapp_url}
                                                target="_blank"
                                                rel="noreferrer"
                                                className={`inline-flex h-9 w-fit items-center gap-2 rounded-lg bg-emerald-400 px-3 font-medium text-neutral-950 ${focus}`}
                                            >
                                                <WhatsAppIcon /> Enviar por WhatsApp
                                            </a>
                                        </>
                                    ) : (
                                        <p className="text-neutral-400">
                                            Lo guardamos para tu vendedor; WhatsApp no está disponible desde este
                                            catálogo.
                                        </p>
                                    )}
                                </div>
                            </div>
                        )}
                        {dropped && <DroppedNotice />}
                        {all.length === 0 ? (
                            <p className="py-16 text-center text-sm text-neutral-500">
                                Este catálogo todavía no tiene productos disponibles.
                            </p>
                        ) : (
                            <div className={many ? 'lg:grid lg:grid-cols-[14rem_minmax(0,1fr)] lg:gap-6' : undefined}>
                                {many && (
                                    <CategoryColumn
                                        options={categoryOptions}
                                        selected={categoryID}
                                        onSelect={chooseCategory}
                                    />
                                )}
                                {visible.length === 0 ? (
                                    <div className="grid justify-items-center gap-4 py-16 text-center text-sm text-neutral-500">
                                        <p>
                                            {found.length > 0
                                                ? 'No hay resultados en esta categoría.'
                                                : 'Sin resultados para tu búsqueda.'}
                                        </p>
                                        {found.length > 0 && (
                                            <button
                                                type="button"
                                                onClick={() => chooseCategory(0)}
                                                className={`gloss-light h-11 cursor-pointer rounded-lg px-4 font-medium text-neutral-950 ${focus}`}
                                            >
                                                Buscar en todo el catálogo ({found.length})
                                            </button>
                                        )}
                                    </div>
                                ) : (
                                    <ul
                                        ref={listRef}
                                        style={
                                            gridWindow.paddingTop > 0 || gridWindow.paddingBottom > 0
                                                ? {
                                                      paddingTop: gridWindow.paddingTop,
                                                      paddingBottom: gridWindow.paddingBottom,
                                                  }
                                                : undefined
                                        }
                                        className="grid grid-cols-2 gap-3 self-start sm:grid-cols-3 lg:grid-cols-4"
                                    >
                                        {windowedProducts.map((product) => (
                                            <ProductGridItem
                                                key={product.id}
                                                product={product}
                                                summary={summaries.get(product.id)!}
                                                reserveTiers={reserveTiers}
                                                currency={currency}
                                                packs={productPacks.get(product.id) ?? 0}
                                                onSelect={openProduct}
                                                onPacks={setPacks}
                                                onRegisterCard={registerCard}
                                            />
                                        ))}
                                    </ul>
                                )}
                            </div>
                        )}
                    </>
                )}
            </main>

            <footer className="mx-auto max-w-6xl px-4 pt-12 text-center text-xs text-neutral-500">
                Hecho con Bulto ·{' '}
                <a
                    href={`/?ref=${encodeURIComponent(workspace.slug)}`}
                    target="_blank"
                    rel="noopener"
                    className={`rounded font-medium text-neutral-300 underline underline-offset-4 hover:text-white ${focus}`}
                >
                    Creá el tuyo
                </a>
            </footer>

            {!locked && many && (
                <CategorySheet
                    open={categoriesOpen}
                    onClose={closeCategories}
                    options={categoryOptions}
                    selected={categoryID}
                    onSelect={chooseCategory}
                />
            )}

            {!locked && (
                <Sheet open={productOpen} onClose={closeProduct} label={selected?.name ?? 'Producto'}>
                    {selected && (
                        <div className="grid gap-4 p-5 pt-3">
                            <div className="flex items-start gap-4">
                                <ZoomablePhoto
                                    src={selected.thumb_url}
                                    name={selected.name}
                                    className="size-24 shrink-0 rounded-xl sm:size-28"
                                />
                                <div className="min-w-0 flex-1 pt-1">
                                    <p className="font-mono text-[11px] text-neutral-500">{selected.sku}</p>
                                    <h2 className="mt-0.5 text-lg leading-6 font-semibold text-white">
                                        {selected.name}
                                    </h2>
                                    {selected.description && (
                                        <p className="mt-1 text-sm text-neutral-400">{selected.description}</p>
                                    )}
                                    <div className="mt-2">
                                        <StockTag status={selected.stock_status} />
                                    </div>
                                </div>
                                <div className="-mt-1 -mr-2">
                                    <CloseButton onClick={closeProduct} />
                                </div>
                            </div>
                            <ul className="grid gap-2">
                                {selected.tiers.map((tier) => {
                                    const off = savings(selected, tier);
                                    return (
                                        <li key={tier.id} className="gloss flex items-center gap-3 rounded-xl p-3">
                                            <div className="min-w-0 flex-1">
                                                <p className="flex flex-wrap items-center gap-2 text-sm font-medium text-white">
                                                    {tier.label}
                                                    {off > 0 && (
                                                        <span className="rounded bg-emerald-400/15 px-1.5 py-0.5 text-[11px] font-medium text-emerald-400">
                                                            −{off}%
                                                        </span>
                                                    )}
                                                </p>
                                                <TierTerms tier={tier} currency={currency} />
                                            </div>
                                            <PackStepper
                                                packs={cart[tier.id] ?? 0}
                                                min={tier.min_packs}
                                                label={tier.label}
                                                disabled={!inStock(selected)}
                                                onChange={(packs) => setPacks(tier, packs)}
                                            />
                                        </li>
                                    );
                                })}
                            </ul>
                            <button
                                type="button"
                                onClick={closeProduct}
                                className={`gloss-raised h-11 cursor-pointer rounded-xl text-sm font-medium text-white transition-transform duration-150 ease-out active:scale-[0.98] ${focus}`}
                            >
                                Listo
                            </button>
                        </div>
                    )}
                </Sheet>
            )}

            {!locked && lines.length > 0 && !cartOpen && (
                <div className="pointer-events-none fixed inset-x-0 bottom-0 z-30 px-4 pb-[max(1rem,env(safe-area-inset-bottom))]">
                    <button
                        type="button"
                        onClick={() => {
                            setProductOpen(false);
                            setCartOpen(true);
                        }}
                        className={`cart-rise gloss-light pointer-events-auto mx-auto flex h-14 w-full max-w-md cursor-pointer items-center justify-between gap-3 rounded-xl px-4 text-neutral-950 transition-transform duration-150 ease-out active:scale-[0.98] ${focus}`}
                    >
                        <span className="flex items-center gap-2.5">
                            <span className="grid h-6 min-w-6 place-items-center rounded-md bg-neutral-950 px-1.5 font-mono text-xs text-white tabular-nums">
                                {lines.length}
                            </span>
                            <span className="text-sm font-medium">Ver pedido · {totalUnits} u.</span>
                        </span>
                        <span className="font-semibold tabular-nums">{total}</span>
                    </button>
                </div>
            )}

            {!locked && (
                <Sheet open={cartOpen} onClose={closeCart} label="Tu pedido">
                    <div className="flex items-center justify-between px-5 pt-4 pb-2">
                        <h2 className="text-base font-semibold text-white">Tu pedido</h2>
                        <CloseButton onClick={closeCart} />
                    </div>
                    {dropped && (
                        <div className="px-5 pt-2">
                            <DroppedNotice />
                        </div>
                    )}
                    {lines.length === 0 ? (
                        <p className="px-5 pt-6 pb-10 text-center text-sm text-neutral-500">
                            Todavía no agregaste productos.
                        </p>
                    ) : (
                        <Form
                            action={`/c/${link.token}/quotes`}
                            method="post"
                            className="grid grid-cols-1 gap-4 px-5 pb-5"
                            options={{ preserveState: true }}
                            transform={(values) => ({
                                buyer_name: values.buyer_name,
                                buyer_phone: values.buyer_phone ?? '',
                                buyer_note: values.buyer_note || null,
                                items: lines.map((line) => ({ tier_id: line.tier.id, packs: line.packs })),
                            })}
                            onBefore={(visit) => {
                                const { buyer_name, buyer_note } = visit.data as Record<string, string | null>;
                                if (!onDemoOrder) {
                                    saveBuyerName(buyer_name?.trim() ?? '');
                                    return;
                                }
                                onDemoOrder({ buyerName: buyer_name ?? '', buyerNote: buyer_note ?? '', lines });
                                clearCart();
                                setCartOpen(false);
                                return false;
                            }}
                            onSuccess={(page) => {
                                const flashed = (page.flash ?? {}) as { quote?: Receipt };
                                clearCart();
                                setCartOpen(false);
                                if (flashed.quote?.whatsapp_url) {
                                    // Navigate this tab: async window.open is popup-blocked on mobile.
                                    window.location.href = flashed.quote.whatsapp_url;
                                    return;
                                }
                                if (flashed.quote) {
                                    setReceipt(flashed.quote);
                                }
                            }}
                        >
                            {({ errors, processing }) => (
                                <>
                                    <ul className="divide-y divide-neutral-600/20">
                                        {lines.map(({ product, tier, packs }) => (
                                            <li key={tier.id} className="flex items-center gap-3 py-3">
                                                <ProductImage
                                                    src={product.thumb_url}
                                                    className="size-11 shrink-0 rounded-lg"
                                                />
                                                <div className="min-w-0 flex-1">
                                                    <p className="truncate text-sm font-medium text-white">
                                                        {product.name}
                                                    </p>
                                                    <p className="text-xs text-neutral-500">
                                                        {packs} × {tier.label}
                                                        {tier.units_per_pack > 1 &&
                                                            ` = ${packs * tier.units_per_pack} u.`}
                                                    </p>
                                                </div>
                                                <div className="grid justify-items-end gap-1.5">
                                                    <span className="text-sm font-medium text-white tabular-nums">
                                                        {tier.hidden
                                                            ? 'A cotizar'
                                                            : formatMoney(packCents(tier) * BigInt(packs), currency)}
                                                    </span>
                                                    <PackStepper
                                                        size="sm"
                                                        packs={packs}
                                                        min={tier.min_packs}
                                                        label={tier.label}
                                                        onChange={(next) => setPacks(tier, next)}
                                                    />
                                                </div>
                                            </li>
                                        ))}
                                    </ul>
                                    <div className="gloss flex items-baseline justify-between rounded-xl px-4 py-3">
                                        <span className="text-sm text-neutral-400">Total · {totalUnits} u.</span>
                                        <span className="text-xl font-semibold text-white tabular-nums">{total}</span>
                                    </div>
                                    <NameField demo={demo} error={errors.buyer_name} />
                                    {phone_required && (
                                        <label className="grid gap-1.5 text-xs text-neutral-400" htmlFor="buyer-phone">
                                            Teléfono de contacto
                                            <TextInput
                                                id="buyer-phone"
                                                name="buyer_phone"
                                                type="tel"
                                                required
                                                maxLength={40}
                                                autoComplete="tel"
                                                placeholder="11 5555-5555"
                                                aria-invalid={errors.buyer_phone ? true : undefined}
                                            />
                                            {errors.buyer_phone && (
                                                <span className="text-red-400">{errors.buyer_phone}</span>
                                            )}
                                        </label>
                                    )}
                                    <NoteField error={errors.buyer_note} />
                                    {Object.entries(errors)
                                        .filter(([field]) => field === 'items' || field.startsWith('items.'))
                                        .flatMap(([field, message]) =>
                                            (Array.isArray(message) ? message : [message]).map((text) => (
                                                <p
                                                    key={`${field}:${String(text)}`}
                                                    className="text-sm text-red-400"
                                                    role="alert"
                                                >
                                                    {String(text)}
                                                </p>
                                            )),
                                        )}
                                    <button
                                        type="submit"
                                        disabled={processing}
                                        className={`flex h-12 cursor-pointer items-center justify-center gap-2 rounded-xl bg-emerald-400 px-4 text-[15px] font-semibold text-neutral-950 shadow-[inset_0_1px_0_rgb(255_255_255/0.3),0_1px_2px_rgb(0_0_0/0.3)] transition-[filter,transform] duration-150 ease-out hover:brightness-105 active:scale-[0.98] disabled:cursor-default disabled:opacity-60 ${focus}`}
                                    >
                                        {!phone_required && <WhatsAppIcon className="size-5 shrink-0" />}
                                        <span className="truncate">
                                            {demo
                                                ? 'Ver el mensaje de WhatsApp'
                                                : phone_required
                                                  ? 'Enviar pedido'
                                                  : `Enviar pedido a ${workspace.name}`}
                                        </span>
                                    </button>
                                    <p className="-mt-1 text-center text-xs text-neutral-500">
                                        {demo
                                            ? 'Es un ejemplo: no se guarda ni se envía nada.'
                                            : phone_required
                                              ? 'Guardamos tu pedido y tu vendedor te contacta a ese teléfono.'
                                              : 'Se abre tu WhatsApp con el pedido escrito. Solo tocá enviar.'}
                                    </p>
                                </>
                            )}
                        </Form>
                    )}
                </Sheet>
            )}
        </div>
    );
}
