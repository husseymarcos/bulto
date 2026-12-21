import { Link } from '@inertiajs/react';
import type { CSSProperties, ReactNode } from 'react';
import { Logo } from '../components/Logo';

export const focus = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-400';

const looks = {
    primary: 'gloss-light text-neutral-950 hover:brightness-95',
    secondary: 'gloss-raised text-neutral-100 hover:brightness-125',
    ghost: 'text-neutral-400 hover:bg-white/5 hover:text-white',
};

export function CTA({
    href,
    look = 'primary',
    size = 'md',
    children,
}: {
    href: string;
    look?: keyof typeof looks;
    size?: 'md' | 'lg';
    children: ReactNode;
}) {
    const sizes = { md: 'h-9 px-2 text-sm sm:px-3.5', lg: 'h-11 px-5 text-[15px]' };
    return (
        <Link
            href={href}
            className={`inline-flex items-center justify-center gap-2 rounded-lg font-medium transition active:translate-y-px ${focus} ${looks[look]} ${sizes[size]}`}
        >
            {children}
        </Link>
    );
}

function Brand() {
    return (
        <Link href="/" className={`flex items-center gap-2.5 rounded-lg text-[15px] font-semibold text-white ${focus}`}>
            <Logo className="size-7" />
            Bulto
        </Link>
    );
}

const sections = [
    { href: '#como-funciona', label: 'Cómo funciona' },
    { href: '#vendedores', label: 'Vendedores' },
    { href: '#preguntas', label: 'Preguntas' },
];

export function Nav() {
    return (
        <header className="relative z-10 mx-auto flex h-16 max-w-6xl items-center justify-between px-2 sm:px-6">
            <Brand />
            <nav
                className="absolute left-1/2 hidden -translate-x-1/2 items-center gap-1 text-sm text-neutral-400 lg:flex"
                aria-label="Principal"
            >
                {sections.map(({ href, label }) => (
                    <a key={href} href={href} className={`rounded-md px-3 py-1.5 transition hover:text-white ${focus}`}>
                        {label}
                    </a>
                ))}
            </nav>
            <div className="flex items-center gap-2">
                <CTA href="/login" look="ghost">
                    Ingresar
                </CTA>
                <CTA href="/register">Crear cuenta</CTA>
            </div>
        </header>
    );
}

export function Footer() {
    return (
        <footer className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-4 border-t border-white/5 px-6 py-8 text-sm text-neutral-500">
            <Brand />
            <nav className="flex flex-wrap gap-5" aria-label="Pie">
                {sections.map(({ href, label }) => (
                    <a key={href} href={href} className="hover:text-white">
                        {label}
                    </a>
                ))}
                <Link href="/login" className="hover:text-white">
                    Ingresar
                </Link>
                <span>© 2026 Bulto</span>
            </nav>
        </footer>
    );
}

/** Staggered hero entrance; app.css turns it off under reduced motion. */
export function rise(step: number): { className: string; style: CSSProperties } {
    return { className: 'landing-rise', style: { animationDelay: `${step * 70}ms` } };
}
