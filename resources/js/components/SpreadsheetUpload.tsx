import { Download, FileSpreadsheet, Upload } from 'lucide-react';
import { useState } from 'react';

/** Where a price spreadsheet is dropped or picked, in the setup wizard and on the import page. */
export function SpreadsheetDrop({
    label,
    file,
    disabled = false,
    errorId,
    onFile,
}: {
    label: string;
    /** The file already picked, when the page waits for a confirmation before sending it. */
    file?: File | null;
    disabled?: boolean;
    /** The id of the error shown for this file, if any. */
    errorId?: string;
    onFile: (file: File) => void;
}) {
    const [over, setOver] = useState(false);
    const Icon = file ? FileSpreadsheet : Upload;
    return (
        <label
            className={`grid cursor-pointer justify-items-center gap-2 rounded-xl border border-dashed px-6 py-10 text-center transition-colors focus-within:border-emerald-400 ${
                over || file ? 'border-emerald-400 bg-emerald-400/5' : 'border-white/15 hover:border-white/30'
            } ${disabled ? 'pointer-events-none opacity-60' : ''}`}
            onDragOver={(event) => {
                event.preventDefault();
                setOver(true);
            }}
            onDragLeave={() => setOver(false)}
            onDrop={(event) => {
                event.preventDefault();
                setOver(false);
                const dropped = event.dataTransfer.files[0];
                if (dropped) onFile(dropped);
            }}
        >
            <Icon
                className={`size-6 ${file ? 'text-emerald-400' : 'text-neutral-400'}`}
                strokeWidth={1.75}
                aria-hidden
            />
            <span className="text-sm font-medium [overflow-wrap:anywhere] text-white">{label}</span>
            <span className="text-xs text-neutral-500">
                {file ? 'Tocá para elegir otro' : 'Hasta 10 MB, en .xlsx o .csv'}
            </span>
            <input
                type="file"
                accept=".xlsx,.csv"
                className="sr-only"
                disabled={disabled}
                aria-invalid={errorId ? true : undefined}
                aria-describedby={errorId}
                onChange={(event) => {
                    const picked = event.target.files?.[0];
                    // Lets the same file be chosen again after an error.
                    event.target.value = '';
                    if (picked) onFile(picked);
                }}
            />
        </label>
    );
}

/** Which columns the spreadsheet needs, and a template that already has them. */
export function SpreadsheetHelp() {
    return (
        <div className="text-xs leading-relaxed text-neutral-500">
            <p>
                Necesita las columnas <strong className="font-medium text-neutral-300">sku</strong> y{' '}
                <strong className="font-medium text-neutral-300">nombre</strong>. Para los precios, poné una fila por
                empaque con presentacion, unidades y precio por unidad. Si cobrás el pack cerrado, poné ese precio en{' '}
                <strong className="font-medium text-neutral-300">precio_pack</strong>.
            </p>
            <a
                href="/plantilla-bulto.xlsx"
                download
                className="mt-2 inline-flex items-center gap-1.5 font-medium text-neutral-300 underline underline-offset-4 hover:text-white max-lg:min-h-11"
            >
                <Download className="size-3.5" aria-hidden /> Descargar plantilla de ejemplo
            </a>
        </div>
    );
}
