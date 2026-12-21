import { useId } from 'react';
import { tiers } from './pricing';

type Cube = [i: number, j: number, k: number];

const A = 40;
const H = 34;
const SIZE = 420;
const row = (j: number, k: number, length = 4) => Array.from({ length }, (_, i): Cube => [i, j, k]);
const layer = (k: number) => [0, 1, 2].flatMap((j) => row(j, k));

// Seven pieces, back to front, each its own <svg> so the browser composites the drop
// instead of repainting 48 boxes per frame. `from` is the first tier that shows the piece.
const pieces: { cubes: Cube[]; from: number; delay: number }[] = [
    { cubes: row(0, 0), from: 1, delay: 100 },
    { cubes: row(1, 0), from: 1, delay: 170 },
    { cubes: row(2, 0, 3), from: 1, delay: 240 },
    { cubes: [[3, 2, 0]], from: 0, delay: 0 },
    { cubes: layer(1), from: 2, delay: 100 },
    { cubes: layer(2), from: 2, delay: 210 },
    { cubes: layer(3), from: 2, delay: 320 },
];

// The camera pulls back as the load grows; x and y are the drawing point it centres.
const cameras = [
    { x: 40, y: 103, zoom: 2.5 },
    { x: 20, y: 62, zoom: 1.35 },
    { x: 20, y: 8, zoom: 1.12 },
];
const percent = (units: number) => `${(units / SIZE) * 100}%`;

/** The load as isometric boxes: one unit, a caja of 12, a bulto of four cajas. */
export function PalletStack({ tier }: { tier: number }) {
    const id = useId();
    const { x, y, zoom } = cameras[tier];
    return (
        <div role="img" aria-label={tiers[tier].name} className="relative aspect-square w-full">
            <svg viewBox="-190 -215 420 420" className="absolute inset-0 size-full overflow-visible">
                <defs>
                    <linearGradient id={`${id}top`} x2="1" y2="1">
                        <stop stopColor="#d3ffea" />
                        <stop offset="1" stopColor="#6ff0c0" />
                    </linearGradient>
                    <linearGradient id={`${id}left`} x2=".3" y2="1">
                        <stop stopColor="#3fe0a6" />
                        <stop offset="1" stopColor="#12a877" />
                    </linearGradient>
                    <linearGradient id={`${id}right`} x2="0" y2="1">
                        <stop stopColor="#0a8d64" />
                        <stop offset="1" stopColor="#045a42" />
                    </linearGradient>
                    <radialGradient id={`${id}floor`}>
                        <stop stopColor="#34d399" stopOpacity=".34" />
                        <stop offset="1" stopColor="#34d399" stopOpacity="0" />
                    </radialGradient>
                </defs>
                <ellipse cx="20" cy="86" rx="260" ry="130" fill={`url(#${id}floor)`} />
            </svg>
            <div
                className="landing-camera absolute inset-0"
                style={{
                    transform: `translateX(${percent(20)}) scale(${zoom}) translate(${percent(-x)}, ${percent(-y)})`,
                }}
            >
                {pieces.map(({ cubes, from, delay }, n) => {
                    const on = tier >= from;
                    return (
                        <svg
                            key={n}
                            viewBox="-190 -215 420 420"
                            className="landing-piece absolute inset-0 size-full overflow-visible"
                            data-on={on || undefined}
                            style={{ transitionDelay: on ? `${delay}ms` : '0ms' }}
                        >
                            {cubes.map((cube) => (
                                <Box key={cube.join()} cube={cube} id={id} />
                            ))}
                        </svg>
                    );
                })}
            </div>
        </div>
    );
}

function Box({ cube: [i, j, k], id }: { cube: Cube; id: string }) {
    const x = (i - j) * A;
    const y = ((i + j) * A) / 2 - (k + 1) * H;
    return (
        <>
            <path d={`M${x} ${y}l${A} ${A / 2}l${-A} ${A / 2}l${-A} ${-A / 2}z`} fill={`url(#${id}top)`} />
            <path d={`M${x - A} ${y + A / 2}l${A} ${A / 2}v${H}l${-A} ${-A / 2}z`} fill={`url(#${id}left)`} />
            <path d={`M${x} ${y + A}l${A} ${-A / 2}v${H}l${-A} ${A / 2}z`} fill={`url(#${id}right)`} />
            <path
                d={`M${x + A * 0.42} ${y + A * 0.21}l${-A} ${A / 2}v${H * 0.4}l${A * 0.16} ${A * 0.08}v${-H * 0.4}l${A} ${-A / 2}z`}
                fill="#03372c"
                opacity=".82"
            />
            <path
                d={`M${x} ${y}l${A} ${A / 2}v${H}l${-A} ${A / 2}l${-A} ${-A / 2}v${-H}z`}
                fill="none"
                stroke="#03372c"
                strokeOpacity=".55"
                strokeWidth=".8"
                strokeLinejoin="round"
            />
        </>
    );
}
