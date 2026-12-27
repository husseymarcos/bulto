import { Link, useForm, usePoll } from '@inertiajs/react';
import { LoaderCircle, Plus, Tags } from '../../components/icons';
import type { SubmitEvent } from 'react';
import { AdminShell, EmptyState, Field, adminUrl, type Page, type Workspace } from '../../components/Admin';
import { SpreadsheetDrop, SpreadsheetHelp } from '../../components/SpreadsheetUpload';
import { Button, buttonClass, Select, StatusText, type Tone } from '../../components/ui';
import { formatDateTime } from '../../lib/dates';

type PriceList = { id: number; name: string; currency: string };
type RowError = { row: number; sku?: string; message: string };
type CatalogImport = {
    id: number;
    filename: string;
    status: 'queued' | 'running' | 'completed' | 'failed';
    total_rows: number;
    imported_rows: number;
    failed_rows: number;
    errors: RowError[] | null;
    price_list_id: number;
    created_at: string;
};

const statuses: Record<CatalogImport['status'], { tone: Tone; label: string }> = {
    queued: { tone: 'neutral', label: 'En cola' },
    running: { tone: 'neutral', label: 'Importando…' },
    completed: { tone: 'accent', label: 'Importada' },
    failed: { tone: 'danger', label: 'No se pudo importar' },
};

const isWorking = (imp: CatalogImport) => imp.status === 'queued' || imp.status === 'running';

export default function Import({
    workspace,
    lists,
    imports,
}: {
    workspace: Workspace;
    lists: PriceList[];
    imports: Page<CatalogImport>;
}) {
    const form = useForm({ file: null as File | null, price_list_id: lists.length === 1 ? String(lists[0].id) : '' });
    const { data, errors, setData, processing } = form;
    const listName = (id: number) => lists.find((list) => list.id === id)?.name ?? `#${id}`;

    function submit(event: SubmitEvent) {
        event.preventDefault();
        form.post(adminUrl(workspace, 'import-reviews'), { forceFormData: true });
    }

    if (lists.length === 0) {
        return (
            <AdminShell workspace={workspace} section="imports" title="Importar catálogo" create={null}>
                <EmptyState
                    icon={Tags}
                    title="Primero creá una lista de precios"
                    actions={
                        <Link
                            className={buttonClass('primary')}
                            href={`${adminUrl(workspace, 'price-lists')}#nueva-lista`}
                        >
                            <Plus className="size-4" /> Crear lista de precios
                        </Link>
                    }
                >
                    Los precios de tu planilla se guardan en una lista. Con una alcanza para empezar.
                </EmptyState>
            </AdminShell>
        );
    }

    return (
        <AdminShell workspace={workspace} section="imports" title="Importar catálogo" create={null}>
            {imports.data.some(isWorking) && <ImportPoll />}
            <div className="grid max-w-2xl gap-6">
                <form className="admin-panel" onSubmit={submit}>
                    <p className="admin-muted">
                        Subí tu planilla y te mostramos qué cambia antes de tocar nada. Los links que compartiste siguen
                        andando.
                    </p>
                    <SpreadsheetDrop
                        label={data.file ? data.file.name : 'Elegí tu Excel o CSV'}
                        file={data.file}
                        disabled={processing}
                        errorId={errors.file ? 'import-file-error' : undefined}
                        onFile={(file) => {
                            form.clearErrors('file');
                            setData('file', file);
                        }}
                    />
                    {errors.file && (
                        <p id="import-file-error" className="admin-error" role="alert">
                            {errors.file}
                        </p>
                    )}
                    {lists.length > 1 ? (
                        <Field label="¿A qué lista van los precios?" error={errors.price_list_id}>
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
                    ) : (
                        <p className="admin-muted">
                            Los precios van a la lista{' '}
                            <strong className="font-medium text-neutral-200">
                                {lists[0].name} ({lists[0].currency})
                            </strong>
                            .
                        </p>
                    )}
                    <Button
                        variant="primary"
                        type="submit"
                        className="max-lg:h-11! max-sm:w-full"
                        disabled={processing || !data.file}
                    >
                        {processing ? 'Leyendo la planilla…' : 'Ver qué cambia'}
                    </Button>
                    <SpreadsheetHelp />
                </form>
                {imports.data.length > 0 && (
                    <section className="grid gap-3" aria-labelledby="import-history">
                        <h2 id="import-history">Historial</h2>
                        <ul className="admin-register">
                            {imports.data.map((imp) => (
                                <ImportRow key={imp.id} imp={imp} list={listName(imp.price_list_id)} />
                            ))}
                        </ul>
                    </section>
                )}
            </div>
        </AdminShell>
    );
}

/** Keeps the history fresh while an import runs. `status` goes along so "en curso" does not outlive it. */
function ImportPoll() {
    usePoll(1500, { only: ['imports', 'status'] });
    return null;
}

function ImportRow({ imp, list }: { imp: CatalogImport; list: string }) {
    const { tone, label } = statuses[imp.status];
    const errors = imp.errors ?? [];
    const messages = (
        <ul className="grid gap-1 text-sm text-neutral-400">
            {errors.map((error, index) => (
                <li key={index}>
                    {error.row > 0 && `Fila ${error.row}${error.sku ? ` (${error.sku})` : ''}: `}
                    {error.message}
                </li>
            ))}
        </ul>
    );
    return (
        <li>
            <div className="grid w-full min-w-0 gap-1.5">
                <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                    <strong>{imp.filename}</strong>
                    {isWorking(imp) ? (
                        <span className="inline-flex items-center gap-1.5 text-xs text-neutral-300">
                            <LoaderCircle className="size-3.5 animate-spin text-emerald-400" aria-hidden />
                            {label}
                        </span>
                    ) : (
                        <StatusText tone={tone}>{label}</StatusText>
                    )}
                </div>
                <small>
                    {list} · {formatDateTime(imp.created_at)}
                </small>
                {imp.status === 'completed' && (
                    <small>
                        {imp.imported_rows === 1 ? '1 fila importada' : `${imp.imported_rows} filas importadas`}
                    </small>
                )}
                {errors.length > 0 &&
                    (imp.failed_rows > 0 ? (
                        <details>
                            <summary className="cursor-pointer py-1 text-sm text-red-400 max-lg:py-3">
                                {imp.failed_rows === 1
                                    ? '1 fila quedó afuera'
                                    : `${imp.failed_rows} filas quedaron afuera`}
                            </summary>
                            <div className="grid gap-2 pt-1">
                                {messages}
                                {errors.length < imp.failed_rows && (
                                    <p className="text-sm text-neutral-400">
                                        …y {imp.failed_rows - errors.length} más
                                    </p>
                                )}
                                <p className="text-sm text-neutral-400">
                                    Corregilas en tu archivo y volvé a subirlo: no se duplica nada.
                                </p>
                            </div>
                        </details>
                    ) : (
                        messages
                    ))}
            </div>
        </li>
    );
}
