import { describe, expect, it } from 'vitest';
import { columnsForWidth, computeGridWindow, computeScrollRow } from './virtualGrid';

describe('columnsForWidth', () => {
    it('matches Tailwind responsive breakpoints (2 / sm:3 / lg:4)', () => {
        expect(columnsForWidth(375)).toBe(2);
        expect(columnsForWidth(639)).toBe(2);
        expect(columnsForWidth(640)).toBe(3);
        expect(columnsForWidth(1023)).toBe(3);
        expect(columnsForWidth(1024)).toBe(4);
        expect(columnsForWidth(1440)).toBe(4);
    });
});

describe('computeScrollRow', () => {
    it('clamps above the list to row 0 and steps by rowHeight + gap', () => {
        expect(computeScrollRow(0, 160, 320, 12)).toBe(0);
        expect(computeScrollRow(159, 160, 320, 12)).toBe(0);
        expect(computeScrollRow(160, 160, 320, 12)).toBe(0);
        expect(computeScrollRow(491, 160, 320, 12)).toBe(0);
        expect(computeScrollRow(492, 160, 320, 12)).toBe(1);
        expect(computeScrollRow(160 + 332 * 50, 160, 320, 12)).toBe(50);
    });
});

describe('computeGridWindow', () => {
    it('returns an empty window for empty catalogs', () => {
        expect(
            computeGridWindow({
                totalItems: 0,
                columns: 4,
                rowHeight: 320,
                gap: 12,
                scrollRow: 0,
                viewportHeight: 900,
            }),
        ).toEqual({ startIndex: 0, endIndex: 0, paddingTop: 0, paddingBottom: 0 });
    });

    it('renders all items with zero padding for small catalogs', () => {
        const win = computeGridWindow({
            totalItems: 20,
            columns: 4,
            rowHeight: 320,
            gap: 12,
            scrollRow: 0,
            viewportHeight: 900,
        });
        expect(win).toEqual({ startIndex: 0, endIndex: 20, paddingTop: 0, paddingBottom: 0 });
    });

    it('bounds mounted cards for a 10,000-product catalog and preserves total height', () => {
        const stride = 320 + 12;
        const totalItems = 10000;
        const columns = 4;
        const totalRows = totalItems / columns;

        const topWin = computeGridWindow({
            totalItems,
            columns,
            rowHeight: 320,
            gap: 12,
            scrollRow: 0,
            viewportHeight: 900,
            overscanRows: 3,
        });
        expect(topWin.startIndex).toBe(0);
        expect(topWin.endIndex).toBe(40); // 10 rows * 4 cols
        expect(topWin.paddingTop).toBe(0);
        expect(topWin.paddingBottom).toBe((totalRows - 10) * stride);

        const midWin = computeGridWindow({
            totalItems,
            columns,
            rowHeight: 320,
            gap: 12,
            scrollRow: 1000,
            viewportHeight: 900,
            overscanRows: 3,
        });
        expect(midWin.startIndex % columns).toBe(0);
        expect(midWin.endIndex - midWin.startIndex).toBe(40);
        expect(midWin.paddingTop).toBe(997 * stride);
        expect(midWin.paddingBottom).toBe((totalRows - 1007) * stride);
        expect(midWin.paddingTop + 10 * stride + midWin.paddingBottom).toBe(totalRows * stride);
    });

    it('clamps cleanly when visible list shrinks after filtering from a deep scroll position', () => {
        const win = computeGridWindow({
            totalItems: 7,
            columns: 4,
            rowHeight: 320,
            gap: 12,
            scrollRow: 500,
            viewportHeight: 900,
        });
        expect(win).toEqual({ startIndex: 0, endIndex: 7, paddingTop: 0, paddingBottom: 0 });
    });
});
