import { Form, Link } from '@inertiajs/react';
import { FolderTree } from 'lucide-react';
import { AdminShell, DeleteRecord, EmptyState, Field, adminUrl, type Workspace } from '../../components/Admin';
import { Button, TextInput } from '../../components/ui';

type Category = { id: number; name: string; slug: string };

type CategorySummary = Category & {
    products_count: number;
};

export default function Categories({
    workspace,
    category,
    categories,
}: {
    workspace: Workspace;
    category?: Category;
    categories?: CategorySummary[];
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
                                    <div className="grid gap-2">
                                        <strong>{row.name}</strong>
                                        <small>{row.slug}</small>
                                        <small>
                                            {row.products_count === 1
                                                ? '1 producto'
                                                : `${row.products_count} productos`}
                                        </small>
                                    </div>
                                    <Link href={`${url}/${row.id}/edit`} aria-label={`Editar ${row.name}`}>
                                        Editar
                                    </Link>
                                </li>
                            ))}
                        </ul>
                    ) : (
                        <EmptyState icon={FolderTree} title="Sin categorías todavía">
                            Agrupá productos (Almacén, Limpieza, Bebidas) para que tus compradores encuentren todo más
                            rápido. Creá la primera con el formulario.
                        </EmptyState>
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
