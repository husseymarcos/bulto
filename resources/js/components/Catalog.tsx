import { Minus, Package, Plus, X } from 'lucide-react';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { formatMoney } from '../lib/money';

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
 */
export function ProductImage({
    src,
    className = '',
    surface = 'gloss',
    placeholderLabel,
}: {
    src: string | null;
    className?: string;
    surface?: 'gloss' | 'inset';
    placeholderLabel?: string;
}) {
    return (
        <div
            className={`${surface === 'inset' ? 'gloss-inset' : 'gloss'} relative grid place-items-center overflow-hidden ${className}`}
        >
            {src ? (
                <img src={src} alt="" loading="lazy" className="absolute inset-0 size-full object-cover" />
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
 * when `onSelect` is given (a button); otherwise a static preview.
 * `priceCents` omitted hides the price block (the editor preview, whose
 * prices live in price lists); `null` renders "A cotizar".
 */
export function BuyerProductCard({
    name,
    stockStatus,
    thumbUrl,
    tierLabels,
    priceCents,
    currency = 'ARS',
    inCart = 0,
    onSelect,
    nameFallback,
    tiersFallback,
}: {
    name: string;
    stockStatus: string;
    thumbUrl: string | null;
    tierLabels: string[];
    priceCents?: string | number | null;
    currency?: string;
    inCart?: number;
    onSelect?: () => void;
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
            <span className="grid gap-1 px-1 pb-1">
                <span
                    className={`line-clamp-2 min-h-10 text-sm leading-5 font-medium ${nameMissing ? 'text-neutral-500' : 'text-white'}`}
                >
                    {displayName}
                </span>
                {priceCents !== undefined &&
                    (priceCents !== null ? (
                        <>
                            <span className="text-xs text-neutral-500">desde</span>
                            <span className="-mt-1 flex items-baseline gap-1.5">
                                <span className="text-base font-semibold text-white tabular-nums">
                                    {formatMoney(priceCents, currency)}
                                </span>
                                <span className="text-xs text-neutral-500">c/u</span>
                            </span>
                        </>
                    ) : (
                        <span className="text-sm font-medium text-neutral-300">A cotizar</span>
                    ))}
                <span className="text-xs text-neutral-500">{tiersText}</span>
            </span>
        </>
    );
    if (onSelect) {
        return (
            <button
                type="button"
                onClick={onSelect}
                className={`gloss group grid h-full w-full cursor-pointer content-start gap-2.5 rounded-xl p-2 text-left transition-transform duration-150 ease-out active:scale-[0.98] ${focus}`}
            >
                {body}
            </button>
        );
    }
    return <div className="gloss grid content-start gap-2.5 rounded-xl p-2">{body}</div>;
}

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
    size?: 'md' | 'sm';
    onChange: (packs: number) => void;
}) {
    const height = size === 'sm' ? 'h-8' : 'h-9';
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
            </button>
        );
    }
    const step = `grid h-full ${size === 'sm' ? 'w-8' : 'w-9'} cursor-pointer place-items-center rounded-md text-neutral-300 transition-colors hover:bg-white/5 hover:text-white active:scale-[0.94] ${focus}`;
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
                className="min-w-8 text-center font-mono text-sm text-white tabular-nums"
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

    useEffect(() => {
        if (open) {
            setMounted(true);
            return;
        }
        const timer = setTimeout(() => setMounted(false), 200);
        return () => clearTimeout(timer);
    }, [open]);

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
                type="button"
                aria-label="Cerrar"
                tabIndex={-1}
                onClick={onClose}
                className={`absolute inset-0 cursor-default bg-black/60 ${open ? 'sheet-fade-in' : 'sheet-fade-out'}`}
            />
            <div
                ref={panel}
                tabIndex={-1}
                className={`relative max-h-[88dvh] w-full overflow-y-auto overscroll-contain rounded-t-2xl bg-neutral-900 pb-[env(safe-area-inset-bottom)] shadow-[inset_0_1px_0_rgb(255_255_255/0.08),0_-12px_40px_rgb(0_0_0/0.4)] outline-none sm:max-w-lg sm:rounded-2xl ${
                    open ? 'sheet-in' : 'sheet-out'
                }`}
            >
                <span className="mx-auto mt-2 block h-1 w-10 rounded-full bg-neutral-600/50 sm:hidden" aria-hidden />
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
