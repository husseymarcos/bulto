import { Link, useForm } from '@inertiajs/react';
import { Building2, ChevronUp, Ellipsis, LogOut, MessageSquare, Plus, type LucideIcon } from 'lucide-react';
import { useEffect, useRef, useState, type PointerEvent, type ReactNode, type Ref, type RefObject } from 'react';
import { InstallButton } from './InstallButton';
import { ThemePicker } from './ThemePicker';
import { Button } from './ui';

export type NavTile = {
    href: string;
    label: string;
    Icon: LucideIcon;
    current: boolean;
    badge?: number;
    daily: boolean;
};
export type NavCreate = { label: string } & ({ href: string } | { onClick: () => void });
export type NavAction = { href: string; label: string; detail: string; Icon: LucideIcon };

const raised = 'gloss-raised transition-transform active:scale-[0.97] motion-reduce:transition-none';
const createButton =
    'gloss-light grid size-14 shrink-0 cursor-pointer place-items-center rounded-2xl text-neutral-950 transition-transform active:scale-[0.97] motion-reduce:transition-none';
const createLabel =
    'gloss-light flex h-14 shrink-0 cursor-pointer items-center gap-2 rounded-2xl pr-5 pl-4 text-base font-medium text-neutral-950 transition-transform active:scale-[0.97] motion-reduce:transition-none';
const accountButton =
    'grid size-11 shrink-0 cursor-pointer place-items-center rounded-lg text-neutral-400 active:bg-white/5';

/** The admin menu below `lg`: a bar at the thumb that opens every section, and a separate button to create. */
export function MobileNav({
    tiles,
    actions,
    create: createHere,
    user,
    workspaceName,
    switchable = false,
    menuButtonRef,
    onOpenFeedback,
}: {
    tiles: NavTile[];
    actions: NavAction[];
    /** What the current page creates; it replaces the general actions, and `null` hides them. */
    create?: NavCreate | null;
    user?: { name: string } | null;
    workspaceName?: string;
    /** The member belongs to several workspaces, so the footer links to the list. */
    switchable?: boolean;
    menuButtonRef: RefObject<HTMLButtonElement | null>;
    onOpenFeedback: () => void;
}) {
    const root = useRef<HTMLDivElement>(null);
    const menu = useRef<HTMLDialogElement>(null);
    const create = useRef<HTMLDialogElement>(null);
    const logout = useRef<HTMLDialogElement>(null);
    const [showRest, setShowRest] = useState(false);
    const [logoutFailed, setLogoutFailed] = useState(false);
    const logoutForm = useForm({});
    const rest = tiles.filter((tile) => !tile.daily);
    // One leftover section takes the same room as "Más" would.
    const folded = rest.length > 1 && !showRest && !rest.some((tile) => tile.current);
    const current = tiles.find((tile) => tile.current);
    const CurrentIcon = current?.Icon;
    const pending = tiles.reduce((total, tile) => total + (tile.current ? 0 : (tile.badge ?? 0)), 0);

    useEffect(() => {
        const desktop = window.matchMedia('(min-width: 1024px)');
        const closeOnDesktop = () => {
            if (!desktop.matches) return;
            root.current?.querySelectorAll<HTMLDialogElement>('dialog[open]').forEach((dialog) => dialog.close());
        };
        desktop.addEventListener('change', closeOnDesktop);
        return () => desktop.removeEventListener('change', closeOnDesktop);
    }, []);

    const submitLogout = () => {
        setLogoutFailed(false);
        const failed = () => {
            setLogoutFailed(true);
            return false;
        };
        logoutForm.post('/logout', { onNetworkError: failed, onHttpException: failed });
    };

    return (
        <div ref={root} className="lg:hidden">
            <div className="fixed inset-x-3 bottom-[max(0.75rem,env(safe-area-inset-bottom))] z-30 mx-auto flex max-w-md gap-2">
                <button
                    ref={menuButtonRef}
                    type="button"
                    aria-haspopup="dialog"
                    onClick={() => openSheet(menu.current)}
                    className={`${raised} flex h-14 min-w-0 flex-1 cursor-pointer items-center gap-3 rounded-2xl px-4 text-base font-medium text-white`}
                >
                    <span className="sr-only">Abrir menú. Estás en</span>
                    {CurrentIcon && <CurrentIcon className="size-5 shrink-0" strokeWidth={1.75} />}
                    <span className="flex-1 truncate text-left">{current?.label ?? 'Menú'}</span>
                    <NewBadge count={pending} />
                    <ChevronUp className="size-5 shrink-0 text-neutral-400" />
                </button>
                {createHere &&
                    ('href' in createHere ? (
                        <Link href={createHere.href} className={createLabel}>
                            <Plus className="size-5" /> {createHere.label}
                        </Link>
                    ) : (
                        <button type="button" onClick={createHere.onClick} className={createLabel}>
                            <Plus className="size-5" /> {createHere.label}
                        </button>
                    ))}
                {createHere === undefined && actions.length === 1 && (
                    <Link href={actions[0].href} aria-label={actions[0].label} className={createButton}>
                        <Plus className="size-6" />
                    </Link>
                )}
                {createHere === undefined && actions.length > 1 && (
                    <button
                        type="button"
                        aria-haspopup="dialog"
                        aria-label="Crear"
                        onClick={() => openSheet(create.current)}
                        className={createButton}
                    >
                        <Plus className="size-6" />
                    </button>
                )}
            </div>

            <Sheet ref={menu} label="Menú" onClose={() => setShowRest(false)}>
                <nav aria-label="Administración" className="grid grid-cols-3 gap-2">
                    {(folded ? tiles.filter((tile) => tile.daily) : tiles).map(
                        ({ href, label, Icon, current, badge = 0 }) => (
                            <Link
                                key={href}
                                href={href}
                                draggable={false}
                                onClick={() => menu.current?.close()}
                                aria-current={current ? 'page' : undefined}
                                className={`relative grid h-21 min-w-0 content-center justify-items-center gap-2 rounded-xl px-1 text-center text-[13px]/4 font-medium ${
                                    current ? 'gloss-light text-neutral-950' : `${raised} text-neutral-200`
                                }`}
                            >
                                <Icon className="size-5.5" strokeWidth={1.75} />
                                {label}
                                <span className="absolute top-2 right-2">
                                    <NewBadge count={badge} />
                                </span>
                            </Link>
                        ),
                    )}
                    {folded && (
                        <button
                            type="button"
                            aria-label="Más secciones y tu cuenta"
                            onClick={() => {
                                setShowRest(true);
                                menu.current?.focus({ preventScroll: true });
                            }}
                            className={`${raised} grid h-21 min-w-0 cursor-pointer content-center justify-items-center gap-2 rounded-xl px-1 text-[13px]/4 font-medium text-neutral-200`}
                        >
                            <Ellipsis className="size-5.5" strokeWidth={1.75} />
                            Más
                        </button>
                    )}
                </nav>
                {user && !folded && (
                    <div className="mt-4 flex items-center border-t border-white/10 pt-3">
                        <span className="min-w-0 flex-1 pl-1">
                            <span className="block truncate text-sm font-medium text-white">{user.name}</span>
                            <span className="block truncate text-xs text-neutral-500">{workspaceName}</span>
                        </span>
                        {switchable && workspaceName && (
                            <Link
                                href="/admin"
                                aria-label="Cambiar de empresa"
                                onClick={() => menu.current?.close()}
                                className={accountButton}
                            >
                                <Building2 className="size-5" strokeWidth={1.75} />
                            </Link>
                        )}
                        <InstallButton placement="sheet" className={accountButton} />
                        <button
                            type="button"
                            aria-label="Feedback y ayuda"
                            onClick={() => {
                                menu.current?.close();
                                onOpenFeedback();
                            }}
                            className={accountButton}
                        >
                            <MessageSquare className="size-5" strokeWidth={1.75} />
                        </button>
                        <ThemePicker large />
                        <button
                            type="button"
                            aria-haspopup="dialog"
                            aria-label="Cerrar sesión"
                            onClick={() => {
                                setLogoutFailed(false);
                                menu.current?.close();
                                openSheet(logout.current);
                            }}
                            className={accountButton}
                        >
                            <LogOut className="size-5" strokeWidth={1.75} />
                        </button>
                    </div>
                )}
            </Sheet>

            <Sheet ref={logout} label="¿Cerrar sesión?">
                <h2 className="px-1 text-lg font-semibold tracking-tight text-white">¿Cerrar sesión?</h2>
                <p className="mt-1 px-1 text-sm/relaxed text-neutral-400">
                    Para volver a entrar vas a necesitar tu email y tu contraseña.
                </p>
                {logoutFailed && (
                    <p role="alert" className="mt-3 px-1 text-sm text-red-400">
                        No se pudo cerrar la sesión. Revisá la conexión y probá de nuevo.
                    </p>
                )}
                <div className="mt-5 grid gap-2">
                    <Button
                        variant="danger"
                        loading={logoutForm.processing}
                        onClick={submitLogout}
                        className="h-12 w-full text-base!"
                    >
                        {logoutForm.processing ? 'Cerrando…' : 'Cerrar sesión'}
                    </Button>
                    <Button
                        variant="ghost"
                        disabled={logoutForm.processing}
                        onClick={() => {
                            logout.current?.close();
                            // Back to the menu as it was: the account row only shows with every section.
                            setShowRest(true);
                            openSheet(menu.current);
                        }}
                        className="h-12 w-full text-base!"
                    >
                        Cancelar
                    </Button>
                </div>
            </Sheet>

            {createHere === undefined && actions.length > 1 && (
                <Sheet ref={create} label="Crear">
                    <div className="grid gap-2">
                        {actions.map(({ href, label, detail, Icon }) => (
                            <Link
                                key={href}
                                href={href}
                                draggable={false}
                                onClick={() => create.current?.close()}
                                className={`${raised} flex min-h-16 items-center gap-4 rounded-xl px-4`}
                            >
                                <Icon className="size-5.5 shrink-0 text-neutral-300" strokeWidth={1.75} />
                                <span>
                                    <span className="block text-[15px] font-medium text-white">{label}</span>
                                    <span className="block text-xs text-neutral-500">{detail}</span>
                                </span>
                            </Link>
                        ))}
                    </div>
                </Sheet>
            )}
        </div>
    );
}

function NewBadge({ count }: { count: number }) {
    if (count === 0) return null;
    return (
        <span className="grid h-5 min-w-5 place-items-center rounded-full bg-emerald-400 px-1.5 text-[11px] font-semibold text-emerald-950 tabular-nums">
            <span>
                {count > 99 ? '99+' : count}
                <span className="sr-only"> {count === 1 ? 'nuevo' : 'nuevos'}</span>
            </span>
        </span>
    );
}

function openSheet(dialog: HTMLDialogElement | null) {
    if (!dialog) return;
    dialog.showModal();
    dialog.focus({ preventScroll: true });
}

/** A native modal dialog (focus, Escape and Android's back gesture come with it) that can be dragged down to close. */
function Sheet({
    ref,
    label,
    onClose,
    children,
}: {
    ref: Ref<HTMLDialogElement>;
    label: string;
    onClose?: () => void;
    children: ReactNode;
}) {
    const drag = useRef<{ id: number; startY: number; y: number; time: number; speed: number; active: boolean } | null>(
        null,
    );
    const dragged = useRef(false);

    const down = (event: PointerEvent<HTMLDialogElement>) => {
        dragged.current = false;
        // The backdrop belongs to the dialog itself; the install steps are a dialog inside this one.
        const target = event.target as Element;
        if (drag.current || target === event.currentTarget || target.closest('dialog') !== event.currentTarget) return;
        drag.current = {
            id: event.pointerId,
            startY: event.clientY,
            y: event.clientY,
            time: event.timeStamp,
            speed: 0,
            active: false,
        };
    };
    const move = (event: PointerEvent<HTMLDialogElement>) => {
        const state = drag.current;
        if (!state || event.pointerId !== state.id) return;
        const sheet = event.currentTarget;
        if (!state.active) {
            if (Math.abs(event.clientY - state.startY) < 8) return;
            state.active = dragged.current = true;
            state.startY = event.clientY;
            sheet.setPointerCapture(state.id);
            sheet.style.transition = 'none';
        }
        const elapsed = event.timeStamp - state.time;
        if (elapsed > 0) state.speed = (event.clientY - state.y) / elapsed;
        state.y = event.clientY;
        state.time = event.timeStamp;
        sheet.style.transform = `translateY(${Math.max(0, event.clientY - state.startY)}px)`;
    };
    const end = (event: PointerEvent<HTMLDialogElement>) => {
        const state = drag.current;
        if (!state || event.pointerId !== state.id) return;
        drag.current = null;
        if (!state.active) return;
        const sheet = event.currentTarget;
        sheet.style.transition = '';
        sheet.style.transform = '';
        const speed = event.timeStamp - state.time > 80 ? 0 : state.speed;
        const far = event.clientY - state.startY > sheet.offsetHeight * 0.35;
        if (event.type === 'pointerup' && (speed > 0.4 || (far && speed > -0.1))) sheet.close();
    };

    return (
        <dialog
            ref={ref}
            tabIndex={-1}
            aria-label={label}
            className="nav-sheet focus:outline-none"
            onClose={(event) => {
                // The install steps are a dialog inside this one, and React bubbles their close event.
                if (event.target === event.currentTarget) onClose?.();
            }}
            onPointerDown={down}
            onPointerMove={move}
            onPointerUp={end}
            onPointerCancel={end}
            onClickCapture={(event) => {
                // Letting go of a drag over a section must not open it.
                if (!dragged.current) return;
                dragged.current = false;
                event.preventDefault();
                event.stopPropagation();
            }}
            onClick={(event) => {
                if (event.target === event.currentTarget) event.currentTarget.close();
            }}
        >
            <div className="px-4 pb-[max(1rem,env(safe-area-inset-bottom))]">
                <button
                    type="button"
                    aria-label="Cerrar"
                    onClick={(event) => event.currentTarget.closest('dialog')?.close()}
                    className="mx-auto grid h-11 w-24 cursor-pointer place-items-center rounded-lg focus-visible:ring-2 focus-visible:ring-emerald-400 focus-visible:ring-inset focus-visible:outline-none"
                >
                    <span className="h-1 w-9 rounded-full bg-neutral-500/50" aria-hidden />
                </button>
                {children}
            </div>
        </dialog>
    );
}
