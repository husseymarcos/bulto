import { router } from '@inertiajs/react';
import { useEffect, useRef, useState } from 'react';
import { SearchInput } from './ui';

/** Searches the products of a paginated admin page on the server, as the member types. */
export function ProductSearch({ url, search, className = '' }: { url: string; search: string; className?: string }) {
    const [query, setQuery] = useState(search);
    const lastSent = useRef<string | null>(null);

    useEffect(() => {
        if (lastSent.current !== null && search.trim() === lastSent.current) {
            lastSent.current = null;
            return;
        }
        lastSent.current = null;
        setQuery(search);
    }, [search]);

    useEffect(() => {
        const trimmed = query.trim();
        if (trimmed === search.trim()) return;
        const timer = setTimeout(() => {
            lastSent.current = trimmed;
            router.get(url, trimmed ? { q: trimmed } : {}, {
                preserveState: true,
                preserveScroll: true,
                replace: true,
            });
        }, 250);
        return () => clearTimeout(timer);
    }, [url, query, search]);
    return (
        <SearchInput
            label="Buscar producto por nombre, SKU o categoría"
            placeholder="Buscar por nombre o SKU"
            maxLength={100}
            className={`max-lg:h-11! max-lg:text-base! ${className}`}
            value={query}
            onChange={(event) => setQuery(event.target.value)}
        />
    );
}
