import { assert, choice, expect, host, test, type Choice } from '@anomaly/tear/mbt';
import {
    buildTierIndex,
    deriveCart,
    inStock,
    openCart,
    packCents,
    saveCart,
    type Cart,
    type ProductLike,
    type TierLike,
} from '../../resources/js/pages/Catalog/cart';

type TestProduct = ProductLike<TierLike>;

type Act =
    | { op: 'setPacks'; tierID: number; packs: number }
    | { op: 'clear' }
    | { op: 'lock' }
    | { op: 'unlock' }
    | { op: 'reload' }
    | { op: 'toggleStock'; productID: number }
    | { op: 'setMinPacks'; tierID: number; minPacks: number }
    | { op: 'toggleHidden'; tierID: number }
    | { op: 'setUnitPrice'; tierID: number; unitPrice: string | null };

interface Snap {
    locked: boolean;
    cart: Cart | null;
    storedKeys: number[];
    derivedUnits: number;
    derivedCents: string;
    lineTierIDs: number[];
    catalogOrderTierIDs: number[];
    invalidCartTierIDs: number[];
}

class BuyerCartApp {
    readonly token = 'tear-link';
    locked = false;
    products: TestProduct[];
    cart: Cart | null = {};
    private storageMap = new Map<string, string>();
    private readonly buggy: boolean;

    constructor(buggy: boolean) {
        this.buggy = buggy;
        this.products = [
            {
                id: 1,
                stock_status: 'in_stock',
                tiers: [
                    { id: 11, units_per_pack: 1, min_packs: 1, unit_price_cents: '1000', hidden: false },
                    { id: 12, units_per_pack: 12, min_packs: 2, unit_price_cents: '900', hidden: false },
                ],
            },
            {
                id: 2,
                stock_status: 'in_stock',
                tiers: [
                    { id: 21, units_per_pack: 6, min_packs: 1, unit_price_cents: '500', hidden: false },
                    {
                        id: 22,
                        units_per_pack: 24,
                        min_packs: 1,
                        unit_price_cents: '450',
                        pack_price_cents: '10500',
                        hidden: false,
                    },
                ],
            },
        ];
    }

    private storage = () => ({
        getItem: (k: string) => this.storageMap.get(k) ?? null,
        setItem: (k: string, v: string) => {
            this.storageMap.set(k, v);
        },
        removeItem: (k: string) => {
            this.storageMap.delete(k);
        },
    });

    private syncFromCatalog() {
        const index = this.locked ? null : buildTierIndex(this.products);
        this.cart = openCart(this.cart, this.token, index, this.storage);
        if (this.buggy && this.locked) {
            // Planted bug: accidentally wipes phone storage while link is PIN-locked.
            this.storageMap.clear();
        }
        saveCart(this.cart, this.token, this.storage);
    }

    apply(action: Act): { ok: boolean } {
        switch (action.op) {
            case 'setPacks': {
                if (this.locked) return { ok: false };
                const index = buildTierIndex(this.products);
                const entry = index.get(action.tierID);
                if (!entry || !inStock(entry.product)) return { ok: false };
                const next: Cart = { ...this.cart };
                if (action.packs < entry.tier.min_packs) {
                    delete next[action.tierID];
                } else {
                    next[action.tierID] = action.packs;
                }
                this.cart = next;
                saveCart(this.cart, this.token, this.storage);
                return { ok: true };
            }
            case 'clear': {
                if (this.locked) return { ok: false };
                this.cart = {};
                saveCart(this.cart, this.token, this.storage);
                return { ok: true };
            }
            case 'lock': {
                this.locked = true;
                this.syncFromCatalog();
                return { ok: true };
            }
            case 'unlock': {
                this.locked = false;
                this.syncFromCatalog();
                return { ok: true };
            }
            case 'reload': {
                this.cart = null;
                this.syncFromCatalog();
                return { ok: true };
            }
            case 'toggleStock': {
                const p = this.products.find((x) => x.id === action.productID);
                if (p) p.stock_status = p.stock_status === 'out_of_stock' ? 'in_stock' : 'out_of_stock';
                this.syncFromCatalog();
                return { ok: true };
            }
            case 'setMinPacks': {
                for (const p of this.products) {
                    const t = p.tiers.find((x) => x.id === action.tierID);
                    if (t) t.min_packs = action.minPacks;
                }
                this.syncFromCatalog();
                return { ok: true };
            }
            case 'toggleHidden': {
                for (const p of this.products) {
                    const t = p.tiers.find((x) => x.id === action.tierID);
                    if (t) t.hidden = !t.hidden;
                }
                this.syncFromCatalog();
                return { ok: true };
            }
            case 'setUnitPrice': {
                for (const p of this.products) {
                    const t = p.tiers.find((x) => x.id === action.tierID);
                    if (t) t.unit_price_cents = action.unitPrice;
                }
                this.syncFromCatalog();
                return { ok: true };
            }
        }
    }

    snapshot(): Snap {
        const index = buildTierIndex(this.products);
        const derived = deriveCart(index, this.cart ?? {});
        const rawStored = this.storageMap.get(`bulto.cart.${this.token}`);
        let storedKeys: number[] = [];
        if (rawStored) {
            const parsed = JSON.parse(rawStored) as { packs?: Record<string, number> };
            storedKeys = Object.keys(parsed.packs ?? {})
                .map(Number)
                .sort((a, b) => a - b);
        }
        const invalidCartTierIDs: number[] = [];
        if (this.cart) {
            for (const [idStr, packs] of Object.entries(this.cart)) {
                const entry = index.get(Number(idStr));
                if (!entry || !inStock(entry.product) || packs < entry.tier.min_packs) {
                    invalidCartTierIDs.push(Number(idStr));
                }
            }
        }
        let expectedCents = 0n;
        for (const line of derived.lines) {
            if (!line.tier.hidden) expectedCents += packCents(line.tier) * BigInt(line.packs);
        }
        assert(derived.cents === expectedCents, 'derived-cents-exact');

        return {
            locked: this.locked,
            cart: this.cart ? { ...this.cart } : null,
            storedKeys,
            derivedUnits: derived.units,
            derivedCents: derived.cents.toString(),
            lineTierIDs: derived.lines.map((l) => l.tier.id),
            catalogOrderTierIDs: this.products.flatMap((p) => p.tiers.map((t) => t.id)),
            invalidCartTierIDs,
        };
    }
}

const cartHost = host<BuyerCartApp, Act, { ok: boolean }, Snap>({
    open: (ctx) => new BuyerCartApp(ctx.bug === 'wipe-on-lock'),
    act: (app, action) => app.apply(action),
    observe: (app) => app.snapshot(),
});

interface State {
    storedBeforeLock: number[] | null;
}

export default test<Act, State, { cart: typeof cartHost }>({
    id: 'buyer-cart-lifecycle',
    bug: 'wipe-on-lock',
    maxSteps: 18,
    hosts: { cart: cartHost },
    state: () => ({ storedBeforeLock: null }),
    choices(w): Choice<Act>[] {
        const snap = w.snapshots.cart;
        const actions: Choice<Act>[] = [
            choice<Act>({ op: 'setPacks', tierID: 11, packs: 2 }, 3),
            choice<Act>({ op: 'setPacks', tierID: 12, packs: 3 }, 3),
            choice<Act>({ op: 'setPacks', tierID: 21, packs: 1 }, 2),
            choice<Act>({ op: 'setPacks', tierID: 22, packs: 2 }, 2),
            choice<Act>({ op: 'setPacks', tierID: 12, packs: 1 }, 2), // below min_packs -> remove
            choice<Act>({ op: 'clear' }, 1),
            choice<Act>({ op: 'reload' }, 2),
            choice<Act>({ op: 'toggleStock', productID: 1 }, 2),
            choice<Act>({ op: 'toggleStock', productID: 2 }, 1),
            choice<Act>({ op: 'setMinPacks', tierID: 12, minPacks: 4 }, 1),
            choice<Act>({ op: 'setMinPacks', tierID: 12, minPacks: 2 }, 1),
            choice<Act>({ op: 'toggleHidden', tierID: 21 }, 1),
            choice<Act>({ op: 'setUnitPrice', tierID: 11, unitPrice: null }, 1),
            choice<Act>({ op: 'setUnitPrice', tierID: 11, unitPrice: '1250' }, 1),
        ];
        if (snap?.locked) {
            actions.push(choice<Act>({ op: 'unlock' }, 3));
        } else {
            actions.push(choice<Act>({ op: 'lock' }, 2));
        }
        return actions;
    },
    act(w, a) {
        if (a.op === 'lock' && w.snapshots.cart && !w.snapshots.cart.locked) {
            w.state.storedBeforeLock = [...w.snapshots.cart.storedKeys];
        }
        if (a.op === 'unlock') {
            w.state.storedBeforeLock = null;
        }
        w.hosts.cart.send(a);
    },
    check(w) {
        const snap = w.snapshots.cart;

        if (snap.locked) {
            expect(snap.cart, 'locked-cart-is-null').toEqual(null);
            if (w.state.storedBeforeLock !== null) {
                expect(snap.storedKeys, 'lock-preserves-storage').toEqual([...w.state.storedBeforeLock]);
            }
            w.collect('locked');
            return;
        }

        // Unlocked cart never contains out-of-stock or below-MOQ lines.
        expect(snap.invalidCartTierIDs, 'no-invalid-cart-lines').toEqual([]);

        // Derived lines are strictly in catalog order.
        const orderIndex = new Map(snap.catalogOrderTierIDs.map((id, i) => [id, i]));
        for (let i = 1; i < snap.lineTierIDs.length; i++) {
            assert(
                (orderIndex.get(snap.lineTierIDs[i - 1]) ?? -1) < (orderIndex.get(snap.lineTierIDs[i]) ?? -1),
                'catalog-order-preserved',
            );
        }

        // Non-negative totals.
        assert(snap.derivedUnits >= 0, 'non-negative-units');
        assert(BigInt(snap.derivedCents) >= 0n, 'non-negative-cents');

        w.collect(snap.lineTierIDs.length > 0 ? 'unlocked-non-empty' : 'unlocked-empty');
    },
    cover: {
        locked: 10,
        'unlocked-non-empty': 30,
    },
});
