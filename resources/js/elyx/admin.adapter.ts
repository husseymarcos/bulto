import type { Page } from '../components/Admin';

/**
 * A page of a paginated list. `middle` shows both links, `first` only
 * "Siguiente", `last` only "Anterior", and `only` a list that fits on one
 * page, where Pagination draws nothing.
 */
export function paginatedPage({
    scenario = 'middle',
}: {
    scenario?: 'middle' | 'first' | 'last' | 'only';
} = {}): Page<never> {
    const prev = scenario === 'middle' || scenario === 'last' ? '/admin/1/products?page=1' : null;
    const next = scenario === 'middle' || scenario === 'first' ? '/admin/1/products?page=3' : null;
    return { data: [], prev_page_url: prev, next_page_url: next };
}
