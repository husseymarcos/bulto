import { Link } from '@inertiajs/react';
import { AdminShell, adminUrl, type Workspace } from '../../components/Admin';

export default function Workspaces({ workspaces }: { workspaces: Workspace[] }) {
    return (
        <AdminShell title="Espacios de trabajo">
            {workspaces.length === 0 ? (
                <p className="admin-empty">No tenés espacios de trabajo para administrar.</p>
            ) : (
                <ul className="admin-register">
                    {workspaces.map((workspace) => (
                        <li key={workspace.id}>
                            <strong>{workspace.name}</strong>
                            <Link href={adminUrl(workspace, 'products')}>Administrar</Link>
                        </li>
                    ))}
                </ul>
            )}
        </AdminShell>
    );
}
