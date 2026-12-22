import { useState, type PointerEvent } from 'react';
import { Tooltip } from './Tooltip';

// Charts for Admin/Analytics, drawn as plain SVG/divs so the page gains
// no chart dependency. Comparison bars use the shared Tooltip (#57);
// the trend bubble stays local because it follows the pointer across
// days instead of anchoring to one trigger element.

export type DailyPoint = {
    date: string;
    opens: number;
    product_views: number;
    add_to_cart: number;
    searches: number;
    quotes: number;
};

const dayFormat = new Intl.DateTimeFormat('es-AR', { day: 'numeric', month: 'short', timeZone: 'UTC' });
const longDayFormat = new Intl.DateTimeFormat('es-AR', {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    timeZone: 'UTC',
});

function fmtDay(date: string, format = dayFormat) {
    return format.format(new Date(`${date}T00:00:00Z`));
}

// Round a raw tick size up to 1, 2, or 5 times a power of ten, so the
// axis fits daily counts from single digits to hundreds.
function niceStep(raw: number) {
    if (raw <= 1) return 1;
    const magnitude = 10 ** Math.floor(Math.log10(raw));
    const scaled = raw / magnitude;
    const nice = scaled <= 1 ? 1 : scaled <= 2 ? 2 : scaled <= 5 ? 5 : 10;
    return nice * magnitude;
}

const trendSeries = [
    { key: 'product_views', label: 'Vistas de producto', stroke: 'var(--color-emerald-400)' },
    { key: 'opens', label: 'Aperturas', stroke: 'var(--color-neutral-300)' },
    { key: 'add_to_cart', label: 'Agregados al carrito', stroke: 'var(--color-amber-400)' },
    { key: 'quotes', label: 'Pedidos', stroke: 'var(--color-sky-400)' },
] as const;

type TrendKey = (typeof trendSeries)[number]['key'];

function linePath(points: DailyPoint[], x: (i: number) => number, y: (v: number) => number, key: TrendKey) {
    return points.map((point, i) => `${i === 0 ? 'M' : 'L'}${x(i).toFixed(1)},${y(point[key]).toFixed(1)}`).join('');
}

export function TrendChart({ series }: { series: DailyPoint[] }) {
    const [active, setActive] = useState<number | null>(null);
    const width = 720;
    const height = 220;
    const rawMax = series.reduce((max, point) => Math.max(max, ...trendSeries.map((s) => point[s.key])), 0);

    if (series.length === 0 || rawMax === 0) {
        return <p className="admin-empty">Sin actividad en este período.</p>;
    }

    const step = niceStep(Math.max(1, rawMax) / 4);
    const top = step * 4;
    const ticks = [0, 1, 2, 3, 4].map((n) => n * step);
    const x = (i: number) => (series.length < 2 ? 0 : (i / (series.length - 1)) * width);
    const y = (v: number) => height - (v / top) * height;
    const labelEvery = Math.max(1, Math.ceil(series.length / 6));

    const track = (event: PointerEvent<SVGSVGElement>) => {
        const box = event.currentTarget.getBoundingClientRect();
        const ratio = (event.clientX - box.left) / box.width;
        setActive(Math.max(0, Math.min(series.length - 1, Math.round(ratio * (series.length - 1)))));
    };

    const shown = active !== null ? series[active] : null;

    return (
        <div>
            <ul
                className="mb-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-neutral-400"
                aria-label="Series del gráfico"
            >
                {trendSeries.map((s) => (
                    <li key={s.key} className="flex items-center gap-1.5">
                        <span className="size-2 rounded-full" style={{ backgroundColor: s.stroke }} aria-hidden />
                        {s.label}
                    </li>
                ))}
            </ul>
            <div className="flex gap-3">
                <div className="relative w-8 shrink-0 text-right text-xs text-neutral-500 tabular-nums" aria-hidden>
                    {ticks.map((tick) => (
                        <span
                            key={tick}
                            className="absolute right-0 -translate-y-1/2"
                            style={{ top: `${(y(tick) / height) * 100}%` }}
                        >
                            {tick}
                        </span>
                    ))}
                </div>
                <div className="relative min-w-0 flex-1">
                    <svg
                        viewBox={`0 0 ${width} ${height}`}
                        className="h-auto w-full touch-pan-y overflow-visible"
                        onPointerMove={track}
                        onPointerDown={track}
                        onPointerLeave={() => setActive(null)}
                        aria-label="Actividad por día en el período"
                    >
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
                        {trendSeries.map((s) => (
                            <path
                                key={s.key}
                                d={linePath(series, x, y, s.key)}
                                fill="none"
                                stroke={s.stroke}
                                strokeWidth="2"
                                strokeLinejoin="round"
                                strokeLinecap="round"
                                vectorEffect="non-scaling-stroke"
                            />
                        ))}
                        {series.map((point, i) => (
                            <circle
                                key={point.date}
                                cx={x(i)}
                                cy={y(point.product_views)}
                                r="10"
                                tabIndex={0}
                                className="analytics-chart-point"
                                aria-label={`${fmtDay(point.date, longDayFormat)}: ${trendSeries
                                    .map((s) => `${point[s.key]} ${s.label.toLowerCase()}`)
                                    .join(', ')}`}
                                onFocus={() => setActive(i)}
                                onBlur={() => setActive(null)}
                            />
                        ))}
                    </svg>
                    {shown &&
                        active !== null &&
                        trendSeries.map((s) => (
                            <span
                                key={s.key}
                                aria-hidden
                                className="pointer-events-none absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-neutral-900"
                                style={{
                                    left: `${(x(active) / width) * 100}%`,
                                    top: `${(y(shown[s.key]) / height) * 100}%`,
                                    backgroundColor: s.stroke,
                                }}
                            />
                        ))}
                    {shown && active !== null && (
                        <div
                            role="tooltip"
                            className="gloss-raised pointer-events-none absolute top-2 z-10 rounded-lg px-3 py-2 text-xs whitespace-nowrap"
                            style={
                                active > series.length / 2
                                    ? { right: `${100 - (x(active) / width) * 100}%`, marginRight: 12 }
                                    : { left: `${(x(active) / width) * 100}%`, marginLeft: 12 }
                            }
                        >
                            <p className="text-neutral-400 capitalize">{fmtDay(shown.date, longDayFormat)}</p>
                            {trendSeries.map((s) => (
                                <p
                                    key={s.key}
                                    className="mt-1 flex items-center gap-2 whitespace-nowrap text-neutral-200"
                                >
                                    <span
                                        className="size-2 rounded-full"
                                        style={{ backgroundColor: s.stroke }}
                                        aria-hidden
                                    />
                                    {s.label}
                                    <strong className="font-semibold text-white tabular-nums">{shown[s.key]}</strong>
                                </p>
                            ))}
                        </div>
                    )}
                </div>
            </div>
            <div className="relative mt-3 h-6 text-xs text-neutral-500">
                {series.map((point, i) =>
                    i % labelEvery === 0 || i === series.length - 1 ? (
                        <span
                            key={point.date}
                            className={`absolute whitespace-nowrap ${
                                i === 0 ? '' : i === series.length - 1 ? '-translate-x-full' : '-translate-x-1/2'
                            } ${i === active ? 'rounded-full bg-white px-2 py-0.5 font-medium text-neutral-900' : ''}`}
                            style={{ left: `${(x(i) / width) * 100}%` }}
                        >
                            {fmtDay(point.date)}
                        </span>
                    ) : null,
                )}
            </div>
        </div>
    );
}

export type BarItem = {
    key: string | number;
    label: string;
    sublabel?: string;
    value: number;
    details: { label: string; value: string }[];
};

// Horizontal comparison bars: the bar carries the ranked value, and the
// shared Tooltip (hover or keyboard focus) carries the row's detail.
export function ComparisonBars({ items, fill = 'var(--color-emerald-400)' }: { items: BarItem[]; fill?: string }) {
    const max = items.reduce((m, item) => Math.max(m, item.value), 1);

    return (
        <ul className="grid grid-cols-1 gap-3">
            {items.map((item) => (
                <li key={item.key}>
                    <Tooltip
                        className="block"
                        content={
                            <>
                                <p className="font-medium">{item.label}</p>
                                {item.details.map((detail) => (
                                    <p key={detail.label} className="mt-1 flex items-center gap-2 whitespace-nowrap">
                                        {detail.label}
                                        <strong className="font-semibold tabular-nums">{detail.value}</strong>
                                    </p>
                                ))}
                            </>
                        }
                    >
                        <div
                            tabIndex={0}
                            aria-label={`${item.label}: ${item.value}`}
                            className="grid grid-cols-1 gap-1 rounded-md outline-none focus-visible:ring-1 focus-visible:ring-white/40"
                        >
                            <div className="flex items-baseline justify-between gap-3">
                                <span className="min-w-0 truncate text-sm text-neutral-200">
                                    {item.label}
                                    {item.sublabel && <span className="text-neutral-500"> · {item.sublabel}</span>}
                                </span>
                                <span className="font-semibold text-white tabular-nums">{item.value}</span>
                            </div>
                            <div className="h-2.5 rounded-full bg-white/5">
                                <div
                                    className="h-full rounded-full"
                                    style={{ width: `${(item.value / max) * 100}%`, backgroundColor: fill }}
                                />
                            </div>
                        </div>
                    </Tooltip>
                </li>
            ))}
        </ul>
    );
}

export function Funnel({ views, adds, quotes }: { views: number; adds: number; quotes: number }) {
    const steps = [
        { label: 'Vistas de producto', value: views, color: 'var(--color-emerald-400)' },
        { label: 'Agregados al carrito', value: adds, color: 'var(--color-amber-400)' },
        { label: 'Pedidos', value: quotes, color: 'var(--color-sky-400)' },
    ];
    const base = Math.max(views, adds, quotes, 1);
    const continues = (from: number, to: number) => (from === 0 ? '—' : `${Math.round((to / from) * 100)}%`);

    return (
        <div className="grid gap-1.5">
            {steps.map((step, i) => (
                <div key={step.label}>
                    <div className="flex items-center gap-3">
                        <span className="w-36 shrink-0 text-sm text-neutral-300 sm:w-44">{step.label}</span>
                        <div className="min-w-0 flex-1">
                            <div
                                className="h-8 rounded-lg"
                                style={{
                                    width: step.value === 0 ? 0 : `${Math.max((step.value / base) * 100, 6)}%`,
                                    backgroundColor: step.color,
                                }}
                            />
                        </div>
                        <span className="w-12 shrink-0 text-right font-semibold text-white tabular-nums">
                            {step.value}
                        </span>
                    </div>
                    {i < steps.length - 1 && (
                        <p className="py-1 text-center text-xs text-neutral-500">
                            {continues(step.value, steps[i + 1].value)} continúa
                        </p>
                    )}
                </div>
            ))}
        </div>
    );
}
