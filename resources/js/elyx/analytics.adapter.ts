import type { BarItem, DailyPoint } from '../components/AnalyticsCharts';

// Elyx adapters for the Admin/Analytics charts in components/AnalyticsCharts.tsx.
// They make the chart data a designer can't type into the inspector: a day-by-day
// series for TrendChart and ranked rows for ComparisonBars.

/** Numbers from 0 to 1 that look random, and are the same for the same seed. */
function randomFrom(seed: number) {
    let state = Math.imul(Math.round(seed) + 1, 0x9e3779b1);
    return () => {
        state = (state + 0x6d2b79f5) | 0;
        let mixed = Math.imul(state ^ (state >>> 15), 1 | state);
        mixed = (mixed + Math.imul(mixed ^ (mixed >>> 7), 61 | mixed)) ^ mixed;
        return ((mixed ^ (mixed >>> 14)) >>> 0) / 4294967296;
    };
}

/** The `YYYY-MM-DD` of the day `offset` days before 31 Dec 2025, so renders stay the same. */
function dayBefore(offset: number): string {
    return new Date(Date.UTC(2025, 11, 31 - offset)).toISOString().slice(0, 10);
}

/**
 * A period of catalog activity, one point a day, as Admin/Analytics receives it.
 * `steady` is a normal month, `spike` has the day a link went out by WhatsApp,
 * `growing` climbs as more buyers get links, and `empty` shows the chart's empty state.
 */
export function dailyActivity({
    days = 30,
    seed = 1,
    scenario = 'steady',
}: {
    /** How many days the period covers. */
    days?: number;
    /** Any whole number: each gives another month of activity. */
    seed?: number;
    scenario?: 'steady' | 'spike' | 'growing' | 'empty';
} = {}): DailyPoint[] {
    const random = randomFrom(seed);
    const count = Math.max(1, Math.min(365, Math.round(days)));
    const spikeDay = Math.floor(count * (0.35 + random() * 0.3));

    return Array.from({ length: count }, (_, index) => {
        const date = dayBefore(count - 1 - index);
        if (scenario === 'empty') {
            return { date, opens: 0, product_views: 0, add_to_cart: 0, searches: 0, quotes: 0 };
        }
        const weekday = new Date(`${date}T00:00:00Z`).getUTCDay();
        const weekend = weekday === 0 || weekday === 6 ? 0.45 : 1;
        const trend = scenario === 'growing' ? 0.35 + (index / Math.max(1, count - 1)) * 1.3 : 1;
        const since = index - spikeDay;
        const spike = scenario === 'spike' && since >= 0 ? 1 + 3.2 * Math.exp(-since / 1.6) : 1;
        const views = Math.round(48 * weekend * trend * spike * (0.7 + random() * 0.6));
        return {
            date,
            opens: Math.round(views * (0.45 + random() * 0.15)),
            product_views: views,
            add_to_cart: Math.round(views * (0.18 + random() * 0.1)),
            searches: Math.round(views * (0.25 + random() * 0.1)),
            quotes: Math.round(views * (0.05 + random() * 0.04)),
        };
    });
}

const products = [
    { name: 'Yerba mate Playadito 1 kg', sku: 'YER-PLA-1000', stock: 'En stock' },
    { name: 'Aceite de girasol Natura 1,5 l', sku: 'ACE-NAT-1500', stock: 'En stock' },
    { name: 'Lavandina Ayudín 2 l', sku: 'LIM-AYU-2000', stock: 'Poco stock' },
    { name: 'Fideos Matarazzo tirabuzón 500 g', sku: 'FID-MAT-500', stock: 'En stock' },
    { name: 'Gaseosa Cunnington cola 2,25 l', sku: 'BEB-CUN-2250', stock: 'Sin stock' },
    { name: 'Papel higiénico Higienol 4 x 80 m', sku: 'LIM-HIG-480', stock: 'En stock' },
];

const links = [
    { title: 'Almacén Don Pepe', client: 'Lanús', rep: 'Lucía Fernández' },
    { title: 'Lista mayorista otoño', client: 'Distribuidores', rep: 'Martín Gómez' },
    { title: 'Autoservicio El Sol', client: 'Quilmes', rep: 'Lucía Fernández' },
    { title: 'Kiosco 24 h Centro', client: 'Rosario', rep: 'Sofía Ruiz' },
    { title: 'Supermercado La Estrella', client: 'Córdoba', rep: 'Martín Gómez' },
    { title: 'Catálogo general', client: 'Sin cliente', rep: '—' },
];

/**
 * One row of ComparisonBars, ranked by its index: Admin/Analytics' most viewed
 * products, or its activity by link.
 */
export function barItem(
    {
        kind = 'products',
        top = 240,
    }: {
        kind?: 'products' | 'links';
        /** The first row's value; each row after it is smaller. */
        top?: number;
    } = {},
    index = 0,
): BarItem {
    const value = Math.max(1, Math.round(top * 0.72 ** index));
    const quotes = Math.round(value * (index % 3 === 2 ? 0 : 0.09));
    if (kind === 'links') {
        const link = links[index % links.length];
        return {
            key: `link-${index}`,
            label: link.title,
            sublabel: link.client,
            value,
            details: [
                { label: 'Aperturas', value: String(value) },
                { label: 'Pedidos', value: String(quotes) },
                { label: 'Vendedor', value: link.rep },
            ],
        };
    }
    const product = products[index % products.length];
    return {
        key: `product-${index}`,
        label: product.name,
        sublabel: product.sku,
        value,
        details: [
            { label: 'Vistas', value: String(value) },
            { label: 'Pedidos', value: String(quotes) },
            { label: 'Stock', value: product.stock },
        ],
    };
}
