import { Tooltip } from './Tooltip';
import { Monitor, Moon, Sun } from 'lucide-react';
import { useEffect, useState } from 'react';

const themes = [
    { value: 'system', label: 'Sistema', Icon: Monitor },
    { value: 'light', label: 'Claro', Icon: Sun },
    { value: 'dark', label: 'Oscuro', Icon: Moon },
] as const;

type Theme = (typeof themes)[number]['value'];

const listeners = new Set<(theme: Theme) => void>();

export function ThemePicker({ large = false }: { large?: boolean }) {
    const [theme, setTheme] = useState<Theme>('system');
    useEffect(() => {
        const current = document.documentElement.dataset.theme;
        if (themes.some(({ value }) => value === current)) setTheme(current as Theme);
        listeners.add(setTheme);
        return () => {
            listeners.delete(setTheme);
        };
    }, []);

    const index = themes.findIndex(({ value }) => value === theme);
    const next = themes[(index + 1) % themes.length];
    const label = `Tema: ${themes[index].label}. Cambiar a ${next.label.toLowerCase()}`;
    const button = (
        <button
            type="button"
            aria-label={label}
            onClick={() => apply(next.value)}
            className={`relative grid ${large ? 'size-11' : 'size-7'} shrink-0 cursor-pointer place-items-center rounded-lg text-neutral-400 transition hover:bg-white/5 hover:text-white focus-visible:ring-2 focus-visible:ring-emerald-400 focus-visible:outline-none active:scale-90`}
        >
            {themes.map(({ value, Icon }) => (
                <Icon
                    key={value}
                    aria-hidden
                    className={`absolute ${large ? 'size-5' : 'size-4'} transition duration-300 ease-out motion-reduce:transition-none ${
                        value === theme ? 'scale-100 rotate-0 opacity-100' : 'scale-50 -rotate-90 opacity-0'
                    }`}
                />
            ))}
        </button>
    );

    return large ? button : <Tooltip content={label}>{button}</Tooltip>;
}

function apply(value: Theme) {
    listeners.forEach((notify) => notify(value));
    document.documentElement.dataset.theme = value;
    const darkBar = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]');
    if (darkBar) {
        darkBar.media = value === 'system' ? '(prefers-color-scheme: dark)' : value === 'dark' ? 'all' : 'not all';
    }
    try {
        localStorage.setItem('bulto.theme', value);
    } catch {
        // The selection still applies when storage is disabled.
    }
}
