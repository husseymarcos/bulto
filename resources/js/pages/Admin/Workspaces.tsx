import { Link } from '@inertiajs/react';
import { AdminShell, adminUrl, type Workspace } from '../../components/Admin';

type Membership = { role: 'admin' | 'rep'; workspace: Workspace };

export default function Workspaces({ memberships }: { memberships?: Membership[]; workspaces?: Workspace[] }) {
    const rows = memberships ?? [];
    return (
        <AdminShell title="Empresas">
            {rows.length === 0 ? (
                <p className="admin-empty">Todavía no formás parte de ninguna empresa.</p>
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
