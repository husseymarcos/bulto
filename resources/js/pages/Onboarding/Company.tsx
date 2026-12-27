import { useForm } from '@inertiajs/react';
import { ArrowRight } from '../../components/icons';
import {
    OnboardingActions,
    OnboardingField,
    OnboardingLayout,
    onboardingInput,
} from '../../components/OnboardingLayout';
import { Button, SegmentedControl } from '../../components/ui';

type Currency = 'ARS' | 'USD';

type Workspace = { name: string; whatsapp_default: string | null; default_currency: Currency };

export default function Company({ workspace, whatsapp_local }: { workspace: Workspace; whatsapp_local: string }) {
    const form = useForm({
        name: workspace.name,
        whatsapp: whatsapp_local,
        default_currency: workspace.default_currency,
    });

    return (
        <OnboardingLayout
            step={1}
            title="Contanos de tu empresa"
            subtitle="Lo ven tus compradores cuando abren tu catálogo."
        >
            <form
                onSubmit={(event) => {
                    event.preventDefault();
                    form.put('/bienvenida/empresa');
                }}
            >
                <div className="grid gap-5">
                    <OnboardingField label="Nombre comercial" error={form.errors.name}>
                        <input
                            className={onboardingInput}
                            value={form.data.name}
                            onChange={(event) => form.setData('name', event.target.value)}
                            autoComplete="organization"
                            aria-invalid={form.errors.name ? true : undefined}
                            required
                            autoFocus
                        />
                    </OnboardingField>
                    <div className="grid gap-5 sm:grid-cols-[1fr_auto]">
                        <OnboardingField
                            label="WhatsApp para recibir pedidos"
                            error={form.errors.whatsapp}
                            hint="Con código de área, sin 0 ni 15."
                        >
                            <div className="relative">
                                <span className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-sm text-neutral-500">
                                    +54
                                </span>
                                <input
                                    className={`${onboardingInput} pl-11`}
                                    value={form.data.whatsapp}
                                    onChange={(event) => form.setData('whatsapp', event.target.value)}
                                    placeholder="11 5555 0142"
                                    inputMode="tel"
                                    autoComplete="tel-national"
                                    aria-invalid={form.errors.whatsapp ? true : undefined}
                                />
                            </div>
                        </OnboardingField>
                        <div className="grid content-start gap-1.5">
                            <span className="text-xs font-medium text-neutral-400">Moneda</span>
                            <SegmentedControl<Currency>
                                label="Moneda"
                                value={form.data.default_currency}
                                onChange={(value) => form.setData('default_currency', value)}
                                options={[
                                    { value: 'ARS', label: 'ARS' },
                                    { value: 'USD', label: 'USD' },
                                ]}
                            />
                        </div>
                    </div>
                </div>
                <OnboardingActions>
                    <Button type="submit" variant="primary" loading={form.processing} disabled={!form.data.name.trim()}>
                        Continuar <ArrowRight className="size-4" />
                    </Button>
                </OnboardingActions>
            </form>
        </OnboardingLayout>
    );
}
