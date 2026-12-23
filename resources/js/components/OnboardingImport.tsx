import { Link, useForm, usePoll } from '@inertiajs/react';
import { ArrowRight, Check, LoaderCircle } from 'lucide-react';
import { OnboardingActions } from './OnboardingLayout';
import { SpreadsheetDrop, SpreadsheetHelp } from './SpreadsheetUpload';
import { Button, buttonClass } from './ui';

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
    const upload = (file: File) => {
        form.transform(() => ({ file }));
        form.post('/bienvenida/importar', { forceFormData: true });
    };

    return (
        <>
            {working && <ImportPoll />}
            <div className="grid gap-5">
                {latest && <Outcome latest={latest} working={working} />}
                {!working && (
                    <SpreadsheetDrop
                        label={form.processing ? 'Subiendo…' : latest ? 'Subir otro archivo' : 'Elegí tu Excel o CSV'}
                        disabled={form.processing}
                        errorId={form.errors.file ? 'import-file-error' : undefined}
                        onFile={upload}
                    />
                )}
                {form.errors.file && (
                    <p id="import-file-error" className="text-sm text-red-400" role="alert">
                        {form.errors.file}
                    </p>
                )}
                <SpreadsheetHelp />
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
                                {error.message}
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
