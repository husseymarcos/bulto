// Icon path data from Lucide (https://lucide.dev, ISC license, v0.468.0).
// Only the icons this app uses live here, so the app does not ship the full
// lucide-react package.
import { createElement, forwardRef, type ForwardRefExoticComponent, type RefAttributes, type SVGProps } from 'react';

type IconNode = [string, Record<string, string>][];

type IconProps = Omit<SVGProps<SVGSVGElement>, 'ref'> & {
    size?: string | number;
    absoluteStrokeWidth?: boolean;
};

export type LucideIcon = ForwardRefExoticComponent<Omit<IconProps, 'ref'> & RefAttributes<SVGSVGElement>>;

const defaultAttributes = {
    xmlns: 'http://www.w3.org/2000/svg',
    width: 24,
    height: 24,
    viewBox: '0 0 24 24',
    fill: 'none',
    stroke: 'currentColor',
    strokeWidth: 2,
    strokeLinecap: 'round',
    strokeLinejoin: 'round',
} as const;

const mergeClasses = (...classes: Array<string | undefined>) =>
    classes
        .filter(
            (className, index, array) =>
                Boolean(className) && className!.trim() !== '' && array.indexOf(className) === index,
        )
        .join(' ')
        .trim();

function createIcon(iconName: string, iconNode: IconNode): LucideIcon {
    const Component = forwardRef<SVGSVGElement, IconProps>(
        (
            {
                color = 'currentColor',
                size = 24,
                strokeWidth = 2,
                absoluteStrokeWidth,
                className = '',
                children,
                ...rest
            },
            ref,
        ) =>
            createElement(
                'svg',
                {
                    ref,
                    ...defaultAttributes,
                    width: size,
                    height: size,
                    stroke: color,
                    strokeWidth: absoluteStrokeWidth ? (Number(strokeWidth) * 24) / Number(size) : strokeWidth,
                    className: mergeClasses('lucide', className),
                    ...rest,
                },
                [
                    ...iconNode.map(([tag, attrs]) => createElement(tag, attrs)),
                    ...(Array.isArray(children) ? children : [children]),
                ],
            ),
    );
    Component.displayName = iconName;
    return Component;
}

export const ArrowDown = createIcon('ArrowDown', [
    ['path', { d: 'M12 5v14', key: 's699le' }],
    ['path', { d: 'm19 12-7 7-7-7', key: '1idqje' }],
]);
export const ArrowLeft = createIcon('ArrowLeft', [
    ['path', { d: 'm12 19-7-7 7-7', key: '1l729n' }],
    ['path', { d: 'M19 12H5', key: 'x3x0zl' }],
]);
export const ArrowRight = createIcon('ArrowRight', [
    ['path', { d: 'M5 12h14', key: '1ays0h' }],
    ['path', { d: 'm12 5 7 7-7 7', key: 'xquz4c' }],
]);
export const ArrowUp = createIcon('ArrowUp', [
    ['path', { d: 'm5 12 7-7 7 7', key: 'hav0vg' }],
    ['path', { d: 'M12 19V5', key: 'x0mq9r' }],
]);
export const ArrowUpRight = createIcon('ArrowUpRight', [
    ['path', { d: 'M7 7h10v10', key: '1tivn9' }],
    ['path', { d: 'M7 17 17 7', key: '1vkiza' }],
]);
export const BarChart3 = createIcon('ChartColumn', [
    ['path', { d: 'M3 3v16a2 2 0 0 0 2 2h16', key: 'c24i48' }],
    ['path', { d: 'M18 17V9', key: '2bz60n' }],
    ['path', { d: 'M13 17V5', key: '1frdt8' }],
    ['path', { d: 'M8 17v-3', key: '17ska0' }],
]);
export const Boxes = createIcon('Boxes', [
    [
        'path',
        {
            d: 'M2.97 12.92A2 2 0 0 0 2 14.63v3.24a2 2 0 0 0 .97 1.71l3 1.8a2 2 0 0 0 2.06 0L12 19v-5.5l-5-3-4.03 2.42Z',
            key: 'lc1i9w',
        },
    ],
    ['path', { d: 'm7 16.5-4.74-2.85', key: '1o9zyk' }],
    ['path', { d: 'm7 16.5 5-3', key: 'va8pkn' }],
    ['path', { d: 'M7 16.5v5.17', key: 'jnp8gn' }],
    [
        'path',
        {
            d: 'M12 13.5V19l3.97 2.38a2 2 0 0 0 2.06 0l3-1.8a2 2 0 0 0 .97-1.71v-3.24a2 2 0 0 0-.97-1.71L17 10.5l-5 3Z',
            key: '8zsnat',
        },
    ],
    ['path', { d: 'm17 16.5-5-3', key: '8arw3v' }],
    ['path', { d: 'm17 16.5 4.74-2.85', key: '8rfmw' }],
    ['path', { d: 'M17 16.5v5.17', key: 'k6z78m' }],
    [
        'path',
        {
            d: 'M7.97 4.42A2 2 0 0 0 7 6.13v4.37l5 3 5-3V6.13a2 2 0 0 0-.97-1.71l-3-1.8a2 2 0 0 0-2.06 0l-3 1.8Z',
            key: '1xygjf',
        },
    ],
    ['path', { d: 'M12 8 7.26 5.15', key: '1vbdud' }],
    ['path', { d: 'm12 8 4.74-2.85', key: '3rx089' }],
    ['path', { d: 'M12 13.5V8', key: '1io7kd' }],
]);
export const Bug = createIcon('Bug', [
    ['path', { d: 'm8 2 1.88 1.88', key: 'fmnt4t' }],
    ['path', { d: 'M14.12 3.88 16 2', key: 'qol33r' }],
    ['path', { d: 'M9 7.13v-1a3.003 3.003 0 1 1 6 0v1', key: 'd7y7pr' }],
    [
        'path',
        {
            d: 'M12 20c-3.3 0-6-2.7-6-6v-3a4 4 0 0 1 4-4h4a4 4 0 0 1 4 4v3c0 3.3-2.7 6-6 6',
            key: 'xs1cw7',
        },
    ],
    ['path', { d: 'M12 20v-9', key: '1qisl0' }],
    ['path', { d: 'M6.53 9C4.6 8.8 3 7.1 3 5', key: '32zzws' }],
    ['path', { d: 'M6 13H2', key: '82j7cp' }],
    ['path', { d: 'M3 21c0-2.1 1.7-3.9 3.8-4', key: '4p0ekp' }],
    ['path', { d: 'M20.97 5c0 2.1-1.6 3.8-3.5 4', key: '18gb23' }],
    ['path', { d: 'M22 13h-4', key: '1jl80f' }],
    ['path', { d: 'M17.2 17c2.1.1 3.8 1.9 3.8 4', key: 'k3fwyw' }],
]);
export const Building2 = createIcon('Building2', [
    ['path', { d: 'M6 22V4a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v18Z', key: '1b4qmf' }],
    ['path', { d: 'M6 12H4a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h2', key: 'i71pzd' }],
    ['path', { d: 'M18 9h2a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2h-2', key: '10jefs' }],
    ['path', { d: 'M10 6h4', key: '1itunk' }],
    ['path', { d: 'M10 10h4', key: 'tcdvrf' }],
    ['path', { d: 'M10 14h4', key: 'kelpxr' }],
    ['path', { d: 'M10 18h4', key: '1ulq68' }],
]);
export const Camera = createIcon('Camera', [
    [
        'path',
        {
            d: 'M14.5 4h-5L7 7H4a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-3l-2.5-3z',
            key: '1tc9qg',
        },
    ],
    ['circle', { cx: '12', cy: '13', r: '3', key: '1vg3eu' }],
]);
export const Check = createIcon('Check', [['path', { d: 'M20 6 9 17l-5-5', key: '1gmf2c' }]]);
export const ChevronDown = createIcon('ChevronDown', [['path', { d: 'm6 9 6 6 6-6', key: 'qrunsl' }]]);
export const ChevronRight = createIcon('ChevronRight', [['path', { d: 'm9 18 6-6-6-6', key: 'mthhwq' }]]);
export const ChevronUp = createIcon('ChevronUp', [['path', { d: 'm18 15-6-6-6 6', key: '153udz' }]]);
export const CircleHelp = createIcon('CircleHelp', [
    ['circle', { cx: '12', cy: '12', r: '10', key: '1mglay' }],
    ['path', { d: 'M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3', key: '1u773s' }],
    ['path', { d: 'M12 17h.01', key: 'p32p05' }],
]);
export const Contact = createIcon('Contact', [
    ['path', { d: 'M16 2v2', key: 'scm5qe' }],
    ['path', { d: 'M7 22v-2a2 2 0 0 1 2-2h6a2 2 0 0 1 2 2v2', key: '1waht3' }],
    ['path', { d: 'M8 2v2', key: 'pbkmx' }],
    ['circle', { cx: '12', cy: '11', r: '3', key: 'itu57m' }],
    ['rect', { x: '3', y: '4', width: '18', height: '18', rx: '2', key: '12vinp' }],
]);
export const Copy = createIcon('Copy', [
    ['rect', { width: '14', height: '14', x: '8', y: '8', rx: '2', ry: '2', key: '17jyea' }],
    ['path', { d: 'M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2', key: 'zix9uf' }],
]);
export const Download = createIcon('Download', [
    ['path', { d: 'M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4', key: 'ih7n3h' }],
    ['polyline', { points: '7 10 12 15 17 10', key: '2ggqvy' }],
    ['line', { x1: '12', x2: '12', y1: '15', y2: '3', key: '1vk2je' }],
]);
export const Ellipsis = createIcon('Ellipsis', [
    ['circle', { cx: '12', cy: '12', r: '1', key: '41hilf' }],
    ['circle', { cx: '19', cy: '12', r: '1', key: '1wjl8i' }],
    ['circle', { cx: '5', cy: '12', r: '1', key: '1pcz8c' }],
]);
export const Eye = createIcon('Eye', [
    [
        'path',
        {
            d: 'M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0',
            key: '1nclc0',
        },
    ],
    ['circle', { cx: '12', cy: '12', r: '3', key: '1v7zrd' }],
]);
export const EyeOff = createIcon('EyeOff', [
    [
        'path',
        {
            d: 'M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49',
            key: 'ct8e1f',
        },
    ],
    ['path', { d: 'M14.084 14.158a3 3 0 0 1-4.242-4.242', key: '151rxh' }],
    [
        'path',
        {
            d: 'M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143',
            key: '13bj9a',
        },
    ],
    ['path', { d: 'm2 2 20 20', key: '1ooewy' }],
]);
export const FileSpreadsheet = createIcon('FileSpreadsheet', [
    ['path', { d: 'M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z', key: '1rqfz7' }],
    ['path', { d: 'M14 2v4a2 2 0 0 0 2 2h4', key: 'tnqrlb' }],
    ['path', { d: 'M8 13h2', key: 'yr2amv' }],
    ['path', { d: 'M14 13h2', key: 'un5t4a' }],
    ['path', { d: 'M8 17h2', key: '2yhykz' }],
    ['path', { d: 'M14 17h2', key: '10kma7' }],
]);
export const FolderTree = createIcon('FolderTree', [
    [
        'path',
        {
            d: 'M20 10a1 1 0 0 0 1-1V6a1 1 0 0 0-1-1h-2.5a1 1 0 0 1-.8-.4l-.9-1.2A1 1 0 0 0 15 3h-2a1 1 0 0 0-1 1v5a1 1 0 0 0 1 1Z',
            key: 'hod4my',
        },
    ],
    [
        'path',
        {
            d: 'M20 21a1 1 0 0 0 1-1v-3a1 1 0 0 0-1-1h-2.9a1 1 0 0 1-.88-.55l-.42-.85a1 1 0 0 0-.92-.6H13a1 1 0 0 0-1 1v5a1 1 0 0 0 1 1Z',
            key: 'w4yl2u',
        },
    ],
    ['path', { d: 'M3 5a2 2 0 0 0 2 2h3', key: 'f2jnh7' }],
    ['path', { d: 'M3 3v13a2 2 0 0 0 2 2h3', key: 'k8epm1' }],
]);
export const ImagePlus = createIcon('ImagePlus', [
    ['path', { d: 'M16 5h6', key: '1vod17' }],
    ['path', { d: 'M19 2v6', key: '4bpg5p' }],
    ['path', { d: 'M21 11.5V19a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h7.5', key: '1ue2ih' }],
    ['path', { d: 'm21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21', key: '1xmnt7' }],
    ['circle', { cx: '9', cy: '9', r: '2', key: 'af1f0g' }],
]);
export const Images = createIcon('Images', [
    ['path', { d: 'M18 22H4a2 2 0 0 1-2-2V6', key: 'pblm9e' }],
    ['path', { d: 'm22 13-1.296-1.296a2.41 2.41 0 0 0-3.408 0L11 18', key: 'nf6bnh' }],
    ['circle', { cx: '12', cy: '8', r: '2', key: '1822b1' }],
    ['rect', { width: '16', height: '16', x: '6', y: '2', rx: '2', key: '12espp' }],
]);
export const Info = createIcon('Info', [
    ['circle', { cx: '12', cy: '12', r: '10', key: '1mglay' }],
    ['path', { d: 'M12 16v-4', key: '1dtifu' }],
    ['path', { d: 'M12 8h.01', key: 'e9boi3' }],
]);
export const LayoutDashboard = createIcon('LayoutDashboard', [
    ['rect', { width: '7', height: '9', x: '3', y: '3', rx: '1', key: '10lvy0' }],
    ['rect', { width: '7', height: '5', x: '14', y: '3', rx: '1', key: '16une8' }],
    ['rect', { width: '7', height: '9', x: '14', y: '12', rx: '1', key: '1hutg5' }],
    ['rect', { width: '7', height: '5', x: '3', y: '16', rx: '1', key: 'ldoo1y' }],
]);
export const LayoutGrid = createIcon('LayoutGrid', [
    ['rect', { width: '7', height: '7', x: '3', y: '3', rx: '1', key: '1g98yp' }],
    ['rect', { width: '7', height: '7', x: '14', y: '3', rx: '1', key: '6d4xhi' }],
    ['rect', { width: '7', height: '7', x: '14', y: '14', rx: '1', key: 'nxv5o0' }],
    ['rect', { width: '7', height: '7', x: '3', y: '14', rx: '1', key: '1bb6yr' }],
]);
export const Link2 = createIcon('Link2', [
    ['path', { d: 'M9 17H7A5 5 0 0 1 7 7h2', key: '8i5ue5' }],
    ['path', { d: 'M15 7h2a5 5 0 1 1 0 10h-2', key: '1b9ql8' }],
    ['line', { x1: '8', x2: '16', y1: '12', y2: '12', key: '1jonct' }],
]);
export const List = createIcon('List', [
    ['path', { d: 'M3 12h.01', key: 'nlz23k' }],
    ['path', { d: 'M3 18h.01', key: '1tta3j' }],
    ['path', { d: 'M3 6h.01', key: '1rqtza' }],
    ['path', { d: 'M8 12h13', key: '1za7za' }],
    ['path', { d: 'M8 18h13', key: '1lx6n3' }],
    ['path', { d: 'M8 6h13', key: 'ik3vkj' }],
]);
export const LoaderCircle = createIcon('LoaderCircle', [['path', { d: 'M21 12a9 9 0 1 1-6.219-8.56', key: '13zald' }]]);
export const LogOut = createIcon('LogOut', [
    ['path', { d: 'M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4', key: '1uf3rs' }],
    ['polyline', { points: '16 17 21 12 16 7', key: '1gabdz' }],
    ['line', { x1: '21', x2: '9', y1: '12', y2: '12', key: '1uyos4' }],
]);
export const Maximize2 = createIcon('Maximize2', [
    ['polyline', { points: '15 3 21 3 21 9', key: 'mznyad' }],
    ['polyline', { points: '9 21 3 21 3 15', key: '1avn1i' }],
    ['line', { x1: '21', x2: '14', y1: '3', y2: '10', key: 'ota7mn' }],
    ['line', { x1: '3', x2: '10', y1: '21', y2: '14', key: '1atl0r' }],
]);
export const MessageCircle = createIcon('MessageCircle', [
    ['path', { d: 'M7.9 20A9 9 0 1 0 4 16.1L2 22Z', key: 'vv11sd' }],
]);
export const MessageSquare = createIcon('MessageSquare', [
    ['path', { d: 'M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z', key: '1lielz' }],
]);
export const Minus = createIcon('Minus', [['path', { d: 'M5 12h14', key: '1ays0h' }]]);
export const Monitor = createIcon('Monitor', [
    ['rect', { width: '20', height: '14', x: '2', y: '3', rx: '2', key: '48i651' }],
    ['line', { x1: '8', x2: '16', y1: '21', y2: '21', key: '1svkeh' }],
    ['line', { x1: '12', x2: '12', y1: '17', y2: '21', key: 'vw1qmm' }],
]);
export const Moon = createIcon('Moon', [['path', { d: 'M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z', key: 'a7tn18' }]]);
export const Package = createIcon('Package', [
    [
        'path',
        {
            d: 'M11 21.73a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73z',
            key: '1a0edw',
        },
    ],
    ['path', { d: 'M12 22V12', key: 'd0xqtd' }],
    ['path', { d: 'm3.3 7 7.703 4.734a2 2 0 0 0 1.994 0L20.7 7', key: 'yx3hmr' }],
    ['path', { d: 'm7.5 4.27 9 5.15', key: '1c824w' }],
]);
export const PanelLeft = createIcon('PanelLeft', [
    ['rect', { width: '18', height: '18', x: '3', y: '3', rx: '2', key: 'afitv7' }],
    ['path', { d: 'M9 3v18', key: 'fh3hqa' }],
]);
export const Plus = createIcon('Plus', [
    ['path', { d: 'M5 12h14', key: '1ays0h' }],
    ['path', { d: 'M12 5v14', key: 's699le' }],
]);
export const Search = createIcon('Search', [
    ['circle', { cx: '11', cy: '11', r: '8', key: '4ej97u' }],
    ['path', { d: 'm21 21-4.3-4.3', key: '1qie3q' }],
]);
export const Send = createIcon('Send', [
    [
        'path',
        {
            d: 'M14.536 21.686a.5.5 0 0 0 .937-.024l6.5-19a.496.496 0 0 0-.635-.635l-19 6.5a.5.5 0 0 0-.024.937l7.93 3.18a2 2 0 0 1 1.112 1.11z',
            key: '1ffxy3',
        },
    ],
    ['path', { d: 'm21.854 2.147-10.94 10.939', key: '12cjpa' }],
]);
export const Share = createIcon('Share', [
    ['path', { d: 'M4 12v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8', key: '1b2hhj' }],
    ['polyline', { points: '16 6 12 2 8 6', key: 'm901s6' }],
    ['line', { x1: '12', x2: '12', y1: '2', y2: '15', key: '1p0rca' }],
]);
export const ShoppingCart = createIcon('ShoppingCart', [
    ['circle', { cx: '8', cy: '21', r: '1', key: 'jimo8o' }],
    ['circle', { cx: '19', cy: '21', r: '1', key: '13723u' }],
    [
        'path',
        {
            d: 'M2.05 2.05h2l2.66 12.42a2 2 0 0 0 2 1.58h9.78a2 2 0 0 0 1.95-1.57l1.65-7.43H5.12',
            key: '9zh506',
        },
    ],
]);
export const Sparkles = createIcon('Sparkles', [
    [
        'path',
        {
            d: 'M9.937 15.5A2 2 0 0 0 8.5 14.063l-6.135-1.582a.5.5 0 0 1 0-.962L8.5 9.936A2 2 0 0 0 9.937 8.5l1.582-6.135a.5.5 0 0 1 .963 0L14.063 8.5A2 2 0 0 0 15.5 9.937l6.135 1.581a.5.5 0 0 1 0 .964L15.5 14.063a2 2 0 0 0-1.437 1.437l-1.582 6.135a.5.5 0 0 1-.963 0z',
            key: '4pj2yx',
        },
    ],
    ['path', { d: 'M20 3v4', key: '1olli1' }],
    ['path', { d: 'M22 5h-4', key: '1gvqau' }],
    ['path', { d: 'M4 17v2', key: 'vumght' }],
    ['path', { d: 'M5 18H3', key: 'zchphs' }],
]);
export const SquarePlus = createIcon('SquarePlus', [
    ['rect', { width: '18', height: '18', x: '3', y: '3', rx: '2', key: 'afitv7' }],
    ['path', { d: 'M8 12h8', key: '1wcyev' }],
    ['path', { d: 'M12 8v8', key: 'napkw2' }],
]);
export const Store = createIcon('Store', [
    ['path', { d: 'm2 7 4.41-4.41A2 2 0 0 1 7.83 2h8.34a2 2 0 0 1 1.42.59L22 7', key: 'ztvudi' }],
    ['path', { d: 'M4 12v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8', key: '1b2hhj' }],
    ['path', { d: 'M15 22v-4a2 2 0 0 0-2-2h-2a2 2 0 0 0-2 2v4', key: '2ebpfo' }],
    ['path', { d: 'M2 7h20', key: '1fcdvo' }],
    [
        'path',
        {
            d: 'M22 7v3a2 2 0 0 1-2 2a2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 16 12a2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 12 12a2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 8 12a2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 4 12a2 2 0 0 1-2-2V7',
            key: '6c3vgh',
        },
    ],
]);
export const Sun = createIcon('Sun', [
    ['circle', { cx: '12', cy: '12', r: '4', key: '4exip2' }],
    ['path', { d: 'M12 2v2', key: 'tus03m' }],
    ['path', { d: 'M12 20v2', key: '1lh1kg' }],
    ['path', { d: 'm4.93 4.93 1.41 1.41', key: '149t6j' }],
    ['path', { d: 'm17.66 17.66 1.41 1.41', key: 'ptbguv' }],
    ['path', { d: 'M2 12h2', key: '1t8f8n' }],
    ['path', { d: 'M20 12h2', key: '1q8mjw' }],
    ['path', { d: 'm6.34 17.66-1.41 1.41', key: '1m8zz5' }],
    ['path', { d: 'm19.07 4.93-1.41 1.41', key: '1shlcs' }],
]);
export const Tags = createIcon('Tags', [
    ['path', { d: 'm15 5 6.3 6.3a2.4 2.4 0 0 1 0 3.4L17 19', key: '1cbfv1' }],
    [
        'path',
        {
            d: 'M9.586 5.586A2 2 0 0 0 8.172 5H3a1 1 0 0 0-1 1v5.172a2 2 0 0 0 .586 1.414L8.29 18.29a2.426 2.426 0 0 0 3.42 0l3.58-3.58a2.426 2.426 0 0 0 0-3.42z',
            key: '135mg7',
        },
    ],
    ['circle', { cx: '6.5', cy: '9.5', r: '.5', fill: 'currentColor', key: '5pm5xn' }],
]);
export const Trash2 = createIcon('Trash2', [
    ['path', { d: 'M3 6h18', key: 'd0wm0j' }],
    ['path', { d: 'M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6', key: '4alrt4' }],
    ['path', { d: 'M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2', key: 'v07s0e' }],
    ['line', { x1: '10', x2: '10', y1: '11', y2: '17', key: '1uufr5' }],
    ['line', { x1: '14', x2: '14', y1: '11', y2: '17', key: 'xtxkd' }],
]);
export const TriangleAlert = createIcon('TriangleAlert', [
    [
        'path',
        {
            d: 'm21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3',
            key: 'wmoenq',
        },
    ],
    ['path', { d: 'M12 9v4', key: 'juzpu7' }],
    ['path', { d: 'M12 17h.01', key: 'p32p05' }],
]);
export const Upload = createIcon('Upload', [
    ['path', { d: 'M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4', key: 'ih7n3h' }],
    ['polyline', { points: '17 8 12 3 7 8', key: 't8dd8p' }],
    ['line', { x1: '12', x2: '12', y1: '3', y2: '15', key: 'widbto' }],
]);
export const Users = createIcon('Users', [
    ['path', { d: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2', key: '1yyitq' }],
    ['circle', { cx: '9', cy: '7', r: '4', key: 'nufk8' }],
    ['path', { d: 'M22 21v-2a4 4 0 0 0-3-3.87', key: 'kshegd' }],
    ['path', { d: 'M16 3.13a4 4 0 0 1 0 7.75', key: '1da9ce' }],
]);
export const X = createIcon('X', [
    ['path', { d: 'M18 6 6 18', key: '1bl5f8' }],
    ['path', { d: 'm6 6 12 12', key: 'd8bk6v' }],
]);
