import { Link, router } from '@inertiajs/react';
import { Contact, Link2 } from '../../components/icons';
import { useEffect, useRef, useState } from 'react';
import { AdminShell, EmptyState, Pagination, adminUrl, type Page, type Workspace } from '../../components/Admin';
import { WhatsAppIcon } from '../../components/Catalog';
import { SearchInput, Select, buttonClass } from '../../components/ui';
import { ago } from '../../lib/dates';
import { formatMoney } from '../../lib/money';

type Client = {
    key: string;
    name: string;
    phone_display: string;
    whatsapp_url: string;
    orders: number;
    last_order_at: string;
    totals: { currency: string; cents: number }[];
    unpriced: number;
};

type ClientOrder = 'recent' | 'quiet' | 'frequent';

function ClientRow({ client }: { client: Client }) {
    const label = client.name || client.phone_display;
    return (
        <li>
            <div className="min-w-0 flex-1">
                <strong>{label}</strong>
                {client.name && client.phone_display && <small>{client.phone_display}</small>}
                <small>
                    {client.orders === 1 ? '1 pedido' : `${client.orders} pedidos`} · último {ago(client.last_order_at)}
                </small>
            </div>
            <div className="text-right text-sm text-white tabular-nums">
                {client.totals.map((total) => (
                    <span key={total.currency} className="block font-medium">
                        {formatMoney(total.cents, total.currency, false)}
                    </span>
                ))}
                {client.unpriced > 0 && (
                    <span className="block text-xs text-neutral-500">
                        {client.totals.length > 0 ? `+ ${client.unpriced} a cotizar` : 'A cotizar'}
                    </span>
                )}
            </div>
            {client.whatsapp_url && (
                <a
                    className={`${buttonClass('secondary', 'sm')} max-lg:h-11! max-sm:w-11! max-sm:px-0! max-sm:[&>svg]:size-5`}
                    href={client.whatsapp_url}
                    target="_blank"
                    rel="noreferrer"
                    aria-label={`Abrir WhatsApp con ${label}`}
                >
                    <WhatsAppIcon /> <span className="max-sm:hidden">WhatsApp</span>
                </a>
            )}
        </li>
    );
}

export default function Clients({
    workspace,
    clients,
    search,
    order,
    total_clients,
}: {
    workspace: Workspace;
    clients: Page<Client>;
    search: string;
    order: ClientOrder;
    total_clients: number;
}) {
    const url = adminUrl(workspace, 'clients');
    const [query, setQuery] = useState(search);
    const lastSent = useRef<string | null>(null);

    useEffect(() => {
        if (lastSent.current !== null && search.trim() === lastSent.current) {
            lastSent.current = null;
            return;
        }
        lastSent.current = null;
        setQuery(search);
    }, [search]);

    useEffect(() => {
        const trimmed = query.trim();
        if (trimmed === search.trim()) return;
        const timer = setTimeout(() => {
            lastSent.current = trimmed;
            router.get(url, trimmed ? { q: trimmed, order } : { order }, {
                only: ['clients', 'search', 'order', 'total_clients'],
                preserveState: true,
                preserveScroll: true,
                replace: true,
            });
        }, 250);
        return () => clearTimeout(timer);
    }, [url, query, search, order]);

    const changeOrder = (next: ClientOrder) => {
        const trimmed = query.trim();
        lastSent.current = trimmed;
        router.get(url, trimmed ? { q: trimmed, order: next } : { order: next }, {
            only: ['clients', 'search', 'order', 'total_clients'],
            preserveState: true,
            preserveScroll: true,
            replace: true,
        });
    };

    return (
        <AdminShell workspace={workspace} section="clients" title="Clientes">
            {total_clients === 0 ? (
                <EmptyState
                    icon={Contact}
                    title="Todavía no tenés clientes"
                    actions={
                        <Link className={buttonClass('primary')} href={adminUrl(workspace, 'links')}>
                            <Link2 className="size-4" /> Compartir un link
                        </Link>
                    }
                >
                    Cuando un comprador te mande un pedido desde tu catálogo, aparece acá solo.
                </EmptyState>
            ) : (
                <>
                    <div className="mb-4 flex flex-wrap gap-3">
                        <SearchInput
                            label="Buscar por nombre o teléfono"
                            placeholder="Buscar por nombre o teléfono"
                            maxLength={255}
                            className="min-w-56 flex-1 max-lg:h-11 max-lg:text-base!"
                            value={query}
                            onChange={(event) => setQuery(event.target.value)}
                        />
                        <Select
                            className="w-full sm:w-60"
                            aria-label="Ordenar clientes"
                            value={order}
                            onChange={(event) => changeOrder(event.target.value as ClientOrder)}
                        >
                            <option value="recent">Pidieron hace poco</option>
                            <option value="quiet">Hace más que no piden</option>
                            <option value="frequent">Más pedidos</option>
                        </Select>
                    </div>
                    {clients.data.length > 0 ? (
                        <ul className="admin-register" aria-label="Clientes">
                            {clients.data.map((client) => (
                                <ClientRow key={client.key} client={client} />
                            ))}
                        </ul>
                    ) : (
                        <p className="admin-empty">Ningún cliente coincide con la búsqueda.</p>
                    )}
                    <Pagination page={clients} />
                </>
            )}
        </AdminShell>
    );
}
