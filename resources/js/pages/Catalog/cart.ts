// The buyer's cart on a share link (/c/{token}): kept on the phone for a week
// since the last visit, across reloads and PIN prompts, and priced line by line.
//
// The tier index holds entries only for tiers the cart names — restored
// from storage or added with setPacks — never one entry per catalog tier:
// ensureTierEntries collects them in a single catalog pass that parses no
// prices except theirs. deriveCart then costs O(cart) per cart change.
// Line order matches the old full scan: catalog order (product, then
// tier), via the seq ensureTierEntries stamps from that same pass.

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

/** Packs per tier ID. */
export type Cart = Record<number, number>;

type CartStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

export type TierLike = {
    id: number;
    units_per_pack: number;
    min_packs: number;
    unit_price_cents: string | number | null;
    /** Set when the whole pack has a closed price; the unit price is then rounded. */
    pack_price_cents?: string | number | null;
    hidden: boolean;
};

export type ProductLike<Tier extends TierLike> = {
    id: number;
    stock_status: string;
    tiers: Tier[];
};

export type TierIndexEntry<Product, Tier> = {
    product: Product;
    tier: Tier;
    seq: number;
    packCents: bigint;
};

export type TierIndex<Product, Tier> = Map<number, TierIndexEntry<Product, Tier>>;

export type CartLine<Product, Tier> = {
    product: Product;
    tier: Tier;
    packs: number;
    packCents: bigint;
};

export type CartDerivation<Product, Tier> = {
    lines: CartLine<Product, Tier>[];
    units: number;
    cents: bigint;
    /** Packs per product in catalog order, sparse: only products with at least one pack appear. */
    productPacks: Map<number, number>;
};

export function cents(value: string | number | null | undefined): bigint {
    if (value === null || value === undefined) return 0n;
    return BigInt(String(value));
}

export const packCents = (tier: Pick<TierLike, 'unit_price_cents' | 'pack_price_cents' | 'units_per_pack'>): bigint =>
    tier.pack_price_cents != null
        ? cents(tier.pack_price_cents)
        : cents(tier.unit_price_cents) * BigInt(tier.units_per_pack);

/** Whether buyers see a price for the tier; otherwise the rep quotes it. */
export const priced = (tier: TierLike) => !tier.hidden && tier.unit_price_cents !== null;

/** The lowest unit price a product shows, or null when it has none. */
export function bestPrice(product: ProductLike<TierLike>): string | number | null {
    let best: string | number | null = null;
    for (const tier of product.tiers) {
        if (priced(tier) && (best === null || cents(tier.unit_price_cents) < cents(best))) best = tier.unit_price_cents;
    }
    return best;
}

/** How many different unit prices the product shows. Past one, its best price is only a "desde". */
export function countPrices(product: ProductLike<TierLike>): number {
    return new Set(product.tiers.filter(priced).map((tier) => String(tier.unit_price_cents))).size;
}

/** Percent saved per unit against the product's smallest presentation. */
export function savings<Tier extends TierLike>(product: ProductLike<Tier>, tier: Tier): number {
    const base = product.tiers.reduce((small, next) => (next.units_per_pack < small.units_per_pack ? next : small));
    if (base === tier || !priced(base) || !priced(tier)) return 0;
    const baseCents = cents(base.unit_price_cents);
    if (baseCents <= 0n) return 0;
    return Number(((baseCents - cents(tier.unit_price_cents)) * 100n) / baseCents);
}

/** Whether any of the product can be ordered now. */
export const inStock = (product: { stock_status: string }) => product.stock_status !== 'out_of_stock';

/** One entry per tier, keyed by tier id, with the tier's catalog-order sequence. */
export function buildTierIndex<Product extends ProductLike<TierLike>>(
    products: Product[],
): TierIndex<Product, Product['tiers'][number]> {
    const index: TierIndex<Product, Product['tiers'][number]> = new Map();
    let seq = 0;
    for (const product of products) {
        for (const tier of product.tiers) {
            index.set(tier.id, { product, tier, seq, packCents: packCents(tier) });
            seq++;
        }
    }
    return index;
}

/**
 * Adds index entries for the named tiers only, in one catalog pass. Ids
 * already indexed or already known missing are skipped, so a repeat call
 * for the same cart costs O(cart), not another scan. Ids the catalog does
 * not offer land in `missing`, which lets validation treat "not indexed"
 * as "unknown tier" without rescanning. Entries match buildTierIndex:
 * same product, tier, catalog-order seq and precomputed packCents.
 */
export function ensureTierEntries<Product extends ProductLike<TierLike>>(
    index: TierIndex<Product, Product['tiers'][number]>,
    missing: Set<number>,
    products: Product[],
    tierIDs: Iterable<number>,
): void {
    const wanted = new Set<number>();
    for (const id of tierIDs) {
        if (!index.has(id) && !missing.has(id)) wanted.add(id);
    }
    if (wanted.size === 0) return;
    let seq = 0;
    for (const product of products) {
        for (const tier of product.tiers) {
            if (wanted.has(tier.id)) {
                index.set(tier.id, { product, tier, seq, packCents: packCents(tier) });
            }
            seq++;
        }
    }
    for (const id of wanted) {
        if (!index.has(id)) missing.add(id);
    }
}

/**
 * Lines (catalog order), total units (hidden tiers included), total cents
 * (hidden tiers excluded) and packs per product (catalog order), in one pass
 * over the cart.
 * Entries for unknown tiers or non-positive packs are skipped.
 */
export function deriveCart<Product extends ProductLike<TierLike>>(
    index: TierIndex<Product, Product['tiers'][number]>,
    cart: Record<number, number>,
): CartDerivation<Product, Product['tiers'][number]> {
    const lines: CartLine<Product, Product['tiers'][number]>[] = [];
    const seqs: number[] = [];
    let units = 0;
    let totalCents = 0n;
    // Cart keys iterate in ascending id order, which is catalog order
    // whenever tier ids increase with the catalog; only sort on a surprise.
    let ordered = true;
    let lastSeq = -1;
    for (const key in cart) {
        const tierID = Number(key);
        const packs = cart[tierID];
        if (!(packs > 0)) continue;
        const entry = index.get(tierID);
        if (!entry) continue;
        lines.push({ product: entry.product, tier: entry.tier, packs, packCents: entry.packCents });
        seqs.push(entry.seq);
        if (entry.seq < lastSeq) ordered = false;
        lastSeq = entry.seq;
        units += packs * entry.tier.units_per_pack;
        if (!entry.tier.hidden) totalCents += entry.packCents * BigInt(packs);
    }
    let orderedLines = lines;
    if (!ordered) {
        const decorated = lines.map((line, i) => ({ seq: seqs[i], line }));
        decorated.sort((a, b) => a.seq - b.seq);
        orderedLines = decorated.map(({ line }) => line);
    }
    // Packs per product in catalog order: the add_to_cart effect iterates
    // this map, so its beacon order matches the old full-catalog scan even
    // when a restored cart's tier keys iterate in a different order.
    const productPacks = new Map<number, number>();
    for (const line of orderedLines) {
        const productID = line.product.id;
        productPacks.set(productID, (productPacks.get(productID) ?? 0) + line.packs);
    }
    return { lines: orderedLines, units, cents: totalCents, productPacks };
}

const cartStorageKey = (token: string) => `bulto.cart.${token}`;

/** How long a cart waits for the buyer to come back. */
const CART_DAYS = 7;

// Buyers build an order over days and WhatsApp's browser closes with the chat,
// so the cart stays on the phone. Restricted WebViews may throw on access:
// every touch is wrapped.
const phoneStorage = () => window.localStorage;

/**
 * The cart after a render of the link. index is null while the link asks for
 * its PIN: there is no cart then, only the stored one waiting. The first render
 * with a catalog restores it. Every line is checked against the catalog the
 * buyer sees now, by the rules the server applies to a quote: the tier is
 * offered, in stock, and at or above its minimum. Lines that fail leave the
 * cart. A cart with nothing to drop is returned as is.
 */
export function openCart(
    current: Cart | null,
    token: string,
    index: TierIndex<ProductLike<TierLike>, TierLike> | null,
    storage: () => CartStorage = phoneStorage,
): Cart | null {
    if (index === null) return null;
    const cart = current ?? storedCart(token, storage);
    const lines = Object.entries(cart);
    const kept = lines.filter(([id, packs]) => {
        const entry = index.get(Number(id));
        return entry !== undefined && inStock(entry.product) && packs >= entry.tier.min_packs;
    });
    return kept.length === lines.length ? cart : Object.fromEntries(kept);
}

function storedCart(token: string, storage: () => CartStorage): Cart {
    const cart: Cart = {};
    try {
        const parsed = JSON.parse(storage().getItem(cartStorageKey(token)) ?? '{}') as {
            saved_at?: unknown;
            packs?: unknown;
        } | null;
        const packs = parsed?.packs;
        if (typeof packs !== 'object' || packs === null || typeof parsed?.saved_at !== 'number') return cart;
        if (Date.now() - parsed.saved_at > CART_DAYS * 24 * 60 * 60 * 1000) return cart;
        for (const [key, value] of Object.entries(packs)) {
            if (Number.isInteger(value) && (value as number) > 0) cart[Number(key)] = value as number;
        }
    } catch {
        // Restricted WebView or a damaged entry: start empty.
    }
    return cart;
}

/** Stores the cart. A locked link's null cart leaves the stored one alone. */
export function saveCart(cart: Cart | null, token: string, storage: () => CartStorage = phoneStorage) {
    if (cart === null) return;
    try {
        if (Object.keys(cart).length === 0) {
            storage().removeItem(cartStorageKey(token));
        } else {
            storage().setItem(cartStorageKey(token), JSON.stringify({ saved_at: Date.now(), packs: cart }));
        }
    } catch {
        // Restricted WebView: the in-memory cart still works.
    }
}

const emptyCart: Cart = {};
const emptyIndex: TierIndex<never, never> = new Map();

/** The buyer's cart for one link. Pass null products while the link is locked. */
export function useBuyerCart<Tier extends TierLike, Product extends ProductLike<Tier>>(
    token: string,
    products: Product[] | null,
) {
    // Tier entries exist only for tiers the cart names. The index and the
    // known-missing set are per-catalog caches, filled by ensureTierEntries
    // for the restored cart below and by setPacks for tiers added later;
    // a locked link (products === null) builds neither.
    const index = useMemo(
        () => (products === null ? null : new Map<number, TierIndexEntry<Product, Tier>>()),
        [products],
    );
    const missing = useMemo(() => new Set<number>(), [products]);
    const lazyRef = useRef({ products, index, missing });
    lazyRef.current = { products, index, missing };
    const [stored, setCart] = useState<Cart | null>(null);
    const [dropped, setDropped] = useState(false);
    const before = useMemo(() => stored ?? (index && storedCart(token, phoneStorage)), [stored, index, token]);
    if (index !== null && products !== null && before) {
        ensureTierEntries(index, missing, products, Object.keys(before).map(Number));
    }
    const cart = openCart(before, token, index);
    if (cart !== stored) {
        setCart(cart);
        if (cart !== null && cart !== before) setDropped(true);
    }

    useEffect(() => saveCart(cart, token), [cart, token]);

    const derived = useMemo(() => deriveCart(index ?? emptyIndex, cart ?? emptyCart), [index, cart]);

    const setPacks = useCallback((tier: Tier, packs: number) => {
        const { products: catalog, index: currentIndex, missing: currentMissing } = lazyRef.current;
        if (catalog !== null && currentIndex !== null) {
            ensureTierEntries(currentIndex, currentMissing, catalog, [tier.id]);
        }
        setDropped(false);
        setCart((current) => {
            const next = { ...current };
            if (packs < tier.min_packs) {
                delete next[tier.id];
            } else {
                next[tier.id] = packs;
            }
            return next;
        });
    }, []);
    const clear = useCallback(() => {
        // Stored right away: the page may leave for WhatsApp before effects run.
        saveCart({}, token);
        setDropped(false);
        setCart({});
    }, [token]);

    return { ...derived, cart: cart ?? emptyCart, dropped, setPacks, clear } as CartDerivation<Product, Tier> & {
        cart: Cart;
        /** Lines that can no longer be ordered just left the cart: tell the buyer. */
        dropped: boolean;
        setPacks: (tier: Tier, packs: number) => void;
        clear: () => void;
    };
}
