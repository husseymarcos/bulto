import { useEffect, useRef } from 'react';
import dragonSrc from '../../images/dragon-flight.webp';

const PIXEL = 3;
const FPS = 12;

// 8x8 Bayer matrix, normalised to thresholds in (0, 1).
const BAYER = [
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
        if (!out || !scene) return;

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

        const resize = () => {
            const box = target.getBoundingClientRect();
            const w = Math.max(1, Math.floor(box.width / PIXEL));
            const h = Math.max(1, Math.floor(box.height / PIXEL));
            target.width = w;
            target.height = h;
            scene.canvas.width = w;
            scene.canvas.height = h;
        };

        const draw = (time: number) => {
            const w = scene.canvas.width;
            const h = scene.canvas.height;
            const t = still ? 0 : time / 1000;

            const sky = scene.createLinearGradient(0, 0, 0, h);
            sky.addColorStop(0, '#0a0a0a');
            sky.addColorStop(0.55, '#1c3a26');
            sky.addColorStop(1, '#050805');
            scene.fillStyle = sky;
            scene.fillRect(0, 0, w, h);

            const size = Math.min(w * 0.92, h * 0.78);
            const cx = w * 0.52;
            const cy = h * 0.4 + Math.sin(t * 0.8) * h * 0.012;

            const glow = scene.createRadialGradient(cx, cy, 0, cx, cy, size * 0.6);
            glow.addColorStop(0, 'rgba(120, 255, 170, 0.55)');
            glow.addColorStop(1, 'rgba(120, 255, 170, 0)');
            scene.fillStyle = glow;
            scene.fillRect(0, 0, w, h);

            drawStacks(scene, w, h);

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
            frame = requestAnimationFrame(loop);
            if (time - last < 1000 / FPS) return;
            last = time;
            draw(time);
        };

        const observer = new ResizeObserver(() => {
            resize();
            draw(performance.now());
        });
        observer.observe(target);
        dragon.onload = () => {
            sprite = featherDragon(dragon);
            draw(performance.now());
        };
        resize();
        if (!still) frame = requestAnimationFrame(loop);

        return () => {
            cancelAnimationFrame(frame);
            observer.disconnect();
        };
    }, []);

    return <canvas ref={canvas} aria-hidden className="size-full [image-rendering:pixelated]" />;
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

function dither(scene: CanvasRenderingContext2D, out: CanvasRenderingContext2D, w: number, h: number) {
    const image = scene.getImageData(0, 0, w, h);
    const data = image.data;
    const levels = PALETTE.length - 1;
    for (let y = 0; y < h; y++) {
        for (let x = 0; x < w; x++) {
            const i = (y * w + x) * 4;
            const luma = (0.2126 * data[i] + 0.7152 * data[i + 1] + 0.0722 * data[i + 2]) / 255;
            const scaled = Math.min(luma * 1.05, 1) * levels;
            const base = Math.floor(scaled);
            const level = Math.min(levels, base + (scaled - base > BAYER[(y % 8) * 8 + (x % 8)] ? 1 : 0));
            const [r, g, b] = PALETTE[level];
            data[i] = r;
            data[i + 1] = g;
            data[i + 2] = b;
            data[i + 3] = 255;
        }
    }
    out.putImageData(image, 0, 0);
}
