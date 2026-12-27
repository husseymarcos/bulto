import { Link } from '@inertiajs/react';
import { Images } from '../../components/icons';
import { useEffect, useMemo, useState } from 'react';
import { AdminShell, adminUrl, type Workspace } from '../../components/Admin';
import { Button, buttonClass } from '../../components/ui';
import { shrinkPhoto } from '../../lib/photo';
import { buildPhotoIndex, matchPhotosWithIndex } from '../../lib/photoMatch';

type Product = { id: number; sku: string; has_photo: boolean };
type Upload = { file: File; product: Product };
type Progress = { total: number; done: number; failed: Upload[]; finished: boolean };

/** Two at a time: quick on wifi without choking a cheap phone. */
const PARALLEL = 2;

const photos = (count: number) => (count === 1 ? '1 foto' : `${count} fotos`);

async function send(url: string, { file, product }: Upload): Promise<boolean> {
    const body = new FormData();
    body.set('image', await shrinkPhoto(file));
    // The cookie follows the session; the page's meta tag may predate the login.
    const token = document.cookie.match(/(?:^|; )XSRF-TOKEN=([^;]+)/)?.[1] ?? '';
    try {
        const response = await fetch(`${url}/${product.id}`, {
            method: 'POST',
            headers: { Accept: 'application/json', 'X-XSRF-TOKEN': decodeURIComponent(token) },
            body,
        });
        return response.ok && !response.redirected;
    } catch {
        return false;
    }
}

function FileList({ title, files, children }: { title: string; files: File[]; children?: string }) {
    if (files.length === 0) return null;
    return (
        <details className="text-sm text-neutral-400">
            <summary className="cursor-pointer py-1 max-lg:py-3">{title}</summary>
            {children && <p className="pb-2">{children}</p>}
            <ul className="grid max-h-64 gap-1 overflow-y-auto [overflow-wrap:anywhere]">
                {files.map((file, index) => (
                    <li key={index}>{file.name}</li>
                ))}
            </ul>
        </details>
    );
}

export default function Photos({ workspace, products }: { workspace: Workspace; products: Product[] }) {
    const url = adminUrl(workspace, 'photos');
    const [files, setFiles] = useState<File[]>([]);
    const [progress, setProgress] = useState<Progress | null>(null);
    // The index normalizes every SKU, so build it only once photos are picked,
    // and only rebuild it when the product list itself changes.
    const hasFiles = files.length > 0;
    const photoIndex = useMemo(() => (hasFiles ? buildPhotoIndex(products) : null), [hasFiles, products]);
    const { matched, repeated, unmatched } = useMemo(
        () => (photoIndex ? matchPhotosWithIndex(files, photoIndex) : { matched: [], repeated: [], unmatched: [] }),
        [files, photoIndex],
    );
    const replaced = matched.filter(({ product }) => product.has_photo).length;
    const uploading = progress !== null && !progress.finished;

    useEffect(() => {
        if (!uploading) return;
        const warn = (event: BeforeUnloadEvent) => event.preventDefault();
        window.addEventListener('beforeunload', warn);
        return () => window.removeEventListener('beforeunload', warn);
    }, [uploading]);

    async function upload(batch: Upload[]) {
        setProgress({ total: batch.length, done: 0, failed: [], finished: false });
        const queue = [...batch];
        const worker = async () => {
            for (let next = queue.shift(); next; next = queue.shift()) {
                const current = next;
                const ok = await send(url, current);
                setProgress(
                    (state) =>
                        state && {
                            ...state,
                            done: state.done + (ok ? 1 : 0),
                            failed: ok ? state.failed : [...state.failed, current],
                        },
                );
            }
        };
        await Promise.all(Array.from({ length: PARALLEL }, worker));
        setProgress((state) => state && { ...state, finished: true });
    }

    const pick = (list: FileList | null) => {
        const picked = Array.from(list ?? []).filter((file) => file.type.startsWith('image/'));
        if (picked.length === 0) return;
        setProgress(null);
        setFiles(picked);
    };

    return (
        <AdminShell workspace={workspace} section="products" title="Cargar fotos" create={null}>
            <div className="admin-panel max-w-2xl">
                {progress ? (
                    <div className="grid gap-4" role="status">
                        <p className="text-base font-medium text-white">
                            {!progress.finished
                                ? `Cargando ${progress.done} de ${progress.total}…`
                                : progress.failed.length === 0
                                  ? `¡Listo! ${progress.done === 1 ? 'Se cargó' : 'Se cargaron'} ${photos(progress.done)}.`
                                  : `${photos(progress.failed.length)} de ${progress.total} no se ${progress.failed.length === 1 ? 'pudo' : 'pudieron'} cargar.`}
                        </p>
                        <div className="h-2 overflow-hidden rounded-full bg-neutral-600/30" aria-hidden>
                            <div
                                className="h-full rounded-full bg-emerald-400 transition-[width]"
                                style={{
                                    width: `${((progress.done + progress.failed.length) * 100) / progress.total}%`,
                                }}
                            />
                        </div>
                        {!progress.finished ? (
                            <p className="admin-muted">No cierres esta página hasta que termine.</p>
                        ) : progress.failed.length > 0 ? (
                            <>
                                <Button
                                    variant="primary"
                                    className="max-lg:h-11! max-sm:w-full"
                                    onClick={() => void upload(progress.failed)}
                                >
                                    Reintentar
                                </Button>
                                <FileList title="Ver cuáles" files={progress.failed.map(({ file }) => file)} />
                            </>
                        ) : (
                            <Link
                                className={`${buttonClass('primary')} justify-self-start max-lg:h-11! max-sm:w-full`}
                                href={adminUrl(workspace, 'products')}
                            >
                                Ver productos
                            </Link>
                        )}
                    </div>
                ) : (
                    <>
                        <p className="admin-muted">
                            Elegí todas las fotos juntas. Cada una va al producto que tenga su SKU como nombre de
                            archivo:{' '}
                            <strong className="font-medium text-neutral-200">
                                {products[0]?.sku ?? 'FOC-001'}.jpg
                            </strong>
                        </p>
                        <label
                            className="grid cursor-pointer justify-items-center gap-2 rounded-xl border border-dashed border-white/15 px-6 py-10 text-center transition-colors focus-within:border-emerald-400 hover:border-white/30"
                            onDragOver={(event) => event.preventDefault()}
                            onDrop={(event) => {
                                event.preventDefault();
                                pick(event.dataTransfer.files);
                            }}
                        >
                            <Images className="size-6 text-neutral-400" strokeWidth={1.75} aria-hidden />
                            <span className="text-sm font-medium text-white">
                                {files.length > 0 ? 'Elegir otras fotos' : 'Elegí las fotos'}
                            </span>
                            <input
                                type="file"
                                accept="image/*"
                                multiple
                                className="sr-only"
                                onChange={(event) => {
                                    pick(event.target.files);
                                    event.target.value = '';
                                }}
                            />
                        </label>
                        {files.length > 0 && matched.length === 0 && (
                            <p className="admin-error" role="alert">
                                Ninguna foto tiene el SKU de un producto como nombre.
                            </p>
                        )}
                        {matched.length > 0 && (
                            <>
                                <p className="text-sm text-neutral-300">
                                    {photos(matched.length)} con producto
                                    {replaced > 0 &&
                                        `. ${replaced === 1 ? '1 reemplaza' : `${replaced} reemplazan`} la foto que ya había`}
                                    .
                                </p>
                                <Button
                                    variant="primary"
                                    className="max-lg:h-11! max-sm:w-full"
                                    onClick={() => void upload(matched)}
                                >
                                    Cargar {photos(matched.length)}
                                </Button>
                            </>
                        )}
                        <FileList title={`${photos(unmatched.length)} sin producto`} files={unmatched}>
                            No se cargan. Poneles el SKU como nombre y elegilas de nuevo.
                        </FileList>
                        <FileList title={`${photos(repeated.length)} de más`} files={repeated}>
                            Ese producto ya tiene otra foto en la selección.
                        </FileList>
                    </>
                )}
            </div>
        </AdminShell>
    );
}
