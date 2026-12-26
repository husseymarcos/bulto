import { Link } from '@inertiajs/react';
import { Boxes, ImagePlus, LayoutGrid, List, Plus, Upload } from '../../components/icons';
import { useState } from 'react';
import {
    AdminShell,
    EmptyState,
    Pagination,
    RowLink,
    adminUrl,
    type Page,
    type Workspace,
} from '../../components/Admin';
import { ProductSearch } from '../../components/ProductSearch';
import { ProductImage, stockLabels, type StockStatus } from '../../components/Catalog';
import { buttonClass } from '../../components/ui';

type ProductRow = {
    id: number;
    name: string;
    sku: string;
    category?: { name: string };
    active: boolean;
    stock_status: StockStatus;
    thumb_url: string | null;
};

type ViewMode = 'compacta' | 'grilla';

const viewKey = 'bulto.products.view';

function readView(): ViewMode {
    try {
        return typeof localStorage !== 'undefined' && localStorage.getItem(viewKey) === 'grilla'
            ? 'grilla'
            : 'compacta';
    } catch {
        return 'compacta';
    }
}

function ViewToggle({ view, onChange }: { view: ViewMode; onChange: (view: ViewMode) => void }) {
    const options: { value: ViewMode; label: string; icon: typeof List }[] = [
        { value: 'compacta', label: 'Compacta', icon: List },
        { value: 'grilla', label: 'Grilla', icon: LayoutGrid },
    ];
    return (
        <div role="group" aria-label="Vista de productos">
            <div className="gloss-inset flex gap-1 rounded-lg p-1">
                {options.map((option) => {
                    const Icon = option.icon;
                    const active = view === option.value;
                    return (
                        <button
                            key={option.value}
                            type="button"
                            aria-pressed={active}
                            onClick={() => onChange(option.value)}
                            className={`flex cursor-pointer items-center gap-1.5 rounded-md px-2.5 py-1.5 text-sm transition ${
                                active ? 'gloss-raised text-white' : 'text-neutral-400 hover:text-white'
                            }`}
                        >
                            <Icon className="size-4" aria-hidden />
                            {option.label}
                        </button>
                    );
                })}
            </div>
        </div>
    );
}

function ProductCard({ product, url }: { product: ProductRow; url: string }) {
    return (
        <li>
            <Link
                href={`${url}/${product.id}/edit`}
                aria-label={`Editar ${product.name}`}
                className="gloss group grid h-full content-start gap-2.5 rounded-xl p-2 transition hover:brightness-125"
            >
                <span className="relative block">
                    <ProductImage
                        src={product.thumb_url}
                        surface="inset"
                        placeholderLabel="Sin foto"
                        className="aspect-square w-full rounded-lg"
                    />
                    <span
                        className={`absolute top-2 left-2 rounded-md px-2 py-1 text-[11px] font-medium ${
                            product.active
                                ? 'bg-emerald-400 text-emerald-950'
                                : 'bg-neutral-950/85 text-neutral-200 backdrop-blur'
                        }`}
                    >
                        {product.active ? 'Activo' : 'Inactivo'}
                    </span>
                </span>
                <span className="grid gap-1 px-1 pb-1">
                    <span className="line-clamp-2 min-h-10 text-sm leading-5 font-medium text-white">
                        {product.name}
                    </span>
                    <span className="text-xs text-neutral-500">{product.sku}</span>
                    <span className="truncate text-xs text-neutral-400">
                        {product.category?.name ?? 'Sin categoría'}
                    </span>
                    <span className="text-xs text-neutral-400">{stockLabels[product.stock_status]}</span>
                </span>
            </Link>
        </li>
    );
}

export default function Products({
    workspace,
    products,
    search,
}: {
    workspace: Workspace;
    products: Page<ProductRow>;
    search: string;
}) {
    const url = adminUrl(workspace, 'products');
    // With nothing loaded yet, the empty state holds the only create button.
    const hasProducts = products.data.length > 0 || search !== '';
    const [view, setView] = useState<ViewMode>(readView);
    const changeView = (next: ViewMode) => {
        setView(next);
        try {
            localStorage.setItem(viewKey, next);
        } catch {
            // Storage may be unavailable; the toggle still works for this visit.
        }
    };
    return (
        <AdminShell
            workspace={workspace}
            section="products"
            title="Productos"
            action={
                hasProducts && (
                    <Link className={`${buttonClass('primary')} max-lg:hidden`} href={`${url}/create`}>
                        Nuevo producto
                    </Link>
                )
            }
            create={hasProducts ? { label: 'Nuevo', href: `${url}/create` } : null}
        >
            {hasProducts ? (
                <>
                    <div className="mb-4 flex flex-wrap items-center gap-3">
                        <ProductSearch url={url} search={search} className="w-full sm:w-auto sm:flex-1" />
                        <Link
                            className={`${buttonClass('secondary')} max-lg:h-11!`}
                            href={adminUrl(workspace, 'photos')}
                        >
                            <ImagePlus className="size-4" aria-hidden /> Cargar fotos
                        </Link>
                        <div className="ml-auto">
                            <ViewToggle view={view} onChange={changeView} />
                        </div>
                    </div>
                    {products.data.length === 0 ? (
                        <p className="admin-empty">Ningún producto coincide con la búsqueda.</p>
                    ) : view === 'grilla' ? (
                        <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
                            {products.data.map((product) => (
                                <ProductCard key={product.id} product={product} url={url} />
                            ))}
                        </ul>
                    ) : (
                        <>
                            <ul className="admin-register sm:hidden">
                                {products.data.map((product) => (
                                    <RowLink
                                        key={product.id}
                                        href={`${url}/${product.id}/edit`}
                                        label={`Editar ${product.name}`}
                                    >
                                        <strong>{product.name}</strong>
                                        <small>
                                            {product.sku} · {product.category?.name ?? 'Sin categoría'}
                                        </small>
                                        <small>
                                            {stockLabels[product.stock_status]} ·{' '}
                                            {product.active ? 'Activo' : 'Inactivo'}
                                        </small>
                                    </RowLink>
                                ))}
                            </ul>
                            <div className="admin-table-wrap max-sm:hidden">
                                <table className="admin-table">
                                    <thead>
                                        <tr>
                                            <th>Producto</th>
                                            <th>Categoría</th>
                                            <th>Stock</th>
                                            <th>Estado</th>
                                            <th>
                                                <span className="sr-only">Acción</span>
                                            </th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {products.data.map((product) => (
                                            <tr key={product.id}>
                                                <th scope="row">
                                                    <strong>{product.name}</strong>
                                                    <small>{product.sku}</small>
                                                </th>
                                                <td>{product.category?.name ?? 'Sin categoría'}</td>
                                                <td>{stockLabels[product.stock_status]}</td>
                                                <td>{product.active ? 'Activo' : 'Inactivo'}</td>
                                                <td>
                                                    <Link
                                                        href={`${url}/${product.id}/edit`}
                                                        aria-label={`Editar ${product.name}`}
                                                    >
                                                        Editar
                                                    </Link>
                                                </td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        </>
                    )}
                </>
            ) : (
                <EmptyState
                    icon={Boxes}
                    title="Todavía no cargaste productos"
                    actions={
                        <>
                            <Link className={buttonClass('primary')} href={`${url}/create`}>
                                <Plus className="size-4" /> Nuevo producto
                            </Link>
                            <Link className={buttonClass('secondary')} href={adminUrl(workspace, 'imports')}>
                                <Upload className="size-4" /> Importar planilla
                            </Link>
                        </>
                    }
                >
                    Sumá tu primer producto con sus presentaciones (unidad, caja y bulto) o traé el catálogo entero
                    desde una planilla.
                </EmptyState>
            )}
            <Pagination page={products} />
        </AdminShell>
    );
}
