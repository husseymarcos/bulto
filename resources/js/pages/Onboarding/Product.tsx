import { useForm } from '@inertiajs/react';
import { ArrowRight } from '../../components/icons';
import { useState } from 'react';
import {
    OnboardingActions,
    OnboardingField,
    OnboardingLayout,
    onboardingInput,
} from '../../components/OnboardingLayout';
import { OnboardingImport, type WizardImport } from '../../components/OnboardingImport';
import { Button, SegmentedControl } from '../../components/ui';
import { currencySymbol, formatMoneyInput, parseMoneyPreview } from '../../lib/money';

type Pack = { units: number; cents: number | null };
type Product = { name: string; sku: string; unit_cents: number | null; box: Pack | null; pack: Pack | null };

/** Live savings hint while typing. Display-only: persisted prices go to Go as raw text. */
function savings(unit: string, pack: string) {
    const u = parseMoneyPreview(unit);
    const p = parseMoneyPreview(pack);
    return u && p !== null && p < u ? `−${Number(((u - p) * 100n + u / 2n) / u)}%` : '';
}

const units = (value: string) => (value.trim() ? Number(value) : null);

export default function ProductStep({
    product,
    currency,
    import: latest,
}: {
    product: Product | null;
    /** The currency typed prices are stored in. */
    currency: string;
    import: WizardImport | null;
}) {
    const [mode, setMode] = useState<'excel' | 'manual'>(product && !latest ? 'manual' : 'excel');
    return (
        <OnboardingLayout
            step={2}
            title="Cargá tus productos"
            subtitle="Subí la lista que ya tenés o empezá con un solo producto."
        >
            <div className="mb-6">
                <SegmentedControl
                    label="Cómo cargar los productos"
                    value={mode}
                    onChange={setMode}
                    options={[
                        { value: 'excel', label: 'Subir Excel' },
                        { value: 'manual', label: 'Cargar a mano' },
                    ]}
                />
            </div>
            {mode === 'excel' ? (
                <OnboardingImport latest={latest} />
            ) : (
                <ProductForm product={product} currency={currency} />
            )}
        </OnboardingLayout>
    );
}

function ProductForm({ product, currency }: { product: Product | null; currency: string }) {
    const form = useForm({
        name: product?.name ?? '',
        sku: product?.sku ?? '',
        unit_price: formatMoneyInput(product?.unit_cents),
        box_units: String(product?.box?.units ?? ''),
        box_price: formatMoneyInput(product?.box?.cents),
        pack_units: String(product?.pack?.units ?? ''),
        pack_price: formatMoneyInput(product?.pack?.cents),
    });
    const { data } = form;
    const errors = form.errors;

    const rows = [
        { label: 'Unidad', units: null, unitsKey: null, priceKey: 'unit_price', error: errors.unit_price },
        {
            label: 'Caja',
            units: data.box_units,
            unitsKey: 'box_units',
            priceKey: 'box_price',
            error: errors.box_units ?? errors.box_price,
        },
        {
            label: 'Bulto',
            units: data.pack_units,
            unitsKey: 'pack_units',
            priceKey: 'pack_price',
            error: errors.pack_units ?? errors.pack_price,
        },
    ] as const;

    return (
        <form
            onSubmit={(event) => {
                event.preventDefault();
                // Prices stay raw major-unit text; Go parses them to cents.
                form.transform((d) => ({
                    name: d.name,
                    sku: d.sku,
                    unit_price: d.unit_price,
                    box_units: units(d.box_units),
                    box_price: d.box_price,
                    pack_units: units(d.pack_units),
                    pack_price: d.pack_price,
                }));
                form.post('/bienvenida/producto');
            }}
        >
            <div className="grid gap-5">
                <div className="grid grid-cols-[1fr_120px] gap-3">
                    <OnboardingField label="Producto" error={errors.name}>
                        <input
                            className={onboardingInput}
                            value={data.name}
                            onChange={(event) => form.setData('name', event.target.value)}
                            placeholder="Termo acero inoxidable 1 L"
                            aria-invalid={errors.name ? true : undefined}
                            required
                            autoFocus
                        />
                    </OnboardingField>
                    <OnboardingField label="SKU" error={errors.sku}>
                        <input
                            className={`${onboardingInput} font-mono`}
                            value={data.sku}
                            onChange={(event) => form.setData('sku', event.target.value)}
                            placeholder="TR-1000"
                            aria-invalid={errors.sku ? true : undefined}
                            required
                        />
                    </OnboardingField>
                </div>
                <div className="gloss overflow-hidden rounded-xl">
                    <div className="grid grid-cols-[1fr_84px_128px] gap-3 border-b border-white/5 px-4 py-2.5 text-[11px] font-medium tracking-wide text-neutral-500 uppercase">
                        <span>Empaque</span>
                        <span className="text-center">Unidades</span>
                        <span className="text-right">Precio c/u</span>
                    </div>
                    {rows.map((row) => (
                        <div key={row.label} className="border-b border-white/5 px-4 py-2.5 last:border-0">
                            <div className="grid grid-cols-[1fr_84px_128px] items-center gap-3">
                                <span className="text-sm text-neutral-200">
                                    {row.label}{' '}
                                    {row.label !== 'Unidad' && (
                                        <span className="ml-1 text-xs text-emerald-400">
                                            {savings(data.unit_price, data[row.priceKey])}
                                        </span>
                                    )}
                                </span>
                                {row.unitsKey ? (
                                    <input
                                        className={`${onboardingInput} h-9 text-center`}
                                        value={row.units ?? ''}
                                        onChange={(event) =>
                                            form.setData(row.unitsKey, event.target.value.replace(/\D/g, ''))
                                        }
                                        placeholder={row.label === 'Caja' ? '6' : '24'}
                                        inputMode="numeric"
                                        aria-label={`Unidades por ${row.label.toLowerCase()}`}
                                    />
                                ) : (
                                    <span className="text-center text-sm text-neutral-500">1</span>
                                )}
                                <div className="relative">
                                    <span className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-sm text-neutral-500">
                                        {currencySymbol(currency)}
                                    </span>
                                    <input
                                        className={`${onboardingInput} h-9 text-right ${currency === 'USD' ? 'pl-10' : ''}`}
                                        value={data[row.priceKey]}
                                        onChange={(event) => form.setData(row.priceKey, event.target.value)}
                                        inputMode="decimal"
                                        aria-label={`Precio por unidad en ${row.label.toLowerCase()}`}
                                        aria-invalid={row.error ? true : undefined}
                                        required={row.label === 'Unidad'}
                                    />
                                </div>
                            </div>
                            {row.error && <p className="mt-1.5 text-xs text-red-400">{row.error}</p>}
                        </div>
                    ))}
                </div>
                <p className="text-xs text-neutral-500">
                    Caja y bulto son opcionales. El comprador elige el empaque y paga el precio por unidad de ese
                    empaque.
                </p>
            </div>
            <OnboardingActions back="/bienvenida/empresa">
                <Button type="submit" variant="primary" loading={form.processing}>
                    Continuar <ArrowRight className="size-4" />
                </Button>
            </OnboardingActions>
        </form>
    );
}
