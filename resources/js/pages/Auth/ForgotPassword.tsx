import { Link } from '@inertiajs/react';
import { authAction } from '../../components/AuthLayout';
import { AuthMailSent } from '../../components/AuthMailSent';
import { AuthSteps, type AuthStep } from '../../components/AuthSteps';

const steps: AuthStep[] = [{ field: 'email', question: '¿Cuál es el email de tu cuenta?' }];

export default function ForgotPassword({ sent_to, error }: { sent_to: string | null; error: string | null }) {
    if (sent_to) {
        return (
            <AuthMailSent
                title="Revisá tu email"
                heading="Revisá tu email"
                email={sent_to}
                hint="Si hay una cuenta con este email, te mandamos un enlace para elegir otra contraseña. Si no lo ves, buscá en spam."
                action="/forgot-password"
                wait={60}
                waitFirst
                end={
                    <Link href="/forgot-password" className={authAction}>
                        Cambiar email
                    </Link>
                }
            />
        );
    }
    return (
        <AuthSteps
            title="Olvidé mi contraseña"
            action="/forgot-password"
            submit="Mandarme un enlace"
            steps={steps}
            alert={error}
            swap={{ href: '/login', label: 'Ingresar' }}
        />
    );
}
