import { Head, Link } from '@inertiajs/react';
import type { InputHTMLAttributes, ReactNode } from 'react';
import { useId } from 'react';
import bultoIcon from '../../images/bulto-icon.webp';
import { DitherDragon } from './DitherDragon';

export function AuthLayout({ title, subtitle, children }: { title: string; subtitle: string; children: ReactNode }) {
    return (
        <div className="flex min-h-screen bg-neutral-950 text-neutral-100" lang="es-AR">
            <Head title={title} />
            <div className="flex min-h-screen flex-1 flex-col px-6 py-8 sm:px-10">
                <Link href="/" className="mx-auto" aria-label="Bulto">
                    <img
                        src={bultoIcon}
                        alt=""
                        className="size-11 rounded-xl shadow-[0_0_40px_-6px_rgba(74,222,128,0.55)]"
                    />
                </Link>
                <main className="mx-auto flex w-full max-w-sm flex-1 flex-col justify-center py-10">
                    <h1 className="text-center text-3xl font-semibold tracking-tight text-white sm:text-4xl">
                        {title}
                    </h1>
                    <p className="mt-2 text-center text-sm text-neutral-400">{subtitle}</p>
                    <div className="mt-8">{children}</div>
                </main>
                <footer className="text-center text-xs text-neutral-600">Bulto · Catálogos mayoristas privados</footer>
            </div>
            <aside className="relative hidden flex-1 overflow-hidden border-l border-white/5 bg-[#030a06] lg:block">
                <DitherDragon />
                <p className="absolute top-6 right-6 left-6 font-mono text-[11px] tracking-[0.2em] text-emerald-300/70 uppercase">
                    Unidad · Caja · Bulto
                </p>
            </aside>
        </div>
    );
}

export function AuthInput({
    label,
    error,
    ...input
}: { label: string; error?: string } & InputHTMLAttributes<HTMLInputElement>) {
    const id = useId();
    return (
        <div className="grid gap-1.5">
            <label htmlFor={id} className="text-xs font-medium text-neutral-400">
                {label}
            </label>
            <input
                id={id}
                aria-invalid={error ? true : undefined}
                aria-describedby={error ? `${id}-error` : undefined}
                className="h-11 rounded-full border border-white/10 bg-neutral-900 px-4 text-sm text-white placeholder:text-neutral-600 focus:border-emerald-400/60 focus:ring-2 focus:ring-emerald-400/20 focus:outline-none aria-invalid:border-red-400/70"
                {...input}
            />
            {error && (
                <p id={`${id}-error`} className="px-4 text-xs text-red-400">
                    {error}
                </p>
            )}
        </div>
    );
}

export function AuthSubmit({ processing, children }: { processing: boolean; children: ReactNode }) {
    return (
        <button
            type="submit"
            disabled={processing}
            className="mt-2 h-11 rounded-full bg-white text-sm font-semibold text-neutral-950 transition hover:bg-emerald-200 disabled:opacity-60"
        >
            {children}
        </button>
    );
}
