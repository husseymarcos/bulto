import { normalize } from './search';

type Match<F, P> = { file: F; product: P };

export type PhotoIndex<P extends { sku: string }> = {
    find: (name: string) => P | null | undefined;
};

const key = (text: string) => normalize(text).replace(/[^a-z0-9]/g, '');

/**
 * The three lookup maps for a product list. Building them costs one
 * normalization per product per map, so callers that match repeatedly
 * (every file the user picks) build once and reuse, via `matchPhotosWithIndex`.
 */
export function buildPhotoIndex<P extends { sku: string }>(products: P[]): PhotoIndex<P> {
    const bySKU = new Map<string, P | null>();
    for (const product of products) {
        const sku = key(product.sku);
        // Two SKUs that only differ in punctuation: guessing would put a photo on the wrong product.
        if (sku) bySKU.set(sku, bySKU.has(sku) ? null : product);
    }
    // As written first, then whatever the case and accents, then the punctuation. macOS names files in NFD.
    const literal = (text: string) => text.trim().normalize('NFC');
    const exact = new Map(products.map((product) => [literal(product.sku), product]));
    const folded = new Map<string, P | null>();
    for (const product of products) {
        const sku = normalize(product.sku.trim());
        folded.set(sku, folded.has(sku) ? null : product);
    }
    const find = (name: string) =>
        exact.get(literal(name)) ?? folded.get(normalize(name.trim())) ?? bySKU.get(key(name));

    return { find };
}

/**
 * Pairs photos with products by filename: "foc-001.JPG" and "FOC 001 (2).png"
 * are both FOC-001. The first photo of a product wins; the rest are left out.
 */
export function matchPhotosWithIndex<F extends { name: string }, P extends { sku: string }>(
    files: F[],
    index: PhotoIndex<P>,
) {
    const { find } = index;
    const matched: Match<F, P>[] = [];
    const repeated: F[] = [];
    const unmatched: F[] = [];
    const taken = new Set<P>();
    for (const file of files) {
        const name = file.name.replace(/\.[^.]+$/, '');
        const product = find(name) ?? find(name.replace(/\s*\(\d+\)$/, ''));
        if (!product) unmatched.push(file);
        else if (taken.has(product)) repeated.push(file);
        else {
            taken.add(product);
            matched.push({ file, product });
        }
    }
    return { matched, repeated, unmatched };
}

export function matchPhotos<F extends { name: string }, P extends { sku: string }>(files: F[], products: P[]) {
    // No files, no matches: skip building the (per-product) index maps at all.
    if (files.length === 0) return { matched: [], repeated: [], unmatched: [] };
    return matchPhotosWithIndex(files, buildPhotoIndex(products));
}
