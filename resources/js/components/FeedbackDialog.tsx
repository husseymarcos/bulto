import { useForm, usePage } from '@inertiajs/react';
import { Bug, CircleHelp, Sparkles, X } from 'lucide-react';
import { useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent, type RefObject } from 'react';
import { Button, StatusDot, Textarea } from './ui';
import type { Shared, Workspace } from './Admin';

type Category = 'improvement' | 'question' | 'bug';

const categories: {
    id: Category;
    label: string;
    description: string;
    placeholder: string;
    icon: typeof Sparkles;
    color: string;
}[] = [
    {
        id: 'improvement',
        label: 'Mejora',
        description: 'Idea o ajuste',
        placeholder: 'Ej: estaría bueno poder duplicar una lista de precios…',
        icon: Sparkles,
        color: 'text-emerald-400',
    },
    {
        id: 'question',
        label: 'Duda',
        description: 'Cómo funciona',
        placeholder: 'Ej: ¿cómo configuro el mínimo por bulto cerrado?',
        icon: CircleHelp,
        color: 'text-sky-400',
    },
    {
        id: 'bug',
        label: 'Problema',
        description: 'Algo falló',
        placeholder: 'Ej: al importar el CSV me tiró error en la fila 14…',
        icon: Bug,
        color: 'text-red-400',
    },
];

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
    const dialogRef = useRef<HTMLDialogElement>(null);
    const textareaRef = useRef<HTMLTextAreaElement>(null);
    const wasOpen = useRef(false);
    const [sent, setSent] = useState(false);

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
            const timer = window.setTimeout(() => textareaRef.current?.focus(), 20);
            return () => window.clearTimeout(timer);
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
    const canSubmit = form.data.message.trim().length >= 3 && !form.processing;
    const contextLabel = workspace ? `${workspace.name} · ${pagePath}` : pagePath;

    const submit = (event?: FormEvent) => {
        event?.preventDefault();
        if (!canSubmit) return;
        form.post('/admin/feedback', {
            preserveScroll: true,
            preserveState: true,
            onSuccess: () => {
                form.setData('message', '');
                setSent(true);
            },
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
            className="sheet-in m-auto w-[calc(100%-2rem)] max-w-md overflow-visible border-0 bg-transparent p-0 text-inherit backdrop:bg-black/60 backdrop:backdrop-blur-xs"
        >
            <div className="gloss rounded-2xl bg-neutral-900 p-5">
                {sent ? (
                    <div className="grid gap-3">
                        <div className="flex items-center gap-2.5">
                            <StatusDot tone="accent" />
                            <h2 id={titleId} className="text-base font-semibold text-white">
                                Mensaje enviado al equipo
                            </h2>
                        </div>
                        <p className="text-sm/relaxed text-neutral-400">
                            Guardamos tu{' '}
                            <strong className="font-medium text-neutral-200">{active.label.toLowerCase()}</strong>
                            {workspace ? (
                                <>
                                    {' '}
                                    con el contexto de <span className="text-neutral-200">{workspace.name}</span>
                                </>
                            ) : null}
                            .
                            {userEmail ? (
                                <>
                                    {' '}
                                    Te respondemos a{' '}
                                    <strong className="font-medium text-neutral-200">{userEmail}</strong>.
                                </>
                            ) : null}
                        </p>
                        <div className="mt-2 flex items-center gap-2">
                            <Button variant="primary" onClick={onClose}>
                                Volver
                            </Button>
                            <Button variant="ghost" onClick={sendAnother}>
                                Enviar otro
                            </Button>
                        </div>
                    </div>
                ) : (
                    <form onSubmit={submit} className="grid gap-4">
                        <div className="flex items-start justify-between gap-3">
                            <div>
                                <h2 id={titleId} className="text-base font-semibold tracking-tight text-white">
                                    ¿En qué te podemos ayudar?
                                </h2>
                                <p className="mt-0.5 text-xs text-neutral-400">
                                    Le llega directo al equipo de Bulto, sin intermediarios.
                                </p>
                            </div>
                            <button
                                type="button"
                                onClick={onClose}
                                aria-label="Cerrar"
                                className="rounded-lg p-1.5 text-neutral-400 transition hover:bg-white/5 hover:text-white"
                            >
                                <X className="size-4" />
                            </button>
                        </div>

                        <div className="grid grid-cols-3 gap-2" role="group" aria-label="Tipo de mensaje">
                            {categories.map(({ id, label, description, icon: Icon, color }) => {
                                const selected = form.data.category === id;
                                return (
                                    <button
                                        key={id}
                                        type="button"
                                        aria-pressed={selected}
                                        onClick={() => {
                                            form.setData('category', id);
                                            textareaRef.current?.focus();
                                        }}
                                        className={`flex cursor-pointer flex-col items-start gap-1.5 rounded-xl p-2.5 text-left transition focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-400 active:translate-y-px ${
                                            selected
                                                ? 'gloss-raised text-white ring-1 ring-emerald-400/50'
                                                : 'bg-white/[0.025] text-neutral-300 ring-1 ring-white/[0.07] hover:bg-white/[0.05] hover:text-white'
                                        }`}
                                    >
                                        <Icon className={`size-4 ${color}`} aria-hidden />
                                        <div>
                                            <span className="block text-xs font-medium">{label}</span>
                                            <span className="block text-[11px] text-neutral-500">{description}</span>
                                        </div>
                                    </button>
                                );
                            })}
                        </div>

                        <div className="grid gap-1.5">
                            <Textarea
                                ref={textareaRef}
                                rows={4}
                                value={form.data.message}
                                onChange={(event) => form.setData('message', event.target.value)}
                                onKeyDown={onTextareaKeyDown}
                                placeholder={active.placeholder}
                                aria-label="Mensaje"
                                aria-invalid={form.errors.message ? true : undefined}
                                maxLength={4000}
                            />
                            {form.errors.message && <p className="text-xs text-red-400">{form.errors.message}</p>}
                            {form.errors.category && <p className="text-xs text-red-400">{form.errors.category}</p>}
                        </div>

                        <div className="gloss-inset flex items-center justify-between gap-2 rounded-lg px-3 py-2 text-[11px]">
                            <span className="truncate font-mono text-neutral-300">{contextLabel}</span>
                            <span className="shrink-0 text-emerald-400">Contexto automático</span>
                        </div>

                        <div className="flex items-center justify-between gap-3 border-t border-white/5 pt-3">
                            <span className="truncate text-xs text-neutral-500">
                                {userEmail ? `Respondemos a ${userEmail}` : '⌘↵ para enviar'}
                            </span>
                            <div className="flex shrink-0 items-center gap-2">
                                <Button variant="ghost" onClick={onClose}>
                                    Cancelar
                                </Button>
                                <Button type="submit" variant="primary" loading={form.processing} disabled={!canSubmit}>
                                    Enviar mensaje
                                </Button>
                            </div>
                        </div>
                    </form>
                )}
            </div>
        </dialog>
    );
}
