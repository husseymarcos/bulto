import { Form, Link } from '@inertiajs/react';
import { Plus, Tags } from '../../components/icons';
import {
    AdminShell,
    CancelCreate,
    DeleteRecord,
    EmptyState,
    Field,
    adminUrl,
    useCreateForm,
    type Workspace,
} from '../../components/Admin';
import { Button, buttonClass, Select, StatusText, TextInput } from '../../components/ui';

export type PriceList = {
    id: number;
    name: string;
    currency: 'USD' | 'ARS';
    show_prices: boolean;
    is_default: boolean;
};

type PriceListSummary = PriceList & {
    priced_products_count: number;
    links_count: number;
};

export default function PriceLists({
    workspace,
    list,
    lists,
}: {
    workspace: Workspace;
    list?: PriceList;
    lists?: PriceListSummary[];
}) {
    const url = adminUrl(workspace, 'price-lists');
    const form = useCreateForm(false, '#nueva-lista');
    // Before the first list the page is either the empty state or the form, never both.
    const empty = lists?.length === 0;
    return (
        <AdminShell
            workspace={workspace}
            section="price-lists"
            title={list ? list.name : 'Listas de precios'}
            action={list && <Link href={url}>Volver a listas</Link>}
            create={list || empty || form.open ? null : { label: 'Nueva', onClick: form.show }}
        >
            {empty && !form.open ? (
                <EmptyState
                    icon={Tags}
                    title="No hay listas de precios"
                    actions={
                        <Button variant="primary" onClick={form.show}>
                            <Plus className="size-4" /> Nueva lista
                        </Button>
                    }
                >
                    Los precios de tus productos se guardan en una lista. Podés tener una para mayoristas y otra para
                    minoristas.
                </EmptyState>
            ) : (
                <div className={list || empty ? 'admin-editor' : 'admin-split'}>
                    {lists && !empty && (
                        <ul className="admin-register">
                            {lists.map((row) => (
                                <li key={row.id} className="max-sm:flex-wrap">
                                    <div className="grid gap-2 max-sm:w-full">
                                        <strong>{row.name}</strong>
                                        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                                            <span className="text-xs text-neutral-300">{row.currency}</span>
                                            <StatusText tone={row.show_prices ? 'accent' : 'muted'}>
                                                {row.show_prices ? 'Precios visibles' : 'Sin precios'}
                                            </StatusText>
                                            {row.is_default && <StatusText tone="accent">Predeterminada</StatusText>}
                                        </div>
                                        <small>
                                            {row.priced_products_count === 1
                                                ? '1 producto con precio'
                                                : `${row.priced_products_count} productos con precio`}
                                            {' · '}
                                            {row.links_count === 1 ? '1 enlace' : `${row.links_count} enlaces`}
                                        </small>
                                    </div>
                                    <div className="shrink-0 max-sm:w-full">
                                        <Link
                                            className={`${buttonClass('secondary')} max-lg:h-11! max-sm:w-full`}
                                            href={`${url}/${row.id}/prices`}
                                            aria-label={`Editar precios de ${row.name}`}
                                        >
                                            Editar precios
                                        </Link>
                                    </div>
                                </li>
                            ))}
                        </ul>
                    )}
                    <div {...(list ? {} : form.props)}>
                        <Form
                            key={list?.id ?? 'new'}
                            action={list ? `${url}/${list.id}` : url}
                            method={list ? 'put' : 'post'}
                            className="admin-panel"
                            onSuccess={form.close}
                            transform={(values) => ({
                                ...values,
                                show_prices: values.show_prices === 'on',
                                is_default: values.is_default === 'on',
                            })}
                        >
                            {({ errors, processing }) => (
                                <>
                                    <h2>{list ? 'Datos de la lista' : 'Nueva lista'}</h2>
                                    <Field label="Nombre" error={errors.name}>
                                        {(input) => (
                                            <TextInput
                                                {...input}
                                                name="name"
                                                required
                                                maxLength={255}
                                                placeholder="Ej. Lista Mayorista"
                                                defaultValue={list?.name}
                                            />
                                        )}
                                    </Field>
                                    <Field label="Moneda" error={errors.currency}>
                                        {(input) => (
                                            <Select {...input} name="currency" defaultValue={list?.currency ?? 'ARS'}>
                                                <option value="ARS">ARS</option>
                                                <option value="USD">USD</option>
                                            </Select>
                                        )}
                                    </Field>
                                    <label className="admin-toggle">
                                        <input
                                            type="checkbox"
                                            name="show_prices"
                                            defaultChecked={list?.show_prices ?? true}
                                        />{' '}
                                        Mostrar precios
                                    </label>
                                    <label className="admin-toggle">
                                        <input
                                            type="checkbox"
                                            name="is_default"
                                            defaultChecked={list?.is_default ?? empty}
                                        />{' '}
                                        Usar como lista predeterminada
                                    </label>
                                    <div className="admin-actions">
                                        <Button variant="primary" type="submit" disabled={processing}>
                                            Guardar lista
                                        </Button>
                                        {!list && <CancelCreate always={empty} onClick={form.close} />}
                                        {list && <Link href={`${url}/${list.id}/prices`}>Editar precios</Link>}
                                    </div>
                                </>
                            )}
                        </Form>
                    </div>
                </div>
            )}
            {list && (
                <DeleteRecord
                    url={`${url}/${list.id}`}
                    label="Eliminar lista"
                    message="¿Eliminar esta lista y sus precios?"
                />
            )}
        </AdminShell>
    );
}
