import { gen, property } from '@anomaly/tear/pbt';
import { propTest } from '@anomaly/tear/pbt/vitest';
import { expect } from 'vitest';
import { matchPhotos } from './photoMatch';
import { normalize, search, searchText, searchWords } from './search';

const tokenWordGen = gen.constantFrom(
    'caja',
    'cajas',
    'foco',
    'focos',
    'jabón',
    'jabon',
    'limpieza',
    'ferretería',
    'bulto',
    'sku1',
    'sku2',
    'tapa',
    'dura',
    'azul',
);

const productGen = gen.record({
    id: gen.int({ min: 1, max: 50 }),
    sku: gen.constantFrom('FOC-001', 'FOC-002', 'JAB-10', 'CUA-84', 'SKU-1', 'SKU-2'),
    name: gen.array(tokenWordGen, { minLength: 1, maxLength: 3 }).map((ws) => ws.join(' ')),
    description: gen.option(gen.array(tokenWordGen, { minLength: 1, maxLength: 3 }).map((ws) => ws.join(' '))),
    category: gen.constantFrom('Ferretería', 'Limpieza', 'Bazar', 'Librería'),
});

propTest(
    'normalize is idempotent and search ranks title/SKU matches before description matches regardless of word order',
    property(
        gen.array(productGen, { minLength: 0, maxLength: 10 }),
        gen.array(tokenWordGen, { minLength: 0, maxLength: 3 }),
        (products, queryTokens, cx) => {
            const rawQuery = queryTokens.join('   ');
            expect(normalize(normalize(rawQuery))).toBe(normalize(rawQuery));

            const words = searchWords(rawQuery);
            const textOf = (p: (typeof products)[number]) => searchText(p, p.category);
            const results = search(products, words, textOf);

            if (words.length === 0) {
                cx.collect('empty-query');
                expect(results).toEqual(products);
                return;
            }

            cx.collect(results.length === 0 ? 'no-matches' : 'has-matches');

            // Every returned item matches every word, and all title matches precede related-only matches.
            let seenRelatedOnly = false;
            for (const item of results) {
                const { title, rest } = textOf(item);
                const matchesTitle = words.every((w) => title.includes(w));
                const matchesAll = words.every((w) => title.includes(w) || rest.includes(w));
                expect(matchesAll).toBe(true);
                if (!matchesTitle) {
                    seenRelatedOnly = true;
                } else {
                    expect(seenRelatedOnly).toBe(false);
                }
            }

            // Reversing query word order matches the exact same multiset of products.
            const reversedResults = search(products, searchWords([...queryTokens].reverse().join(' ')), textOf);
            expect(reversedResults).toEqual(results);
        },
    ),
);

propTest(
    'matchPhotos partitions every file into matched/repeated/unmatched without double-assigning any product',
    property(
        gen.array(gen.constantFrom('FOC-001', 'FOC 001', 'JAB-10', 'CUA-84', 'LÁM-02', 'LAM-02'), {
            minLength: 0,
            maxLength: 6,
        }),
        gen.array(
            gen.record({
                stem: gen.constantFrom('foc-001', 'FOC 001', 'FOC-001 (2)', 'jab_10', 'lam-02', 'unknown'),
                ext: gen.constantFrom('.jpg', '.JPG', '.png', '.webp'),
            }),
            { minLength: 0, maxLength: 10 },
        ),
        (skus, rawFiles, cx) => {
            const products = skus.map((sku, i) => ({ id: i + 1, sku }));
            const files = rawFiles.map((f, i) => ({ id: i + 1, name: `${f.stem}${f.ext}` }));

            const { matched, repeated, unmatched } = matchPhotos(files, products);
            cx.collect(matched.length > 0 ? 'some-matched' : 'none-matched');

            // Exact partition of input files.
            expect(matched.length + repeated.length + unmatched.length).toBe(files.length);
            const allOutFileIDs = [
                ...matched.map((m) => m.file.id),
                ...repeated.map((f) => f.id),
                ...unmatched.map((f) => f.id),
            ].sort((a, b) => a - b);
            expect(allOutFileIDs).toEqual(files.map((f) => f.id));

            // Each product is matched at most once.
            const matchedProductIDs = new Set(matched.map((m) => m.product.id));
            expect(matchedProductIDs.size).toBe(matched.length);
        },
    ),
);
