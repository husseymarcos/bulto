import { Check, ChevronDown, Minus, Plus, TriangleAlert } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import cinta from '../../images/landing/cinta.webp';
import cuaderno from '../../images/landing/cuaderno.webp';
import esponja from '../../images/landing/esponja.webp';
import guante from '../../images/landing/guante.webp';
import lavandina from '../../images/landing/lavandina.webp';
import taper from '../../images/landing/taper.webp';
import tornillo from '../../images/landing/tornillo.webp';
import vaso from '../../images/landing/vaso.webp';
import { WhatsAppIcon } from '../components/Catalog';
import { PalletStack } from './PalletStack';
import { Roll } from './Roll';
import { CTA, focus } from './chrome';
import { money, unitPrice } from './pricing';
import { BuyerPhone, RepBoard } from './visuals';

const title = 'text-4xl font-semibold tracking-[-0.04em] text-balance text-white sm:text-5xl';
const lead = 'mt-4 max-w-md text-[15px] leading-relaxed text-neutral-400';

const products = [
    { sku: 'AND-009', name: 'Vaso térmico 350 ml', photo: vaso, cents: 450000 },
    { sku: 'AND-005', name: 'Lavandina concentrada 1 L', photo: lavandina, cents: 89000 },
    { sku: 'AND-007', name: 'Esponja doble uso', photo: esponja, cents: 32000 },
    { sku: 'AND-001', name: 'Tornillo autoperforante 8x1"', photo: tornillo, cents: 4500 },
    { sku: 'AND-014', name: 'Cuaderno tapa dura 84 hojas', photo: cuaderno, cents: 245000 },
    { sku: 'AND-004', name: 'Guante de nitrilo talle M', photo: guante, cents: 210000 },
    { sku: 'AND-011', name: 'Taper hermético 1,5 L', photo: taper, cents: 320000 },
    { sku: 'AND-015', name: 'Cinta adhesiva 48 mm', photo: cinta, cents: 139000 },
];

export default function BelowFold({ contactUrl }: { contactUrl: string | null }) {
    return (
        <>
            <Belt />
            <Order />
            <Ripple />
            <section className="mx-auto grid max-w-6xl items-center gap-14 px-6 pt-40 lg:grid-cols-2">
                <div className="lg:order-2">
                    <h2 className={title}>Y tu comprador arma el pedido solo.</h2>
                    <p className={lead}>
                        El link abre dentro de WhatsApp, sin cuenta ni descarga. Elige empaque y cantidad, y le llega a
                        su vendedor de siempre. Probalo.
                    </p>
                </div>
                <BuyerPhone />
            </section>
            <section id="vendedores" className="mx-auto max-w-6xl scroll-mt-8 px-6 pt-40">
                <h2 className={`${title} max-w-2xl`}>Cada vendedor con su link y sus pedidos.</h2>
                <p className={`${lead} mb-10`}>
                    Los pedidos llegan a su WhatsApp y quedan a su nombre. No ve costos, márgenes ni los clientes de
                    otros.
                </p>
                <RepBoard />
            </section>
            <Faq contactUrl={contactUrl} />
            <Close contactUrl={contactUrl} />
        </>
    );
}

/** Latches to true once the element has scrolled into view. */
function useSeen<T extends Element>() {
    const ref = useRef<T>(null);
    const [seen, setSeen] = useState(false);
    useEffect(() => {
        const element = ref.current;
        if (!element) return;
        const observer = new IntersectionObserver(
            ([entry]) => {
                if (!entry.isIntersecting) return;
                setSeen(true);
                observer.disconnect();
            },
            { rootMargin: '0px 0px -20% 0px' },
        );
        observer.observe(element);
        return () => observer.disconnect();
    }, []);
    return [ref, seen] as const;
}

// The product whose spreadsheet row arrives with an error.
const BROKEN = 3;

/** Two copies of the same moving track, each clipped to one side of the gate. */
function Belt() {
    const items = [0, 1, 2].flatMap((copy) => products.map((product, i) => ({ product, i, key: `${copy}-${i}` })));
    return (
        <section id="como-funciona" className="scroll-mt-8 pt-28">
            <div className="mx-auto max-w-6xl px-6">
                <h2 className={`${title} max-w-2xl`}>Entra tu Excel. Sale tu catálogo.</h2>
                <p className={lead}>
                    Subís la planilla que ya tenés. Si una fila tiene un error, te dice cuál y por qué, y el resto pasa
                    igual.
                </p>
            </div>
            <div className="landing-belt relative mx-auto mt-14 h-[20rem] max-w-[1900px] overflow-hidden">
                <div className="absolute inset-0 [clip-path:inset(0_50%_0_0)]">
                    <ul className="landing-track" aria-hidden>
                        {items.map(({ product, i, key }) => (
                            <li
                                key={key}
                                className="grid h-full w-58 shrink-0 content-center font-mono text-[11.5px] text-neutral-400"
                            >
                                {[
                                    ['A', product.sku],
                                    ['B', product.name],
                                    ['C', '12'],
                                    ['D', i === BROKEN ? '' : money(unitPrice(product.cents, 1))],
                                    ['E', '48'],
                                    ['F', money(unitPrice(product.cents, 2))],
                                ].map(([column, value]) => (
                                    <span
                                        key={column}
                                        className="-mt-px flex h-9 items-center border border-white/10 bg-neutral-900"
                                    >
                                        <span className="grid h-full w-8 shrink-0 place-items-center border-r border-white/10 text-neutral-600">
                                            {column}
                                        </span>
                                        <span className="truncate px-2.5">{value}</span>
                                    </span>
                                ))}
                            </li>
                        ))}
                    </ul>
                </div>
                <div className="absolute inset-0 [clip-path:inset(0_0_0_50%)]">
                    <ul className="landing-track">
                        {items.map(({ product, i, key }) => (
                            <li key={key} className="grid h-full w-58 shrink-0 content-center">
                                {i === BROKEN ? (
                                    <div className="grid h-[17.5rem] content-center justify-items-center gap-3 rounded-xl border border-dashed border-red-400/50 px-6 text-center">
                                        <TriangleAlert className="size-6 text-red-400" strokeWidth={1.75} />
                                        <p className="text-sm font-medium text-white">Fila 5 con error</p>
                                        <p className="font-mono text-xs text-red-300">Precio vacío en Caja x12</p>
                                    </div>
                                ) : (
                                    <div className="gloss h-[17.5rem] overflow-hidden rounded-xl bg-neutral-900">
                                        <img
                                            src={product.photo}
                                            alt=""
                                            width={480}
                                            height={480}
                                            className="h-48 w-full object-cover"
                                        />
                                        <div className="px-4 py-3">
                                            <p className="truncate text-sm font-medium text-white">{product.name}</p>
                                            <p className="mt-1 font-mono text-xs text-neutral-400">
                                                Caja x12 · {money(unitPrice(product.cents, 1))} c/u
                                            </p>
                                        </div>
                                    </div>
                                )}
                            </li>
                        ))}
                    </ul>
                </div>
                <div aria-hidden className="landing-gate" />
            </div>
        </section>
    );
}

const MAX_UNITS = 96;
const order = [
    { product: products[1], units: 20 },
    { product: products[6], units: 7 },
    { product: products[0], units: 44 },
    { product: products[7], units: 12 },
];

/** Closed packs that cover the units asked for. Four cajas make a bulto. */
function pack(asked: number, cents: number) {
    const boxes = Math.ceil(asked / 12);
    const bultos = Math.floor(boxes / 4);
    const cajas = boxes % 4;
    const label = [
        bultos > 0 && `${bultos} ${bultos === 1 ? 'bulto' : 'bultos'}`,
        cajas > 0 && `${cajas} ${cajas === 1 ? 'caja' : 'cajas'}`,
    ]
        .filter(Boolean)
        .join(' y ');
    return {
        label: label || 'Nada',
        units: boxes * 12,
        extra: boxes * 12 - asked,
        total: bultos * 48 * unitPrice(cents, 2) + cajas * 12 * unitPrice(cents, 1),
    };
}

/** A whole order: the loose units asked for on the left, the closed packs that ship on the right. */
function Order() {
    const [asked, setAsked] = useState(order.map((line) => line.units));
    const lines = order.map(({ product }, i) => ({ product, asked: asked[i], ...pack(asked[i], product.cents) }));
    const update = (i: number, units: number) =>
        setAsked((all) => all.map((n, j) => (j === i ? Math.min(MAX_UNITS, Math.max(0, units)) : n)));
    const columns = 'md:grid-cols-[80px_1.2fr_150px_1.4fr_170px] md:gap-x-7';
    const button = `grid size-9 cursor-pointer place-items-center rounded-md text-neutral-300 transition hover:bg-white/5 active:scale-95 disabled:cursor-default disabled:opacity-40 ${focus}`;
    return (
        <section className="mx-auto max-w-6xl px-6 pt-40">
            <h2 className={`${title} max-w-2xl`}>Te piden suelto. Sale cerrado.</h2>
            <p className={lead}>
                Cada producto sale en su empaque y con el precio de ese empaque. Cambiá las cantidades del pedido.
            </p>
            <div aria-hidden className={`mt-12 hidden pb-3 text-sm text-neutral-500 md:grid ${columns}`}>
                <span className="col-span-2">Producto</span>
                <span>Te piden</span>
                <span>Sale</span>
                <span className="text-right">Total</span>
            </div>
            <ul className="mt-12 divide-y divide-white/10 border-y border-white/10 md:mt-0">
                {lines.map(({ product, asked: n, label, units, extra, total }, i) => (
                    <li
                        key={product.sku}
                        className={`grid grid-cols-[64px_1fr_auto] items-center gap-x-4 gap-y-3 py-4 ${columns}`}
                    >
                        <img
                            src={product.photo}
                            alt=""
                            width={480}
                            height={480}
                            className="size-16 rounded-lg object-cover md:size-20"
                        />
                        <p className="col-span-2 font-medium text-pretty text-white md:col-span-1">{product.name}</p>
                        <div className="gloss-raised col-span-2 flex w-fit items-center rounded-lg p-0.5 md:col-span-1">
                            <button
                                type="button"
                                className={button}
                                aria-label={`Quitar una unidad de ${product.name}`}
                                disabled={n === 0}
                                onClick={() => update(i, n - 1)}
                            >
                                <Minus className="size-4" />
                            </button>
                            <input
                                inputMode="numeric"
                                aria-label={`Unidades de ${product.name}`}
                                value={n}
                                onFocus={(event) => event.target.select()}
                                onChange={(event) => update(i, Number(event.target.value.replace(/\D/g, '')))}
                                className={`h-9 w-10 rounded-md bg-transparent text-center font-mono text-base text-white tabular-nums ${focus}`}
                            />
                            <button
                                type="button"
                                className={button}
                                aria-label={`Agregar una unidad de ${product.name}`}
                                disabled={n === MAX_UNITS}
                                onClick={() => update(i, n + 1)}
                            >
                                <Plus className="size-4" />
                            </button>
                        </div>
                        <div className="text-right md:text-left" aria-live="polite">
                            <p
                                key={label}
                                className="landing-pack text-xl font-semibold tracking-[-0.03em] text-white md:text-3xl"
                            >
                                {label}
                            </p>
                            <p className="mt-0.5 font-mono text-xs text-neutral-400 tabular-nums">
                                {units} u.
                                {extra > 0 && <span className="text-emerald-400"> (+{extra})</span>}
                            </p>
                        </div>
                        <p className="col-span-full text-right font-mono text-sm text-white md:col-span-1 md:text-base">
                            <Roll value={money(total)} />
                        </p>
                    </li>
                ))}
            </ul>
            <div className="flex items-baseline justify-between pt-5">
                <span className="text-sm text-neutral-400">Total del pedido</span>
                <span className="font-mono text-2xl text-white sm:text-3xl">
                    <Roll value={money(lines.reduce((sum, line) => sum + line.total, 0))} />
                </span>
            </div>
        </section>
    );
}

const clients = [
    'Ferretería El Tornillo',
    'Almacén Don Pepe',
    'Librería Arcoíris',
    'Distribuidora Cuyo',
    'Kiosco La Esquina',
    'Bazar Mitre',
    'Autoservicio Norte',
    'Pinturería Roca',
    'Limpieza Total',
    'Papelera del Sur',
    'Mercadito Belgrano',
    'Corralón San Juan',
];

function Ripple() {
    const [percent, setPercent] = useState(0);
    const [ref, seen] = useSeen<HTMLDivElement>();
    const base = unitPrice(products[4].cents, 1);
    const price = Math.round((base * (100 + percent)) / 100);
    const button = `gloss-raised grid size-12 cursor-pointer place-items-center rounded-xl text-white transition hover:brightness-125 active:translate-y-px disabled:cursor-default disabled:opacity-40 ${focus}`;
    return (
        <section className="mx-auto max-w-6xl px-6 pt-40">
            <div className="flex flex-col gap-8 md:flex-row md:items-end md:justify-between">
                <div>
                    <h2 className={`${title} max-w-xl`}>Subió el dólar. Cambiás un precio.</h2>
                    <p className={lead}>
                        Todos los links que ya mandaste se actualizan. Nadie pide con la lista de la semana pasada.
                    </p>
                </div>
                <div className="flex items-center gap-4">
                    <button
                        type="button"
                        className={button}
                        aria-label="Bajar 5%"
                        disabled={percent <= -20}
                        onClick={() => setPercent((p) => p - 5)}
                    >
                        <Minus className="size-5" />
                    </button>
                    <span className="w-24 text-center font-mono text-3xl text-white tabular-nums" aria-live="polite">
                        {percent > 0 ? '+' : ''}
                        {percent}%
                    </span>
                    <button
                        type="button"
                        className={button}
                        aria-label="Subir 5%"
                        disabled={percent >= 40}
                        onClick={() => setPercent((p) => p + 5)}
                    >
                        <Plus className="size-5" />
                    </button>
                </div>
            </div>
            <div
                ref={ref}
                data-in={seen || undefined}
                className="landing-settle mt-12 grid grid-cols-2 overflow-hidden rounded-xl border-t border-l border-white/10 md:grid-cols-3 lg:grid-cols-4"
            >
                {clients.map((client, i) => (
                    <div key={client} className="relative border-r border-b border-white/10 p-4 sm:p-5">
                        <span
                            key={percent}
                            aria-hidden
                            className={percent === 0 ? 'hidden' : 'landing-flash'}
                            style={{ animationDelay: `${i * 45}ms` }}
                        />
                        <p className="relative truncate text-sm text-neutral-400">{client}</p>
                        <p className="relative mt-3 flex items-center justify-between font-mono text-[15px] text-white tabular-nums sm:text-lg">
                            <Roll value={money(price)} delay={i * 45} />
                            <Check className="hidden size-4 text-emerald-400 sm:block" />
                        </p>
                    </div>
                ))}
            </div>
        </section>
    );
}

/** Opens a WhatsApp chat with Bulto. */
function ContactLink({ href, className = '' }: { href: string; className?: string }) {
    return (
        <a
            href={href}
            target="_blank"
            rel="noreferrer"
            className={`inline-flex h-11 items-center justify-center gap-2 rounded-lg text-[15px] font-medium transition active:translate-y-px ${focus} ${className}`}
        >
            <WhatsAppIcon /> Escribinos por WhatsApp
        </a>
    );
}

const questions = [
    {
        q: '¿Cuánto cuesta?',
        a: 'Nada durante la beta, y no pedimos tarjeta. Antes de que haya un plan pago te avisamos.',
    },
    {
        q: '¿Mi comprador necesita crear una cuenta?',
        a: 'No. Abre el link que le mandaste y arma el pedido. Si activaste el PIN, lo ingresa una vez.',
    },
    {
        q: '¿Se cobra online?',
        a: 'No. El pedido termina como un mensaje de WhatsApp a tu vendedor y vos cobrás como siempre: transferencia, cheque o cuenta corriente.',
    },
    {
        q: '¿Reemplaza mi sistema de gestión?',
        a: 'No. Bulto se apoya en tu Excel o tu sistema actual: importás el catálogo y lo mantenés al día desde ahí.',
    },
    {
        q: '¿Puedo tener precios en dólares?',
        a: 'Sí. Cada lista tiene su moneda, ARS o USD, y los totales se calculan sin redondeos.',
    },
    {
        q: '¿Qué pasa con los links que ya mandé si cambio un precio?',
        a: 'Se actualizan. Nadie vuelve a pedir con la lista de la semana pasada.',
    },
];

function Faq({ contactUrl }: { contactUrl: string | null }) {
    return (
        <section
            id="preguntas"
            className="mx-auto grid max-w-6xl scroll-mt-8 gap-10 px-6 pt-32 lg:grid-cols-[1fr_1.6fr]"
        >
            <div>
                <h2 className="text-4xl font-semibold tracking-[-0.04em] text-balance text-white">
                    Lo que suelen preguntar
                </h2>
                {contactUrl && (
                    <ContactLink
                        href={contactUrl}
                        className="gloss-raised mt-8 px-5 text-neutral-100 hover:brightness-125"
                    />
                )}
            </div>
            <div className="divide-y divide-white/10 border-y border-white/10">
                {questions.map(({ q, a }) => (
                    <details key={q} className="group">
                        <summary
                            className={`flex cursor-pointer list-none items-center justify-between gap-4 rounded-md py-5 font-medium text-white [&::-webkit-details-marker]:hidden ${focus}`}
                        >
                            {q}
                            <ChevronDown className="size-4 shrink-0 text-neutral-500 transition-transform duration-200 ease-out group-open:rotate-180" />
                        </summary>
                        <p className="max-w-xl pb-6 text-[15px] leading-relaxed text-neutral-400">{a}</p>
                    </details>
                ))}
            </div>
        </section>
    );
}

function Close({ contactUrl }: { contactUrl: string | null }) {
    const [ref, seen] = useSeen<HTMLDivElement>();
    return (
        <section className="px-3 pt-36 pb-6 sm:px-6">
            <div
                ref={ref}
                className="landing-mint mx-auto grid max-w-7xl items-center gap-6 overflow-hidden rounded-3xl px-6 pt-14 sm:px-14 lg:grid-cols-[1.4fr_1fr] lg:pt-0"
            >
                <div className="lg:py-24">
                    <h2 className="text-5xl leading-[0.95] font-semibold tracking-[-0.055em] text-[#022c22] sm:text-7xl">
                        Mandá el link en vez del PDF.
                    </h2>
                    <p className="mt-6 max-w-sm text-[17px] text-[#064e3b]">
                        Cargá tu catálogo, creá la primera lista y compartila hoy.
                    </p>
                    <div className="mt-8 flex flex-wrap gap-2 [--color-emerald-400:#022c22]">
                        <CTA href="/register" size="lg" look="ghost">
                            <span className="-mx-5 inline-flex h-11 items-center rounded-lg bg-[#022c22] px-6 text-[#ecfdf5]">
                                Crear cuenta
                            </span>
                        </CTA>
                        {contactUrl && (
                            <ContactLink href={contactUrl} className="px-4 text-[#022c22] hover:bg-[#022c22]/10" />
                        )}
                    </div>
                </div>
                <div className="mx-auto w-full max-w-sm lg:max-w-none">
                    <PalletStack tier={seen ? 2 : 0} />
                </div>
            </div>
        </section>
    );
}
