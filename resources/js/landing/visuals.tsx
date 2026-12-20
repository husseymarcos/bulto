import { Check, Minus, Plus, Send, X } from 'lucide-react';
import { useState } from 'react';
import { Logo } from '../components/Logo';
import { Badge, Count, SegmentedControl, StatusDot, Switch } from '../components/ui';
import { formatMoney } from '../lib/money';
import { focus } from './chrome';

// Every number on the landing is illustrative demo data, kept in integer cents like the app.
const money = (cents: number) => formatMoney(cents, 'ARS');

type Tier = { name: string; units: number; unitCents: number; minPacks: number };

const products: { sku: string; name: string; tiers: Tier[] }[] = [
    {
        sku: 'AND-001',
        name: 'Tornillo autoperforante 8x1"',
        tiers: [
            { name: 'Unidad', units: 1, unitCents: 4500, minPacks: 6 },
            { name: 'Caja x12', units: 12, unitCents: 4140, minPacks: 1 },
            { name: 'Bulto x48', units: 48, unitCents: 3825, minPacks: 1 },
        ],
    },
    {
        sku: 'AND-002',
        name: 'Cinta de teflón 1/2"',
        tiers: [
            { name: 'Unidad', units: 1, unitCents: 38000, minPacks: 1 },
            { name: 'Caja x12', units: 12, unitCents: 34960, minPacks: 1 },
            { name: 'Bulto x48', units: 48, unitCents: 32300, minPacks: 1 },
        ],
    },
    {
        sku: 'AND-005',
        name: 'Lavandina concentrada 1 L',
        tiers: [
            { name: 'Unidad', units: 1, unitCents: 89000, minPacks: 1 },
            { name: 'Caja x12', units: 12, unitCents: 81880, minPacks: 1 },
            { name: 'Bulto x48', units: 48, unitCents: 75650, minPacks: 1 },
        ],
    },
];

/** The inset well that holds a card's illustration. */
export function Well({ children, className = '' }: { children: React.ReactNode; className?: string }) {
    return <div className={`gloss-inset rounded-lg p-4 ${className}`}>{children}</div>;
}

export function ImportResult() {
    const rows = [
        { row: 2, sku: 'AND-001', ok: true },
        { row: 3, sku: 'AND-002', ok: true },
        { row: 4, sku: 'AND-0O3', ok: false, error: 'Precio vacío en Caja x12' },
        { row: 5, sku: 'AND-004', ok: true },
    ];
    return (
        <div className="grid gap-2 font-mono text-[11.5px]">
            <div className="flex justify-between text-neutral-500">
                <span>catalogo-marzo.xlsx</span>
                <span>312 filas</span>
            </div>
            {rows.map((r) => (
                <div key={r.row} className="flex items-center gap-2">
                    <span className="w-5 text-neutral-600">{r.row}</span>
                    {r.ok ? <Check className="size-3.5 text-neutral-400" /> : <X className="size-3.5 text-red-400" />}
                    <span className={`shrink-0 ${r.ok ? 'text-neutral-300' : 'text-red-300'}`}>{r.sku}</span>
                    {r.error && <span className="truncate text-red-400/80">{r.error}</span>}
                </div>
            ))}
        </div>
    );
}

export function SharePreview() {
    return (
        <div className="rounded-lg [--color-white:#fff] bg-[#0b141a] p-2.5">
            <div className="ml-auto max-w-[15rem] rounded-lg rounded-tr-sm bg-[#005c4b] p-1.5">
                <div className="flex gap-2.5 rounded-md bg-black/25 p-2">
                    <Logo className="size-10" />
                    <div className="min-w-0">
                        <p className="truncate text-xs font-medium text-white">Distribuidora Andina</p>
                        <p className="truncate text-[11px] text-white/60">Lista Mayorista · 148 productos</p>
                        <p className="truncate text-[11px] text-white/40">bulto.app/c/7Kq2…</p>
                    </div>
                </div>
                <p className="px-1 pt-1.5 text-xs text-[#e9edef]">Hola Martín, te paso la lista actualizada 👇</p>
            </div>
        </div>
    );
}

export function IncomingOrder() {
    return (
        <div className="rounded-lg bg-[#0b141a] p-2.5">
            <div className="max-w-[16rem] rounded-lg rounded-tl-sm bg-[#202c33] p-2.5 font-mono text-[11px] leading-relaxed whitespace-pre-line text-[#e9edef]">
                {[
                    '*Nuevo pedido* de Martín Gómez',
                    '1. AND-001 · 2 × Caja x12',
                    '2. AND-002 · 1 × Bulto x48',
                    `*Total: ${money(1649760)}*`,
                ].join('\n')}
            </div>
        </div>
    );
}

export function LinkSettings() {
    const [prices, setPrices] = useState(true);
    const [pin, setPin] = useState(false);
    return (
        <div className="grid gap-3 text-sm">
            <label className="flex items-center justify-between text-neutral-300">
                Mostrar precios
                <Switch label="Mostrar precios" checked={prices} onChange={setPrices} />
            </label>
            <label className="flex items-center justify-between text-neutral-300">
                Pedir PIN
                <Switch label="Pedir PIN" checked={pin} onChange={setPin} />
            </label>
        </div>
    );
}

export function PackSnap() {
    return (
        <div className="grid gap-2 font-mono text-xs">
            <div className="flex justify-between text-neutral-500">
                <span>Pidió</span>
                <span>20 u.</span>
            </div>
            <div className="flex justify-between text-white">
                <span>Se envía</span>
                <span>2 × Caja x12 = 24 u.</span>
            </div>
            <div className="mt-1 flex justify-between border-t border-white/5 pt-2 text-neutral-300">
                <span>Subtotal</span>
                <span>{money(99360)}</span>
            </div>
        </div>
    );
}

export function PriceUpdate() {
    return (
        <div className="grid gap-2 font-mono text-xs">
            <div className="flex justify-between text-neutral-300">
                <span>Bulto x48</span>
                <span>
                    <span className="text-neutral-600 line-through">{money(3825)}</span> {money(3990)}
                </span>
            </div>
            <div className="flex items-center justify-between border-t border-white/5 pt-2 text-neutral-500">
                <span>Links actualizados</span>
                <span className="flex items-center gap-1.5 text-neutral-200">
                    <StatusDot tone="accent" /> 23 de 23
                </span>
            </div>
        </div>
    );
}

type Line = { tier: number; packs: number };

/** The buyer's catalog in a phone: real tier and minimum logic, with the order message underneath. */
export function BuyerPhone() {
    const [lines, setLines] = useState<Line[]>([
        { tier: 1, packs: 2 },
        { tier: 2, packs: 1 },
        { tier: 0, packs: 0 },
    ]);
    const [sent, setSent] = useState(false);
    const update = (i: number, line: Line) => {
        setSent(false);
        setLines((all) => all.map((l, j) => (j === i ? line : l)));
    };
    const total = lines.reduce((sum, line, i) => {
        const tier = products[i].tiers[line.tier];
        return sum + line.packs * tier.units * tier.unitCents;
    }, 0);
    const count = lines.filter((l) => l.packs > 0).length;

    return (
        <div className="gloss mx-auto w-full max-w-[22rem] rounded-[2.25rem] bg-neutral-950 p-2.5 shadow-[0_40px_100px_-40px_rgb(0_0_0/0.9)]">
            <div className="overflow-hidden rounded-[1.75rem] bg-neutral-900">
                <div className="flex items-center justify-between border-b border-white/5 px-5 pt-5 pb-3">
                    <div>
                        <p className="text-sm font-semibold text-white">Distribuidora Andina</p>
                        <p className="text-[11px] text-neutral-500">Lista Mayorista · ARS</p>
                    </div>
                    <Count value={count} />
                </div>
                <ul className="grid gap-2 p-3">
                    {products.map((product, i) => {
                        const line = lines[i];
                        const tier = product.tiers[line.tier];
                        const min = tier.minPacks;
                        return (
                            <li key={product.sku} className="gloss-inset rounded-xl p-3">
                                <div className="flex items-start justify-between gap-3">
                                    <div className="min-w-0">
                                        <p className="truncate text-[13px] font-medium text-white">{product.name}</p>
                                        <p className="font-mono text-[10.5px] text-neutral-500">
                                            {money(tier.unitCents)} c/u{min > 1 ? ` · mín. ${min}` : ''}
                                        </p>
                                    </div>
                                    <Stepper
                                        label={product.name}
                                        value={line.packs}
                                        onChange={(packs) => {
                                            // Below the tier's minimum, stepping down empties the line and stepping up jumps to the minimum.
                                            const next = packs >= min ? packs : packs < line.packs ? 0 : min;
                                            update(i, { ...line, packs: next });
                                        }}
                                    />
                                </div>
                                <div className="mt-2.5 overflow-x-auto">
                                    <SegmentedControl
                                        label={`Empaque de ${product.name}`}
                                        value={String(line.tier)}
                                        onChange={(v) => {
                                            const next = product.tiers[Number(v)];
                                            update(i, {
                                                tier: Number(v),
                                                packs: line.packs === 0 ? 0 : Math.max(1, next.minPacks),
                                            });
                                        }}
                                        options={product.tiers.map((t, j) => ({ value: String(j), label: t.name }))}
                                    />
                                </div>
                            </li>
                        );
                    })}
                </ul>
                <div className="border-t border-white/5 p-3">
                    <div className="flex items-baseline justify-between px-1 pb-3">
                        <span className="text-xs text-neutral-500">Total</span>
                        <span className="font-mono text-lg text-white tabular-nums">{money(total)}</span>
                    </div>
                    <button
                        type="button"
                        disabled={count === 0}
                        onClick={() => setSent(true)}
                        className={`gloss-light flex h-10 w-full cursor-pointer items-center justify-center gap-2 rounded-lg text-sm font-medium text-neutral-950 transition hover:brightness-95 active:translate-y-px disabled:cursor-default disabled:opacity-40 ${focus}`}
                    >
                        {sent ? <Check className="size-4" /> : <Send className="size-4" />}
                        {sent ? 'Enviado a tu vendedor' : 'Enviar pedido por WhatsApp'}
                    </button>
                </div>
            </div>
        </div>
    );
}

function Stepper({ label, value, onChange }: { label: string; value: number; onChange: (v: number) => void }) {
    const btn = `grid size-7 cursor-pointer place-items-center rounded-md text-neutral-300 transition hover:bg-white/5 active:scale-95 ${focus}`;
    return (
        <div className="gloss-raised flex shrink-0 items-center rounded-lg p-0.5">
            <button
                type="button"
                className={btn}
                aria-label={`Quitar ${label}`}
                onClick={() => onChange(Math.max(0, value - 1))}
            >
                <Minus className="size-3.5" />
            </button>
            <span className="w-6 text-center font-mono text-sm text-white tabular-nums" aria-live="polite">
                {value}
            </span>
            <button type="button" className={btn} aria-label={`Agregar ${label}`} onClick={() => onChange(value + 1)}>
                <Plus className="size-3.5" />
            </button>
        </div>
    );
}

const reps = [
    { name: 'Mora Linar', initials: 'ML', links: 14, opens: 212, orders: 31, cents: 184560000 },
    { name: 'Teo Brisal', initials: 'TB', links: 9, opens: 147, orders: 18, cents: 97230000 },
    { name: 'Lía Narel', initials: 'LN', links: 6, opens: 64, orders: 7, cents: 31480000 },
];

export function RepBoard() {
    return (
        <div className="gloss overflow-hidden rounded-xl bg-neutral-900">
            <div className="flex items-center justify-between border-b border-white/5 px-5 py-4">
                <h3 className="text-sm font-medium text-white">Vendedores · últimos 30 días</h3>
                <Badge tone="neutral">3 activos</Badge>
            </div>
            <div className="overflow-x-auto">
                <table className="w-full min-w-[30rem] text-left text-sm">
                    <thead className="text-xs text-neutral-500">
                        <tr>
                            <th className="px-5 py-3 font-normal">Vendedor</th>
                            <th className="px-3 py-3 text-right font-normal">Links</th>
                            <th className="px-3 py-3 text-right font-normal">Aperturas</th>
                            <th className="px-3 py-3 text-right font-normal">Pedidos</th>
                            <th className="px-5 py-3 text-right font-normal">Pedido total</th>
                        </tr>
                    </thead>
                    <tbody className="divide-y divide-white/5">
                        {reps.map((rep) => (
                            <tr key={rep.name}>
                                <td className="px-5 py-3">
                                    <span className="flex items-center gap-2.5 whitespace-nowrap text-white">
                                        <span className="gloss-raised grid size-7 place-items-center rounded-md text-[11px] text-neutral-300">
                                            {rep.initials}
                                        </span>
                                        {rep.name}
                                    </span>
                                </td>
                                <td className="px-3 py-3 text-right font-mono text-neutral-400 tabular-nums">
                                    {rep.links}
                                </td>
                                <td className="px-3 py-3 text-right font-mono text-neutral-400 tabular-nums">
                                    {rep.opens}
                                </td>
                                <td className="px-3 py-3 text-right font-mono text-neutral-200 tabular-nums">
                                    {rep.orders}
                                </td>
                                <td className="px-5 py-3 text-right font-mono text-neutral-200 tabular-nums">
                                    {money(rep.cents)}
                                </td>
                            </tr>
                        ))}
                    </tbody>
                </table>
            </div>
        </div>
    );
}

const intent = [
    { sku: 'AND-014', name: 'Cuaderno tapa dura 84 hojas', views: 412, orders: 0, note: 'Sin stock' },
    { sku: 'AND-008', name: 'Bolsa de residuos 60x90', views: 356, orders: 2, note: 'Precio alto' },
    { sku: 'AND-001', name: 'Tornillo autoperforante 8x1"', views: 298, orders: 41 },
    { sku: 'AND-012', name: 'Resma A4 75 g', views: 251, orders: 37 },
    { sku: 'AND-005', name: 'Lavandina concentrada 1 L', views: 187, orders: 22 },
];

export function IntentBoard() {
    const max = intent[0].views;
    return (
        <div className="gloss rounded-xl bg-neutral-900 p-5">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-sm font-medium text-white">Más vistos · esta semana</h3>
                <span className="flex items-center gap-4 text-xs text-neutral-500">
                    <span className="flex items-center gap-1.5">
                        <span className="size-2 rounded-sm bg-neutral-600" /> Vistas
                    </span>
                    <span className="flex items-center gap-1.5">
                        <span className="size-2 rounded-sm bg-neutral-200" /> Pedidos
                    </span>
                </span>
            </div>
            <ul className="mt-5 grid gap-4">
                {intent.map((p) => (
                    <li key={p.sku} className="grid gap-1.5">
                        <div className="flex flex-col gap-1 text-sm sm:flex-row sm:items-baseline sm:justify-between sm:gap-3">
                            <span className="text-neutral-200 sm:truncate">
                                <span className="mr-2 font-mono text-xs text-neutral-600">{p.sku}</span>
                                {p.name}
                            </span>
                            <span className="flex shrink-0 items-center gap-2">
                                {p.note && <Badge tone="accent">{p.note}</Badge>}
                                <span className="ml-auto font-mono text-xs text-neutral-400 tabular-nums">
                                    {p.views} / {p.orders}
                                </span>
                            </span>
                        </div>
                        <div className="relative h-1.5 rounded-full bg-white/5">
                            <span
                                className="absolute inset-y-0 left-0 rounded-full bg-neutral-600"
                                style={{ width: `${(p.views / max) * 100}%` }}
                            />
                            <span
                                className="absolute inset-y-0 left-0 rounded-full bg-neutral-200"
                                style={{ width: `${(p.orders / max) * 100}%` }}
                            />
                        </div>
                    </li>
                ))}
            </ul>
        </div>
    );
}
