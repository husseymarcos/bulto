import { Form, Link } from '@inertiajs/react';
import { FolderTree, Plus } from '../../components/icons';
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
import { Button, TextInput } from '../../components/ui';
import { cardSizes, photoSrcSet } from '../../lib/productPhoto';

type Category = { id: number; name: string; slug: string };

type CategorySummary = Category & {
    products_count: number;
    cover_url: string | null;
};

function productCount(count: number) {
    if (count === 0) return 'Sin productos';
    return count === 1 ? '1 producto' : `${count} productos`;
}

function CategoryCard({ category, href }: { category: CategorySummary; href: string }) {
    return (
        <li>
            <Link
                href={href}
                aria-label={`Editar ${category.name}`}
                className="gloss grid h-full content-start gap-2.5 rounded-xl p-2 transition hover:brightness-125 focus-visible:outline-2 focus-visible:outline-emerald-400"
            >
                <span className="gloss-inset relative grid aspect-[4/3] place-items-center overflow-hidden rounded-lg">
                    {category.cover_url ? (
                        <img
                            src={category.cover_url}
                            srcSet={photoSrcSet(category.cover_url)}
                            sizes={cardSizes}
                            alt=""
                            loading="lazy"
                            className="absolute inset-0 size-full object-cover"
                        />
                    ) : (
                        <FolderTree className="size-8 text-neutral-500" strokeWidth={1.4} aria-hidden />
                    )}
                </span>
                <span className="grid gap-0.5 px-1 pb-1">
                    <span className="line-clamp-2 text-sm leading-5 font-medium [overflow-wrap:anywhere] text-white">
                        {category.name}
                    </span>
                    <span className="text-xs text-neutral-400">{productCount(category.products_count)}</span>
                </span>
            </Link>
        </li>
    );
}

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
    const form = useCreateForm(false);
    const empty = categories?.length === 0;
    return (
        <AdminShell
            workspace={workspace}
            section="categories"
            title={category ? category.name : 'Categorías'}
            action={
                category ? (
                    <Link href={url}>Volver a categorías</Link>
                ) : (
                    !empty &&
                    !form.open && (
                        <Button variant="primary" className="max-lg:hidden" onClick={form.show}>
                            Nueva categoría
                        </Button>
                    )
                )
            }
            create={category || empty || form.open ? null : { label: 'Nueva', onClick: form.show }}
        >
            {(category || form.open) && (
                <div {...(category ? { className: 'admin-editor' } : { ...form.props, className: 'mb-6 max-w-xl' })}>
                    <Form
                        key={category?.id ?? 'new'}
                        action={category ? `${url}/${category.id}` : url}
                        method={category ? 'put' : 'post'}
                        className="admin-panel"
                        resetOnSuccess={category === undefined}
                        onSuccess={form.close}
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
                                            autoFocus={!category}
                                            maxLength={255}
                                            defaultValue={category?.name}
                                        />
                                    )}
                                </Field>
                                {/* The server builds it from the name; a new category only shows it when it clashes. */}
                                {(category || errors.slug) && (
                                    <Field label="Identificador" error={errors.slug}>
                                        {(input) => (
                                            <TextInput
                                                {...input}
                                                name="slug"
                                                maxLength={255}
                                                placeholder="ej. bazar-y-cocina"
                                                defaultValue={category?.slug}
                                            />
                                        )}
                                    </Field>
                                )}
                                <div className="admin-actions">
                                    <Button variant="primary" type="submit" disabled={processing}>
                                        Guardar categoría
                                    </Button>
                                    {!category && <CancelCreate always onClick={form.close} />}
                                </div>
                            </>
                        )}
                    </Form>
                </div>
            )}
            {categories && categories.length > 0 && (
                <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-4">
                    {categories.map((row) => (
                        <CategoryCard key={row.id} category={row} href={`${url}/${row.id}/edit`} />
                    ))}
                </ul>
            )}
            {empty && !form.open && (
                <EmptyState
                    icon={FolderTree}
                    title="Sin categorías todavía"
                    actions={
                        <Button variant="primary" onClick={form.show}>
                            <Plus className="size-4" /> Nueva categoría
                        </Button>
                    }
                >
                    Agrupá productos (Almacén, Limpieza, Bebidas) para que tus compradores encuentren todo más rápido.
                </EmptyState>
            )}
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
