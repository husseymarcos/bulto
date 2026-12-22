// The buyer's cart on a share link (/c/{token}): restored from the browser
// tab, kept across reloads and PIN prompts, and priced line by line.
//
// buildTierIndex runs once per catalog (memoized on the product list);
// deriveCart then costs O(cart) per cart change instead of scanning every
// product and tier on every stepper tap. Line order matches the old full
// scan: catalog order (product, then tier). packCents is precomputed per
// tier in the index, so a tap no longer re-parses price strings into
// BigInt for every line in the cart.

import { useCallback, useEffect, useMemo, useState } from 'react';

/** Packs per tier ID. */
export type Cart = Record<number, number>;

type CartStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

export type TierLike = {
    id: number;
    units_per_pack: number;
    unit_price_cents: string | number | null;
    hidden: boolean;
};

export type ProductLike<Tier extends TierLike> = {
    id: number;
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

export const packCents = (tier: TierLike): bigint => cents(tier.unit_price_cents) * BigInt(tier.units_per_pack);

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

// sessionStorage survives the reloads flaky in-app WebViews inflict on
// buyers, but restricted WebViews may throw on access, so every touch
// is wrapped.
const tabStorage = () => window.sessionStorage;

/**
 * The cart after a render of the link. products is null while the link asks
 * for its PIN: there is no cart then, only the stored one waiting. The first
 * render with products restores it, without tiers the link no longer offers.
 */
export function openCart(
    current: Cart | null,
    token: string,
    products: ProductLike<TierLike>[] | null,
    storage: () => CartStorage = tabStorage,
): Cart | null {
    if (products === null) return null;
    if (current !== null) return current;
    const cart: Cart = {};
    try {
        const parsed: unknown = JSON.parse(storage().getItem(cartStorageKey(token)) ?? '{}');
        if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) return cart;
        const offered = new Set(products.flatMap((product) => product.tiers.map((tier) => tier.id)));
        for (const [key, value] of Object.entries(parsed)) {
            const tierID = Number(key);
            if (offered.has(tierID) && typeof value === 'number' && value > 0) cart[tierID] = value;
        }
    } catch {
        // Restricted WebView or a damaged entry: start empty.
    }
    return cart;
}

/** Stores the cart. A locked link's null cart leaves the stored one alone. */
export function saveCart(cart: Cart | null, token: string, storage: () => CartStorage = tabStorage) {
    if (cart === null) return;
    try {
        if (Object.keys(cart).length === 0) {
            storage().removeItem(cartStorageKey(token));
        } else {
            storage().setItem(cartStorageKey(token), JSON.stringify(cart));
        }
    } catch {
        // Restricted WebView: the in-memory cart still works.
    }
}

const emptyCart: Cart = {};

/** The buyer's cart for one link. Pass null products while the link is locked. */
export function useBuyerCart<Tier extends TierLike & { min_packs: number }, Product extends ProductLike<Tier>>(
    token: string,
    products: Product[] | null,
) {
    const [stored, setCart] = useState(() => openCart(null, token, products));
    const cart = openCart(stored, token, products);
    if (cart !== stored) setCart(cart);

    useEffect(() => saveCart(cart, token), [cart, token]);

    // Tier lookup built once per catalog: a stepper tap then costs O(cart)
    // instead of scanning every product and tier.
    const index = useMemo(() => buildTierIndex(products ?? []), [products]);
    const derived = useMemo(() => deriveCart(index, cart ?? emptyCart), [index, cart]);

    const setPacks = useCallback(
        (tier: Tier, packs: number) =>
            setCart((current) => {
                const next = { ...current };
                if (packs < tier.min_packs) {
                    delete next[tier.id];
                } else {
                    next[tier.id] = packs;
                }
                return next;
            }),
        [],
    );
    const clear = useCallback(() => {
        // Stored right away: the page may leave for WhatsApp before effects run.
        saveCart({}, token);
        setCart({});
    }, [token]);

    return { ...derived, cart: cart ?? emptyCart, setPacks, clear } as CartDerivation<Product, Tier> & {
        cart: Cart;
        setPacks: (tier: Tier, packs: number) => void;
        clear: () => void;
    };
}
