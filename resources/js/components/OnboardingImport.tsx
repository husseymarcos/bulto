import { Link, useForm, usePoll } from '@inertiajs/react';
import { ArrowRight, Check, Download, LoaderCircle, Upload } from 'lucide-react';
import { OnboardingActions } from './OnboardingLayout';
import { Button, buttonClass } from './ui';
import { importErrorText } from '../lib/importErrors';

export type WizardImport = {
    id: number;
    filename: string;
    status: 'queued' | 'running' | 'completed' | 'failed';
    imported_rows: number;
    failed_rows: number;
    errors: { row: number; sku?: string; message: string }[] | null;
};

const shownErrors = 5;

/** The wizard's spreadsheet path: upload, wait for the import, and see what came in. */
export function OnboardingImport({ latest }: { latest: WizardImport | null }) {
    const form = useForm<{ file: File | null }>({ file: null });
    const working = latest?.status === 'queued' || latest?.status === 'running';
    const upload = (file: File | null) => {
        if (!file) return;
        form.transform(() => ({ file }));
        form.post('/bienvenida/importar', { forceFormData: true });
    };

    return (
        <>
            {working && <ImportPoll />}
            <div className="grid gap-5">
                {latest && <Outcome latest={latest} working={working} />}
                {!working && (
                    <label
                        className={`grid cursor-pointer justify-items-center gap-2 rounded-xl border border-dashed border-white/15 px-6 py-10 text-center transition-colors focus-within:border-emerald-400 hover:border-white/30 ${form.processing ? 'pointer-events-none opacity-60' : ''}`}
                        onDragOver={(event) => event.preventDefault()}
                        onDrop={(event) => {
                            event.preventDefault();
                            upload(event.dataTransfer.files[0] ?? null);
                        }}
                    >
                        <Upload className="size-6 text-neutral-400" strokeWidth={1.75} aria-hidden />
                        <span className="text-sm font-medium text-white">
                            {form.processing ? 'Subiendo…' : latest ? 'Subir otro archivo' : 'Elegí tu Excel o CSV'}
                        </span>
                        <span className="text-xs text-neutral-500">Hasta 10 MB, en .xlsx o .csv</span>
                        <input
                            type="file"
                            accept=".xlsx,.csv"
                            className="sr-only"
                            disabled={form.processing}
                            onChange={(event) => {
                                upload(event.target.files?.[0] ?? null);
                                event.target.value = '';
                            }}
                        />
                    </label>
                )}
                {form.errors.file && (
                    <p className="text-sm text-red-400" role="alert">
                        {importErrorText(form.errors.file)}
                    </p>
                )}
                <div className="text-xs leading-relaxed text-neutral-500">
                    <p>
                        Necesita las columnas <strong className="font-medium text-neutral-300">sku</strong> y{' '}
                        <strong className="font-medium text-neutral-300">nombre</strong>. Para los precios, poné una
                        fila por empaque con presentacion, unidades y precio por unidad.
                    </p>
                    <a
                        href="/plantilla-bulto.xlsx"
                        download
                        className="mt-2 inline-flex items-center gap-1.5 font-medium text-neutral-300 underline underline-offset-4 hover:text-white"
                    >
                        <Download className="size-3.5" aria-hidden /> Descargar plantilla de ejemplo
                    </a>
                </div>
            </div>
            <OnboardingActions back="/bienvenida/empresa">
                {latest && latest.imported_rows > 0 && !working ? (
                    <Link href="/bienvenida/enlace" className={buttonClass('primary')}>
                        Continuar <ArrowRight className="size-4" />
                    </Link>
                ) : (
                    <Button type="button" variant="primary" disabled>
                        Continuar <ArrowRight className="size-4" />
                    </Button>
                )}
            </OnboardingActions>
        </>
    );
}

function ImportPoll() {
    usePoll(1500, { only: ['import'] });
    return null;
}

function Outcome({ latest, working }: { latest: WizardImport; working: boolean }) {
    if (working) {
        return (
            <p role="status" className="gloss flex items-center gap-3 rounded-xl p-4 text-sm text-neutral-300">
                <LoaderCircle className="size-4 shrink-0 animate-spin text-emerald-400" aria-hidden />
                Importando {latest.filename}…
            </p>
        );
    }
    const errors = latest.errors ?? [];
    return (
        <div role="status" className="gloss grid gap-3 rounded-xl p-4 text-sm">
            {latest.imported_rows > 0 ? (
                <p className="flex items-center gap-2 font-medium text-white">
                    <Check className="size-4 shrink-0 text-emerald-400" aria-hidden />
                    {latest.imported_rows === 1 ? '1 fila importada' : `${latest.imported_rows} filas importadas`}
                </p>
            ) : (
                <p className="font-medium text-white">No pudimos importar {latest.filename}</p>
            )}
            {errors.length > 0 && (
                <div className="grid gap-1.5 text-neutral-400">
                    {latest.failed_rows > 0 && (
                        <p>
                            {latest.failed_rows === 1
                                ? '1 fila quedó afuera:'
                                : `${latest.failed_rows} filas quedaron afuera:`}
                        </p>
                    )}
                    <ul className="grid gap-1">
                        {errors.slice(0, shownErrors).map((error, index) => (
                            <li key={index}>
                                {error.row > 0 && `Fila ${error.row}: `}
                                {importErrorText(error.message)}
                            </li>
                        ))}
                    </ul>
                    {errors.length > shownErrors && <p>Y {errors.length - shownErrors} más.</p>}
                    {latest.failed_rows > 0 && <p>Corregilas en tu archivo y volvé a subirlo: no se duplica nada.</p>}
                </div>
            )}
        </div>
    );
}
