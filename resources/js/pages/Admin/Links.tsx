import { Form, Link } from '@inertiajs/react';
import { useEffect, useState } from 'react';
import {
    AdminShell,
    DeleteRecord,
    Field,
    Pagination,
    adminUrl,
    type Page,
    type Workspace,
} from '../../components/Admin';
import { Button, buttonClass, Select, TextInput } from '../../components/ui';

type PriceList = { id: number; name: string; currency: string; show_prices: boolean };
type Product = { id: number; name: string; sku: string };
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

function ShareButtons({ token, title }: { token: string; title: string }) {
    const [origin, setOrigin] = useState('');
    const [copied, setCopied] = useState(false);
    const [showUrl, setShowUrl] = useState(false);
    useEffect(() => setOrigin(window.location.origin), []);
    const url = `${origin}/c/${token}`;
    const copy = async () => {
        const absolute = `${window.location.origin}/c/${token}`;
        try {
            await navigator.clipboard.writeText(absolute);
            setCopied(true);
        } catch {
            setCopied(false);
            setShowUrl(true);
        }
    };
    return (
        <span className="admin-actions">
            <Button variant="secondary" type="button" onClick={copy}>
                {copied ? '¡Copiado!' : 'Copiar enlace'}
            </Button>
            <a
                className={buttonClass('secondary')}
                href={`https://wa.me/?text=${encodeURIComponent(`${title}: ${url}`)}`}
                target="_blank"
                rel="noreferrer"
            >
                Compartir por WhatsApp
            </a>
            {showUrl && (
                <TextInput
                    readOnly
                    value={url}
                    aria-label="Enlace del catálogo"
                    onFocus={(event) => event.currentTarget.select()}
                />
            )}
        </span>
    );
}

function statusOf(link: CatalogLink) {
    if (!link.active) return 'Revocado';
    if (link.expires_at && new Date(link.expires_at).getTime() <= Date.now()) return 'Vencido';
    return 'Activo';
}

function localInputValue(iso?: string | null) {
    if (!iso) return '';
    const date = new Date(iso);
    const pad = (value: number) => String(value).padStart(2, '0');
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export default function Links({
    workspace,
    member_role,
    links,
    link,
    link_has_pin,
    link_product_ids,
    lists,
    products,
}: {
    workspace: Workspace;
    member_role: 'admin' | 'rep';
    links?: Page<CatalogLink>;
    link?: CatalogLink;
    link_has_pin?: boolean;
    link_product_ids?: number[];
    lists: PriceList[];
    products: Product[];
}) {
    const url = adminUrl(workspace, 'links');
    const navSections =
        member_role === 'rep'
            ? [
                  { path: 'links', label: 'Enlaces' },
                  { path: 'quotes', label: 'Pedidos' },
                  { path: 'analytics', label: 'Analítica' },
              ]
            : undefined;

    return (
        <AdminShell
            workspace={workspace}
            section="links"
            navSections={navSections}
            title={link ? link.title : 'Enlaces de catálogo'}
            action={link && <Link href={url}>Volver a enlaces</Link>}
        >
            <div className={link ? 'admin-editor' : 'admin-split'}>
                {links && (
                    <div>
                        {links.data.length ? (
                            <ul className="admin-register">
                                {links.data.map((row) => (
                                    <li key={row.id}>
                                        <div>
                                            <strong>{row.title}</strong>
                                            <small>
                                                {row.scope === 'full' ? 'Catálogo completo' : 'Selección'} ·{' '}
                                                {row.price_list?.name ?? ''} · {statusOf(row)}
                                            </small>
                                            {row.client_label && <small>Cliente: {row.client_label}</small>}
                                            {row.expires_at && <small>Vence: {row.expires_at}</small>}
                                            <ShareButtons token={row.token} title={row.title} />
                                        </div>
                                        <span className="admin-actions">
                                            <Link href={`${url}/${row.id}/edit`} aria-label={`Editar ${row.title}`}>
                                                Editar
                                            </Link>
                                            <DeleteRecord
                                                url={`${url}/${row.id}`}
                                                label="Revocar"
                                                message="¿Revocar este enlace? Dejará de abrir para tus compradores."
                                            />
                                        </span>
                                    </li>
                                ))}
                            </ul>
                        ) : (
                            <p className="admin-empty">Todavía no hay enlaces en esta página.</p>
                        )}
                        <Pagination page={links} />
                    </div>
                )}
                <LinkForm
                    key={link?.id ?? 'new'}
                    url={url}
                    link={link}
                    linkHasPin={link_has_pin}
                    linkProductIds={link_product_ids}
                    lists={lists}
                    products={products}
                />
            </div>
        </AdminShell>
    );
}

function LinkForm({
    url,
    link,
    linkHasPin,
    linkProductIds,
    lists,
    products,
}: {
    url: string;
    link?: CatalogLink;
    linkHasPin?: boolean;
    linkProductIds?: number[];
    lists: PriceList[];
    products: Product[];
}) {
    const [scope, setScope] = useState<'full' | 'curated'>(link?.scope ?? 'full');
    const [selected, setSelected] = useState<number[]>(() =>
        (linkProductIds ?? []).filter((id) => products.some((product) => product.id === id)),
    );
    const toggle = (id: number, checked: boolean) =>
        setSelected((current) => (checked ? [...current, id] : current.filter((value) => value !== id)));
    return (
        <Form
            action={link ? `${url}/${link.id}` : url}
            method={link ? 'put' : 'post'}
            className="admin-panel"
            resetOnSuccess={link === undefined}
            onSuccess={() => {
                if (link === undefined) {
                    setScope('full');
                    setSelected([]);
                }
            }}
            transform={(values) => ({
                ...values,
                title: values.title,
                client_label: values.client_label || null,
                price_list_id: Number(values.price_list_id),
                scope,
                product_ids: scope === 'curated' ? selected : [],
                pin: values.pin || null,
                clear_pin: values.clear_pin === 'on',
                expires_at: values.expires_at ? new Date(values.expires_at).toISOString() : null,
                active: values.active === 'on',
            })}
        >
            {({ errors, processing }) => (
                <>
                    <h2>{link ? 'Editar enlace' : 'Nuevo enlace'}</h2>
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
                        <fieldset className="admin-picker">
                            <legend>Productos de la selección ({selected.length}/20, mínimo 5)</legend>
                            {errors.product_ids && <p className="admin-error">{errors.product_ids}</p>}
                            {products.length === 0 ? (
                                <p className="admin-empty">No hay productos activos para elegir.</p>
                            ) : (
                                products.map((product) => (
                                    <label key={product.id} className="admin-toggle">
                                        <input
                                            type="checkbox"
                                            checked={selected.includes(product.id)}
                                            onChange={(event) => toggle(product.id, event.target.checked)}
                                        />
                                        {product.name} · {product.sku}
                                    </label>
                                ))
                            )}
                        </fieldset>
                    )}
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
                                defaultValue={localInputValue(link?.expires_at)}
                            />
                        )}
                    </Field>
                    <label className="admin-toggle">
                        <input type="checkbox" name="active" defaultChecked={link?.active ?? true} /> Enlace activo
                    </label>
                    <div className="admin-actions">
                        <Button variant="primary" type="submit" disabled={processing}>
                            Guardar enlace
                        </Button>
                    </div>
                </>
            )}
        </Form>
    );
}
