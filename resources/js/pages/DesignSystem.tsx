import { ThemePicker } from '../components/ThemePicker';
import { Head } from '@inertiajs/react';
import { ArrowUpRight, PanelLeft, Plus, Search, Trash2 } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import {
    Badge,
    Button,
    Chip,
    Count,
    IconButton,
    Kbd,
    Panel,
    QuoteStatusBadge,
    SearchInput,
    SegmentedControl,
    Select,
    StatusDot,
    Switch,
    TextInput,
    type Tone,
} from '../components/ui';

const tones: Tone[] = ['accent', 'neutral', 'muted', 'danger'];

export default function DesignSystem() {
    return (
        <div className="min-h-screen bg-neutral-950 px-6 py-8 text-neutral-100 sm:px-10" lang="es-AR">
            <Head title="Bulto UI" />
            <header className="mb-8 border-b border-white/5 pb-6">
                <div className="float-right">
                    <ThemePicker />
                </div>
                <h1 className="text-2xl font-semibold tracking-tight text-white">Bulto UI</h1>
                <p className="mt-1 text-sm text-neutral-500">
                    Cada componente sobre el shell (izquierda) y sobre el panel de contenido (derecha).
                </p>
            </header>

            <Row name="Colores">
                <Swatches />
            </Row>
            <Row name="Tipografía">
                <Type />
            </Row>
            <Row name="Button">
                <Buttons />
            </Row>
            <Row name="IconButton">
                <IconButtons />
            </Row>
            <Row name="Badge, StatusDot">
                <Badges />
            </Row>
            <Row name="Chip, Count, Kbd">
                <div className="flex flex-wrap items-center gap-2">
                    <Chip>Caja x12</Chip>
                    <Chip>Bulto x48</Chip>
                    <Count value={3} />
                    <Count value={16} />
                    <Count value={240} />
                    <Kbd>/</Kbd>
                    <Kbd>⌘K</Kbd>
                    <Kbd>Esc</Kbd>
                </div>
            </Row>
            <Row name="SegmentedControl">
                <Segments />
            </Row>
            <Row name="SearchInput, Select">
                <Inputs />
            </Row>
            <Row name="Field, Switch">
                <Fields />
            </Row>
            <Row name="Panel, tabla" wide>
                <Table />
            </Row>
        </div>
    );
}

function Row({ name, wide = false, children }: { name: string; wide?: boolean; children: ReactNode }) {
    return (
        <section className="grid gap-4 border-b border-white/5 py-8 lg:grid-cols-[11rem_minmax(0,1fr)]">
            <h2 className="text-sm font-medium text-neutral-300">{name}</h2>
            <div className={`grid gap-4 ${wide ? '' : 'xl:grid-cols-2'}`}>
                <div className="min-w-0 p-1">{children}</div>
                <div className="gloss min-w-0 rounded-xl bg-neutral-900 p-5">{children}</div>
            </div>
        </section>
    );
}

function Swatches() {
    const swatches = [
        ['neutral-950', 'bg-neutral-950', 'Shell'],
        ['neutral-900', 'bg-neutral-900', 'Panel'],
        ['gloss-raised', 'gloss-raised', 'Superficie'],
        ['gloss-light', 'gloss-light', 'Primario'],
        ['neutral-500', 'bg-neutral-500', 'Texto suave'],
        ['neutral-100', 'bg-neutral-100', 'Texto'],
        ['emerald-400', 'bg-emerald-400', 'Acento'],
        ['red-400', 'bg-red-400', 'Peligro'],
    ];
    return (
        <div className="grid grid-cols-4 gap-3">
            {swatches.map(([token, bg, use]) => (
                <div key={token} className="grid gap-1.5">
                    <span className={`h-10 rounded-lg ring-1 ring-white/10 ${bg}`} />
                    <span className="text-xs text-neutral-200">{use}</span>
                    <span className="text-[11px] text-neutral-500">{token}</span>
                </div>
            ))}
        </div>
    );
}

function Type() {
    return (
        <div className="grid gap-2">
            <p className="text-2xl font-semibold tracking-tight text-white">Título de página</p>
            <p className="text-xl font-semibold tracking-tight text-white">Pedidos</p>
            <p className="text-base font-semibold text-white">Título de panel</p>
            <p className="text-sm text-neutral-100">Texto: Tornillo autoperforante 8x1", caja x12.</p>
            <p className="text-sm text-neutral-400">Secundario: actualizado hoy a las 9:40.</p>
            <p className="text-xs font-medium text-neutral-500">Etiqueta · Lista Mayorista</p>
            <p className="text-2xl font-semibold tracking-tight text-white tabular-nums">$ 26.323,20</p>
            <p className="font-mono text-xs text-neutral-400">AND-001 · Geist Mono</p>
        </div>
    );
}

function Buttons() {
    const [loading, setLoading] = useState(false);
    const load = () => {
        setLoading(true);
        setTimeout(() => setLoading(false), 1500);
    };
    return (
        <div className="grid gap-3">
            <div className="flex flex-wrap gap-2">
                <Button variant="primary">Guardar</Button>
                <Button>Cancelar</Button>
                <Button variant="ghost">Ver más</Button>
                <Button variant="danger" icon={<Trash2 className="size-4" />}>
                    Eliminar
                </Button>
            </div>
            <div className="flex flex-wrap gap-2">
                <Button icon={<ArrowUpRight className="size-4" />}>Abrir catálogo</Button>
                <Button variant="primary" disabled>
                    Deshabilitado
                </Button>
                <Button disabled>Deshabilitado</Button>
            </div>
            <div className="flex flex-wrap gap-2">
                <Button variant="primary" loading className="w-32" />
                <Button loading className="w-32" />
                <Button onClick={load} loading={loading}>
                    {loading ? null : 'Tocá para cargar'}
                </Button>
            </div>
            <div className="flex flex-wrap gap-2">
                <Button size="sm" icon={<Plus className="size-3.5" />}>
                    Nuevo
                </Button>
                <Button size="sm" variant="primary">
                    Chico
                </Button>
            </div>
        </div>
    );
}

function IconButtons() {
    const [on, setOn] = useState(true);
    return (
        <div className="flex flex-wrap gap-2">
            <IconButton label="Contraer menú">
                <PanelLeft />
            </IconButton>
            <IconButton label="Menú fijo" active={on} onClick={() => setOn(!on)}>
                <PanelLeft />
            </IconButton>
            <IconButton label="Buscar">
                <Search />
            </IconButton>
            <IconButton label="Buscar activo" active>
                <Search />
            </IconButton>
            <IconButton label="Deshabilitado" disabled>
                <PanelLeft />
            </IconButton>
        </div>
    );
}

function Badges() {
    return (
        <div className="grid gap-3">
            <div className="flex flex-wrap gap-2">
                <QuoteStatusBadge status="new" />
                <QuoteStatusBadge status="contacted" />
                <QuoteStatusBadge status="closed" />
                <Badge tone="danger">Sin stock</Badge>
                <Badge>Sin precios</Badge>
            </div>
            <div className="flex items-center gap-3">
                {tones.map((tone) => (
                    <StatusDot key={tone} tone={tone} label={tone} />
                ))}
            </div>
        </div>
    );
}

function Segments() {
    const [value, setValue] = useState<'new' | 'contacted' | 'closed' | 'all'>('new');
    return (
        <SegmentedControl
            label="Filtrar pedidos"
            value={value}
            onChange={setValue}
            options={[
                { value: 'new', label: 'Nuevos', count: 8 },
                { value: 'contacted', label: 'Contactados', count: 23 },
                { value: 'closed', label: 'Cerrados', count: 43 },
                { value: 'all', label: 'Todos' },
            ]}
        />
    );
}

function Inputs() {
    return (
        <div className="grid gap-3">
            <SearchInput label="Buscar sección" placeholder="Buscar…" shortcut="⌘K" className="max-w-56" />
            <div className="flex flex-wrap gap-2">
                <SearchInput label="Buscar producto" placeholder="SKU o nombre" className="w-56" />
                <Select aria-label="Lista de precios" defaultValue="mayorista" className="w-44">
                    <option value="mayorista">Mayorista</option>
                    <option value="revendedores">Revendedores</option>
                    <option value="none">Sin precios</option>
                </Select>
            </div>
            <Select aria-label="Moneda" disabled className="w-40">
                <option>ARS</option>
            </Select>
        </div>
    );
}

function Fields() {
    const [pin, setPin] = useState(true);
    const [stock, setStock] = useState(false);
    return (
        <div className="grid gap-4">
            <div className="grid items-start gap-4 sm:grid-cols-2">
                <label className="grid gap-1.5 text-sm font-medium text-neutral-300">
                    Nombre
                    <TextInput defaultValue="Ferretería El Tornillo" />
                </label>
                <label className="grid gap-1.5 text-sm font-medium text-neutral-300">
                    Precio unitario
                    <TextInput defaultValue="0" inputMode="decimal" aria-invalid aria-describedby="price-error" />
                    <span id="price-error" className="text-xs font-normal text-red-400">
                        El precio debe ser mayor que cero.
                    </span>
                </label>
            </div>
            <div className="grid gap-2 text-sm text-neutral-300">
                <label className="flex items-center justify-between gap-4">
                    Pedir PIN al abrir
                    <Switch label="Pedir PIN al abrir" checked={pin} onChange={setPin} />
                </label>
                <label className="flex items-center justify-between gap-4">
                    Mostrar stock
                    <Switch label="Mostrar stock" checked={stock} onChange={setStock} />
                </label>
                <label className="flex items-center justify-between gap-4 text-neutral-500">
                    Precios en USD
                    <Switch label="Precios en USD" checked={false} onChange={() => {}} disabled />
                </label>
            </div>
        </div>
    );
}

function Table() {
    const rows = [
        ['Martín Gómez', 'Ferretería El Tornillo', '$ 26.323,20', 'new'],
        ['Lucía Fernández', 'Almacén Don Pepe', '$ 48.910,00', 'contacted'],
        ['Carlos Pérez', 'Librería Arcoíris', '$ 112.300,00', 'closed'],
    ] as const;
    return (
        <Panel
            title="Últimos pedidos"
            action={
                <Button size="sm" variant="ghost">
                    Ver todos
                </Button>
            }
        >
            <div className="gloss-inset overflow-x-auto rounded-lg [&_td]:border-white/5 [&_th]:border-white/5">
                <table className="w-full min-w-[34rem] text-left text-sm [&_td]:border-b [&_td]:px-4 [&_td]:py-3 [&_th]:border-b [&_th]:px-4 [&_th]:py-3 [&_th]:text-left [&_tbody_tr:last-child>*]:border-b-0 [&_thead]:text-xs [&_thead_th]:font-medium [&_thead]:text-neutral-500">
                    <thead>
                        <tr>
                            <th>Comprador</th>
                            <th>Link</th>
                            <th className="text-right!">Total</th>
                            <th>Estado</th>
                        </tr>
                    </thead>
                    <tbody>
                        {rows.map(([buyer, link, total, status]) => (
                            <tr key={buyer}>
                                <th className="font-medium text-neutral-100">{buyer}</th>
                                <td className="text-neutral-400">{link}</td>
                                <td className="text-right tabular-nums">{total}</td>
                                <td>
                                    <QuoteStatusBadge status={status} />
                                </td>
                            </tr>
                        ))}
                    </tbody>
                </table>
            </div>
        </Panel>
    );
}
