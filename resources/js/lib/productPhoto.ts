// The widths productimages/optimize.go makes of every photo, largest last.
const widths = [160, 400, 800];
const largest = `-w${widths.at(-1)}.webp`;

/**
 * The sizes a browser can choose from for a product photo, so a phone does not
 * download 800px for a row. Undefined for a photo that has only one: an
 * original, a preview, or a thumbnail older than these widths.
 */
export function photoSrcSet(src: string | null | undefined): string | undefined {
    if (!src?.endsWith(largest)) return undefined;
    const base = src.slice(0, -largest.length);
    return widths.map((width) => `${base}-w${width}.webp ${width}w`).join(', ');
}

/** `auto` measures a lazy image where the browser can; the rest is for those that cannot. */
export const cardSizes = 'auto, (min-width: 1024px) 18rem, (min-width: 640px) 33vw, 50vw';
