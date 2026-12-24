import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { buyerIntent } from './buyerIntent';

const send = vi.fn();
let intent: ReturnType<typeof buyerIntent>;

beforeEach(() => {
    vi.useFakeTimers();
    send.mockReset();
    intent = buyerIntent(send);
});
afterEach(() => {
    vi.useRealTimers();
});

test('a product counts as viewed once', () => {
    expect(intent.hasViewed(7)).toBe(false);
    intent.view(7);
    intent.view(7);
    intent.view(8);
    expect(intent.hasViewed(7)).toBe(true);
    expect(send.mock.calls).toEqual([
        ['product_view', { product_id: 7 }],
        ['product_view', { product_id: 8 }],
    ]);
});

test('a search counts once the buyer stops typing', () => {
    intent.search('f');
    const forget = intent.search('fo');
    vi.advanceTimersByTime(599);
    forget?.();
    intent.search(' foco ');
    vi.advanceTimersByTime(600);
    expect(send.mock.calls).toEqual([['search', { query: 'foco' }]]);
});

test('an add to cart counts when a product goes from none to some', () => {
    intent.cart(new Map([[7, 1]]));
    intent.cart(new Map([[7, 3]]));
    intent.cart(
        new Map([
            [7, 0],
            [8, 2],
        ]),
    );
    intent.cart(new Map([[8, 2]]));
    intent.cart(
        new Map([
            [7, 1],
            [8, 2],
        ]),
    );
    expect(send.mock.calls.map(([, extra]) => extra.product_id)).toEqual([7, 8, 7]);
});
