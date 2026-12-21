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
            <Snap />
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

function Snap() {
    const [asked, setAsked] = useState(20);
    const boxes = Math.ceil(asked / 12);
    const sent = boxes * 12;
    const price = unitPrice(products[1].cents, 1);
    return (
        <section className="mx-auto grid max-w-6xl items-center gap-12 px-6 pt-40 lg:grid-cols-[1fr_1.4fr]">
            <div>
                <h2 className={title}>Te piden 20. Salen dos cajas.</h2>
                <p className={lead}>
                    Lo que va por caja se vende por caja. Mové el pedido y mirá cómo se redondea al empaque que cierra.
                </p>
                <label className="mt-10 block">
                    <span className="flex items-baseline justify-between text-sm text-neutral-300">
                        Unidades que pide
                        <span className="font-mono text-2xl text-white tabular-nums">{asked}</span>
                    </span>
                    <input
                        type="range"
                        min={1}
                        max={60}
                        value={asked}
                        onChange={(event) => setAsked(Number(event.target.value))}
                        className={`mt-3 w-full cursor-pointer accent-emerald-400 ${focus}`}
                    />
                </label>
            </div>
            <div>
                <div className="grid grid-cols-3 gap-3 sm:grid-cols-5" aria-hidden>
                    {Array.from({ length: 5 }, (_, box) => (
                        <div key={box} className="landing-box" data-on={box < boxes || undefined}>
                            {Array.from({ length: 12 }, (_, cell) => {
                                const n = box * 12 + cell;
                                return (
                                    <span key={cell} data-kind={n < asked ? 'asked' : n < sent ? 'added' : undefined} />
                                );
                            })}
                        </div>
                    ))}
                </div>
                <div className="mt-6 flex flex-wrap items-baseline justify-between gap-x-8 gap-y-2 border-t border-white/10 pt-4 font-mono text-sm text-neutral-400">
                    <span aria-live="polite">
                        Se envía{' '}
                        <span className="text-white">
                            {boxes} × Caja x12 = {sent} u.
                        </span>
                        {sent > asked && <span className="text-emerald-400"> (+{sent - asked})</span>}
                    </span>
                    <span className="text-white">
                        <Roll value={money(sent * price)} />
                    </span>
                </div>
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
