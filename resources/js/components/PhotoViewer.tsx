import { Maximize2, X } from 'lucide-react';
import { useRef } from 'react';
import { ProductImage, focus } from './Catalog';

/** A product photo that fills the screen when tapped; tap again or Escape to go back. */
export function ZoomablePhoto({ src, name, className }: { src: string | null; name: string; className: string }) {
    const viewer = useRef<HTMLDialogElement>(null);
    if (!src) return <ProductImage src={null} className={className} />;
    return (
        <>
            <button
                type="button"
                aria-label={`Ver la foto de ${name} en grande`}
                onClick={() => viewer.current?.showModal()}
                className={`relative shrink-0 cursor-zoom-in rounded-xl ${focus}`}
            >
                <ProductImage src={src} className={className} sizes="7rem" />
                <span className="absolute right-1.5 bottom-1.5 grid size-6 place-items-center rounded-md bg-neutral-950/80 text-white">
                    <Maximize2 className="size-3.5" aria-hidden />
                </span>
            </button>
            <dialog
                ref={viewer}
                aria-label={name}
                // The sheet behind also listens for Escape and Tab.
                onKeyDown={(event) => event.stopPropagation()}
                className="m-0 h-dvh max-h-none w-screen max-w-none bg-neutral-950"
            >
                <button
                    type="button"
                    aria-label="Cerrar la foto"
                    onClick={() => viewer.current?.close()}
                    className="grid size-full cursor-zoom-out place-items-center p-3 focus:outline-none"
                >
                    <img
                        src={src}
                        alt={name}
                        loading="lazy"
                        className="max-h-[calc(100dvh-1.5rem)] w-full max-w-[min(100%,50rem)] rounded-xl object-contain"
                    />
                    <span className="absolute top-[max(1rem,env(safe-area-inset-top))] right-4 grid size-11 place-items-center rounded-full bg-neutral-950/80 text-white">
                        <X className="size-5" aria-hidden />
                    </span>
                </button>
            </dialog>
        </>
    );
}
