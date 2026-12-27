import type { ResolvedComponent } from '@inertiajs/react';

const pages = import.meta.glob<{ default?: ResolvedComponent }>('./pages/**/*.tsx');

/** Loads the React page component Inertia names, lazily splitting each page. */
export async function resolvePage(name: string): Promise<ResolvedComponent> {
    const load = pages[`./pages/${name}.tsx`];
    if (!load) {
        throw new Error(`Page not found: ${name}`);
    }
    const module = await load();
    return module.default ?? (module as unknown as ResolvedComponent);
}
