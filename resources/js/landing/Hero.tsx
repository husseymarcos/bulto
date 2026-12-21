import { useEffect, useState } from 'react';
import { PalletStack } from './PalletStack';
import { Roll } from './Roll';
import { CTA, focus, rise } from './chrome';
import { money, tiers, unitPrice } from './pricing';

// Vaso térmico 350 ml, per unit.
const CUP_CENTS = 450000;

export function Hero() {
    const [tier, setTier] = useState(0);
    const [touched, setTouched] = useState(false);

    // Packs itself once on load, then the headline is the control.
    useEffect(() => {
        if (touched) return;
        if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
            const now = setTimeout(() => setTier(2), 0);
            return () => clearTimeout(now);
        }
        const timers = [setTimeout(() => setTier(1), 1100), setTimeout(() => setTier(2), 2500)];
        return () => timers.forEach(clearTimeout);
    }, [touched]);

    const words = ['unidad,', 'caja', 'y bulto.'];
    const unit = unitPrice(CUP_CENTS, tier);
    return (
        <section className="mx-auto grid max-w-6xl items-center gap-10 px-6 pt-10 lg:min-h-[calc(100svh-4rem)] lg:grid-cols-[1.1fr_1fr] lg:pt-0 lg:pb-12">
            <div>
                <h1 className="text-[clamp(3.6rem,8.6vw,8rem)] leading-[0.98] font-semibold tracking-[-0.06em] text-white">
                    <span {...rise(0)} className="landing-rise block">
                        Vendé por
                    </span>
                    {words.map((word, i) => (
                        <span key={word} {...rise(i + 1)} className="landing-rise block">
                            <button
                                type="button"
                                aria-pressed={tier === i}
                                onClick={() => {
                                    setTouched(true);
                                    setTier(i);
                                }}
                                className={`-mx-2 cursor-pointer rounded-xl px-2 pb-[0.08em] text-left tracking-[-0.06em] transition-colors duration-200 ease-out ${focus} ${tier === i ? 'text-emerald-400' : 'landing-word text-neutral-600'}`}
                            >
                                {word}
                            </button>
                        </span>
                    ))}
                </h1>
                <p {...rise(4)} className="landing-rise mt-8 max-w-md text-lg text-pretty text-neutral-400">
                    Un catálogo privado por comprador, con el precio de cada empaque, y los pedidos por WhatsApp.
                </p>
                <div {...rise(5)} className="landing-rise mt-8 flex flex-wrap gap-2">
                    <CTA href="/register" size="lg">
                        Crear cuenta
                    </CTA>
                    <CTA href="/demo" look="secondary" size="lg">
                        Ver catálogo de ejemplo
                    </CTA>
                </div>
                <p {...rise(6)} className="landing-rise mt-4 text-sm text-neutral-500">
                    Gratis durante la beta, sin tarjeta.
                </p>
            </div>
            <div>
                <PalletStack tier={tier} />
                <dl className="relative mt-4 grid grid-cols-[1.4fr_1fr_1fr] border-t border-white/10 pt-4 font-mono tabular-nums">
                    <div>
                        <dt className="text-xs text-neutral-500">Precio por unidad</dt>
                        <dd className="mt-1 text-lg text-white sm:text-2xl">
                            <Roll value={money(unit)} />
                        </dd>
                    </div>
                    <div>
                        <dt className="text-xs text-neutral-500">Unidades</dt>
                        <dd className="mt-1 text-lg text-white sm:text-2xl">
                            <Roll value={String(tiers[tier].units)} />
                        </dd>
                    </div>
                    <div>
                        <dt className="text-xs text-neutral-500">Descuento</dt>
                        <dd className="mt-1 text-lg text-emerald-400 sm:text-2xl">
                            <Roll value={`${100 - tiers[tier].percent}%`} />
                        </dd>
                    </div>
                </dl>
            </div>
        </section>
    );
}
