import { Head } from '@inertiajs/react';
import { Suspense, lazy, useEffect, useRef, useState } from 'react';
import { Footer, Nav } from '../landing/chrome';
import { Hero } from '../landing/Hero';

const BelowFold = lazy(() => import('../landing/BelowFold'));

export default function Welcome() {
    return (
        <div className="relative min-h-screen overflow-x-clip bg-neutral-950 text-neutral-100">
            <Head title="Bulto · Catálogos privados para mayoristas">
                <meta
                    name="description"
                    content="Un link por comprador, precios por unidad, caja y bulto, y todos los pedidos de WhatsApp en una bandeja."
                />
            </Head>
            <Nav />
            <main>
                <Hero />
                <DeferredBelowFold />
            </main>
            <Footer />
        </div>
    );
}

// Below-fold sections mount when scrolled near, or once the hero's packing intro
// is over, keeping their render cost out of the initial load (mobile TBT).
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
            { rootMargin: '200px' },
        );
        observer.observe(sentinel);
        const timer = setTimeout(() => setShow(true), 4000);
        return () => {
            clearTimeout(timer);
            observer.disconnect();
        };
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
