import { router, useForm } from '@inertiajs/react';
import { ImagePlus, LoaderCircle } from 'lucide-react';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { AdminShell, adminUrl, type Workspace } from '../../components/Admin';
import { CompanyMark } from '../../components/Catalog';
import { Button } from '../../components/ui';
import { shrinkLogo } from '../../lib/photo';

// 16px text keeps iOS from zooming into a field; 44px is a comfortable tap on a phone.
const touch = 'max-lg:h-11! max-lg:text-base!';

export default function Settings({ workspace, logo_url }: { workspace: Workspace; logo_url: string | null }) {
    const inputRef = useRef<HTMLInputElement>(null);
    const [preparing, setPreparing] = useState(false);
    const [removing, setRemoving] = useState(false);
    const [previewUrl, setPreviewUrl] = useState<string | null>(null);
    const pickCounter = useRef(0);

    const form = useForm<{ logo: File | null }>({ logo: null });

    useEffect(() => {
        return () => {
            if (previewUrl) URL.revokeObjectURL(previewUrl);
        };
    }, [previewUrl]);

    const currentSrc = previewUrl ?? logo_url;
    const hasPendingFile = form.data.logo !== null;

    function openPicker() {
        inputRef.current?.click();
    }

    async function pickLogo(file: File) {
        const token = ++pickCounter.current;
        setPreparing(true);
        form.clearErrors('logo');
        try {
            const ready = await shrinkLogo(file);
            if (token !== pickCounter.current) return;
            const nextUrl = URL.createObjectURL(ready);
            setPreviewUrl((previous) => {
                if (previous) URL.revokeObjectURL(previous);
                return nextUrl;
            });
            form.setData('logo', ready);
        } finally {
            if (token === pickCounter.current) setPreparing(false);
        }
    }

    function cancelPending() {
        pickCounter.current++;
        setPreparing(false);
        setPreviewUrl((previous) => {
            if (previous) URL.revokeObjectURL(previous);
            return null;
        });
        form.setData('logo', null);
        form.clearErrors('logo');
    }

    function submit(event: FormEvent) {
        event.preventDefault();
        if (preparing || !form.data.logo) return;
        form.post(adminUrl(workspace, 'settings/logo'), {
            preserveScroll: true,
            onSuccess: () => {
                setPreviewUrl((previous) => {
                    if (previous) URL.revokeObjectURL(previous);
                    return null;
                });
                form.reset('logo');
            },
        });
    }

    function removeLogo() {
        if (!window.confirm('¿Quitar el logo de la empresa? Volverán a mostrarse las iniciales en tus catálogos.')) {
            return;
        }
        setRemoving(true);
        router.delete(adminUrl(workspace, 'settings/logo'), {
            preserveScroll: true,
            onFinish: () => setRemoving(false),
        });
    }

    return (
        <AdminShell workspace={workspace} section="settings" title="Empresa">
            <div className="admin-editor-split">
                <form className="admin-panel" onSubmit={submit}>
                    <div>
                        <h2>Logo de la empresa</h2>
                        <p className="admin-muted mt-1">
                            Aparece en el encabezado de tus catálogos y al compartir links por WhatsApp. Solo los
                            administradores pueden cambiarlo.
                        </p>
                    </div>

                    <div
                        onDragOver={(event) => event.preventDefault()}
                        onDrop={(event) => {
                            event.preventDefault();
                            const file = event.dataTransfer.files[0];
                            if (file) void pickLogo(file);
                        }}
                    >
                        <input
                            ref={inputRef}
                            type="file"
                            accept="image/png,image/jpeg,image/webp,image/gif"
                            className="hidden"
                            aria-label="Logo de la empresa"
                            onChange={(event) => {
                                const file = event.target.files?.[0];
                                event.target.value = '';
                                if (file) void pickLogo(file);
                            }}
                        />

                        {currentSrc || preparing ? (
                            <div className="flex flex-wrap items-center gap-4">
                                <button
                                    type="button"
                                    onClick={openPicker}
                                    disabled={preparing || form.processing || removing}
                                    aria-label="Cambiar logo"
                                    className="gloss-inset relative grid size-24 shrink-0 cursor-pointer place-items-center overflow-hidden rounded-xl p-2"
                                >
                                    {preparing ? (
                                        <LoaderCircle className="size-6 animate-spin text-neutral-400" aria-hidden />
                                    ) : (
                                        currentSrc && (
                                            <img
                                                src={currentSrc}
                                                alt={`Logo de ${workspace.name}`}
                                                className="size-full object-contain"
                                            />
                                        )
                                    )}
                                </button>
                                {preparing ? (
                                    <p className="admin-muted" role="status">
                                        Preparando el logo…
                                    </p>
                                ) : (
                                    <div className="flex flex-wrap items-center gap-2">
                                        <Button
                                            type="button"
                                            className={touch}
                                            onClick={openPicker}
                                            disabled={form.processing || removing}
                                        >
                                            Cambiar logo
                                        </Button>
                                        {hasPendingFile ? (
                                            <Button
                                                type="button"
                                                variant="ghost"
                                                className={touch}
                                                onClick={cancelPending}
                                                disabled={form.processing}
                                            >
                                                Cancelar
                                            </Button>
                                        ) : (
                                            logo_url && (
                                                <Button
                                                    type="button"
                                                    variant="ghost"
                                                    className={touch}
                                                    onClick={removeLogo}
                                                    disabled={removing}
                                                >
                                                    Quitar
                                                </Button>
                                            )
                                        )}
                                    </div>
                                )}
                            </div>
                        ) : (
                            <button
                                type="button"
                                onClick={openPicker}
                                className="flex min-h-28 w-full cursor-pointer items-center justify-center gap-3 rounded-xl border border-dashed border-neutral-600 px-4 text-left transition hover:bg-white/5 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-400"
                            >
                                <ImagePlus className="size-7 shrink-0 text-neutral-400" strokeWidth={1.6} aria-hidden />
                                <span className="grid gap-0.5">
                                    <span className="text-base font-medium text-neutral-100">Agregar logo</span>
                                    <span className="text-sm text-neutral-400">PNG, JPG o WebP de hasta 10 MB</span>
                                </span>
                            </button>
                        )}

                        {form.errors.logo && (
                            <p className="admin-error mt-2" role="alert">
                                No pudimos usar esa imagen. Probá con otro archivo PNG, JPG o WebP de hasta 10 MB.
                            </p>
                        )}
                    </div>

                    {hasPendingFile && (
                        <div className="admin-actions">
                            <Button
                                type="submit"
                                variant="primary"
                                className={touch}
                                loading={form.processing}
                                disabled={preparing}
                            >
                                Guardar logo
                            </Button>
                        </div>
                    )}
                </form>

                <aside className="admin-panel" aria-label="Vista previa en el catálogo">
                    <h2>Así lo ven tus compradores</h2>
                    <div className="gloss-inset rounded-xl p-4">
                        <div className="flex items-center gap-3">
                            <CompanyMark name={workspace.name} logoUrl={currentSrc} />
                            <div className="min-w-0 flex-1">
                                <p className="truncate text-sm font-semibold text-white">{workspace.name}</p>
                                <p className="truncate text-xs text-neutral-500">Catálogo mayorista</p>
                            </div>
                        </div>
                    </div>
                </aside>
            </div>
        </AdminShell>
    );
}
