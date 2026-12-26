import { router, useForm } from '@inertiajs/react';
import { ImagePlus, LoaderCircle } from '../../components/icons';
import { useRef, useState } from 'react';
import { AdminShell, Field, adminUrl, type Workspace } from '../../components/Admin';
import { CompanyMark, type Logo } from '../../components/Catalog';
import { Button, SegmentedControl, TextInput } from '../../components/ui';
import { shrinkLogo } from '../../lib/photo';

type Currency = 'ARS' | 'USD';

// 16px text keeps iOS from zooming into a field; 44px is a comfortable tap on a phone.
const touch = 'max-lg:h-11! max-lg:text-base!';

export default function Company({
    workspace,
    whatsapp_local,
    logo,
}: {
    workspace: Workspace & { default_currency: Currency };
    whatsapp_local: string;
    logo: Logo | null;
}) {
    const form = useForm({
        name: workspace.name,
        whatsapp: whatsapp_local,
        default_currency: workspace.default_currency,
    });
    const { data, errors, setData } = form;

    return (
        <AdminShell workspace={workspace} section="company" title="Empresa" create={null}>
            <div className="grid max-w-xl gap-6">
                <LogoPanel workspace={workspace} logo={logo} />
                <form
                    className="admin-panel"
                    aria-labelledby="company-title"
                    onSubmit={(event) => {
                        event.preventDefault();
                        form.put(adminUrl(workspace, 'company'), { preserveScroll: 'errors' });
                    }}
                >
                    <h2 id="company-title">Datos</h2>
                    <Field label="Nombre comercial" error={errors.name}>
                        {(input) => (
                            <TextInput
                                {...input}
                                className={touch}
                                required
                                maxLength={255}
                                autoComplete="organization"
                                value={data.name}
                                onChange={(event) => setData('name', event.target.value)}
                            />
                        )}
                    </Field>
                    <div className="grid gap-1.5">
                        <Field label="WhatsApp para recibir pedidos" error={errors.whatsapp}>
                            {(input) => (
                                <TextInput
                                    {...input}
                                    className={touch}
                                    type="tel"
                                    inputMode="tel"
                                    autoComplete="tel-national"
                                    placeholder="11 5555 0142"
                                    value={data.whatsapp}
                                    onChange={(event) => setData('whatsapp', event.target.value)}
                                />
                            )}
                        </Field>
                        <p className="admin-muted">
                            Con código de área, sin 0 ni 15. Si quien creó el link cargó su propio WhatsApp en Miembros,
                            el pedido le llega a esa persona.
                        </p>
                    </div>
                    <div className="grid gap-1.5">
                        <span className="text-sm font-medium text-neutral-300">Moneda del Dashboard</span>
                        <SegmentedControl<Currency>
                            fill
                            label="Moneda del Dashboard"
                            value={data.default_currency}
                            onChange={(value) => setData('default_currency', value)}
                            options={[
                                { value: 'ARS', label: 'Pesos (ARS)' },
                                { value: 'USD', label: 'Dólares (USD)' },
                            ]}
                        />
                        <p className="admin-muted">No cambia tus precios: cada lista mantiene su moneda.</p>
                    </div>
                    <Button type="submit" variant="primary" className={touch} loading={form.processing}>
                        Guardar
                    </Button>
                </form>
            </div>
        </AdminShell>
    );
}

/** Picking a logo saves it: the preview is always what buyers already see. */
function LogoPanel({ workspace, logo }: { workspace: Workspace; logo: Logo | null }) {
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
        <section
            className="admin-panel"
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
                <h2 id="logo-title">Logo</h2>
                <p className="admin-muted">Aparece arriba de tu catálogo y en la vista previa cuando mandás el link.</p>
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
    );
}
