import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, test } from 'vitest';
import { normalize } from '../../lib/search';
import { CuratedProductPicker } from './Links';
import { filterIndexedClients, indexClients, orderClients } from './clientSearch';

const clients = [
    { key: '1', name: 'Ferretería San Martín', phone_display: '+54 9 11 4555-0101', orders: 3 },
    { key: '2', name: 'Corralón Ñandú', phone_display: '+54 9 351 600-2200', orders: 12 },
    { key: '3', name: 'Pinturería Norte', phone_display: '+54 9 11 4999-8877', orders: 7 },
];

test('indexClients + filterIndexedClients matches accents and formatted phone digits', () => {
    const indexed = indexClients(clients);
    expect(filterIndexedClients(clients, indexed, '')).toBe(clients);
    expect(filterIndexedClients(clients, indexed, normalize('ferreteria')).map((c) => c.key)).toEqual(['1']);
    expect(filterIndexedClients(clients, indexed, normalize('nandu')).map((c) => c.key)).toEqual(['2']);
    expect(filterIndexedClients(clients, indexed, normalize('351-600')).map((c) => c.key)).toEqual(['2']);
    expect(filterIndexedClients(clients, indexed, normalize('+54 9 11')).map((c) => c.key)).toEqual(['1', '3']);
});

test('orderClients sorts without mutating the filtered array', () => {
    const snapshot = [...clients];
    expect(orderClients(clients, 'recent')).toBe(clients);
    expect(orderClients(clients, 'quiet').map((c) => c.key)).toEqual(['3', '2', '1']);
    expect(orderClients(clients, 'frequent').map((c) => c.key)).toEqual(['2', '3', '1']);
    expect(clients).toEqual(snapshot);
});

test('CuratedProductPicker shows one server page of 50 checkboxes with a Mostrar más button', () => {
    // The server sends a single page; the picker no longer holds the catalog.
    const products = Array.from({ length: 50 }, (_, i) => ({
        id: i + 1,
        name: `Tornillo hexagonal ${i + 1}`,
        sku: `TOR-${String(i + 1).padStart(5, '0')}`,
    }));

    const html = renderToStaticMarkup(
        createElement(CuratedProductPicker, {
            products,
            hasMore: true,
            selected: [1, 2],
            query: '',
            loadingProducts: false,
            productsError: false,
            onRetry: () => {},
            onQueryChange: () => {},
            onShowMore: () => {},
            onToggle: () => {},
        }),
    );

    const checkboxes = html.match(/type="checkbox"/g) ?? [];
    expect(checkboxes).toHaveLength(50);
    expect(html).toContain('Mostrar más');
    expect(html).toContain('Productos de la selección (2/20, mínimo 5)');
});

test('CuratedProductPicker keeps picks and selections listed whatever the server search returned', () => {
    const cable = { id: 1, name: 'Cable canon 3 m', sku: 'CAB-01' };
    const tacho = { id: 2, name: 'Tacho LED Ñandú', sku: 'PAR-54' };

    // The server already filtered by query: products holds only the hit.
    // The stored pick rides along separately and stays removable.
    const filteredHtml = renderToStaticMarkup(
        createElement(CuratedProductPicker, {
            products: [tacho],
            pickedProducts: [cable],
            selected: [1, 2],
            query: 'nandu',
            loadingProducts: false,
            productsError: false,
            onRetry: () => {},
            onQueryChange: () => {},
            onShowMore: () => {},
            onToggle: () => {},
        }),
    );

    expect(filteredHtml.match(/type="checkbox"/g) ?? []).toHaveLength(2);
    expect(filteredHtml.match(/checked=""/g) ?? []).toHaveLength(2);
    expect(filteredHtml).toContain('CAB-01');
    expect(filteredHtml).toContain('PAR-54');
    expect(filteredHtml).toContain('Productos de la selección (2/20, mínimo 5)');

    // A search with no hits still lists a selection made on an earlier page.
    const emptyHtml = renderToStaticMarkup(
        createElement(CuratedProductPicker, {
            products: [],
            selectedProducts: [cable],
            selected: [1],
            query: 'inexistente',
            loadingProducts: false,
            productsError: false,
            onRetry: () => {},
            onQueryChange: () => {},
            onShowMore: () => {},
            onToggle: () => {},
        }),
    );

    expect(emptyHtml.match(/type="checkbox"/g) ?? []).toHaveLength(1);
    expect(emptyHtml).toContain('CAB-01');
    expect(emptyHtml).toContain('Ningún producto coincide con la búsqueda.');
    expect(emptyHtml).toContain('Productos de la selección (1/20, mínimo 5)');
});
