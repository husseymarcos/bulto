import { Form } from '@inertiajs/react';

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
    sku: string;
    name: string;
    description: string | null;
    stock_status: string;
    thumb_url: string | null;
    tiers: Tier[];
};

const stockLabels: Record<string, string> = {
    in_stock: 'En stock',
    low_stock: 'Poco stock',
    out_of_stock: 'Sin stock',
};

function formatMoney(cents: string | number | null, currency: string, hidden: boolean) {
    if (hidden || cents === null) return 'A cotizar';
    const value = BigInt(String(cents));
    const negative = value < 0n;
    const abs = negative ? -value : value;
    const whole = (abs / 100n).toString().replace(/\B(?=(\d{3})+(?!\d))/g, '.');
    const fraction = (abs % 100n).toString().padStart(2, '0');
    return `${negative ? '-' : ''}${currency === 'USD' ? 'US$' : '$'} ${whole},${fraction}`;
}

export default function Show({
    workspace,
    link,
    currency,
    locked,
    products,
}: {
    workspace: { id: number; name: string };
    link: { token: string; title: string; scope: string };
    price_list: { currency: string; show_prices: boolean };
    currency: string;
    show_prices: boolean;
    locked: boolean;
    products?: Product[];
}) {
    return (
        <div className="buyer-shell" lang="es-AR">
            <header className="buyer-header">
                <strong>{workspace.name}</strong>
                <span>{link.title}</span>
            </header>
            <main className="buyer-main">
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
                        {(products ?? []).length === 0 ? (
                            <p className="buyer-empty">Este catálogo todavía no tiene productos disponibles.</p>
                        ) : (
                            <ul className="buyer-products">
                                {(products ?? []).map((product) => (
                                    <li key={product.id} className="buyer-product">
                                        {product.thumb_url && <img src={product.thumb_url} alt="" loading="lazy" />}
                                        <div>
                                            <strong>{product.name}</strong>
                                            <small>
                                                {product.sku} ·{' '}
                                                {stockLabels[product.stock_status] ?? product.stock_status}
                                            </small>
                                            {product.description && <p>{product.description}</p>}
                                            <ul className="buyer-tiers">
                                                {product.tiers.map((tier) => (
                                                    <li key={tier.id}>
                                                        <span>
                                                            {tier.label} · {tier.units_per_pack} u.
                                                            {tier.min_packs > 1 ? ` · mín. ${tier.min_packs}` : ''}
                                                        </span>
                                                        <strong>
                                                            {formatMoney(tier.unit_price_cents, currency, tier.hidden)}
                                                        </strong>
                                                    </li>
                                                ))}
                                            </ul>
                                        </div>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </>
                )}
            </main>
        </div>
    );
}
