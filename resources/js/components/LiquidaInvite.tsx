import { router } from '@inertiajs/react';
import { X } from 'lucide-react';
import { useState } from 'react';
import { IconButton, buttonClass } from './ui';

const url = '/invitaciones/liquida';

/** Invites an admin with a sales team to Liquida. It hides at once, without waiting for a slow connection. */
export function LiquidaInvite() {
    const [dismissed, setDismissed] = useState(false);
    if (dismissed) return null;

    const dismiss = () => {
        setDismissed(true);
        router.delete(url, { preserveScroll: true });
    };

    return (
        <section
            aria-labelledby="liquida-invite"
            className="gloss relative min-w-0 rounded-xl bg-neutral-900 p-5 sm:p-6"
        >
            <div className="grid gap-4 sm:flex sm:items-center sm:justify-between sm:gap-6 sm:pr-10">
                <div className="grid gap-1">
                    <h2 id="liquida-invite" className="pr-10 text-sm font-medium text-white sm:pr-0">
                        ¿Les pagás comisión a tus vendedores?
                    </h2>
                    <p className="text-sm text-neutral-400">
                        Con Liquida, nuestra otra app, calculás cuánto le toca a cada uno y le pasás el detalle en PDF.
                        Es gratis.
                    </p>
                </div>
                <a className={`${buttonClass('secondary')} shrink-0`} href={url} target="_blank" rel="noopener">
                    Conocer Liquida
                </a>
            </div>
            <div className="absolute top-3 right-3">
                <IconButton label="No mostrar más" className="size-10!" onClick={dismiss}>
                    <X />
                </IconButton>
            </div>
        </section>
    );
}
