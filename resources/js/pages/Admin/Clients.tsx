import { Link } from '@inertiajs/react';
import { Contact, Link2 } from 'lucide-react';
import { useDeferredValue, useMemo, useState } from 'react';
import { AdminShell, EmptyState, adminUrl, type Workspace } from '../../components/Admin';
import { WhatsAppIcon } from '../../components/Catalog';
import { Button, SearchInput, Select, buttonClass } from '../../components/ui';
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

type Order = 'recent' | 'quiet' | 'frequent';

const pageSize = 50;

function normalize(value: string) {
    return value.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
}

function ago(date: string) {
    const midnight = (value: Date) => new Date(value.getFullYear(), value.getMonth(), value.getDate()).getTime();
    const days = Math.max(0, Math.round((midnight(new Date()) - midnight(new Date(date))) / 86_400_000));
    if (days === 0) return 'hoy';
    if (days === 1) return 'ayer';
    if (days < 60) return `hace ${days} días`;
    if (days < 730) return `hace ${Math.floor(days / 30)} meses`;
    return `hace ${Math.floor(days / 365)} años`;
}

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

export default function Clients({ workspace, clients }: { workspace: Workspace; clients: Client[] }) {
    const [query, setQuery] = useState('');
    const [order, setOrder] = useState<Order>('recent');
    const [limit, setLimit] = useState(pageSize);
    const needle = normalize(useDeferredValue(query).trim());
    const matches = useMemo(() => {
        const digits = /^[\d\s+()-]+$/.test(needle) ? needle.replace(/\D/g, '') : '';
        const found = clients.filter(
            (client) =>
                normalize(client.name).includes(needle) ||
                (digits !== '' && client.phone_display.replace(/\D/g, '').includes(digits)),
        );
        // The server sends the most recent first.
        if (order === 'quiet') return found.reverse();
        if (order === 'frequent') return found.sort((a, b) => b.orders - a.orders);
        return found;
    }, [clients, needle, order]);

    return (
        <AdminShell workspace={workspace} section="clients" title="Clientes">
            {clients.length === 0 ? (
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
                            className="min-w-56 flex-1 max-lg:h-11 max-lg:text-base!"
                            value={query}
                            onChange={(event) => {
                                setQuery(event.target.value);
                                setLimit(pageSize);
                            }}
                        />
                        <Select
                            className="w-full sm:w-60"
                            aria-label="Ordenar clientes"
                            value={order}
                            onChange={(event) => setOrder(event.target.value as Order)}
                        >
                            <option value="recent">Pidieron hace poco</option>
                            <option value="quiet">Hace más que no piden</option>
                            <option value="frequent">Más pedidos</option>
                        </Select>
                    </div>
                    {matches.length > 0 ? (
                        <ul className="admin-register" aria-label="Clientes">
                            {matches.slice(0, limit).map((client) => (
                                <ClientRow key={client.key} client={client} />
                            ))}
                        </ul>
                    ) : (
                        <p className="admin-empty">Ningún cliente coincide con la búsqueda.</p>
                    )}
                    {matches.length > limit && (
                        <div className="mt-4 flex justify-center">
                            <Button onClick={() => setLimit((value) => value + pageSize)}>
                                Mostrar más ({matches.length - limit})
                            </Button>
                        </div>
                    )}
                </>
            )}
        </AdminShell>
    );
}
