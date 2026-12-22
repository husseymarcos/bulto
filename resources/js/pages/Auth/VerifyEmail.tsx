import { Link, router } from '@inertiajs/react';
import { useEffect } from 'react';
import { authAction } from '../../components/AuthLayout';
import { AuthMailSent } from '../../components/AuthMailSent';

export default function VerifyEmail({ email, error }: { email: string; error?: string | null }) {
    // Coming back from the mail app: once confirmed, the server moves this page along on its own.
    useEffect(() => {
        const onVisible = () => {
            if (!document.hidden) router.reload({ onNetworkError: () => false });
        };
        document.addEventListener('visibilitychange', onVisible);
        return () => document.removeEventListener('visibilitychange', onVisible);
    }, []);

    return (
        <AuthMailSent
            title="Confirmá tu email"
            heading="Abrí el enlace que te mandamos por email"
            email={email}
            hint="Si no lo ves, buscá en spam."
            error={error}
            action="/email/verification-notification"
            wait={30}
            end={
                <Link href="/logout" method="post" as="button" className={authAction}>
                    Usar otra cuenta
                </Link>
            }
        />
    );
}
