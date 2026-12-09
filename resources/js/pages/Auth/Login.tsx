import { Form, Link } from '@inertiajs/react';
import { AuthInput, AuthLayout, AuthSubmit } from '../../components/AuthLayout';

export default function Login() {
    return (
        <AuthLayout
            title="¡Bienvenido de vuelta!"
            subtitle="Tu catálogo, tus vendedores y tus pedidos, en un solo lugar."
        >
            <Form
                action="/login"
                method="post"
                resetOnError={['password']}
                transform={(values) => ({ ...values, remember: values.remember === 'on' })}
                className="grid gap-4"
            >
                {({ errors, processing }) => (
                    <>
                        <AuthInput
                            label="Email"
                            name="email"
                            type="email"
                            autoComplete="email"
                            placeholder="vos@empresa.com"
                            required
                            autoFocus
                            error={errors.email}
                        />
                        <AuthInput
                            label="Contraseña"
                            name="password"
                            type="password"
                            autoComplete="current-password"
                            placeholder="••••••••"
                            required
                            error={errors.password}
                        />
                        <label className="flex items-center gap-2 px-1 text-sm text-neutral-400">
                            <input type="checkbox" name="remember" className="size-4 accent-emerald-400" />
                            Mantener la sesión iniciada
                        </label>
                        <AuthSubmit processing={processing}>Ingresar</AuthSubmit>
                    </>
                )}
            </Form>
            <p className="mt-8 text-center text-sm text-neutral-500">
                ¿No tenés cuenta?{' '}
                <Link
                    href="/register"
                    className="font-medium text-white underline underline-offset-4 hover:text-neutral-300"
                >
                    Crear cuenta
                </Link>
            </p>
        </AuthLayout>
    );
}
