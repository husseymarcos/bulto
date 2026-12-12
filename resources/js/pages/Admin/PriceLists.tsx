import { Form, Link } from '@inertiajs/react';
import { Tags } from 'lucide-react';
import { AdminShell, DeleteRecord, EmptyState, Field, adminUrl, type Workspace } from '../../components/Admin';
import { Button, Select, TextInput } from '../../components/ui';

export type PriceList = {
    id: number;
    name: string;
    currency: 'USD' | 'ARS';
    show_prices: boolean;
    is_default: boolean;
};

export default function PriceLists({
    workspace,
    list,
    lists,
}: {
    workspace: Workspace;
    list?: PriceList;
    lists?: PriceList[];
}) {
    const url = adminUrl(workspace, 'price-lists');
    return (
        <AdminShell
            workspace={workspace}
            section="price-lists"
            title={list ? list.name : 'Listas de precios'}
            action={list && <Link href={url}>Volver a listas</Link>}
        >
            <div className={list ? 'admin-editor' : 'admin-split'}>
                {lists &&
                    (lists.length ? (
                        <ul className="admin-register">
                            {lists.map((row) => (
                                <li key={row.id}>
                                    <div>
                                        <strong>{row.name}</strong>
                                        <small>
                                            {row.currency} / {row.show_prices ? 'Precios visibles' : 'Sin precios'}
                                            {row.is_default && ' / Predeterminada'}
                                        </small>
                                    </div>
                                    <div className="admin-actions">
                                        <Link href={`${url}/${row.id}/prices`} aria-label={`Precios de ${row.name}`}>
                                            Precios
                                        </Link>
                                        <Link href={`${url}/${row.id}/edit`} aria-label={`Editar ${row.name}`}>
                                            Editar
                                        </Link>
                                    </div>
                                </li>
                            ))}
                        </ul>
                    ) : (
                        <EmptyState icon={Tags} title="No hay listas de precios">
                            Creá listas distintas para mayoristas, minoristas o zonas, con precio por unidad, caja y
                            bulto. Empezá con el formulario.
                        </EmptyState>
                    ))}
                <Form
                    key={list?.id ?? 'new'}
                    action={list ? `${url}/${list.id}` : url}
                    method={list ? 'put' : 'post'}
                    className="admin-panel"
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
                                <input type="checkbox" name="show_prices" defaultChecked={list?.show_prices ?? true} />{' '}
                                Mostrar precios
                            </label>
                            <label className="admin-toggle">
                                <input type="checkbox" name="is_default" defaultChecked={list?.is_default ?? false} />{' '}
                                Usar como lista predeterminada
                            </label>
                            <div className="admin-actions">
                                <Button variant="primary" type="submit" disabled={processing}>
                                    Guardar lista
                                </Button>
                                {list && <Link href={`${url}/${list.id}/prices`}>Editar precios</Link>}
                            </div>
                        </>
                    )}
                </Form>
            </div>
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
