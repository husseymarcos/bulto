import { describe, expect, it } from 'vitest';
import { ditherPixels } from './DitherDragon';

const BAYER_ORIG = [
    0, 32, 8, 40, 2, 34, 10, 42, 48, 16, 56, 24, 50, 18, 58, 26, 12, 44, 4, 36, 14, 46, 6, 38, 60, 28, 52, 20, 62, 30,
    54, 22, 3, 35, 11, 43, 1, 33, 9, 41, 51, 19, 59, 27, 49, 17, 57, 25, 15, 47, 7, 39, 13, 45, 5, 37, 63, 31, 55, 23,
    61, 29, 53, 21,
].map((n) => (n + 0.5) / 64);

const PALETTE: [number, number, number][] = [
    [3, 10, 6],
    [20, 83, 45],
    [74, 222, 128],
    [220, 252, 231],
];

function referenceDither(data: Uint8ClampedArray, w: number, h: number) {
    const levels = PALETTE.length - 1;
    for (let y = 0; y < h; y++) {
        for (let x = 0; x < w; x++) {
            const i = (y * w + x) * 4;
            const luma = (0.2126 * data[i] + 0.7152 * data[i + 1] + 0.0722 * data[i + 2]) / 255;
            const scaled = Math.min(luma * 1.05, 1) * levels;
            const base = Math.floor(scaled);
            const level = Math.min(levels, base + (scaled - base > BAYER_ORIG[(y % 8) * 8 + (x % 8)] ? 1 : 0));
            const [r, g, b] = PALETTE[level];
            data[i] = r;
            data[i + 1] = g;
            data[i + 2] = b;
            data[i + 3] = 255;
        }
    }
}

describe('ditherPixels', () => {
    it('outputs valid palette colors with opaque alpha and matches reference float dither', () => {
        const w = 64;
        const h = 64;
        const src = new Uint8ClampedArray(w * h * 4);
        for (let y = 0; y < h; y++) {
            for (let x = 0; x < w; x++) {
                const i = (y * w + x) * 4;
                src[i] = (x * 4) & 255;
                src[i + 1] = (y * 4) & 255;
                src[i + 2] = ((x + y) * 2) & 255;
                src[i + 3] = 128;
            }
        }
        const actual = new Uint8ClampedArray(src);
        const expected = new Uint8ClampedArray(src);
        ditherPixels(actual, w, h);
        referenceDither(expected, w, h);

        const paletteSet = new Set(PALETTE.map(([r, g, b]) => `${r},${g},${b}`));
        let mismatches = 0;
        for (let p = 0; p < w * h; p++) {
            const i = p * 4;
            expect(actual[i + 3]).toBe(255);
            expect(paletteSet.has(`${actual[i]},${actual[i + 1]},${actual[i + 2]}`)).toBe(true);
            if (actual[i] !== expected[i] || actual[i + 1] !== expected[i + 1] || actual[i + 2] !== expected[i + 2]) {
                mismatches++;
            }
        }
        // Fixed-point quantization agrees on >99.5% of pixels (only sub-LSB Bayer threshold ties can differ).
        expect(mismatches / (w * h)).toBeLessThan(0.005);
    });

    it('clamps pure black and pure white to the min and max palette entries', () => {
        const buf = new Uint8ClampedArray([0, 0, 0, 0, 255, 255, 255, 0]);
        ditherPixels(buf, 2, 1);
        expect([...buf]).toEqual([...PALETTE[0], 255, ...PALETTE[3], 255]);
    });
});
