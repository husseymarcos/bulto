import { useForm, usePage } from '@inertiajs/react';
import { Bug, Check, CircleHelp, Sparkles, X } from 'lucide-react';
import { useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent, type RefObject } from 'react';
import { Button, Textarea } from './ui';
import type { Shared, Workspace } from './Admin';

type Category = 'improvement' | 'question' | 'bug';

const MIN_LENGTH = 3;
const focusRing = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-400';

const categories: {
    id: Category;
    label: string;
    question: string;
    placeholder: string;
    icon: typeof Sparkles;
}[] = [
    {
        id: 'improvement',
        label: 'Mejora',
        question: '¿Qué te gustaría mejorar?',
        placeholder: 'Ej: poder duplicar una lista de precios',
        icon: Sparkles,
    },
    {
        id: 'question',
        label: 'Duda',
        question: '¿Qué querés saber?',
        placeholder: 'Ej: cómo configuro el mínimo por bulto',
        icon: CircleHelp,
    },
    {
        id: 'bug',
        label: 'Problema',
        question: '¿Qué pasó?',
        placeholder: 'Ej: al importar el CSV me dio error',
        icon: Bug,
    },
];

/**
 * Phones draw the keyboard over fixed elements, which would hide the send
 * button of a bottom sheet. Lift the sheet by whatever the keyboard covers.
 */
function useKeyboardInset(ref: RefObject<HTMLElement | null>, open: boolean) {
    useEffect(() => {
        const viewport = window.visualViewport;
        const element = ref.current;
        if (!open || !viewport || !element) return;
        const update = () => {
            // While pinch-zoomed the visual viewport shrinks without a keyboard.
            const covered = viewport.scale > 1.01 ? 0 : window.innerHeight - viewport.height - viewport.offsetTop;
            element.style.setProperty('--keyboard', `${Math.max(0, Math.round(covered))}px`);
        };
        update();
        viewport.addEventListener('resize', update);
        viewport.addEventListener('scroll', update);
        return () => {
            viewport.removeEventListener('resize', update);
            viewport.removeEventListener('scroll', update);
            element.style.removeProperty('--keyboard');
        };
    }, [ref, open]);
}

export function FeedbackDialog({
    open,
    onClose,
    workspace,
    returnFocusRef,
}: {
    open: boolean;
    onClose: () => void;
    workspace?: Workspace;
    returnFocusRef?: RefObject<HTMLElement | null>;
}) {
    const page = usePage<Shared>();
    const userEmail = page.props.auth?.user?.email;
    const pagePath = page.url.split(/[?#]/)[0] || '/';
    const titleId = useId();
    const messageId = useId();
    const errorId = useId();
    const dialogRef = useRef<HTMLDialogElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const textareaRef = useRef<HTMLTextAreaElement>(null);
    const wasOpen = useRef(false);
    const [sent, setSent] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);
    useKeyboardInset(dialogRef, open);

    const form = useForm<{
        category: Category;
        message: string;
        workspace_id: number | null;
        page_path: string;
    }>({
        category: 'improvement',
        message: '',
        workspace_id: workspace?.id ?? null,
        page_path: pagePath,
    });

    useEffect(() => {
        const dialog = dialogRef.current;
        if (!dialog) return;

        if (open) {
            setSent(false);
            setProblem(null);
            form.clearErrors();
            form.setData((prev) => ({
                ...prev,
                workspace_id: workspace?.id ?? null,
                page_path: pagePath,
            }));
            if (!dialog.open) {
                dialog.showModal();
            }
            wasOpen.current = true;
            // On touch screens focusing the field would open the keyboard over the choices.
            const target = window.matchMedia('(pointer: fine)').matches ? textareaRef.current : panelRef.current;
            target?.focus();
            const overflow = document.body.style.overflow;
            document.body.style.overflow = 'hidden';
            return () => {
                document.body.style.overflow = overflow;
            };
        }

        if (dialog.open) {
            dialog.close();
        }
        if (wasOpen.current) {
            wasOpen.current = false;
            returnFocusRef?.current?.focus();
        }
    }, [open, workspace?.id, pagePath]);

    const active = categories.find((c) => c.id === form.data.category) ?? categories[0];
    const error = problem ?? form.errors.message ?? form.errors.category;

    const submit = (event?: FormEvent) => {
        event?.preventDefault();
        if (form.processing) return;
        if (form.data.message.trim().length < MIN_LENGTH) {
            setProblem('Escribí tu mensaje antes de enviarlo.');
            textareaRef.current?.focus();
            return;
        }
        setProblem(null);
        const failed = () => {
            setProblem('No se pudo enviar. Tu mensaje sigue acá: revisá la conexión y probá de nuevo.');
            return false;
        };
        form.post('/admin/feedback', {
            preserveScroll: true,
            preserveState: true,
            onSuccess: () => {
                form.setData('message', '');
                setSent(true);
                panelRef.current?.focus();
            },
            onNetworkError: failed,
            onHttpException: failed,
        });
    };

    const onTextareaKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
        if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
            event.preventDefault();
            submit();
        }
    };

    const sendAnother = () => {
        setSent(false);
        form.clearErrors();
        window.setTimeout(() => textareaRef.current?.focus(), 20);
    };

    return (
        <dialog
            ref={dialogRef}
            aria-labelledby={titleId}
            onCancel={(event) => {
                event.preventDefault();
                onClose();
            }}
            onClick={(event) => {
                if (event.target === event.currentTarget) onClose();
            }}
            className="sheet-in bottom-[var(--keyboard,0px)] mx-0 mt-auto mb-0 max-h-[calc(100dvh-var(--keyboard,0px)-0.75rem)] w-full max-w-none overflow-y-auto overscroll-contain rounded-t-2xl border-0 bg-neutral-900 p-0 text-inherit backdrop:bg-black/60 sm:m-auto sm:max-w-md sm:rounded-2xl"
        >
            <div
                ref={panelRef}
                tabIndex={-1}
                className="relative p-5 pb-[calc(1.25rem+env(safe-area-inset-bottom))] outline-none sm:p-6"
            >
                <button
                    type="button"
                    onClick={onClose}
                    aria-label="Cerrar"
                    className={`absolute top-3 right-3 grid size-11 cursor-pointer place-items-center rounded-full text-neutral-400 transition hover:bg-white/5 hover:text-white ${focusRing}`}
                >
                    <X className="size-5" aria-hidden />
                </button>

                {sent ? (
                    <div className="grid grid-cols-1 justify-items-center pt-6 text-center">
                        <span className="grid size-12 place-items-center rounded-full bg-emerald-400/10 text-emerald-400">
                            <Check className="size-6" aria-hidden />
                        </span>
                        <div role="status" className="mt-4 max-w-full">
                            <h2 id={titleId} className="text-lg font-semibold tracking-tight text-white">
                                ¡Gracias! Ya nos llegó
                            </h2>
                            <p className="mt-1 text-sm/relaxed wrap-anywhere text-neutral-400">
                                {userEmail ? (
                                    <>
                                        Te respondemos a <span className="text-neutral-200">{userEmail}</span>
                                    </>
                                ) : (
                                    'Lo lee el equipo de Bulto.'
                                )}
                            </p>
                        </div>
                        <div className="mt-6 grid w-full gap-1">
                            <Button variant="primary" onClick={onClose} className="h-12 w-full">
                                Listo
                            </Button>
                            <Button variant="ghost" onClick={sendAnother} className="h-11 w-full">
                                Enviar otro mensaje
                            </Button>
                        </div>
                    </div>
                ) : (
                    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
                        <div className="pr-10">
                            <h2 id={titleId} className="text-lg font-semibold tracking-tight text-white">
                                ¿En qué te ayudamos?
                            </h2>
                            <p className="mt-1 text-sm/relaxed wrap-anywhere text-neutral-400">
                                {userEmail ? (
                                    <>
                                        Te respondemos a <span className="text-neutral-200">{userEmail}</span>
                                    </>
                                ) : (
                                    'Lo lee el equipo de Bulto.'
                                )}
                            </p>
                        </div>

                        <div
                            className="gloss-inset grid grid-cols-3 gap-1 rounded-xl p-1"
                            role="group"
                            aria-label="Tipo de mensaje"
                        >
                            {categories.map(({ id, label, icon: Icon }) => {
                                const selected = form.data.category === id;
                                return (
                                    <button
                                        key={id}
                                        type="button"
                                        aria-pressed={selected}
                                        onClick={() => form.setData('category', id)}
                                        className={`flex h-11 cursor-pointer items-center justify-center gap-1.5 rounded-lg text-sm font-medium transition ${focusRing} ${
                                            selected
                                                ? 'gloss-raised text-white'
                                                : 'text-neutral-400 hover:text-neutral-100'
                                        }`}
                                    >
                                        <Icon
                                            className={`size-4 shrink-0 max-[359px]:hidden ${selected ? 'text-emerald-400' : ''}`}
                                            aria-hidden
                                        />
                                        {label}
                                    </button>
                                );
                            })}
                        </div>

                        <div className="grid grid-cols-1 gap-2">
                            <label htmlFor={messageId} className="text-sm font-medium text-neutral-200">
                                {active.question}
                            </label>
                            {error && (
                                <p id={errorId} role="alert" className="text-sm text-red-400">
                                    {error}
                                </p>
                            )}
                            {/* 16px on phones: iOS zooms the page into smaller fields. */}
                            <Textarea
                                id={messageId}
                                ref={textareaRef}
                                rows={4}
                                readOnly={form.processing}
                                value={form.data.message}
                                onChange={(event) => {
                                    form.setData('message', event.target.value);
                                    setProblem(null);
                                }}
                                onKeyDown={onTextareaKeyDown}
                                placeholder={active.placeholder}
                                aria-invalid={error ? true : undefined}
                                aria-describedby={error ? errorId : undefined}
                                maxLength={4000}
                                className="block resize-none max-sm:text-base pointer-coarse:text-base"
                            />
                        </div>

                        {/* Sticky: stays reachable when the keyboard leaves little room. */}
                        <div className="sticky bottom-0 -my-3 bg-neutral-900 py-3">
                            <Button type="submit" variant="primary" loading={form.processing} className="h-12 w-full">
                                {form.processing ? 'Enviando…' : 'Enviar'}
                            </Button>
                        </div>
                        <p className="-mt-2 text-center text-xs text-balance text-neutral-500">
                            {workspace
                                ? 'También nos llega tu negocio y la pantalla donde estás.'
                                : 'También nos llega la pantalla donde estás.'}
                        </p>
                    </form>
                )}
            </div>
        </dialog>
    );
}
