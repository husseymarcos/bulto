import { Head } from '@inertiajs/react';
import { ChevronDown, CircleDollarSign, EyeOff, FileSpreadsheet, Lock, PackageCheck, Smartphone } from 'lucide-react';
import type { ReactNode } from 'react';
import { CTA, Footer, Heading, Nav, focus, rise } from '../landing/chrome';
import {
    AppWindow,
    BuyerPhone,
    ImportResult,
    IncomingOrder,
    IntentBoard,
    LinkSettings,
    PackSnap,
    PriceUpdate,
    RepBoard,
    SharePreview,
    Well,
} from '../landing/visuals';

export default function Welcome() {
    return (
        <div className="min-h-screen overflow-x-clip bg-neutral-950 text-neutral-100">
            <Head title="Bulto · Catálogos privados para mayoristas">
                <meta
                    name="description"
                    content="Un link por comprador, precios por unidad, caja y bulto, y todos los pedidos de WhatsApp en una bandeja."
                />
            </Head>
            <div
                aria-hidden
                className="pointer-events-none absolute inset-x-0 top-0 h-[720px] bg-[radial-gradient(ellipse_60%_50%_at_50%_0%,rgb(52_211_153/0.10),transparent_70%)]"
            />
            <Nav />
            <main>
                <Hero />
                <Problem />
                <HowItWorks />
                <Buyer />
                <Features />
                <Reps />
                <Intent />
                <Faq />
                <Close />
            </main>
            <Footer />
        </div>
    );
}

function Hero() {
    return (
        <>
            <section className="relative mx-auto max-w-4xl px-6 pt-20 text-center sm:pt-28">
                <a
                    {...rise(0)}
                    href="#como-funciona"
                    className={`landing-rise gloss inline-flex h-7 items-center gap-2 rounded-full px-3 text-xs text-neutral-300 ${focus}`}
                >
                    <span className="size-1.5 rounded-full bg-emerald-400 shadow-[0_0_6px_var(--color-emerald-400)]" />
                    Nuevo: importación desde Excel con errores por fila
                </a>
                <h1
                    {...rise(1)}
                    className="landing-rise mt-6 text-5xl font-semibold tracking-[-0.04em] text-balance text-white sm:text-7xl"
                >
                    Catálogos privados para mayoristas
                </h1>
                <p {...rise(2)} className="landing-rise mx-auto mt-6 max-w-xl text-lg text-neutral-400">
                    Un link por comprador, precios por unidad, caja y bulto, y todos los pedidos de WhatsApp en una
                    bandeja.
                </p>
                <div {...rise(3)} className="landing-rise mt-9 flex justify-center gap-2">
                    <CTA href="/register" size="lg">
                        Crear cuenta
                    </CTA>
                    <CTA href="/login" look="secondary" size="lg">
                        Ingresar
                    </CTA>
                </div>
            </section>
            <section
                aria-label="Bandeja de pedidos"
                className="relative mx-auto mt-20 max-w-6xl px-6 [perspective:1600px]"
            >
                <div className="landing-tilt">
                    <AppWindow />
                </div>
            </section>
        </>
    );
}

function Problem() {
    const rows = [
        ['Un PDF de 40 MB por WhatsApp', 'Un link que abre en el celular'],
        ['Precios viejos a los tres días', 'Cambiás un precio y se actualizan todos los links'],
        ['La lista mayorista circula entre clientes finales', 'Cada comprador ve solo su lista, o ninguna'],
        ['Pedidos sueltos en veinte chats', 'Una bandeja con estado: nuevo, contactado, cerrado'],
    ];
    return (
        <section className="mx-auto max-w-6xl px-6 pt-32">
            <Heading
                eyebrow="Del PDF al link"
                title="Tu lista de precios ya está vieja cuando la mandás."
                lead="Bulto reemplaza el PDF y la planilla sin cambiar cómo vendés: el comprador sigue pidiendo por WhatsApp, a su vendedor de siempre."
            />
            <div className="gloss mt-10 overflow-hidden rounded-xl bg-neutral-900">
                <div className="hidden grid-cols-2 border-b border-white/5 text-xs text-neutral-500 sm:grid">
                    <span className="px-6 py-3">Hoy</span>
                    <span className="border-l border-white/5 px-6 py-3">Con Bulto</span>
                </div>
                <ul className="divide-y divide-white/5">
                    {rows.map(([before, after]) => (
                        <li key={before} className="grid sm:grid-cols-2">
                            <span className="px-6 pt-4 text-sm text-neutral-500 line-through decoration-white/15 sm:py-4">
                                {before}
                            </span>
                            <span className="px-6 pt-1 pb-4 text-sm text-white sm:border-l sm:border-white/5 sm:py-4">
                                {after}
                            </span>
                        </li>
                    ))}
                </ul>
            </div>
        </section>
    );
}

function HowItWorks() {
    const steps: { title: string; body: string; visual: ReactNode }[] = [
        {
            title: 'Subí tu Excel',
            body: 'SKU, presentaciones, mínimos y precios. Si una fila tiene un error, te dice cuál y por qué.',
            visual: <ImportResult />,
        },
        {
            title: 'Mandá un link',
            body: 'Cada comprador recibe su link privado, con la vista previa lista para WhatsApp.',
            visual: <SharePreview />,
        },
        {
            title: 'Recibí el pedido armado',
            body: 'Llega a tu WhatsApp con cantidades por empaque y total, y queda guardado en la bandeja.',
            visual: <IncomingOrder />,
        },
    ];
    return (
        <section id="como-funciona" className="mx-auto max-w-6xl scroll-mt-8 px-6 pt-32">
            <Heading eyebrow="Cómo funciona" title="Tres pasos, sin cambiar de canal." />
            <ol className="mt-10 grid gap-4 md:grid-cols-3">
                {steps.map((step, i) => (
                    <li key={step.title} className="gloss flex flex-col rounded-xl bg-neutral-900 p-6">
                        <Well className="grid min-h-40 content-center">{step.visual}</Well>
                        <p className="mt-6 font-mono text-xs text-neutral-600">0{i + 1}</p>
                        <h3 className="mt-1 font-medium text-white">{step.title}</h3>
                        <p className="mt-1.5 text-sm text-neutral-400">{step.body}</p>
                    </li>
                ))}
            </ol>
        </section>
    );
}

function Buyer() {
    const points = [
        { icon: Smartphone, text: 'Abre dentro de WhatsApp, sin descargar nada ni crear cuenta.' },
        { icon: PackageCheck, text: 'Elige unidad, caja o bulto. Los mínimos se respetan solos.' },
        { icon: CircleDollarSign, text: 'Ve el precio unitario y el subtotal de cada empaque, en ARS o USD.' },
    ];
    return (
        <section className="mx-auto grid max-w-6xl items-center gap-14 px-6 pt-32 lg:grid-cols-2">
            <div>
                <Heading
                    eyebrow="Lo que ve tu comprador"
                    title="Un catálogo que se usa con el pulgar."
                    lead="Probalo: cambiá el empaque y las cantidades. Es la misma lógica que usa la app."
                />
                <ul className="mt-8 grid gap-4">
                    {points.map(({ icon: Icon, text }) => (
                        <li key={text} className="flex gap-3 text-sm text-neutral-300">
                            <span className="gloss-raised grid size-8 shrink-0 place-items-center rounded-lg">
                                <Icon className="size-4 text-neutral-300" strokeWidth={1.75} />
                            </span>
                            <span className="pt-1.5">{text}</span>
                        </li>
                    ))}
                </ul>
            </div>
            <BuyerPhone />
        </section>
    );
}

function Features() {
    const cards: { title: string; body: string; visual: ReactNode }[] = [
        {
            title: 'Una lista por link',
            body: 'Mayorista, Revendedores o Sin precios. El comprador nunca ve las otras.',
            visual: <LinkSettings />,
        },
        {
            title: 'Precios que se redondean solos',
            body: 'Si piden 20 unidades de algo que va por caja de 12, se ajusta a 2 cajas.',
            visual: <PackSnap />,
        },
        {
            title: 'Un precio, todos los links',
            body: 'Llegó el contenedor o subió el dólar: cambiás el precio una vez.',
            visual: <PriceUpdate />,
        },
    ];
    const extras = [
        { icon: Lock, text: 'Links privados con PIN opcional' },
        { icon: EyeOff, text: 'Fuera de Google: nada es público' },
        { icon: FileSpreadsheet, text: 'Importación desde Excel o CSV' },
    ];
    return (
        <section className="mx-auto max-w-6xl px-6 pt-32">
            <Heading eyebrow="Precios" title="Hecho para vender por caja y por bulto." />
            <div className="mt-10 grid gap-4 md:grid-cols-3">
                {cards.map((card) => (
                    <article key={card.title} className="gloss flex flex-col rounded-xl bg-neutral-900 p-6">
                        <Well className="grid min-h-32 content-center">{card.visual}</Well>
                        <h3 className="mt-6 font-medium text-white">{card.title}</h3>
                        <p className="mt-1.5 text-sm text-neutral-400">{card.body}</p>
                    </article>
                ))}
            </div>
            <ul className="mt-4 grid gap-4 sm:grid-cols-3">
                {extras.map(({ icon: Icon, text }) => (
                    <li key={text} className="flex items-center gap-3 px-2 py-3 text-sm text-neutral-400">
                        <Icon className="size-4 text-neutral-500" strokeWidth={1.75} />
                        {text}
                    </li>
                ))}
            </ul>
        </section>
    );
}

function Reps() {
    const points = [
        'Cada vendedor entra con su usuario y arma links para sus clientes.',
        'No ve costos, márgenes ni los clientes de otros vendedores.',
        'Los pedidos de su link llegan a su WhatsApp y quedan a su nombre.',
    ];
    return (
        <section
            id="vendedores"
            className="mx-auto grid max-w-6xl scroll-mt-8 gap-14 px-6 pt-32 lg:grid-cols-[1fr_1.3fr] lg:items-center"
        >
            <div>
                <Heading
                    eyebrow="Vendedores"
                    title="Cada vendedor con su link y sus pedidos."
                    lead="Tus vendedores independientes siguen cerrando por WhatsApp. Vos ves quién abre, quién pide y cuánto."
                />
                <ul className="mt-8 grid gap-3">
                    {points.map((point) => (
                        <li key={point} className="flex gap-3 border-b border-white/5 pb-3 text-sm text-neutral-300">
                            <span className="pt-1.5">
                                <span className="block size-1.5 rounded-full bg-neutral-500" />
                            </span>
                            {point}
                        </li>
                    ))}
                </ul>
            </div>
            <RepBoard />
        </section>
    );
}

function Intent() {
    return (
        <section className="mx-auto grid max-w-6xl gap-14 px-6 pt-32 lg:grid-cols-[1.3fr_1fr] lg:items-center">
            <div className="lg:order-2">
                <Heading
                    eyebrow="Analítica"
                    title="Lo que miran y no piden."
                    lead="Vistas y pedidos por producto, link y vendedor. Un producto muy visto que nadie pide suele ser un precio o un faltante."
                />
            </div>
            <div className="lg:order-1">
                <IntentBoard />
            </div>
        </section>
    );
}

const questions = [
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

function Faq() {
    return (
        <section id="preguntas" className="mx-auto max-w-3xl scroll-mt-8 px-6 pt-32">
            <Heading eyebrow="Preguntas" title="Lo que suelen preguntar." centered />
            <div className="gloss mt-10 divide-y divide-white/5 rounded-xl bg-neutral-900">
                {questions.map(({ q, a }) => (
                    <details key={q} className="group">
                        <summary
                            className={`flex cursor-pointer list-none items-center justify-between gap-4 rounded-xl px-6 py-4 text-sm font-medium text-white [&::-webkit-details-marker]:hidden ${focus}`}
                        >
                            {q}
                            <ChevronDown className="size-4 shrink-0 text-neutral-500 transition-transform duration-200 ease-out group-open:rotate-180" />
                        </summary>
                        <p className="px-6 pb-5 text-sm leading-relaxed text-neutral-400">{a}</p>
                    </details>
                ))}
            </div>
        </section>
    );
}

function Close() {
    return (
        <section className="mx-auto max-w-6xl px-6 py-32">
            <div className="gloss relative overflow-hidden rounded-2xl bg-neutral-900 px-6 py-20 text-center">
                <div
                    aria-hidden
                    className="pointer-events-none absolute inset-0 bg-[radial-gradient(ellipse_50%_60%_at_50%_100%,rgb(52_211_153/0.08),transparent_70%)]"
                />
                <h2 className="relative mx-auto max-w-2xl text-4xl font-semibold tracking-[-0.03em] text-balance text-white sm:text-5xl">
                    Mandá el link en vez del PDF.
                </h2>
                <p className="relative mx-auto mt-4 max-w-md text-[15px] text-neutral-400">
                    Cargá tu catálogo, creá la primera lista y compartila hoy.
                </p>
                <div className="relative mt-8 flex justify-center gap-2">
                    <CTA href="/register" size="lg">
                        Crear cuenta
                    </CTA>
                    <CTA href="/login" look="secondary" size="lg">
                        Ingresar
                    </CTA>
                </div>
            </div>
        </section>
    );
}
