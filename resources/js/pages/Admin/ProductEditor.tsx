import { Link, useForm } from '@inertiajs/react';
import { Camera, ChevronDown, LoaderCircle, Plus, X } from 'lucide-react';
import { useEffect, useRef, useState, type SubmitEvent } from 'react';
import { AdminShell, DeleteRecord, Field, adminUrl, type Workspace } from '../../components/Admin';
import { BuyerProductCard, stockLabels, type StockStatus } from '../../components/Catalog';
import { Button, IconButton, SegmentedControl, Select, Textarea, TextInput } from '../../components/ui';
import { shrinkPhoto } from '../../lib/photo';

type Tier = { id: number; label: string; units_per_pack: number; min_packs: number };
type CatalogProduct = {
    id: number;
    category_id: number | null;
    sku: string;
    name: string;
    description: string | null;
    stock_status: StockStatus;
    active: boolean;
    packaging_tiers?: Tier[];
};

type TierInput = { key: number; id: number; label: string; units_per_pack: string; min_packs: string };

function toTierInput(tier: Tier, key: number): TierInput {
    return { ...tier, key, units_per_pack: String(tier.units_per_pack), min_packs: String(tier.min_packs) };
}

type ProductImage = { id: number; url: string; thumb_url: string };

/** Live preview reusing the buyer card itself, so it cannot drift from the storefront. */
function BuyerPreview({
    name,
    stockStatus,
    active,
    thumbUrl,
    tierLabels,
}: {
    name: string;
    stockStatus: StockStatus;
    active: boolean;
    thumbUrl: string | null;
    tierLabels: string[];
}) {
    const labels = tierLabels.map((label) => label.trim()).filter(Boolean);
    return (
        <>
            <BuyerProductCard
                name={name}
                stockStatus={stockStatus}
                thumbUrl={thumbUrl}
                tierLabels={labels}
                nameFallback="Nombre del producto"
                tiersFallback="Sin presentaciones"
            />
            {!active && <p className="admin-muted">Inactivo: no aparece en el catálogo del comprador.</p>}
        </>
    );
}

const commonTiers = ['Unidad', 'Caja', 'Bulto'];
const stockOptions = (Object.keys(stockLabels) as StockStatus[]).map((value) => ({ value, label: stockLabels[value] }));

// 16px text keeps iOS from zooming into a field; 44px is a comfortable tap on a phone.
const touch = 'max-lg:h-11! max-lg:text-base!';

/** The one photo buyers see. The file travels with the rest of the form when it is saved. */
function PhotoPicker({
    src,
    busy,
    error,
    onPick,
    onRemove,
}: {
    src: string | null;
    busy: boolean;
    error?: string;
    onPick: (file: File) => void;
    onRemove: () => void;
}) {
    const input = useRef<HTMLInputElement>(null);
    const open = () => input.current?.click();
    return (
        <div
            onDragOver={(event) => event.preventDefault()}
            onDrop={(event) => {
                event.preventDefault();
                const file = event.dataTransfer.files[0];
                if (file) onPick(file);
            }}
        >
            <input
                ref={input}
                type="file"
                accept="image/*"
                className="hidden"
                aria-label="Foto del producto"
                onChange={(event) => {
                    const file = event.target.files?.[0];
                    // Lets the same file be chosen again after removing it.
                    event.target.value = '';
                    if (file) onPick(file);
                }}
            />
            {src || busy ? (
                <div className="flex items-center gap-4">
                    <button
                        type="button"
                        onClick={open}
                        disabled={busy}
                        aria-label="Cambiar foto"
                        className="gloss-inset relative grid size-28 shrink-0 cursor-pointer place-items-center overflow-hidden rounded-xl"
                    >
                        {busy ? (
                            <LoaderCircle className="size-6 animate-spin text-neutral-400" aria-hidden />
                        ) : (
                            src && <img src={src} alt="" className="absolute inset-0 size-full object-cover" />
                        )}
                    </button>
                    {busy ? (
                        <p className="admin-muted" role="status">
                            Preparando la foto…
                        </p>
                    ) : (
                        <div className="grid justify-items-start gap-2">
                            <Button className={touch} onClick={open}>
                                Cambiar foto
                            </Button>
                            <Button className={touch} variant="ghost" onClick={onRemove}>
                                Quitar
                            </Button>
                        </div>
                    )}
                </div>
            ) : (
                <button
                    type="button"
                    onClick={open}
                    className="flex min-h-28 w-full cursor-pointer items-center justify-center gap-3 rounded-xl border border-dashed border-neutral-600 px-4 text-left transition hover:bg-white/5 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-400"
                >
                    <Camera className="size-7 shrink-0 text-neutral-400" strokeWidth={1.6} aria-hidden />
                    <span className="grid gap-0.5">
                        <span className="text-base font-medium text-neutral-100">Agregar foto</span>
                        <span className="text-sm text-neutral-400">Sacala ahora o elegila de la galería</span>
                    </span>
                </button>
            )}
            {error && (
                <p className="admin-error mt-2" role="alert">
                    {error}
                </p>
            )}
        </div>
    );
}

export default function ProductEditor({
    workspace,
    product,
    categories,
    images,
}: {
    workspace: Workspace;
    product: CatalogProduct | null;
    categories: { id: number; name: string }[];
    images: ProductImage[] | null;
}) {
    const url = adminUrl(workspace, 'products');
    const initialTiers = product?.packaging_tiers?.length
        ? product.packaging_tiers
        : [{ id: 0, label: 'Unidad', units_per_pack: 1, min_packs: 1 }];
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
        remove_image_id: null as number | null,
    });
    const { data, errors, setData, processing } = form;

    const saved = images?.[0];
    const [preview, setPreview] = useState<string | null>(null);
    const [preparing, setPreparing] = useState(false);
    const latestPick = useRef(0);
    const formElement = useRef<HTMLFormElement>(null);
    const photo = preview ?? (data.remove_image_id ? null : (saved?.thumb_url ?? null));

    useEffect(
        () => () => {
            if (preview) URL.revokeObjectURL(preview);
        },
        [preview],
    );

    async function pickPhoto(file: File) {
        const pick = ++latestPick.current;
        setPreparing(true);
        const light = await shrinkPhoto(file);
        if (pick !== latestPick.current) return;
        setPreparing(false);
        setPreview(URL.createObjectURL(light));
        setData((current) => ({ ...current, image: light, remove_image_id: null }));
        form.clearErrors('image');
    }

    /** Drops a photo that was just picked, back to the saved one; only then does it remove the saved one. */
    function removePhoto() {
        setPreview(null);
        setData((current) => ({
            ...current,
            image: null,
            remove_image_id: current.image ? null : (saved?.id ?? null),
        }));
        form.clearErrors('image');
    }

    const [minimums, setMinimums] = useState(() => initialTiers.some((tier) => tier.min_packs > 1));
    const [focusTier, setFocusTier] = useState<number | null>(null);
    const showMinimums = minimums || data.tiers.some((_, index) => errors[`tiers.${index}.min_packs`]);

    function addTier(label: string) {
        const key = nextKey.current++;
        const units_per_pack = label === 'Unidad' ? '1' : '';
        setData('tiers', [...data.tiers, { key, id: 0, label, units_per_pack, min_packs: '1' }]);
        setFocusTier(key);
    }

    function updateTier(key: number, field: 'label' | 'units_per_pack' | 'min_packs', value: string) {
        setData(
            'tiers',
            data.tiers.map((tier) => (tier.key === key ? { ...tier, [field]: value } : tier)),
        );
    }

    function removeTier(tier: TierInput) {
        if (
            tier.id &&
            !window.confirm('Al guardar, se eliminará esta presentación con sus precios. ¿Quitar presentación?')
        )
            return;
        form.clearErrors();
        setData(
            'tiers',
            data.tiers.filter((row) => row.key !== tier.key),
        );
    }

    const [more, setMore] = useState(false);
    const moreHasErrors = Boolean(errors.category_id || errors.description || errors.sku || errors.active);
    const showMore = more || moreHasErrors;
    const moreSummary = [
        categories.find((category) => String(category.id) === data.category_id)?.name,
        data.sku,
        !data.active && 'Oculto del catálogo',
    ]
        .filter(Boolean)
        .join(' · ');

    // The save bar is always in reach, so the field that failed may be off screen.
    function showFirstError() {
        setTimeout(() => {
            formElement.current
                ?.querySelector('[aria-invalid="true"], [role="alert"]')
                ?.scrollIntoView({ block: 'center' });
        });
    }

    function submit(event: SubmitEvent) {
        event.preventDefault();
        if (preparing) return;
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
            ...(image ? { image } : {}),
        }));
        const options = { preserveScroll: 'errors' as const, onError: showFirstError };
        if (product) form.put(`${url}/${product.id}`, options);
        else form.post(url, options);
    }

    return (
        <AdminShell
            workspace={workspace}
            section="products"
            title={product ? product.name : 'Nuevo producto'}
            action={<Link href={url}>Volver a productos</Link>}
        >
            <form ref={formElement} className="admin-editor-split" onSubmit={submit}>
                <div className="grid min-w-0 gap-4">
                    <section className="admin-panel" aria-label="Producto">
                        <PhotoPicker
                            src={photo}
                            busy={preparing}
                            error={
                                errors.image && 'No pudimos usar esa foto. Probá con otra en JPG o PNG, de hasta 10 MB.'
                            }
                            onPick={(file) => void pickPhoto(file)}
                            onRemove={removePhoto}
                        />
                        <Field label="Nombre" error={errors.name}>
                            {(input) => (
                                <TextInput
                                    {...input}
                                    className={touch}
                                    required
                                    maxLength={255}
                                    placeholder="Ej.: Termo de acero 1 L"
                                    autoComplete="off"
                                    value={data.name}
                                    onChange={(event) => setData('name', event.target.value)}
                                />
                            )}
                        </Field>
                        <div className="admin-field">
                            <span className="text-sm font-medium text-neutral-300">Stock</span>
                            <SegmentedControl
                                fill
                                label="Stock"
                                options={stockOptions}
                                value={data.stock_status}
                                onChange={(value) => setData('stock_status', value)}
                            />
                            {errors.stock_status && (
                                <p className="admin-error" role="alert">
                                    {errors.stock_status}
                                </p>
                            )}
                        </div>
                    </section>

                    <section className="admin-panel" aria-labelledby="product-tiers">
                        <h2 id="product-tiers">¿Cómo lo vendés?</h2>
                        {errors.tiers && (
                            <p className="admin-error" role="alert">
                                {errors.tiers}
                            </p>
                        )}
                        <div className="grid gap-3">
                            <div
                                className="grid grid-cols-[minmax(0,1fr)_5.5rem_2.75rem] gap-2 text-sm text-neutral-400"
                                aria-hidden
                            >
                                <span>Presentación</span>
                                <span>Unidades</span>
                            </div>
                            {data.tiers.map((tier, index) => {
                                const name = tier.label.trim() || `presentación ${index + 1}`;
                                const invalid = (field: keyof Omit<TierInput, 'key'>) =>
                                    errors[`tiers.${index}.${field}`] ? true : undefined;
                                const rowErrors = (['label', 'units_per_pack', 'min_packs', 'id'] as const)
                                    .map((field) => errors[`tiers.${index}.${field}`])
                                    .filter(Boolean);
                                const adding = tier.key === focusTier;
                                return (
                                    <fieldset
                                        key={tier.key}
                                        className="grid min-w-0 grid-cols-[minmax(0,1fr)_5.5rem_2.75rem] items-center gap-2"
                                    >
                                        <legend className="sr-only">Presentación {index + 1}</legend>
                                        <TextInput
                                            className={touch}
                                            aria-label="Presentación"
                                            aria-invalid={invalid('label')}
                                            required
                                            maxLength={255}
                                            placeholder="Ej.: Pack"
                                            autoFocus={adding && !tier.label}
                                            value={tier.label}
                                            onChange={(event) => updateTier(tier.key, 'label', event.target.value)}
                                        />
                                        <TextInput
                                            className={touch}
                                            aria-label={`Unidades por ${name}`}
                                            aria-invalid={invalid('units_per_pack')}
                                            type="number"
                                            inputMode="numeric"
                                            min={1}
                                            max={2147483647}
                                            required
                                            placeholder="12"
                                            autoFocus={adding && tier.label !== '' && tier.units_per_pack === ''}
                                            value={tier.units_per_pack}
                                            onChange={(event) =>
                                                updateTier(tier.key, 'units_per_pack', event.target.value)
                                            }
                                        />
                                        {data.tiers.length > 1 && (
                                            <IconButton
                                                label={`Quitar ${name}`}
                                                className="size-11!"
                                                onClick={() => removeTier(tier)}
                                            >
                                                <X />
                                            </IconButton>
                                        )}
                                        {showMinimums && (
                                            <label className="col-span-full grid grid-cols-[minmax(0,1fr)_5.5rem_2.75rem] items-center gap-2 text-sm text-neutral-400">
                                                <span className="truncate text-right">Mínimo</span>
                                                <TextInput
                                                    className={touch}
                                                    aria-label={`Mínimo por pedido de ${name}`}
                                                    aria-invalid={invalid('min_packs')}
                                                    type="number"
                                                    inputMode="numeric"
                                                    min={1}
                                                    max={2147483647}
                                                    required
                                                    value={tier.min_packs}
                                                    onChange={(event) =>
                                                        updateTier(tier.key, 'min_packs', event.target.value)
                                                    }
                                                />
                                            </label>
                                        )}
                                        {rowErrors.map((message) => (
                                            <p key={message} className="admin-error col-span-full" role="alert">
                                                {message}
                                            </p>
                                        ))}
                                    </fieldset>
                                );
                            })}
                        </div>
                        <div className="flex flex-wrap gap-2">
                            {commonTiers
                                .filter(
                                    (label) =>
                                        !data.tiers.some((tier) =>
                                            tier.label.trim().toLowerCase().startsWith(label.toLowerCase()),
                                        ),
                                )
                                .map((label) => (
                                    <Button
                                        key={label}
                                        className={touch}
                                        icon={<Plus className="size-4" aria-hidden />}
                                        onClick={() => addTier(label)}
                                    >
                                        {label}
                                    </Button>
                                ))}
                            <Button
                                className={touch}
                                icon={<Plus className="size-4" aria-hidden />}
                                onClick={() => addTier('')}
                            >
                                Otra
                            </Button>
                            {!showMinimums && (
                                <Button className={touch} variant="ghost" onClick={() => setMinimums(true)}>
                                    Pedir un mínimo
                                </Button>
                            )}
                        </div>
                    </section>

                    <section className="admin-panel">
                        <h2>
                            <button
                                type="button"
                                aria-expanded={showMore}
                                aria-controls="product-more"
                                disabled={moreHasErrors}
                                onClick={() => setMore(!showMore)}
                                className="flex min-h-11 w-full cursor-pointer items-center justify-between gap-3 text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-400"
                            >
                                <span className="grid min-w-0 gap-0.5">
                                    <span>Más datos (opcional)</span>
                                    {!showMore && (
                                        <span className="truncate text-sm font-normal text-neutral-400">
                                            {moreSummary || 'Categoría, descripción y código'}
                                        </span>
                                    )}
                                </span>
                                <ChevronDown
                                    className={`size-5 shrink-0 text-neutral-400 ${showMore ? 'rotate-180' : ''}`}
                                    aria-hidden
                                />
                            </button>
                        </h2>
                        {/* Hidden by class: it carries `grid`, which would beat the hidden attribute. */}
                        <div id="product-more" className={showMore ? 'grid gap-4' : 'hidden'}>
                            {categories.length > 0 && (
                                <Field label="Categoría" error={errors.category_id}>
                                    {(input) => (
                                        <Select
                                            {...input}
                                            className="max-lg:[&>button]:h-11 max-lg:[&>button]:text-base"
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
                            )}
                            <Field label="Descripción" error={errors.description}>
                                {(input) => (
                                    <Textarea
                                        {...input}
                                        className="max-lg:text-base!"
                                        placeholder="Material, medidas, colores…"
                                        rows={3}
                                        value={data.description}
                                        onChange={(event) => setData('description', event.target.value)}
                                    />
                                )}
                            </Field>
                            <Field label="Código (SKU)" error={errors.sku}>
                                {(input) => (
                                    <TextInput
                                        {...input}
                                        className={touch}
                                        maxLength={255}
                                        placeholder="Si lo dejás vacío, lo armamos nosotros"
                                        autoComplete="off"
                                        value={data.sku}
                                        onChange={(event) => setData('sku', event.target.value)}
                                    />
                                )}
                            </Field>
                            <label className="admin-toggle min-h-11!">
                                <input
                                    type="checkbox"
                                    checked={data.active}
                                    onChange={(event) => setData('active', event.target.checked)}
                                />{' '}
                                Mostrar en el catálogo
                            </label>
                        </div>
                    </section>

                    <div className="admin-save-bar">
                        <Button
                            className={`${touch} max-lg:w-full`}
                            variant="primary"
                            type="submit"
                            loading={processing}
                            disabled={preparing}
                        >
                            Guardar producto
                        </Button>
                    </div>
                </div>
                <aside className="admin-panel admin-preview max-lg:hidden" aria-labelledby="product-preview">
                    <h2 id="product-preview">Vista del comprador</h2>
                    <BuyerPreview
                        name={data.name}
                        stockStatus={data.stock_status}
                        active={data.active}
                        thumbUrl={photo}
                        tierLabels={data.tiers.map((tier) => tier.label)}
                    />
                    <p className="admin-muted">
                        Así se ve la tarjeta en el catálogo. Los precios se cargan desde las listas de precios.
                    </p>
                </aside>
            </form>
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
