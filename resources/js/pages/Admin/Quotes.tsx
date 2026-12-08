import { Form, Link } from '@inertiajs/react';
import { AdminShell, Pagination, adminUrl, type Page, type Workspace } from '../../components/Admin';
import { formatMoney } from '../../lib/money';

type QuoteItem = {
    product_id: number;
    packaging_tier_id: number;
    sku: string;
    name: string;
    tier_label: string;
    units_per_pack: number;
    packs: number;
    unit_price_cents: number;
    line_total_cents: number;
    prices_hidden?: boolean;
};

type Quote = {
    id: number;
    buyer_name: string;
    buyer_phone: string;
    buyer_note: string | null;
    currency: string;
    total_cents: number;
    items: QuoteItem[];
    status: 'new' | 'contacted' | 'closed';
    created_at: string;
    catalog_link?: { id: number; title: string } | null;
    rep_member?: { id: number; user?: { id: number; name: string } | null } | null;
};

const statusLabels: Record<Quote['status'], string> = {
    new: 'Nuevo',
    contacted: 'Contactado',
    closed: 'Cerrado',
};

const filters: { value: '' | Quote['status']; label: string }[] = [
    { value: '', label: 'Todos' },
    { value: 'new', label: 'Nuevos' },
    { value: 'contacted', label: 'Contactados' },
    { value: 'closed', label: 'Cerrados' },
];

export default function Quotes({
    workspace,
    member_role,
    quotes,
    filter,
}: {
    workspace: Workspace;
    member_role: 'admin' | 'rep';
    quotes: Page<Quote>;
    filter: string;
}) {
    const url = adminUrl(workspace, 'quotes');
    const navSections =
        member_role === 'rep'
            ? [
                  { path: 'links', label: 'Enlaces' },
                  { path: 'quotes', label: 'Pedidos' },
                  { path: 'analytics', label: 'Analítica' },
              ]
            : undefined;

    return (
        <AdminShell workspace={workspace} section="quotes" navSections={navSections} title="Pedidos">
            <nav className="admin-actions" aria-label="Filtrar por estado">
                {filters.map((entry) => (
                    <Link
                        key={entry.value || 'all'}
                        href={entry.value ? `${url}?status=${entry.value}` : url}
                        aria-current={filter === entry.value ? 'page' : undefined}
                        className={filter === entry.value ? 'admin-primary' : 'admin-secondary'}
                    >
                        {entry.label}
                    </Link>
                ))}
            </nav>
            {quotes.data.length === 0 ? (
                <p className="admin-empty">Todavía no hay pedidos en esta página.</p>
            ) : (
                <ul className="admin-quotes">
                    {quotes.data.map((quote) => (
                        <li key={quote.id} className="admin-panel admin-quote">
                            <div className="admin-quote-head">
                                <div>
                                    <strong>{quote.buyer_name}</strong>
                                    <small>
                                        <a href={`tel:${quote.buyer_phone}`}>{quote.buyer_phone}</a> · Pedido #
                                        {quote.id} · {new Date(quote.created_at).toLocaleString('es-AR')}
                                    </small>
                                    <small>
                                        {quote.catalog_link?.title ?? 'Enlace'} · Vendedor:{' '}
                                        {quote.rep_member?.user?.name ?? '—'} ·{' '}
                                        <span className={`admin-quote-status admin-quote-status-${quote.status}`}>
                                            {statusLabels[quote.status]}
                                        </span>
                                    </small>
                                    {quote.buyer_note && <small>Nota: {quote.buyer_note}</small>}
                                </div>
                                <strong>
                                    {quote.items.some((item) => item.prices_hidden)
                                        ? 'A cotizar'
                                        : formatMoney(quote.total_cents, quote.currency, false)}
                                </strong>
                            </div>
                            <ul className="admin-quote-items">
                                {quote.items.map((item) => (
                                    <li key={item.packaging_tier_id}>
                                        <span>
                                            {item.sku} · {item.name} · {item.packs} × {item.tier_label} ={' '}
                                            {item.packs * item.units_per_pack} u.
                                        </span>
                                        <strong>
                                            {item.prices_hidden
                                                ? 'A cotizar'
                                                : formatMoney(item.line_total_cents, quote.currency, false)}
                                        </strong>
                                    </li>
                                ))}
                            </ul>
                            <Form action={`${url}/${quote.id}`} method="put" className="admin-quote-update">
                                {({ errors, processing }) => (
                                    <>
                                        <label htmlFor={`status-${quote.id}`}>Estado</label>
                                        <select id={`status-${quote.id}`} name="status" defaultValue={quote.status}>
                                            {Object.entries(statusLabels).map(([value, label]) => (
                                                <option key={value} value={value}>
                                                    {label}
                                                </option>
                                            ))}
                                        </select>
                                        <button type="submit" className="admin-secondary" disabled={processing}>
                                            Guardar estado
                                        </button>
                                        {errors.status && (
                                            <p className="admin-error" role="alert">
                                                {errors.status}
                                            </p>
                                        )}
                                    </>
                                )}
                            </Form>
                        </li>
                    ))}
                </ul>
            )}
            <Pagination page={quotes} />
        </AdminShell>
    );
}
