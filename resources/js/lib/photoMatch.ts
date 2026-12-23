import { normalize } from './search';

type Match<F, P> = { file: F; product: P };

const key = (text: string) => normalize(text).replace(/[^a-z0-9]/g, '');

/**
 * Pairs photos with products by filename: "foc-001.JPG" and "FOC 001 (2).png"
 * are both FOC-001. The first photo of a product wins; the rest are left out.
 */
export function matchPhotos<F extends { name: string }, P extends { sku: string }>(files: F[], products: P[]) {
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
