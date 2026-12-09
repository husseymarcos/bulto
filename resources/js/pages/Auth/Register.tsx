import { Form, Link } from '@inertiajs/react';
import { AuthInput, AuthLayout, AuthSubmit } from '../../components/AuthLayout';

export default function Register() {
    return (
        <AuthLayout title="Creá tu cuenta" subtitle="Armá tu catálogo mayorista privado en minutos.">
            <Form
                action="/register"
                method="post"
                resetOnError={['password', 'password_confirmation']}
                className="grid gap-4"
            >
                {({ errors, processing }) => (
                    <>
                        <AuthInput
                            label="Nombre"
                            name="name"
                            autoComplete="name"
                            required
                            autoFocus
                            error={errors.name}
                        />
                        <AuthInput
                            label="Empresa"
                            name="company"
                            autoComplete="organization"
                            placeholder="Distribuidora Ejemplo"
                            required
                            error={errors.company}
                        />
                        <AuthInput
                            label="Email"
                            name="email"
                            type="email"
                            autoComplete="email"
                            placeholder="vos@empresa.com"
                            required
                            error={errors.email}
                        />
                        <div className="grid gap-4 sm:grid-cols-2">
                            <AuthInput
                                label="Contraseña"
                                name="password"
                                type="password"
                                autoComplete="new-password"
                                minLength={8}
                                required
                                error={errors.password}
                            />
                            <AuthInput
                                label="Repetir contraseña"
                                name="password_confirmation"
                                type="password"
                                autoComplete="new-password"
                                required
                                error={errors.password_confirmation}
                            />
                        </div>
                        <AuthSubmit processing={processing}>Crear cuenta</AuthSubmit>
                    </>
                )}
            </Form>
            <p className="mt-8 text-center text-sm text-neutral-500">
                ¿Ya tenés cuenta?{' '}
                <Link
                    href="/login"
                    className="font-medium text-white underline underline-offset-4 hover:text-neutral-300"
                >
                    Ingresar
                </Link>
            </p>
        </AuthLayout>
    );
}
