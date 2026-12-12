import { Form, Link } from '@inertiajs/react';
import { Link2, ShoppingCart } from 'lucide-react';
import { AdminShell, EmptyState, Pagination, adminUrl, type Page, type Workspace } from '../../components/Admin';
import { formatMoney } from '../../lib/money';
import { Button, buttonClass, QuoteStatusBadge, Select } from '../../components/ui';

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
    quotes,
    filter,
}: {
    workspace: Workspace;
    quotes: Page<Quote>;
    filter: string;
}) {
    const url = adminUrl(workspace, 'quotes');

    return (
        <AdminShell workspace={workspace} section="quotes" title="Pedidos">
            <nav className="admin-actions" aria-label="Filtrar por estado">
                {filters.map((entry) => (
                    <Link
                        key={entry.value || 'all'}
                        href={entry.value ? `${url}?status=${entry.value}` : url}
                        aria-current={filter === entry.value ? 'page' : undefined}
                        className={filter === entry.value ? buttonClass('primary') : buttonClass('secondary')}
                    >
                        {entry.label}
                    </Link>
                ))}
            </nav>
            {quotes.data.length === 0 ? (
                <EmptyState
                    icon={ShoppingCart}
                    title={filter ? 'No hay pedidos con este estado' : 'Todavía no llegaron pedidos'}
                    actions={
                        !filter && (
                            <Link className={buttonClass('primary')} href={adminUrl(workspace, 'links')}>
                                <Link2 className="size-4" /> Compartir un enlace
                            </Link>
                        )
                    }
                >
                    {filter
                        ? 'Probá con otro filtro para ver el resto de los pedidos.'
                        : 'Cuando un comprador arme un carrito desde tu catálogo y lo envíe por WhatsApp, el pedido aparece acá.'}
                </EmptyState>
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
                                        <QuoteStatusBadge status={quote.status} />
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
                                        <Select id={`status-${quote.id}`} name="status" defaultValue={quote.status}>
                                            {Object.entries(statusLabels).map(([value, label]) => (
                                                <option key={value} value={value}>
                                                    {label}
                                                </option>
                                            ))}
                                        </Select>
                                        <Button type="submit" variant="secondary" disabled={processing}>
                                            Guardar estado
                                        </Button>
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
