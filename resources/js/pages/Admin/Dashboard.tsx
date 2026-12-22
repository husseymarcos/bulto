import { ArrowDown, ArrowUp, Info } from 'lucide-react';
import { useId, useState, type PointerEvent, type ReactNode } from 'react';
import { usePage } from '@inertiajs/react';
import { AdminShell, type Shared, type Workspace } from '../../components/Admin';
import { LiquidaInvite } from '../../components/LiquidaInvite';
import { SellingShortcuts, type Selling } from '../../components/SellingShortcuts';
import { Tooltip } from '../../components/Tooltip';
import { formatCompactMoney, formatMoney, formatMoneyWhole } from '../../lib/money';

type Kpi = { current: number; previous: number };
type Share = { label: string; quotes: number };
type Week = { start: string; opens: number; views: number; quotes: number };
type Revenue = {
    currency: string;
    total_cents: number;
    previous_cents: number;
    points: { date: string; total_cents: number }[];
};

const statusLabels: Record<string, string> = { new: 'Nuevos', contacted: 'Contactados', closed: 'Cerrados' };

const dayFormat = new Intl.DateTimeFormat('es-AR', { day: 'numeric', month: 'short', timeZone: 'UTC' });
const longDayFormat = new Intl.DateTimeFormat('es-AR', {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    timeZone: 'UTC',
});

function day(date: string, format = dayFormat) {
    return format.format(new Date(`${date}T00:00:00Z`));
}

function change(current: number, previous: number): number | null {
    if (previous === 0) return current === 0 ? 0 : null;
    return Math.round(((current - previous) / previous) * 1000) / 10;
}

export default function Dashboard({
    workspace,
    kpis,
    revenue,
    statuses,
    by_rep,
    by_link,
    activity,
    selling,
    invite_to_liquida,
}: {
    workspace: Workspace;
    kpis: { quotes: Kpi; conversion: Kpi; average: Kpi };
    revenue: Revenue;
    statuses: Share[];
    by_rep: Share[];
    by_link: Share[];
    activity: Week[];
    /** Only sent to reps. */
    selling?: Selling;
    invite_to_liquida: boolean;
}) {
    const { member_role } = usePage<Shared>().props;
    return (
        <AdminShell workspace={workspace} section="dashboard" title="Dashboard">
            <div className="grid gap-4">
                {selling && <SellingShortcuts workspace={workspace} selling={selling} />}
                <div className="grid gap-4 md:grid-cols-3">
                    <StatCard label="Pedidos" kpi={kpis.quotes} format={(n) => String(n)} />
                    <StatCard
                        label="Tasa de conversión"
                        hint="Pedidos sobre sesiones únicas de compradores"
                        kpi={kpis.conversion}
                        format={(n) => `${n}%`}
                    />
                    <StatCard
                        label="Ticket promedio"
                        hint={`Pedidos en ${revenue.currency}`}
                        kpi={kpis.average}
                        format={(n) => formatCompactMoney(n, revenue.currency)}
                    />
                </div>

                <RevenueCard revenue={revenue} />

                {invite_to_liquida && <LiquidaInvite />}

                <div className="grid gap-4 lg:grid-cols-2">
                    <QuotesCard
                        statuses={statuses}
                        byRep={by_rep}
                        byLink={by_link}
                        showReps={member_role === 'admin'}
                    />
                    <ActivityCard weeks={activity} />
                </div>
            </div>
        </AdminShell>
    );
}

function Card({ children, className = '' }: { children: ReactNode; className?: string }) {
    return <section className={`gloss min-w-0 rounded-xl bg-neutral-900 p-5 sm:p-6 ${className}`}>{children}</section>;
}

function Delta({ value, suffix = '' }: { value: number | null; suffix?: string }) {
    if (value === null) {
        return (
            <span className="gloss inline-flex h-6 items-center gap-1.5 rounded-md px-2 text-xs font-medium text-neutral-200">
                <span className="size-1.5 rounded-full bg-emerald-400 shadow-[0_0_6px_var(--color-emerald-400)]" />
                Nuevo{suffix}
            </span>
        );
    }
    const up = value >= 0;
    const Icon = up ? ArrowUp : ArrowDown;
    return (
        <span
            className={`inline-flex items-center gap-1 text-xs font-medium ${up ? 'text-emerald-400' : 'text-red-400'}`}
        >
            <span className={`grid size-3.5 place-items-center rounded-full ${up ? 'bg-emerald-500' : 'bg-red-500'}`}>
                <Icon className="size-2.5 text-neutral-950" strokeWidth={3} />
            </span>
            {Math.abs(value)}%{suffix}
        </span>
    );
}

function StatCard({
    label,
    hint,
    kpi,
    format,
}: {
    label: string;
    hint?: string;
    kpi: Kpi;
    format: (n: number) => string;
}) {
    const diff = kpi.current - kpi.previous;
    return (
        <Card>
            <div className="flex items-center justify-between gap-2">
                <h2 className="flex items-center gap-1.5 text-sm text-neutral-400">
                    {label}
                    {hint && (
                        <Tooltip content={hint}>
                            <span tabIndex={0} aria-label={hint} className="inline-flex cursor-help">
                                <Info className="size-3.5" aria-hidden />
                            </span>
                        </Tooltip>
                    )}
                </h2>
                <Delta value={change(kpi.current, kpi.previous)} />
            </div>
            <p className="mt-5 flex flex-wrap items-baseline gap-x-3 gap-y-1">
                <span className="text-3xl font-semibold tracking-tight text-white tabular-nums">
                    {format(kpi.current)}
                </span>
                <span className="text-xs text-neutral-500">
                    <span className={diff >= 0 ? 'text-emerald-400' : 'text-red-400'}>
                        {diff >= 0 ? '+' : '−'}
                        {format(Math.abs(diff))}
                    </span>{' '}
                    vs 7 días anteriores
                </span>
            </p>
        </Card>
    );
}

function RevenueCard({ revenue }: { revenue: Revenue }) {
    const gradient = useId();
    const [active, setActive] = useState<number | null>(null);
    const points = revenue.points;
    const width = 720;
    const height = 220;
    const max = Math.max(...points.map((p) => p.total_cents), 1);
    const step = niceStep(max / 4);
    const top = step * 4;
    const x = (i: number) => (points.length < 2 ? 0 : (i / (points.length - 1)) * width);
    const y = (cents: number) => height - (cents / top) * height;
    const line = smoothPath(
        points.map((p, i) => [x(i), y(p.total_cents)]),
        height,
    );
    const area = `${line}L${width},${height}L0,${height}Z`;
    const ticks = [0, 1, 2, 3, 4].map((n) => n * step);
    const labels = points
        .map((p, i) => ({ i, date: p.date }))
        .filter(({ i }) => i % 6 === 0 || i === points.length - 1);
    const shown = active ?? null;
    const revenueHint = `Suma de pedidos en ${revenue.currency}, últimos 30 días`;

    const track = (event: PointerEvent<SVGSVGElement>) => {
        const box = event.currentTarget.getBoundingClientRect();
        const ratio = (event.clientX - box.left) / box.width;
        setActive(Math.max(0, Math.min(points.length - 1, Math.round(ratio * (points.length - 1)))));
    };

    return (
        <Card>
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                    <h2 className="flex items-center gap-1.5 text-sm text-neutral-400">
                        Valor cotizado
                        <Tooltip content={revenueHint}>
                            <span tabIndex={0} aria-label={revenueHint} className="inline-flex cursor-help">
                                <Info className="size-3.5" aria-hidden />
                            </span>
                        </Tooltip>
                    </h2>
                    <p className="mt-1 text-3xl font-semibold tracking-tight text-white tabular-nums">
                        {formatMoneyWhole(revenue.total_cents, revenue.currency)}
                    </p>
                </div>
                <p className="flex items-center gap-1.5 text-xs text-neutral-500">
                    <Delta value={change(revenue.total_cents, revenue.previous_cents)} /> vs 30 días anteriores
                </p>
            </div>

            <div className="mt-6 flex gap-3">
                <div className="flex h-[220px] flex-col-reverse justify-between pb-0 text-right text-xs text-neutral-500 tabular-nums">
                    {ticks.map((tick) => (
                        <span key={tick} className="-my-2 leading-4">
                            {formatCompactMoney(tick, revenue.currency)}
                        </span>
                    ))}
                </div>
                <div className="relative min-w-0 flex-1">
                    <div className="relative">
                        <svg
                            viewBox={`0 0 ${width} ${height}`}
                            preserveAspectRatio="none"
                            className="h-[220px] w-full touch-none overflow-visible"
                            onPointerMove={track}
                            onPointerDown={track}
                            onPointerLeave={() => setActive(null)}
                            role="img"
                            aria-label="Valor cotizado por día"
                        >
                            <defs>
                                <linearGradient id={gradient} x1="0" x2="0" y1="0" y2="1">
                                    <stop offset="0%" stopColor="var(--color-neutral-300)" stopOpacity="0.28" />
                                    <stop offset="100%" stopColor="var(--color-neutral-300)" stopOpacity="0" />
                                </linearGradient>
                            </defs>
                            {ticks.map((tick) => (
                                <line
                                    key={tick}
                                    x1="0"
                                    x2={width}
                                    y1={y(tick)}
                                    y2={y(tick)}
                                    stroke="var(--color-white)"
                                    strokeOpacity="0.06"
                                    strokeDasharray="4 6"
                                    vectorEffect="non-scaling-stroke"
                                />
                            ))}
                            <path d={area} fill={`url(#${gradient})`} />
                            <path
                                d={line}
                                fill="none"
                                stroke="var(--color-neutral-200)"
                                strokeWidth="1.5"
                                vectorEffect="non-scaling-stroke"
                            />
                            {shown !== null && (
                                <line
                                    x1={x(shown)}
                                    x2={x(shown)}
                                    y1="0"
                                    y2={height}
                                    stroke="var(--color-white)"
                                    strokeOpacity="0.5"
                                    vectorEffect="non-scaling-stroke"
                                />
                            )}
                        </svg>
                        {shown !== null && (
                            <>
                                <span
                                    className="pointer-events-none absolute size-2.5 -translate-1/2 rounded-full border-2 border-neutral-900 bg-white"
                                    style={{
                                        left: `${(x(shown) / width) * 100}%`,
                                        top: `${(y(points[shown].total_cents) / height) * 100}%`,
                                    }}
                                />
                                <div
                                    className="gloss-raised pointer-events-none absolute top-2 z-10 rounded-lg px-3 py-2 text-xs"
                                    style={
                                        shown > points.length / 2
                                            ? { right: `${100 - (x(shown) / width) * 100}%`, marginRight: 12 }
                                            : { left: `${(x(shown) / width) * 100}%`, marginLeft: 12 }
                                    }
                                >
                                    <p className="text-neutral-400 capitalize">
                                        {day(points[shown].date, longDayFormat)}
                                    </p>
                                    <p className="mt-1 flex items-center gap-2 whitespace-nowrap text-neutral-200">
                                        <span className="size-2 rounded-full bg-neutral-200" />
                                        Cotizado
                                        <strong className="font-semibold text-white tabular-nums">
                                            {formatMoney(points[shown].total_cents, revenue.currency)}
                                        </strong>
                                    </p>
                                </div>
                            </>
                        )}
                    </div>
                    <div className="relative mt-3 h-6 text-xs text-neutral-500">
                        {labels.map(({ i, date }) => (
                            <span
                                key={date}
                                className={`absolute -translate-x-1/2 whitespace-nowrap ${i === shown ? 'rounded-full bg-white px-2 py-0.5 font-medium text-neutral-900' : ''} ${i % 12 !== 0 && i !== points.length - 1 ? 'max-sm:hidden' : ''}`}
                                style={{ left: `${(x(i) / width) * 100}%` }}
                            >
                                {day(date)}
                            </span>
                        ))}
                    </div>
                </div>
            </div>
        </Card>
    );
}

// Catmull-Rom through every day, converted to cubic Béziers, so the curve
// passes through each real value without the jagged look of straight segments.
function smoothPath(coords: [number, number][], floor: number) {
    if (coords.length === 0) return '';
    let d = `M${coords[0][0].toFixed(1)},${coords[0][1].toFixed(1)}`;
    for (let i = 0; i < coords.length - 1; i++) {
        const [x0, y0] = coords[Math.max(i - 1, 0)];
        const [x1, y1] = coords[i];
        const [x2, y2] = coords[i + 1];
        const [x3, y3] = coords[Math.min(i + 2, coords.length - 1)];
        const c1 = [x1 + (x2 - x0) / 6, Math.min(floor, y1 + (y2 - y0) / 6)];
        const c2 = [x2 - (x3 - x1) / 6, Math.min(floor, y2 - (y3 - y1) / 6)];
        d += `C${c1[0].toFixed(1)},${c1[1].toFixed(1)} ${c2[0].toFixed(1)},${c2[1].toFixed(1)} ${x2.toFixed(1)},${y2.toFixed(1)}`;
    }
    return d;
}

function niceStep(raw: number) {
    if (raw <= 100) return 100;
    const magnitude = 10 ** Math.floor(Math.log10(raw));
    const scaled = raw / magnitude;
    const nice = scaled <= 1 ? 1 : scaled <= 2 ? 2 : scaled <= 2.5 ? 2.5 : scaled <= 5 ? 5 : 10;
    return nice * magnitude;
}

function QuotesCard({
    statuses,
    byRep,
    byLink,
    showReps,
}: {
    statuses: Share[];
    byRep: Share[];
    byLink: Share[];
    showReps: boolean;
}) {
    const tabs = [
        {
            key: 'status',
            label: 'Estado',
            rows: statuses.map((s) => ({ ...s, label: statusLabels[s.label] ?? s.label })),
        },
        ...(showReps ? [{ key: 'reps', label: 'Vendedores', rows: byRep }] : []),
        { key: 'links', label: 'Links', rows: byLink },
    ];
    const [tab, setTab] = useState(tabs[0].key);
    const current = tabs.find((t) => t.key === tab) ?? tabs[0];
    const total = current.rows.reduce((sum, row) => sum + row.quotes, 0);
    const shades = ['bg-neutral-500', 'bg-neutral-400', 'bg-neutral-600', 'bg-neutral-200'];

    return (
        <Card>
            <h2 className="text-sm text-neutral-400">Gestión de pedidos</h2>
            <p className="mt-1 text-xs text-neutral-600">Últimos 30 días</p>
            <div
                className="mt-5 grid border-b border-white/10"
                style={{ gridTemplateColumns: `repeat(${tabs.length}, 1fr)` }}
                role="tablist"
            >
                {tabs.map((t) => (
                    <button
                        key={t.key}
                        type="button"
                        role="tab"
                        aria-selected={t.key === tab}
                        onClick={() => setTab(t.key)}
                        className={`-mb-px border-b-2 py-2.5 text-sm transition-colors ${
                            t.key === tab
                                ? 'border-white text-white'
                                : 'border-transparent text-neutral-500 hover:text-neutral-300'
                        }`}
                    >
                        {t.label}
                    </button>
                ))}
            </div>
            {total > 0 && (
                <div className="mt-5 flex h-1.5 gap-1" aria-hidden>
                    {current.rows.map((row, i) =>
                        row.quotes > 0 ? (
                            <span
                                key={`${i}-${row.label}`}
                                className={`rounded-full ${shades[i % shades.length]}`}
                                style={{ flexGrow: row.quotes }}
                            />
                        ) : null,
                    )}
                </div>
            )}
            {current.rows.length === 0 ? (
                <p className="mt-6 text-sm text-neutral-500">Todavía no hay pedidos en este período.</p>
            ) : (
                <ul
                    className="mt-4 grid gap-3"
                    style={{ gridTemplateColumns: `repeat(${Math.min(current.rows.length, 3)}, 1fr)` }}
                >
                    {current.rows.map((row, i) => (
                        <li key={`${i}-${row.label}`} className="gloss min-w-0 rounded-lg p-4">
                            <span className={`mb-3 block h-1 w-6 rounded-full ${shades[i % shades.length]}`} />
                            <p className="truncate text-sm text-neutral-400">{row.label}</p>
                            <p className="mt-1 text-2xl font-semibold text-white tabular-nums">
                                {row.quotes} <span className="text-xs font-normal text-neutral-500">pedidos</span>
                            </p>
                        </li>
                    ))}
                </ul>
            )}
        </Card>
    );
}

function ActivityCard({ weeks }: { weeks: Week[] }) {
    const views = weeks.reduce((sum, w) => sum + w.views, 0);
    const opens = weeks.reduce((sum, w) => sum + w.opens, 0);
    const last = weeks[weeks.length - 1];
    const before = weeks[weeks.length - 2];
    const max = Math.max(...weeks.flatMap((w) => [w.opens, w.views, w.quotes]), 1);
    const series = [
        { key: 'opens' as const, label: 'Aperturas', color: 'bg-neutral-200' },
        { key: 'views' as const, label: 'Vistas', color: 'bg-neutral-500' },
        { key: 'quotes' as const, label: 'Pedidos', color: 'bg-emerald-400' },
    ];

    return (
        <Card>
            <h2 className="text-sm text-neutral-400">Actividad del catálogo</h2>
            <p className="mt-5 flex flex-wrap items-baseline gap-x-2">
                <span className="text-3xl font-semibold tracking-tight text-white tabular-nums">
                    {opens === 0 ? 0 : Math.round((views / opens) * 10) / 10}
                </span>
                <span className="text-xs text-neutral-500">vistas por apertura</span>
                {last && before && <Delta value={change(last.views, before.views)} suffix=" esta semana" />}
            </p>
            <ul className="mt-3 flex flex-wrap gap-4 text-xs text-neutral-400">
                {series.map((s) => (
                    <li key={s.key} className="flex items-center gap-1.5">
                        <span className={`size-2 rounded-sm ${s.color}`} /> {s.label}
                    </li>
                ))}
            </ul>
            <div className="mt-6 flex h-44 items-end justify-between gap-2" role="group" aria-label="Actividad semanal">
                {weeks.map((w) => (
                    <div key={w.start} className="flex h-full flex-1 flex-col items-center gap-2">
                        <div className="flex w-full flex-1 items-end justify-center gap-0.5 sm:gap-1">
                            {series.map((s) => (
                                <Tooltip
                                    key={s.key}
                                    content={`${s.label}: ${w[s.key]}`}
                                    className="flex flex-1 items-end justify-center self-stretch"
                                >
                                    <span
                                        tabIndex={0}
                                        className={`w-full max-w-2.5 rounded-t-sm ${s.color}`}
                                        style={{
                                            height: `${Math.max((w[s.key] / max) * 100, w[s.key] > 0 ? 3 : 1)}%`,
                                        }}
                                    />
                                </Tooltip>
                            ))}
                        </div>
                        <span className="text-[11px] whitespace-nowrap text-neutral-500">{day(w.start)}</span>
                    </div>
                ))}
            </div>
        </Card>
    );
}
