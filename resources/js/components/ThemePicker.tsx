import { Monitor, Moon, Sun } from 'lucide-react';
import { useEffect, useState } from 'react';

export function ThemePicker({ compact = false }: { compact?: boolean }) {
    const [theme, setTheme] = useState('system');
    useEffect(() => {
        setTheme(document.documentElement.dataset.theme ?? 'system');
    }, []);

    const Icon = theme === 'system' ? Monitor : theme === 'light' ? Sun : Moon;
    return (
        <label className="relative inline-flex h-9 shrink-0 items-center rounded-lg px-2.5 text-sm focus-within:ring-2 focus-within:ring-emerald-400 hover:bg-white/10">
            <Icon aria-hidden className="pointer-events-none size-4" />
            <select
                aria-label="Tema"
                title="Tema"
                className={
                    compact
                        ? 'absolute inset-0 w-full cursor-pointer text-neutral-100 opacity-0'
                        : 'ml-2 cursor-pointer bg-transparent outline-none'
                }
                value={theme}
                onChange={({ target }) => {
                    const value = target.value;
                    setTheme(value);
                    document.documentElement.dataset.theme = value;
                    const darkBar = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]');
                    if (darkBar) {
                        darkBar.media =
                            value === 'system' ? '(prefers-color-scheme: dark)' : value === 'dark' ? 'all' : 'not all';
                    }
                    try {
                        localStorage.setItem('bulto.theme', value);
                    } catch {
                        // The selection still applies when storage is disabled.
                    }
                }}
            >
                <option value="system">Sistema</option>
                <option value="light">Claro</option>
                <option value="dark">Oscuro</option>
            </select>
        </label>
    );
}
