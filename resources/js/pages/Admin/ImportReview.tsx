import { useForm } from '@inertiajs/react';
import type { ReactNode, SubmitEvent } from 'react';
import { AdminShell, adminUrl, type Workspace } from '../../components/Admin';
import { Button } from '../../components/ui';
import { formatMoney } from '../../lib/money';

type Price = { units_per_pack: number; unit_price_cents: string; pack_price_cents: string | null };
type Named = { sku: string; name: string };
type PriceChange = Named & {
    list: { name: string; currency: string } | null;
    tier: string;
    from: Price;
    to: Price;
    permille: number;
};
type Listed<T> = { count: number; rows: T[] };
type Summary = {
    products: number;
    new_products: number;
    new_prices: number;
    price_changes: Listed<PriceChange>;
    missing: Listed<Named>;
    inactive: Listed<Named>;
    rejected: Listed<{ row: number; sku?: string; message: string }>;
    version: string;
};

const SHOWN = 5;
/** A price that moves this much is more often a typo than an increase. */
const BIG_JUMP = 500;

const plural = (count: number, one: string, many: string) => (count === 1 ? `1 ${one}` : `${count} ${many}`);

function percent(permille: number) {
    const value = new Intl.NumberFormat('es-AR', { maximumFractionDigits: 1 }).format(Math.abs(permille) / 10);
    return `${permille < 0 ? '−' : '+'}${value}%`;
}

function priceText({ units_per_pack, unit_price_cents, pack_price_cents }: Price, currency: string) {
    if (pack_price_cents !== null) return `${formatMoney(pack_price_cents, currency)} por pack`;
    return `${formatMoney(unit_price_cents, currency)}${units_per_pack > 1 ? ' c/u' : ''}`;
}

/** The first rows of a list, and the rest behind a tap. */
function Rows<T>({ list, shown = SHOWN, row }: { list: Listed<T>; shown?: number; row: (item: T) => ReactNode }) {
    const items = (rows: T[], offset: number) => (
        <ul className="divide-y divide-white/5">
            {rows.map((item, index) => (
                <li key={offset + index} className="py-2.5 text-sm">
                    {row(item)}
                </li>
            ))}
        </ul>
    );
    const rest = list.count - shown;
    return (
        <>
            {shown > 0 && items(list.rows.slice(0, shown), 0)}
            {rest > 0 && (
                <details>
                    <summary className="cursor-pointer py-1 text-sm text-neutral-300 max-lg:py-3">
                        {shown > 0 ? `Ver ${rest === 1 ? 'el otro' : `los otros ${rest}`}` : 'Ver cuáles'}
                    </summary>
                    {items(list.rows.slice(shown), shown)}
                    {list.count > list.rows.length && (
                        <p className="admin-muted">Y {list.count - list.rows.length} más.</p>
                    )}
                </details>
            )}
        </>
    );
}

const productRow = ({ sku, name }: Named) => (
    <span className="[overflow-wrap:anywhere] text-neutral-300">
        {name} <span className="text-neutral-500">{sku}</span>
    </span>
);

export default function ImportReview({
    workspace,
    review,
    list,
    summary,
}: {
    workspace: Workspace;
    review: { id: number; filename: string };
    list: { name: string; currency: string };
    summary: Summary;
}) {
    const form = useForm({ review_id: review.id, hide_missing: false, version: '' });
    const { price_changes: changes, missing, inactive, rejected } = summary;
    const added = [
        summary.new_products > 0 && plural(summary.new_products, 'producto nuevo', 'productos nuevos'),
        summary.new_prices > 0 &&
            plural(summary.new_prices, 'precio que no tenías cargado', 'precios que no tenías cargados'),
    ].filter(Boolean);

    function submit(event: SubmitEvent) {
        event.preventDefault();
        // Read at submit: after an error the page comes back with a fresh summary.
        form.transform((data) => ({ ...data, version: summary.version }));
        form.post(adminUrl(workspace, 'imports'));
    }

    return (
        <AdminShell workspace={workspace} section="imports" title="Revisá los cambios" menu={false}>
            <form className="grid max-w-2xl gap-4" onSubmit={submit}>
                <p className="admin-context [overflow-wrap:anywhere]">
                    Todavía no se cambió nada. {review.filename} trae{' '}
                    {plural(summary.products, 'producto', 'productos')} para la lista {list.name}.
                </p>
                <section className="admin-panel gap-2!">
                    <h2>
                        {changes.count === 0
                            ? 'Ningún precio cambia'
                            : plural(changes.count, 'precio cambia', 'precios cambian')}
                    </h2>
                    <Rows
                        list={changes}
                        row={(change) => (
                            <div className="grid gap-1">
                                <span className="[overflow-wrap:anywhere] text-white">
                                    {change.name}{' '}
                                    <span className="text-neutral-500">
                                        {change.sku}
                                        {change.tier !== 'Unidad' && ` · ${change.tier}`}
                                        {change.list && ` · Lista ${change.list.name}`}
                                    </span>
                                </span>
                                <span className="flex flex-wrap items-baseline gap-x-2 text-neutral-400 tabular-nums">
                                    <span>{priceText(change.from, (change.list ?? list).currency)}</span>
                                    <span aria-label="pasa a">→</span>
                                    <strong className="font-medium text-white">
                                        {priceText(change.to, (change.list ?? list).currency)}
                                    </strong>
                                    {change.permille !== 0 && (
                                        <span
                                            className={
                                                Math.abs(change.permille) >= BIG_JUMP ? 'font-medium text-red-400' : ''
                                            }
                                        >
                                            {percent(change.permille)}
                                        </span>
                                    )}
                                </span>
                            </div>
                        )}
                    />
                    {added.length > 0 && <p className="text-sm text-neutral-300">Se suman {added.join(' y ')}.</p>}
                </section>
                {rejected.count > 0 && (
                    <section className="admin-panel gap-2!">
                        <h2 className="text-red-400!">
                            {plural(
                                rejected.count,
                                'fila tiene un error y no entra',
                                'filas tienen errores y no entran',
                            )}
                        </h2>
                        <Rows
                            list={rejected}
                            row={(error) => (
                                <span className="text-neutral-300">
                                    Fila {error.row}
                                    {error.sku ? ` (${error.sku})` : ''}: {error.message}
                                </span>
                            )}
                        />
                    </section>
                )}
                {missing.count > 0 && (
                    <section className="admin-panel gap-2!">
                        <h2>{plural(missing.count, 'producto no está', 'productos no están')} en la planilla</h2>
                        <Rows list={missing} shown={0} row={productRow} />
                        <label className="flex min-h-11 cursor-pointer items-center gap-3 text-sm text-neutral-200">
                            <input
                                type="checkbox"
                                className="size-5 shrink-0 accent-emerald-400"
                                checked={form.data.hide_missing}
                                onChange={(event) => form.setData('hide_missing', event.target.checked)}
                            />
                            {missing.count === 1 ? 'Dejar de mostrarlo' : 'Dejar de mostrarlos'} en el catálogo
                        </label>
                    </section>
                )}
                {inactive.count > 0 && (
                    <section className="admin-panel gap-2!">
                        <h2>
                            {plural(inactive.count, 'producto sigue oculto', 'productos siguen ocultos')} aunque{' '}
                            {inactive.count === 1 ? 'esté' : 'estén'} en la planilla
                        </h2>
                        <Rows list={inactive} shown={0} row={productRow} />
                    </section>
                )}
                {form.errors.version && (
                    <p className="admin-error" role="alert">
                        {form.errors.version}
                    </p>
                )}
                <div className="admin-save-bar flex gap-3">
                    <Button
                        variant="primary"
                        type="submit"
                        className="max-lg:h-11! max-sm:flex-1"
                        disabled={form.processing}
                    >
                        Importar
                    </Button>
                    <Button
                        type="button"
                        className="max-lg:h-11!"
                        disabled={form.processing}
                        onClick={() => form.delete(adminUrl(workspace, `import-reviews/${review.id}`))}
                    >
                        Cancelar
                    </Button>
                </div>
            </form>
        </AdminShell>
    );
}
