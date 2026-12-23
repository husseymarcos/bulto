import { router } from '@inertiajs/react';
import { useEffect, useState } from 'react';
import { SearchInput } from './ui';

/** Searches the products of a paginated admin page on the server, as the member types. */
export function ProductSearch({ url, search, className = '' }: { url: string; search: string; className?: string }) {
    const [query, setQuery] = useState(search);
    useEffect(() => {
        if (query.trim() === search.trim()) return;
        const timer = setTimeout(
            () =>
                router.get(url, query.trim() ? { q: query.trim() } : {}, {
                    preserveState: true,
                    preserveScroll: true,
                    replace: true,
                }),
            250,
        );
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
