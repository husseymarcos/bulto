import { Form, Link } from '@inertiajs/react';
import { AdminShell, DeleteRecord, Field, adminUrl, type Workspace } from '../../components/Admin';
import { Button, TextInput } from '../../components/ui';

type Category = { id: number; name: string; slug: string };

export default function Categories({
    workspace,
    category,
    categories,
}: {
    workspace: Workspace;
    category?: Category;
    categories?: Category[];
}) {
    const url = adminUrl(workspace, 'categories');
    return (
        <AdminShell
            workspace={workspace}
            section="categories"
            title={category ? category.name : 'Categorías'}
            action={category && <Link href={url}>Volver a categorías</Link>}
        >
            <div className={category ? 'admin-editor' : 'admin-split'}>
                {categories &&
                    (categories.length ? (
                        <ul className="admin-register">
                            {categories.map((row) => (
                                <li key={row.id}>
                                    <div>
                                        <strong>{row.name}</strong>
                                        <small>{row.slug}</small>
                                    </div>
                                    <Link href={`${url}/${row.id}/edit`} aria-label={`Editar ${row.name}`}>
                                        Editar
                                    </Link>
                                </li>
                            ))}
                        </ul>
                    ) : (
                        <p className="admin-empty">Todavía no hay categorías.</p>
                    ))}
                <Form
                    key={category?.id ?? 'new'}
                    action={category ? `${url}/${category.id}` : url}
                    method={category ? 'put' : 'post'}
                    className="admin-panel"
                    resetOnSuccess={category === undefined}
                >
                    {({ errors, processing }) => (
                        <>
                            <h2>{category ? 'Datos de la categoría' : 'Nueva categoría'}</h2>
                            <Field label="Nombre" error={errors.name}>
                                {(input) => (
                                    <TextInput
                                        {...input}
                                        name="name"
                                        required
                                        maxLength={255}
                                        defaultValue={category?.name}
                                    />
                                )}
                            </Field>
                            <Field label="Identificador" error={errors.slug}>
                                {(input) => (
                                    <TextInput
                                        {...input}
                                        name="slug"
                                        required
                                        maxLength={255}
                                        placeholder="ej. bazar-y-cocina"
                                        defaultValue={category?.slug}
                                    />
                                )}
                            </Field>
                            <div className="admin-actions">
                                <Button variant="primary" type="submit" disabled={processing}>
                                    Guardar categoría
                                </Button>
                            </div>
                        </>
                    )}
                </Form>
            </div>
            {category && (
                <DeleteRecord
                    url={`${url}/${category.id}`}
                    label="Eliminar categoría"
                    message="¿Eliminar esta categoría?"
                />
            )}
        </AdminShell>
    );
}
