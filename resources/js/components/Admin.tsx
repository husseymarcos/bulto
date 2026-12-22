import { ThemePicker } from './ThemePicker';
import { Form, Head, Link, usePage } from '@inertiajs/react';
import {
    BarChart3,
    Boxes,
    Building2,
    FolderTree,
    LayoutDashboard,
    Link2,
    LogOut,
    Menu,
    MessageSquare,
    PanelLeft,
    Plus,
    Search,
    ShoppingCart,
    Tags,
    Upload,
    Users,
    X,
    type LucideIcon,
} from 'lucide-react';
import { useEffect, useId, useRef, useState, type ReactNode, type RefObject } from 'react';
import { FeedbackDialog } from './FeedbackDialog';
import { InstallButton } from './InstallButton';
import { Logo } from './Logo';
import { Tooltip } from './Tooltip';
import { Button } from './ui';

export type Workspace = { id: number; name: string };

export type Page<T> = { data: T[]; prev_page_url: string | null; next_page_url: string | null };

type Section = { path: string; label: string };

export type Shared = {
    status?: string;
    member_role?: 'admin' | 'rep' | null;
    many_workspaces?: boolean;
    auth?: { user: { name: string; email: string } | null };
};

export const adminSections: Section[] = [
    { path: 'products', label: 'Productos' },
    { path: 'categories', label: 'Categorías' },
    { path: 'price-lists', label: 'Listas de precios' },
    { path: 'links', label: 'Links' },
    { path: 'quotes', label: 'Pedidos' },
    { path: 'analytics', label: 'Analítica' },
    { path: 'members', label: 'Miembros' },
    { path: 'imports', label: 'Importar' },
];

export const repSections: Section[] = [
    { path: 'price-book', label: 'Productos' },
    { path: 'links', label: 'Links' },
    { path: 'quotes', label: 'Pedidos' },
    { path: 'analytics', label: 'Analítica' },
];

const icons: Record<string, LucideIcon> = {
    '': LayoutDashboard,
    products: Boxes,
    'price-book': Boxes,
    categories: FolderTree,
    'price-lists': Tags,
    links: Link2,
    quotes: ShoppingCart,
    analytics: BarChart3,
    members: Users,
    imports: Upload,
};

export function AdminShell({
    workspace,
    section,
    title,
    action,
    children,
}: {
    workspace?: Workspace;
    section?: string;
    title: string;
    action?: ReactNode;
    children: ReactNode;
}) {
    const { status } = usePage<Shared>().props;
    const [open, setOpen] = useState(false);
    const [feedbackOpen, setFeedbackOpen] = useState(false);
    const [collapsed, setCollapsed] = useState(() => readCollapsed());
    const menuButtonRef = useRef<HTMLButtonElement>(null);
    const feedbackButtonRef = useRef<HTMLButtonElement>(null);
    const returnFocusRef = useRef<HTMLElement | null>(null);

    const toggleCollapsed = () => {
        setCollapsed((value) => {
            try {
                localStorage.setItem('bulto.sidebar', value ? 'open' : 'collapsed');
            } catch {
                // Storage may be unavailable; the toggle still works for this visit.
            }
            return !value;
        });
    };

    return (
        <div className="relative min-h-screen bg-neutral-950 text-neutral-100 lg:flex" lang="es-AR">
            <Head title={title} />

            <div className="flex items-center justify-between border-b border-white/5 px-4 py-3 lg:hidden">
                <Brand />
                <div className="flex items-center gap-2">
                    <InstallButton placement="topbar" />
                    <button
                        ref={menuButtonRef}
                        type="button"
                        className="rounded-lg p-2 text-neutral-300 hover:bg-white/5"
                        onClick={() => setOpen(true)}
                        aria-label="Abrir menú"
                    >
                        <Menu className="size-5" />
                    </button>
                </div>
            </div>

            {/* Absolute, not fixed: iOS tints the status bar with a fixed backdrop's color and keeps it after closing. */}
            {open && (
                <div
                    className="absolute inset-0 z-40 bg-black/60 lg:hidden"
                    onClick={() => setOpen(false)}
                    aria-hidden
                />
            )}

            <Sidebar
                workspace={workspace}
                section={section}
                open={open}
                collapsed={collapsed}
                onClose={() => setOpen(false)}
                onToggle={toggleCollapsed}
                feedbackButtonRef={feedbackButtonRef}
                onOpenFeedback={() => {
                    returnFocusRef.current = open ? menuButtonRef.current : feedbackButtonRef.current;
                    setOpen(false);
                    setFeedbackOpen(true);
                }}
            />

            <div className="min-w-0 flex-1 lg:py-2 lg:pr-2">
                <main className="admin-main min-h-full bg-neutral-900/60 px-4 py-6 sm:px-6 lg:gloss lg:rounded-xl lg:px-8">
                    <div className="mb-6 flex flex-wrap items-center justify-between gap-4">
                        <h1 className="text-xl font-semibold tracking-tight text-white">{title}</h1>
                        {action}
                    </div>
                    {status && (
                        <p
                            className="gloss mb-4 flex items-center gap-2.5 rounded-lg px-4 py-3 text-sm text-neutral-200"
                            role="status"
                        >
                            <span className="size-1.5 shrink-0 rounded-full bg-emerald-400 shadow-[0_0_6px_var(--color-emerald-400)]" />
                            {status}
                        </p>
                    )}
                    {children}
                </main>
            </div>

            <FeedbackDialog
                open={feedbackOpen}
                onClose={() => setFeedbackOpen(false)}
                workspace={workspace}
                returnFocusRef={returnFocusRef}
            />
        </div>
    );
}

function readCollapsed() {
    try {
        return typeof localStorage !== 'undefined' && localStorage.getItem('bulto.sidebar') === 'collapsed';
    } catch {
        return false;
    }
}

function Brand({ collapsed = false }: { collapsed?: boolean }) {
    return (
        <Link href="/admin" aria-label="Bulto" className="flex items-center gap-2.5 text-base font-semibold text-white">
            <Logo className="size-8" />
            {!collapsed && <span>Bulto</span>}
        </Link>
    );
}

function Sidebar({
    workspace,
    section,
    open,
    collapsed,
    onClose,
    onToggle,
    feedbackButtonRef,
    onOpenFeedback,
}: {
    workspace?: Workspace;
    section?: string;
    open: boolean;
    collapsed: boolean;
    onClose: () => void;
    onToggle: () => void;
    feedbackButtonRef: RefObject<HTMLButtonElement | null>;
    onOpenFeedback: () => void;
}) {
    const { auth, member_role, many_workspaces } = usePage<Shared>().props;
    const [query, setQuery] = useState('');
    const search = useRef<HTMLInputElement>(null);
    const isAdmin = member_role !== 'rep';
    const items = workspace
        ? [{ path: '', label: 'Dashboard' }, ...(isAdmin ? adminSections : repSections)].filter(({ label }) =>
              label.toLowerCase().includes(query.trim().toLowerCase()),
          )
        : [];

    useEffect(() => {
        const focus = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
                event.preventDefault();
                search.current?.focus();
            }
        };
        window.addEventListener('keydown', focus);
        return () => window.removeEventListener('keydown', focus);
    }, []);

    const narrow = collapsed && !open;

    return (
        <aside
            className={`fixed inset-y-0 left-0 z-50 flex w-72 flex-col gap-6 bg-neutral-950 px-4 py-5 transition-[translate,visibility] lg:visible lg:sticky lg:top-0 lg:z-auto lg:h-screen lg:translate-x-0 ${
                open ? 'translate-x-0' : 'invisible -translate-x-full'
            } ${narrow ? 'lg:w-20 lg:items-center' : 'lg:w-64'}`}
        >
            <div className={`flex items-center justify-between gap-2 ${narrow ? 'lg:flex-col' : ''}`}>
                <Brand collapsed={narrow} />
                <button
                    type="button"
                    className="hidden rounded-lg p-1.5 text-neutral-400 hover:bg-white/5 hover:text-white lg:block"
                    onClick={onToggle}
                    aria-label={collapsed ? 'Expandir menú' : 'Contraer menú'}
                >
                    <PanelLeft className="size-5" />
                </button>
                <button
                    type="button"
                    className="rounded-lg p-1.5 text-neutral-400 hover:bg-white/5 lg:hidden"
                    onClick={onClose}
                    aria-label="Cerrar menú"
                >
                    <X className="size-5" />
                </button>
            </div>

            {workspace && !narrow && (
                <label className="gloss-inset flex h-9 items-center gap-2 rounded-lg px-3 text-sm text-neutral-500 focus-within:shadow-[inset_0_0_0_1px_var(--color-emerald-400)]">
                    <Search className="size-4 shrink-0" />
                    <input
                        ref={search}
                        value={query}
                        onChange={(event) => setQuery(event.target.value)}
                        placeholder="Buscar…"
                        aria-label="Buscar sección"
                        className="min-w-0 flex-1 bg-transparent text-neutral-100 placeholder:text-neutral-500 focus:outline-none"
                    />
                    <kbd className="gloss rounded-[5px] px-1.5 font-mono text-[11px] text-neutral-400">⌘K</kbd>
                </label>
            )}

            <nav className="flex min-h-0 flex-1 flex-col gap-6 overflow-y-auto" aria-label="Administración">
                {workspace && (
                    <div className="grid gap-1">
                        {!narrow && (
                            <p className="mb-1 truncate px-3 text-xs font-medium text-neutral-500">{workspace.name}</p>
                        )}
                        {items.map(({ path, label }) => {
                            const Icon = icons[path] ?? LayoutDashboard;
                            const current = path === (section === 'dashboard' ? '' : section);
                            return (
                                <Tooltip key={path} content={narrow ? label : undefined} side="right">
                                    <Link
                                        href={adminUrl(workspace, path)}
                                        onClick={onClose}
                                        aria-current={current ? 'page' : undefined}
                                        className={`flex items-center gap-3 rounded-lg px-3 py-2 text-sm transition-colors ${
                                            current
                                                ? 'gloss-raised text-white'
                                                : 'text-neutral-400 hover:bg-white/5 hover:text-neutral-100'
                                        }`}
                                    >
                                        <Icon className="size-[18px] shrink-0" strokeWidth={1.75} />
                                        {!narrow && label}
                                    </Link>
                                </Tooltip>
                            );
                        })}
                        {items.length === 0 && <p className="px-3 text-sm text-neutral-500">Sin resultados.</p>}
                    </div>
                )}

                {many_workspaces && (
                    <div className="grid gap-1">
                        {!narrow && <p className="mb-1 px-3 text-xs font-medium text-neutral-500">Sistema</p>}
                        <Tooltip content={narrow ? 'Empresas' : undefined} side="right">
                            <Link
                                href="/admin"
                                onClick={onClose}
                                aria-current={!workspace ? 'page' : undefined}
                                className={`flex items-center gap-3 rounded-lg px-3 py-2 text-sm ${
                                    !workspace
                                        ? 'gloss-raised text-white'
                                        : 'text-neutral-400 hover:bg-white/5 hover:text-neutral-100'
                                }`}
                            >
                                <Building2 className="size-[18px] shrink-0" strokeWidth={1.75} />
                                {!narrow && 'Empresas'}
                            </Link>
                        </Tooltip>
                    </div>
                )}
            </nav>

            {workspace && !narrow && (
                <div className="gloss rounded-xl bg-neutral-900 p-4">
                    <p className="mb-3 text-xs font-medium text-neutral-500">Accesos rápidos</p>
                    <ul className="grid gap-2 border-l border-white/10 pl-3 text-sm">
                        {isAdmin && (
                            <li>
                                <Link href={adminUrl(workspace, 'products/create')} className="quick-link">
                                    <Plus className="size-3.5" /> Nuevo producto
                                </Link>
                            </li>
                        )}
                        <li>
                            <Link href={adminUrl(workspace, 'links')} className="quick-link">
                                <Plus className="size-3.5" /> Nuevo link
                            </Link>
                        </li>
                        {isAdmin && (
                            <li>
                                <Link href={adminUrl(workspace, 'imports')} className="quick-link">
                                    <Upload className="size-3.5" /> Importar catálogo
                                </Link>
                            </li>
                        )}
                    </ul>
                </div>
            )}

            {auth?.user && (
                <div className={`grid grid-cols-[minmax(0,1fr)] gap-2 ${narrow ? 'justify-items-center' : ''}`}>
                    <div className="max-lg:hidden empty:hidden">
                        <InstallButton placement="sidebar" narrow={narrow} />
                    </div>
                    <Tooltip content={narrow ? 'Feedback y ayuda' : undefined} side="right">
                        <button
                            ref={feedbackButtonRef}
                            type="button"
                            onClick={onOpenFeedback}
                            aria-label="Feedback y ayuda"
                            className={`flex cursor-pointer items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-neutral-300 transition-colors hover:bg-white/5 hover:text-white ${
                                narrow ? 'justify-center px-2.5' : 'w-full text-left'
                            }`}
                        >
                            <MessageSquare className="size-4 shrink-0 text-emerald-400" strokeWidth={1.75} />
                            {!narrow && <span>Feedback y ayuda</span>}
                        </button>
                    </Tooltip>
                    <div
                        className={`gloss flex items-center gap-3 rounded-xl bg-neutral-900 p-2.5 ${narrow ? 'lg:flex-col' : ''}`}
                    >
                        <span className="gloss-raised grid size-9 shrink-0 place-items-center rounded-lg text-sm font-semibold text-neutral-100">
                            {initials(auth.user.name)}
                        </span>
                        {!narrow && (
                            <span className="min-w-0 flex-1">
                                <span className="block truncate text-sm font-medium text-white">{auth.user.name}</span>
                                <span className="block truncate text-xs text-neutral-500">{auth.user.email}</span>
                            </span>
                        )}
                        <ThemePicker />
                        <Tooltip content="Cerrar sesión">
                            <Link
                                href="/logout"
                                method="post"
                                as="button"
                                className="rounded-lg p-1.5 text-neutral-400 hover:bg-white/5 hover:text-white"
                                aria-label="Cerrar sesión"
                            >
                                <LogOut className="size-4" />
                            </Link>
                        </Tooltip>
                    </div>
                </div>
            )}
        </aside>
    );
}

function initials(name: string) {
    return (
        name
            .split(/\s+/)
            .filter(Boolean)
            .slice(0, 2)
            .map((part) => part[0]?.toUpperCase())
            .join('') || '?'
    );
}

export function adminUrl(workspace: Workspace, path: string) {
    return path ? `/admin/${workspace.id}/${path}` : `/admin/${workspace.id}`;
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

export function EmptyState({
    icon: Icon,
    title,
    children,
    actions,
}: {
    icon: LucideIcon;
    title: string;
    children: ReactNode;
    actions?: ReactNode;
}) {
    return (
        <div className="admin-empty-state">
            <span className="admin-empty-state-icon gloss-raised" aria-hidden>
                <Icon className="size-6" strokeWidth={1.75} />
                <span className="admin-empty-state-badge">
                    <Plus className="size-3.5" strokeWidth={2.5} />
                </span>
            </span>
            <h2>{title}</h2>
            <p>{children}</p>
            {actions && <div className="admin-empty-state-actions">{actions}</div>}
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
                    <Button variant="danger" type="submit" disabled={processing}>
                        {label}
                    </Button>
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
