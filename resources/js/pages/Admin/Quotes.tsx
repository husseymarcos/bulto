import { Link, useForm, usePage } from '@inertiajs/react';
import { ChevronDown, Link2, ShoppingCart } from 'lucide-react';
import { useState } from 'react';
import {
    AdminShell,
    EmptyState,
    Pagination,
    adminUrl,
    type Page,
    type Shared,
    type Workspace,
} from '../../components/Admin';
import { WhatsAppIcon } from '../../components/Catalog';
import { formatMoney } from '../../lib/money';
import { Count, QuoteStatusText, Select, buttonClass } from '../../components/ui';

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
    buyer_label: string;
    buyer_phone: string;
    buyer_phone_display: string;
    buyer_whatsapp_url: string;
    buyer_note: string | null;
    currency: string;
    total_cents: number;
    items: QuoteItem[];
    status: 'new' | 'contacted' | 'closed';
    created_at: string;
    catalog_link?: { id: number; title: string } | null;
    rep_member?: { id: number; user?: { id: number; name: string } | null } | null;
};

type StatusCounts = { all: number; new: number; contacted: number; closed: number };

const statusLabels: Record<Quote['status'], string> = {
    new: 'Nuevo',
    contacted: 'Contactado',
    closed: 'Cerrado',
};

const filters: { value: '' | Quote['status']; label: string; count: keyof StatusCounts }[] = [
    { value: '', label: 'Todos', count: 'all' },
    { value: 'new', label: 'Nuevos', count: 'new' },
    { value: 'contacted', label: 'Contactados', count: 'contacted' },
    { value: 'closed', label: 'Cerrados', count: 'closed' },
];

function QuoteRow({ quote, url, showRep }: { quote: Quote; url: string; showRep: boolean }) {
    const [expanded, setExpanded] = useState(false);
    const form = useForm({ status: quote.status });
    const detailId = `quote-${quote.id}-detail`;

    const changeStatus = (status: Quote['status']) => {
        form.setData('status', status);
        form.transform(() => ({ status }));
        form.put(`${url}/${quote.id}`, {
            preserveScroll: true,
            onError: () => form.setData('status', quote.status),
        });
    };

    return (
        <li className="border-b border-white/5 last:border-b-0">
            <button
                type="button"
                aria-expanded={expanded}
                aria-controls={detailId}
                onClick={() => setExpanded((value) => !value)}
                className="flex w-full cursor-pointer items-center gap-3 px-4 py-3.5 text-left transition-colors hover:bg-white/[0.03] active:bg-white/5"
            >
                <span className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-1">
                    <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
                        <strong className="text-sm [overflow-wrap:anywhere] text-white">
                            {quote.buyer_label} <span className="font-normal text-neutral-500">#{quote.id}</span>
                        </strong>
                        <span className="flex max-sm:w-full">
                            <QuoteStatusText status={form.data.status} />
                        </span>
                    </span>
                    <strong className="text-sm text-white">
                        {quote.items.some((item) => item.prices_hidden)
                            ? 'A cotizar'
                            : formatMoney(quote.total_cents, quote.currency, false)}
                    </strong>
                    <small className="col-span-2">
                        {quote.catalog_link?.title ?? 'Link'} ·{' '}
                        {showRep && <>Vendedor: {quote.rep_member?.user?.name ?? '—'} · </>}
                        {new Date(quote.created_at).toLocaleString('es-AR')}
                    </small>
                </span>
                <ChevronDown
                    className={`size-5 shrink-0 text-neutral-500 ${expanded ? 'rotate-180' : ''}`}
                    aria-hidden
                />
            </button>
            {form.errors.status && (
                <p className="admin-error px-4 pb-3" role="alert">
                    {form.errors.status}
                </p>
            )}
            {expanded && (
                <div id={detailId} className="grid gap-2 border-t border-white/5 px-4 py-3">
                    {quote.buyer_phone && (
                        <small>
                            Teléfono: <a href={`tel:${quote.buyer_phone}`}>{quote.buyer_phone_display}</a>
                        </small>
                    )}
                    {quote.buyer_note && <small>Nota: {quote.buyer_note}</small>}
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
                    <div className="mt-2 flex flex-wrap items-center gap-3">
                        {quote.buyer_whatsapp_url && (
                            <a
                                className={`${buttonClass('primary')} max-lg:h-11! max-sm:w-full max-lg:text-base!`}
                                href={quote.buyer_whatsapp_url}
                                target="_blank"
                                rel="noreferrer"
                                aria-label={`Abrir WhatsApp con ${quote.buyer_label}`}
                            >
                                <WhatsAppIcon /> Responder por WhatsApp
                            </a>
                        )}
                        <div className="flex items-center gap-3 max-sm:w-full">
                            <span className="text-sm text-neutral-400" aria-hidden>
                                Estado
                            </span>
                            <Select
                                className="w-40 max-sm:flex-1 max-lg:[&>button]:h-11"
                                aria-label={`Estado del pedido #${quote.id}`}
                                value={form.data.status}
                                disabled={form.processing}
                                onChange={(event) => changeStatus(event.target.value as Quote['status'])}
                            >
                                {Object.entries(statusLabels).map(([value, label]) => (
                                    <option key={value} value={value}>
                                        {label}
                                    </option>
                                ))}
                            </Select>
                        </div>
                    </div>
                </div>
            )}
        </li>
    );
}

export default function Quotes({
    workspace,
    quotes,
    filter,
    counts,
}: {
    workspace: Workspace;
    quotes: Page<Quote>;
    filter: string;
    counts: StatusCounts;
}) {
    const url = adminUrl(workspace, 'quotes');
    const { member_role } = usePage<Shared>().props;

    return (
        <AdminShell workspace={workspace} section="quotes" title="Pedidos">
            <nav className="mb-4 flex flex-wrap gap-1 border-b border-white/10" aria-label="Filtrar por estado">
                {filters.map((entry) => {
                    const active = filter === entry.value;
                    return (
                        <Link
                            key={entry.value || 'all'}
                            href={entry.value ? `${url}?status=${entry.value}` : url}
                            aria-current={active ? 'page' : undefined}
                            className={`-mb-px inline-flex items-center gap-2 border-b-2 px-3 py-2 text-sm transition focus-visible:outline-2 focus-visible:outline-emerald-400 ${
                                active
                                    ? 'border-emerald-400 font-medium text-white'
                                    : 'border-transparent text-neutral-400 hover:text-neutral-100'
                            }`}
                        >
                            {entry.label}
                            <Count value={counts[entry.count]} />
                        </Link>
                    );
                })}
            </nav>
            {quotes.data.length === 0 ? (
                <EmptyState
                    icon={ShoppingCart}
                    title={filter ? 'No hay pedidos con este estado' : 'Todavía no llegaron pedidos'}
                    actions={
                        !filter && (
                            <Link className={buttonClass('primary')} href={adminUrl(workspace, 'links')}>
                                <Link2 className="size-4" /> Compartir un link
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
                        <QuoteRow key={quote.id} quote={quote} url={url} showRep={member_role !== 'rep'} />
                    ))}
                </ul>
            )}
            <Pagination page={quotes} />
        </AdminShell>
    );
}
