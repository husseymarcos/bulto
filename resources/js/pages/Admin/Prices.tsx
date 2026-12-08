import { Form, Link } from '@inertiajs/react';
import { AdminShell, Field, Pagination, adminUrl, type Page, type Workspace } from '../../components/Admin';
import type { PriceList } from './PriceLists';

type Product = { id: number; name: string; sku: string };
type TierPrice = { id: number; label: string; units_per_pack: number; unit_price_cents: string | null };

export default function Prices({
    workspace,
    list,
    products,
    prices,
}: {
    workspace: Workspace;
    list: PriceList;
    products: Page<Product>;
    prices: Record<number, TierPrice[] | undefined>;
}) {
    const url = adminUrl(workspace, `price-lists/${list.id}`);
    return (
        <AdminShell
            workspace={workspace}
            section="price-lists"
            title={list.name}
            action={<Link href={`${url}/edit`}>Editar lista</Link>}
        >
            <p className="admin-context">
                Precio por unidad en centavos de {list.currency}. Dejá el campo vacío y guardá para quitar el precio.
            </p>
            {products.data.length === 0 && (
                <p className="admin-empty">
                    No hay productos en esta página. <Link href={adminUrl(workspace, 'products')}>Ver productos</Link>
                </p>
            )}
            <div className="admin-price-register">
                {products.data.map((product) => (
                    <section key={product.id} aria-labelledby={`price-product-${product.id}`}>
                        <div className="admin-price-product">
                            <h2 id={`price-product-${product.id}`}>{product.name}</h2>
                            <small>{product.sku}</small>
                        </div>
                        {(prices[product.id] ?? []).map((tier) => (
                            <Form
                                key={`${tier.id}:${tier.unit_price_cents}`}
                                className="admin-price-row"
                                action={`${url}/prices/${tier.id}`}
                                method="put"
                                errorBag={`price-${tier.id}`}
                                options={{ preserveScroll: true }}
                                transform={(values) => ({ unit_price_cents: values.unit_price_cents || null })}
                            >
                                {({ errors, processing, isDirty }) => (
                                    <>
                                        <div>
                                            <strong>{tier.label}</strong>
                                            <small>{tier.units_per_pack} u. por pack</small>
                                        </div>
                                        <Field
                                            label={`Centavos por unidad · ${tier.label}`}
                                            error={errors.unit_price_cents}
                                        >
                                            {(input) => (
                                                <input
                                                    {...input}
                                                    name="unit_price_cents"
                                                    inputMode="numeric"
                                                    pattern="[0-9]*"
                                                    maxLength={19}
                                                    placeholder="Sin precio"
                                                    defaultValue={tier.unit_price_cents ?? ''}
                                                />
                                            )}
                                        </Field>
                                        <button
                                            className="admin-secondary"
                                            type="submit"
                                            disabled={processing || !isDirty}
                                        >
                                            Guardar
                                        </button>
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
