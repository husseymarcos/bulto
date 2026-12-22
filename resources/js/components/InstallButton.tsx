import { Download, Ellipsis, Share, SquarePlus, X } from 'lucide-react';
import { useId, useRef, type RefObject } from 'react';
import { promptInstall, useInstallMode } from '../lib/install';
import { Tooltip } from './Tooltip';

/** Installs Bulto on the device. Renders nothing when it is installed or the browser cannot install it. */
export function InstallButton({
    placement,
    narrow = false,
    className,
}: {
    placement: 'sheet' | 'sidebar';
    narrow?: boolean;
    className?: string;
}) {
    const mode = useInstallMode();
    const dialog = useRef<HTMLDialogElement>(null);
    if (!mode) return null;

    const install = () => (mode === 'ios' ? dialog.current?.showModal() : promptInstall());

    return (
        <>
            {placement === 'sheet' ? (
                <button type="button" onClick={install} aria-label="Instalar Bulto" className={className}>
                    <Download className="size-5" strokeWidth={1.75} />
                </button>
            ) : (
                <Tooltip content={narrow ? 'Instalar Bulto' : undefined} side="right">
                    <button
                        type="button"
                        onClick={install}
                        aria-label="Instalar Bulto"
                        className={`flex cursor-pointer items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-neutral-300 transition-colors hover:bg-white/5 hover:text-white ${
                            narrow ? 'justify-center px-2.5' : 'w-full text-left'
                        }`}
                    >
                        <Download className="size-4 shrink-0 text-emerald-400" strokeWidth={1.75} />
                        {!narrow && <span>Instalar Bulto</span>}
                    </button>
                </Tooltip>
            )}
            {mode === 'ios' && <IOSSteps ref={dialog} />}
        </>
    );
}

function IOSSteps({ ref }: { ref: RefObject<HTMLDialogElement | null> }) {
    const titleId = useId();
    const close = () => ref.current?.close();

    return (
        <dialog
            ref={ref}
            aria-labelledby={titleId}
            onClick={(event) => {
                if (event.target === event.currentTarget) close();
            }}
            className="sheet-in m-auto w-[calc(100%-2rem)] max-w-sm border-0 bg-transparent p-0 text-inherit backdrop:bg-black/60"
        >
            <div className="gloss grid gap-4 rounded-2xl bg-neutral-900 p-5">
                <div className="flex items-center justify-between gap-3">
                    <h2 id={titleId} className="text-base font-semibold tracking-tight text-white">
                        Instalá Bulto
                    </h2>
                    <button
                        type="button"
                        onClick={close}
                        aria-label="Cerrar"
                        className="-m-2 grid size-10 place-items-center rounded-lg text-neutral-400 hover:bg-white/5 hover:text-white"
                    >
                        <X className="size-4" />
                    </button>
                </div>
                <ol className="grid gap-4 text-sm text-neutral-200">
                    <li className="flex items-center gap-3">
                        <StepIcon icon={Share} />
                        <span>
                            Tocá <strong className="font-semibold text-white">Compartir</strong>. Si no lo ves, abrí
                            antes el menú <Ellipsis className="inline size-4" aria-label="de tres puntos" />
                        </span>
                    </li>
                    <li className="flex items-center gap-3">
                        <StepIcon icon={SquarePlus} />
                        <span>
                            Elegí <strong className="font-semibold text-white">Agregar a inicio</strong>
                        </span>
                    </li>
                </ol>
                <p className="text-xs/relaxed text-neutral-400">
                    Al abrir Bulto desde el ícono, puede que tengas que ingresar de nuevo.
                </p>
            </div>
        </dialog>
    );
}

function StepIcon({ icon: Icon }: { icon: typeof Share }) {
    return (
        <span className="gloss-raised grid size-9 shrink-0 place-items-center rounded-lg text-neutral-100" aria-hidden>
            <Icon className="size-4" />
        </span>
    );
}
