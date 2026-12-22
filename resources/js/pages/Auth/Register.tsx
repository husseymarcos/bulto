import { AuthSteps, type AuthStep } from '../../components/AuthSteps';

const steps: AuthStep[] = [
    { field: 'company', question: '¿Cómo se llama tu empresa?' },
    { field: 'name', question: '¿Y vos, cómo te llamás?' },
    { field: 'email', question: '¿Cuál es tu email?' },
    { field: 'password', question: 'Elegí una contraseña' },
];

export default function Register() {
    return (
        <AuthSteps
            title="Crear cuenta"
            action="/register"
            submit="Crear cuenta"
            steps={steps}
            newPassword
            swap={{ href: '/login', label: 'Ya tengo cuenta' }}
        />
    );
}
