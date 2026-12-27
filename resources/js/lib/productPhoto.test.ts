import { expect, test } from 'vitest';
import { photoSrcSet } from './productPhoto';

test('offers every width of a resized photo', () => {
    expect(photoSrcSet('/storage/products/3/7-w800.webp')).toBe(
        '/storage/products/3/7-w160.webp 160w, /storage/products/3/7-w400.webp 400w, /storage/products/3/7-w800.webp 800w',
    );
});

test('leaves alone a photo that has only one size', () => {
    for (const src of [null, '/storage/products/3/abc.jpg', '/storage/products/3/7-thumb.webp', 'blob:x']) {
        expect(photoSrcSet(src)).toBeUndefined();
    }
});
