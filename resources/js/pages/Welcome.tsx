import { Head } from '@inertiajs/react';
import { Suspense, lazy, useEffect, useRef, useState } from 'react';
import { CTA, Footer, Nav, focus, rise } from '../landing/chrome';
import { AppWindow } from '../landing/AppWindow';

const BelowFold = lazy(() => import('../landing/BelowFold'));

export default function Welcome() {
    return (
        <div className="relative isolate min-h-screen overflow-x-clip bg-neutral-950 text-neutral-100">
            <Head title="Bulto · Catálogos privados para mayoristas">
                <meta
                    name="description"
                    content="Un link por comprador, precios por unidad, caja y bulto, y todos los pedidos de WhatsApp en una bandeja."
                />
            </Head>
            <div aria-hidden className="landing-rays" />
            <Nav />
            <main>
                <Hero />
                <DeferredBelowFold />
            </main>
            <Footer />
        </div>
    );
}

// Below-fold sections mount only when scrolled near, keeping their render and
// style/layout cost out of the initial load (mobile TBT). The 1600px margin
// mounts them while still off-screen, so the footer never visibly shifts.
function DeferredBelowFold() {
    const sentinelRef = useRef<HTMLDivElement>(null);
    const [show, setShow] = useState(false);

    useEffect(() => {
        const sentinel = sentinelRef.current;
        if (!sentinel) {
            return;
        }
        const observer = new IntersectionObserver(
            ([entry]) => {
                if (entry.isIntersecting) {
                    setShow(true);
                    observer.disconnect();
                }
            },
            { rootMargin: '1600px' },
        );
        observer.observe(sentinel);
        return () => observer.disconnect();
    }, []);

    if (show) {
        return (
            <Suspense fallback={null}>
                <BelowFold />
            </Suspense>
        );
    }
    return <div ref={sentinelRef} aria-hidden className="min-h-[60vh]" />;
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
            <section aria-label="Bandeja de pedidos" className="relative mx-auto mt-20 max-w-6xl px-6">
                <div aria-hidden className="landing-horizon" />
                <div className="[perspective:1600px]">
                    <div className="landing-tilt">
                        <AppWindow />
                    </div>
                </div>
            </section>
        </>
    );
}
