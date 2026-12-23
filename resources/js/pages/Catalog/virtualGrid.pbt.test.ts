import { gen, property } from '@anomaly/tear/pbt';
import { propTest } from '@anomaly/tear/pbt/vitest';
import { expect } from 'vitest';
import { columnsForWidth, computeGridWindow, computeScrollRow } from './virtualGrid';

propTest(
    'computeGridWindow preserves bounds, column alignment, scroll height, and viewport coverage',
    property(
        gen.record({
            totalItems: gen.int({ min: 0, max: 60 }),
            columns: gen.int({ min: 1, max: 6 }),
            rowHeight: gen.int({ min: 1, max: 400 }),
            gap: gen.int({ min: 0, max: 32 }),
            scrollRow: gen.int({ min: -5, max: 40 }),
            viewportHeight: gen.int({ min: 1, max: 1200 }),
            overscanRows: gen.int({ min: 0, max: 5 }),
        }),
        (input, cx) => {
            const win = computeGridWindow(input);

            if (input.totalItems === 0) {
                cx.collect('empty');
                expect(win).toEqual({ startIndex: 0, endIndex: 0, paddingTop: 0, paddingBottom: 0 });
                return;
            }

            const totalRows = Math.ceil(input.totalItems / input.columns);
            const stride = Math.max(1, input.rowHeight + input.gap);
            const startRow = Math.floor(win.startIndex / input.columns);
            const endRow = Math.ceil(win.endIndex / input.columns);

            cx.collect(win.paddingTop === 0 && win.paddingBottom === 0 ? 'full-window' : 'virtualized');

            // Bounds and column alignment.
            expect(win.startIndex).toBeGreaterThanOrEqual(0);
            expect(win.endIndex).toBeGreaterThanOrEqual(win.startIndex);
            expect(win.endIndex).toBeLessThanOrEqual(input.totalItems);
            expect(win.startIndex % input.columns).toBe(0);
            expect(win.paddingTop).toBeGreaterThanOrEqual(0);
            expect(win.paddingBottom).toBeGreaterThanOrEqual(0);

            // Exact total virtual height preserved so scrollbars never jump.
            expect(win.paddingTop + (endRow - startRow) * stride + win.paddingBottom).toBe(totalRows * stride);

            // Clamped scrollRow is always inside the rendered window.
            const clampedScrollRow = Math.max(0, Math.min(input.scrollRow, totalRows - 1));
            expect(startRow).toBeLessThanOrEqual(clampedScrollRow);
            expect(endRow).toBeGreaterThan(clampedScrollRow);
        },
    ),
);

propTest(
    'columnsForWidth and computeScrollRow are monotonic and non-negative',
    property(
        gen.int({ min: 0, max: 2000 }),
        gen.int({ min: 0, max: 2000 }),
        gen.int({ min: -200, max: 2000 }),
        gen.int({ min: 0, max: 500 }),
        gen.int({ min: 1, max: 300 }),
        gen.int({ min: 0, max: 24 }),
        (w1, w2, scrollY, listTop, rowHeight, gap) => {
            const [loW, hiW] = w1 <= w2 ? [w1, w2] : [w2, w1];
            expect(columnsForWidth(loW)).toBeLessThanOrEqual(columnsForWidth(hiW));
            expect([2, 3, 4]).toContain(columnsForWidth(loW));

            const rowA = computeScrollRow(scrollY, listTop, rowHeight, gap);
            const rowB = computeScrollRow(scrollY + rowHeight + gap, listTop, rowHeight, gap);
            expect(rowA).toBeGreaterThanOrEqual(0);
            expect(rowB).toBeGreaterThanOrEqual(rowA);
        },
    ),
);
