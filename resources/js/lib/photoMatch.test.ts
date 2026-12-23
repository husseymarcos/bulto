import { expect, test } from 'vitest';
import { matchPhotos } from './photoMatch';

const products = [{ sku: 'FOC-001' }, { sku: 'A.1' }, { sku: 'A-1' }, { sku: 'Caño 20' }, { sku: 'B1' }, { sku: 'b1' }];
const match = (...names: string[]) => {
    const { matched, repeated, unmatched } = matchPhotos(
        names.map((name) => ({ name })),
        products,
    );
    return {
        matched: matched.map(({ file, product }) => [file.name, product.sku]),
        repeated: repeated.map((file) => file.name),
        unmatched: unmatched.map((file) => file.name),
    };
};

test('matches by SKU whatever the case and punctuation', () => {
    expect(match('foc_001.JPG', 'cano-20.webp', 'IMG_2231.jpg')).toEqual({
        matched: [
            ['foc_001.JPG', 'FOC-001'],
            ['cano-20.webp', 'Caño 20'],
        ],
        repeated: [],
        unmatched: ['IMG_2231.jpg'],
    });
});

test('keeps the first photo of a product and reports its copies', () => {
    expect(match('FOC-001.jpg', 'FOC-001 (2).jpg')).toMatchObject({
        matched: [['FOC-001.jpg', 'FOC-001']],
        repeated: ['FOC-001 (2).jpg'],
    });
});

test('never guesses between SKUs that only differ in punctuation or case', () => {
    expect(match('B1.jpg')).toMatchObject({ matched: [['B1.jpg', 'B1']] });
    expect(match('B-1.jpg')).toMatchObject({ unmatched: ['B-1.jpg'] });
    expect(match('a1.jpg', 'A-1.jpg')).toMatchObject({ matched: [['A-1.jpg', 'A-1']], unmatched: ['a1.jpg'] });
});
