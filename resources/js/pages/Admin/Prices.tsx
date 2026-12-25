import { Form, Link } from '@inertiajs/react';
import { AdminShell, Field, Pagination, adminUrl, type Page, type Workspace } from '../../components/Admin';
import { useState } from 'react';
import { ProductSearch } from '../../components/ProductSearch';
import { ProductImage } from '../../components/Catalog';
import type { PriceList } from './PriceLists';
import { Button, TextInput } from '../../components/ui';
import { formatMoneyInput, parseMoneyPreview } from '../../lib/money';
import { packCents } from '../Catalog/cart';

type Product = { id: number; name: string; sku: string };
type TierPrice = {
    id: number;
    label: string;
    units_per_pack: number;
    unit_price_cents: string | null;
    pack_price_cents: string | null;
};

/** What a typed price works out to on the other side, only as a hint: the server does the real rounding. */
function convert(text: string, units: bigint, to: 'unit' | 'pack'): string {
    const typed = parseMoneyPreview(text);
    if (typed === null) return '';
    return formatMoneyInput(to === 'pack' ? typed * units : (typed + units / 2n) / units);
}

/** One presentation. A pack takes either its price per unit or its closed price; whichever was typed is saved. */
function PriceRow({ tier, symbol, action }: { tier: TierPrice; symbol: string; action: string }) {
    const units = BigInt(tier.units_per_pack);
    const isPack = tier.units_per_pack > 1;
    const saved = {
        unit: formatMoneyInput(tier.unit_price_cents),
        pack: tier.unit_price_cents === null ? '' : formatMoneyInput(packCents(tier)),
    };
    const savedAs = tier.pack_price_cents === null ? 'unit' : 'pack';
    const [typed, setTyped] = useState<'unit' | 'pack'>(savedAs);
    const [values, setValues] = useState(saved);
    // The same amount typed on the other side still changes what the pack costs.
    const changed = values[typed] !== saved[typed] || (typed !== savedAs && values[typed] !== '');

    const field = (side: 'unit' | 'pack', name: string, error?: string) => (
        <Field label={`${symbol} ${name} · ${tier.label}`} error={error}>
            {(input) => (
                <span className="grid gap-1">
                    <span className="flex items-center gap-2">
                        <span className="shrink-0 text-sm whitespace-nowrap text-neutral-400" aria-hidden>
                            {symbol}
                        </span>
                        <TextInput
                            {...input}
                            className="max-lg:h-11! max-lg:text-base!"
                            name={`${side}_price`}
                            inputMode="decimal"
                            placeholder="Sin precio"
                            value={values[side]}
                            onChange={(event) => {
                                const text = event.target.value;
                                setTyped(side);
                                setValues(
                                    side === 'unit'
                                        ? { unit: text, pack: convert(text, units, 'pack') }
                                        : { unit: convert(text, units, 'unit'), pack: text },
                                );
                            }}
                        />
                    </span>
                    {isPack && (
                        <span className="text-xs text-neutral-500" aria-hidden>
                            {name}
                        </span>
                    )}
                </span>
            )}
        </Field>
    );

    return (
        <Form
            className={`admin-price-row ${isPack ? 'admin-price-pack' : ''}`}
            action={action}
            method="put"
            errorBag={`price-${tier.id}`}
            options={{ preserveScroll: true }}
            transform={() => ({ [`${typed}_price`]: values[typed].trim() || null })}
        >
            {({ errors, processing }) => (
                <>
                    <div>
                        <strong>{tier.label}</strong>
                        {isPack && <small>{tier.units_per_pack} u. por pack</small>}
                    </div>
                    {field('unit', 'por unidad', errors.unit_price)}
                    {isPack && field('pack', 'por pack', errors.pack_price)}
                    {/* Only a changed price has something to save; the column keeps its room beside the field. */}
                    <Button
                        className={
                            changed
                                ? 'max-lg:h-11! max-[44rem]:col-span-full max-[44rem]:w-full'
                                : 'invisible max-[44rem]:hidden!'
                        }
                        variant="primary"
                        type="submit"
                        disabled={processing || !changed}
                    >
                        Guardar
                    </Button>
                </>
            )}
        </Form>
    );
}

export default function Prices({
    workspace,
    list,
    products,
    prices,
    photos,
    search,
}: {
    workspace: Workspace;
    list: PriceList;
    products: Page<Product>;
    prices: Record<number, TierPrice[] | undefined>;
    photos: Record<number, string | undefined>;
    search: string;
}) {
    const url = adminUrl(workspace, `price-lists/${list.id}`);
    const symbol = list.currency === 'USD' ? 'US$' : '$';
    return (
        <AdminShell
            workspace={workspace}
            section="price-lists"
            title={list.name}
            action={<Link href={`${url}/edit`}>Editar lista</Link>}
            create={null}
        >
            <p className="admin-context">
                Precios en {list.currency === 'USD' ? 'dólares' : 'pesos'} (ej. 266,80). Dejá el campo vacío y guardá
                para quitar el precio.
            </p>
            <ProductSearch url={`${url}/prices`} search={search} className="mt-4 sm:max-w-md" />
            {products.data.length === 0 &&
                (search !== '' ? (
                    <p className="admin-empty">Ningún producto coincide con la búsqueda.</p>
                ) : (
                    <p className="admin-empty">
                        No hay productos en esta página.{' '}
                        <Link href={adminUrl(workspace, 'products')}>Ver productos</Link>
                    </p>
                ))}
            <div className="admin-price-register">
                {products.data.map((product) => (
                    <section key={product.id} aria-labelledby={`price-product-${product.id}`}>
                        <div className="admin-price-product flex items-center gap-3">
                            <ProductImage
                                src={photos[product.id] ?? null}
                                className="size-12 shrink-0 rounded-lg"
                                sizes="3rem"
                            />
                            <div>
                                <h2 id={`price-product-${product.id}`}>{product.name}</h2>
                                <small>{product.sku}</small>
                            </div>
                        </div>
                        {(prices[product.id] ?? []).map((tier) => (
                            <PriceRow
                                key={`${tier.id}:${tier.unit_price_cents}:${tier.pack_price_cents}`}
                                tier={tier}
                                symbol={symbol}
                                action={`${url}/prices/${tier.id}`}
                            />
                        ))}
                        {!prices[product.id]?.length && (
                            <p className="admin-empty">Este producto todavía no tiene presentaciones.</p>
                        )}
                    </section>
                ))}
            </div>
            <Pagination page={products} />
        </AdminShell>
    );
}
