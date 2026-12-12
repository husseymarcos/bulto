import { ThemePicker } from './ThemePicker';
import { Head, Link } from '@inertiajs/react';
import type { ReactNode } from 'react';
import bultoIcon from '../../images/bulto-icon.webp';

const steps = ['Empresa', 'Producto', 'Compartir'];

export function OnboardingLayout({
    step,
    title,
    subtitle,
    children,
}: {
    step: number;
    title: string;
    subtitle: string;
    children: ReactNode;
}) {
    return (
        <div className="flex min-h-screen flex-col bg-neutral-950 text-neutral-100" lang="es-AR">
            <Head title={title} />
            <header className="flex items-center justify-between px-6 py-5 sm:px-10">
                <span className="flex items-center gap-2.5 text-sm font-semibold text-white">
                    <img src={bultoIcon} alt="" className="size-8 rounded-lg" />
                    Bulto
                </span>
                <ThemePicker compact />
                <Link
                    href="/bienvenida/listo"
                    method="post"
                    as="button"
                    className="cursor-pointer text-sm text-neutral-500 transition-colors hover:text-neutral-200"
                >
                    Terminar después
                </Link>
            </header>
            <main className="mx-auto w-full max-w-lg flex-1 px-6 pt-6 pb-16 sm:pt-12">
                <div className="mb-10">
                    <div className="mb-3 flex items-center justify-between text-xs font-medium">
                        <span className="text-neutral-400">
                            Paso {step} de {steps.length}
                        </span>
                        <span className="text-neutral-600">
                            {steps.map((label, i) => (
                                <span key={label} className={i < step ? 'text-neutral-300' : undefined}>
                                    {i > 0 && ' · '}
                                    {label}
                                </span>
                            ))}
                        </span>
                    </div>
                    <div
                        role="progressbar"
                        aria-valuemin={1}
                        aria-valuemax={steps.length}
                        aria-valuenow={step}
                        aria-label="Progreso de la configuración"
                        className="h-1 overflow-hidden rounded-full bg-white/[0.06]"
                    >
                        <div
                            className="h-full origin-left rounded-full bg-emerald-400"
                            style={{ transform: `scaleX(${step / steps.length})` }}
                        />
                    </div>
                </div>
                <div className="onboarding-step">
                    <h1 className="text-3xl font-semibold tracking-tight text-white">{title}</h1>
                    <p className="mt-2 text-sm text-neutral-400">{subtitle}</p>
                    <div className="mt-8">{children}</div>
                </div>
            </main>
        </div>
    );
}

/** The step's actions, pinned under its content: back on the left, forward on the right. */
export function OnboardingActions({ back, children }: { back?: string; children: ReactNode }) {
    return (
        <div className="mt-10 flex items-center justify-between border-t border-white/5 pt-6">
            {back ? (
                <Link
                    href={back}
                    className="inline-flex h-9 items-center gap-2 rounded-lg px-3 text-sm font-medium text-neutral-400 transition-colors hover:text-white"
                >
                    ← Atrás
                </Link>
            ) : (
                <span />
            )}
            {children}
        </div>
    );
}

export function OnboardingField({
    label,
    error,
    hint,
    children,
}: {
    label: string;
    error?: string;
    hint?: string;
    children: ReactNode;
}) {
    return (
        <label className="grid min-w-0 gap-1.5">
            <span className="text-xs font-medium text-neutral-400">{label}</span>
            {children}
            {error ? (
                <span className="px-1 text-xs text-red-400">{error}</span>
            ) : (
                hint && <span className="px-1 text-xs text-neutral-500">{hint}</span>
            )}
        </label>
    );
}

export const onboardingInput =
    'gloss-inset h-10 w-full min-w-0 rounded-lg bg-neutral-950 px-3 text-sm text-white transition placeholder:text-neutral-600 focus:shadow-[inset_0_0_0_1px_var(--color-emerald-400)] focus:outline-none aria-invalid:shadow-[inset_0_0_0_1px_var(--color-red-400)]';
