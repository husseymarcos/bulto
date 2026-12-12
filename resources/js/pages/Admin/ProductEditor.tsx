import { Link, router, useForm } from '@inertiajs/react';
import { ImagePlus } from 'lucide-react';
import { useEffect, useRef, useState, type SubmitEvent } from 'react';
import { AdminShell, DeleteRecord, Field, adminUrl, type Workspace } from '../../components/Admin';
import { ProductImage } from '../../components/Catalog';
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

/** Live preview of the buyer catalog card, mirroring the markup in Catalog/Show. */
function BuyerPreview({
    name,
    stockStatus,
    active,
    thumbUrl,
    tierLabels,
}: {
    name: string;
    stockStatus: keyof typeof stockLabels;
    active: boolean;
    thumbUrl: string | null;
    tierLabels: string[];
}) {
    const labels = tierLabels.map((label) => label.trim()).filter(Boolean);
    return (
        <>
            <div className="gloss grid content-start gap-2.5 rounded-xl p-2">
                <span className="relative block">
                    <ProductImage
                        src={thumbUrl}
                        className={`aspect-square w-full rounded-lg ${stockStatus === 'out_of_stock' ? 'opacity-50' : ''}`}
                    />
                    {stockStatus !== 'in_stock' && (
                        <span className="absolute top-2 left-2 rounded-md bg-neutral-950/85 px-2 py-1 text-[11px] font-medium text-neutral-200 backdrop-blur">
                            {stockLabels[stockStatus]}
                        </span>
                    )}
                </span>
                <span className="grid gap-1 px-1 pb-1">
                    <span
                        className={`line-clamp-2 min-h-10 text-sm leading-5 font-medium ${name.trim() ? 'text-white' : 'text-neutral-500'}`}
                    >
                        {name.trim() || 'Nombre del producto'}
                    </span>
                    <span className="text-xs text-neutral-500">
                        {labels.length > 0 ? labels.join(' · ') : 'Sin presentaciones'}
                    </span>
                </span>
            </div>
            {!active && <p className="admin-muted">Inactivo: no aparece en el catálogo del comprador.</p>}
        </>
    );
}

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
        image: null as File | null,
    });
    const { data, errors, setData, processing } = form;
    const imageUpload = useForm({ image: null as File | null });
    const [pendingPreview, setPendingPreview] = useState<string | null>(null);
    const pendingPreviewRef = useRef<string | null>(null);
    const pendingInput = useRef<HTMLInputElement>(null);

    useEffect(
        () => () => {
            if (pendingPreviewRef.current) URL.revokeObjectURL(pendingPreviewRef.current);
        },
        [],
    );

    function choosePendingImage(file: File | null) {
        if (pendingPreviewRef.current) URL.revokeObjectURL(pendingPreviewRef.current);
        const preview = file ? URL.createObjectURL(file) : null;
        pendingPreviewRef.current = preview;
        setPendingPreview(preview);
        form.setData('image', file);
        form.clearErrors('image');
        if (pendingInput.current) pendingInput.current.value = '';
    }

    function updateTier(key: number, field: 'label' | 'units_per_pack' | 'min_packs', value: string) {
        setData(
            'tiers',
            data.tiers.map((tier) => (tier.key === key ? { ...tier, [field]: value } : tier)),
        );
    }

    function submit(event: SubmitEvent) {
        event.preventDefault();
        form.transform(({ image, ...values }) => ({
            ...values,
            category_id: values.category_id || null,
            description: values.description || null,
            tiers: values.tiers.map(({ id, label, units_per_pack, min_packs }) => ({
                id,
                label,
                units_per_pack,
                min_packs,
            })),
            ...(product || !image ? {} : { image }),
        }));
        if (product) form.put(`${url}/${product.id}`);
        else form.post(url, { forceFormData: true });
    }

    return (
        <AdminShell
            workspace={workspace}
            section="products"
            title={product ? product.name : 'Nuevo producto'}
            action={<Link href={url}>Volver a productos</Link>}
        >
            <div className="grid gap-4">
                <form id="product-form" className="admin-editor-split" onSubmit={submit}>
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
                                            if (
                                                value === 'in_stock' ||
                                                value === 'low_stock' ||
                                                value === 'out_of_stock'
                                            )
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
                                            onChange={(event) =>
                                                updateTier(tier.key, 'units_per_pack', event.target.value)
                                            }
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
                    {!product && (
                        <section className="admin-panel" aria-labelledby="product-image">
                            <h2 id="product-image">Foto (opcional)</h2>
                            <div
                                className="grid gap-3"
                                onDragOver={(event) => event.preventDefault()}
                                onDrop={(event) => {
                                    event.preventDefault();
                                    choosePendingImage(event.dataTransfer.files?.[0] ?? null);
                                }}
                            >
                                <input
                                    ref={pendingInput}
                                    type="file"
                                    accept="image/*"
                                    className="hidden"
                                    aria-label="Foto del producto (opcional)"
                                    onChange={(event) => choosePendingImage(event.target.files?.[0] ?? null)}
                                />
                                {pendingPreview ? (
                                    <div className="flex flex-wrap items-center gap-2.5">
                                        <Button
                                            type="button"
                                            variant="secondary"
                                            onClick={() => pendingInput.current?.click()}
                                        >
                                            Cambiar foto
                                        </Button>
                                        <Button type="button" variant="danger" onClick={() => choosePendingImage(null)}>
                                            Quitar foto
                                        </Button>
                                    </div>
                                ) : (
                                    <>
                                        <div>
                                            <Button
                                                type="button"
                                                variant="secondary"
                                                icon={<ImagePlus className="size-4" aria-hidden />}
                                                onClick={() => pendingInput.current?.click()}
                                            >
                                                Elegir foto
                                            </Button>
                                        </div>
                                        <p className="admin-muted">
                                            Arrastrá una imagen acá o elegila desde tu dispositivo. La miniatura web se
                                            genera al guardar, igual que en la edición.
                                        </p>
                                    </>
                                )}
                                {errors.image && (
                                    <p className="admin-error" role="alert">
                                        {errors.image}
                                    </p>
                                )}
                            </div>
                        </section>
                    )}
                    <aside className="admin-panel admin-preview" aria-labelledby="product-preview">
                        <h2 id="product-preview">Vista del comprador</h2>
                        <BuyerPreview
                            name={data.name}
                            stockStatus={data.stock_status}
                            active={data.active}
                            thumbUrl={pendingPreview ?? images[0]?.thumb_url ?? null}
                            tierLabels={data.tiers.map((tier) => tier.label)}
                        />
                        <p className="admin-muted">
                            Así se ve la tarjeta en el catálogo. Los precios se cargan desde las listas de precios.
                        </p>
                    </aside>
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
                                        onChange={(event) =>
                                            imageUpload.setData('image', event.target.files?.[0] ?? null)
                                        }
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
                <div className="admin-actions">
                    <Button variant="primary" type="submit" form="product-form" disabled={processing}>
                        Guardar producto
                    </Button>
                    <Link href={url}>Cancelar</Link>
                </div>
                {product && (
                    <section className="admin-panel admin-danger" aria-labelledby="product-danger">
                        <h2 id="product-danger">Zona de peligro</h2>
                        <p className="admin-muted">
                            Al eliminar el producto se borran también sus presentaciones y sus precios.
                        </p>
                        <DeleteRecord
                            url={`${url}/${product.id}`}
                            label="Eliminar producto"
                            message="¿Eliminar este producto, sus presentaciones y sus precios?"
                        />
                    </section>
                )}
            </div>
        </AdminShell>
    );
}
