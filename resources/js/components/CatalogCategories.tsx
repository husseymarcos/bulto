import { Check, List } from 'lucide-react';
import { useEffect, useRef } from 'react';
import { CloseButton, Sheet, focus } from './Catalog';

export type CategoryOption = { id: number; name: string; count: number };

/** Past this many the row of chips hides most of them, so the whole list gets its own button or column. */
const FEW = 5;

export const manyCategories = (total: number) => total > FEW;

function CategoryList({
    options,
    selected,
    onSelect,
}: {
    options: CategoryOption[];
    selected: number;
    onSelect: (id: number) => void;
}) {
    return (
        <ul className="grid gap-0.5">
            {options.map((option) => {
                const on = option.id === selected;
                return (
                    <li key={option.id}>
                        <button
                            type="button"
                            aria-pressed={on}
                            onClick={() => onSelect(option.id)}
                            className={`flex min-h-12 w-full cursor-pointer items-center gap-3 rounded-lg px-3 py-2 text-left text-[15px] transition-colors lg:min-h-9 lg:py-1.5 lg:text-sm ${focus} ${
                                on ? 'gloss-raised text-white' : 'text-neutral-300 hover:bg-white/5 hover:text-white'
                            }`}
                        >
                            <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{option.name}</span>
                            {on && <Check className="size-4 shrink-0 text-emerald-400 lg:hidden" aria-hidden />}
                            <span className="text-sm text-neutral-500 tabular-nums lg:text-xs">{option.count}</span>
                        </button>
                    </li>
                );
            })}
        </ul>
    );
}

/** All categories beside the products, on wide screens. */
export function CategoryColumn(props: { options: CategoryOption[]; selected: number; onSelect: (id: number) => void }) {
    return (
        <nav
            aria-label="Categorías"
            className="sticky top-32 -ml-3 max-h-[calc(100dvh-9rem)] self-start overflow-y-auto overscroll-contain pb-4 [scrollbar-width:thin] max-lg:hidden"
        >
            <CategoryList {...props} />
        </nav>
    );
}

/** The row of chips. With many categories it starts with a fixed button that lists them all. */
export function CategoryBar({
    options,
    selected,
    onSelect,
    onOpenAll,
}: {
    options: CategoryOption[];
    selected: number;
    onSelect: (id: number) => void;
    /** Opens the whole list; unset when the row is short enough on its own. */
    onOpenAll?: () => void;
}) {
    const many = onOpenAll !== undefined;
    const row = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const chip = row.current?.querySelector<HTMLElement>('[aria-pressed=true]');
        if (row.current && chip) row.current.scrollTo({ left: chip.offsetLeft - 16 });
    }, [selected]);
    return (
        <div className={`-mx-4 flex min-w-0 items-center ${many ? 'pl-4 lg:hidden' : ''}`}>
            {many && (
                <button
                    type="button"
                    aria-haspopup="dialog"
                    onClick={onOpenAll}
                    className={`gloss-raised flex h-10 shrink-0 cursor-pointer items-center gap-2 rounded-lg px-3 text-sm font-medium text-white ${focus}`}
                >
                    <List className="size-4" aria-hidden /> Categorías
                </button>
            )}
            <div
                ref={row}
                role="group"
                aria-label="Filtrar por categoría"
                className={`relative flex min-w-0 flex-1 gap-1 overflow-x-auto pr-10 [mask-image:linear-gradient(to_right,transparent,black_0.75rem,black_calc(100%-2.5rem),transparent)] [scrollbar-width:none] ${
                    many ? 'pl-2' : 'pl-4'
                }`}
            >
                {options.map((option) => {
                    const on = option.id === selected;
                    return (
                        <button
                            key={option.id}
                            type="button"
                            aria-pressed={on}
                            onClick={() => onSelect(option.id)}
                            className={`h-10 shrink-0 cursor-pointer rounded-lg px-3 text-sm transition-colors ${focus} ${
                                on
                                    ? 'gloss-raised text-white'
                                    : 'text-neutral-400 hover:bg-white/5 hover:text-neutral-100'
                            }`}
                        >
                            {option.name} ({option.count})
                        </button>
                    );
                })}
            </div>
        </div>
    );
}

/** The whole list, over the page. It lives outside the header, whose blur would trap it. */
export function CategorySheet({
    open,
    onClose,
    options,
    selected,
    onSelect,
}: {
    open: boolean;
    onClose: () => void;
    options: CategoryOption[];
    selected: number;
    onSelect: (id: number) => void;
}) {
    return (
        <Sheet open={open} onClose={onClose} label="Categorías">
            <div className="sticky top-0 z-10 flex items-center justify-between bg-neutral-900 px-5 pt-3 pb-2">
                <h2 className="text-base font-semibold text-white">Categorías</h2>
                <CloseButton onClick={onClose} />
            </div>
            <div className="px-2 pb-4">
                <CategoryList
                    options={options}
                    selected={selected}
                    onSelect={(id) => {
                        onSelect(id);
                        onClose();
                    }}
                />
            </div>
        </Sheet>
    );
}
