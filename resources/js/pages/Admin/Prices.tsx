import { Form, Link } from '@inertiajs/react';
import { AdminShell, Field, Pagination, adminUrl, type Page, type Workspace } from '../../components/Admin';
import { ProductImage } from '../../components/Catalog';
import type { PriceList } from './PriceLists';
import { Button, TextInput } from '../../components/ui';
import { formatMoney } from '../../lib/money';

type Product = { id: number; name: string; sku: string };
type TierPrice = { id: number; label: string; units_per_pack: number; unit_price_cents: string | null };

/** The editable major-unit form of a stored price ("1.234,56"), with no currency sign. */
function majorInput(cents: string | null, currency: string): string {
    if (cents === null) return '';
    return formatMoney(cents, currency).replace(/^(US\$|\$) /, '');
}

export default function Prices({
    workspace,
    list,
    products,
    prices,
    photos,
}: {
    workspace: Workspace;
    list: PriceList;
    products: Page<Product>;
    prices: Record<number, TierPrice[] | undefined>;
    photos: Record<number, string | undefined>;
}) {
    const url = adminUrl(workspace, `price-lists/${list.id}`);
    const symbol = list.currency === 'USD' ? 'US$' : '$';
    return (
        <AdminShell
            workspace={workspace}
            section="price-lists"
            title={list.name}
            action={<Link href={`${url}/edit`}>Editar lista</Link>}
        >
            <p className="admin-context">
                Precio por unidad en {list.currency === 'USD' ? 'dólares' : 'pesos'} (ej. 266,80). Dejá el campo vacío y
                guardá para quitar el precio.
            </p>
            {products.data.length === 0 && (
                <p className="admin-empty">
                    No hay productos en esta página. <Link href={adminUrl(workspace, 'products')}>Ver productos</Link>
                </p>
            )}
            <div className="admin-price-register">
                {products.data.map((product) => (
                    <section key={product.id} aria-labelledby={`price-product-${product.id}`}>
                        <div className="admin-price-product flex items-center gap-3">
                            <ProductImage src={photos[product.id] ?? null} className="size-12 shrink-0 rounded-lg" />
                            <div>
                                <h2 id={`price-product-${product.id}`}>{product.name}</h2>
                                <small>{product.sku}</small>
                            </div>
                        </div>
                        {(prices[product.id] ?? []).map((tier) => (
                            <Form
                                key={`${tier.id}:${tier.unit_price_cents}`}
                                className="admin-price-row"
                                action={`${url}/prices/${tier.id}`}
                                method="put"
                                errorBag={`price-${tier.id}`}
                                options={{ preserveScroll: true }}
                                transform={(values) => ({
                                    unit_price: values.unit_price?.trim() ? values.unit_price : null,
                                })}
                            >
                                {({ errors, processing, isDirty }) => (
                                    <>
                                        <div>
                                            <strong>{tier.label}</strong>
                                            <small>
                                                {tier.units_per_pack} u. por pack
                                                {tier.unit_price_cents !== null &&
                                                    ` · pack ${formatMoney(BigInt(tier.unit_price_cents) * BigInt(tier.units_per_pack), list.currency)}`}
                                            </small>
                                        </div>
                                        <Field label={`${symbol} por unidad · ${tier.label}`} error={errors.unit_price}>
                                            {(input) => (
                                                <TextInput
                                                    {...input}
                                                    name="unit_price"
                                                    inputMode="decimal"
                                                    placeholder="Sin precio"
                                                    defaultValue={majorInput(tier.unit_price_cents, list.currency)}
                                                />
                                            )}
                                        </Field>
                                        <Button variant="secondary" type="submit" disabled={processing || !isDirty}>
                                            Guardar
                                        </Button>
                                    </>
                                )}
                            </Form>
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
