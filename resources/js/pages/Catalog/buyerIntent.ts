import { useCallback, useEffect, useRef } from 'react';

type Extra = { product_id?: number; query?: string };
type Send = (eventType: string, extra?: Extra) => void;

const SEARCH_PAUSE = 600;

/**
 * Decides which of a buyer's actions are worth an event: a product counts as
 * viewed once, a search once the buyer stops typing, and an add to cart when
 * a product goes from none to some.
 */
export function buyerIntent(send: Send) {
    const viewed = new Set<number>();
    let inCart: ReadonlyMap<number, number> = new Map();
    return {
        hasViewed: (productID: number) => viewed.has(productID),
        view(productID: number) {
            if (viewed.has(productID)) return;
            viewed.add(productID);
            send('product_view', { product_id: productID });
        },
        /** Answers how to forget the search, for when the buyer keeps typing. */
        search(query: string) {
            const term = query.trim();
            if (term.length < 2) return undefined;
            const timer = setTimeout(() => send('search', { query: term }), SEARCH_PAUSE);
            return () => clearTimeout(timer);
        },
        cart(packs: ReadonlyMap<number, number>) {
            for (const [productID, count] of packs) {
                if (count > 0 && !((inCart.get(productID) ?? 0) > 0)) send('add_to_cart', { product_id: productID });
            }
            inCart = packs;
        },
    };
}

// post sends one event. The server deduplicates per buyer session cookie, so
// firing generously is safe; failures are ignored because analytics must
// never break the catalog.
function post(token: string, eventType: string, extra?: Extra) {
    const csrf = document.querySelector('meta[name="csrf-token"]')?.getAttribute('content') ?? '';
    fetch(`/c/${token}/events`, {
        method: 'POST',
        headers: {
            'Content-Type': 'application/json',
            ...(csrf ? { 'X-CSRF-TOKEN': csrf } : {}),
        },
        body: JSON.stringify({ event_type: eventType, ...extra }),
        keepalive: true,
    }).catch(() => undefined);
}

/**
 * Reports what a buyer does on a share link. Give the answer to each product
 * card as it mounts and unmounts. A null token (the demo) reports nothing, and
 * a locked link only that it was opened.
 */
export function useBuyerIntent({
    token,
    locked,
    query,
    productPacks,
}: {
    token: string | null;
    locked: boolean;
    query: string;
    productPacks: ReadonlyMap<number, number>;
}) {
    const tokenRef = useRef(token);
    tokenRef.current = token;
    const intentRef = useRef<ReturnType<typeof buyerIntent> | null>(null);
    intentRef.current ??= buyerIntent((...event) => {
        if (tokenRef.current !== null) post(tokenRef.current, ...event);
    });
    const intent = intentRef.current;
    const observerRef = useRef<IntersectionObserver | null>(null);
    const cardsRef = useRef<Map<number, HTMLElement>>(new Map());

    useEffect(() => {
        if (token !== null) post(token, 'link_open');
    }, [token]);

    useEffect(() => {
        if (locked) return;
        const cards = cardsRef.current;
        const observer = new IntersectionObserver(
            (entries) => {
                for (const entry of entries) {
                    if (!entry.isIntersecting) continue;
                    const id = Number((entry.target as HTMLElement).dataset.productId);
                    if (!id) continue;
                    observer.unobserve(entry.target);
                    cards.delete(id);
                    intent.view(id);
                }
            },
            { threshold: 0.25 },
        );
        observerRef.current = observer;
        for (const card of cards.values()) observer.observe(card);
        return () => {
            observer.disconnect();
            observerRef.current = null;
        };
    }, [intent, locked]);

    useEffect(() => (locked ? undefined : intent.search(query)), [intent, locked, query]);

    useEffect(() => {
        if (!locked) intent.cart(productPacks);
    }, [intent, locked, productPacks]);

    return useCallback(
        (productID: number, card: HTMLElement | null) => {
            const cards = cardsRef.current;
            const previous = cards.get(productID);
            if (previous === card) return;
            if (previous) {
                observerRef.current?.unobserve(previous);
                cards.delete(productID);
            }
            if (card === null || intent.hasViewed(productID)) return;
            cards.set(productID, card);
            observerRef.current?.observe(card);
        },
        [intent],
    );
}
