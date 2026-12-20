import { useEffect, useRef } from 'react';
import dragonSrc from '../../images/dragon-flight.webp';

const PIXEL = 3;
const FPS = 12;

// 8x8 Bayer matrix, pre-scaled to 16-bit fixed-point thresholds: ((n + 0.5) / 64) * 65536.
const BAYER_THRESH = Uint32Array.from(
    [
        0, 32, 8, 40, 2, 34, 10, 42, 48, 16, 56, 24, 50, 18, 58, 26, 12, 44, 4, 36, 14, 46, 6, 38, 60, 28, 52, 20, 62,
        30, 54, 22, 3, 35, 11, 43, 1, 33, 9, 41, 51, 19, 59, 27, 49, 17, 57, 25, 15, 47, 7, 39, 13, 45, 5, 37, 63, 31,
        55, 23, 61, 29, 53, 21,
    ],
    (n) => n * 1024 + 512,
);

const PALETTE: [number, number, number][] = [
    [3, 10, 6],
    [20, 83, 45],
    [74, 222, 128],
    [220, 252, 231],
];

// Packed RGBA palette entries matching the host endianness of Uint32Array views over ImageData.
const PALETTE_U32 = (() => {
    const packed = new Uint32Array(PALETTE.length);
    const bytes = new Uint8Array(4);
    const view = new Uint32Array(bytes.buffer);
    for (let i = 0; i < PALETTE.length; i++) {
        const [r, g, b] = PALETTE[i];
        bytes[0] = r;
        bytes[1] = g;
        bytes[2] = b;
        bytes[3] = 255;
        packed[i] = view[0];
    }
    return packed;
})();

const IS_LITTLE_ENDIAN = new Uint8Array(new Uint32Array([1]).buffer)[0] === 1;

// Integer luma weights scaled by (3 * 1.05 * 65536) / 255 so the upper 16 bits
// give the quantized palette base (0..3) and the lower 16 bits give the Bayer fraction.
const LUMA_R = 172;
const LUMA_G = 579;
const LUMA_B = 58;
const MAX_SCALED = (PALETTE.length - 1) << 16;

/**
 * Paints the Bulto dragon guarding a stack of bultos, then reduces the frame to
 * a four-colour green palette with ordered dithering for a 1-bit print look.
 */
export function DitherDragon() {
    const canvas = useRef<HTMLCanvasElement>(null);

    useEffect(() => {
        const target = canvas.current;
        if (!target) return;
        const out = target.getContext('2d');
        const scene = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
        const skyCtx = document.createElement('canvas').getContext('2d');
        const stacksCtx = document.createElement('canvas').getContext('2d');
        if (!out || !scene || !skyCtx || !stacksCtx) return;

        const dragon = new Image();
        // In dev the sprite comes from the Vite origin; without CORS, Safari taints the canvas and getImageData throws.
        dragon.crossOrigin = 'anonymous';
        dragon.src = dragonSrc;
        const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
        const sparks = Array.from({ length: 40 }, () => ({
            x: Math.random(),
            y: Math.random(),
            speed: 0.02 + Math.random() * 0.05,
            size: 0.6 + Math.random() * 1.4,
        }));

        let sprite: HTMLCanvasElement | null = null;
        let frame = 0;
        let last = 0;
        let hasSize = false;
        let layersReady = false;

        const shouldAnimate = () => !still && hasSize && !document.hidden;

        const stopLoop = () => {
            if (frame === 0) return;
            cancelAnimationFrame(frame);
            frame = 0;
        };

        const draw = (time: number) => {
            if (!hasSize || !layersReady) return;
            const w = scene.canvas.width;
            const h = scene.canvas.height;
            const t = still ? 0 : time / 1000;

            scene.drawImage(skyCtx.canvas, 0, 0);

            const size = Math.min(w * 0.92, h * 0.78);
            const cx = w * 0.52;
            const cy = h * 0.4 + Math.sin(t * 0.8) * h * 0.012;

            const glow = scene.createRadialGradient(cx, cy, 0, cx, cy, size * 0.6);
            glow.addColorStop(0, 'rgba(120, 255, 170, 0.55)');
            glow.addColorStop(1, 'rgba(120, 255, 170, 0)');
            scene.fillStyle = glow;
            scene.fillRect(0, 0, w, h);

            scene.drawImage(stacksCtx.canvas, 0, 0);

            if (sprite) {
                scene.save();
                scene.globalCompositeOperation = 'lighter';
                scene.globalAlpha = 0.85;
                scene.translate(cx, cy);
                scene.rotate(Math.sin(t * 0.5) * 0.03);
                scene.drawImage(sprite, -size / 2, -size / 2, size, size);
                scene.restore();
            }

            for (const spark of sparks) {
                const y = (spark.y - t * spark.speed) % 1;
                const py = (y < 0 ? y + 1 : y) * h;
                const px = (spark.x + Math.sin(t + spark.y * 9) * 0.01) * w;
                scene.fillStyle = `rgba(190, 255, 210, ${0.35 + (py / h) * 0.5})`;
                scene.fillRect(px, py, spark.size, spark.size);
            }

            dither(scene, out, w, h);
        };

        const loop = (time: number) => {
            if (!shouldAnimate()) {
                frame = 0;
                return;
            }
            frame = requestAnimationFrame(loop);
            if (time - last < 1000 / FPS) return;
            last = time;
            draw(time);
        };

        const syncLoop = () => {
            if (shouldAnimate()) {
                if (frame === 0) {
                    last = 0;
                    frame = requestAnimationFrame(loop);
                }
            } else {
                stopLoop();
            }
        };

        const resize = () => {
            const box = target.getBoundingClientRect();
            if (box.width <= 0 || box.height <= 0) {
                hasSize = false;
                stopLoop();
                return false;
            }
            hasSize = true;
            const w = Math.max(1, Math.floor(box.width / PIXEL));
            const h = Math.max(1, Math.floor(box.height / PIXEL));
            if (w !== target.width || h !== target.height || !layersReady) {
                target.width = w;
                target.height = h;
                scene.canvas.width = w;
                scene.canvas.height = h;
                rebuildStaticLayers(skyCtx, stacksCtx, w, h);
                layersReady = true;
            }
            syncLoop();
            return true;
        };

        const onVisibilityChange = () => {
            if (document.hidden) {
                stopLoop();
            } else if (hasSize) {
                draw(performance.now());
                syncLoop();
            }
        };

        const observer = new ResizeObserver(() => {
            if (resize() && !document.hidden) draw(performance.now());
        });
        observer.observe(target);
        document.addEventListener('visibilitychange', onVisibilityChange);
        dragon.onload = () => {
            sprite = featherDragon(dragon);
            if (hasSize && !document.hidden) draw(performance.now());
        };
        if (resize() && !document.hidden) draw(performance.now());

        return () => {
            stopLoop();
            observer.disconnect();
            document.removeEventListener('visibilitychange', onVisibilityChange);
        };
    }, []);

    return <canvas ref={canvas} aria-hidden className="size-full [image-rendering:pixelated]" />;
}

function rebuildStaticLayers(
    skyCtx: CanvasRenderingContext2D,
    stacksCtx: CanvasRenderingContext2D,
    w: number,
    h: number,
) {
    skyCtx.canvas.width = w;
    skyCtx.canvas.height = h;
    const sky = skyCtx.createLinearGradient(0, 0, 0, h);
    sky.addColorStop(0, '#0a0a0a');
    sky.addColorStop(0.55, '#1c3a26');
    sky.addColorStop(1, '#050805');
    skyCtx.fillStyle = sky;
    skyCtx.fillRect(0, 0, w, h);

    stacksCtx.canvas.width = w;
    stacksCtx.canvas.height = h;
    stacksCtx.clearRect(0, 0, w, h);
    drawStacks(stacksCtx, w, h);
}

// The icon sits on a dark rounded square; fading its edges leaves only the
// glowing dragon to composite onto the scene...
function featherDragon(image: HTMLImageElement) {
    const side = image.naturalWidth;
    const sprite = document.createElement('canvas');
    sprite.width = side;
    sprite.height = side;
    const ctx = sprite.getContext('2d')!;
    ctx.drawImage(image, 0, 0);
    const mask = ctx.createRadialGradient(side / 2, side / 2, side * 0.41, side / 2, side / 2, side * 0.52);
    mask.addColorStop(0, 'rgba(0, 0, 0, 1)');
    mask.addColorStop(1, 'rgba(0, 0, 0, 0)');
    ctx.globalCompositeOperation = 'destination-in';
    ctx.fillStyle = mask;
    ctx.fillRect(0, 0, side, side);
    return sprite;
}

function drawStacks(ctx: CanvasRenderingContext2D, w: number, h: number) {
    const unit = Math.max(10, w * 0.085);
    const floor = h + unit * 0.15;
    const piles: [number, number[]][] = [
        [0.03, [4, 3, 2, 1]],
        [0.6, [5, 4, 2]],
    ];
    for (const [fx, rows] of piles) {
        rows.forEach((count, level) => {
            const start = fx * w + unit / 2 + level * unit * 0.5;
            for (let i = 0; i < count; i++) {
                box(ctx, start + i * unit * 1.02, floor - level * unit * 0.86, unit, 0.3 + level * 0.06);
            }
        });
    }
}

function box(ctx: CanvasRenderingContext2D, x: number, y: number, s: number, light: number) {
    const depth = s * 0.3;
    const shade = (l: number) => `rgb(${Math.round(l * 120)}, ${Math.round(l * 200)}, ${Math.round(l * 140)})`;

    ctx.fillStyle = shade(light);
    ctx.fillRect(x - s / 2, y - s * 0.82, s, s * 0.82);

    ctx.fillStyle = shade(light * 1.5);
    ctx.beginPath();
    ctx.moveTo(x - s / 2, y - s * 0.82);
    ctx.lineTo(x - s / 2 + depth, y - s * 0.82 - depth * 0.6);
    ctx.lineTo(x + s / 2 + depth, y - s * 0.82 - depth * 0.6);
    ctx.lineTo(x + s / 2, y - s * 0.82);
    ctx.fill();

    ctx.fillStyle = shade(light * 0.55);
    ctx.beginPath();
    ctx.moveTo(x + s / 2, y - s * 0.82);
    ctx.lineTo(x + s / 2 + depth, y - s * 0.82 - depth * 0.6);
    ctx.lineTo(x + s / 2 + depth, y - depth * 0.6);
    ctx.lineTo(x + s / 2, y);
    ctx.fill();

    ctx.fillStyle = shade(light * 2);
    ctx.fillRect(x - s * 0.05, y - s * 0.82, s * 0.1, s * 0.82);
}

export function ditherPixels(data: Uint8ClampedArray, w: number, h: number) {
    const pixels = new Uint32Array(data.buffer, data.byteOffset, w * h);
    let p = 0;
    if (IS_LITTLE_ENDIAN) {
        for (let y = 0; y < h; y++) {
            const row = (y & 7) << 3;
            for (let x = 0; x < w; x++, p++) {
                const px = pixels[p];
                let scaled = LUMA_R * (px & 0xff) + LUMA_G * ((px >>> 8) & 0xff) + LUMA_B * ((px >>> 16) & 0xff);
                if (scaled > MAX_SCALED) scaled = MAX_SCALED;
                const base = scaled >>> 16;
                pixels[p] = PALETTE_U32[base + ((scaled & 0xffff) > BAYER_THRESH[row | (x & 7)] ? 1 : 0)];
            }
        }
        return;
    }
    for (let y = 0; y < h; y++) {
        const row = (y & 7) << 3;
        for (let x = 0; x < w; x++, p++) {
            const i = p << 2;
            let scaled = LUMA_R * data[i] + LUMA_G * data[i + 1] + LUMA_B * data[i + 2];
            if (scaled > MAX_SCALED) scaled = MAX_SCALED;
            const base = scaled >>> 16;
            pixels[p] = PALETTE_U32[base + ((scaled & 0xffff) > BAYER_THRESH[row | (x & 7)] ? 1 : 0)];
        }
    }
}

function dither(scene: CanvasRenderingContext2D, out: CanvasRenderingContext2D, w: number, h: number) {
    const image = scene.getImageData(0, 0, w, h);
    ditherPixels(image.data, w, h);
    out.putImageData(image, 0, 0);
}
