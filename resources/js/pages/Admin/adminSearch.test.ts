import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, test } from 'vitest';
import { normalize } from '../../lib/search';
import { CuratedProductPicker, pickerPageSize } from './Links';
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

test('CuratedProductPicker windows a 5,000-product catalog to 50 checkboxes with a Mostrar más button', () => {
    const products = Array.from({ length: 5000 }, (_, i) => ({
        id: i + 1,
        name: `Tornillo hexagonal ${i + 1}`,
        sku: `TOR-${String(i + 1).padStart(5, '0')}`,
    }));

    const html = renderToStaticMarkup(
        createElement(CuratedProductPicker, {
            products,
            selected: [1, 2, 4999],
            query: '',
            limit: pickerPageSize,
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
    expect(html).toContain('Mostrar más (4950)');
    expect(html).toContain('Productos de la selección (3/20, mínimo 5)');
});

test('CuratedProductPicker filters by query while keeping full selected count in legend', () => {
    const products = [
        { id: 1, name: 'Cable canon 3 m', sku: 'CAB-01' },
        { id: 2, name: 'Tacho LED Ñandú', sku: 'PAR-54' },
        { id: 3, name: 'Consola DMX 192', sku: 'CON-192' },
    ];

    const filteredHtml = renderToStaticMarkup(
        createElement(CuratedProductPicker, {
            products,
            selected: [1, 2],
            query: 'nandu',
            limit: pickerPageSize,
            loadingProducts: false,
            productsError: false,
            onRetry: () => {},
            onQueryChange: () => {},
            onShowMore: () => {},
            onToggle: () => {},
        }),
    );

    expect(filteredHtml.match(/type="checkbox"/g) ?? []).toHaveLength(1);
    expect(filteredHtml).toContain('checked=""');
    expect(filteredHtml).toContain('Productos de la selección (2/20, mínimo 5)');
    expect(filteredHtml).not.toContain('CAB-01');

    const emptyHtml = renderToStaticMarkup(
        createElement(CuratedProductPicker, {
            products,
            selected: [1, 2],
            query: 'inexistente',
            limit: pickerPageSize,
            loadingProducts: false,
            productsError: false,
            onRetry: () => {},
            onQueryChange: () => {},
            onShowMore: () => {},
            onToggle: () => {},
        }),
    );

    expect(emptyHtml.match(/type="checkbox"/g) ?? []).toHaveLength(0);
    expect(emptyHtml).toContain('Ningún producto coincide con la búsqueda.');
    expect(emptyHtml).toContain('Productos de la selección (2/20, mínimo 5)');
});
