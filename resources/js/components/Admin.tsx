import { Form, Head, Link, usePage } from '@inertiajs/react';
import { useId, type ReactNode } from 'react';
import bultoIcon from '../../images/bulto-icon.webp';

export type Workspace = { id: number; name: string };

export type Page<T> = { data: T[]; prev_page_url: string | null; next_page_url: string | null };

export const adminSections = [
    { path: 'products', label: 'Productos' },
    { path: 'categories', label: 'Categorías' },
    { path: 'price-lists', label: 'Listas de precios' },
    { path: 'links', label: 'Enlaces' },
    { path: 'quotes', label: 'Pedidos' },
    { path: 'analytics', label: 'Analítica' },
    { path: 'members', label: 'Miembros' },
    { path: 'imports', label: 'Importar' },
];

const sections = adminSections;

export function AdminShell({
    workspace,
    section,
    title,
    action,
    navSections,
    children,
}: {
    workspace?: Workspace;
    section?: string;
    title: string;
    action?: ReactNode;
    navSections?: { path: string; label: string }[];
    children: ReactNode;
}) {
    const { status } = usePage<{ status?: string }>().props;
    return (
        <div className="admin-shell" lang="es-AR">
            <Head title={title} />
            <header className="admin-header">
                <div className="admin-width admin-brand">
                    <Link href="/admin">
                        <img src={bultoIcon} alt="" className="admin-brand-icon" />
                        Bulto
                    </Link>
                    {workspace && <span>{workspace.name}</span>}
                </div>
                {workspace && (
                    <nav className="admin-width admin-nav" aria-label="Administración">
                        {(navSections ?? sections).map(({ path, label }) => (
                            <Link
                                key={path}
                                href={adminUrl(workspace, path)}
                                aria-current={path === section ? 'page' : undefined}
                            >
                                {label}
                            </Link>
                        ))}
                    </nav>
                )}
            </header>
            <main className="admin-width admin-main">
                <div className="admin-heading">
                    <h1>{title}</h1>
                    {action}
                </div>
                {status && (
                    <p className="admin-notice" role="status">
                        {status}
                    </p>
                )}
                {children}
            </main>
        </div>
    );
}

export function adminUrl(workspace: Workspace, path: string) {
    return `/admin/${workspace.id}/${path}`;
}

export function Field({
    label,
    error,
    children,
}: {
    label: string;
    error?: string;
    children: (input: { id: string; 'aria-describedby'?: string; 'aria-invalid'?: true }) => ReactNode;
}) {
    const id = useId();
    return (
        <div className="admin-field">
            <label htmlFor={id}>{label}</label>
            {children({
                id,
                'aria-describedby': error ? `${id}-error` : undefined,
                'aria-invalid': error ? true : undefined,
            })}
            {error && (
                <p className="admin-error" id={`${id}-error`}>
                    {error}
                </p>
            )}
        </div>
    );
}

export function Pagination({ page }: { page: Page<unknown> }) {
    return (
        (page.prev_page_url || page.next_page_url) && (
            <nav className="admin-actions admin-pagination" aria-label="Paginación">
                {page.prev_page_url && <Link href={page.prev_page_url}>Anterior</Link>}
                {page.next_page_url && <Link href={page.next_page_url}>Siguiente</Link>}
            </nav>
        )
    );
}

export function DeleteRecord({ url, label, message }: { url: string; label: string; message: string }) {
    return (
        <Form
            action={url}
            method="delete"
            errorBag="deleteRecord"
            className="admin-delete"
            onBefore={() => window.confirm(message)}
        >
            {({ errors, processing }) => (
                <>
                    <button className="admin-danger" type="submit" disabled={processing}>
                        {label}
                    </button>
                    {errors.delete && (
                        <p className="admin-error" role="alert">
                            {errors.delete}
                        </p>
                    )}
                </>
            )}
        </Form>
    );
}
