import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
    bestPrice,
    buildTierIndex,
    cents,
    deriveCart,
    openCart,
    packCents,
    countPrices,
    saveCart,
    savings,
} from './cart';

type Tier = {
    id: number;
    label: string;
    units_per_pack: number;
    min_packs: number;
    unit_price_cents: string | number | null;
    pack_price_cents?: string | null;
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

function tier(id: number, over: Partial<Tier> = {}): Tier {
    return {
        id,
        label: `Pack ${id}`,
        units_per_pack: 1,
        min_packs: 1,
        unit_price_cents: '1000',
        hidden: false,
        ...over,
    };
}

function product(id: number, tiers: Tier[]): Product {
    return {
        id,
        category_id: null,
        sku: `SKU-${id}`,
        name: `Producto ${id}`,
        description: null,
        stock_status: 'in_stock',
        thumb_url: null,
        tiers,
    };
}

/** The pre-optimization full-catalog scan, kept as the equivalence oracle. */
function naiveDerive(all: Product[], cart: Record<number, number>) {
    const lines: { product: Product; tier: Tier; packs: number }[] = [];
    for (const p of all) {
        for (const t of p.tiers) {
            const packs = cart[t.id] ?? 0;
            if (packs > 0) lines.push({ product: p, tier: t, packs });
        }
    }
    const units = lines.reduce((sum, line) => sum + line.packs * line.tier.units_per_pack, 0);
    const total = lines.reduce(
        (sum, line) => (line.tier.hidden ? sum : sum + packCents(line.tier) * BigInt(line.packs)),
        0n,
    );
    const productPacks = new Map<number, number>();
    for (const p of all) {
        const packs = p.tiers.reduce((sum, t) => sum + (cart[t.id] ?? 0), 0);
        if (packs > 0) productPacks.set(p.id, packs);
    }
    return { lines, units, total, productPacks };
}

describe('cents / packCents', () => {
    it('parses null, string and number prices', () => {
        expect(cents(null)).toBe(0n);
        expect(cents(undefined)).toBe(0n);
        expect(cents('18900')).toBe(18900n);
        expect(cents(250)).toBe(250n);
        expect(packCents(tier(1, { unit_price_cents: '1000', units_per_pack: 6 }))).toBe(6000n);
        expect(packCents(tier(1, { unit_price_cents: null, units_per_pack: 6 }))).toBe(0n);
    });

    it('charges a closed pack price as is, not the rounded unit price times units', () => {
        const pack = tier(1, { unit_price_cents: '1667', pack_price_cents: '100000', units_per_pack: 60 });
        expect(packCents(pack)).toBe(100000n);
    });
});

describe('deriveCart', () => {
    it('returns lines in catalog order even when tier ids run backwards', () => {
        const all = [product(1, [tier(90), tier(80)]), product(2, [tier(10)])];
        const derived = deriveCart(buildTierIndex(all), { 10: 1, 80: 2, 90: 3 });
        expect(derived.lines.map((line) => [line.tier.id, line.packs])).toEqual([
            [90, 3],
            [80, 2],
            [10, 1],
        ]);
        // productPacks key order follows catalog order too, so beacons
        // fire in catalog order rather than tier-key order.
        expect([...derived.productPacks.keys()]).toEqual([1, 2]);
    });

    it('counts hidden tiers in units but not in cents, and null prices add no cents', () => {
        const all = [
            product(1, [
                tier(1, { unit_price_cents: '1000', units_per_pack: 2 }),
                tier(2, { unit_price_cents: '500', units_per_pack: 3, hidden: true }),
                tier(3, { unit_price_cents: null, units_per_pack: 4 }),
            ]),
        ];
        const derived = deriveCart(buildTierIndex(all), { 1: 2, 2: 1, 3: 5 });
        expect(derived.units).toBe(2 * 2 + 1 * 3 + 5 * 4);
        expect(derived.cents).toBe(4000n);
    });

    it('skips unknown tiers and non-positive packs', () => {
        const all = [product(1, [tier(1), tier(2)])];
        const derived = deriveCart(buildTierIndex(all), { 1: 0, 2: -3, 999: 4 });
        expect(derived.lines).toEqual([]);
        expect(derived.units).toBe(0);
        expect(derived.cents).toBe(0n);
        expect(derived.productPacks.size).toBe(0);
    });

    it('sums packs per product across tiers and stays sparse', () => {
        const all = [product(1, [tier(1), tier(2)]), product(2, [tier(3)]), product(3, [tier(4)])];
        const derived = deriveCart(buildTierIndex(all), { 1: 2, 2: 3, 4: 1 });
        expect(derived.productPacks).toEqual(
            new Map([
                [1, 5],
                [3, 1],
            ]),
        );
    });

    it('matches the naive full scan on a generated catalog', () => {
        let seed = 42;
        const rand = () => {
            seed = (seed * 1103515245 + 12345) % 2147483648;
            return seed / 2147483648;
        };
        const all: Product[] = [];
        let nextTierID = 5000;
        for (let p = 1; p <= 300; p++) {
            const tiers: Tier[] = [];
            const tierCount = 1 + Math.floor(rand() * 4);
            for (let k = 0; k < tierCount; k++) {
                nextTierID--;
                tiers.push(
                    tier(nextTierID, {
                        units_per_pack: [1, 6, 12, 24][Math.floor(rand() * 4)],
                        unit_price_cents: rand() < 0.15 ? null : String(100 + Math.floor(rand() * 999900)),
                        hidden: rand() < 0.2,
                    }),
                );
            }
            all.push(product(p, tiers));
        }
        const cart: Record<number, number> = {};
        for (const p of all) {
            for (const t of p.tiers) {
                if (rand() < 0.08) cart[t.id] = 1 + Math.floor(rand() * 5);
            }
        }
        cart[777777] = 9; // stale tier id from an older catalog link

        const index = buildTierIndex(all);
        const derived = deriveCart(index, cart);
        const expected = naiveDerive(all, cart);

        expect(derived.lines.map((line) => [line.product.id, line.tier.id, line.packs])).toEqual(
            expected.lines.map((line) => [line.product.id, line.tier.id, line.packs]),
        );
        expect(derived.units).toBe(expected.units);
        expect(derived.cents).toBe(expected.total);
        expect(derived.productPacks).toEqual(expected.productPacks);
        for (const line of derived.lines) {
            expect(line.packCents).toBe(packCents(line.tier));
        }
    });
});

describe('cart lifecycle on a share link', () => {
    const now = Date.UTC(2026, 11, 23);
    const day = 24 * 60 * 60 * 1000;
    const saved = (packs: string, at = now) => `{"saved_at":${at},"packs":${packs}}`;
    beforeEach(() => void vi.useFakeTimers({ now }));
    afterEach(() => void vi.useRealTimers());

    function tab(entries: Record<string, string> = {}) {
        const items = new Map(Object.entries(entries));
        const storage = {
            getItem: (key: string) => items.get(key) ?? null,
            setItem: (key: string, value: string) => void items.set(key, value),
            removeItem: (key: string) => void items.delete(key),
        };
        return { items, storage: () => storage };
    }
    const catalog = buildTierIndex([product(1, [tier(10), tier(11)])]);

    it('survives a reload that asks for the PIN', () => {
        const { items, storage } = tab({ 'bulto.cart.abc': saved('{"10":3}') });

        const locked = openCart(null, 'abc', null, storage);
        saveCart(locked, 'abc', storage);
        expect(locked).toBeNull();
        expect(items.get('bulto.cart.abc')).toBe(saved('{"10":3}'));

        const unlocked = openCart(locked, 'abc', catalog, storage);
        saveCart(unlocked, 'abc', storage);
        expect(unlocked).toEqual({ 10: 3 });
        expect(items.get('bulto.cart.abc')).toBe(saved('{"10":3}'));
    });

    it('waits a week for the buyer to come back', () => {
        const stored = (at: number) => tab({ 'bulto.cart.abc': saved('{"10":3}', at) }).storage;
        expect(openCart(null, 'abc', catalog, stored(now - 6 * day))).toEqual({ 10: 3 });
        expect(openCart(null, 'abc', catalog, stored(now - 8 * day))).toEqual({});
    });

    it('keeps the open cart when the catalog refreshes', () => {
        const { storage } = tab({ 'bulto.cart.abc': saved('{"10":3}') });
        const open = { 11: 1 };
        expect(openCart(open, 'abc', catalog, storage)).toBe(open);
    });

    it('drops lines the server would refuse, whether restored or already open', () => {
        const changed = buildTierIndex([
            product(1, [tier(10, { min_packs: 5 }), tier(11, { min_packs: 2 })]),
            { ...product(2, [tier(20)]), stock_status: 'out_of_stock' },
        ]);
        const { storage } = tab({ 'bulto.cart.abc': saved('{"10":3,"11":2,"20":1}') });
        expect(openCart(null, 'abc', changed, storage)).toEqual({ 11: 2 });
        expect(openCart({ 10: 3, 11: 2, 20: 1 }, 'abc', changed, storage)).toEqual({ 11: 2 });
    });

    it('drops tiers the link no longer offers and damaged entries', () => {
        expect(
            openCart(null, 'abc', catalog, tab({ 'bulto.cart.abc': saved('{"10":2,"99":4,"11":"x"}') }).storage),
        ).toEqual({
            10: 2,
        });
        expect(openCart(null, 'abc', catalog, tab({ 'bulto.cart.abc': 'not json' }).storage)).toEqual({});
    });

    it('works in memory when the WebView blocks storage', () => {
        const blocked = () => {
            throw new Error('SecurityError');
        };
        expect(openCart(null, 'abc', catalog, blocked)).toEqual({});
        expect(() => saveCart({ 10: 1 }, 'abc', blocked)).not.toThrow();
    });

    it('forgets the stored cart once it is empty', () => {
        const { items, storage } = tab({ 'bulto.cart.abc': saved('{"10":3}') });
        saveCart({}, 'abc', storage);
        expect(items.size).toBe(0);
    });
});

describe('prices a product shows', () => {
    const shown = product(1, [
        tier(1, { units_per_pack: 12, unit_price_cents: '900' }),
        tier(2, { units_per_pack: 1, unit_price_cents: '1000' }),
        tier(3, { units_per_pack: 48, unit_price_cents: '1', hidden: true }),
    ]);

    it('leads with the cheapest visible price', () => {
        expect(bestPrice(shown)).toBe('900');
        expect(bestPrice(product(2, [tier(4, { unit_price_cents: null })]))).toBeNull();
    });

    it('counts different prices, so "desde" shows only when they differ', () => {
        expect(countPrices(shown)).toBe(2);
        expect(countPrices(product(2, [tier(4), tier(5, { units_per_pack: 12 })]))).toBe(1);
        expect(countPrices(product(3, [tier(6), tier(7, { unit_price_cents: null })]))).toBe(1);
    });

    it('measures savings against the smallest presentation, whatever the order', () => {
        expect(shown.tiers.map((t) => savings(shown, t))).toEqual([10, 0, 0]);
    });
});
