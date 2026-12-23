import { gen, property } from '@anomaly/tear/pbt';
import { propTest } from '@anomaly/tear/pbt/vitest';
import { expect } from 'vitest';
import {
    bestPrice,
    buildTierIndex,
    cents,
    countPrices,
    deriveCart,
    inStock,
    openCart,
    packCents,
    priced,
    saveCart,
    savings,
    type Cart,
    type ProductLike,
    type TierLike,
} from './cart';

type TestProduct = ProductLike<TierLike>;

const priceGen = gen.option(gen.int({ min: 0, max: 5000 }).map((n) => String(n)));

const tierGen = gen.record({
    units_per_pack: gen.int({ min: 1, max: 48 }),
    min_packs: gen.int({ min: 1, max: 5 }),
    unit_price_cents: priceGen,
    pack_price_cents: priceGen,
    hidden: gen.bool(),
});

const catalogGen = gen
    .array(
        gen.record({
            stock_status: gen.constantFrom('in_stock', 'low_stock', 'out_of_stock'),
            tiers: gen.array(tierGen, { minLength: 1, maxLength: 4 }),
        }),
        { minLength: 1, maxLength: 6 },
    )
    .map((rawProducts): TestProduct[] => {
        // Assign unique tier IDs in shuffled/non-monotonic order to exercise catalog-order sorting.
        let nextTierID = 100;
        return rawProducts.map((p, pIdx) => ({
            id: pIdx + 1,
            stock_status: p.stock_status,
            tiers: p.tiers.map((t, tIdx) => ({
                ...t,
                id: pIdx % 2 === 0 ? nextTierID++ : 50 - pIdx * 5 - tIdx,
            })),
        }));
    });

function memoryStorage(initial: Record<string, string> = {}) {
    const map = new Map<string, string>(Object.entries(initial));
    return {
        getItem: (key: string) => map.get(key) ?? null,
        setItem: (key: string, value: string) => {
            map.set(key, value);
        },
        removeItem: (key: string) => {
            map.delete(key);
        },
        snapshot: () => Object.fromEntries(map.entries()),
    };
}

propTest(
    'deriveCart preserves catalog order, exact unit/cent totals, and productPacks aggregation',
    property(
        catalogGen,
        gen.array(gen.tuple(gen.int({ min: 0, max: 120 }), gen.int({ min: -2, max: 8 })), {
            minLength: 0,
            maxLength: 12,
        }),
        (products, rawEntries, cx) => {
            const index = buildTierIndex(products);
            const allTierIDs = [...index.keys()];
            const cart: Cart = {};
            for (const [keyIdx, packs] of rawEntries) {
                const tierID = keyIdx < allTierIDs.length ? allTierIDs[keyIdx] : 999 + keyIdx;
                cart[tierID] = packs;
            }

            const result = deriveCart(index, cart);
            cx.collect(result.lines.length === 0 ? 'empty-cart' : 'non-empty-cart');

            // 1. Equivalence with full catalog scan in exact catalog order.
            const expectedLines: { productID: number; tierID: number; packs: number }[] = [];
            let expectedUnits = 0;
            let expectedCents = 0n;
            const expectedProductPacks = new Map<number, number>();
            for (const product of products) {
                for (const tier of product.tiers) {
                    const packs = cart[tier.id] ?? 0;
                    if (!(packs > 0)) continue;
                    expectedLines.push({ productID: product.id, tierID: tier.id, packs });
                    expectedUnits += packs * tier.units_per_pack;
                    if (!tier.hidden) {
                        expectedCents += packCents(tier) * BigInt(packs);
                    }
                    expectedProductPacks.set(product.id, (expectedProductPacks.get(product.id) ?? 0) + packs);
                }
            }

            expect(result.lines.map((l) => ({ productID: l.product.id, tierID: l.tier.id, packs: l.packs }))).toEqual(
                expectedLines,
            );
            expect(result.units).toBe(expectedUnits);
            expect(result.cents).toBe(expectedCents);
            expect([...result.productPacks.entries()]).toEqual([...expectedProductPacks.entries()]);
        },
    ),
);

propTest(
    'bestPrice, countPrices, and savings satisfy pricing invariants across any tier set',
    property(
        gen.array(tierGen, { minLength: 1, maxLength: 5 }).map((tiers): TestProduct => ({
            id: 1,
            stock_status: 'in_stock',
            tiers: tiers.map((t, i) => ({ ...t, id: i + 1 })),
        })),
        (product, cx) => {
            const best = bestPrice(product);
            const distinctCount = countPrices(product);
            const visiblePriced = product.tiers.filter(priced);

            cx.collect(visiblePriced.length === 0 ? 'no-priced-tiers' : 'has-priced-tiers');

            if (visiblePriced.length === 0) {
                expect(best).toBeNull();
                expect(distinctCount).toBe(0);
            } else {
                expect(best).not.toBeNull();
                expect(distinctCount).toBeGreaterThanOrEqual(1);
                expect(distinctCount).toBeLessThanOrEqual(visiblePriced.length);
                const bestCents = cents(best);
                for (const tier of visiblePriced) {
                    expect(bestCents <= cents(tier.unit_price_cents)).toBe(true);
                }
            }

            const smallest = product.tiers.reduce((a, b) => (b.units_per_pack < a.units_per_pack ? b : a));
            expect(savings(product, smallest)).toBe(0);
            for (const tier of product.tiers) {
                if (!priced(tier) || !priced(smallest)) {
                    expect(savings(product, tier)).toBe(0);
                }
            }
        },
    ),
);

propTest(
    'openCart and saveCart round-trip valid items, drop invalid ones, and preserve storage while locked',
    property(
        catalogGen,
        gen.array(gen.int({ min: 0, max: 8 }), { minLength: 1, maxLength: 12 }),
        (products, packCounts, cx) => {
            const index = buildTierIndex(products);
            const store = memoryStorage();
            const token = 'demo-token';

            const initialCart: Cart = {};
            let idx = 0;
            for (const tierID of index.keys()) {
                const count = packCounts[idx % packCounts.length];
                if (count > 0) initialCart[tierID] = count;
                idx++;
            }

            saveCart(initialCart, token, () => store);

            // Locked link (index === null) returns null and never erases stored cart.
            const beforeLock = store.snapshot();
            expect(openCart(null, token, null, () => store)).toBeNull();
            saveCart(null, token, () => store);
            expect(store.snapshot()).toEqual(beforeLock);

            // Opening with a catalog keeps only in-stock tiers at or above min_packs.
            const opened = openCart(null, token, index, () => store);
            expect(opened).not.toBeNull();
            const kept = opened as Cart;
            let expectedKeptCount = 0;
            for (const [tierID, packs] of Object.entries(initialCart)) {
                const entry = index.get(Number(tierID));
                const valid = entry !== undefined && inStock(entry.product) && packs >= entry.tier.min_packs;
                if (valid) {
                    expect(kept[Number(tierID)]).toBe(packs);
                    expectedKeptCount++;
                } else {
                    expect(kept[Number(tierID)]).toBeUndefined();
                }
            }
            expect(Object.keys(kept).length).toBe(expectedKeptCount);
            cx.collect(expectedKeptCount === Object.keys(initialCart).length ? 'all-kept' : 'some-dropped');

            // Re-opening an already-valid cart returns the exact same reference (idempotent).
            expect(openCart(kept, token, index, () => store)).toBe(kept);
        },
    ),
);
