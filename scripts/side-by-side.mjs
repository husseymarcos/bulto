#!/usr/bin/env node
// Put PNG screenshots next to each other in one image, for a before and after:
//   node scripts/side-by-side.mjs OUT.png BEFORE.png AFTER.png [MORE.png ...]
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname } from 'node:path';

const [out, ...files] = process.argv.slice(2);
if (files.length < 2) {
    console.error('usage: node scripts/side-by-side.mjs OUT.png BEFORE.png AFTER.png [MORE.png ...]');
    process.exit(2);
}
const { PNG } = await import('pngjs').catch(() => {
    console.error('side-by-side: pngjs is missing, run npm ci first');
    process.exit(1);
});

const GAP = 24;
const images = files.map((file) => PNG.sync.read(readFileSync(file)));
const width = images.reduce((sum, image) => sum + image.width + GAP, GAP);
const height = Math.max(...images.map((image) => image.height)) + 2 * GAP;
const sheet = new PNG({ width, height });
for (let i = 0; i < sheet.data.length; i += 4) sheet.data.set([208, 212, 210, 255], i);
let x = GAP;
for (const image of images) {
    PNG.bitblt(image, sheet, 0, 0, image.width, image.height, x, GAP);
    x += image.width + GAP;
}
mkdirSync(dirname(out), { recursive: true });
writeFileSync(out, PNG.sync.write(sheet));
console.log(`${out} ${width}x${height}, left to right: ${files.join(', ')}`);
