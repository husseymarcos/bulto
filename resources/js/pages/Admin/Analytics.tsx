import { Form, Link, usePage } from '@inertiajs/react';
import { ChevronDown } from 'lucide-react';
import { useState } from 'react';
import { AdminShell, adminUrl, type Shared, type Workspace } from '../../components/Admin';
import { ComparisonBars, Funnel, TrendChart, type DailyPoint } from '../../components/AnalyticsCharts';
import { stockLabel } from '../../components/Catalog';
import { Button, buttonClass, Select, TextInput } from '../../components/ui';

type Totals = {
    opens: number;
    product_views: number;
    add_to_cart: number;
    searches: number;
    quotes: number;
    sessions: number;
};

type ProductStat = {
    product_id: number;
    sku: string;
    name: string;
    stock_status: string;
    views: number;
    quotes: number;
};

type LinkStat = {
    link_id: number;
    title: string;
    client_label: string | null;
    rep_member_id: number;
    rep_name: string;
    opens: number;
    quotes: number;
};

type RepStat = { member_id: number; name: string; opens: number; quotes: number };

type LinkOption = { id: number; title: string; client_label: string | null };

type RecentEvent = {
    event_type: string;
    occurred_at: string;
    link_id: number;
    link_title: string;
    client_label: string | null;
    product_id: number | null;
    product_sku: string | null;
    product_name: string | null;
};

const eventLabels: Record<string, string> = {
    link_open: 'Apertura',
    product_view: 'Vista de producto',
    add_to_cart: 'Agregado al carrito',
    search: 'Búsqueda',
};

// Dashboard date ranges are calendar dates in Argentina time, matching
// the server boundaries and the timestamps below.
const rangeTimeZone = 'America/Argentina/Buenos_Aires';

function rangeToday() {
    const parts = new Intl.DateTimeFormat('en-CA', {
        timeZone: rangeTimeZone,
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
    }).formatToParts(new Date());
    const part = (type: string) => parts.find((entry) => entry.type === type)?.value ?? '';
    return `${part('year')}-${part('month')}-${part('day')}`;
}

function addDays(date: string, days: number) {
    const parsed = new Date(`${date}T00:00:00Z`);
    parsed.setUTCDate(parsed.getUTCDate() + days);
    return parsed.toISOString().slice(0, 10);
}

function presetRange(days: number) {
    const to = rangeToday();
    return { from: addDays(to, -(days - 1)), to, days };
}

function firstError(errors: Record<string, string | string[]> | undefined, field: string) {
    const value = errors?.[field];
    if (Array.isArray(value)) return value[0];
    return value;
}

const presets = [
    { days: 7, label: '7 días' },
    { days: 30, label: '30 días' },
    { days: 90, label: '90 días' },
];

export default function Analytics({
    workspace,
    range,
    link_id,
    links,
    totals,
    series,
    by_link,
    recent,
    top_products,
    zero_quote_products,
    by_rep,
    errors,
}: {
    workspace: Workspace;
    range: { from: string; to: string };
    link_id: number;
    links: LinkOption[];
    totals: Totals;
    series: DailyPoint[];
    by_link: LinkStat[];
    recent: RecentEvent[];
    top_products?: ProductStat[];
    zero_quote_products?: ProductStat[];
    by_rep?: RepStat[];
    errors?: Record<string, string | string[]>;
}) {
    const url = adminUrl(workspace, 'analytics');
    const { member_role } = usePage<Shared>().props;
    const isAdmin = member_role === 'admin';

    const spanDays =
        (new Date(`${range.to}T00:00:00Z`).getTime() - new Date(`${range.from}T00:00:00Z`).getTime()) / 86_400_000 + 1;

    const hasErrors = Boolean(firstError(errors, 'from') || firstError(errors, 'to'));
    const [showFilters, setShowFilters] = useState(hasErrors);
    const filteredLink = links.find((link) => link.id === link_id);
    const day = (date: string) => date.split('-').reverse().join('/');

    const withLink = (params: URLSearchParams) => {
        if (link_id > 0) params.set('link_id', String(link_id));
        return params.toString();
    };

    const totalCards: { label: string; value: number }[] = [
        { label: 'Aperturas', value: totals.opens },
        { label: 'Vistas de producto', value: totals.product_views },
        { label: 'Agregados al carrito', value: totals.add_to_cart },
        { label: 'Búsquedas', value: totals.searches },
        { label: 'Pedidos', value: totals.quotes },
        { label: 'Sesiones únicas', value: totals.sessions },
    ];

    return (
        <AdminShell workspace={workspace} section="analytics" title="Analítica" create={null}>
            <div className="analytics-controls">
                <nav className="admin-actions" aria-label="Rangos de fechas">
                    {presets.map((preset) => {
                        const { from, to } = presetRange(preset.days);
                        const params = new URLSearchParams({ from, to });
                        return (
                            <Link
                                key={preset.days}
                                href={`${url}?${withLink(params)}`}
                                aria-current={spanDays === preset.days ? 'page' : undefined}
                                className={spanDays === preset.days ? buttonClass('primary') : buttonClass('secondary')}
                            >
                                {preset.label}
                            </Link>
                        );
                    })}
                </nav>
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-neutral-400">
                    <span>
                        {day(range.from)} al {day(range.to)} · {filteredLink?.title ?? 'Todos los links'}
                    </span>
                    <Button
                        variant="ghost"
                        className="max-lg:h-11!"
                        aria-expanded={showFilters}
                        aria-controls="analytics-filters"
                        onClick={() => setShowFilters((value) => !value)}
                    >
                        Cambiar fechas o link
                        <ChevronDown className={`size-4 ${showFilters ? 'rotate-180' : ''}`} aria-hidden />
                    </Button>
                </div>
                {(showFilters || hasErrors) && (
                    <Form id="analytics-filters" action={url} method="get" className="admin-actions analytics-range">
                        <div className="admin-field">
                            <label htmlFor="analytics-from">Desde</label>
                            <TextInput
                                id="analytics-from"
                                name="from"
                                type="date"
                                defaultValue={range.from}
                                required
                                aria-invalid={firstError(errors, 'from') ? true : undefined}
                            />
                            {firstError(errors, 'from') && (
                                <p className="admin-error" role="alert">
                                    {firstError(errors, 'from')}
                                </p>
                            )}
                        </div>
                        <div className="admin-field">
                            <label htmlFor="analytics-to">Hasta</label>
                            <TextInput
                                id="analytics-to"
                                name="to"
                                type="date"
                                defaultValue={range.to}
                                required
                                aria-invalid={firstError(errors, 'to') ? true : undefined}
                            />
                            {firstError(errors, 'to') && (
                                <p className="admin-error" role="alert">
                                    {firstError(errors, 'to')}
                                </p>
                            )}
                        </div>
                        <div className="admin-field">
                            <label htmlFor="analytics-link">Link</label>
                            <Select id="analytics-link" name="link_id" defaultValue={link_id}>
                                <option value={0}>Todos los links</option>
                                {links.map((link) => (
                                    <option key={link.id} value={link.id}>
                                        {link.title}
                                        {link.client_label ? ` · ${link.client_label}` : ''}
                                    </option>
                                ))}
                            </Select>
                        </div>
                        <Button type="submit" variant="primary">
                            Aplicar
                        </Button>
                    </Form>
                )}
            </div>

            <ul className="admin-stats" aria-label="Totales del período">
                {totalCards.map((card) => (
                    <li key={card.label} className="admin-panel admin-stat">
                        <strong>{card.value}</strong>
                        <span>{card.label}</span>
                    </li>
                ))}
            </ul>

            <section className="analytics-section">
                <h2>Actividad por día</h2>
                <div className="gloss rounded-xl bg-neutral-900 p-4 sm:p-5">
                    <TrendChart series={series} />
                </div>
            </section>

            <section className="analytics-section">
                <h2>Embudo de compra</h2>
                <p className="admin-context">De las vistas de productos a los pedidos, en este período.</p>
                <div className="gloss rounded-xl bg-neutral-900 p-4 sm:p-5">
                    <Funnel views={totals.product_views} adds={totals.add_to_cart} quotes={totals.quotes} />
                </div>
            </section>

            {isAdmin && (
                <>
                    <section className="analytics-section">
                        <h2>Productos más vistos</h2>
                        {top_products && top_products.length > 0 ? (
                            <div className="gloss rounded-xl bg-neutral-900 p-4 sm:p-5">
                                <ComparisonBars
                                    items={top_products.map((product) => ({
                                        key: product.product_id,
                                        label: product.name,
                                        sublabel: product.sku,
                                        value: product.views,
                                        details: [
                                            { label: 'Vistas', value: String(product.views) },
                                            { label: 'Pedidos', value: String(product.quotes) },
                                            {
                                                label: 'Stock',
                                                value: stockLabel(product.stock_status),
                                            },
                                        ],
                                    }))}
                                />
                            </div>
                        ) : (
                            <p className="admin-empty">Todavía no hay vistas de productos en este período.</p>
                        )}
                    </section>

                    <section className="analytics-section">
                        <h2>Muchas vistas, cero pedidos</h2>
                        <p className="admin-context">
                            Productos con interés pero sin pedidos: suele ser precio o stock.
                        </p>
                        {zero_quote_products && zero_quote_products.length > 0 ? (
                            <div className="admin-table-wrap">
                                <table className="admin-table">
                                    <thead>
                                        <tr>
                                            <th scope="col">Producto</th>
                                            <th scope="col">Vistas</th>
                                            <th scope="col">Stock</th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {zero_quote_products.map((product) => (
                                            <tr key={product.product_id}>
                                                <th scope="row">
                                                    {product.name}
                                                    <small>{product.sku}</small>
                                                </th>
                                                <td>{product.views}</td>
                                                <td>{stockLabel(product.stock_status)}</td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        ) : (
                            <p className="admin-empty">Ningún producto combina muchas vistas con cero pedidos.</p>
                        )}
                    </section>
                </>
            )}

            <section className="analytics-section">
                <h2>Actividad por link</h2>
                {by_link.length > 0 ? (
                    <div className="gloss rounded-xl bg-neutral-900 p-4 sm:p-5">
                        <ComparisonBars
                            fill="var(--color-neutral-300)"
                            items={by_link.map((link) => ({
                                key: link.link_id,
                                label: link.title,
                                sublabel: link.client_label ?? undefined,
                                value: link.opens,
                                details: [
                                    { label: 'Aperturas', value: String(link.opens) },
                                    { label: 'Pedidos', value: String(link.quotes) },
                                    ...(isAdmin ? [{ label: 'Vendedor', value: link.rep_name || '—' }] : []),
                                ],
                            }))}
                        />
                    </div>
                ) : (
                    <p className="admin-empty">Todavía no hay actividad en tus links en este período.</p>
                )}
            </section>

            {isAdmin && (
                <section className="analytics-section">
                    <h2>Actividad por vendedor</h2>
                    {by_rep && by_rep.length > 0 ? (
                        <div className="admin-table-wrap">
                            <table className="admin-table">
                                <thead>
                                    <tr>
                                        <th scope="col">Vendedor</th>
                                        <th scope="col">Aperturas</th>
                                        <th scope="col">Pedidos</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {by_rep.map((rep) => (
                                        <tr key={rep.member_id}>
                                            <th scope="row">{rep.name || '—'}</th>
                                            <td>{rep.opens}</td>
                                            <td>{rep.quotes}</td>
                                        </tr>
                                    ))}
                                </tbody>
                            </table>
                        </div>
                    ) : (
                        <p className="admin-empty">Todavía no hay actividad de vendedores en este período.</p>
                    )}
                </section>
            )}

            <section className="analytics-section">
                <h2>Actividad reciente</h2>
                {recent.length > 0 ? (
                    <ul className="admin-register">
                        {recent.map((event, index) => (
                            <li key={`${event.occurred_at}-${index}`}>
                                <div>
                                    <strong>{eventLabels[event.event_type] ?? event.event_type}</strong>
                                    <small>
                                        {new Date(event.occurred_at).toLocaleString('es-AR', {
                                            timeZone: rangeTimeZone,
                                        })}{' '}
                                        · {event.link_title}
                                        {event.client_label ? ` · ${event.client_label}` : ''}
                                    </small>
                                    {event.product_name && (
                                        <small>
                                            {event.product_sku} · {event.product_name}
                                        </small>
                                    )}
                                </div>
                            </li>
                        ))}
                    </ul>
                ) : (
                    <p className="admin-empty">Todavía no hay actividad reciente para mostrar.</p>
                )}
            </section>
        </AdminShell>
    );
}
