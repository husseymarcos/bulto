import { useForm } from '@inertiajs/react';
import type { SubmitEvent } from 'react';
import { Upload } from 'lucide-react';
import { AdminShell, EmptyState, Field, adminUrl, type Page, type Workspace } from '../../components/Admin';
import { Button, Select } from '../../components/ui';
import { formatDateTime } from '../../lib/dates';

type PriceList = { id: number; name: string; currency: string };
type RowError = { row: number; sku?: string; message: string };
type CatalogImport = {
    id: number;
    filename: string;
    status: string;
    total_rows: number;
    imported_rows: number;
    failed_rows: number;
    errors: RowError[] | null;
    price_list_id: number;
    created_at: string;
};

export default function Import({
    workspace,
    lists,
    imports,
}: {
    workspace: Workspace;
    lists: PriceList[];
    imports: Page<CatalogImport>;
}) {
    const url = adminUrl(workspace, 'imports');
    const form = useForm({ file: null as File | null, price_list_id: lists.length === 1 ? String(lists[0].id) : '' });
    const { data, errors, setData, processing } = form;
    const listName = (id: number) => lists.find((list) => list.id === id)?.name ?? `#${id}`;

    function submit(event: SubmitEvent) {
        event.preventDefault();
        form.post(url, { forceFormData: true });
    }

    return (
        <AdminShell workspace={workspace} section="imports" title="Importar catálogo" create={null}>
            <div className="admin-editor">
                <form className="admin-editor" onSubmit={submit}>
                    <section className="admin-panel" aria-labelledby="import-file">
                        <h2 id="import-file">Archivo de precios</h2>
                        <p className="admin-muted">
                            CSV o Excel con columnas sku, name, category, stock_status, active, tier_label,
                            units_per_pack, min_packs y price. Los precios aceptan formato 1.234,56 y 1,234.56. Los SKUs
                            existentes se actualizan; los links ya compartidos no se rompen.
                        </p>
                        <div className="admin-fields">
                            <Field label="Archivo" error={errors.file}>
                                {(input) => (
                                    <input
                                        {...input}
                                        type="file"
                                        accept=".csv,.xlsx"
                                        required
                                        onChange={(event) => setData('file', event.target.files?.[0] ?? null)}
                                    />
                                )}
                            </Field>
                            <Field label="Lista de precios destino" error={errors.price_list_id}>
                                {(input) => (
                                    <Select
                                        {...input}
                                        required
                                        value={data.price_list_id}
                                        onChange={(event) => setData('price_list_id', event.target.value)}
                                    >
                                        <option value="">Elegí una lista</option>
                                        {lists.map((list) => (
                                            <option key={list.id} value={list.id}>
                                                {list.name} ({list.currency})
                                            </option>
                                        ))}
                                    </Select>
                                )}
                            </Field>
                        </div>
                    </section>
                    <div className="admin-actions">
                        <Button variant="primary" type="submit" disabled={processing || !data.file}>
                            Importar
                        </Button>
                    </div>
                </form>
                <section className="admin-panel" aria-labelledby="import-history">
                    <h2 id="import-history">Historial</h2>
                    {imports.data.length === 0 ? (
                        <EmptyState icon={Upload} title="Todavía no hay importaciones">
                            Subí un Excel o CSV con nombre, SKU y precio por presentación para cargar el catálogo de una
                            vez.
                        </EmptyState>
                    ) : (
                        <ul className="admin-register">
                            {imports.data.map((imp) => (
                                <li key={imp.id}>
                                    <div className="grid gap-1">
                                        <strong>{imp.filename}</strong>{' '}
                                        <span className="admin-muted">
                                            → {listName(imp.price_list_id)} · {imp.status} ·{' '}
                                            {formatDateTime(imp.created_at)}
                                        </span>
                                        <div className="admin-muted">
                                            Filas: {imp.imported_rows} importadas, {imp.failed_rows} rechazadas de{' '}
                                            {imp.total_rows} totales.
                                        </div>
                                        {imp.errors && imp.errors.length > 0 && (
                                            <ul>
                                                {imp.errors.map((err, index) => (
                                                    <li key={index} className="admin-error">
                                                        {err.row > 0 &&
                                                            `Fila ${err.row}${err.sku ? ` (${err.sku})` : ''}: `}
                                                        {err.message}
                                                    </li>
                                                ))}
                                            </ul>
                                        )}
                                    </div>
                                </li>
                            ))}
                        </ul>
                    )}
                </section>
            </div>
        </AdminShell>
    );
}
