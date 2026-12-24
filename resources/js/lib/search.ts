// Product search as people type it on a phone: any word order, no accents,
// singular or plural, half a SKU. The admin's Go search (catalogsearch)
// applies the same rules, and its testdata/examples.json holds both to them.

/** What people type for the symbols a wholesaler's sheet is full of, as Go's str.ASCII spells them. */
const typed: Record<string, string> = {
    '×': 'x',
    '÷': '/',
    '⁄': '/',
    '°': 'deg',
    '″': '"',
    '′': "'",
    '“': '"',
    '”': '"',
    '‘': "'",
    '’': "'",
    '‐': '-',
    '‑': '-',
    '‒': '-',
    '–': '-',
    '—': '-',
    '−': '-',
    ß: 'ss',
    æ: 'ae',
    œ: 'oe',
    ø: 'o',
    đ: 'd',
    ł: 'l',
};
const symbols = new RegExp(`[${Object.keys(typed).join('')}]`, 'g');

export function normalize(text: string): string {
    const spell = (value: string) => value.replace(symbols, (symbol) => typed[symbol]);
    // Twice: ″ is lost when decomposing, and ½ only then becomes 1⁄2.
    return spell(spell(text.toLowerCase()).normalize('NFKD').replace(/\p{M}/gu, '')).toLowerCase();
}

/** The words a product must contain, all of them. A final "s" is dropped so a plural finds the singular. */
export function searchWords(query: string): string[] {
    return normalize(query)
        .split(/\s+/)
        .filter(Boolean)
        .map((word) => (word.length > 3 ? word.replace(/s$/, '') : word));
}

/** A product's text ready to search: what names it, and everything else about it. */
export type SearchText = { title: string; rest: string };

export function searchText(
    product: { sku: string; name: string; description?: string | null },
    category = '',
): SearchText {
    return {
        title: normalize(`${product.sku} ${product.name}`),
        rest: normalize(`${category} ${product.description ?? ''}`),
    };
}

/** The items that contain every word, those that match by name or SKU first. No words matches everything. */
export function search<T>(items: T[], words: string[], textOf: (item: T) => SearchText): T[] {
    if (words.length === 0) return items;
    const named: T[] = [];
    const related: T[] = [];
    for (const item of items) {
        const { title, rest } = textOf(item);
        if (words.every((word) => title.includes(word))) named.push(item);
        else if (words.every((word) => title.includes(word) || rest.includes(word))) related.push(item);
    }
    return [...named, ...related];
}
