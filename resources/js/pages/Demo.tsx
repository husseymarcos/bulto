import { Head, Link } from '@inertiajs/react';
import { useCallback, useState } from 'react';
import { CloseButton, Sheet, focus } from '../components/Catalog';
import { demoCatalog } from '../demo/catalog';
import { type DemoOrder, orderMessage } from '../demo/message';
import Show from './Catalog/Show';

type Received = { from: string; text: string; time: string };

/** The real buyer catalog over sample products: nothing is saved or sent. */
export default function Demo() {
    const [received, setReceived] = useState<Received | null>(null);
    const [open, setOpen] = useState(false);
    const close = useCallback(() => setOpen(false), []);
    const showMessage = useCallback((order: DemoOrder) => {
        setReceived({
            from: order.buyerName.trim() || 'Tu comprador',
            text: orderMessage(order),
            time: new Date().toLocaleTimeString('es-AR', { hour: '2-digit', minute: '2-digit', hour12: false }),
        });
        setOpen(true);
    }, []);

    return (
        <>
            <Head title="Catálogo de ejemplo · Bulto">
                <meta
                    name="description"
                    content="Probá el catálogo que recibe tu comprador: precios por unidad, caja y bulto, y el pedido por WhatsApp."
                />
            </Head>
            <aside className="flex items-center justify-between gap-4 bg-emerald-400 px-4 py-2 text-sm text-neutral-950">
                <p>
                    <strong className="font-semibold">Esto ve tu comprador.</strong>{' '}
                    <span className="hidden sm:inline">Armá un pedido: es un ejemplo y no se envía nada.</span>
                </p>
                <Link
                    href="/register"
                    className="shrink-0 rounded-md font-semibold underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-950"
                >
                    Crear el mío
                </Link>
            </aside>
            <Show {...demoCatalog} onDemoOrder={showMessage} />
            <Sheet open={open} onClose={close} label="El mensaje que recibe tu vendedor">
                <div className="grid gap-4 p-5 pt-4" lang="es-AR">
                    <div className="flex items-start justify-between gap-4">
                        <h2 className="text-base font-semibold text-white">Esto le llega a tu vendedor por WhatsApp</h2>
                        <div className="-mt-1 -mr-2">
                            <CloseButton onClick={close} />
                        </div>
                    </div>
                    {received && <ReceivedMessage {...received} />}
                    <p className="text-sm text-neutral-400">
                        En tu catálogo, además, el pedido queda guardado a nombre del vendedor.
                    </p>
                    <Link
                        href="/register"
                        className={`flex h-12 items-center justify-center rounded-xl bg-emerald-400 text-[15px] font-semibold text-neutral-950 transition hover:brightness-105 active:scale-[0.98] ${focus}`}
                    >
                        Crear mi catálogo gratis
                    </Link>
                </div>
            </Sheet>
        </>
    );
}

/**
 * The order as the rep sees it: an incoming WhatsApp bubble. The colors are
 * WhatsApp's own, so they are spelled out per theme instead of using ours.
 */
function ReceivedMessage({ from, text, time }: Received) {
    return (
        <div className="overflow-hidden rounded-2xl border border-[light-dark(#d9d2c7,#26343c)] bg-[light-dark(#efeae2,#0b141a)] text-[light-dark(#111b21,#e9edef)]">
            <div className="flex items-center gap-3 bg-[light-dark(#fff,#202c33)] px-3 py-2.5">
                <span
                    aria-hidden="true"
                    className="grid size-9 shrink-0 place-items-center rounded-full bg-[#00705a] text-sm font-semibold text-[#fff]"
                >
                    {Array.from(from)[0].toUpperCase()}
                </span>
                <p className="min-w-0 truncate text-[15px] font-semibold">{from}</p>
            </div>
            <div className="p-3 sm:pr-6">
                <div className="w-fit max-w-full rounded-xl rounded-tl-none bg-[light-dark(#fff,#202c33)] px-3 pt-2 pb-1.5 shadow-sm">
                    <p className="text-[15px] leading-snug [overflow-wrap:anywhere] whitespace-pre-wrap">
                        {text
                            .replaceAll('$ ', '$\u00a0') // Keep the sign with its amount on narrow phones.
                            .split(/\*([^*\n]+)\*/)
                            .map((part, i) => (i % 2 === 1 ? <strong key={i}>{part}</strong> : part))}
                    </p>
                    <p className="mt-0.5 text-right text-xs text-[light-dark(#5b6870,#9aa6ad)] tabular-nums">{time}</p>
                </div>
            </div>
        </div>
    );
}
