import { Head, Link } from '@inertiajs/react';
import { useCallback, useState } from 'react';
import { CloseButton, Sheet, focus } from '../components/Catalog';
import { demoCatalog } from '../demo/catalog';
import { type DemoOrder, orderMessage } from '../demo/message';
import Show from './Catalog/Show';

/** The real buyer catalog over sample products: nothing is saved or sent. */
export default function Demo() {
    const [message, setMessage] = useState('');
    const [open, setOpen] = useState(false);
    const close = useCallback(() => setOpen(false), []);
    const showMessage = useCallback((order: DemoOrder) => {
        setMessage(orderMessage(order));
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
                    <p className="rounded-xl rounded-tr-sm bg-[#005c4b] px-4 py-3 text-sm leading-relaxed whitespace-pre-wrap text-white">
                        {message
                            .split(/\*([^*\n]+)\*/)
                            .map((part, i) => (i % 2 === 1 ? <strong key={i}>{part}</strong> : part))}
                    </p>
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
