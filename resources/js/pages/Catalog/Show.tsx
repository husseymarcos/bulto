import { ThemePicker } from '../../components/ThemePicker';
import { Form } from '@inertiajs/react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { formatMoney } from '../../lib/money';

type Tier = {
    id: number;
    label: string;
    units_per_pack: number;
    min_packs: number;
    unit_price_cents: string | number | null;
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

const stockLabels: Record<string, string> = {
    in_stock: 'En stock',
    low_stock: 'Poco stock',
    out_of_stock: 'Sin stock',
};

function normalize(value: string) {
    return value
        .normalize('NFD')
        .replace(/[\u0300-\u036f]/g, '')
        .toLowerCase();
}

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

function cents(value: string | number | null | undefined): bigint {
    if (value === null || value === undefined) return 0n;
    return BigInt(String(value));
}

export default function Show({
    workspace,
    link,
    currency,
    show_prices,
    locked,
    products,
    categories,
}: {
    workspace: { id: number; name: string };
    link: { token: string; title: string; scope: string };
    price_list: { currency: string; show_prices: boolean };
    currency: string;
    show_prices: boolean;
    locked: boolean;
    products?: Product[];
    categories?: Category[];
}) {
    const all = products ?? [];
    const cats = categories ?? [];
    const [query, setQuery] = useState('');
    const [categoryID, setCategoryID] = useState(0);
    const [cart, setCart] = useState<Record<number, number>>({});
    const [drawerOpen, setDrawerOpen] = useState(false);
    const [receipt, setReceipt] = useState<Receipt | null>(null);

    const visible = useMemo(() => {
        const needle = normalize(query.trim());
        return all.filter((product) => {
            if (categoryID !== 0 && product.category_id !== categoryID) return false;
            if (needle === '') return true;
            return normalize(`${product.sku} ${product.name}`).includes(needle);
        });
    }, [all, categoryID, query]);

    type CartLine = { product: Product; tier: Tier; packs: number };
    const lines: CartLine[] = useMemo(() => {
        const out: CartLine[] = [];
        for (const product of all) {
            for (const tier of product.tiers) {
                const packs = cart[tier.id] ?? 0;
                if (packs > 0) out.push({ product, tier, packs });
            }
        }
        return out;
    }, [all, cart]);

    const cartCount = lines.length;
    const totalUnits = lines.reduce((sum, line) => sum + line.packs * line.tier.units_per_pack, 0);
    const totalCents = lines.reduce((sum, line) => {
        if (line.tier.hidden) return sum;
        return sum + cents(line.tier.unit_price_cents) * BigInt(line.tier.units_per_pack) * BigInt(line.packs);
    }, 0n);

    const setPacks = (tier: Tier, packs: number) =>
        setCart((current) => {
            const next = { ...current };
            if (packs < tier.min_packs) {
                delete next[tier.id];
            } else {
                next[tier.id] = packs;
            }
            return next;
        });

    const lineTotal = (tier: Tier, packs: number) =>
        cents(tier.unit_price_cents) * BigInt(tier.units_per_pack) * BigInt(packs);

    const seenViews = useRef(new Set<number>());

    useEffect(() => {
        track(link.token, 'link_open');
    }, [link.token]);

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
                    track(link.token, 'product_view', { product_id: id });
                }
            },
            { threshold: 0.25 },
        );
        document.querySelectorAll<HTMLElement>('[data-product-id]').forEach((el) => observer.observe(el));
        return () => observer.disconnect();
        // Refresh whenever the visible set changes: search and category
        // filters unmount cards, and remounted cards are new elements the
        // previous observer never saw. seenViews prevents recounting.
    }, [link.token, locked, visible]);

    useEffect(() => {
        if (locked) return;
        const term = query.trim();
        if (term.length < 2) return;
        const timer = setTimeout(() => track(link.token, 'search', { query: term }), 600);
        return () => clearTimeout(timer);
    }, [link.token, locked, query]);

    return (
        <div className="buyer-shell" lang="es-AR">
            <header className="buyer-header">
                <div className="absolute top-3 right-3">
                    <ThemePicker compact />
                </div>
                <strong>{workspace.name}</strong>
                <span>{link.title}</span>
            </header>
            <main className={cartCount > 0 && !drawerOpen ? 'buyer-main buyer-main-cart' : 'buyer-main'}>
                {locked ? (
                    <Form action={`/c/${link.token}/unlock`} method="post" className="buyer-unlock">
                        {({ errors, processing }) => (
                            <>
                                <h1>Catálogo protegido</h1>
                                <p>Ingresá el PIN que te compartió tu vendedor para ver productos y precios.</p>
                                <label htmlFor="pin">PIN</label>
                                <input
                                    id="pin"
                                    name="pin"
                                    type="password"
                                    inputMode="numeric"
                                    required
                                    maxLength={72}
                                    autoComplete="current-password"
                                    aria-invalid={errors.pin ? true : undefined}
                                />
                                {errors.pin && <p className="buyer-error">{errors.pin}</p>}
                                <button type="submit" disabled={processing}>
                                    Ver catálogo
                                </button>
                            </>
                        )}
                    </Form>
                ) : (
                    <>
                        <h1 className="buyer-title">{link.title}</h1>
                        {receipt && (
                            <div className="buyer-receipt" role="status">
                                {receipt.whatsapp_url ? (
                                    <>
                                        <p>
                                            ¡Pedido #{receipt.id} registrado! Abrilo en WhatsApp para enviarlo a tu
                                            vendedor.
                                        </p>
                                        <a href={receipt.whatsapp_url} target="_blank" rel="noreferrer">
                                            Enviar por WhatsApp
                                        </a>
                                    </>
                                ) : (
                                    <p>
                                        ¡Pedido #{receipt.id} registrado! Lo guardamos para tu vendedor; WhatsApp no
                                        está disponible desde este catálogo.
                                    </p>
                                )}
                            </div>
                        )}
                        {all.length === 0 ? (
                            <p className="buyer-empty">Este catálogo todavía no tiene productos disponibles.</p>
                        ) : (
                            <>
                                <div className="buyer-tools">
                                    <label className="buyer-search">
                                        <span className="buyer-visually-hidden">Buscar por nombre o SKU</span>
                                        <input
                                            type="search"
                                            inputMode="search"
                                            placeholder="Buscar por nombre o SKU…"
                                            value={query}
                                            onChange={(event) => setQuery(event.target.value)}
                                        />
                                    </label>
                                    {cats.length > 0 && (
                                        <div className="buyer-chips" role="group" aria-label="Categorías">
                                            <button
                                                type="button"
                                                aria-pressed={categoryID === 0}
                                                onClick={() => setCategoryID(0)}
                                            >
                                                Todos
                                            </button>
                                            {cats.map((category) => (
                                                <button
                                                    key={category.id}
                                                    type="button"
                                                    aria-pressed={categoryID === category.id}
                                                    onClick={() => setCategoryID(category.id)}
                                                >
                                                    {category.name}
                                                </button>
                                            ))}
                                        </div>
                                    )}
                                </div>
                                {visible.length === 0 ? (
                                    <p className="buyer-empty">Sin resultados para tu búsqueda.</p>
                                ) : (
                                    <ul className="buyer-products">
                                        {visible.map((product) => (
                                            <li key={product.id} className="buyer-product" data-product-id={product.id}>
                                                {product.thumb_url && (
                                                    <img src={product.thumb_url} alt="" loading="lazy" />
                                                )}
                                                <div className="buyer-product-body">
                                                    <strong>{product.name}</strong>
                                                    <small>
                                                        {product.sku}{' '}
                                                        <span
                                                            className={`buyer-badge buyer-badge-${product.stock_status}`}
                                                        >
                                                            {stockLabels[product.stock_status] ?? product.stock_status}
                                                        </span>
                                                    </small>
                                                    {product.description && <p>{product.description}</p>}
                                                    <ul className="buyer-tiers">
                                                        {product.tiers.map((tier) => {
                                                            const packs = cart[tier.id] ?? 0;
                                                            const soldOut = product.stock_status === 'out_of_stock';
                                                            return (
                                                                <li key={tier.id}>
                                                                    <span className="buyer-tier-info">
                                                                        <span>
                                                                            {tier.label} · {tier.units_per_pack} u.
                                                                            {tier.min_packs > 1
                                                                                ? ` · mín. ${tier.min_packs}`
                                                                                : ''}
                                                                        </span>
                                                                        <strong>
                                                                            {formatMoney(
                                                                                tier.unit_price_cents,
                                                                                currency,
                                                                                tier.hidden,
                                                                            )}
                                                                            {!tier.hidden && tier.units_per_pack > 1
                                                                                ? ` c/u · pack ${formatMoney(
                                                                                      cents(tier.unit_price_cents) *
                                                                                          BigInt(tier.units_per_pack),
                                                                                      currency,
                                                                                      false,
                                                                                  )}`
                                                                                : ''}
                                                                        </strong>
                                                                    </span>
                                                                    {packs === 0 ? (
                                                                        <button
                                                                            type="button"
                                                                            className="buyer-add"
                                                                            disabled={soldOut}
                                                                            onClick={() =>
                                                                                setPacks(tier, tier.min_packs)
                                                                            }
                                                                        >
                                                                            Agregar
                                                                        </button>
                                                                    ) : (
                                                                        <span className="buyer-stepper">
                                                                            <button
                                                                                type="button"
                                                                                aria-label={`Quitar una presentación de ${tier.label}`}
                                                                                onClick={() =>
                                                                                    setPacks(tier, packs - 1)
                                                                                }
                                                                            >
                                                                                −
                                                                            </button>
                                                                            <span
                                                                                aria-label={`${packs} packs de ${tier.label}`}
                                                                            >
                                                                                {packs}
                                                                            </span>
                                                                            <button
                                                                                type="button"
                                                                                aria-label={`Agregar una presentación de ${tier.label}`}
                                                                                onClick={() =>
                                                                                    setPacks(tier, packs + 1)
                                                                                }
                                                                            >
                                                                                +
                                                                            </button>
                                                                        </span>
                                                                    )}
                                                                </li>
                                                            );
                                                        })}
                                                    </ul>
                                                </div>
                                            </li>
                                        ))}
                                    </ul>
                                )}
                            </>
                        )}
                    </>
                )}
            </main>
            {!locked && cartCount > 0 && !drawerOpen && (
                <button type="button" className="buyer-cartbar" onClick={() => setDrawerOpen(true)}>
                    Ver pedido ({cartCount}) · {totalUnits} u. ·{' '}
                    {show_prices ? formatMoney(totalCents, currency, false) : 'A cotizar'}
                </button>
            )}
            {!locked && drawerOpen && (
                <div className="buyer-drawer-wrap" role="dialog" aria-modal="true" aria-label="Tu pedido">
                    <div className="buyer-drawer">
                        <div className="buyer-drawer-head">
                            <h2>Tu pedido</h2>
                            <button type="button" onClick={() => setDrawerOpen(false)}>
                                Cerrar
                            </button>
                        </div>
                        {lines.length === 0 ? (
                            <p className="buyer-empty">Todavía no agregaste productos.</p>
                        ) : (
                            <Form
                                action={`/c/${link.token}/quotes`}
                                method="post"
                                options={{ preserveState: true }}
                                transform={(values) => ({
                                    buyer_name: values.buyer_name,
                                    buyer_phone: values.buyer_phone,
                                    buyer_note: values.buyer_note || null,
                                    items: lines.map((line) => ({ tier_id: line.tier.id, packs: line.packs })),
                                })}
                                onSuccess={(page) => {
                                    const flashed = (page.flash ?? {}) as { quote?: Receipt };
                                    setCart({});
                                    setDrawerOpen(false);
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
                                        <ul className="buyer-cart-lines">
                                            {lines.map(({ product, tier, packs }) => (
                                                <li key={tier.id}>
                                                    <div>
                                                        <strong>{product.name}</strong>
                                                        <small>
                                                            {packs} × {tier.label} = {packs * tier.units_per_pack} u.
                                                        </small>
                                                    </div>
                                                    <span className="buyer-stepper">
                                                        <button
                                                            type="button"
                                                            aria-label={`Quitar una presentación de ${tier.label}`}
                                                            onClick={() => setPacks(tier, packs - 1)}
                                                        >
                                                            −
                                                        </button>
                                                        <span>{packs}</span>
                                                        <button
                                                            type="button"
                                                            aria-label={`Agregar una presentación de ${tier.label}`}
                                                            onClick={() => setPacks(tier, packs + 1)}
                                                        >
                                                            +
                                                        </button>
                                                    </span>
                                                    <strong>
                                                        {tier.hidden
                                                            ? 'A cotizar'
                                                            : formatMoney(lineTotal(tier, packs), currency, false)}
                                                    </strong>
                                                </li>
                                            ))}
                                        </ul>
                                        <p className="buyer-cart-total">
                                            Total ({totalUnits} u.):{' '}
                                            <strong>
                                                {show_prices ? formatMoney(totalCents, currency, false) : 'A cotizar'}
                                            </strong>
                                        </p>
                                        <label className="buyer-field" htmlFor="buyer-name">
                                            Tu nombre o comercio
                                        </label>
                                        <input
                                            id="buyer-name"
                                            name="buyer_name"
                                            required
                                            maxLength={120}
                                            autoComplete="organization"
                                            aria-invalid={errors.buyer_name ? true : undefined}
                                        />
                                        {errors.buyer_name && <p className="buyer-error">{errors.buyer_name}</p>}
                                        <label className="buyer-field" htmlFor="buyer-phone">
                                            Teléfono de contacto
                                        </label>
                                        <input
                                            id="buyer-phone"
                                            name="buyer_phone"
                                            type="tel"
                                            required
                                            minLength={6}
                                            maxLength={40}
                                            autoComplete="tel"
                                            aria-invalid={errors.buyer_phone ? true : undefined}
                                        />
                                        {errors.buyer_phone && <p className="buyer-error">{errors.buyer_phone}</p>}
                                        <label className="buyer-field" htmlFor="buyer-note">
                                            Nota (opcional)
                                        </label>
                                        <textarea
                                            id="buyer-note"
                                            name="buyer_note"
                                            maxLength={1000}
                                            rows={2}
                                            aria-invalid={errors.buyer_note ? true : undefined}
                                        />
                                        {errors.buyer_note && <p className="buyer-error">{errors.buyer_note}</p>}
                                        {Object.entries(errors)
                                            .filter(([field]) => field === 'items' || field.startsWith('items.'))
                                            .flatMap(([field, message]) =>
                                                (Array.isArray(message) ? message : [message]).map((text) => (
                                                    <p
                                                        key={`${field}:${String(text)}`}
                                                        className="buyer-error"
                                                        role="alert"
                                                    >
                                                        {String(text)}
                                                    </p>
                                                )),
                                            )}
                                        <button
                                            type="submit"
                                            className="buyer-submit"
                                            disabled={processing || lines.length === 0}
                                        >
                                            Enviar pedido por WhatsApp
                                        </button>
                                        <p className="buyer-hint">
                                            Guardamos tu pedido y lo abrimos en WhatsApp para tu vendedor.
                                        </p>
                                    </>
                                )}
                            </Form>
                        )}
                    </div>
                </div>
            )}
        </div>
    );
}
