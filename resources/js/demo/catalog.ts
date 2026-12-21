// The sample wholesaler behind /demo: the same products, prices and photos
// that `db:seed` creates (database/seeders/demo.go).
const photos = import.meta.glob<string>('../../../database/seeders/demoimages/*.jpg', {
    eager: true,
    import: 'default',
    query: '?url',
});

const rows: [category: string, name: string, cents: number][] = [
    ['Ferretería', 'Tornillo autoperforante 8x1"', 4500],
    ['Ferretería', 'Cinta de teflón 1/2"', 38000],
    ['Ferretería', 'Precinto plástico 200 mm', 125000],
    ['Ferretería', 'Guante de nitrilo talle M', 210000],
    ['Limpieza', 'Lavandina concentrada 1 L', 89000],
    ['Limpieza', 'Detergente neutro 750 ml', 115000],
    ['Limpieza', 'Esponja doble uso', 32000],
    ['Limpieza', 'Bolsa de residuos 60x90', 280000],
    ['Bazar', 'Vaso térmico 350 ml', 450000],
    ['Bazar', 'Set de cubiertos x24', 1290000],
    ['Bazar', 'Taper hermético 1,5 L', 320000],
    ['Librería', 'Resma A4 75 g', 780000],
    ['Librería', 'Birome azul trazo medio', 29000],
    ['Librería', 'Cuaderno tapa dura 84 hojas', 245000],
    ['Librería', 'Cinta adhesiva 48 mm', 139000],
    ['Librería', 'Marcador permanente negro', 98000],
];

const packs = [
    { label: 'Unidad', units_per_pack: 1, min_packs: 6, percent: 100 },
    { label: 'Caja x12', units_per_pack: 12, min_packs: 1, percent: 92 },
    { label: 'Bulto x48', units_per_pack: 48, min_packs: 1, percent: 85 },
];

const names = [...new Set(rows.map(([category]) => category))];
const categories = names.map((name, i) => ({ id: i + 1, name }));

const products = rows.map(([category, name, cents], i) => {
    const sku = `AND-${String(i + 1).padStart(3, '0')}`;
    return {
        id: i + 1,
        category_id: names.indexOf(category) + 1,
        sku,
        name,
        description: null,
        stock_status: i === 3 ? 'low_stock' : i === 6 ? 'out_of_stock' : 'in_stock',
        thumb_url: photos[`../../../database/seeders/demoimages/${sku}.jpg`] ?? null,
        tiers: packs.map(({ percent, ...pack }, order) => ({
            ...pack,
            id: i * packs.length + order + 1,
            unit_price_cents: (cents * percent) / 100,
            hidden: false,
        })),
    };
});

// The underscore keeps the slug from ever matching a real workspace's.
const workspace = { id: 0, name: 'Distribuidora Andina', slug: '_demo' };

export const demoCatalog = {
    workspace,
    link: { token: 'demo', title: 'Catálogo de ejemplo', scope: 'full' },
    price_list: { currency: 'ARS', show_prices: true },
    currency: 'ARS',
    show_prices: true,
    locked: false,
    products,
    categories,
};
