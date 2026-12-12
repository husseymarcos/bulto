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
            </div>
            <aside className="relative hidden flex-1 overflow-hidden border-l border-white/5 bg-[#030a06] lg:block">
                <DitherDragon />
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
        <div className="grid min-w-0 gap-1.5">
            <label htmlFor={id} className="text-xs font-medium text-neutral-400">
                {label}
            </label>
            <input
                id={id}
                aria-invalid={error ? true : undefined}
                aria-describedby={error ? `${id}-error` : undefined}
                className="gloss-inset h-10 w-full min-w-0 rounded-lg bg-neutral-950 px-3 text-sm text-white transition placeholder:text-neutral-600 focus:shadow-[inset_0_0_0_1px_var(--color-emerald-400)] focus:outline-none aria-invalid:shadow-[inset_0_0_0_1px_var(--color-red-400)]"
                {...input}
            />
            {error && (
                <p id={`${id}-error`} className="px-1 text-xs text-red-400">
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
            className="gloss-light mt-2 h-10 cursor-pointer rounded-lg text-sm font-medium text-neutral-950 transition hover:brightness-95 active:translate-y-px disabled:opacity-60"
        >
            {children}
        </button>
    );
}
