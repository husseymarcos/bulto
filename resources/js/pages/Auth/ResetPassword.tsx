import { AuthSteps, type AuthStep } from '../../components/AuthSteps';

const steps: AuthStep[] = [{ field: 'password', question: 'Elegí otra contraseña' }];

export default function ResetPassword({ action, email }: { action: string; email: string }) {
    return (
        <AuthSteps
            title="Elegí otra contraseña"
            action={action}
            submit="Guardar y entrar"
            steps={steps}
            newPassword
            account={email}
            swap={{ href: '/login', label: 'Ingresar' }}
        />
    );
}
