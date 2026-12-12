import { Form, Link, usePage } from '@inertiajs/react';
import { AuthLayout, AuthSubmit } from '../../components/AuthLayout';

export default function VerifyEmail({ email }: { email: string }) {
    const { status } = usePage<{ status?: string }>().props;

    return (
        <AuthLayout title="Revisá tu email" subtitle="Un paso más antes de entrar a tu catálogo.">
            <p className="text-center text-sm text-neutral-400">
                Te mandamos un enlace a <span className="font-medium break-all text-white">{email}</span>. Abrilo para
                confirmar tu cuenta.
            </p>
            {status && (
                <p
                    role="status"
                    className="mt-6 rounded-lg bg-emerald-400/10 px-3 py-2 text-center text-sm text-emerald-400"
                >
                    {status}
                </p>
            )}
            <Form action="/email/verification-notification" method="post" className="mt-6 grid">
                {({ processing }) => <AuthSubmit processing={processing}>Reenviar enlace</AuthSubmit>}
            </Form>
            <p className="mt-8 text-center text-sm text-neutral-500">
                ¿Te equivocaste de cuenta?{' '}
                <Link
                    href="/logout"
                    method="post"
                    as="button"
                    className="cursor-pointer font-medium text-white underline underline-offset-4 hover:text-neutral-300"
                >
                    Cerrar sesión
                </Link>
            </p>
        </AuthLayout>
    );
}
