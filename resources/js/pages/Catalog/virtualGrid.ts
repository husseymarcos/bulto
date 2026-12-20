// Row-window math for the buyer catalog product grid (/c/{token}).
//
// Keeps the responsive CSS grid (<ul class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4">)
// intact while only mounting the rows inside the viewport plus overscan.
// Padding on the <ul> preserves exact scroll height and column alignment because
// startIndex is always a multiple of columns.

export type GridWindow = {
    startIndex: number;
    endIndex: number;
    paddingTop: number;
    paddingBottom: number;
};

export const DEFAULT_ROW_HEIGHT = 320;
export const DEFAULT_GRID_GAP = 12;
export const DEFAULT_VIEWPORT_HEIGHT = 900;
export const DEFAULT_OVERSCAN_ROWS = 3;

export function columnsForWidth(width: number): number {
    if (width >= 1024) return 4;
    if (width >= 640) return 3;
    return 2;
}

export function computeScrollRow(scrollY: number, listTop: number, rowHeight: number, gap: number): number {
    const stride = Math.max(1, rowHeight + gap);
    return Math.floor(Math.max(0, scrollY - listTop) / stride);
}

export function computeGridWindow({
    totalItems,
    columns,
    rowHeight,
    gap,
    scrollRow,
    viewportHeight,
    overscanRows = DEFAULT_OVERSCAN_ROWS,
}: {
    totalItems: number;
    columns: number;
    rowHeight: number;
    gap: number;
    scrollRow: number;
    viewportHeight: number;
    overscanRows?: number;
}): GridWindow {
    if (totalItems <= 0) {
        return { startIndex: 0, endIndex: 0, paddingTop: 0, paddingBottom: 0 };
    }
    const cols = Math.max(1, columns);
    const totalRows = Math.ceil(totalItems / cols);
    const stride = Math.max(1, rowHeight + gap);
    const visibleRows = Math.max(1, Math.ceil(viewportHeight / stride) + 1);
    const windowRows = visibleRows + overscanRows * 2;

    if (totalRows <= windowRows) {
        return { startIndex: 0, endIndex: totalItems, paddingTop: 0, paddingBottom: 0 };
    }

    const maxStart = Math.max(0, totalRows - windowRows);
    const startRow = Math.max(0, Math.min(scrollRow - overscanRows, maxStart));
    const endRow = Math.min(totalRows, startRow + windowRows);

    return {
        startIndex: startRow * cols,
        endIndex: Math.min(totalItems, endRow * cols),
        paddingTop: startRow * stride,
        paddingBottom: (totalRows - endRow) * stride,
    };
}
