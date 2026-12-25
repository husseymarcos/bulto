import { normalize } from '../../lib/search';

export type ClientOrder = 'recent' | 'quiet' | 'frequent';

export type SearchableClient = {
    name: string;
    phone_display: string;
    orders: number;
};

export type IndexedClient<T extends SearchableClient> = {
    client: T;
    normalizedName: string;
    phoneDigits: string;
};

/** Precomputes normalized name and phone digits once per client list. */
export function indexClients<T extends SearchableClient>(clients: T[]): IndexedClient<T>[] {
    return clients.map((client) => ({
        client,
        normalizedName: normalize(client.name),
        phoneDigits: client.phone_display.replace(/\D/g, ''),
    }));
}

export function filterIndexedClients<T extends SearchableClient>(
    clients: T[],
    indexed: IndexedClient<T>[],
    needle: string,
): T[] {
    if (needle === '') return clients;
    const digits = /^[\d\s+()-]+$/.test(needle) ? needle.replace(/\D/g, '') : '';
    const found: T[] = [];
    for (const entry of indexed) {
        if (entry.normalizedName.includes(needle) || (digits !== '' && entry.phoneDigits.includes(digits))) {
            found.push(entry.client);
        }
    }
    return found;
}

export function orderClients<T extends Pick<SearchableClient, 'orders'>>(clients: T[], order: ClientOrder): T[] {
    // The server sends the most recent first.
    if (order === 'quiet') return [...clients].reverse();
    if (order === 'frequent') return [...clients].sort((a, b) => b.orders - a.orders);
    return clients;
}
