import { Minus, Package, Plus, X } from 'lucide-react';
import { memo, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react';
import { formatMoney } from '../lib/money';
import { cardSizes, photoSrcSet } from '../lib/productPhoto';

// Buyer catalog pieces (/c/{token}): the photo-first grid, the product and order sheets.

export const focus = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-400';

const stockDots: Record<string, string> = {
    in_stock: 'bg-emerald-400 shadow-[0_0_6px_var(--color-emerald-400)]',
    low_stock: 'bg-amber-400',
    out_of_stock: 'bg-neutral-600',
};

export const stockLabels = {
    in_stock: 'En stock',
    low_stock: 'Poco stock',
    out_of_stock: 'Sin stock',
} as const;

export type StockStatus = keyof typeof stockLabels;

/** Canonical stock label; unknown statuses pass through unchanged. */
export function stockLabel(status: string): string {
    return stockLabels[status as StockStatus] ?? status;
}

export function StockTag({ status }: { status: string }) {
    return (
        <span className="inline-flex items-center gap-1.5 text-xs text-neutral-400">
            <span className={`size-1.5 rounded-full ${stockDots[status] ?? stockDots.out_of_stock}`} aria-hidden />
            {stockLabel(status)}
        </span>
    );
}

/** The pill overlaid on a product photo; hidden while in stock. */
export function StockBadge({ status }: { status: string }) {
    if (status === 'in_stock') return null;
    return (
        <span className="absolute top-2 left-2 rounded-md bg-neutral-950/85 px-2 py-1 text-[11px] font-medium text-neutral-200 backdrop-blur">
            {stockLabel(status)}
        </span>
    );
}

/**
 * The product photo, or a quiet placeholder until the wholesaler uploads one.
 * `placeholderLabel` swaps the buyer icon for the admin icon-plus-caption;
 * `surface="inset"` keeps the admin grid's inset thumbnail surface.
 * `sizes` is how wide it shows, a card unless told otherwise.
 */
export function ProductImage({
    src,
    className = '',
    surface = 'gloss',
    placeholderLabel,
    sizes = cardSizes,
}: {
    src: string | null;
    className?: string;
    surface?: 'gloss' | 'inset';
    placeholderLabel?: string;
    sizes?: string;
}) {
    return (
        <div
            className={`${surface === 'inset' ? 'gloss-inset' : 'gloss'} relative grid place-items-center overflow-hidden ${className}`}
        >
            {src ? (
                <img
                    src={src}
                    srcSet={photoSrcSet(src)}
                    sizes={sizes}
                    alt=""
                    loading="lazy"
                    className="absolute inset-0 size-full object-cover"
                />
            ) : placeholderLabel ? (
                <span className="grid justify-items-center gap-1.5">
                    <Package className="size-10 text-neutral-600" strokeWidth={1.4} aria-hidden />
                    <span className="text-xs text-neutral-500">{placeholderLabel}</span>
                </span>
            ) : (
                <Package className="size-[30%] text-neutral-500" strokeWidth={1.4} aria-hidden />
            )}
        </div>
    );
}

/**
 * The buyer catalog card, shared by the storefront grid and the admin live
 * preview so the preview cannot drift from what buyers see. Interactive
 * when `onSelect` is given: the photo and text open the product, and `action`
 * sits under them. Otherwise a static preview.
 * `priceCents` omitted hides the price block (the editor preview, whose
 * prices live in price lists); `null` renders "A cotizar". Every line keeps to
 * one row and `reserveTiers` holds an empty one, because the virtual grid
 * needs all cards equally tall.
 */
export const BuyerProductCard = memo(function BuyerProductCard({
    sku,
    name,
    stockStatus,
    thumbUrl,
    tierLabels,
    priceCents,
    perUnit = true,
    reserveTiers = false,
    currency = 'ARS',
    inCart = 0,
    onSelect,
    action,
    nameFallback,
    tiersFallback,
}: {
    sku?: string;
    name: string;
    stockStatus: string;
    thumbUrl: string | null;
    tierLabels: string[];
    priceCents?: string | number | null;
    /** Says "c/u": the product is also sold by the pack. */
    perUnit?: boolean;
    reserveTiers?: boolean;
    currency?: string;
    inCart?: number;
    onSelect?: () => void;
    action?: ReactNode;
    nameFallback?: string;
    tiersFallback?: string;
}) {
    const trimmed = name.trim();
    const nameMissing = nameFallback !== undefined && trimmed === '';
    const displayName = nameFallback !== undefined ? trimmed || nameFallback : name;
    const tiersText = tierLabels.join(' · ') || tiersFallback || '';
    const body = (
        <>
            <span className="relative block">
                <ProductImage
                    src={thumbUrl}
                    className={`aspect-square w-full rounded-lg ${stockStatus === 'out_of_stock' ? 'opacity-50' : ''}`}
                />
                <StockBadge status={stockStatus} />
                {inCart > 0 && (
                    <span
                        className="absolute top-2 right-2 grid h-6 min-w-6 place-items-center rounded-md bg-emerald-400 px-1.5 font-mono text-xs font-semibold text-neutral-950 tabular-nums"
                        aria-label={`${inCart} en tu pedido`}
                    >
                        {inCart}
                    </span>
                )}
            </span>
            <span className="grid min-w-0 gap-1 px-1 pb-1">
                {sku !== undefined && (
                    <span className="block h-4 truncate font-mono text-[11px] leading-4 text-neutral-500">{sku}</span>
                )}
                <span
                    className={`line-clamp-2 min-h-10 text-sm leading-5 font-medium ${nameMissing ? 'text-neutral-500' : 'text-white'}`}
                >
                    {displayName}
                </span>
                {(tiersText || reserveTiers) && (
                    <span className="h-4 truncate text-xs text-neutral-500">{tiersText}</span>
                )}
                {priceCents !== undefined && (
                    <span className="flex h-6 items-baseline gap-1.5 whitespace-nowrap">
                        {priceCents === null ? (
                            <span className="text-sm leading-6 font-medium text-neutral-300">A cotizar</span>
                        ) : (
                            <>
                                <span className="text-base font-semibold text-white tabular-nums">
                                    {formatMoney(priceCents, currency)}
                                </span>
                                {perUnit && <span className="text-xs text-neutral-500">c/u</span>}
                            </>
                        )}
                    </span>
                )}
            </span>
        </>
    );
    if (onSelect) {
        return (
            <div className="gloss flex h-full flex-col gap-1.5 rounded-xl p-2">
                <button
                    type="button"
                    onClick={onSelect}
                    className={`grid w-full flex-1 cursor-pointer grid-cols-1 content-start gap-2.5 rounded-lg text-left transition-transform duration-150 ease-out active:scale-[0.98] ${focus}`}
                >
                    {body}
                </button>
                {action}
            </div>
        );
    }
    return <div className="gloss grid grid-cols-1 content-start gap-2.5 rounded-xl p-2">{body}</div>;
});

export function PackStepper({
    packs,
    min,
    label,
    disabled = false,
    size = 'md',
    onChange,
}: {
    packs: number;
    min: number;
    label: string;
    disabled?: boolean;
    /** `full` spans its container, big enough for a thumb. */
    size?: 'md' | 'sm' | 'full';
    onChange: (packs: number) => void;
}) {
    const height = { sm: 'h-8', md: 'h-9', full: 'h-11 w-full' }[size];
    if (packs === 0) {
        return (
            <button
                type="button"
                disabled={disabled}
                onClick={() => onChange(min)}
                className={`gloss-light inline-flex ${height} shrink-0 cursor-pointer items-center justify-center gap-1.5 rounded-lg px-3.5 text-sm font-medium text-neutral-950 transition-[filter,transform] duration-150 ease-out hover:brightness-95 active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-30 disabled:active:scale-100 ${focus}`}
            >
                <Plus className="size-4" aria-hidden />
                {disabled ? 'Sin stock' : min > 1 ? `Agregar ${min}` : 'Agregar'}
                {size === 'full' && <span className="sr-only"> {label}</span>}
            </button>
        );
    }
    const step = `grid h-full ${{ sm: 'w-8', md: 'w-9', full: 'w-11' }[size]} cursor-pointer place-items-center rounded-md text-neutral-300 transition-colors hover:bg-white/5 hover:text-white active:scale-[0.94] ${focus}`;
    return (
        <span className={`gloss-inset inline-flex ${height} shrink-0 items-center rounded-lg p-0.5`}>
            <button
                type="button"
                aria-label={`Quitar una presentación de ${label}`}
                onClick={() => onChange(packs - 1)}
                className={step}
            >
                <Minus className="size-4" />
            </button>
            <span
                className="min-w-8 flex-1 text-center font-mono text-sm text-white tabular-nums"
                aria-label={`${packs} packs de ${label}`}
            >
                {packs}
            </span>
            <button
                type="button"
                aria-label={`Agregar una presentación de ${label}`}
                onClick={() => onChange(packs + 1)}
                className={step}
            >
                <Plus className="size-4" />
            </button>
        </span>
    );
}

export function CloseButton({ onClick }: { onClick: () => void }) {
    return (
        <button
            type="button"
            aria-label="Cerrar"
            onClick={onClick}
            className={`grid size-8 shrink-0 cursor-pointer place-items-center rounded-lg text-neutral-400 transition-colors hover:bg-white/5 hover:text-white ${focus}`}
        >
            <X className="size-4" />
        </button>
    );
}

const SHEET_DRAG_DISMISS_DISTANCE = 120; // px dragged down before a release dismisses
const SHEET_DRAG_VELOCITY = 0.55; // px/ms downward flick that dismisses below the distance
const SHEET_COYOTE_MS = 150; // grace window after crossing the dismiss line / after opening
const SHEET_ENTRY_MS = 320; // matches the mobile sheet-in animation in app.css

type SheetDrag = {
    pointerId: number;
    startY: number;
    fromHandle: boolean;
    dragging: boolean;
    crossedAt: number | null;
    samples: { y: number; t: number }[];
};

/** Bottom sheet on phones, centered card on wider screens; stays mounted while it plays its exit. */
export function Sheet({
    open,
    onClose,
    label,
    children,
}: {
    open: boolean;
    onClose: () => void;
    label: string;
    children: ReactNode;
}) {
    const [mounted, setMounted] = useState(open);
    const panel = useRef<HTMLDivElement>(null);
    const backdrop = useRef<HTMLButtonElement>(null);
    const drag = useRef<SheetDrag | null>(null);
    const entered = useRef(false);
    const openedAt = useRef(performance.now());
    const dragCleanup = useRef<number | null>(null);

    useEffect(() => {
        if (open) {
            setMounted(true);
            return;
        }
        const timer = setTimeout(() => setMounted(false), 200);
        return () => clearTimeout(timer);
    }, [open]);

    // Drag styles are written straight to the DOM so the sheet tracks the
    // finger 1:1 without re-rendering the panel contents on every move.
    const clearDragStyles = () => {
        const p = panel.current;
        if (p) {
            p.style.transform = '';
            p.style.transition = '';
            p.style.animation = '';
            p.style.touchAction = '';
            p.style.userSelect = '';
        }
        const b = backdrop.current;
        if (b) {
            b.style.opacity = '';
            b.style.transition = '';
        }
    };

    useEffect(() => {
        if (!open) return;
        openedAt.current = performance.now();
        entered.current = false;
        drag.current = null;
        if (dragCleanup.current !== null) clearTimeout(dragCleanup.current);
        dragCleanup.current = null;
        clearDragStyles();
        const enteredTimer = setTimeout(() => {
            entered.current = true;
        }, SHEET_ENTRY_MS + 20);
        return () => {
            clearTimeout(enteredTimer);
            if (dragCleanup.current !== null) clearTimeout(dragCleanup.current);
            dragCleanup.current = null;
        };
    }, [open]);

    const applyDragStyles = (dy: number) => {
        const p = panel.current;
        if (!p) return;
        const clamped = Math.min(dy, p.offsetHeight || dy);
        // The entry animation fills forwards, so it would override the
        // inline transform; switching it off hands transform to the finger.
        p.style.animation = 'none';
        p.style.transition = 'none';
        p.style.userSelect = 'none';
        p.style.transform = `translateY(${clamped}px)`;
        const b = backdrop.current;
        if (b) {
            b.style.transition = 'none';
            b.style.opacity = String(Math.max(0.35, 1 - clamped / 400));
        }
    };

    const snapBackDrag = () => {
        const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
        const p = panel.current;
        if (p) {
            p.style.touchAction = '';
            p.style.transition = reduced ? 'none' : 'transform 220ms cubic-bezier(0.32, 0.72, 0, 1)';
            p.style.transform = 'translateY(0px)';
        }
        const b = backdrop.current;
        if (b) {
            b.style.transition = reduced ? 'none' : 'opacity 200ms ease-out';
            b.style.opacity = '1';
        }
        if (dragCleanup.current !== null) clearTimeout(dragCleanup.current);
        dragCleanup.current = window.setTimeout(clearDragStyles, reduced ? 0 : 240);
    };

    const dismissDrag = () => {
        const p = panel.current;
        if (p) {
            // Keep the inline translate: the exit animation starts from it.
            // Clear the rest so the sheet-out class can animate.
            p.style.animation = '';
            p.style.transition = '';
            p.style.touchAction = '';
            p.style.userSelect = '';
        }
        const b = backdrop.current;
        if (b) {
            // Keep the faded inline opacity: fade-out starts from it.
            b.style.transition = '';
        }
        onClose();
    };

    const onBackdropClick = () => {
        if (!open) return;
        // Coyote grace for the entry transition: a tap landing in the first
        // 150ms is the tail of the tap that opened the sheet, not intent to
        // dismiss, so it does not close the sheet.
        if (performance.now() - openedAt.current < SHEET_COYOTE_MS) return;
        onClose();
    };

    const onPanelPointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
        if (!open || !entered.current || drag.current) return;
        if (event.pointerType === 'mouse' && event.button !== 0) return;
        if (window.matchMedia('(min-width: 640px)').matches) return;
        const p = panel.current;
        if (!p) return;
        const target = event.target as HTMLElement;
        const fromHandle = target.closest('[data-sheet-handle]') !== null;
        if (!fromHandle && target.closest('button, a[href], input, textarea, select, [contenteditable="true"]')) {
            return;
        }
        if (!fromHandle && p.scrollTop > 0) return;
        if (dragCleanup.current !== null) {
            clearTimeout(dragCleanup.current);
            dragCleanup.current = null;
        }
        drag.current = {
            pointerId: event.pointerId,
            startY: event.clientY,
            fromHandle,
            dragging: false,
            crossedAt: null,
            samples: [{ y: event.clientY, t: performance.now() }],
        };
        try {
            p.setPointerCapture(event.pointerId);
        } catch {
            // Capture is a nicety; moves outside the panel just end the drag.
        }
        // The handle never scrolls (touch-none). From the body at
        // scrollTop 0, take over the gesture so the browser does not
        // claim the downward pan; upward moves scroll manually below.
        if (!fromHandle) p.style.touchAction = 'none';
    };

    const onPanelPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
        const d = drag.current;
        const p = panel.current;
        if (!d || !p || d.pointerId !== event.pointerId) return;
        const dy = event.clientY - d.startY;
        const now = performance.now();
        d.samples.push({ y: event.clientY, t: now });
        d.samples = d.samples.filter((s) => now - s.t <= 150);
        if (!d.fromHandle && !d.dragging) {
            if (dy > 8) {
                d.dragging = true;
            } else if (dy < 0) {
                // Scrolling up from the top is content scroll, not a drag.
                p.scrollTop = Math.max(0, -dy);
                return;
            } else {
                return;
            }
        }
        d.dragging = true;
        const clamped = Math.max(0, dy);
        applyDragStyles(clamped);
        if (clamped >= SHEET_DRAG_DISMISS_DISTANCE) d.crossedAt = now;
    };

    const endPanelDrag = (event: ReactPointerEvent<HTMLDivElement>, cancelled: boolean) => {
        const d = drag.current;
        const p = panel.current;
        if (!d || !p || d.pointerId !== event.pointerId) return;
        drag.current = null;
        if (p.hasPointerCapture(event.pointerId)) p.releasePointerCapture(event.pointerId);
        p.style.touchAction = '';
        if (cancelled || !d.dragging) {
            if (d.dragging) snapBackDrag();
            return;
        }
        const now = performance.now();
        const dy = Math.max(0, event.clientY - d.startY);
        const points = [...d.samples, { y: event.clientY, t: now }];
        let from = points[0];
        for (const point of points) {
            if (point.t >= now - 100) {
                from = point;
                break;
            }
        }
        const dt = now - from.t;
        const velocity = dt > 0 ? (event.clientY - from.y) / dt : 0;
        // Coyote time: crossing the dismiss line records intent for 150ms,
        // so a finger that dips back into the near-threshold band before a
        // slightly late release still dismisses. A swipe aborted earlier
        // than the window, or released below the band, springs back.
        const crossedRecently = d.crossedAt !== null && now - d.crossedAt <= SHEET_COYOTE_MS;
        const dismiss =
            dy >= SHEET_DRAG_DISMISS_DISTANCE ||
            (velocity >= SHEET_DRAG_VELOCITY && dy >= 24) ||
            (crossedRecently && dy >= SHEET_DRAG_DISMISS_DISTANCE - 40);
        if (dismiss) dismissDrag();
        else snapBackDrag();
    };

    useEffect(() => {
        if (!open || !mounted) return;
        const trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
        panel.current?.focus();
        // Keep Tab inside the sheet, wrapping at either end.
        const onKey = (event: KeyboardEvent) => {
            if (event.key === 'Escape') onClose();
            if (event.key !== 'Tab' || !panel.current) return;
            const items = panel.current.querySelectorAll<HTMLElement>(
                'a[href], button:not([disabled]), input:not([disabled]), textarea:not([disabled]), select:not([disabled])',
            );
            if (items.length === 0) return;
            const first = items[0];
            const last = items[items.length - 1];
            const active = document.activeElement;
            if (event.shiftKey && (active === first || active === panel.current || !panel.current.contains(active))) {
                event.preventDefault();
                last.focus();
            } else if (!event.shiftKey && (active === last || !panel.current.contains(active))) {
                event.preventDefault();
                first.focus();
            }
        };
        const overflow = document.body.style.overflow;
        document.body.style.overflow = 'hidden';
        window.addEventListener('keydown', onKey);
        return () => {
            document.body.style.overflow = overflow;
            window.removeEventListener('keydown', onKey);
            trigger?.focus();
        };
    }, [open, mounted, onClose]);

    if (!mounted) return null;
    return (
        <div
            className="fixed inset-0 z-40 flex items-end justify-center sm:items-center sm:p-6"
            role="dialog"
            aria-modal="true"
            aria-label={label}
        >
            <button
                ref={backdrop}
                type="button"
                aria-label="Cerrar"
                tabIndex={-1}
                onClick={onBackdropClick}
                className={`absolute inset-0 cursor-default bg-black/60 ${open ? 'sheet-fade-in' : 'sheet-fade-out'}`}
            />
            <div
                ref={panel}
                tabIndex={-1}
                onPointerDown={onPanelPointerDown}
                onPointerMove={onPanelPointerMove}
                onPointerUp={(event) => endPanelDrag(event, false)}
                onPointerCancel={(event) => endPanelDrag(event, true)}
                onAnimationEnd={(event) => {
                    if (event.target === panel.current) entered.current = true;
                }}
                className={`relative max-h-[88dvh] w-full touch-pan-y overflow-y-auto overscroll-contain rounded-t-2xl bg-neutral-900 pb-[env(safe-area-inset-bottom)] shadow-[inset_0_1px_0_rgb(255_255_255/0.08),0_-12px_40px_rgb(0_0_0/0.4)] outline-none sm:max-w-lg sm:rounded-2xl ${
                    open ? 'sheet-in' : 'sheet-out'
                }`}
            >
                <div data-sheet-handle className="touch-none pt-2 pb-1.5 sm:hidden" aria-hidden>
                    <span className="mx-auto block h-1 w-10 rounded-full bg-neutral-600/50" />
                </div>
                {children}
            </div>
        </div>
    );
}

export function WhatsAppIcon({ className = 'size-4' }: { className?: string }) {
    return (
        <svg viewBox="0 0 24 24" fill="currentColor" className={className} aria-hidden>
            <path d="M17.47 14.38c-.3-.15-1.75-.86-2.02-.96-.27-.1-.47-.15-.67.15-.2.3-.77.96-.94 1.16-.17.2-.35.22-.64.07-.3-.15-1.25-.46-2.38-1.47-.88-.79-1.47-1.76-1.65-2.06-.17-.3-.02-.46.13-.6.13-.14.3-.35.45-.52.15-.17.2-.3.3-.5.1-.2.05-.37-.03-.52-.07-.15-.67-1.6-.92-2.2-.24-.58-.49-.5-.67-.5h-.57c-.2 0-.52.07-.8.37-.27.3-1.04 1.02-1.04 2.48s1.07 2.88 1.21 3.08c.15.2 2.1 3.2 5.08 4.49.71.3 1.27.49 1.7.63.71.22 1.36.19 1.87.12.57-.09 1.75-.72 2-1.41.25-.7.25-1.29.17-1.41-.07-.13-.27-.2-.57-.35M12.05 21.5h-.01a9.4 9.4 0 0 1-4.8-1.32l-.34-.2-3.56.93.95-3.47-.22-.36a9.39 9.39 0 0 1-1.44-5.01c0-5.2 4.23-9.42 9.43-9.42a9.37 9.37 0 0 1 6.66 2.76 9.36 9.36 0 0 1 2.76 6.67c0 5.2-4.23 9.42-9.43 9.42m8.02-17.45A11.27 11.27 0 0 0 12.05.73C5.8.73.7 5.82.7 12.08c0 2 .52 3.95 1.52 5.67L.6 23.27l5.65-1.48a11.3 11.3 0 0 0 5.4 1.38h.01c6.25 0 11.34-5.09 11.35-11.35 0-3.03-1.18-5.88-3.33-8.02" />
        </svg>
    );
}

export type Logo = { url: string; width: number; height: number };

/** The company in the catalog header: its logo, or its initials until it uploads one. */
export function CompanyMark({
    name,
    logo,
    square = false,
}: {
    name: string;
    logo?: Logo | null;
    /** In a list: every mark takes the same square, so the names line up. */
    square?: boolean;
}) {
    if (logo) {
        // The name is right beside it, so the logo itself stays silent.
        return (
            <img
                src={logo.url}
                width={logo.width}
                height={logo.height}
                alt=""
                className={
                    square
                        ? 'gloss-raised size-12 shrink-0 rounded-xl object-contain p-px'
                        : 'h-auto max-h-10 w-auto max-w-28 shrink-0 rounded-md'
                }
            />
        );
    }
    const initials = name
        .split(/\s+/)
        .filter(Boolean)
        .slice(0, 2)
        .map((word) => word[0]?.toUpperCase())
        .join('');
    return (
        <span
            className={`gloss-raised grid shrink-0 place-items-center font-semibold text-white ${
                square ? 'size-12 rounded-xl text-base' : 'size-9 rounded-lg text-xs'
            }`}
        >
            {initials}
        </span>
    );
}
