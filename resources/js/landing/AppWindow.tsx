import { BarChart3, Boxes, Link2, PanelLeft, Search, ShoppingCart, Tags, Upload } from 'lucide-react';
import { useState } from 'react';
import { Badge, Count, IconButton, Kbd, QuoteStatusBadge, SegmentedControl } from '../components/ui';
import { formatMoney } from '../lib/money';

const money = (cents: number) => formatMoney(cents, 'ARS');

const orders = [
    { buyer: 'Martín Gómez', link: 'Ferretería El Tornillo', cents: 2632320, status: 'new' as const, ago: '2 min' },
    { buyer: 'Lucía Fernández', link: 'Almacén Don Pepe', cents: 4891000, status: 'new' as const, ago: '9 min' },
    { buyer: 'Carlos Pérez', link: 'Librería Arcoíris', cents: 11230000, status: 'contacted' as const, ago: '1 h' },
    { buyer: 'Sofía López', link: 'Distribuidora Cuyo', cents: 30456000, status: 'contacted' as const, ago: '2 h' },
    { buyer: 'Julieta Romero', link: 'Ferretería El Tornillo', cents: 6125000, status: 'closed' as const, ago: '3 h' },
    { buyer: 'Pablo Sosa', link: 'Almacén Don Pepe', cents: 2248000, status: 'closed' as const, ago: '5 h' },
];

export function AppWindow() {
    const [filter, setFilter] = useState<'new' | 'contacted' | 'closed' | 'all'>('all');
    const rows = filter === 'all' ? orders : orders.filter((o) => o.status === filter);
    const nav = [
        { icon: ShoppingCart, label: 'Pedidos', on: true, count: 8 },
        { icon: Boxes, label: 'Productos' },
        { icon: Tags, label: 'Listas de precios' },
        { icon: Link2, label: 'Links' },
        { icon: BarChart3, label: 'Analítica' },
        { icon: Upload, label: 'Importar' },
    ];
    return (
        <div className="gloss overflow-hidden rounded-2xl bg-neutral-950 p-2 shadow-[0_40px_120px_-40px_rgb(0_0_0/0.9)]">
            <div className="flex min-h-[460px]">
                <aside className="hidden w-52 shrink-0 flex-col gap-1 p-3 md:flex">
                    <div className="mb-3 flex items-center justify-between px-1">
                        <span className="text-sm font-medium text-white">Distribuidora Andina</span>
                        <IconButton label="Contraer">
                            <PanelLeft />
                        </IconButton>
                    </div>
                    {nav.map(({ icon: Icon, label, on, count }) => (
                        <span
                            key={label}
                            className={`flex items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-sm ${on ? 'gloss-raised text-white' : 'text-neutral-400'}`}
                        >
                            <Icon className="size-4" strokeWidth={1.75} />
                            <span className="flex-1">{label}</span>
                            {count && <Count value={count} />}
                        </span>
                    ))}
                </aside>
                <div className="gloss min-w-0 flex-1 rounded-xl bg-neutral-900 p-5 text-left">
                    <div className="flex flex-wrap items-center justify-between gap-3">
                        <h3 className="text-lg font-semibold tracking-tight text-white">Pedidos</h3>
                        <span className="gloss-inset hidden h-8 items-center gap-2 rounded-lg px-2.5 text-sm text-neutral-500 sm:flex">
                            <Search className="size-3.5" /> Buscar comprador <Kbd>/</Kbd>
                        </span>
                    </div>
                    <div className="mt-4 overflow-x-auto">
                        <SegmentedControl
                            label="Filtrar pedidos"
                            value={filter}
                            onChange={setFilter}
                            options={[
                                { value: 'all', label: 'Todos' },
                                { value: 'new', label: 'Nuevos', count: 2 },
                                { value: 'contacted', label: 'Contactados', count: 2 },
                                { value: 'closed', label: 'Cerrados', count: 2 },
                            ]}
                        />
                    </div>
                    <ul className="mt-4 divide-y divide-white/5">
                        {rows.map((o) => (
                            <li
                                key={o.buyer}
                                className="grid grid-cols-[1fr_auto] items-center gap-x-4 gap-y-1 py-3 sm:grid-cols-[1.2fr_1fr_auto_auto_3rem]"
                            >
                                <span className="text-sm font-medium text-white">{o.buyer}</span>
                                <span className="hidden text-sm text-neutral-500 sm:block">{o.link}</span>
                                <span className="font-mono text-sm text-neutral-200 tabular-nums">
                                    {money(o.cents)}
                                </span>
                                <span className="hidden sm:block">
                                    <QuoteStatusBadge status={o.status} />
                                </span>
                                <span className="hidden text-right text-xs text-neutral-600 sm:block">{o.ago}</span>
                            </li>
                        ))}
                    </ul>
                    <div className="mt-3 flex gap-2">
                        <Badge tone="accent">2 pedidos nuevos hoy</Badge>
                    </div>
                </div>
            </div>
        </div>
    );
}
