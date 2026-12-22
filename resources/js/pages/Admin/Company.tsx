import { useForm } from '@inertiajs/react';
import { AdminShell, Field, adminUrl, type Workspace } from '../../components/Admin';
import { Button, SegmentedControl, TextInput } from '../../components/ui';

type Currency = 'ARS' | 'USD';

// 16px text keeps iOS from zooming into a field; 44px is a comfortable tap on a phone.
const touch = 'max-lg:h-11! max-lg:text-base!';

export default function Company({
    workspace,
    whatsapp_local,
}: {
    workspace: Workspace & { default_currency: Currency };
    whatsapp_local: string;
}) {
    const form = useForm({
        name: workspace.name,
        whatsapp: whatsapp_local,
        default_currency: workspace.default_currency,
    });
    const { data, errors, setData } = form;

    return (
        <AdminShell workspace={workspace} section="company" title="Empresa" create={null}>
            <form
                className="admin-panel max-w-xl"
                onSubmit={(event) => {
                    event.preventDefault();
                    form.put(adminUrl(workspace, 'company'), { preserveScroll: 'errors' });
                }}
            >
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
                        Con código de área, sin 0 ni 15. Si quien creó el link cargó su propio WhatsApp en Miembros, el
                        pedido le llega a esa persona.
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
        </AdminShell>
    );
}
