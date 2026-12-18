import './tailwind.css';
import './render-fixes.css';
import type { ReactNode } from 'react';

// @inertiajs/core reads the navigation entry from the Performance API as it
// loads; Elyx's render has no such entries, so answer with none, as a fresh
// page load does.
if (typeof performance !== 'undefined' && typeof performance.getEntriesByType !== 'function') {
    Object.defineProperty(performance, 'getEntriesByType', { value: () => [], configurable: true });
}

export function RenderRoot({ colorScheme, children }: { colorScheme: 'light' | 'dark'; children: ReactNode }) {
    return (
        <div lang="es-AR" className="font-sans antialiased" style={{ colorScheme }}>
            {children}
        </div>
    );
}
