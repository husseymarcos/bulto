import { useEffect, useMemo, useRef, useState } from 'react';
import {
    DEFAULT_GRID_GAP,
    DEFAULT_ROW_HEIGHT,
    DEFAULT_VIEWPORT_HEIGHT,
    columnsForWidth,
    computeGridWindow,
    computeScrollRow,
} from './virtualGrid';

/**
 * The items of a responsive grid that are on screen or near it. Put listRef on
 * the grid's list and padding on its style: together they keep the scroll
 * height of the whole list.
 */
export function useVisibleRows<T>(items: T[], enabled: boolean) {
    const listRef = useRef<HTMLUListElement>(null);
    const listTopRef = useRef(0);
    const [gridMetrics, setGridMetrics] = useState(() => ({
        columns: typeof window === 'undefined' ? 4 : columnsForWidth(window.innerWidth),
        rowHeight: DEFAULT_ROW_HEIGHT,
        gap: DEFAULT_GRID_GAP,
        viewportHeight: typeof window === 'undefined' ? DEFAULT_VIEWPORT_HEIGHT : window.innerHeight,
    }));
    const metricsRef = useRef(gridMetrics);
    metricsRef.current = gridMetrics;
    const [scrollRow, setScrollRow] = useState(0);

    const active = enabled && items.length > 0;

    useEffect(() => {
        if (!active) return;
        const el = listRef.current;
        if (!el) return;

        let rafId = 0;

        const updateScrollRow = () => {
            rafId = 0;
            const { rowHeight, gap } = metricsRef.current;
            const nextRow = computeScrollRow(window.scrollY, listTopRef.current, rowHeight, gap);
            setScrollRow((current) => (current === nextRow ? current : nextRow));
        };

        const measure = () => {
            const node = listRef.current;
            if (!node) return;
            const style = window.getComputedStyle(node);
            const trackCount = style.gridTemplateColumns.split(' ').filter(Boolean).length;
            const columns = trackCount > 0 ? trackCount : columnsForWidth(window.innerWidth);
            const parsedGap = Number.parseFloat(style.rowGap);
            const gap = Number.isFinite(parsedGap) && parsedGap >= 0 ? parsedGap : DEFAULT_GRID_GAP;
            const firstCard = node.firstElementChild as HTMLElement | null;
            const measuredHeight = firstCard ? Math.round(firstCard.getBoundingClientRect().height) : 0;
            const rowHeight = measuredHeight > 0 ? measuredHeight : metricsRef.current.rowHeight;
            const viewportHeight = window.innerHeight || DEFAULT_VIEWPORT_HEIGHT;
            listTopRef.current = node.getBoundingClientRect().top + window.scrollY;

            setGridMetrics((current) =>
                current.columns === columns &&
                current.rowHeight === rowHeight &&
                current.gap === gap &&
                current.viewportHeight === viewportHeight
                    ? current
                    : { columns, rowHeight, gap, viewportHeight },
            );
            const nextRow = computeScrollRow(window.scrollY, listTopRef.current, rowHeight, gap);
            setScrollRow((current) => (current === nextRow ? current : nextRow));
        };

        const onScroll = () => {
            if (rafId !== 0) return;
            rafId = window.requestAnimationFrame(updateScrollRow);
        };

        measure();
        const resizeObserver = new ResizeObserver(measure);
        resizeObserver.observe(el);
        window.addEventListener('scroll', onScroll, { passive: true });
        window.addEventListener('resize', measure);

        return () => {
            resizeObserver.disconnect();
            window.removeEventListener('scroll', onScroll);
            window.removeEventListener('resize', measure);
            if (rafId !== 0) window.cancelAnimationFrame(rafId);
        };
    }, [active]);

    const gridWindow = useMemo(
        () =>
            computeGridWindow({
                totalItems: items.length,
                columns: gridMetrics.columns,
                rowHeight: gridMetrics.rowHeight,
                gap: gridMetrics.gap,
                scrollRow,
                viewportHeight: gridMetrics.viewportHeight,
            }),
        [items.length, gridMetrics, scrollRow],
    );

    const visible = useMemo(
        () => items.slice(gridWindow.startIndex, gridWindow.endIndex),
        [items, gridWindow.startIndex, gridWindow.endIndex],
    );
    const { paddingTop, paddingBottom } = gridWindow;
    const padding = paddingTop > 0 || paddingBottom > 0 ? { paddingTop, paddingBottom } : undefined;
    return { listRef, items: visible, padding };
}
