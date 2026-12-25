import {
    cloneElement,
    useEffect,
    useId,
    useLayoutEffect,
    useRef,
    useState,
    type FocusEvent,
    type ReactElement,
    type ReactNode,
} from 'react';
import { createPortal } from 'react-dom';

type Side = 'top' | 'right' | 'bottom' | 'left';

const GAP = 10;
const MARGIN = 8;

// The bubble only renders after user interaction, so measuring in a layout
// effect is client-only in practice; the fallback keeps SSR warning-free.
export const useIsoLayoutEffect = typeof window !== 'undefined' ? useLayoutEffect : useEffect;

function clamp(value: number, min: number, max: number) {
    return Math.min(Math.max(value, min), Math.max(min, max));
}

export function Tooltip({
    content,
    side = 'top',
    delay = 300,
    className,
    children,
}: {
    content?: ReactNode;
    side?: Side;
    delay?: number;
    /** Replaces the default inline-flex wrapper; the caller owns display/sizing. */
    className?: string;
    children: ReactElement<{ 'aria-describedby'?: string }>;
}) {
    const id = useId();
    const triggerRef = useRef<HTMLSpanElement>(null);
    const bubbleRef = useRef<HTMLDivElement>(null);
    const timer = useRef<number | null>(null);
    const [open, setOpen] = useState(false);
    const [placed, setPlaced] = useState<{
        side: Side;
        top: number;
        left: number;
        arrowLeft?: number;
        arrowTop?: number;
    } | null>(null);

    const clearTimer = () => {
        if (timer.current !== null) {
            window.clearTimeout(timer.current);
            timer.current = null;
        }
    };
    const showSoon = () => {
        clearTimer();
        timer.current = window.setTimeout(() => setOpen(true), delay);
    };
    const showNow = () => {
        clearTimer();
        setOpen(true);
    };
    const hide = () => {
        clearTimer();
        setOpen(false);
        setPlaced(null);
    };

    useEffect(() => clearTimer, []);

    useIsoLayoutEffect(() => {
        if (!open || !triggerRef.current || !bubbleRef.current) return;
        const rect = triggerRef.current.getBoundingClientRect();
        const tipW = bubbleRef.current.offsetWidth;
        const tipH = bubbleRef.current.offsetHeight;
        const vw = window.innerWidth;
        const vh = window.innerHeight;
        let resolved = side;
        if (resolved === 'top' && rect.top - tipH - GAP < MARGIN) resolved = 'bottom';
        if (resolved === 'bottom' && rect.bottom + GAP + tipH > vh - MARGIN) resolved = 'top';
        if (resolved === 'right' && rect.right + GAP + tipW > vw - MARGIN) resolved = 'left';
        if (resolved === 'left' && rect.left - GAP - tipW < MARGIN) resolved = 'right';
        const cx = rect.left + rect.width / 2;
        const cy = rect.top + rect.height / 2;
        let top: number;
        let left: number;
        if (resolved === 'top' || resolved === 'bottom') {
            top = resolved === 'top' ? rect.top - GAP - tipH : rect.bottom + GAP;
            left = clamp(cx - tipW / 2, MARGIN, vw - MARGIN - tipW);
        } else {
            left = resolved === 'right' ? rect.right + GAP : rect.left - GAP - tipW;
            top = clamp(cy - tipH / 2, MARGIN, vh - MARGIN - tipH);
        }
        top = clamp(top, MARGIN, vh - MARGIN - tipH);
        left = clamp(left, MARGIN, vw - MARGIN - tipW);
        setPlaced({
            side: resolved,
            top,
            left,
            arrowLeft: resolved === 'top' || resolved === 'bottom' ? clamp(cx - left, 12, tipW - 12) : undefined,
            arrowTop: resolved === 'left' || resolved === 'right' ? clamp(cy - top, 12, tipH - 12) : undefined,
        });
    }, [open, content, side]);

    useEffect(() => {
        if (!open) return;
        const close = () => {
            setOpen(false);
            setPlaced(null);
        };
        const onKey = (event: KeyboardEvent) => {
            if (event.key === 'Escape') close();
        };
        document.addEventListener('keydown', onKey);
        window.addEventListener('scroll', close, true);
        window.addEventListener('resize', close);
        return () => {
            document.removeEventListener('keydown', onKey);
            window.removeEventListener('scroll', close, true);
            window.removeEventListener('resize', close);
        };
    }, [open]);

    if (content === undefined || content === null || content === '') {
        return children;
    }

    const onBlur = (event: FocusEvent<HTMLSpanElement>) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) hide();
    };

    const existing = (children.props as { 'aria-describedby'?: string })['aria-describedby'];
    const describedBy = open ? [existing, id].filter(Boolean).join(' ') : existing;
    const trigger = cloneElement(children, { 'aria-describedby': describedBy });

    const arrowStyle =
        placed?.side === 'bottom'
            ? { top: -5, left: (placed.arrowLeft ?? 12) - 4 }
            : placed?.side === 'right'
              ? { left: -5, top: (placed.arrowTop ?? 12) - 4 }
              : placed?.side === 'left'
                ? { right: -5, top: (placed.arrowTop ?? 12) - 4 }
                : { bottom: -5, left: (placed?.arrowLeft ?? 12) - 4 };

    return (
        <span
            ref={triggerRef}
            className={className ?? 'inline-flex'}
            onMouseEnter={showSoon}
            onMouseLeave={hide}
            onFocus={showNow}
            onBlur={onBlur}
        >
            {trigger}
            {open &&
                createPortal(
                    <div
                        ref={bubbleRef}
                        role="tooltip"
                        id={id}
                        className={`gloss-raised tooltip-in pointer-events-none fixed z-[100] max-w-60 rounded-lg px-2.5 py-1.5 text-xs leading-snug font-medium text-neutral-100 ${
                            placed ? '' : 'invisible'
                        }`}
                        style={placed ? { top: placed.top, left: placed.left } : { top: -9999, left: -9999 }}
                    >
                        <span aria-hidden className="gloss-raised absolute size-2 rotate-45" style={arrowStyle} />
                        {content}
                    </div>,
                    document.body,
                )}
        </span>
    );
}
