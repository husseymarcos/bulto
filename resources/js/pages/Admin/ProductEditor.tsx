import { Link, router, useForm } from '@inertiajs/react';
import { useRef, type SubmitEvent } from 'react';
import { AdminShell, DeleteRecord, Field, adminUrl, type Workspace } from '../../components/Admin';
import { stockLabels } from './Products';
import { Button, Select, Textarea, TextInput } from '../../components/ui';

type Tier = { id: number; label: string; units_per_pack: number; min_packs: number };
type CatalogProduct = {
    id: number;
    category_id: number | null;
    sku: string;
    name: string;
    description: string | null;
    stock_status: keyof typeof stockLabels;
    active: boolean;
    packaging_tiers?: Tier[];
};

type TierInput = { key: number; id: number; label: string; units_per_pack: string; min_packs: string };

function toTierInput(tier: Tier, key: number): TierInput {
    return { ...tier, key, units_per_pack: String(tier.units_per_pack), min_packs: String(tier.min_packs) };
}

type ProductImage = { id: number; url: string; thumb_url: string };

export default function ProductEditor({
    workspace,
    product,
    categories,
    images = [],
}: {
    workspace: Workspace;
    product: CatalogProduct | null;
    categories: { id: number; name: string }[];
    images?: ProductImage[];
}) {
    const url = adminUrl(workspace, 'products');
    const initialTiers =
        product?.packaging_tiers ?? (product ? [] : [{ id: 0, label: 'Unidad', units_per_pack: 1, min_packs: 1 }]);
    const nextKey = useRef(initialTiers.length);
    const form = useForm({
        category_id: product?.category_id ? String(product.category_id) : '',
        sku: product?.sku ?? '',
        name: product?.name ?? '',
        description: product?.description ?? '',
        stock_status: product?.stock_status ?? 'in_stock',
        active: product?.active ?? true,
        tiers: initialTiers.map(toTierInput),
    });
    const { data, errors, setData, processing } = form;
    const imageUpload = useForm({ image: null as File | null });

    function updateTier(key: number, field: 'label' | 'units_per_pack' | 'min_packs', value: string) {
        setData(
            'tiers',
            data.tiers.map((tier) => (tier.key === key ? { ...tier, [field]: value } : tier)),
        );
    }

    function submit(event: SubmitEvent) {
        event.preventDefault();
        form.transform((values) => ({
            ...values,
            category_id: values.category_id || null,
            description: values.description || null,
            tiers: values.tiers.map(({ id, label, units_per_pack, min_packs }) => ({
                id,
                label,
                units_per_pack,
                min_packs,
            })),
        }));
        if (product) form.put(`${url}/${product.id}`);
        else form.post(url);
    }

    return (
        <AdminShell
            workspace={workspace}
            section="products"
            title={product ? product.name : 'Nuevo producto'}
            action={<Link href={url}>Volver a productos</Link>}
        >
            <form className="admin-editor" onSubmit={submit}>
                <section className="admin-panel" aria-labelledby="product-details">
                    <h2 id="product-details">Datos del producto</h2>
                    <div className="admin-fields">
                        <Field label="Nombre" error={errors.name}>
                            {(input) => (
                                <TextInput
                                    {...input}
                                    required
                                    maxLength={255}
                                    value={data.name}
                                    onChange={(event) => setData('name', event.target.value)}
                                />
                            )}
                        </Field>
                        <Field label="SKU" error={errors.sku}>
                            {(input) => (
                                <TextInput
                                    {...input}
                                    required
                                    maxLength={255}
                                    value={data.sku}
                                    onChange={(event) => setData('sku', event.target.value)}
                                />
                            )}
                        </Field>
                        <Field label="Categoría" error={errors.category_id}>
                            {(input) => (
                                <Select
                                    {...input}
                                    value={data.category_id}
                                    onChange={(event) => setData('category_id', event.target.value)}
                                >
                                    <option value="">Sin categoría</option>
                                    {categories.map((category) => (
                                        <option key={category.id} value={category.id}>
                                            {category.name}
                                        </option>
                                    ))}
                                </Select>
                            )}
                        </Field>
                        <Field label="Stock" error={errors.stock_status}>
                            {(input) => (
                                <Select
                                    {...input}
                                    value={data.stock_status}
                                    onChange={(event) => {
                                        const value = event.target.value;
                                        if (value === 'in_stock' || value === 'low_stock' || value === 'out_of_stock')
                                            setData('stock_status', value);
                                    }}
                                >
                                    {Object.entries(stockLabels).map(([value, label]) => (
                                        <option key={value} value={value}>
                                            {label}
                                        </option>
                                    ))}
                                </Select>
                            )}
                        </Field>
                    </div>
                    <Field label="Descripción" error={errors.description}>
                        {(input) => (
                            <Textarea
                                {...input}
                                placeholder="Ej.: Caja de 12 unidades, ideal para reventa. Material, medidas, colores disponibles…"
                                rows={3}
                                value={data.description}
                                onChange={(event) => setData('description', event.target.value)}
                            />
                        )}
                    </Field>
                    <label className="admin-toggle">
                        <input
                            type="checkbox"
                            checked={data.active}
                            onChange={(event) => setData('active', event.target.checked)}
                        />{' '}
                        Producto activo
                    </label>
                </section>
                <section className="admin-panel" aria-labelledby="product-tiers">
                    <h2 id="product-tiers">Presentaciones</h2>
                    {errors.tiers && (
                        <p className="admin-error" role="alert">
                            {errors.tiers}
                        </p>
                    )}
                    {data.tiers.map((tier, index) => (
                        <fieldset className="admin-tier" key={tier.key}>
                            <legend className="sr-only">Presentación {index + 1}</legend>
                            <Field label="Presentación" error={errors[`tiers.${index}.label`]}>
                                {(input) => (
                                    <TextInput
                                        {...input}
                                        required
                                        maxLength={255}
                                        placeholder="Caja x12"
                                        value={tier.label}
                                        onChange={(event) => updateTier(tier.key, 'label', event.target.value)}
                                    />
                                )}
                            </Field>
                            <Field label="Unidades por pack" error={errors[`tiers.${index}.units_per_pack`]}>
                                {(input) => (
                                    <TextInput
                                        {...input}
                                        type="number"
                                        min={1}
                                        max={2147483647}
                                        required
                                        value={tier.units_per_pack}
                                        onChange={(event) => updateTier(tier.key, 'units_per_pack', event.target.value)}
                                    />
                                )}
                            </Field>
                            <Field label="Mínimo de packs" error={errors[`tiers.${index}.min_packs`]}>
                                {(input) => (
                                    <TextInput
                                        {...input}
                                        type="number"
                                        min={1}
                                        max={2147483647}
                                        required
                                        value={tier.min_packs}
                                        onChange={(event) => updateTier(tier.key, 'min_packs', event.target.value)}
                                    />
                                )}
                            </Field>
                            <Button
                                type="button"
                                variant="danger"
                                onClick={() => {
                                    if (
                                        tier.id &&
                                        !window.confirm(
                                            'Al guardar, se eliminará esta presentación con sus precios. ¿Quitar presentación?',
                                        )
                                    )
                                        return;
                                    form.clearErrors();
                                    setData(
                                        'tiers',
                                        data.tiers.filter((row) => row.key !== tier.key),
                                    );
                                }}
                            >
                                Quitar
                            </Button>
                            {errors[`tiers.${index}.id`] && (
                                <p className="admin-error" role="alert">
                                    {errors[`tiers.${index}.id`]}
                                </p>
                            )}
                        </fieldset>
                    ))}
                    <Button
                        type="button"
                        variant="secondary"
                        onClick={() => {
                            const key = nextKey.current++;
                            setData('tiers', [
                                ...data.tiers,
                                toTierInput({ id: 0, label: '', units_per_pack: 1, min_packs: 1 }, key),
                            ]);
                        }}
                    >
                        Agregar presentación
                    </Button>
                </section>
                <div className="admin-actions">
                    <Button variant="primary" type="submit" disabled={processing}>
                        Guardar producto
                    </Button>
                    <Link href={url}>Cancelar</Link>
                </div>
            </form>
            {product && (
                <section className="admin-panel" aria-labelledby="product-images">
                    <h2 id="product-images">Fotos</h2>
                    {images.length > 0 && (
                        <div className="admin-fields">
                            {images.map((image) => (
                                <figure key={image.id}>
                                    <img src={image.thumb_url} alt="" width={160} />
                                    <figcaption>
                                        <Button
                                            type="button"
                                            variant="danger"
                                            onClick={() => {
                                                if (window.confirm('¿Eliminar esta foto del producto?'))
                                                    router.delete(`${url}/${product.id}/images/${image.id}`);
                                            }}
                                        >
                                            Eliminar
                                        </Button>
                                    </figcaption>
                                </figure>
                            ))}
                        </div>
                    )}
                    <form
                        className="admin-fields"
                        onSubmit={(event) => {
                            event.preventDefault();
                            imageUpload.post(`${url}/${product.id}/images`, {
                                forceFormData: true,
                                preserveScroll: true,
                            });
                        }}
                    >
                        <Field label="Subir foto" error={imageUpload.errors.image}>
                            {(input) => (
                                <input
                                    {...input}
                                    type="file"
                                    accept="image/*"
                                    required
                                    onChange={(event) => imageUpload.setData('image', event.target.files?.[0] ?? null)}
                                />
                            )}
                        </Field>
                        <Button
                            variant="secondary"
                            type="submit"
                            disabled={imageUpload.processing || !imageUpload.data.image}
                        >
                            Subir foto
                        </Button>
                    </form>
                    <p className="admin-muted">
                        La miniatura web optimizada se genera en segundo plano después de subir.
                    </p>
                </section>
            )}
            {product && (
                <DeleteRecord
                    url={`${url}/${product.id}`}
                    label="Eliminar producto"
                    message="¿Eliminar este producto, sus presentaciones y sus precios?"
                />
            )}
        </AdminShell>
    );
}
