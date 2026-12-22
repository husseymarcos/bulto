import { AuthSteps, type AuthStep } from '../../components/AuthSteps';

const steps: AuthStep[] = [
    { field: 'email', question: '¿Con qué email ingresás?' },
    { field: 'password', question: 'Tu contraseña' },
];

export default function Login() {
    return (
        <AuthSteps
            title="Ingresar"
            action="/login"
            submit="Ingresar"
            steps={steps}
            swap={{ href: '/register', label: 'Crear cuenta' }}
        />
    );
}
