// app.css compiled by Tailwind: run `node resources/js/elyx/build-css.mjs`.
import './tailwind.css';
import './render-fixes.css';
import type { ReactNode } from 'react';

// @inertiajs/core reads the navigation entry from the Performance API as it
// loads; Elyx's render has no such entries, so answer with none, as a fresh
// page load does.
if (typeof performance !== 'undefined' && typeof performance.getEntriesByType !== 'function') {
    Object.defineProperty(performance, 'getEntriesByType', { value: () => [], configurable: true });
}

// Wraps every Elyx render of the components in resources/js/components, as
// resources/views/app.html and resources/js/app.tsx do for every page: the
// Tailwind theme in app.css (compiled into tailwind.css), the light or dark scheme that app.css's
// light-dark() colors follow (ThemePicker's data-theme in the app), Spanish
// copy and antialiased Geist text.
export function RenderRoot({ colorScheme, children }: { colorScheme: 'light' | 'dark'; children: ReactNode }) {
    return (
        <div lang="es-AR" className="font-sans antialiased" style={{ colorScheme }}>
            {children}
        </div>
    );
}
