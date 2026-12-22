import { useForm } from '@inertiajs/react';
import { useEffect, useState, type ReactNode } from 'react';
import { AuthLayout, authButton, authHeadline } from './AuthLayout';

/** "We emailed you a link": the address, and a resend that waits so nobody sends six. */
export function AuthMailSent({
    title,
    heading,
    email,
    hint,
    error,
    action,
    wait,
    waitFirst = false,
    end,
}: {
    title: string;
    heading: string;
    email: string;
    hint: string;
    error?: string | null;
    action: string;
    /** Seconds between emails. */
    wait: number;
    /** The email went out just now, so the wait has already started. */
    waitFirst?: boolean;
    end: ReactNode;
}) {
    const form = useForm({ email });
    const [left, setLeft] = useState(waitFirst ? wait : 0);
    const [notice, setNotice] = useState('');

    useEffect(() => {
        if (left === 0) return;
        const tick = setTimeout(() => setLeft(left - 1), 1000);
        return () => clearTimeout(tick);
    }, [left]);

    const resend = () => {
        if (form.processing || left > 0) return;
        setNotice('');
        form.post(action, {
            preserveScroll: true,
            onSuccess: () => {
                setNotice('Listo, te mandamos otro enlace.');
                setLeft(wait);
            },
            onNetworkError: () => {
                setNotice('No hay conexión. Probá de nuevo.');
                return false;
            },
        });
    };

    return (
        <AuthLayout title={title} end={end}>
            <h1 className={authHeadline}>{heading}</h1>
            <p className="mt-5 border-b-2 border-neutral-500 pb-3 text-xl [overflow-wrap:anywhere] text-emerald-400 sm:mt-8 sm:text-3xl">
                {email}
            </p>
            <p role="status" className={`mt-3 text-[15px] ${error && !notice ? 'text-red-400' : 'text-neutral-400'}`}>
                {notice || error || hint}
            </p>
            <button
                type="button"
                aria-disabled={form.processing || left > 0}
                onClick={resend}
                className={`gloss-raised mt-6 text-neutral-100 ${authButton}`}
            >
                {form.processing ? 'Enviando…' : left > 0 ? `Reenviar en ${left} s` : 'Reenviar enlace'}
            </button>
        </AuthLayout>
    );
}
