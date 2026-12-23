import { Link, usePage } from '@inertiajs/react';
import { adminUrl, type Shared, type Workspace } from './Admin';
import { WhatsAppIcon } from './Catalog';
import { ShareButtons } from './ShareButtons';
import { Count, Panel, buttonClass } from './ui';
import { formatDate } from '../lib/dates';
import { formatMoney } from '../lib/money';

export type Selling = {
    links: { id: number; token: string; title: string; client_label: string | null }[];
    new_quotes: {
        id: number;
        buyer_label: string;
        buyer_whatsapp_url: string;
        link_title: string;
        currency: string;
        total_cents: number;
        priced: boolean;
        created_at: string;
    }[];
};

/** What a rep's home opens with: links to share and quotes waiting for an answer. */
export function SellingShortcuts({ workspace, selling }: { workspace: Workspace; selling: Selling }) {
    const links = adminUrl(workspace, 'links');
    const { new_quotes } = usePage<Shared>().props;
    return (
        <div className="grid items-start gap-4 lg:grid-cols-2">
            <Panel
                title="Compartir catálogo"
                action={
                    <Link className={buttonClass('secondary', 'sm')} href={links}>
                        {selling.links.length > 0 ? 'Ver links' : 'Crear link'}
                    </Link>
                }
            >
                {selling.links.length > 0 ? (
                    <ul className="grid gap-4">
                        {selling.links.map((link) => (
                            <li key={link.id} className="grid gap-2">
                                <span className="min-w-0 text-sm [overflow-wrap:anywhere]">
                                    <strong className="font-medium text-white">{link.title}</strong>
                                    {link.client_label && (
                                        <span className="text-neutral-500"> · {link.client_label}</span>
                                    )}
                                </span>
                                <ShareButtons token={link.token} title={link.title} />
                            </li>
                        ))}
                    </ul>
                ) : (
                    <p className="text-sm text-neutral-400">
                        No tenés links activos. Creá uno y mandáselo a tu cliente por WhatsApp.
                    </p>
                )}
            </Panel>
            <Panel
                title="Pedidos nuevos"
                action={
                    <Link
                        className={buttonClass('secondary', 'sm')}
                        href={`${adminUrl(workspace, 'quotes')}?status=new`}
                    >
                        Ver todos <Count value={new_quotes ?? 0} />
                    </Link>
                }
            >
                {selling.new_quotes.length > 0 ? (
                    <ul className="grid gap-4">
                        {selling.new_quotes.map((quote) => (
                            <li key={quote.id} className="flex flex-wrap items-center gap-x-3 gap-y-2">
                                <span className="min-w-40 flex-1 text-sm [overflow-wrap:anywhere]">
                                    <strong className="font-medium text-white">{quote.buyer_label}</strong>{' '}
                                    <span className="text-neutral-500">#{quote.id}</span>
                                    <span className="block text-xs text-neutral-500">
                                        {quote.link_title} · {formatDate(quote.created_at)}
                                    </span>
                                </span>
                                <span className="text-sm font-medium text-white tabular-nums">
                                    {quote.priced ? formatMoney(quote.total_cents, quote.currency) : 'A cotizar'}
                                </span>
                                {quote.buyer_whatsapp_url && (
                                    <a
                                        className={buttonClass('secondary', 'sm')}
                                        href={quote.buyer_whatsapp_url}
                                        target="_blank"
                                        rel="noreferrer"
                                        aria-label={`Abrir WhatsApp con ${quote.buyer_label}`}
                                    >
                                        <WhatsAppIcon /> WhatsApp
                                    </a>
                                )}
                            </li>
                        ))}
                    </ul>
                ) : (
                    <p className="text-sm text-neutral-400">No tenés pedidos sin responder.</p>
                )}
            </Panel>
        </div>
    );
}
