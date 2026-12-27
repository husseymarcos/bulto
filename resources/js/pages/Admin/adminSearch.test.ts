import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, test } from 'vitest';
import { CuratedProductPicker } from './Links';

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
