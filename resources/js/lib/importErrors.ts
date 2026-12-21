const columnNames: Record<string, string> = { sku: 'sku', name: 'nombre' };

// The importer reports in English and stores its messages with each import,
// so the page words them for the wholesaler. Unknown messages pass through.
const translations: [RegExp, (match: RegExpMatchArray) => string][] = [
    [/^The file field must (be a file of type|have one of)/, () => 'Subí un archivo .xlsx o .csv.'],
    [/^The file field must not be greater than/, () => 'El archivo supera los 10 MB.'],
    [/^sku is required$/, () => 'falta el SKU.'],
    [/^name is required$/, () => 'falta el nombre.'],
    [/^missing required column "(.+)"$/, ([, name]) => `Falta la columna "${columnNames[name] ?? name}".`],
    [/^the file (is empty|has no header row)$/, () => 'El archivo está vacío.'],
    [/^the Excel file has no sheets$/, () => 'El Excel no tiene hojas.'],
    [
        /^could not open the Excel file/,
        () => 'No pudimos abrir el Excel. Guardalo de nuevo como .xlsx y probá otra vez.',
    ],
    [/^price ("[^"]*")/, ([, price]) => `el precio ${price} no es válido. Usá, por ejemplo, 1.234,56.`],
    [/^pack count ("[^"]*")/, ([, count]) => `${count} no es una cantidad válida. Usá un número entero desde 1.`],
    [
        /^stock_status ("[^"]*")/,
        ([, stock]) => `el stock ${stock} no es válido. Usá in_stock, low_stock u out_of_stock.`,
    ],
    [/^active ("[^"]*")/, ([, active]) => `"activo" dice ${active}. Usá sí o no.`],
];

export function importErrorText(message: string): string {
    for (const [pattern, translate] of translations) {
        const match = message.match(pattern);
        if (match) return translate(match);
    }
    return message;
}
