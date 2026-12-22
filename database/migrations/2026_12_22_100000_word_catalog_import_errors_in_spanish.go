package migrations

import (
	"context"
	"encoding/json"
	"regexp"

	"go.laravel.com/db"
)

// Imports used to store English messages that the pages translated. New ones
// are stored in Spanish, so the history is reworded to match.
func wordCatalogImportErrorsInSpanish(ctx context.Context) error {
	type storedImport struct {
		ID         int64
		ErrorsJSON string
	}
	type rowError struct {
		Row     int64  `json:"row"`
		SKU     string `json:"sku,omitempty"`
		Message string `json:"message"`
	}
	imports, err := db.Table("catalog_imports").Select("id", "errors_json").
		WhereNe("errors_json", "[]").OrderBy("id").Get[storedImport](ctx)
	if err != nil {
		return err
	}
	for _, stored := range imports {
		var errs []rowError
		if err := json.Unmarshal([]byte(stored.ErrorsJSON), &errs); err != nil {
			return err
		}
		for i := range errs {
			errs[i].Message = spanishImportError(errs[i].Message)
		}
		worded, err := json.Marshal(errs)
		if err != nil {
			return err
		}
		if _, err := db.Table("catalog_imports").WhereEq("id", stored.ID).
			Update(ctx, db.Values{"errors_json": string(worded)}); err != nil {
			return err
		}
	}
	return nil
}

const quotedValue = `("(?:[^"\\]|\\.)*")`

var importErrorWording = []struct {
	english *regexp.Regexp
	spanish string
}{
	{regexp.MustCompile(`^sku is required$`), "falta el SKU."},
	{regexp.MustCompile(`^name is required$`), "falta el nombre."},
	{regexp.MustCompile(`^missing required column "sku"$`), `Falta la columna "sku".`},
	{regexp.MustCompile(`^missing required column "name"$`), `Falta la columna "nombre".`},
	{regexp.MustCompile(`^the file (?:is empty|has no header row)$`), "El archivo está vacío."},
	{regexp.MustCompile(`^the Excel file has no sheets$`), "El Excel no tiene hojas."},
	{regexp.MustCompile(`^could not open the Excel file`), "No pudimos abrir el Excel. Guardalo de nuevo como .xlsx y probá otra vez."},
	{regexp.MustCompile(`^could not read the uploaded file`), "No pudimos leer el archivo. Volvé a subirlo."},
	{regexp.MustCompile(`^(?:parse error|record) on line`), "El CSV tiene comillas mal cerradas."},
	{regexp.MustCompile(`^price ` + quotedValue), "el precio $1 no es válido. Usá, por ejemplo, 1.234,56."},
	{regexp.MustCompile(`^pack count ` + quotedValue), "$1 no es una cantidad válida. Usá un número entero desde 1."},
	{regexp.MustCompile(`^stock_status ` + quotedValue), "el stock $1 no es válido. Usá in_stock, low_stock u out_of_stock."},
	{regexp.MustCompile(`^active ` + quotedValue), `"activo" dice $1. Usá sí o no.`},
	{regexp.MustCompile(`^category ` + quotedValue + ` has no usable name$`), "la categoría $1 necesita letras o números."},
	{regexp.MustCompile(`^(?:catalogwrite|pricelists): price over maximum$`), "el precio supera el máximo permitido."},
	{regexp.MustCompile(`^the importer is no longer an active admin`), "Quien subió el archivo ya no es administrador de esta empresa."},
	{regexp.MustCompile(`^the target price list is not part`), "La lista de precios elegida ya no existe."},
}

func spanishImportError(message string) string {
	for _, wording := range importErrorWording {
		if match := wording.english.FindStringSubmatchIndex(message); match != nil {
			return string(wording.english.ExpandString(nil, wording.spanish, message, match))
		}
	}
	return message
}
