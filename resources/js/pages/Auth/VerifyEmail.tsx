import { Link, router, useForm } from '@inertiajs/react';
import { useEffect, useState } from 'react';
import { AuthLayout, authAction, authButton, authHeadline } from '../../components/AuthLayout';

const COOLDOWN = 30;

export default function VerifyEmail({ email, error }: { email: string; error?: string }) {
    const form = useForm({});
    const [left, setLeft] = useState(0);
    const [notice, setNotice] = useState('');

    useEffect(() => {
        if (left === 0) return;
        const tick = setTimeout(() => setLeft(left - 1), 1000);
        return () => clearTimeout(tick);
    }, [left]);

    // Coming back from the mail app: once confirmed, the server moves this page along on its own.
    useEffect(() => {
        const onVisible = () => {
            if (!document.hidden) router.reload({ onNetworkError: () => false });
        };
        document.addEventListener('visibilitychange', onVisible);
        return () => document.removeEventListener('visibilitychange', onVisible);
    }, []);

    const resend = () => {
        if (form.processing || left > 0) return;
        setNotice('');
        form.post('/email/verification-notification', {
            preserveScroll: true,
            onSuccess: () => {
                setNotice('Listo, te mandamos otro enlace.');
                setLeft(COOLDOWN);
            },
            onNetworkError: () => {
                setNotice('No hay conexión. Probá de nuevo.');
                return false;
            },
        });
    };

    return (
        <AuthLayout
            title="Confirmá tu email"
            end={
                <Link href="/logout" method="post" as="button" className={authAction}>
                    Usar otra cuenta
                </Link>
            }
        >
            <h1 className={authHeadline}>Abrí el enlace que te mandamos por email</h1>
            <p className="mt-5 border-b-2 border-neutral-500 pb-3 text-xl [overflow-wrap:anywhere] text-emerald-400 sm:mt-8 sm:text-3xl">
                {email}
            </p>
            <p role="status" className={`mt-3 text-[15px] ${error && !notice ? 'text-red-400' : 'text-neutral-400'}`}>
                {notice || error || 'Si no lo ves, buscá en spam.'}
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
