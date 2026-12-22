import { Head, Link } from '@inertiajs/react';
import type { ReactNode } from 'react';
import { Logo } from './Logo';

export const authHeadline =
    'text-[clamp(1.75rem,8vw,4.5rem)] leading-[1.05] font-semibold tracking-[-0.045em] text-balance text-white';
export const authFocus =
    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-400 rounded-lg';
export const authAction = `flex min-h-11 cursor-pointer items-center text-[15px] font-semibold text-neutral-300 transition-colors hover:text-white ${authFocus}`;
export const authButton = `h-13 w-full cursor-pointer rounded-xl px-7 text-base font-semibold tabular-nums active:translate-y-px aria-disabled:cursor-default aria-disabled:opacity-60 sm:w-auto ${authFocus}`;

/** Phone first: with the keyboard up, the question, its field and the button share about 320px. */
export function AuthLayout({
    title,
    start,
    end,
    children,
}: {
    title: string;
    start?: ReactNode;
    end: ReactNode;
    children: ReactNode;
}) {
    return (
        <div className="min-h-svh bg-neutral-950 text-neutral-100">
            <Head title={title} />
            <header className="mx-auto flex h-14 max-w-4xl items-center justify-between px-5 sm:h-20 sm:px-6">
                {start ?? (
                    <Link href="/" aria-label="Bulto" className={`-m-1.5 p-1.5 ${authFocus}`}>
                        <Logo className="size-8 sm:size-9" />
                    </Link>
                )}
                {end}
            </header>
            <main className="mx-auto max-w-4xl px-5 pt-1 pb-10 sm:px-6 sm:pt-[10svh]">{children}</main>
        </div>
    );
}
