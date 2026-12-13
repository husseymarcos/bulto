import { Link, useForm } from '@inertiajs/react';
import { ArrowRight, Upload } from 'lucide-react';
import {
    OnboardingActions,
    OnboardingField,
    OnboardingLayout,
    onboardingInput,
} from '../../components/OnboardingLayout';
import { Button } from '../../components/ui';
import { formatMoneyInput, parseMoneyPreview } from '../../lib/money';

type Tier = { id: number; label: string; units_per_pack: number };
type Product = { name: string; sku: string; packaging_tiers: Tier[] };

function packOf(product: Product | null, prices: Record<number, number>, name: string) {
    const tier = product?.packaging_tiers.find((t) => t.label.startsWith(name));
    return tier
        ? { units: String(tier.units_per_pack), price: formatMoneyInput(prices[tier.id]) }
        : { units: '', price: '' };
}

/** Live savings hint while typing. Display-only: persisted prices go to Go as raw text. */
function savings(unit: string, pack: string) {
    const u = parseMoneyPreview(unit);
    const p = parseMoneyPreview(pack);
    return u && p !== null && p < u ? `−${Number(((u - p) * 100n + u / 2n) / u)}%` : '';
}

const units = (value: string) => (value.trim() ? Number(value) : null);

export default function ProductStep({ product, prices }: { product: Product | null; prices: Record<number, number> }) {
    const unit = packOf(product, prices, 'Unidad');
    const box = packOf(product, prices, 'Caja');
    const pack = packOf(product, prices, 'Bulto');
    const form = useForm({
        name: product?.name ?? '',
        sku: product?.sku ?? '',
        unit_price: unit.price,
        box_units: box.units,
        box_price: box.price,
        pack_units: pack.units,
        pack_price: pack.price,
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
        <OnboardingLayout
            step={2}
            title="Cargá tu primer producto"
            subtitle="Con sus precios por unidad, caja y bulto. Después podés importar el resto."
        >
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
                                            $
                                        </span>
                                        <input
                                            className={`${onboardingInput} h-9 text-right`}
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
                    <Link
                        href="/bienvenida/listo"
                        method="post"
                        data={{ next: 'imports' }}
                        as="button"
                        className="flex cursor-pointer items-center gap-3 rounded-xl border border-dashed border-white/10 px-4 py-3 text-left text-sm text-neutral-400 transition-colors hover:border-white/20 hover:text-neutral-200"
                    >
                        <Upload className="size-4 shrink-0" />
                        <span>
                            ¿Tenés tu lista en Excel? <span className="text-neutral-200">Importala completa</span>
                        </span>
                    </Link>
                </div>
                <OnboardingActions back="/bienvenida/empresa">
                    <Button type="submit" variant="primary" loading={form.processing}>
                        Continuar <ArrowRight className="size-4" />
                    </Button>
                </OnboardingActions>
            </form>
        </OnboardingLayout>
    );
}
