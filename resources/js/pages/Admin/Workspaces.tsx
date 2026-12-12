import { Link } from '@inertiajs/react';
import { Building2 } from 'lucide-react';
import { AdminShell, EmptyState, adminUrl, type Workspace } from '../../components/Admin';

type Membership = { role: 'admin' | 'rep'; workspace: Workspace };

export default function Workspaces({ memberships }: { memberships?: Membership[]; workspaces?: Workspace[] }) {
    const rows = memberships ?? [];
    return (
        <AdminShell title="Empresas">
            {rows.length === 0 ? (
                <EmptyState icon={Building2} title="Todavía no formás parte de ninguna empresa">
                    Cuando un administrador te invite a su empresa, vas a verla acá.
                </EmptyState>
            ) : (
                <ul className="admin-register">
                    {rows.map(({ role, workspace }) => (
                        <li key={workspace.id}>
                            <span>
                                <strong>{workspace.name}</strong>
                                <small>{role === 'admin' ? 'Administrador' : 'Vendedor'}</small>
                            </span>
                            <Link href={adminUrl(workspace, '')}>Abrir</Link>
                        </li>
                    ))}
                </ul>
            )}
        </AdminShell>
    );
}
