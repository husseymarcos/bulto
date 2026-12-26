import { Form, Link, router, usePage } from '@inertiajs/react';
import { Link2, Plus, Tags } from '../../components/icons';
import { useEffect, useMemo, useState } from 'react';
import {
    AdminShell,
    CancelCreate,
    DeleteRecord,
    EmptyState,
    Field,
    MoreFields,
    Pagination,
    adminUrl,
    useCreateForm,
    type Page,
    type Workspace,
} from '../../components/Admin';
import { ShareButtons } from '../../components/ShareButtons';
import { Button, buttonClass, SearchInput, Select, StatusText, TextInput, type Tone } from '../../components/ui';
import { formatDate, formatDateTime, fromDateTimeInput, toDateTimeInput } from '../../lib/dates';

type PriceList = { id: number; name: string; currency: string; show_prices: boolean };
type Product = {
    id: number;
    name: string;
    sku: string;
    /** Picked before it was hidden. Buyers see it again once it is shown. */
    hidden?: boolean;
};
/** One server page of picker choices; picks ride along in full on every page. */
type ProductPage = {
    data: Product[];
    picks: Product[];
    query: string;
    current_page: number;
    per_page: number;
    has_more: boolean;
    next_page: number | null;
};
type CatalogLink = {
    id: number;
    token: string;
    title: string;
    client_label: string | null;
    scope: 'full' | 'curated';
    active: boolean;
    expires_at: string | null;
    price_list_id: number;
    price_list?: PriceList;
};

function statusOf(link: CatalogLink) {
    if (!link.active) return 'Revocado';
    if (link.expires_at && new Date(link.expires_at).getTime() <= Date.now()) return 'Vencido';
    return 'Activo';
}

const statusTones: Record<ReturnType<typeof statusOf>, Tone> = {
    Activo: 'accent',
    Vencido: 'danger',
    Revocado: 'muted',
};

export default function Links({
    workspace,
    links,
    link,
    link_has_pin,
    link_product_ids,
    lists,
    products,
}: {
    workspace: Workspace;
    links?: Page<CatalogLink>;
    link?: CatalogLink;
    link_has_pin?: boolean;
    link_product_ids?: number[];
    lists: PriceList[];
    products?: ProductPage;
}) {
    const url = adminUrl(workspace, 'links');
    const isRep = usePage<{ member_role?: string }>().props.member_role === 'rep';
    const form = useCreateForm(false, '#nuevo-link');
    // Before the first link the page is either the empty state or the form, never both.
    const empty = links?.data.length === 0;

    // A link needs a price list, and only an admin can create one.
    if (!link && lists.length === 0) {
        return (
            <AdminShell workspace={workspace} section="links" title="Links de catálogo" create={null}>
                <EmptyState
                    icon={Tags}
                    title={isRep ? 'Todavía no hay listas de precios' : 'Primero creá una lista de precios'}
                    actions={
                        !isRep && (
                            <Link
                                className={buttonClass('primary')}
                                href={`${adminUrl(workspace, 'price-lists')}#nueva-lista`}
                            >
                                <Plus className="size-4" /> Crear lista de precios
                            </Link>
                        )
                    }
                >
                    {isRep
                        ? 'Cada link muestra los precios de una lista. Pedile a un administrador que cree la primera.'
                        : 'Cada link muestra los precios de una lista. Con una alcanza para empezar.'}
                </EmptyState>
            </AdminShell>
        );
    }

    return (
        <AdminShell
            workspace={workspace}
            section="links"
            title={link ? link.title : 'Links de catálogo'}
            action={link && <Link href={url}>Volver a links</Link>}
            create={link || empty || form.open ? null : { label: 'Nuevo', onClick: form.show }}
        >
            {empty && !form.open ? (
                <EmptyState
                    icon={Link2}
                    title="Todavía no hay links"
                    actions={
                        <Button variant="primary" onClick={form.show}>
                            <Plus className="size-4" /> Nuevo link
                        </Button>
                    }
                >
                    Un link es un catálogo privado que mandás por WhatsApp.
                </EmptyState>
            ) : (
                <div className={link || empty ? 'admin-editor' : 'admin-split'}>
                    {links && !empty && (
                        <div>
                            <ul className="admin-register">
                                {links.data.map((row) => (
                                    <li key={row.id}>
                                        <div className="grid w-full min-w-0 gap-3">
                                            <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
                                                <strong>{row.title}</strong>
                                                <StatusText tone={statusTones[statusOf(row)]}>
                                                    {statusOf(row)}
                                                </StatusText>
                                            </div>
                                            <div>
                                                {row.price_list && (
                                                    <small>Lista de precios: {row.price_list.name}</small>
                                                )}
                                                <small>
                                                    Alcance: {row.scope === 'full' ? 'Catálogo completo' : 'Selección'}
                                                </small>
                                                {row.client_label && <small>Cliente: {row.client_label}</small>}
                                                {row.expires_at && (
                                                    <small>Vence: {formatDateTime(row.expires_at)}</small>
                                                )}
                                            </div>
                                            <ShareButtons token={row.token} title={row.title}>
                                                <Link
                                                    className={`${buttonClass('secondary')} max-lg:h-11!`}
                                                    href={`${url}/${row.id}/edit`}
                                                    aria-label={`Editar ${row.title}`}
                                                >
                                                    Editar
                                                </Link>
                                                <span className="[&_.admin-delete]:mt-0 max-lg:[&_button]:h-11">
                                                    <DeleteRecord
                                                        url={`${url}/${row.id}`}
                                                        label="Revocar"
                                                        message="¿Revocar este link? Dejará de abrir para tus compradores."
                                                    />
                                                </span>
                                            </ShareButtons>
                                        </div>
                                    </li>
                                ))}
                            </ul>
                            <Pagination page={links} />
                        </div>
                    )}
                    <div {...(link ? {} : form.props)}>
                        <LinkForm
                            key={link?.id ?? 'new'}
                            url={url}
                            link={link}
                            linkHasPin={link_has_pin}
                            linkProductIds={link_product_ids}
                            lists={lists}
                            products={products}
                            alone={empty}
                            onClose={form.close}
                        />
                    </div>
                </div>
            )}
        </AdminShell>
    );
}

export const pickerPageSize = 50;

export function CuratedProductPicker({
    products,
    pickedProducts,
    selectedProducts,
    hasMore,
    selected,
    query,
    error,
    loadingProducts,
    productsError,
    onRetry,
    onQueryChange,
    onShowMore,
    onToggle,
}: {
    /** Server pages accumulated so far, already narrowed by the server search. */
    products?: Product[];
    /** The link's stored picks, in full on every page and search. */
    pickedProducts?: Product[];
    /** Selected products known from earlier pages or searches (create form). */
    selectedProducts?: Product[];
    hasMore?: boolean;
    selected: number[];
    query: string;
    error?: string;
    loadingProducts: boolean;
    productsError: boolean;
    onRetry: () => void;
    onQueryChange: (query: string) => void;
    onShowMore: () => void;
    onToggle: (id: number, checked: boolean) => void;
}) {
    const selectedSet = useMemo(() => new Set(selected), [selected]);
    // Picks and already-selected products stay listed whatever the search or
    // page, so they remain removable; the rest is the server's current page.
    const visibleProducts = useMemo(() => {
        const byId = new Map<number, Product>();
        for (const product of [...(products ?? []), ...(pickedProducts ?? []), ...(selectedProducts ?? [])]) {
            byId.set(product.id, product);
        }
        return [...byId.values()].sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : a.id - b.id));
    }, [products, pickedProducts, selectedProducts]);
    const searching = query.trim() !== '';

    return (
        <fieldset className="admin-picker">
            <legend>Productos de la selección ({selected.length}/20, mínimo 5)</legend>
            {error && <p className="admin-error">{error}</p>}
            {loadingProducts || (products === undefined && !productsError) ? (
                <p className="admin-empty">Cargando productos...</p>
            ) : products === undefined ? (
                <p className="admin-empty">
                    No se pudieron cargar los productos.{' '}
                    <Button variant="secondary" type="button" onClick={onRetry}>
                        Reintentar
                    </Button>
                </p>
            ) : products.length === 0 && visibleProducts.length === 0 && !searching ? (
                <p className="admin-empty">No hay productos activos para elegir.</p>
            ) : (
                <>
                    <SearchInput
                        label="Buscar producto por nombre o SKU"
                        placeholder="Buscar por nombre o SKU"
                        maxLength={100}
                        className="mb-1"
                        value={query}
                        onChange={(event) => onQueryChange(event.target.value)}
                        onKeyDown={(event) => {
                            if (event.key === 'Enter') event.preventDefault();
                        }}
                    />
                    {products.length === 0 && searching && (
                        <p className="admin-empty">Ningún producto coincide con la búsqueda.</p>
                    )}
                    {visibleProducts.length > 0 ? (
                        <>
                            {visibleProducts.map((product) => (
                                <label key={product.id} className="admin-toggle">
                                    <input
                                        type="checkbox"
                                        checked={selectedSet.has(product.id)}
                                        onChange={(event) => onToggle(product.id, event.target.checked)}
                                    />
                                    <span className={product.hidden ? 'text-neutral-500' : undefined}>
                                        {product.name} · {product.sku}
                                        {product.hidden && ' · oculto'}
                                    </span>
                                </label>
                            ))}
                            {hasMore && (
                                <Button
                                    type="button"
                                    size="sm"
                                    className="mt-1 justify-self-start"
                                    onClick={onShowMore}
                                >
                                    Mostrar más
                                </Button>
                            )}
                        </>
                    ) : (
                        <p className="admin-empty">Ningún producto coincide con la búsqueda.</p>
                    )}
                </>
            )}
        </fieldset>
    );
}

function LinkForm({
    url,
    link,
    linkHasPin,
    linkProductIds,
    lists,
    products,
    alone,
    onClose,
}: {
    url: string;
    link?: CatalogLink;
    linkHasPin?: boolean;
    linkProductIds?: number[];
    lists: PriceList[];
    products?: ProductPage;
    /** There is no list beside it, so it can be closed at any width. */
    alone?: boolean;
    onClose: () => void;
}) {
    const [scope, setScope] = useState<'full' | 'curated'>(link?.scope ?? 'full');
    const [selected, setSelected] = useState<number[]>(linkProductIds ?? []);
    const [productQuery, setProductQuery] = useState(products?.query ?? '');
    const [loadingProducts, setLoadingProducts] = useState(false);
    const [productsError, setProductsError] = useState(false);

    // The server sends one page at a time: page 1 replaces what is shown,
    // later pages append. Every product seen is remembered by id so a
    // selection made on another page or search stays listed (and removable).
    const [pageItems, setPageItems] = useState<Product[]>(products?.data ?? []);
    const [knownProducts, setKnownProducts] = useState<Map<number, Product>>(
        () => new Map([...(products?.data ?? []), ...(products?.picks ?? [])].map((product) => [product.id, product])),
    );
    const [seenProducts, setSeenProducts] = useState<ProductPage | undefined>(products);
    if (products && products !== seenProducts) {
        setSeenProducts(products);
        setPageItems((current) => {
            if (products.current_page <= 1) return products.data;
            const byId = new Map(current.map((product) => [product.id, product]));
            for (const product of products.data) byId.set(product.id, product);
            return [...byId.values()];
        });
        setKnownProducts((current) => {
            const next = new Map(current);
            for (const product of [...products.data, ...products.picks]) next.set(product.id, product);
            return next;
        });
    }
    const selectedProducts = selected.flatMap((id) => {
        const product = knownProducts.get(id);
        return product ? [product] : [];
    });

    const loadPage = (query: string, page: number) => {
        setLoadingProducts(true);
        setProductsError(false);
        router.reload({
            only: ['products'],
            data: { q: query, products_page: page },
            onError: () => setProductsError(true),
            onFinish: () => setLoadingProducts(false),
        });
    };
    const loadProducts = () => loadPage(products?.query ?? '', 1);

    useEffect(() => {
        if (scope === 'curated' && products === undefined) {
            loadProducts();
        }
    }, [scope, products]);

    // Search on the server as the member types, debounced like the products
    // page search; the echo in each page stops the reload loop.
    useEffect(() => {
        if (!products) return;
        const trimmed = productQuery.trim();
        if (trimmed === products.query) return;
        const timer = setTimeout(() => loadPage(trimmed, 1), 250);
        return () => clearTimeout(timer);
    }, [productQuery, products]);

    const moreSummary =
        [
            linkHasPin && 'Con PIN',
            link?.expires_at && `Vence el ${formatDate(link.expires_at)}`,
            link && !link.active && 'Revocado',
        ]
            .filter(Boolean)
            .join(' · ') || 'PIN y vencimiento';

    const toggle = (id: number, checked: boolean) =>
        setSelected((current) =>
            checked ? (current.includes(id) ? current : [...current, id]) : current.filter((value) => value !== id),
        );
    return (
        <Form
            id={link ? undefined : 'nuevo-link'}
            action={link ? `${url}/${link.id}` : url}
            method={link ? 'put' : 'post'}
            className="admin-panel"
            resetOnSuccess={link === undefined}
            onSuccess={() => {
                if (link === undefined) {
                    setScope('full');
                    setSelected([]);
                    setProductQuery('');
                    setPageItems(products?.data ?? []);
                    onClose();
                }
            }}
            transform={(values) => ({
                ...values,
                client_label: values.client_label || null,
                price_list_id: Number(values.price_list_id),
                scope,
                product_ids: scope === 'curated' ? selected : [],
                pin: values.pin || null,
                clear_pin: values.clear_pin === 'on',
                expires_at: fromDateTimeInput(values.expires_at),
                active: values.active === 'on',
            })}
        >
            {({ errors, processing }) => (
                <>
                    <h2>{link ? 'Editar link' : 'Nuevo link'}</h2>
                    <Field label="Título para el comprador" error={errors.title}>
                        {(input) => (
                            <TextInput
                                {...input}
                                name="title"
                                required
                                maxLength={255}
                                defaultValue={link?.title ?? ''}
                            />
                        )}
                    </Field>
                    <Field label="Cliente (opcional, solo interno)" error={errors.client_label}>
                        {(input) => (
                            <TextInput
                                {...input}
                                name="client_label"
                                maxLength={255}
                                defaultValue={link?.client_label ?? ''}
                                placeholder="Ej.: Ferretería San Martín"
                            />
                        )}
                    </Field>
                    <Field label="Lista de precios" error={errors.price_list_id}>
                        {(input) => (
                            <Select
                                {...input}
                                name="price_list_id"
                                required
                                defaultValue={link?.price_list_id ?? lists[0]?.id ?? ''}
                            >
                                {lists.map((list) => (
                                    <option key={list.id} value={list.id}>
                                        {list.name} ({list.currency})
                                    </option>
                                ))}
                            </Select>
                        )}
                    </Field>
                    <Field label="Tipo de catálogo">
                        {(input) => (
                            <Select
                                {...input}
                                name="scope"
                                value={scope}
                                onChange={(event) => setScope(event.target.value as 'full' | 'curated')}
                            >
                                <option value="full">Catálogo completo</option>
                                <option value="curated">Selección de productos</option>
                            </Select>
                        )}
                    </Field>
                    {scope === 'curated' && (
                        <CuratedProductPicker
                            products={products ? pageItems : undefined}
                            pickedProducts={products?.picks}
                            selectedProducts={selectedProducts}
                            hasMore={products?.has_more ?? false}
                            selected={selected}
                            query={productQuery}
                            error={errors.product_ids}
                            loadingProducts={loadingProducts}
                            productsError={products === undefined && productsError}
                            onRetry={loadProducts}
                            onQueryChange={setProductQuery}
                            onShowMore={() => {
                                if (products) loadPage(products.query, products.next_page ?? products.current_page + 1);
                            }}
                            onToggle={toggle}
                        />
                    )}
                    <MoreFields summary={moreSummary} forceOpen={Boolean(errors.pin || errors.expires_at)}>
                        <Field
                            label={linkHasPin ? 'PIN nuevo (vacío conserva el actual)' : 'PIN (opcional)'}
                            error={errors.pin}
                        >
                            {(input) => (
                                <TextInput
                                    {...input}
                                    name="pin"
                                    type="password"
                                    inputMode="numeric"
                                    maxLength={72}
                                    autoComplete="new-password"
                                />
                            )}
                        </Field>
                        {link && (
                            <label className="admin-toggle">
                                <input type="checkbox" name="clear_pin" /> Quitar el PIN actual
                            </label>
                        )}
                        <Field label="Vencimiento (opcional)" error={errors.expires_at}>
                            {(input) => (
                                <TextInput
                                    {...input}
                                    name="expires_at"
                                    type="datetime-local"
                                    defaultValue={toDateTimeInput(link?.expires_at)}
                                />
                            )}
                        </Field>
                        <label className="admin-toggle">
                            <input type="checkbox" name="active" defaultChecked={link?.active ?? true} /> Link activo
                        </label>
                    </MoreFields>
                    <div className="admin-actions">
                        <Button
                            variant="primary"
                            type="submit"
                            disabled={processing || (scope === 'curated' && products === undefined)}
                        >
                            Guardar link
                        </Button>
                        {!link && <CancelCreate always={alone} onClick={onClose} />}
                    </div>
                </>
            )}
        </Form>
    );
}
