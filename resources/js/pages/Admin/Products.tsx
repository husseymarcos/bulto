import { Link } from '@inertiajs/react';
import { Boxes, Plus, Upload } from 'lucide-react';
import { AdminShell, EmptyState, Pagination, adminUrl, type Page, type Workspace } from '../../components/Admin';
import { buttonClass } from '../../components/ui';

export const stockLabels = {
    in_stock: 'En stock',
    low_stock: 'Poco stock',
    out_of_stock: 'Sin stock',
};

type ProductRow = {
    id: number;
    name: string;
    sku: string;
    category?: { name: string };
    active: boolean;
    stock_status: keyof typeof stockLabels;
};

export default function Products({ workspace, products }: { workspace: Workspace; products: Page<ProductRow> }) {
    const url = adminUrl(workspace, 'products');
    return (
        <AdminShell
            workspace={workspace}
            section="products"
            title="Productos"
            action={
                <Link className={buttonClass('primary')} href={`${url}/create`}>
                    Nuevo producto
                </Link>
            }
        >
            {products.data.length > 0 ? (
                <div className="admin-table-wrap">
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
                                        <Link href={`${url}/${product.id}/edit`} aria-label={`Editar ${product.name}`}>
                                            Editar
                                        </Link>
                                    </td>
                                </tr>
                            ))}
                        </tbody>
                    </table>
                </div>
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
