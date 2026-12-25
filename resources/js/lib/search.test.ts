import { expect, test } from 'vitest';
import examples from '../../../catalogsearch/testdata/examples.json';
import { indexSearch, search, searchIndexed, searchText, searchWords } from './search';

const products = [
    { sku: 'CAB-01', name: 'Cable canon 3 m', category: 'Accesorios', description: 'Para consola DMX' },
    { sku: 'CON-192', name: 'Consola DMX 192 canales', category: 'Controladores', description: null },
    { sku: 'PAR-54', name: 'Tacho LED Ñandú', category: 'Iluminación', description: null },
];
const find = (query: string) =>
    search(products, searchWords(query), (p) => searchText(p, p.category)).map((p) => p.sku);

test('finds every word in any order, names before descriptions', () => {
    expect(find('dmx consola')).toEqual(['CON-192', 'CAB-01']);
    expect(find('consolas 192')).toEqual(['CON-192']);
    expect(find('consola tacho')).toEqual([]);
});

test('ignores accents and looks at SKU and category', () => {
    expect(find('ñandu')).toEqual(['PAR-54']);
    expect(find('ILUMINACION')).toEqual(['PAR-54']);
    expect(find('par-5')).toEqual(['PAR-54']);
});

test('a blank search matches everything', () => {
    expect(find('  ')).toHaveLength(3);
});

test.each(examples.searches)('finds what the Go search finds: $query', ({ query, finds }) => {
    const found = search(examples.products, searchWords(query), (p) => searchText(p, p.category ?? ''));
    expect(found.map((p) => p.sku).sort()).toEqual([...finds].sort());
});

test('searchIndexed matches search results and returns the original array on blank queries', () => {
    const indexed = indexSearch(products, (p) => searchText(p, p.category));
    expect(searchIndexed(products, indexed, searchWords('  '))).toBe(products);
    expect(searchIndexed(products, indexed, searchWords('dmx consola')).map((p) => p.sku)).toEqual([
        'CON-192',
        'CAB-01',
    ]);
    expect(searchIndexed(products, indexed, searchWords('ñandu')).map((p) => p.sku)).toEqual(['PAR-54']);
});
