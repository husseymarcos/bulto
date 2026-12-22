import { router, useForm } from '@inertiajs/react';
import { ImagePlus, LoaderCircle } from 'lucide-react';
import { useRef, useState } from 'react';
import { AdminShell, adminUrl, type Workspace } from '../../components/Admin';
import { CompanyMark, type Logo } from '../../components/Catalog';
import { Button } from '../../components/ui';
import { shrinkLogo } from '../../lib/photo';

const touch = 'max-lg:h-11! max-lg:text-base!';

/** Picking a logo saves it: the preview is always what buyers already see. */
export default function Brand({ workspace, logo }: { workspace: Workspace; logo: Logo | null }) {
    const url = adminUrl(workspace, 'brand');
    const input = useRef<HTMLInputElement>(null);
    const form = useForm({ logo: null as File | null });
    const [saving, setSaving] = useState(false);

    async function save(file: File) {
        if (saving) return;
        setSaving(true);
        form.clearErrors();
        const light = await shrinkLogo(file);
        form.transform(() => ({ logo: light }));
        form.put(url, { preserveScroll: true, onFinish: () => setSaving(false) });
    }

    function remove() {
        if (!window.confirm('Tus compradores van a ver las iniciales de tu empresa. ¿Quitar el logo?')) return;
        router.delete(url, {
            preserveScroll: true,
            onStart: () => setSaving(true),
            onFinish: () => setSaving(false),
        });
    }

    return (
        <AdminShell workspace={workspace} section="brand" title="Marca" create={null}>
            <section
                className="admin-panel max-w-xl"
                aria-labelledby="logo-title"
                aria-busy={saving}
                onDragOver={(event) => event.preventDefault()}
                onDrop={(event) => {
                    event.preventDefault();
                    const file = event.dataTransfer.files[0];
                    if (file) void save(file);
                }}
            >
                <div className="grid gap-1">
                    <h2 id="logo-title" className="text-base font-semibold text-white">
                        Logo
                    </h2>
                    <p className="admin-muted">
                        Aparece arriba de tu catálogo y en la vista previa cuando mandás el link.
                    </p>
                </div>

                <div className="grid min-w-0 gap-2">
                    <p className="text-xs text-neutral-500">Así lo ve tu comprador</p>
                    <div className="flex min-h-18 min-w-0 items-center gap-3 rounded-xl border border-neutral-600/30 bg-neutral-950 p-4">
                        <CompanyMark name={workspace.name} logo={logo} />
                        <div className="min-w-0 flex-1">
                            <p className="truncate text-sm font-semibold text-white">{workspace.name}</p>
                            <p className="truncate text-xs text-neutral-500">Catálogo general</p>
                        </div>
                    </div>
                </div>

                <input
                    ref={input}
                    type="file"
                    accept="image/*"
                    className="hidden"
                    aria-label="Logo de la empresa"
                    onChange={(event) => {
                        const file = event.target.files?.[0];
                        // Lets the same file be chosen again after an error.
                        event.target.value = '';
                        if (file) void save(file);
                    }}
                />
                <div className="flex flex-wrap gap-2">
                    <Button
                        variant={logo ? undefined : 'primary'}
                        className={touch}
                        disabled={saving}
                        onClick={() => input.current?.click()}
                    >
                        {saving ? (
                            <LoaderCircle className="size-4 animate-spin" aria-hidden />
                        ) : (
                            <ImagePlus className="size-4" aria-hidden />
                        )}
                        {saving ? 'Guardando…' : logo ? 'Cambiar logo' : 'Subir logo'}
                    </Button>
                    {logo && (
                        <Button variant="ghost" className={touch} disabled={saving} onClick={remove}>
                            Quitar
                        </Button>
                    )}
                </div>
                {form.errors.logo && (
                    <p className="admin-error" role="alert">
                        No pudimos usar esa imagen. Probá con otra en JPG o PNG, de hasta 10 MB.
                    </p>
                )}
            </section>
        </AdminShell>
    );
}
